package store

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
	"github.com/weaversgrainthorpe/HOPS/internal/version"
)

// The download archive and Add a backup from a file (design §4.5; plan phase 3.6a).
//
// A backup downloads as one .zip: hops.db (the backup's database), the pictures it needs under pictures/
// (each named by its fingerprint, as in HOPS's pictures folder) and manifest.json. The archive is built
// whole in a temporary file in the backups folder before a byte is sent, so a download is the whole
// archive or a failed download, never a short file; nothing is held in memory but one picture at a time.
//
// Add from a file takes such an archive, an archive an earlier HOPS made (format 1: icons/ and
// backgrounds/), or a bare backup database (.db or .db.gz). The backup keeps its own made-at time (the
// archive's manifest) and gets added_at now; its pictures come in through the one door (Adder.Kept) in the
// same transaction as its row. A backup in an older form is added as it is: restoring it converts it
// (phase 3.6b), and for that an old archive's picture names are kept inside its own database copy
// (oldPictureNamesTable).

const (
	archiveFormat     = "hops-backup-archive"
	archiveFormatNow  = 2 // pictures/<sha256>.<ext>
	archiveFormatOld  = 1 // icons/<file>, backgrounds/<file> (HOPS 3.0 and 3.1)
	archiveDBName     = "hops.db"
	archiveManifest   = "manifest.json"
	archivePictures   = "pictures/"
	maxArchiveEntries = 20000
	maxManifestBytes  = 4 << 20
	// oldPictureNamesTable is written into an OLD-form backup's own database copy when it is added from a
	// format-1 archive: which picture (by fingerprint, now in HOPS's pictures folder) each old address named.
	// It travels inside the copy: a download of that backup (format 2) carries it, and adding the download back
	// keeps it as it is. A backup HOPS had at the upgrade gets it only in HOPS's own unpacked copies, from
	// backup_picture_names (nameOldPictures: its download and its restore). The one-off conversion at restore
	// reads it (phase 3.6b); nothing else does.
	oldPictureNamesTable = "hops_backup_picture_names"
)

// ArchiveManifest is manifest.json.
type ArchiveManifest struct {
	Format        string `json:"format"`
	FormatVersion int    `json:"formatVersion"`
	HOPSVersion   string `json:"hopsVersion"`
	CreatedAt     string `json:"createdAt"` // UTC, ending in Z
	Backup        string `json:"backup"`
	// BackupCreatedAt: when the backup was made (made_at), UTC ending in Z; empty when HOPS doesn't know (an added
	// backup whose file didn't say), so adding the archive again keeps it unknown, never the added time as its own.
	BackupCreatedAt  string        `json:"backupCreatedAt"`
	Files            []ArchiveFile `json:"files"`
	Missing          []string      `json:"missing"`
	Ambiguous        []string      `json:"ambiguous,omitempty"` // format 1 only
	MadeWithoutCheck bool          `json:"madeWithoutCheck,omitempty"`
	// BeforeChange: the change the backup came before, as its row has it (Task 5.A8b), so adding the archive
	// again keeps its label; absent from older archives and from backups that have none.
	BeforeChange string `json:"beforeChange,omitempty"`
}

// ArchiveFile is one file of an archive, as its manifest lists it.
type ArchiveFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// NotUsableBackup: the file can't be used as a backup; Why says which way, in plain words. Nothing was stored.
type NotUsableBackup struct {
	Why string
	Err error
}

func (e *NotUsableBackup) Error() string {
	if e.Err != nil {
		return e.Why + ": " + e.Err.Error()
	}
	return e.Why
}
func (e *NotUsableBackup) Unwrap() error { return e.Err }

func notUsable(format string, a ...any) error {
	return &NotUsableBackup{Why: fmt.Sprintf(format, a...)}
}

// archiveChanged is the one plain sentence for a backup archive that is damaged or incomplete (changed after HOPS
// made it, a picture missing from inside it, something in it that isn't a real picture: owner, 2026-12-08, "if a
// backup is corrupt it should be declared such and not be imported"); what exactly is wrong is technical, kept in the
// error (the log) only (R4).
const archiveChanged = "it is damaged or incomplete. Use an undamaged copy: for example, download it again from the HOPS it " +
	"came from (on that HOPS's Settings › Backups, click " + dbcheck.DownloadButton + " on the backup's row) and add that file"

// changedArchive refuses an archive that is damaged or incomplete; format and a say what exactly, for the log.
func changedArchive(format string, a ...any) error {
	return &NotUsableBackup{Why: archiveChanged, Err: fmt.Errorf(format, a...)}
}

// changedArchiveErr is changedArchive with the error that found it.
func changedArchiveErr(what string, err error) error {
	return &NotUsableBackup{Why: archiveChanged, Err: fmt.Errorf("%s: %w", what, err)}
}

// DamagedBackup: the backup's file is damaged (it is marked so on Settings › Backups).
type DamagedBackup struct {
	FileName string
	Err      error
}

func (e *DamagedBackup) Error() string { return "this backup is damaged: " + e.Err.Error() }
func (e *DamagedBackup) Unwrap() error { return e.Err }

const archiveFailed = "couldn't download the backup: " + downloadNotMade

// downloadNotMade: the file a Download on Settings › Backups gives (a backup's, a damaged copy's) couldn't be made.
const downloadNotMade = "HOPS couldn't make its download file. " + plainerr.DataFolderCheckSentence + ", then click " +
	dbcheck.DownloadButton + " on its row again"

// The plain words of a download whose backup file is gone, or can't be read.
const (
	archiveFileGone = "this backup's file isn't in HOPS's backups folder any more, so nothing was downloaded. If you " +
		"moved it, put it back there and try again; if it is gone for good, " + dbcheck.DeleteButton + " on its row takes it " +
		"off the list"
	archiveFileUnreadable = "couldn't download the backup: HOPS isn't allowed to read its file. " +
		plainerr.DataFolderCheckSentence + ", then click " + dbcheck.DownloadButton + " on its row again"
)

// picturesNotLookedAt: HOPS couldn't look at the pictures a backup needs, which is never "they are missing".
const picturesNotLookedAt = "HOPS couldn't look in its pictures folder. " + plainerr.DataFolderCheckSentence +
	", then click " + dbcheck.DownloadButton + " on the backup's row again"

// pictureLost: a picture the backup needs can't go in its download: its file isn't in the pictures folder, or isn't the
// picture HOPS stored any more (it was changed). Whatever kept HOPS from telling is an error, never "lost".
func (s *BackupService) pictureLost(p backupPictureFile) (bool, error) {
	if gone, err := s.pictureGone(p); gone || err != nil {
		return gone, err
	}
	same, err := hasFingerprint(filepath.Join(s.pictures.Dir(), p.file), p.sha)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, failure(picturesNotLookedAt, "looking at "+p.file, err)
	}
	return !same, nil
}

// pictureGone is the part of pictureLost that needs no reading: the picture's file isn't in the pictures folder.
func (s *BackupService) pictureGone(p backupPictureFile) (bool, error) {
	info, err := os.Lstat(filepath.Join(s.pictures.Dir(), p.file))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, failure(picturesNotLookedAt, "looking at "+p.file, err)
	}
	return err != nil || !info.Mode().IsRegular(), nil
}

// pictureChanged: while it was copied into a download, the picture at this place in the backup's list turned out not to
// be the one HOPS stored.
type pictureChanged struct {
	at  int
	sum string
}

func (e *pictureChanged) Error() string { return "fingerprint " + e.sum }

// MissingPictures are the pictures the backup needs that its download would be without (pictureLost): the warning
// shown with a download.
func (s *BackupService) MissingPictures(ctx context.Context, name string) ([]string, error) {
	b, err := s.ByName(ctx, name)
	if err != nil {
		return nil, err
	}
	pics, err := s.backupPictureFiles(ctx, b.ID)
	if err != nil {
		return nil, err
	}
	var missing []string
	for _, p := range pics {
		lost, err := s.pictureLost(p)
		if err != nil {
			return nil, err
		}
		if lost {
			missing = append(missing, p.file)
		}
	}
	return missing, nil
}

type backupPictureFile struct{ sha, file string }

func (s *BackupService) backupPictureFiles(ctx context.Context, id int64) ([]backupPictureFile, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT f.sha256, f.media_type FROM backups b JOIN backup_set_pictures p
  ON p.set_id = b.picture_set_id JOIN picture_files f ON f.sha256 = p.picture_sha256 WHERE b.id = ? ORDER BY f.sha256`, id)
	if err != nil {
		return nil, failure(backupReadFailed, "reading the backup's pictures", err)
	}
	defer rows.Close()
	var out []backupPictureFile
	for rows.Next() {
		var sha, media string
		if err := rows.Scan(&sha, &media); err != nil {
			return nil, failure(backupReadFailed, "reading the backup's pictures", err)
		}
		out = append(out, backupPictureFile{sha: sha, file: fileName(sha, media)})
	}
	if err := rows.Err(); err != nil {
		return nil, failure(backupReadFailed, "reading the backup's pictures", err)
	}
	return out, nil
}

// BuildArchive builds the backup's download archive in a temporary file and answers its path; the caller
// sends it and then calls done, which removes it. missing: the pictures it is without (pictureLost). A backup whose compressed bytes are damaged is marked
// damaged and refused (DamagedBackup).
func (s *BackupService) BuildArchive(ctx context.Context, name string) (path string, missing []string, done func(), err error) {
	b, err := s.ByName(ctx, name)
	if err != nil {
		return "", nil, nil, err
	}
	dir := s.Dir()
	work, err := os.MkdirTemp(dir, archiveTempPrefix+"*.tmp")
	if err != nil {
		return "", nil, nil, failure(archiveFailed, "making room for the archive", err)
	}
	cleanup := func() { _ = os.RemoveAll(work) } // a leftover is swept and said at the next start (SweepBackupTemps)
	defer func() {
		if err != nil {
			cleanup()
		}
	}()
	plain := filepath.Join(work, archiveDBName)
	src := filepath.Join(dir, b.FileName)
	if strings.HasSuffix(b.FileName, ".gz") {
		err = gunzipTo(src, plain, 0)
	} else {
		err = copyTo(src, plain)
	}
	var dmg *damagedFile
	if errors.As(err, &dmg) {
		detail := trunc(dmg.Error())
		if merr := MarkBackupDamaged(ctx, s.db, b.ID, s.now(), detail); merr != nil {
			return "", nil, nil, merr
		}
		return "", nil, nil, &DamagedBackup{FileName: b.FileName, Err: dmg.err}
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", nil, nil, failure(archiveFileGone, "unpacking "+b.FileName, err)
	case errors.Is(err, fs.ErrPermission):
		return "", nil, nil, failure(archiveFileUnreadable, "unpacking "+b.FileName, err)
	case err != nil:
		return "", nil, nil, failure(archiveFailed, "unpacking "+b.FileName, err)
	}
	// Every copy HOPS gives out is scrubbed (R17): a backup an old release made may still hold the password.
	form, err := scrubAnyForm(ctx, plain)
	if err != nil {
		return "", nil, nil, err
	}
	// An older backup HOPS had at the upgrade: which picture each of its names was travels in the download.
	if err := nameOldPictures(ctx, s.db, b, plain, form, archiveFailed); err != nil {
		return "", nil, nil, err
	}
	pics, err := s.backupPictureFiles(ctx, b.ID)
	if err != nil {
		return "", nil, nil, err
	}
	out := filepath.Join(work, "archive.zip")
	// Each picture is read once, as it is copied (a Pi Zero reads them slowly). A changed one is only known once it is in
	// the file, so the file is then made again, looking at each picture from that one on before it goes in.
	missing, err = s.writeArchive(out, plain, b, pics, len(pics))
	var changed *pictureChanged
	if errors.As(err, &changed) {
		if err = os.Remove(out); err != nil {
			return "", nil, nil, failure(archiveFailed, "making the archive file again", err)
		}
		missing, err = s.writeArchive(out, plain, b, pics, changed.at)
	}
	if err != nil {
		return "", nil, nil, err
	}
	return out, missing, cleanup, nil
}

// writeArchive writes the archive at out: the pictures from place lookFrom on are looked at whole before they go in, those
// before it only as they are copied (pictureChanged when one was changed).
func (s *BackupService) writeArchive(out, plain string, b *Backup, pics []backupPictureFile, lookFrom int) (missing []string, err error) {
	f, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, failure(archiveFailed, "making the archive file", err)
	}
	defer func() {
		if cerr := f.Close(); cerr != nil && err == nil {
			err = failure(archiveFailed, "finishing the archive file", cerr)
		}
	}()
	zw := zip.NewWriter(f)
	man := ArchiveManifest{Format: archiveFormat, FormatVersion: archiveFormatNow, HOPSVersion: version.String(),
		CreatedAt: hopstime.MillisText(s.now()), Backup: b.FileName, Files: []ArchiveFile{}, Missing: []string{},
		MadeWithoutCheck: b.MadeWithoutCheck, BeforeChange: b.BeforeChange}
	if !b.MadeAtUnknown {
		man.BackupCreatedAt = hopstime.MillisText(b.MadeAt)
	}
	add := func(entry, src string, at int) error { // at: a picture's place in pics, -1 for the database
		notRead := archiveFailed
		if at >= 0 {
			notRead = picturesNotLookedAt
		}
		in, err := os.Open(src)
		if err != nil {
			return failure(notRead, "reading "+entry, err)
		}
		defer func() { _ = in.Close() }() // read only
		w, err := zw.Create(entry)
		if err != nil {
			return failure(archiveFailed, "adding "+entry, err)
		}
		h := sha256.New()
		n, err := io.Copy(io.MultiWriter(w, h), in)
		var file *fs.PathError
		if errors.As(err, &file) && file.Op == "read" {
			return failure(notRead, "reading "+entry, err)
		}
		if err != nil {
			return failure(archiveFailed, "adding "+entry, err)
		}
		sum := hex.EncodeToString(h.Sum(nil))
		if at >= 0 && sum != pics[at].sha {
			return failure(archiveFailed, "adding "+entry, &pictureChanged{at: at, sum: sum})
		}
		man.Files = append(man.Files, ArchiveFile{Path: entry, Size: n, SHA256: sum})
		return nil
	}
	if err := add(archiveDBName, plain, -1); err != nil {
		return nil, err
	}
	for i, p := range pics {
		look := s.pictureGone
		if i >= lookFrom {
			look = s.pictureLost
		}
		lost, err := look(p)
		if err != nil {
			return nil, err
		}
		if lost {
			man.Missing = append(man.Missing, archivePictures+p.file)
			missing = append(missing, p.file)
			continue
		}
		if err := add(archivePictures+p.file, filepath.Join(s.pictures.Dir(), p.file), i); err != nil {
			return nil, err
		}
	}
	raw, err := json.MarshalIndent(man, "", "  ")
	if err != nil {
		return nil, failure(archiveFailed, "writing the manifest", err)
	}
	w, err := zw.Create(archiveManifest)
	if err == nil {
		_, err = w.Write(raw)
	}
	if err == nil {
		err = zw.Close()
	}
	if err == nil {
		err = f.Sync()
	}
	if err != nil {
		return nil, failure(archiveFailed, "finishing the archive", err)
	}
	return missing, nil
}

func copyTo(src, dst string) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }() // read only
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := out.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()
	if _, err = io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}

// ---- scrubbing a copy of either form ---------------------------------------------------------------------

// scrubAnyForm scrubs the database copy at path whatever its form, and answers the form: the new form by
// Scrub; an old form (a backup an earlier release made) by scrubOldForm, as those releases scrubbed it.
func scrubAnyForm(ctx context.Context, path string) (string, error) {
	db, err := openCopyReadOnly(path)
	if err != nil {
		return "", failure(scrubFailed, "opening the copy", err)
	}
	form, ferr := FindForm(ctx, db)
	if cerr := db.Close(); cerr != nil && ferr == nil {
		ferr = cerr
	}
	if ferr != nil {
		return "", failure(scrubFailed, "reading the copy's form", ferr)
	}
	switch form {
	case FormNew:
		return form, Scrub(ctx, path)
	case FormEmpty:
		return "", failure(scrubFailed, "reading the copy's form", errors.New("an empty database"))
	}
	return form, scrubOldForm(ctx, path)
}

// oldPrivateEntries picks the old form's file-check entries a backup of it never holds (Task 142): the groups that
// may name a public site, in the old form's own table (its group column is grp). The new form keeps a check whole
// (Scrub; phase 3.7c, E2).
const oldPrivateEntries = `grp IN ('behind', 'public', 'lookup', 'not-read')`

// scrubOldForm removes from an OLD-form database copy what a backup never holds (R17), as releases 3.0 and
// 3.1 did and more: the sign-ins, the server's secrets, the admin's password, and the addresses from a file
// that may name public sites. Then it compacts the copy and checks they are gone. It is the one scrub of an older-form
// copy: a backup an earlier release made, added or restored, and the safety backup of older data before its upgrade
// (scrubOldFormFile). Its rollback journal is kept in memory, so nothing is written beside the copy.
func scrubOldForm(ctx context.Context, path string) error {
	uri, err := sqlitefile.URI(path, "mode=rw")
	if err != nil {
		return failure(scrubFailed, "naming the copy", err)
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return failure(scrubFailed, "opening the copy", err)
	}
	defer func() { _ = db.Close() }() // the success path closes it and checks the error
	db.SetMaxOpenConns(1)
	var mode string
	if err := db.QueryRowContext(ctx, `PRAGMA journal_mode=MEMORY`).Scan(&mode); err != nil {
		return failure(scrubFailed, "opening the copy", err)
	}
	if mode != "memory" {
		return failure(scrubFailed, "opening the copy", fmt.Errorf("journal mode %s, not memory", mode))
	}
	if _, err := db.ExecContext(ctx, `PRAGMA secure_delete=ON`); err != nil {
		return failure(scrubFailed, "opening the copy", err)
	}
	has := func(table string) (bool, error) {
		var n int
		err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&n)
		return n == 1, err
	}
	steps := []struct{ table, change, left string }{
		{"sessions", `DELETE FROM sessions`, `SELECT count(*) FROM sessions`},
		{"server_secrets", `DELETE FROM server_secrets`, `SELECT count(*) FROM server_secrets`},
		{"users", `UPDATE users SET password_hash = '', must_change_password = 0`, `SELECT count(*) FROM users WHERE password_hash != ''`},
		{"scan_file_entries", `DELETE FROM scan_file_entries WHERE ` + oldPrivateEntries, `SELECT count(*) FROM scan_file_entries WHERE ` + oldPrivateEntries},
	}
	var present []int
	for i, st := range steps {
		ok, err := has(st.table)
		if err != nil {
			return failure(scrubFailed, "looking for "+st.table, err)
		}
		if !ok {
			continue
		}
		if _, err := db.ExecContext(ctx, st.change); err != nil {
			return failure(scrubFailed, "scrubbing "+st.table, err)
		}
		present = append(present, i)
	}
	if _, err := db.ExecContext(ctx, `VACUUM`); err != nil {
		return failure(scrubFailed, "compacting the copy", err)
	}
	for _, i := range present {
		var n int
		if err := db.QueryRowContext(ctx, steps[i].left).Scan(&n); err != nil {
			return failure(scrubFailed, "checking "+steps[i].table, err)
		}
		if n != 0 {
			return failure(scrubFailed, "checking "+steps[i].table, fmt.Errorf("%d rows still there", n))
		}
	}
	if err := db.Close(); err != nil {
		return failure(scrubFailed, "finishing the copy", err)
	}
	return nil
}

// ---- Add a backup from a file ----------------------------------------------------------------------------

// UploadLimits are the size limits of Add a backup from a file (Settings › Global settings › Uploads). A picture
// inside a backup has no limit of its own (owner, 2026-12-08: "restore should override these limits"): the whole
// file's is the one limit.
type UploadLimits struct {
	Total int64 // the whole file, and what it unpacks to; 0: adding backups is switched off
	// SizeWords says a size in words ("25 MB"), as the Settings page says it.
	SizeWords func(int64) string
}

// AddedBackup is what Add a backup from a file did.
type AddedBackup struct {
	Backup Backup
	// NoPictures: the file was a bare database, with no pictures in it.
	NoPictures bool
	// Pictures: how many pictures came with it.
	Pictures int
	// PicturesLeftOut: how many pictures the backup uses that it couldn't bring (missing from the file, broken, not a
	// real picture, or not matching its record): it is kept without them, and after a restore what
	// used them goes without them and is listed (restoreShows; owner "a", 2026-12-08).
	PicturesLeftOut int
	// OldForm: the backup is from an earlier HOPS ("" when it is in this HOPS's form); a restore converts it.
	OldForm string
	// MadeAtUnknown: the file didn't say when the backup was made (or said a time still to come): it is listed as
	// made when it was added, and counted as the oldest.
	MadeAtUnknown bool
}

const (
	addFromFileFailed = "couldn't add the backup, and nothing was stored. " +
		plainerr.DataFolderCheckSentence + ", then try again"
	notAHOPSBackup = "this file is not a HOPS backup"
)

var (
	zipMagic    = []byte("PK\x03\x04")
	gzipMagic   = []byte{0x1f, 0x8b}
	sqliteMagic = []byte("SQLite format 3\x00")
)

// AddFromFile stores the uploaded file r as a backup (reason "added", pinned). A file that can't be used is
// refused with a *NotUsableBackup saying which way; nothing is stored then.
func (s *BackupService) AddFromFile(ctx context.Context, r io.Reader, lim UploadLimits) (added *AddedBackup, err error) {
	words := lim.SizeWords
	if words == nil {
		words = func(n int64) string { return counted.Words(int(n), "byte", "bytes") } // "1 byte", as every count
	}
	if lim.Total <= 0 {
		return nil, notUsable("adding backups from a file is switched off (Largest backup you can upload is 0, in Settings › Global settings › Uploads)")
	}
	dir := s.Dir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, failure(addFromFileFailed, "making the backups folder", err)
	}
	work, err := os.MkdirTemp(dir, uploadTempPrefix+"*.tmp")
	if err != nil {
		return nil, failure(addFromFileFailed, "making room for the upload", err)
	}
	defer func() { _ = os.RemoveAll(work) }() // a leftover is swept and said at the next start (SweepBackupTemps)
	raw := filepath.Join(work, "upload")
	n, err := writeLimited(raw, r, lim.Total)
	if err != nil {
		return nil, failure(addFromFileFailed, "receiving the file", err)
	}
	if n > lim.Total {
		return nil, notUsable("this file is larger than %s, the most HOPS accepts (Largest backup you can upload, in Settings › Global settings › Uploads)", words(lim.Total))
	}
	head, err := readHead(raw, 16)
	if err != nil {
		return nil, failure(addFromFileFailed, "reading the file", err)
	}
	plain := filepath.Join(work, archiveDBName)
	in := &addInput{plain: plain, madeAt: 0}
	switch {
	case bytes.HasPrefix(head, zipMagic):
		zr, err := zip.OpenReader(raw)
		if err != nil {
			return nil, &NotUsableBackup{Why: "this is not a readable .zip archive", Err: err}
		}
		defer func() { _ = zr.Close() }() // read only
		if err := s.readArchive(&zr.Reader, in, lim, words); err != nil {
			return nil, err
		}
	case bytes.HasPrefix(head, gzipMagic):
		switch err := gunzipTo(raw, plain, lim.Total); {
		case errors.Is(err, errTooLarge):
			return nil, notUsable("this file unpacks to more than %s, the most HOPS accepts (Largest backup you can upload, in Settings › Global settings › Uploads)", words(lim.Total))
		case err != nil:
			var dmg *damagedFile
			if errors.As(err, &dmg) {
				return nil, &NotUsableBackup{Why: "this compressed file is damaged", Err: err}
			}
			return nil, failure(addFromFileFailed, "unpacking the file", err)
		}
		in.bare = true
	case bytes.HasPrefix(head, sqliteMagic):
		if err := os.Rename(raw, plain); err != nil {
			return nil, failure(addFromFileFailed, "moving the file", err)
		}
		in.bare = true
	default:
		return nil, notUsable(notAHOPSBackup)
	}
	return s.addDatabase(ctx, in, work)
}

// addInput is what the uploaded file gave: the plain database, and (from an archive) its facts and pictures.
type addInput struct {
	plain   string
	bare    bool   // a bare database: no manifest, no pictures
	madeAt  int64  // from the manifest; 0: not known
	without bool   // made without a check
	change  string // the change it came before (the manifest's beforeChange); "" when it says none
	format  int    // the archive's format (0 for a bare database)
	// pictures: the archive's picture entries, with the fingerprint its manifest gives each.
	pictures []archivePicture
	// leftOut: the archive's pictures it doesn't bring whole (missing from it, or not matching its manifest), each
	// with why, for HOPS's log; the backup is kept without them (owner "a", 2026-12-08).
	leftOut []leftOutPicture
}

// leftOutPicture is a picture an added backup couldn't bring, and why (for HOPS's log only).
type leftOutPicture struct{ name, why string }

// changedDetail is what exactly a damaged-or-incomplete refusal found, for HOPS's log.
func changedDetail(err error) string {
	var nu *NotUsableBackup
	if errors.As(err, &nu) && nu.Err != nil {
		return nu.Err.Error()
	}
	return err.Error()
}

// isChangedArchive: err is the damaged-or-incomplete refusal (a picture's own fault, when about a picture).
func isChangedArchive(err error) bool {
	var nu *NotUsableBackup
	return errors.As(err, &nu) && nu.Why == archiveChanged
}

type archivePicture struct {
	entry *zip.File
	sha   string
	limit int64 // its size as the manifest lists it: it is read through with at most one byte more
}

// addDatabase checks, scrubs, compresses and records the plain database in, with its pictures.
func (s *BackupService) addDatabase(ctx context.Context, in *addInput, work string) (*AddedBackup, error) {
	form, err := checkUploadedDatabase(ctx, in.plain)
	if err != nil {
		return nil, err
	}
	if _, err := scrubAnyForm(ctx, in.plain); err != nil {
		return nil, err
	}
	out := &AddedBackup{NoPictures: in.bare}
	if form != FormNew {
		out.OldForm = form
	}
	// Which pictures the backup needs. The new form says so itself; an old archive's are the ones it brought.
	var needs []string
	if form == FormNew {
		db, err := openCopyReadOnly(in.plain)
		if err != nil {
			return nil, failure(addFromFileFailed, "opening the backup", err)
		}
		needs, err = NeededPictures(ctx, db)
		if cerr := db.Close(); cerr != nil && err == nil {
			err = cerr
		}
		if err != nil {
			return nil, failure(addFromFileFailed, "reading which pictures the backup needs", err)
		}
	}
	// The archive's pictures are checked against its manifest: one that doesn't match is left out, and the backup comes
	// without it (owner "a", 2026-12-08).
	whole := in.pictures[:0:0]
	for _, p := range in.pictures {
		if err := checkArchivePicture(p); err != nil {
			if !isChangedArchive(err) {
				return nil, err
			}
			in.leftOut = append(in.leftOut, leftOutPicture{p.entry.Name, changedDetail(err)})
			continue
		}
		whole = append(whole, p)
	}
	in.pictures = whole
	if form != FormNew && len(in.pictures) > 0 && in.format == archiveFormatOld {
		// Only an archive an earlier HOPS made names its pictures by their old addresses. HOPS's own download
		// (format 2) names them by fingerprint, and the backup's copy already carries its names from when it was
		// first added: never written over, so a downloaded old backup comes back as it went. A picture left out has
		// no name, so the restore's conversion finds it missing and says where it was used.
		if err := writeOldPictureNames(ctx, in.plain, in.pictures); err != nil {
			return nil, err
		}
	}
	// What it holds, for the duplicate check below and its row. A file HOPS can't read through is refused, saying so:
	// never added unchecked, and never called a duplicate.
	content, err := s.uploadedContent(ctx, in.plain)
	if err != nil {
		return nil, err
	}
	now := s.now()
	madeAt := in.madeAt
	if madeAt <= 0 || madeAt > now {
		// A bare database carries no time of its own, and a manifest's time may be missing, unreadable or in the
		// future: listed as made when it was added, said so on its row, and counted as the oldest.
		madeAt, out.MadeAtUnknown = now, true
	}
	s.makeMu.Lock()
	defer s.makeMu.Unlock()
	// The same database contents as a backup HOPS lists, whatever the file's name: refused, naming that one (owner
	// 2026-12-05: "Refuse, name the existing one"). A backup whose row was deleted is not listed, so not a match.
	if same, err := backupHolding(ctx, s.db, content); err != nil {
		return nil, err
	} else if same != nil {
		return nil, &DuplicateBackup{Existing: *same}
	}
	name, err := s.newName(ctx, madeAt, backupAdded, "")
	if err != nil {
		return nil, err
	}
	gz := filepath.Join(work, name)
	if err := gzipTo(in.plain, gz); err != nil {
		return nil, failure(addFromFileFailed, "compressing the backup", err)
	}
	info, err := os.Stat(gz)
	if err != nil {
		return nil, failure(addFromFileFailed, "reading the backup's size", err)
	}
	final := filepath.Join(s.Dir(), name)
	if err := os.Rename(gz, final); err != nil {
		return nil, failure(addFromFileFailed, "putting the backup in place", err)
	}
	var id int64
	var leftOut []leftOutPicture
	var usedLeftOut int
	err = s.pictures.withPicturesAs(ctx, s.db, addFromFileFailed, "adding the backup's pictures", func(tx *sql.Tx, add *Adder) error {
		leftOut, usedLeftOut = append([]leftOutPicture(nil), in.leftOut...), 0
		have := map[string]bool{}
		for _, p := range in.pictures {
			path, size, err := unpackArchivePicture(p, work)
			if err != nil {
				if !isChangedArchive(err) {
					return err
				}
				leftOut = append(leftOut, leftOutPicture{p.entry.Name, changedDetail(err)})
				continue
			}
			_, kerr := add.KeptFile(path, p.sha, size)
			_ = os.Remove(path) // copied in (or refused); the work folder goes too, when the add ends
			if kerr != nil {
				var refused *Refused
				if !errors.As(kerr, &refused) { // a failure of HOPS's own, not a refusal of the picture itself
					return kerr
				}
				// Something that isn't a real picture: left out, and the backup comes without it (owner "a", 2026-12-08).
				leftOut = append(leftOut, leftOutPicture{p.entry.Name, "it isn't a picture HOPS can use: " + refused.Detail()})
				continue
			}
			have[p.sha] = true
			out.Pictures++
		}
		var record []string
		if form == FormNew {
			for _, sha := range needs {
				var n int
				if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM picture_files WHERE sha256 = ?`, sha).Scan(&n); err != nil {
					return failure(addFromFileFailed, "checking the backup's pictures", err)
				}
				if n == 0 {
					// HOPS has no details of it, but its file may be in the pictures folder still (a backup put back by hand
					// doesn't know the pictures only the other backups use): taken from there, through the archive's checks.
					kept, err := s.pictures.keepOwnFile(add, sha)
					if err != nil {
						return err
					}
					if kept {
						n = 1
					}
				}
				switch {
				case n == 1:
					record = append(record, sha)
				default:
					// Neither the archive nor HOPS holds it (or a bare database, which holds no pictures): the backup
					// comes without it, and after a restore what used it goes without it (restoreShows) and it lists where
					// (owner "a", 2026-12-08).
					usedLeftOut++
				}
			}
		} else {
			for sha := range have {
				record = append(record, sha)
			}
		}
		var rerr error
		id, rerr = recordBackupIn(ctx, tx, NewBackup{FileName: name, MadeAt: madeAt, AddedAt: now, Reason: backupAdded,
			BeforeChange: in.change, MadeWithoutCheck: in.without, MadeAtUnknown: out.MadeAtUnknown, Bytes: info.Size(), ContentSHA256: content}, record)
		return rerr
	})
	if err != nil {
		if rmErr := s.remove(final); rmErr != nil && !errors.Is(rmErr, fs.ErrNotExist) {
			return nil, failure("couldn't add the backup, and couldn't delete the file it had stored. It is listed on Settings › "+
				"Backups as a file HOPS has no details of: delete it there", "deleting "+name, rmErr)
		}
		return nil, err
	}
	b, err := GetBackup(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	out.Backup = *b
	// How many pictures it uses that it couldn't bring: in this HOPS's form, the ones it uses that neither the file
	// nor HOPS has; in an older form, the file's own pictures it couldn't bring (its conversion finds the rest).
	out.PicturesLeftOut = usedLeftOut
	if form != FormNew {
		out.PicturesLeftOut = len(leftOut)
	}
	for _, l := range leftOut { // logged once, here; the restore's report says where each was used
		slog.Warn("an added backup came without one of its pictures; after a restore, what used it goes without it",
			"component", "backup", "backup", name, "picture", l.name, "why", l.why)
	}
	return out, nil
}

// DuplicateBackup: Add a backup from a file was given a database HOPS already has as a backup (Existing, the newest
// one holding it). Nothing was added.
type DuplicateBackup struct{ Existing Backup }

func (e *DuplicateBackup) Error() string {
	return "HOPS already has this backup, " + backupWhenWords(e.Existing.MadeAt, e.Existing.MadeAtUnknown) + ". Nothing was added"
}

// uploadedContentFailed: HOPS couldn't read through the uploaded database to compare it with its backups.
const uploadedContentFailed = "couldn't read everything in this backup, so HOPS can't tell whether it already has it, and " +
	"nothing was added. Try again; if it keeps happening, the file may be damaged"

// uploadedContent is the content print of the uploaded (scrubbed) database at path.
func (s *BackupService) uploadedContent(ctx context.Context, path string) (content string, err error) {
	if h := s.hook(); h.ReadContent != nil {
		if err := h.ReadContent(); err != nil {
			return "", failure(uploadedContentFailed, "reading what the backup holds", err)
		}
	}
	db, err := openCopyReadOnly(path)
	if err != nil {
		return "", failure(uploadedContentFailed, "opening the backup", err)
	}
	defer func() {
		if cerr := db.Close(); cerr != nil && err == nil {
			err = failure(uploadedContentFailed, "closing the backup", cerr)
		}
	}()
	if content, err = ContentPrint(ctx, db); err != nil {
		return "", failure(uploadedContentFailed, "reading what the backup holds", err)
	}
	return content, nil
}

// backupHolding is the newest listed backup whose content print is content; nil when there is none.
func backupHolding(ctx context.Context, db *sql.DB, content string) (*Backup, error) {
	list, err := readBackups(ctx, db, `WHERE content_sha256 = ?`, content)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, nil
	}
	return &list[0], nil
}

// CheckBackupFile checks the plain database at path is a sound HOPS backup this HOPS can use, in either form (a
// *NotUsableBackup says which way it isn't): for `hops unpack-backup`, which puts a backup back by hand.
func CheckBackupFile(ctx context.Context, path string) error {
	_, err := checkUploadedDatabase(ctx, path)
	return err
}

// BackupUnchecked: HOPS couldn't check a backup's database (SQLite's check couldn't run: busy, a time limit, the
// disk), which is never "damaged" (R2; 3.6b review S11). Nothing was stored or changed.
type BackupUnchecked struct{ Err error }

func (e *BackupUnchecked) Error() string { return "the backup couldn't be checked: " + e.Err.Error() }
func (e *BackupUnchecked) Unwrap() error { return e.Err }

// Plain is the admin's words (adding it from a file).
func (e *BackupUnchecked) Plain() string {
	return "HOPS couldn't check the file, so nothing was stored. Try again; if it keeps happening, restart HOPS from " +
		"Settings › Global settings"
}

// Technical is the cause, for Details and the log.
func (e *BackupUnchecked) Technical() string { return e.Err.Error() }

// uploadedCheckFails, when set (tests), is the error SQLite's check of a backup's database answers.
var uploadedCheckFails func() error

// checkUploadedDatabase checks the plain database is a sound HOPS backup this HOPS can use, and answers its form.
func checkUploadedDatabase(ctx context.Context, path string) (string, error) {
	db, err := openCopyReadOnly(path)
	if err != nil {
		return "", failure(addFromFileFailed, "opening the file", err)
	}
	defer func() { _ = db.Close() }() // read only
	problems, err := quickCheck(ctx, db)
	if err == nil && uploadedCheckFails != nil {
		err = uploadedCheckFails()
	}
	if err != nil {
		if dbcheck.MeansDamage(err) {
			return "", &NotUsableBackup{Why: "this file is not a HOPS backup, or it is damaged", Err: err}
		}
		// The check couldn't run (busy, the disk): couldn't check, never "damaged" (R2; 3.6b review S11).
		return "", &BackupUnchecked{Err: err}
	}
	if len(problems) > 0 {
		return "", &NotUsableBackup{Why: "this backup is damaged", Err: errors.New(strings.Join(problems, "; "))}
	}
	form, err := FindForm(ctx, db)
	var uf *UpgradeFailure
	switch {
	case errors.As(err, &uf) && uf.Kind == UpgradeFailNewer:
		return "", &NotUsableBackup{Why: "it was made by a newer HOPS; update this HOPS first", Err: err}
	case err != nil, form == FormEmpty:
		return "", &NotUsableBackup{Why: notAHOPSBackup, Err: err}
	}
	// Nothing HOPS never makes (a trigger, a view, a changed table) is ever kept or restored (pen test F1): it is
	// refused here, before anything writes to the file (the scrub, the restore's new password).
	if err := checkOwnShape(ctx, db, form); err != nil {
		var nu *NotUsableBackup
		var f *Failure
		if errors.As(err, &nu) || errors.As(err, &f) {
			return "", err
		}
		return "", &BackupUnchecked{Err: err}
	}
	if form != FormNew {
		return form, nil
	}
	f, err := ReadDataFacts(ctx, db)
	if err != nil {
		return "", &NotUsableBackup{Why: "this backup is damaged", Err: err}
	}
	if c, err := version.CompareRelease(f.LastRunVersion, version.String()); err == nil && c > 0 {
		return "", &NotUsableBackup{Why: "it was made by a newer HOPS (" + trunc(f.LastRunVersion) + "); update this HOPS first"}
	}
	broken := false
	if err := eachRow(ctx, db, `PRAGMA foreign_key_check`, func(scanner) error { broken = true; return nil }); err != nil {
		if dbcheck.MeansDamage(err) {
			return "", &NotUsableBackup{Why: "this backup is damaged", Err: err}
		}
		return "", &BackupUnchecked{Err: err} // it stopped partway: couldn't check, never passed as sound
	}
	if broken {
		return "", notUsable("this backup is damaged: parts of it point at things that aren't in it")
	}
	return form, nil
}

// writeOldPictureNames writes, into the old-form copy at path, which fingerprint each old picture address had.
func writeOldPictureNames(ctx context.Context, path string, pics []archivePicture) error {
	names := make([]pictureName, len(pics))
	for i, p := range pics {
		names[i] = pictureName{path: p.entry.Name, sha: p.sha}
	}
	return writePictureNames(ctx, path, addFromFileFailed, names)
}

// readArchive checks every entry and the manifest of an archive, unpacks its database to in.plain, and lists
// its pictures (read later, one at a time).
func (s *BackupService) readArchive(zr *zip.Reader, in *addInput, lim UploadLimits, words func(int64) string) error {
	if len(zr.File) > maxArchiveEntries {
		return changedArchive("the archive has %d entries (at most %d are allowed)", len(zr.File), maxArchiveEntries)
	}
	entries := map[string]*zip.File{}
	// total adds up the declared sizes and stops as soon as they pass the limit, so huge declared sizes can never
	// wrap the sum round to a small number (Task 5.A4b); each entry's own checks still come first, in order.
	var total uint64
	tooLarge := false
	for _, f := range zr.File {
		kind, err := archiveEntryKind(f)
		if err != nil {
			return err
		}
		if kind == "dir" {
			continue
		}
		if entries[f.Name] != nil {
			return changedArchive("the archive has %q twice", f.Name)
		}
		entries[f.Name] = f
		if !tooLarge {
			if f.UncompressedSize64 > uint64(lim.Total)-total { // total <= lim.Total here, so this can't wrap either
				tooLarge = true
			} else {
				total += f.UncompressedSize64
			}
		}
	}
	if tooLarge {
		return notUsable("the archive's contents are larger than %s, the most HOPS accepts (Largest backup you can upload, in Settings › Global settings › Uploads)", words(lim.Total))
	}
	mf := entries[archiveManifest]
	if mf == nil {
		return &NotUsableBackup{Why: notAHOPSBackup, Err: errors.New("no manifest.json")}
	}
	if entries[archiveDBName] == nil {
		return changedArchive("the archive has no hops.db")
	}
	man, err := readManifest(mf)
	if err != nil {
		return err
	}
	in.format, in.without = man.FormatVersion, man.MadeWithoutCheck
	if man.BeforeChange != "" && !usableBackupChange(man.BeforeChange) {
		return changedArchive("the manifest's beforeChange is longer than %d characters or holds control characters", BackupChangeMaxChars)
	}
	in.change = man.BeforeChange
	if at, ok := hopstime.ParseMillisText(man.BackupCreatedAt); ok {
		in.madeAt = at
	} else if t, ok := hopstime.Parse(man.BackupCreatedAt); ok {
		in.madeAt = t.UnixMilli() // format 1 wrote the time with its zone
	}
	listed := map[string]ArchiveFile{}
	for _, f := range man.Files {
		if len(f.SHA256) != 64 || strings.ContainsFunc(f.SHA256, func(r rune) bool { return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') }) {
			return changedArchive("the manifest has no valid SHA-256 for %q", f.Path)
		}
		if _, dup := listed[f.Path]; dup {
			return changedArchive("the manifest lists %q twice", f.Path)
		}
		if entries[f.Path] == nil {
			if f.Path == archiveDBName {
				return changedArchive("the manifest lists %q but the archive doesn't have it", f.Path)
			}
			// A picture the archive doesn't hold: left out (owner "a", 2026-12-08).
			in.leftOut = append(in.leftOut, leftOutPicture{f.Path, "the manifest lists it but the archive doesn't have it"})
			continue
		}
		listed[f.Path] = f
	}
	for name := range entries {
		if _, ok := listed[name]; !ok && name != archiveManifest {
			return changedArchive("the archive has %q, which its manifest doesn't list", name)
		}
	}
	for _, m := range man.Missing {
		// The HOPS that made it didn't have this picture's file, or it was changed: the backup comes without it (owner "a", 2026-12-08).
		in.leftOut = append(in.leftOut, leftOutPicture{m, "the HOPS that made the backup didn't have its file, or the file had been changed"})
	}
	for _, m := range man.Ambiguous {
		in.leftOut = append(in.leftOut, leftOutPicture{m, "the HOPS that made the backup had more than 1 version of it, and couldn't tell which"})
	}
	if err := extractChecked(entries[archiveDBName], listed[archiveDBName], in.plain, lim.Total, words); err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if name == archiveDBName || name == archiveManifest {
			continue
		}
		if man.FormatVersion == archiveFormatNow {
			// The name says the fingerprint; it must be the one the manifest gives, else the picture is left out.
			if sha, _, _ := strings.Cut(strings.TrimPrefix(name, archivePictures), "."); sha != listed[name].SHA256 {
				in.leftOut = append(in.leftOut, leftOutPicture{name, "it isn't named by its fingerprint (changed or damaged)"})
				continue
			}
		}
		f := entries[name]
		if int64(f.UncompressedSize64) != listed[name].Size {
			in.leftOut = append(in.leftOut, leftOutPicture{name, fmt.Sprintf("it is %d bytes but the manifest says %d (changed or damaged)",
				f.UncompressedSize64, listed[name].Size)})
			continue
		}
		// No limit of its own (owner, 2026-12-08): the whole archive's contents are within the file's limit (checked
		// above), and each picture is read through with at most its listed size plus one byte.
		in.pictures = append(in.pictures, archivePicture{entry: f, sha: listed[name].SHA256, limit: listed[name].Size})
	}
	return nil
}

// archiveEntryKind checks an entry's path and says what it is: "db", "manifest", "dir" or "picture".
func archiveEntryKind(f *zip.File) (string, error) {
	name := f.Name
	switch {
	case name == "":
		return "", changedArchive("the archive has an entry with no name")
	case strings.ContainsAny(name, "\\\x00"):
		return "", changedArchive("the archive has an unsafe path %q", name)
	case strings.HasPrefix(name, "/") || (len(name) > 1 && name[1] == ':'):
		return "", changedArchive("the archive has an absolute path %q", name)
	}
	for _, seg := range strings.Split(strings.TrimSuffix(name, "/"), "/") {
		if seg == ".." || seg == "." || seg == "" {
			return "", changedArchive("the archive has a path that leaves its folder (%q)", name)
		}
	}
	mode := f.Mode()
	if strings.HasSuffix(name, "/") || mode.IsDir() {
		if name == "icons/" || name == "backgrounds/" || name == archivePictures {
			return "dir", nil
		}
		return "", changedArchive("the archive has an unexpected folder %q", name)
	}
	if mode&fs.ModeSymlink != 0 {
		return "", changedArchive("the archive has a link (%q); links are not allowed", name)
	}
	if mode&fs.ModeType != 0 {
		return "", changedArchive("the archive has %q, which is not a plain file", name)
	}
	switch name {
	case archiveDBName:
		return "db", nil
	case archiveManifest:
		return "manifest", nil
	}
	folder, file, ok := strings.Cut(name, "/")
	if !ok || strings.Contains(file, "/") || (folder != "icons" && folder != "backgrounds" && folder+"/" != archivePictures) {
		return "", changedArchive("the archive has an unexpected file %q (only hops.db, manifest.json and picture files are allowed)", name)
	}
	if strings.HasPrefix(file, ".") || strings.ContainsFunc(file, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return "", changedArchive("the archive has a picture with an unsafe name (%q)", name)
	}
	return "picture", nil
}

// IsBackupArchive reports whether data is a backup downloaded from HOPS (Settings › Backups), of any version of HOPS: a
// .zip whose manifest.json says so. Import asks it, to say what the file is; nothing else in the file is read, and a
// file it can't tell (a damaged .zip, say) isn't called a backup.
func IsBackupArchive(data []byte) bool {
	if !bytes.HasPrefix(data, zipMagic) {
		return false
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return false
	}
	for _, f := range zr.File {
		if f.Name == archiveManifest {
			man, err := decodeManifest(f)
			return err == nil && man.Format == archiveFormat
		}
	}
	return false
}

// decodeManifest reads manifest.json as it is, at most maxManifestBytes of it; what it says is not checked.
func decodeManifest(f *zip.File) (*ArchiveManifest, error) {
	if f.UncompressedSize64 > maxManifestBytes {
		return nil, changedArchive("the archive's manifest is too large")
	}
	rc, err := f.Open()
	if err != nil {
		return nil, changedArchiveErr("the archive's manifest can't be read", err)
	}
	defer func() { _ = rc.Close() }() // read only
	raw, err := io.ReadAll(io.LimitReader(rc, maxManifestBytes+1))
	if err != nil || len(raw) > maxManifestBytes {
		return nil, changedArchiveErr("the archive's manifest can't be read", err)
	}
	var man ArchiveManifest
	if err := json.Unmarshal(raw, &man); err != nil {
		return nil, changedArchiveErr("the archive's manifest is damaged", err)
	}
	return &man, nil
}

// readManifest is the manifest of a backup archive this HOPS can read; any other is refused, saying why.
func readManifest(f *zip.File) (*ArchiveManifest, error) {
	man, err := decodeManifest(f)
	if err != nil {
		return nil, err
	}
	switch {
	case man.Format != archiveFormat:
		return nil, &NotUsableBackup{Why: notAHOPSBackup, Err: errors.New("the manifest isn't a HOPS backup manifest")}
	case man.FormatVersion > archiveFormatNow:
		return nil, &NotUsableBackup{Why: "it was made by a newer HOPS; update this HOPS first", Err: fmt.Errorf("archive format %d", man.FormatVersion)}
	case man.FormatVersion < archiveFormatOld:
		return nil, changedArchive("the archive's manifest has no valid format version")
	}
	return man, nil
}

// extractChecked unpacks one entry to dst, checking its size and fingerprint against the manifest.
func extractChecked(f *zip.File, want ArchiveFile, dst string, limit int64, words func(int64) string) (err error) {
	if f.UncompressedSize64 > uint64(limit) {
		return &NotUsableBackup{Why: "its backup is larger than " + words(limit) + ", the most HOPS accepts (Largest backup you can upload, in Settings › Global settings › Uploads)", Err: errors.New(f.Name)}
	}
	rc, err := f.Open()
	if err != nil {
		return changedArchiveErr(f.Name+" can't be read from the archive", err)
	}
	defer func() { _ = rc.Close() }() // read only
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return failure(addFromFileFailed, "unpacking "+f.Name, err)
	}
	defer func() {
		if cerr := out.Close(); cerr != nil && err == nil {
			err = failure(addFromFileFailed, "unpacking "+f.Name, cerr)
		}
	}()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), io.LimitReader(rc, limit+1))
	if err != nil {
		if isFileFailure(err) {
			return failure(addFromFileFailed, "unpacking "+f.Name, err)
		}
		return changedArchiveErr(f.Name+" is damaged in the archive", err)
	}
	if n > limit {
		return &NotUsableBackup{Why: "its backup is larger than " + words(limit) + ", the most HOPS accepts (Largest backup you can upload, in Settings › Global settings › Uploads)", Err: errors.New(f.Name)}
	}
	if n != want.Size {
		return changedArchive("%s is %d bytes but the manifest says %d (the archive was changed or damaged)", f.Name, n, want.Size)
	}
	if hex.EncodeToString(h.Sum(nil)) != want.SHA256 {
		return changedArchive("%s doesn't match its SHA-256 in the manifest (the archive was changed or damaged)", f.Name)
	}
	return nil
}

// unpackArchivePicture writes one picture of an archive to a new file in work (at most its listed size), working out
// its fingerprint as it goes, and checks it against the manifest: nothing is held in memory but a small buffer
// (Pi Zero, tenet 4). path: the file, for the caller to remove; err: the archive can't be used at all (or the file
// couldn't be written).
func unpackArchivePicture(p archivePicture, work string) (path string, size int64, err error) {
	rc, err := p.entry.Open()
	if err != nil {
		return "", 0, changedArchiveErr(p.entry.Name+" can't be read from the archive", err)
	}
	defer func() { _ = rc.Close() }() // read only
	out, err := os.CreateTemp(work, "picture-*")
	if err != nil {
		return "", 0, failure(addFromFileFailed, "making room for "+p.entry.Name, err)
	}
	path = out.Name()
	fail := func(e error) (string, int64, error) {
		_ = out.Close()     // already failing
		_ = os.Remove(path) // the work folder goes too, when the add ends
		return "", 0, e
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), io.LimitReader(rc, p.limit+1))
	if err != nil {
		if isFileFailure(err) {
			return fail(failure(addFromFileFailed, "unpacking "+p.entry.Name, err))
		}
		return fail(changedArchiveErr(p.entry.Name+" is damaged in the archive", err))
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(path) // the work folder goes too, when the add ends
		return "", 0, failure(addFromFileFailed, "unpacking "+p.entry.Name, err)
	}
	if n != p.limit || hex.EncodeToString(h.Sum(nil)) != p.sha {
		_ = os.Remove(path) // refused; the work folder goes too, when the add ends
		return "", 0, changedArchive("%s doesn't match its size and SHA-256 in the manifest (the archive was changed or damaged)", p.entry.Name)
	}
	return path, n, nil
}

// checkArchivePicture reads one picture of an archive through (at most its listed size plus one byte), without
// keeping it, and checks it against the manifest.
func checkArchivePicture(p archivePicture) error {
	rc, err := p.entry.Open()
	if err != nil {
		return changedArchiveErr(p.entry.Name+" can't be read from the archive", err)
	}
	defer func() { _ = rc.Close() }() // read only
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(rc, p.limit+1))
	if err != nil {
		return changedArchiveErr(p.entry.Name+" is damaged in the archive", err)
	}
	if n != p.limit || hex.EncodeToString(h.Sum(nil)) != p.sha {
		return changedArchive("%s doesn't match its SHA-256 in the manifest (the archive was changed or damaged)", p.entry.Name)
	}
	return nil
}

// writeLimited writes at most limit+1 bytes of r to a new file at path and answers how many it wrote.
func writeLimited(path string, r io.Reader, limit int64) (n int64, err error) {
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return 0, err
	}
	defer func() {
		if cerr := out.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()
	return io.Copy(out, io.LimitReader(r, limit+1))
}

func readHead(path string, n int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }() // read only
	head := make([]byte, n)
	got, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return head[:got], nil
}

// AddedWarning is what Add a backup from a file says of pictures the backup couldn't bring ("" when it came whole):
// how many, what a restore does with them, and where it says which (owner "a", 2026-12-08; R29).
func AddedWarning(a *AddedBackup) string {
	switch {
	case a.NoPictures:
		return "This file holds no pictures. If you restore it, what used an icon or background HOPS doesn't have " + restoreShows(false)
	case a.PicturesLeftOut == 1:
		return "1 picture it uses was missing or damaged in the file, so HOPS kept the backup without it. If you restore it, what used " +
			"that picture " + restoreShows(false)
	case a.PicturesLeftOut > 1:
		return counted.Text(a.PicturesLeftOut) + " pictures it uses were missing or damaged in the file, so HOPS kept the backup without " +
			"them. If you restore it, what used those pictures " + restoreShows(true)
	}
	return ""
}
