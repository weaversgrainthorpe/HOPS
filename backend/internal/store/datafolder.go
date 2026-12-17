package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/backupname"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// The data folder → the new model (design §2.4, §2.8, §2.13, §5.2 steps 3, 4 and 7; plan phase 2.3). A
// released HOPS (2.x, 3.0, 3.1) keeps, beside its database, files that are working data: the
// backgrounds list (backgrounds.json), your pictures (icons/, backgrounds/), the attic of deleted pictures
// that backups still need (attic/<kind>/<sha256> and its index.json), the pictures that came with an added
// backup (backups/.images/<backup>/<kind>/<file>), each backup's record of the picture versions it uses
// (<backup>.images.json) and the backup notices (backups/.notices.json). Fundamental 1 ("everything else
// is in the database … either moved into the db or removed") takes them all into the database; pictures
// stay files, each once, in pictures/<sha256>.<ext>.
//
// Three steps, so file work never needs rolling back (design §5.2 step 4):
//   - ReadDataFolder reads the folder, given its path (nothing hard-wired), fingerprinting every file. It
//     writes nothing. A folder or file that is there but can't be read, and a list or index that can't be
//     read, is a failure naming it (R2: never "nothing there").
//   - CopyOutsideOnce (outside_once.go) copies in, once, the pictures the old data holds at another website.
//   - Write (datafolder_write.go), inside the one transaction it is given, brings every picture in through
//     the one door (pictures.go; the door's file is a copy into pictures/, nothing moved or deleted) and
//     writes the rows; the dashboards document's pictures are then answered from it (Pictures, for phase
//     2.1's converter); Finish writes the removed-pictures list and gives the copy plan (which old file is
//     now which pictures/<sha256>.<ext>, with its fingerprint), so phase 2.4 can check each copy and only
//     then remove the old files.
//
// Only released shapes are read (R22). The start-up upgrade runs it (upgrade.go; wired into HOPS in phase 3.1).

// dataFolderUnreadable: part of the data folder couldn't be read (which, in HOPS's log). Said on the can't-start page,
// where Settings isn't open, so it never points at a Settings page (fix round 25).
const dataFolderUnreadable = "HOPS couldn't read part of the folder it keeps its data in, so it changed nothing and " +
	"keeps your data as it was. " + plainerr.DataFolderCheckAtStartSentence + ", " + plainerr.ThenStartAgain

// The old data folder's names (released: git show v3.1.0:backend/internal/api/handlers.go,
// database/attic.go, database/attic_versions.go, database/backup.go).
const (
	oldBackgroundsList = "backgrounds.json"
	oldIconsDir        = "icons"
	oldBackgroundsDir  = "backgrounds"
	oldAtticDir        = "attic"
	oldAtticIndex      = "index.json"
	oldBackupsDir      = "backups"
	oldStagedImages    = ".images"
	oldImageRecord     = ".images.json"
	oldNoticesFile     = ".notices.json"
)

// sniffBytes is how much of a file is kept to tell its kind (an SVG's text may start after comments).
const sniffBytes = 8 << 10

// oldFile is one picture file in the old data folder.
type oldFile struct {
	rel   string // its path in the data folder, with forward slashes ("icons/a.png")
	path  string
	sha   string
	media string // the kind of picture it is; "" for a file HOPS can't use as a picture
	size  int64
}

// oldBackgroundEntry is one entry of the released backgrounds list.
type oldBackgroundEntry struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	URL      string `json:"url"`
	Category string `json:"category"`
	Source   string `json:"source"`
}

// oldBackgroundCategory is one category of the released backgrounds list.
type oldBackgroundCategory struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Icon string `json:"icon"`
}

type oldBackgroundList struct {
	Categories []oldBackgroundCategory `json:"categories"`
	Images     []oldBackgroundEntry    `json:"images"`
}

// oldProblem is one backup notice as a released HOPS wrote it.
type oldProblem struct {
	Kind   string    `json:"kind"`
	At     time.Time `json:"at"`
	Reason string    `json:"reason"`
}

// oldNotices is backups/.notices.json as a released HOPS wrote it (read only to carry it in).
type oldNotices struct {
	Restore   *oldProblem `json:"restore"`
	Ceiling   *oldProblem `json:"ceiling"`
	Recovered *oldProblem `json:"recovered"`
	Images    *oldProblem `json:"images"`
	Index     *oldProblem `json:"index"`
}

// oldBackup is one backup file and what the old folder says about it.
type oldBackup struct {
	name       string
	size       int64
	madeAt     int64 // ms UTC
	timeFrom   string
	reason     string // one of BackupReasons
	upgradeTo  string // the release a before-upgrade backup was for ("" when not known)
	pinned     bool
	addedAt    int64
	record     map[string]string // "<kind>/<name>" → the sha256 of the version it uses; nil: none read
	unresolved []string          // "<kind>/<name>" the release couldn't tell the version of
	recordWhy  string            // why there is no record: reasonNoRecord or reasonRecordUnreadable
	staged     map[string]*oldFile
	// Read by the upgrade before its transaction (upgrade_backups.go): its content print; why it couldn't be
	// read and when ("" readable).
	content   string
	damaged   string
	damagedAt int64
	unchecked string // why HOPS couldn't check it ("" checked)
}

// DataFolder is what an old data folder holds, read into memory (no picture's bytes: those are read again,
// one at a time, as each comes in, and checked against the fingerprint read here).
type DataFolder struct {
	dir        string
	icons      map[string]*oldFile // by file name, in icons/
	bgFiles    map[string]*oldFile // by file name, in backgrounds/
	attic      map[string]*oldFile // "<kind>/<sha256>"
	atticNames map[string][]string // the attic index: "<kind>/<name>" → the versions it has had
	// atticUnknown: by kind, the versions the index says it couldn't match to a name.
	atticUnknown map[string][]string
	// atticIndexDamaged: the index couldn't be used, so a name's versions are every version of its kind.
	atticIndexDamaged bool
	bgList            *oldBackgroundList // nil: there was no list (a release then showed only HOPS's categories)
	// seen is every file in the old folders the upgrade removes (icons/, backgrounds/, attic/, backups/.images/)
	// as it was read: its fingerprint, or "" for a file 2.3 didn't fingerprint (listed, and removed with its
	// folder). After the commit, a file not seen, or changed since, is kept and listed (review 1, #12).
	seen map[string]string
	// earlierCopies are the files in pictures/ an earlier try of the upgrade made: named by a fingerprint with an
	// ending HOPS uses, so HOPS's own, never the admin's (batch-2 review r2, N1, N2). The door writes one again when
	// its bytes don't match; after the commit, one that nothing uses is removed (removeEarlierCopies).
	earlierCopies []string
	backups       []*oldBackup
	notices       *oldNotices
	changes       []Change
	// restored: the folder stands for an older backup being restored (restore_convert.go), its pictures named by
	// the copy's own names table and found in HOPS's pictures folder.
	restored bool
}

// ReadDataFolder reads the old data folder dir. It writes nothing.
func ReadDataFolder(dir string) (*DataFolder, error) {
	df := &DataFolder{dir: filepath.Clean(dir), icons: map[string]*oldFile{}, bgFiles: map[string]*oldFile{},
		attic: map[string]*oldFile{}, atticNames: map[string][]string{}, atticUnknown: map[string][]string{}}
	if _, there, err := df.list(""); err != nil {
		return nil, err
	} else if !there {
		return nil, failure(dataFolderUnreadable, "reading the data folder "+df.dir, fs.ErrNotExist)
	}
	steps := []func() error{df.readBackgroundsList, df.readPictureFolders, df.readAttic, df.readBackups, df.listUnknown,
		df.readNewPictures, df.snapshot}
	for _, step := range steps {
		if err := step(); err != nil {
			return nil, err
		}
	}
	return df, nil
}

func (df *DataFolder) note(ch Change) { df.changes = append(df.changes, ch) }

// list is the entries of the folder rel (in the data folder); there is false when it isn't there. A
// folder that is there but can't be read is a failure naming it, never "empty" (R2).
func (df *DataFolder) list(rel string) ([]os.DirEntry, bool, error) {
	p := filepath.Join(df.dir, filepath.FromSlash(rel))
	entries, err := os.ReadDir(p)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, false, nil
	case err != nil:
		return nil, true, failure(dataFolderUnreadable, "reading the folder "+orDataFolder(rel), err)
	}
	return entries, true, nil
}

func orDataFolder(rel string) string {
	if rel == "" {
		return "the data folder"
	}
	return rel
}

// readJSON reads the file rel into v; there is false when it isn't there. One that is there but can't be
// read, or isn't what HOPS wrote, is a failure naming it.
func (df *DataFolder) readJSON(rel string, v any) (bool, error) {
	raw, err := os.ReadFile(filepath.Join(df.dir, filepath.FromSlash(rel))) // #nosec G304 -- a fixed name in the data folder HOPS is given
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return true, failure(dataFolderUnreadable, "reading "+rel, err)
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return true, failure(dataFolderUnreadable, "reading "+rel+" (it isn't what HOPS wrote)", err)
	}
	return true, nil
}

// fingerprint reads the file rel: its fingerprint, its size and its kind. A file that can't be read is a
// failure naming it.
func (df *DataFolder) fingerprint(rel string) (*oldFile, error) {
	p := filepath.Join(df.dir, filepath.FromSlash(rel))
	sha, media, n, err := readFingerprint(p)
	if err != nil {
		return nil, failure(dataFolderUnreadable, "reading "+rel, err)
	}
	return &oldFile{rel: rel, path: p, sha: sha, media: media, size: n}, nil
}

// readFingerprint reads the file at p once: its fingerprint, the kind of picture its first bytes are ("" for anything
// HOPS can't use as a picture, and for an empty file) and its size. The upgrade's reading of the old data folder and
// Settings › Backups' old files tell a picture the same way (review 3.6e fixes G1).
func readFingerprint(p string) (sha, media string, n int64, err error) {
	f, err := os.Open(p) // #nosec G304 -- a file in the data folder HOPS is given
	if err != nil {
		return "", "", 0, err
	}
	defer func() { _ = f.Close() }() // read only; a read error is returned below
	h := sha256.New()
	var head bytes.Buffer
	n, err = io.Copy(io.MultiWriter(h, &capped{&head, sniffBytes}), f)
	if err != nil {
		return "", "", 0, err
	}
	if n > 0 {
		media = pictureKind(head.Bytes())
	}
	return hex.EncodeToString(h.Sum(nil)), media, n, nil
}

// capped keeps the first max bytes written to it.
type capped struct {
	b   *bytes.Buffer
	max int
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.b.Len(); room > 0 {
		c.b.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// readBytes reads f again, for the door, and checks it is the file that was fingerprinted: one that
// changed since (or went) is a failure naming it, so a picture is never stored under another's fingerprint.
func readBytes(f *oldFile) ([]byte, error) {
	b, err := os.ReadFile(f.path) // #nosec G304 -- a file listed in the data folder HOPS is given
	if err != nil {
		return nil, failure(dataFolderUnreadable, "reading "+f.rel+" again", err)
	}
	sum := sha256.Sum256(b)
	if hex.EncodeToString(sum[:]) != f.sha {
		return nil, failure(dataFolderUnreadable, "reading "+f.rel+" again", errors.New("it changed while HOPS was reading the data folder"))
	}
	return b, nil
}

func (df *DataFolder) readBackgroundsList() error {
	var l oldBackgroundList
	there, err := df.readJSON(oldBackgroundsList, &l)
	if damaged(err) {
		// Tenet 9, as for the attic's list: the pictures in the backgrounds folder are kept as a release showed a
		// file the list didn't name ("Uploaded Image N" in Uploads); the list's names and categories are lost; said.
		df.note(Change{Kind: ChangeBackgroundsListDamaged})
		return nil
	}
	if err != nil {
		return err
	}
	if there {
		df.bgList = &l
	}
	return nil
}

// readPictureFolders fingerprints every file in icons/ and backgrounds/ (a folder inside them isn't a
// picture: listed, never read as one). A released HOPS's own temporary file there (ownTemps) isn't a picture either:
// never read, never listed, and removed with its folder (tidyOldFiles).
func (df *DataFolder) readPictureFolders() error {
	for _, d := range []struct {
		dir   string
		files map[string]*oldFile
	}{{oldIconsDir, df.icons}, {oldBackgroundsDir, df.bgFiles}} {
		entries, _, err := df.list(d.dir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			rel := d.dir + "/" + e.Name()
			if e.Type().IsRegular() && isOwnTemp(d.dir, e.Name()) {
				continue
			}
			if !e.Type().IsRegular() {
				df.note(Change{Kind: ChangeFileNotKept, Field: d.dir, Old: e.Name(), Reason: reasonNotAFile})
				continue
			}
			f, err := df.fingerprint(rel)
			if err != nil {
				return err
			}
			d.files[e.Name()] = f
		}
	}
	return nil
}

// readAttic fingerprints the attic's versions (attic/<kind>/<sha256>) and reads its index; a version
// whose file doesn't hold what its name says is listed and not used.
func (df *DataFolder) readAttic() error {
	var idx struct {
		Names   map[string][]string `json:"names"`
		Unknown []string            `json:"unknown"`
	}
	if _, err := df.readJSON(oldAtticDir+"/"+oldAtticIndex, &idx); damaged(err) {
		// As 3.1.0 did, HOPS goes by the attic's pictures themselves (each named by its fingerprint): the list
		// only names them, so nothing is lost; said.
		idx.Names, df.atticIndexDamaged = nil, true
		df.note(Change{Kind: ChangeAtticListDamaged})
	} else if err != nil {
		return err
	}
	for k, hashes := range idx.Names {
		df.atticNames[k] = hashes
	}
	// Versions a release's rebuild couldn't match to a name ("<kind>/<sha256>"): any name of that kind may be one.
	for _, k := range idx.Unknown {
		if kind, h, _ := strings.Cut(k, "/"); isSHA256(h) && (kind == oldIconsDir || kind == oldBackgroundsDir) {
			df.atticUnknown[kind] = append(df.atticUnknown[kind], h)
		}
	}
	for _, kind := range []string{oldIconsDir, oldBackgroundsDir} {
		entries, _, err := df.list(oldAtticDir + "/" + kind)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if !e.Type().IsRegular() || !isSHA256(e.Name()) {
				continue // not a picture's version (3.x made no temporary files here): the upgrade's list names it (listUnknown)
			}
			f, err := df.fingerprint(oldAtticDir + "/" + kind + "/" + e.Name())
			if err != nil {
				return err
			}
			if f.sha != e.Name() {
				df.note(Change{Kind: ChangeOldVersionUnusable, Field: kind, Old: e.Name()})
				continue
			}
			df.attic[kind+"/"+f.sha] = f
		}
	}
	// A version the index names that isn't in the attic: listed by its name (R2).
	for _, k := range sortedKeys(df.atticNames) {
		kind, name, _ := strings.Cut(k, "/")
		for _, h := range df.atticNames[k] {
			if _, ok := df.attic[kind+"/"+h]; !ok && !df.liveHas(kind, name, h) {
				df.note(Change{Kind: ChangeOldVersionMissing, Field: kind, Old: name})
				break
			}
		}
	}
	return nil
}

// liveHas: the picture kind/name in use now is the version h.
func (df *DataFolder) liveHas(kind, name, h string) bool {
	files := df.icons
	if kind == oldBackgroundsDir {
		files = df.bgFiles
	}
	f, ok := files[name]
	return ok && f.sha == h
}

func isSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, r := range s {
		if !strings.ContainsRune("0123456789abcdef", r) {
			return false
		}
	}
	return true
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// oldBackupName is a released backup's name: hops-backup-<local time>[-n]_<reason>.db
// (git show v3.1.0:backend/internal/database/retention.go, backupReasonPattern).
var oldBackupName = regexp.MustCompile(`^hops-backup-(\d{4}-\d{2}-\d{2}_\d{2}-\d{2}-\d{2})(?:-\d+)?_(.+)\.db$`)

// upgradeBackupName is the safety backup this release takes before the upgrade (Task 199's one name,
// backupname.UpgradeReason), in its own form: hops-backup-<UTC time>Z[-n]_pre-upgrade-to-<release>.db[.gz]
// (database/retention.go). A start that stopped partway takes it before the next try too, so each is read.
var upgradeBackupName = regexp.MustCompile(`^` + regexp.QuoteMeta(backupname.Prefix) +
	`(\d{4}-\d{2}-\d{2}_\d{2}-\d{2}-\d{2}Z)(?:-\d+)?_` + regexp.QuoteMeta(backupname.UpgradeReasonPrefix) +
	`([0-9][0-9A-Za-z.+-]*)\.db(?:\.gz)?$`)

// oldAutomaticReasons are the reasons a released HOPS gave the backups it took by itself; only these were
// ever deleted by the rotation (v3.1.0 retention.go, automaticReasons). Every other backup was kept, so it
// stays pinned.
var oldAutomaticReasons = map[string]string{
	"startup": backupStartup, "pre-config-update": backupBeforeSave, "pre-restore": backupBeforeRestore,
	"pre-factory-reset": backupBeforeReset,
}

// readBackups reads the backups folder: each backup, its record of the pictures it uses, the pictures that
// came with an added one, and the notices.
func (df *DataFolder) readBackups() error {
	entries, _, err := df.list(oldBackupsDir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		own := upgradeBackupName.FindStringSubmatch(name)
		if !e.Type().IsRegular() || !strings.HasPrefix(name, "hops-backup-") || (!strings.HasSuffix(name, ".db") && own == nil) {
			continue // the records, the notices and the staged pictures are read with their backup below
		}
		info, err := e.Info()
		if err != nil {
			return failure(dataFolderUnreadable, "reading "+oldBackupsDir+"/"+name, err)
		}
		b := &oldBackup{name: name, size: info.Size(), reason: backupByYou, pinned: true}
		if own != nil {
			// The safety backup this release takes before converting (Task 199; phase 2.4), named in UTC: pinned,
			// before the upgrade to its release. It has no record of its pictures, so it keeps every one.
			if ms, ok := hopstime.ParseFileStamp(own[1]); ok {
				b.madeAt = ms
			}
			b.reason, b.upgradeTo = backupBeforeUpgrade, own[2]
		} else if m := oldBackupName.FindStringSubmatch(name); m != nil {
			// The released HOPS named it in the computer's own zone: with no zone known, the file's saved date is
			// used and that is said as it is (the name itself is fine).
			if zone := computerZone(); zone == "" {
				b.timeFrom = reasonZoneUnknown
			} else if ms, ok := hopstime.ParseOldLocalStampIn(m[1], zone); ok { // the zone decided here (W16)
				b.madeAt = ms
			}
			switch r := m[2]; {
			case oldAutomaticReasons[r] != "":
				b.reason, b.pinned = oldAutomaticReasons[r], false
			case r == "pre-v3-migration":
				b.reason = backupBeforeUpgrade
			case r == "uploaded":
				b.reason = backupAdded
			}
		}
		if b.madeAt == 0 {
			b.madeAt = backupSavedDate(info) // the owner's named exception (old_moments.go, W7)
			if b.timeFrom == "" {
				b.timeFrom = reasonTimeFromFile
			}
		}
		if b.reason == backupAdded {
			b.addedAt = b.madeAt
		}
		if err := df.readRecord(b); err != nil {
			return err
		}
		if own != nil && b.record == nil && b.recordWhy == reasonNoRecord {
			b.recordWhy = "" // HOPS's own safety backup never had a record: keeping every picture is its rule, not news
		}
		if err := df.readStaged(b); err != nil {
			return err
		}
		df.backups = append(df.backups, b)
	}
	sort.Slice(df.backups, func(i, j int) bool { return df.backups[i].name < df.backups[j].name })
	var n oldNotices
	there, err := df.readJSON(oldBackupsDir+"/"+oldNoticesFile, &n)
	if damaged(err) {
		df.note(Change{Kind: ChangeNoticesDamaged})
		return nil
	}
	if err != nil {
		return err
	}
	if there {
		df.notices = &n
		var fields map[string]json.RawMessage
		if _, err := df.readJSON(oldBackupsDir+"/"+oldNoticesFile, &fields); err != nil {
			return err
		}
		for _, k := range sortedKeys(fields) {
			if !releasedNoticeFields[k] {
				df.note(Change{Kind: ChangeNoticeFieldNotCarried, Old: k})
			}
		}
	}
	return nil
}

// releasedNoticeFields are the fields a released HOPS wrote in backups/.notices.json (persistedNotices).
var releasedNoticeFields = map[string]bool{"restore": true, "ceiling": true, "recovered": true, "images": true, "index": true}

// releasedTopNames are the names a released HOPS keeps at the top of its data folder: what this phase reads,
// the database and its SQLite files, the safe-mode port file (a named exception) and a restore's working files
// (left where they are: a restore staged by the old HOPS is applied by the restore code). pictures/ is read
// on its own (readNewPictures); what a stopped restore left (a journal being written, hops.db.restore-pending.tmp and
// SQLite's files beside it) is swept by this start (sweptStagingNames).
var releasedTopNames = map[string]bool{
	"hops.db": true, "hops.db-wal": true, "hops.db-shm": true, "hops.db-journal": true,
	oldBackgroundsList: true, oldIconsDir: true, oldBackgroundsDir: true, oldAtticDir: true, oldBackupsDir: true,
	".last-port":              true, // and HOPS's own copies' temporary files (outsideTempPrefix); pictures/ is read on its own
	"hops.db.restore-pending": true, "hops.db.restore-pending.restore-images": true,
	"hops.db.restore-failed": true, "hops.db.pre-apply": true, "hops.db.restore-journal": true,
}

// newPicturesDir is the new form's pictures folder. No released HOPS wrote it, so in old data it holds only what
// an earlier try of the upgrade copied there (each file named by its fingerprint, which its bytes match: safely
// used again) or files of the admin's own, which are never removed: listed by name and left where they are.
const newPicturesDir = "pictures"

// pictureFileName is a picture file's name in pictures/: its fingerprint and an ending HOPS uses.
var pictureFileName = regexp.MustCompile(`^([0-9a-f]{64})\.(png|jpg|gif|webp|svg|ico|avif|bmp|mp4|webm)$`)

// readNewPictures lists every entry of an old data folder's pictures/ that isn't a copy an earlier try made, and
// keeps the names of those that are (earlierCopies): never listed, since the door writes a damaged one again and
// one nothing uses is removed after the commit.
func (df *DataFolder) readNewPictures() error {
	entries, _, err := df.list(newPicturesDir)
	if err != nil {
		return err
	}
	var odd []string
	for _, e := range entries {
		if isEarlierCopy(e) {
			df.earlierCopies = append(df.earlierCopies, e.Name())
			continue
		}
		odd = append(odd, e.Name())
	}
	if len(odd) > notCarriedMany {
		df.note(Change{Kind: ChangeFileNotCarried, Field: newPicturesDir, Old: strings.Join(odd[:3], ", "), Count: len(odd)})
		return nil
	}
	for _, n := range odd {
		df.note(Change{Kind: ChangeFileNotCarried, Field: newPicturesDir, Old: n})
	}
	return nil
}

// isEarlierCopy: e is a file in pictures/ named as HOPS names its copies (a fingerprint and an ending HOPS uses).
func isEarlierCopy(e os.DirEntry) bool {
	m := pictureFileName.FindStringSubmatch(e.Name())
	return m != nil && e.Type().IsRegular() && mediaExt[pictureKindByExt(m[2])] == m[2]
}

// pictureKindByExt is the media type whose ending is ext ("" for none).
func pictureKindByExt(ext string) string {
	for m, e := range mediaExt {
		if e == ext {
			return m
		}
	}
	return ""
}

// snapshot records every file in the folders the upgrade removes, as read (seen).
func (df *DataFolder) snapshot() error {
	df.seen = map[string]string{}
	for _, files := range []map[string]*oldFile{df.icons, df.bgFiles, df.attic} {
		for _, f := range files {
			df.seen[f.rel] = f.sha
		}
	}
	for _, b := range df.backups {
		for _, f := range b.staged {
			df.seen[f.rel] = f.sha
		}
	}
	for _, root := range []string{oldIconsDir, oldBackgroundsDir, oldAtticDir, oldBackupsDir + "/" + oldStagedImages} {
		err := filepath.WalkDir(filepath.Join(df.dir, filepath.FromSlash(root)), func(p string, d fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return failure(dataFolderUnreadable, "reading "+root, err)
			}
			if d.IsDir() {
				return nil
			}
			rel, _ := filepath.Rel(df.dir, p)
			if rel = filepath.ToSlash(rel); df.seen[rel] == "" {
				df.seen[rel] = "" // listed by 2.3, and removed with its folder
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// notCarriedMany: more files than this in one folder that no released HOPS wrote are said in one line.
const notCarriedMany = 10

// listUnknown lists by name every file or folder in the parts of the data folder this phase reads that no
// released HOPS wrote there (marks beside a backup, a compressed backup, a file put there by hand, a
// leftover): it isn't carried, and that is said (R2), one line each, or one line for many. HOPS's own temporary
// files are never listed (ownTemps): those this start's sweep removes (isOwnBackupTemp, sweptStagingNames) would be
// named after they are gone, and one the sweep can't remove is said by the sweep (TempsLeft); those in the attic go
// with it.
func (df *DataFolder) listUnknown() error {
	swept := sweptStagingNames(df.dir)
	known := map[string]bool{}
	for _, b := range df.backups {
		known[b.name] = true
	}
	type check struct {
		rel string
		ok  func(e os.DirEntry) bool
	}
	isDir := func(e os.DirEntry) bool { return e.IsDir() }
	checks := []check{
		{"", func(e os.DirEntry) bool {
			// pictures/ is HOPS's own name, read on its own (readNewPictures; review r2, N1); reports/ holds the
			// reports of upgrades and restores (round 29), which the upgrade leaves where they are.
			return releasedTopNames[e.Name()] || swept[e.Name()] || strings.HasPrefix(e.Name(), outsideTempPrefix) ||
				(isDir(e) && (e.Name() == newPicturesDir || e.Name() == ReportsFolder))
		}},
		{oldAtticDir, func(e os.DirEntry) bool {
			return (isDir(e) && (e.Name() == oldIconsDir || e.Name() == oldBackgroundsDir)) || e.Name() == oldAtticIndex ||
				(e.Type().IsRegular() && isOwnTemp(oldAtticDir, e.Name()))
		}},
		{oldBackupsDir, func(e os.DirEntry) bool {
			n := e.Name()
			switch {
			case isOwnBackupTemp(n):
				return true // swept by this start (an earlier try's work copy, upgradePrintWork, is removed by this try)
			case isDir(e):
				return n == oldStagedImages
			case n == oldNoticesFile, known[n]:
				return true
			}
			b, isRecord := strings.CutSuffix(n, oldImageRecord)
			return isRecord && known[b]
		}},
		{oldBackupsDir + "/" + oldStagedImages, func(e os.DirEntry) bool { return isDir(e) && known[e.Name()] }},
	}
	for _, kind := range []string{oldIconsDir, oldBackgroundsDir} {
		checks = append(checks, check{oldAtticDir + "/" + kind, func(e os.DirEntry) bool {
			return e.Type().IsRegular() && isSHA256(e.Name())
		}})
	}
	for _, b := range df.backups {
		staged := oldBackupsDir + "/" + oldStagedImages + "/" + b.name
		checks = append(checks, check{staged, func(e os.DirEntry) bool {
			return isDir(e) && (e.Name() == oldIconsDir || e.Name() == oldBackgroundsDir)
		}})
		for _, kind := range []string{oldIconsDir, oldBackgroundsDir} {
			checks = append(checks, check{staged + "/" + kind, func(e os.DirEntry) bool { return e.Type().IsRegular() }})
		}
	}
	for _, c := range checks {
		entries, _, err := df.list(c.rel)
		if err != nil {
			return err
		}
		var odd []string
		for _, e := range entries {
			if !c.ok(e) {
				odd = append(odd, e.Name())
			}
		}
		if len(odd) > notCarriedMany {
			df.note(Change{Kind: ChangeFileNotCarried, Field: c.rel, Old: strings.Join(odd[:3], ", "), Count: len(odd)})
			continue
		}
		for _, n := range odd {
			df.note(Change{Kind: ChangeFileNotCarried, Field: c.rel, Old: n})
		}
	}
	return nil
}

// readRecord reads a backup's record of the picture versions it uses. None (a HOPS 2 backup, a plain
// database added from a file) or one that can't be used: the backup keeps every old version (as the
// released attic did, keeping every version such a backup might use), listed.
func (df *DataFolder) readRecord(b *oldBackup) error {
	var rec struct {
		Version    int               `json:"version"`
		Images     map[string]string `json:"images"`
		Unresolved []string          `json:"unresolved"`
	}
	rel := oldBackupsDir + "/" + b.name + oldImageRecord
	there, err := df.readJSON(rel, &rec)
	var f *Failure
	switch {
	case errors.As(err, &f) && there && isJSONError(f.Err):
		// A record a release would itself have called damaged: the backup keeps every old version (listed),
		// never a failure that only deleting the file by hand could get past (tenet 9).
		b.recordWhy = reasonRecordUnreadable
		return nil
	case err != nil:
		return err
	case !there:
		b.recordWhy = reasonNoRecord
		return nil
	}
	if rec.Version < 1 {
		b.recordWhy = reasonRecordUnreadable
		return nil
	}
	b.record = map[string]string{}
	for k, h := range rec.Images {
		kind, name, _ := strings.Cut(k, "/")
		if (kind != oldIconsDir && kind != oldBackgroundsDir) || name == "" || strings.ContainsAny(name, `/\`) || !isSHA256(h) {
			b.record, b.recordWhy = nil, reasonRecordUnreadable
			return nil
		}
		b.record[k] = h
	}
	// Names the backup used whose version the release couldn't tell (missing, or several): each keeps every
	// version HOPS has of it (Finish), said.
	for _, k := range rec.Unresolved {
		kind, name, _ := strings.Cut(k, "/")
		if (kind != oldIconsDir && kind != oldBackgroundsDir) || name == "" || strings.ContainsAny(name, `/\`) {
			b.record, b.unresolved, b.recordWhy = nil, nil, reasonRecordUnreadable
			return nil
		}
		b.unresolved = append(b.unresolved, k)
	}
	return nil
}

// computerZone is the computer's zone as hopstime reads it ("" when none is known); zoneForTest replaces it
// in a test (nil in HOPS).
func computerZone() string {
	if zoneForTest != nil {
		return zoneForTest()
	}
	z, _ := hopstime.ComputerZone()
	return z
}

var zoneForTest func() string

// versionsOf is every version HOPS has of the picture key ("<kind>/<name>") that backup b used: the one in
// use, the one that came with it, and the attic's (every attic version of its kind when the attic's list
// couldn't be read).
func (df *DataFolder) versionsOf(b *oldBackup, key string) []*oldFile {
	kind, name, _ := strings.Cut(key, "/")
	seen := map[string]bool{}
	var out []*oldFile
	add := func(f *oldFile) {
		if f != nil && !seen[f.sha] {
			seen[f.sha] = true
			out = append(out, f)
		}
	}
	if kind == oldBackgroundsDir {
		add(df.bgFiles[name])
	} else {
		add(df.icons[name])
	}
	add(b.staged[key])
	for _, h := range append(append([]string(nil), df.atticNames[key]...), df.atticUnknown[kind]...) {
		add(df.attic[kind+"/"+h])
	}
	if df.atticIndexDamaged {
		for _, k := range sortedKeys(df.attic) {
			if strings.HasPrefix(k, kind+"/") {
				add(df.attic[k])
			}
		}
	}
	return out
}

// damaged: err is readJSON's failure for a file that is there and could be read, but isn't what HOPS wrote.
func damaged(err error) bool {
	var f *Failure
	return errors.As(err, &f) && isJSONError(f.Err)
}

func isJSONError(err error) bool {
	var syn *json.SyntaxError
	var typ *json.UnmarshalTypeError
	return errors.As(err, &syn) || errors.As(err, &typ) || errors.Is(err, io.ErrUnexpectedEOF)
}

// readStaged fingerprints the pictures that came with an added backup (backups/.images/<backup>/<kind>/).
func (df *DataFolder) readStaged(b *oldBackup) error {
	for _, kind := range []string{oldIconsDir, oldBackgroundsDir} {
		rel := oldBackupsDir + "/" + oldStagedImages + "/" + b.name + "/" + kind
		entries, _, err := df.list(rel)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if !e.Type().IsRegular() {
				continue
			}
			f, err := df.fingerprint(rel + "/" + e.Name())
			if err != nil {
				return err
			}
			if b.staged == nil {
				b.staged = map[string]*oldFile{}
			}
			b.staged[kind+"/"+e.Name()] = f
		}
	}
	return nil
}

// versionFor is the file holding the version h of kind/name that backup b recorded: the picture in use
// now, the one that came with the backup, or the attic's.
func (df *DataFolder) versionFor(b *oldBackup, key, h string) *oldFile {
	kind, name, _ := strings.Cut(key, "/")
	if df.liveHas(kind, name, h) {
		if kind == oldBackgroundsDir {
			return df.bgFiles[name]
		}
		return df.icons[name]
	}
	if f, ok := b.staged[key]; ok && f.sha == h {
		return f
	}
	return df.attic[kind+"/"+h]
}

// String names the folder (for a test's failure message).
func (df *DataFolder) String() string { return fmt.Sprintf("data folder %s", df.dir) }
