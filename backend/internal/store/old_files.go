package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Old files HOPS no longer uses (phase 3.6e; review 3.6c list L2; 3.6c dispatch item 10). The upgrade removes the old
// data folder's files once their data is in the database (tidyOldFiles); one it couldn't delete, or kept where it was
// (its copy couldn't be checked), is a line of the upgrade's report that sends the admin to Settings › Backups, where
// it is listed under OldFilesHeading by its name and the folder it is in, with Delete. So is a temporary copy of a
// picture from another website that HOPS couldn't remove (outsideTempPrefix). HOPS never deletes them by itself from
// this list: Delete is the admin's.
//
// Which files: the released HOPS's own names (datafolder.go), wherever they still are, and only while nothing reads
// them. A dev build's batch-3 switch keeps the old code running on them (keepOldFiles: the old database package's
// backup manager on hops-old.db reads attic/, backups/.notices.json, backups/.images/ and the backups' .images.json
// records; the api's /icons/ and /backgrounds/ addresses, Settings › Icons and › Backgrounds' old handlers and
// backgrounds.json are read by the old code too), so there only the temporary copies are listed, until phase 3.12
// removes the switch and that code.

// OldFile is one old file (or an empty old folder) in the data folder.
// Sent as it is in Settings › Backups' list (BackupLeftovers.OldFiles).
type OldFile struct {
	// Path: in the data folder, with forward slashes ("icons/router.png"): what Delete names.
	Path string `json:"path"`
	// Name: its own name ("router.png").
	Name string `json:"name"`
	// In: the folder it is in, in the data folder ("icons"; "" for the data folder itself).
	In string `json:"in"`
	// Folder: an empty folder (a folder's files are listed, never the folder holding them).
	Folder bool  `json:"folder,omitempty"`
	Bytes  int64 `json:"size"`
	// SizeUnknown: its size couldn't be read (Bytes is then 0); it is still listed, with Delete.
	SizeUnknown bool `json:"sizeUnknown,omitempty"`
	// Link: a link inside an old folder (review 3.6e fixes G2): listed as a link, never followed; Delete removes only
	// the link, as the upgrade's clean-up does, never what it points to.
	Link bool `json:"link,omitempty"`
	// Unreachable: an old folder at the top of the data folder that is a link HOPS can't follow now (review 3.6e fixes
	// G4), and why (review 3.6e-g H7): FolderAway, FolderDenied or FolderUnopened; "" otherwise. HOPS can't list the
	// old files in it, and the link is never offered for Delete. UnreachableWords says it on the row.
	Unreachable      string `json:"unreachable,omitempty"`
	UnreachableWords string `json:"unreachableWords,omitempty"`
	// OwnCopy: for a file in one of the old picture folders, whether HOPS holds a sound copy of the same picture
	// (review 3.6e F3): OwnCopyNone or OwnCopyUnread when the file may be the only copy of a picture, "" otherwise.
	OwnCopy string `json:"ownCopy,omitempty"`
	// Picture: which kind of picture the file is ("icon", "background", or "picture" for one an old backup kept), for
	// a file that may be the only copy of one (OwnCopy set; review 3.6e fixes G1); "" otherwise.
	Picture string `json:"picture,omitempty"`
	// Ext: the ending a row marked "may be the only copy" (OwnCopyNone) gets when downloaded: its picture kind's ("png").
	Ext string `json:"ext,omitempty"`
	// PictureName: for an icon or background marked "may be the only copy" (OwnCopyNone), the name HOPS knows its picture
	// by ("Router"), from HOPS's own list (oldPictureName); "" when HOPS knows none (owner, 2026-12-10, review 3.6e-h J1:
	// a released HOPS saved the file under a code, its name only in the database). Its row shows it, and its download is
	// named after it (hopstime.OldPictureDownload); with none, the page says to rename it after uploading it.
	PictureName string `json:"pictureName,omitempty"`
}

// The OwnCopy values (review 3.6e F3). The upgrade keeps an old picture file where it was when HOPS's own copy is
// missing or damaged, or the file changed or couldn't be read (ChangeCopyUnchecked); such a file may be the only copy
// of a picture the admin uploaded, so the list never calls it something that only takes disk space. The list checks
// each one itself (its bytes against HOPS's own copy), so it says the same as the upgrade's report line, also after
// the report is dismissed.
const (
	// OwnCopyNone: HOPS has no sound copy of this file's picture.
	OwnCopyNone = "none"
	// OwnCopyUnread: the file couldn't be read, so HOPS can't tell whether it has its own copy.
	OwnCopyUnread = "unread"
)

// oldPictureKinds are the old folders that hold pictures, and the kind of picture each holds.
var oldPictureKinds = []struct{ dir, kind string }{
	{oldIconsDir, "icon"}, {oldBackgroundsDir, "background"}, {oldAtticDir, "picture"},
	{oldBackupsDir + "/" + oldStagedImages, "picture"},
}

// oldPictureKindOf is the kind of picture the old picture folder rel is in holds ("icon", "background", "picture"
// for one only an older backup used), "" outside them: the one table the list, Download and the report's lines read.
func oldPictureKindOf(rel string) string {
	for _, k := range oldPictureKinds {
		if strings.HasPrefix(rel, k.dir+"/") {
			return k.kind
		}
	}
	return ""
}

// oldFileRoots are the released HOPS's files and folders the upgrade removes (tidyOldFiles' roots).
var oldFileRoots = []string{oldBackgroundsList, oldIconsDir, oldBackgroundsDir, oldAtticDir,
	oldBackupsDir + "/" + oldNoticesFile, oldBackupsDir + "/" + oldStagedImages}

// Test seam (tenet 2: nil, and doing nothing, unless a test sets it): oldFilesInUseForTest stands in for keepOldFiles,
// so the store's tests (which run as a release build) can check a dev build's list too.
var oldFilesInUseForTest func() bool

// oldFilesInUse: the old code still reads the old data folder's files (a dev build's batch-3 switch).
func oldFilesInUse() bool {
	if oldFilesInUseForTest != nil {
		return oldFilesInUseForTest()
	}
	return keepOldFiles
}

// oldFilesFailed: the old files couldn't be looked for (the page's can't-load message, never "none").
// It names HOPS (review 3.6e F5: no "its" with nothing before it) and says HOPS's one data-folder sentence.
const oldFilesFailed = "HOPS couldn't look in its data folder for the old files it no longer uses. " +
	plainerr.DataFolderCheckSentence + ", then click Retry"

// OldFiles lists the old files, sorted by path. A folder or file that can't be looked at is an error (couldn't check),
// never a shorter list.
func (s *BackupService) OldFiles(ctx context.Context) ([]OldFile, error) {
	var out []OldFile
	found, err := filepath.Glob(filepath.Join(s.dataDir, outsideTempPrefix+"*")) // a fixed pattern: no bad-pattern error
	if err != nil {
		return nil, failure(oldFilesFailed, "looking for temporary copies", err)
	}
	for _, p := range found {
		f, err := s.oldFileAt(filepath.Base(p))
		if err != nil {
			return nil, err
		}
		if f != nil {
			out = append(out, *f)
		}
	}
	if !oldFilesInUse() {
		for _, root := range oldFileRoots {
			if err := ctx.Err(); err != nil {
				return nil, failure(oldFilesFailed, "looking for the old files", err)
			}
			got, err := s.oldFilesUnder(root)
			if err != nil {
				return nil, err
			}
			out = append(out, got...)
		}
		records, err := filepath.Glob(filepath.Join(s.dataDir, oldBackupsDir, "*"+oldImageRecord))
		if err != nil {
			return nil, failure(oldFilesFailed, "looking for the backups' old picture records", err)
		}
		for _, p := range records {
			f, err := s.oldFileAt(oldBackupsDir + "/" + filepath.Base(p))
			if err != nil {
				return nil, err
			}
			if f != nil {
				out = append(out, *f)
			}
		}
	}
	dropped, err := s.droppedByUpgrade(ctx)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for i := range out {
		if err := ctx.Err(); err != nil {
			return nil, failure(oldFilesFailed, "checking HOPS's own copies of the old pictures", err)
		}
		if err := s.ownCopyOf(ctx, &out[i], dropped, seen); err != nil {
			return nil, err
		}
	}
	s.oldFacts.keepOnly(seen)
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

// ownCopyOf fills in f's Picture and OwnCopy when f may be the only copy of a picture (review 3.6e F3, fixes G1): a
// plain file in one of the old picture folders (never HOPS's own list of deleted pictures, attic/index.json) whose bytes
// are a picture HOPS takes (pictureKind, the upgrade's and the door's own test), that HOPS holds no sound copy of (a
// picture with the same bytes, whose file in pictures/ holds exactly those bytes), and that no line of the upgrade's
// report called "not kept" (dropped). A file HOPS can't read may be one too (OwnCopyUnread). Anything else (a file that
// isn't a picture, one the report said wasn't kept) only takes disk space, as its line says.
func (s *BackupService) ownCopyOf(ctx context.Context, f *OldFile, dropped, seen map[string]bool) error {
	if f.Folder || f.Link || f.Unreachable != "" || f.Path == oldAtticDir+"/"+oldAtticIndex || dropped[f.Path] {
		return nil
	}
	kind := oldPictureKindOf(f.Path)
	if kind == "" {
		return nil
	}
	// Only a plain file is read, as the upgrade's clean-up reads only those (review 3.6e fixes G2): a pipe or a device
	// is never opened (opening one can wait for ever, and the whole page with it).
	p := filepath.Join(s.dataDir, filepath.FromSlash(f.Path))
	info, err := os.Lstat(p)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil // gone meanwhile
	case err == nil && !info.Mode().IsRegular():
		return nil
	}
	var sha, media string
	if err == nil {
		sha, media, err = s.oldFacts.of(p, info, seen)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil // gone meanwhile
	}
	if err != nil {
		f.Picture, f.OwnCopy = kind, OwnCopyUnread
		return nil
	}
	if media == "" {
		return nil // not a picture HOPS takes: only disk space, as the upgrade said of it
	}
	var stored string
	err = s.db.QueryRowContext(ctx, `SELECT media_type FROM picture_files WHERE sha256 = ?`, sha).Scan(&stored)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return failure(oldFilesFailed, "checking HOPS's own copy of "+f.Path, err)
	default:
		own := filepath.Join(s.dataDir, newPicturesDir, fileName(sha, stored))
		if oi, err := os.Stat(own); err == nil && oi.Mode().IsRegular() {
			if got, _, err := s.oldFacts.of(own, oi, seen); err == nil && got == sha {
				return nil // HOPS's own copy is sound
			}
		}
		// HOPS's copy is missing or damaged, but its list still names the picture: the upgrade brought it in.
		if f.PictureName, err = s.oldPictureName(ctx, kind, sha); err != nil {
			return failure(oldFilesFailed, "reading the name of "+f.Path, err)
		}
	}
	f.Picture, f.OwnCopy, f.Ext = kind, OwnCopyNone, mediaExt[media]
	return nil
}

// oldPictureName is the name HOPS knows the picture with fingerprint sha by, as kind ("icon" or "background"): the name
// of the icon or background of yours that uses it, which the upgrade gave it from the old data's own name (owner,
// 2026-12-10, review 3.6e-h J1). "" when none of yours uses it (the upgrade didn't bring it in, or it was deleted since),
// or when nothing of the name is left for a file name (hopstime.OldPictureStem): the download then keeps the file's own
// name, and the page says to rename the picture after uploading it. One icon (background) per picture: the lists keep
// each picture once.
func (s *BackupService) oldPictureName(ctx context.Context, kind, sha string) (string, error) {
	table := map[string]string{"icon": "icons", "background": "backgrounds"}[kind]
	if table == "" {
		return "", nil
	}
	var name string
	err := s.db.QueryRowContext(ctx, `SELECT name FROM `+table+` WHERE picture_sha256 = ?`, sha).Scan(&name)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", nil
	case err != nil:
		return "", err
	case hopstime.OldPictureStem(name) == "":
		return "", nil
	}
	return name, nil
}

// oldFileFacts is what reading a file told: its fingerprint and the kind of picture it is, as it was at its size and
// modification time.
type oldFileFacts struct {
	size       int64
	mod        time.Time
	sha, media string
}

// factsMemo remembers each old file's oldFileFacts (and of HOPS's own copy it was checked against) by its path, size and
// modification time (review 3.6e fixes G3): Settings › Backups reads its list on opening, on each return to the window
// and after each Delete, and on a Pi Zero reading every old picture again each time would take seconds. A file whose
// size or modification time changed is read again; one no longer listed is forgotten.
type factsMemo struct {
	mu sync.Mutex
	m  map[string]oldFileFacts
}

// of is p's fingerprint and picture kind (info is p's, just looked at), remembered or read; seen notes p.
func (m *factsMemo) of(p string, info fs.FileInfo, seen map[string]bool) (sha, media string, err error) {
	seen[p] = true
	m.mu.Lock()
	ff, ok := m.m[p]
	m.mu.Unlock()
	if ok && ff.size == info.Size() && ff.mod.Equal(changeMark(info)) {
		return ff.sha, ff.media, nil
	}
	sha, media, _, err = readFingerprint(p)
	if err != nil {
		return "", "", err
	}
	m.mu.Lock()
	if m.m == nil {
		m.m = map[string]oldFileFacts{}
	}
	m.m[p] = oldFileFacts{size: info.Size(), mod: changeMark(info), sha: sha, media: media}
	m.mu.Unlock()
	return sha, media, nil
}

// keepOnly forgets every file not in seen.
func (m *factsMemo) keepOnly(seen map[string]bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for p := range m.m {
		if !seen[p] {
			delete(m.m, p)
		}
	}
}

// droppedByUpgrade are the old files a line of an upgrade's report (or a later start's) says the upgrade chose not to
// keep (review 3.6e fixes G1): one it couldn't delete afterwards ("HOPS never uses it again"), and a file of the old
// icons or backgrounds folder that "wasn't kept. Nothing to do". Read so the list says what those lines say. A report
// the admin dismissed says nothing any more: its files are then judged by their bytes alone, so a picture HOPS has no
// copy of is marked, never the other way round.
func (s *BackupService) droppedByUpgrade(ctx context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	err := eachRow(ctx, s.db, `SELECT kind, coalesce(field, ''), coalesce(reason, ''), old_value FROM upgrade_changes
  WHERE old_kind = ? AND kind IN (?, ?)`, func(sc scanner) error {
		var kind, field, reason, old string
		if err := sc.Scan(&kind, &field, &reason, &old); err != nil {
			return err
		}
		switch {
		case kind == ChangeOldFileNotRemoved:
			out[old] = true
		case reason != reasonNotAFile: // ChangeFileNotKept: its Old is a name in the folder its Field names
			out[field+"/"+old] = true
		}
		return nil
	}, valueKindText, ChangeOldFileNotRemoved, ChangeFileNotKept)
	if err != nil {
		return nil, failure(oldFilesFailed, "reading what the upgrade's report says of the old files", err)
	}
	return out, nil
}

// oldFileAt is the old file at rel, nil when it isn't there (gone meanwhile) or is a folder.
func (s *BackupService) oldFileAt(rel string) (*OldFile, error) {
	info, err := os.Lstat(filepath.Join(s.dataDir, filepath.FromSlash(rel)))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, failure(oldFilesFailed, "reading "+rel, err)
	case info.IsDir():
		return nil, nil
	}
	f := oldFileOf(rel, false)
	f.Bytes = info.Size()
	return &f, nil
}

func oldFileOf(rel string, folder bool) OldFile {
	in := path.Dir(rel)
	if in == "." {
		in = ""
	}
	return OldFile{Path: rel, Name: path.Base(rel), In: in, Folder: folder}
}

// oldTopFolders are the old roots that are folders at the top of the data folder: one may be a link to a folder on
// another disk (review 3.6e F11), listed and deleted through the link, which itself is never deleted.
var oldTopFolders = []string{oldIconsDir, oldBackgroundsDir, oldAtticDir}

// oldFilesUnder lists the files under root (a file or a folder), and each folder in it with nothing in it. An old
// folder at the top of the data folder that is a link to a folder (on another disk, say: review 3.6e F11) is listed
// through the link, as DeleteOldFile deletes through it; one whose folder HOPS can't reach now is one row saying so
// (review 3.6e fixes G4). A link inside an old folder is listed as a link (G2).
func (s *BackupService) oldFilesUnder(root string) ([]OldFile, error) {
	base := filepath.Join(s.dataDir, filepath.FromSlash(root))
	info, err := os.Lstat(base)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, failure(oldFilesFailed, "reading "+root, err)
	}
	walkFrom := base
	// The one row for a linked old folder HOPS can't follow, by why: can't reach is never "nothing there" (R2).
	unreachable := func(err error) []OldFile {
		why := unreachableWhy(err)
		return []OldFile{{Path: root, Name: root, Unreachable: why, UnreachableWords: oldFolderRowWords[why]}}
	}
	if info.Mode()&fs.ModeSymlink != 0 && slices.Contains(oldTopFolders, root) {
		t, err := os.Stat(base)
		switch {
		case err != nil: // the place it names isn't there now, HOPS may not look, or the link loops
			return unreachable(err), nil
		case t.IsDir():
			walkFrom = base + string(filepath.Separator) // a trailing separator: WalkDir walks the folder the link names
		}
	}
	var out []OldFile
	var linkedUnread error // the folder a linked old folder names couldn't be read (review 3.6e-g H7)
	err = filepath.WalkDir(walkFrom, func(p string, d fs.DirEntry, err error) error {
		p = filepath.Clean(p)
		rel, _ := filepath.Rel(s.dataDir, p) // p is under s.dataDir
		rel = filepath.ToSlash(rel)
		linkedTop := p == base && walkFrom != base
		if err != nil {
			if linkedTop {
				linkedUnread = err
				return filepath.SkipAll
			}
			return failure(oldFilesFailed, "reading "+rel, err)
		}
		if d.IsDir() {
			entries, err := os.ReadDir(p)
			if err != nil && linkedTop {
				linkedUnread = err
				return filepath.SkipAll
			}
			if err != nil {
				return failure(oldFilesFailed, "reading "+rel, err)
			}
			if len(entries) == 0 && !(p == base && walkFrom != base) { // a linked folder left empty is the admin's link
				out = append(out, oldFileOf(rel, true))
			}
			return nil
		}
		f := oldFileOf(rel, false)
		if d.Type()&fs.ModeSymlink != 0 {
			f.Link = true // never followed: Delete removes only the link
			out = append(out, f)
			return nil
		}
		if info, err := d.Info(); err != nil {
			f.SizeUnknown = true
		} else {
			f.Bytes = info.Size()
		}
		out = append(out, f)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if linkedUnread != nil {
		return unreachable(linkedUnread), nil
	}
	return out, nil
}

// The reasons a linked old folder can't be followed (review 3.6e-g H7), each said truly: the place it names isn't
// there now (a disk that isn't connected), HOPS isn't allowed to open it, or anything else (a link that loops, say).
const (
	FolderAway     = "away"
	FolderDenied   = "denied"
	FolderUnopened = "other"
)

// unreachableWhy is why err kept HOPS from following a linked old folder.
func unreachableWhy(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return FolderAway
	case errors.Is(err, fs.ErrPermission):
		return FolderDenied
	}
	return FolderUnopened
}

// oldFolderRowWords is what the list's row for a linked old folder HOPS can't follow says, by why (OldFile.UnreachableWords).
// A link HOPS can't open for any other reason (a link to itself, say) is the link's fault, not the data folder's, so
// its advice is to check where the link points (review 3.6e-h J3).
var oldFolderRowWords = map[string]string{
	FolderAway:     "HOPS can't list the old files in it: check that the disk it is on is connected, then reload the page",
	FolderDenied:   "HOPS isn't allowed to open the folder this links to, so its old files can't be listed: let HOPS read that folder, then reload the page",
	FolderUnopened: "HOPS can't open the folder this links to (a link to itself, say), so its old files can't be listed: check where the link points, then reload the page",
}

// OldFolderUnreachableError is ErrOldFolderUnreachable with why (review 3.6e-g H7). It never unwraps to its cause, so a
// place that isn't there is never taken for a file already gone.
type OldFolderUnreachableError struct {
	Why string
	Err error
}

func (e *OldFolderUnreachableError) Error() string {
	if e.Err == nil {
		return ErrOldFolderUnreachable.Error() + " (" + e.Why + ")"
	}
	return ErrOldFolderUnreachable.Error() + " (" + e.Why + "): " + e.Err.Error()
}
func (e *OldFolderUnreachableError) Is(target error) bool { return target == ErrOldFolderUnreachable }

// OldFolderUnreachableAnswer is Delete's (or, download, Download's) answer when the old folder a file is in is a link
// HOPS can't follow now, said by why: "connect the disk" only when the place isn't there.
func OldFolderUnreachableAnswer(err error, download bool) string {
	why := FolderAway
	var u *OldFolderUnreachableError
	if errors.As(err, &u) {
		why = u.Why
	}
	// The page puts the file's name and folder in the lead ("Couldn't delete "x.png" in the folder icons in HOPS's data
	// folder: that folder links to …"); "Couldn't download" already says nothing was downloaded (review 3.6e-h J6).
	a := actDelete
	may := "change"
	if download {
		a, may = actDownload, "read"
	}
	lead := "Couldn't " + a.verb + " the file: "
	next := ", then click " + a.button + " on its row again."
	after := ""
	if a.keeps {
		after = ", so the file is still there"
	}
	switch why {
	case FolderDenied:
		return lead + "HOPS isn't allowed to open the folder that folder links to" + after + ". Let HOPS " + may + " it" + next
	case FolderUnopened:
		return lead + "HOPS can't open the folder that folder links to" + after + ". Check where the link points" + next
	}
	return lead + "that folder links to a disk HOPS can't reach" + after + ". Check that the disk is connected" + next
}

// isOldFilePath: rel (forward slashes, as OldFiles gives it) is a path OldFiles may list: a temporary copy at the top of
// the data folder, or (while nothing reads them) a file or folder in one of the old roots or a backup's old record.
func isOldFilePath(rel string) bool {
	if rel == "" || strings.Contains(rel, "\\") || path.Clean(rel) != rel || path.IsAbs(rel) || rel == "." ||
		rel == ".." || strings.HasPrefix(rel, "../") {
		return false
	}
	if !strings.Contains(rel, "/") && strings.HasPrefix(rel, outsideTempPrefix) {
		return true
	}
	if oldFilesInUse() {
		return false
	}
	for _, root := range oldFileRoots {
		if rel == root || strings.HasPrefix(rel, root+"/") {
			return true
		}
	}
	dir, name := path.Split(rel)
	return dir == oldBackupsDir+"/" && strings.HasSuffix(name, oldImageRecord) && name != oldImageRecord
}

// ErrOldFolderNotEmpty: an old folder listed as empty now has something in it, so Delete left it (review 3.6e fixes
// G6); its files are listed one by one.
var ErrOldFolderNotEmpty = errors.New("that old folder now has files in it")

// DeleteOldFile deletes one listed old file, or an empty old folder, then each old folder it leaves empty. One already
// gone is done: nil, so the page just drops its row (review 3.6e F7; never a red alert for what the admin wanted).
// A folder that now has something in it is ErrOldFolderNotEmpty; anything else (a path OldFiles never lists) is
// ErrNoLeftover.
func (s *BackupService) DeleteOldFile(_ context.Context, rel string) error {
	if !isOldFilePath(rel) {
		return ErrNoLeftover
	}
	root, name, top, err := s.oldFileRoot(rel, actDelete)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // already gone, its folder too
	}
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }() // only looked at and removed through
	info, err := root.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil // already gone: what Delete was for
	case err != nil:
		return failure(actDelete.failed("HOPS couldn't read it", s.linkedTop(rel)), "finding "+rel, err)
	case info.Mode()&fs.ModeSymlink != 0 && slices.Contains(oldTopFolders, rel):
		return ErrNoLeftover // an old folder at the top that is a link is the admin's (review 3.6e fixes G4): never deleted
	case info.IsDir():
		f, err := root.Open(name)
		if err != nil {
			return failure(actDelete.failedOf("folder", "HOPS couldn't read it", s.linkedTop(rel)), "reading "+rel, err)
		}
		entries, err := f.ReadDir(1)
		_ = f.Close() // only read
		if err != nil && !errors.Is(err, io.EOF) {
			return failure(actDelete.failedOf("folder", "HOPS couldn't read it", s.linkedTop(rel)), "reading "+rel, err)
		}
		if len(entries) > 0 {
			return ErrOldFolderNotEmpty // something is in it now: its files are listed one by one
		}
	}
	// Anything else that isn't a folder (a file, a link, a pipe) is removed as the upgrade's clean-up removes it: a link
	// as a link (review 3.6e fixes G2), and nothing is opened.
	if h := s.hook(); h.Remove != nil {
		err = h.Remove(filepath.Join(s.dataDir, filepath.FromSlash(rel)))
	} else {
		err = root.Remove(name)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil // gone meanwhile: what Delete was for
	}
	if err != nil {
		thing := "file"
		if info.IsDir() {
			thing = "folder"
		}
		return failure(actDelete.failedOf(thing, deleteRefused(err), s.linkedTop(rel)), "deleting "+rel, err)
	}
	// The old folders it leaves empty go too (each is HOPS's old folder, never the data folder or the backups folder),
	// inside the root it was deleted through; then the old folder at the top, unless it is a link (to another disk:
	// the link stays).
	for dir := path.Dir(rel); dir != "." && dir != oldBackupsDir && isOldFilePath(dir); dir = path.Dir(dir) {
		if dir == top {
			if !s.removedTopOldFolder(top) {
				break // not empty, a link, or it can't be removed: a real folder is then listed as one with nothing in it
			}
			continue
		}
		if root.Remove(filepath.FromSlash(strings.TrimPrefix(dir, top+"/"))) != nil {
			break // not empty, or it can't be removed: then it is listed as a folder with nothing in it
		}
	}
	return nil
}

// ErrOldFolderUnreachable: the old folder a file is in is a link to a place HOPS can't reach now (a disk that isn't
// connected; review 3.6e fixes G4), so the file couldn't be deleted. Can't reach is never "already gone".
var ErrOldFolderUnreachable = errors.New("the old folder the file is in is a link to a place HOPS can't reach")

// oldFileAct is what is being done to an old file (Delete or Download), in the words a failure says it with (review
// 3.6e-g H3): the step they share never says "delete" of a download. keeps says the effect worth saying after why
// (Delete's "the file is still there"; "Couldn't download" already says nothing was downloaded: review 3.6e-h J6).
type oldFileAct struct {
	verb   string
	keeps  bool // the failure says "so the file (folder) is still there"
	button string
}

var (
	actDelete   = oldFileAct{"delete", true, database.DeleteButton}
	actDownload = oldFileAct{"download", false, database.DownloadButton}
)

// failed is a's failure for why, with what to check and the row's button to try again: "couldn't delete the file: HOPS
// couldn't delete it, so the file is still there. Check that …, then click … on its row again". What to check is HOPS's
// one data-folder sentence, or, for a file in an old folder that is a link (linked), the folder that folder links to: the
// file isn't in the data folder (review 3.6e-h J4).
func (a oldFileAct) failed(why string, linked bool) string { return a.failedOf("file", why, linked) }

// failedOf is failed said of thing: "file", or "folder" for an empty old folder (review 3.6e-j L3), so the page's lead
// ("Couldn't delete the folder") and the store's words are one. A linked old folder's place is said as the row's 409
// says it, "the folder that folder links to" (review 3.6e-j L6).
func (a oldFileAct) failedOf(thing, why string, linked bool) string {
	check := plainerr.DataFolderCheckSentence
	if linked {
		check = "Check that HOPS can use the folder that folder links to"
	}
	after := ""
	if a.keeps {
		after = ", so the " + thing + " is still there"
	}
	return "couldn't " + a.verb + " the " + thing + ": " + why + after + ". " + check + ", then click " + a.button + " on its row again"
}

// deleteRefused is why removing a file failed, in plain words (review 3.6e-h J4): HOPS wasn't allowed to, or the
// removal failed for another reason.
func deleteRefused(err error) string {
	if errors.Is(err, fs.ErrPermission) {
		return "HOPS wasn't allowed to delete it"
	}
	return "HOPS couldn't delete it"
}

// linkedTop: rel is in an old folder at the top of the data folder that is a link (to another disk, say).
func (s *BackupService) linkedTop(rel string) bool {
	top, _, nested := strings.Cut(rel, "/")
	if !nested {
		return false
	}
	info, err := os.Lstat(filepath.Join(s.dataDir, top))
	return err == nil && info.Mode()&fs.ModeSymlink != 0
}

// oldFileRoot opens the os.Root Delete (and Download) reach rel through, and rel's name in it: for a file in an old
// folder, that folder at the top of the data folder, which may be a link to another disk (the backups folder, say:
// review 3.6e F11), as the list reads it; for a file at the top, the data folder itself. Nothing outside the root is
// reached, even through a link in the path. fs.ErrNotExist when the top folder itself is gone; ErrOldFolderUnreachable
// when it is a link whose place can't be reached now. A failure is said in act's words.
func (s *BackupService) oldFileRoot(rel string, act oldFileAct) (root *os.Root, name, top string, err error) {
	top, inTop, nested := strings.Cut(rel, "/")
	rootDir, name := s.dataDir, filepath.FromSlash(rel)
	if nested {
		rootDir, name = filepath.Join(s.dataDir, top), filepath.FromSlash(inTop)
	}
	root, err = os.OpenRoot(rootDir)
	if err == nil {
		return root, name, top, nil
	}
	if !nested {
		return nil, "", top, failure(act.failed("HOPS couldn't open the data folder", false), "opening the data folder", err)
	}
	if info, lerr := os.Lstat(rootDir); lerr == nil && info.Mode()&fs.ModeSymlink != 0 {
		// Its words are OldFolderUnreachableAnswer's, by why (the api answers with those).
		why := unreachableWhy(err)
		return nil, "", top, &Failure{What: "c" + strings.TrimSuffix(OldFolderUnreachableAnswer(&OldFolderUnreachableError{Why: why}, act == actDownload), ".")[1:],
			Technical: "opening " + top + " (a link): " + err.Error(),
			Err:       &OldFolderUnreachableError{Why: why, Err: err}} // never fs.ErrNotExist: can't reach is not gone
	} else if errors.Is(lerr, fs.ErrNotExist) {
		return nil, "", top, fs.ErrNotExist
	}
	return nil, "", top, failure(act.failed("HOPS couldn't open that folder", false), "opening "+top, err)
}

// removedTopOldFolder removes an empty old folder at the top of the data folder, never a link (its folder may be on
// another disk, and the link is the admin's); false when it is still there.
func (s *BackupService) removedTopOldFolder(top string) bool {
	root, err := os.OpenRoot(s.dataDir)
	if err != nil {
		return false
	}
	defer func() { _ = root.Close() }() // only looked at and removed through
	info, err := root.Lstat(top)
	return err == nil && info.IsDir() && root.Remove(top) == nil
}

// keepOldPictureWords is how old icons or backgrounds that may be the only copy are kept (review 3.6e fixes G9): a file
// in HOPS's data folder can't be chosen from the admin's own computer, so it is downloaded first, from its row under
// OldFilesHeading, then added on its Settings page. Written once (tenet 12, R28): the report's lines use it, and the
// browser's Delete question its one-file words (KeepOldPicture). kind is an OldFile's Picture, "icon" or "background";
// a picture only an older backup used is said by OldBackupPictureRestore and its report lines instead (owner,
// 2026-12-10, review 3.6e-g H4).
func keepOldPictureWords(kind string, s some) string {
	dl := "first download " + s.it() + " (" + database.DownloadButton + " on " + s.pick("its row", "each one's row") + ")"
	files := s.pick("file", "files")
	if kind == "background" {
		return dl + ", then on Settings › Backgrounds click Upload backgrounds and choose the downloaded " + files
	}
	return dl + ", then on Settings › Icons click Upload icons and choose the downloaded " + files
}

// KeepOldPicture is keepOldPictureWords for one file, by its Picture kind: the browser's twin is KEEP_OLD_PICTURE
// (generated into wire.ts), for the Delete question of a row marked "may be the only copy".
var KeepOldPicture = map[string]string{
	"icon": keepOldPictureWords("icon", some{1}), "background": keepOldPictureWords("background", some{1}),
}

// renameOldPictureWords is what to do when HOPS doesn't know the name of an old icon or background that may be the only
// copy (OldFile.PictureName ""; one that changed or appeared during the upgrade never has one): its download keeps the
// file's own name, often the code a released HOPS saved it under, and Upload icons (backgrounds) names a picture after
// its file, so the admin renames it after uploading it (owner, 2026-12-10, review 3.6e-h J1, "a"). Written once (tenet
// 12): the report's lines (copyUncheckedWords) and the row's Delete question (RenameOldPicture) use it; the row's note
// and Download tip say it shorter. kind is "icon" or "background".
func renameOldPictureWords(kind string, s some) string {
	upload, page := "Upload icons", "Settings › Icons"
	if kind == "background" {
		upload, page = "Upload backgrounds", "Settings › Backgrounds"
	}
	return "HOPS doesn't know " + s.pick("its name", "their names") + ", so " + upload + " names " + s.it() + " after the " +
		s.pick("file", "files") + ": rename " + s.it() + " with " + s.pick("its", "their") + " Edit… on " + page
}

// RenameOldPicture is renameOldPictureWords for one file, by its Picture kind: the browser's twin is RENAME_OLD_PICTURE
// (generated into wire.ts), for the Delete question of a row whose picture's name HOPS doesn't know.
var RenameOldPicture = map[string]string{
	"icon": renameOldPictureWords("icon", some{1}), "background": renameOldPictureWords("background", some{1}),
}

// What an old picture file only an older backup used (in the folder of deleted pictures HOPS kept for backups, or with
// an added backup) means (owner, 2026-12-10, review 3.6e-g H4; shortened, review 3.6e-h): a restore of an older backup
// takes its pictures only from HOPS's own copies (restoredFolder; TestARestoreNeverTakesAPictureFromTheOldFolders), so
// the file changes nothing for it, and what used a picture HOPS has no copy of backupPictureShows. Written once: the
// report's lines (copyUncheckedWords) and the list's Delete question (OldBackupPictureRestore).
func backupPictureShows(s some) string {
	return s.pick("shows the plain icon or background in its place", "shows the plain icons or backgrounds in their place")
}

// OldBackupPictureRestore is the Delete question's words for an old picture file only an older backup used, by its
// OwnCopy (wire.ts: OLD_BACKUP_PICTURE_RESTORE): whether HOPS has its own copy doesn't change what the admin does, but
// only with no copy is the plain icon or background sure.
var OldBackupPictureRestore = map[string]string{
	OwnCopyNone: "Only an older backup used this picture. A restore never uses this file, so deleting it changes nothing: " +
		"restoring that backup " + backupPictureShows(some{1}) + " either way, and the restore's report says where",
	OwnCopyUnread: "Only an older backup used this picture. A restore never uses this file, so deleting it changes nothing for " +
		"a restore",
}

// OpenOldPicture opens an old picture file for its row's Download (review 3.6e fixes G9): a plain file in one of the old
// picture folders that the list may offer (isOldFilePath), reached through the same os.Root as Delete, so nothing
// outside the data folder (or a linked old folder's own place) is read, and never through a link. It answers the file,
// its kind of picture, the ending its download gets (its picture kind's), and the name HOPS knows its picture by, found
// from the file's own bytes as the list finds it ("" for none; review 3.6e-h J1). Anything else, a file that isn't a
// picture HOPS takes included, is ErrNoLeftover.
func (s *BackupService) OpenOldPicture(ctx context.Context, rel string) (*os.File, string, string, string, error) {
	if !isOldFilePath(rel) {
		return nil, "", "", "", ErrNoLeftover
	}
	// Only an icon or a background (owner, 2026-12-10, review 3.6e-g H4): a picture only an older backup used has no
	// Download, as a restore never takes a picture from it.
	kind := oldPictureKindOf(rel)
	if (kind != "icon" && kind != "background") || rel == oldAtticDir+"/"+oldAtticIndex {
		return nil, "", "", "", ErrNoLeftover
	}
	root, name, _, err := s.oldFileRoot(rel, actDownload)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, "", "", "", ErrNoLeftover
	}
	if err != nil {
		return nil, "", "", "", err
	}
	defer func() { _ = root.Close() }() // the file opened through it stays open
	info, err := root.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, "", "", "", ErrNoLeftover
	case err != nil:
		return nil, "", "", "", failure(actDownload.failed("HOPS couldn't read it", s.linkedTop(rel)), "finding "+rel, err)
	case !info.Mode().IsRegular():
		return nil, "", "", "", ErrNoLeftover // a folder, a link or a pipe: never opened
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, "", "", "", failure(actDownload.failed("HOPS couldn't read it", s.linkedTop(rel)), "opening "+rel, err)
	}
	head := make([]byte, sniffBytes)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		_ = f.Close() // only read; the read's error is the one returned
		return nil, "", "", "", failure(actDownload.failed("HOPS couldn't read it", s.linkedTop(rel)), "reading "+rel, err)
	}
	media := ""
	if n > 0 {
		media = pictureKind(head[:n])
	}
	if media == "" {
		_ = f.Close() // only read
		return nil, "", "", "", ErrNoLeftover
	}
	// The name its picture has in HOPS's list, by the file's whole bytes (review 3.6e-h J1).
	h := sha256.New()
	_, err = f.Seek(0, io.SeekStart)
	if err == nil {
		_, err = io.Copy(h, f)
	}
	if err != nil {
		_ = f.Close() // only read; the read's error is the one returned
		return nil, "", "", "", failure(actDownload.failed("HOPS couldn't read it", s.linkedTop(rel)), "reading "+rel, err)
	}
	pictureName, err := s.oldPictureName(ctx, kind, hex.EncodeToString(h.Sum(nil)))
	if err != nil {
		_ = f.Close() // only read; the database's error is the one returned
		return nil, "", "", "", failure(actDownload.failed("HOPS couldn't read its list of "+kind+"s", false), "reading the name of "+rel, err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		_ = f.Close() // only read; the seek's error is the one returned
		return nil, "", "", "", failure(actDownload.failed("HOPS couldn't read it", s.linkedTop(rel)), "reading "+rel, err)
	}
	return f, kind, mediaExt[media], pictureName, nil
}
