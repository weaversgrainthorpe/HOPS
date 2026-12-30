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
	"path/filepath"
	"sort"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
)

// The upgrade's backups (plan phase 3.6b): before its one transaction, each old backup is read once, one at a
// time, from a work copy in the backups folder (upgradePrintWork), never from the user's file itself, into which no
// picture names are ever written (the controller's ruling on S9, 2026-12-05); after the commit, a released HOPS's own
// backups lose only their sign-ins (cleanOlderBackups, below; owner, 2026-12-17):
//
//  1. unpacked (a released HOPS's .db, or the upgrade's own .db.gz safety backup) and checked;
//  2. its content print (ContentPrint) taken on the work copy, with its picture names written in and scrubbed, as
//     its download is made, so a download of it added back is refused as already listed;
//  3. the work copy deleted.
//
// Which picture each of its picture names was (its release's .images.json record) is written into HOPS's own
// database, beside the pictures it needs (backup_picture_names, in the transaction): restoring the backup, or
// downloading it, writes those names into HOPS's own unpacked copy for the one-off conversion. A name whose
// version the record couldn't tell isn't named: restoring that backup lists its picture as missing (the upgrade's
// listing says so already, ChangeBackupPictureUnsure).
//
// A backup that can't be read (damaged, or not a HOPS database) is recorded marked damaged, its print the
// fingerprint of its file's bytes, and listed (ChangeBackupUnreadable); it can't be restored. A file HOPS isn't allowed
// to read (backupNotRead), and a failure of HOPS's own (the disk), stop the upgrade, which changed nothing.

// upgradePrintWork is the work copy of the backup being read, in the backups folder; one a stopped try left is
// removed by the next try, and by the clean-up of the backups folder's temporary files (SweepBackupTemps).
const upgradePrintWork = backupTempPrefix + "upgrade-print.db"

// ChangeBackupUnreadable: a backup (Old) that couldn't be read at the upgrade (Cause why): recorded as damaged.
const ChangeBackupUnreadable = "backup-unreadable"

// ChangeBackupUnchecked: a backup (Old) HOPS couldn't check at the upgrade (Cause why): listed as usual, never
// marked damaged; it is checked again when it is restored (3.6b review S11).
const ChangeBackupUnchecked = "backup-unchecked"

// prepareBackups reads each old backup of df (in the data folder dir) (see above), filling its print and its
// damage (at now).
func prepareBackups(ctx context.Context, dir string, df *DataFolder, now int64) error {
	work := filepath.Join(dir, oldBackupsDir, upgradePrintWork)
	removeCopy(work) // an earlier try's: nothing in it was used
	p := &backupPrep{ctx: ctx, dir: dir, now: now}
	for _, b := range df.backups {
		if b.size == 0 {
			continue // listed as not a backup (ChangeBackupNotRecorded)
		}
		if err := p.backup(work, b); err != nil {
			return err
		}
	}
	return nil
}

// backupNotRead: HOPS couldn't open or read a backup's own file (it isn't allowed to, say), so it can't tell what the
// backup holds. Not damage: the admin can put it right (upgradeBackupNotReadToDo).
type backupNotRead struct {
	file string
	err  error
}

func (e *backupNotRead) Error() string { return "reading the backup " + e.file + ": " + e.err.Error() }
func (e *backupNotRead) Unwrap() error { return e.err }

type backupPrep struct {
	ctx context.Context
	dir string
	now int64
}

func (u *backupPrep) backup(plain string, b *oldBackup) error {
	src := filepath.Join(u.dir, oldBackupsDir, b.name)
	defer removeCopy(plain) // the work copy; one left is removed by the next try
	var err error
	if strings.HasSuffix(b.name, ".gz") {
		err = gunzipTo(src, plain, 0)
	} else {
		err = copyTo(src, plain)
	}
	var damaged *damagedFile
	if errors.As(err, &damaged) {
		return u.unreadableBackup(b, src, err)
	}
	var at *fs.PathError
	if errors.As(err, &at) && at.Path == src {
		return &backupNotRead{b.name, err}
	}
	if err != nil {
		return failure(upgradeWriteFailed, "copying the backup "+trunc(b.name), err)
	}
	var notUsable *NotUsableBackup
	var unchecked *BackupUnchecked
	if _, err := checkUploadedDatabase(u.ctx, plain); errors.As(err, &notUsable) {
		return u.unreadableBackup(b, src, err)
	} else if errors.As(err, &unchecked) {
		// Couldn't check is not damaged (3.6b review S11): listed as it is, checked again when it is restored.
		if err := u.filePrint(b, src); err != nil {
			return err
		}
		b.unchecked = trunc(unchecked.Err.Error())
		return nil
	} else if err != nil {
		return failure(upgradeWriteFailed, "reading the backup "+trunc(b.name), err)
	}
	// Its names, as restoring or downloading it writes them into HOPS's unpacked copy (nameOldPictures), so a
	// download of it added back is found already listed.
	if names := recordNames(b.record); len(names) > 0 {
		if err := writePictureNames(u.ctx, plain, upgradeWriteFailed, names); err != nil {
			return err
		}
	}
	if _, err := scrubAnyForm(u.ctx, plain); err != nil {
		return err
	}
	print, err := printOf(u.ctx, plain)
	if err != nil {
		return failure(upgradeWriteFailed, "fingerprinting the backup "+trunc(b.name), err)
	}
	b.content = print
	return nil
}

// unreadableBackup records b as damaged (why), its print the fingerprint of its file's bytes: it can be listed,
// downloaded and deleted, never restored.
func (u *backupPrep) unreadableBackup(b *oldBackup, src string, why error) error {
	if err := u.filePrint(b, src); err != nil {
		return err
	}
	b.damaged, b.damagedAt = trunc(why.Error()), u.now
	return nil
}

// filePrint gives b, which couldn't be read or checked, the fingerprint of its file's bytes as its print.
func (u *backupPrep) filePrint(b *oldBackup, src string) error {
	f, err := os.Open(src)
	if err != nil {
		return &backupNotRead{b.name, err}
	}
	defer func() { _ = f.Close() }() // read only
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return &backupNotRead{b.name, err}
	}
	b.content = hex.EncodeToString(h.Sum(nil))
	return nil
}

// recordNames is a backup record's names, sorted: "icons/router.png" → the version it uses.
func recordNames(record map[string]string) []pictureName {
	out := make([]pictureName, 0, len(record))
	for k, sha := range record {
		if isSHA256(sha) {
			out = append(out, pictureName{path: k, sha: sha})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out
}

// nameOldPictures writes into HOPS's own unpacked copy at path of the backup b (in the form form, as scrubAnyForm
// or the check answered it) which picture each of its old picture names was, as HOPS recorded them at the upgrade
// (backup_picture_names), so the one-off conversion at its restore finds them, and a download of it carries them.
// Only an older form, and only when the copy holds no names of its own (one added from an old archive has them
// inside it). plain is the words of a failure.
func nameOldPictures(ctx context.Context, q querier, b *Backup, path, form, plain string) error {
	if form == FormNew || form == FormEmpty {
		return nil
	}
	var names []pictureName
	err := eachRow(ctx, q, `SELECT path, picture_sha256 FROM backup_picture_names WHERE backup_id = ? ORDER BY path`,
		func(s scanner) error {
			var n pictureName
			if err := s.Scan(&n.path, &n.sha); err != nil {
				return err
			}
			names = append(names, n)
			return nil
		}, b.ID)
	if err != nil {
		return failure(plain, "reading which picture each of the backup's picture names was", err)
	}
	if len(names) == 0 {
		return nil
	}
	db, err := openCopyReadOnly(path)
	if err != nil {
		return failure(plain, "opening the unpacked backup", err)
	}
	var n int
	err = db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, oldPictureNamesTable).Scan(&n)
	if cerr := db.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return failure(plain, "looking for the backup's own picture names", err)
	}
	if n > 0 {
		return nil
	}
	return writePictureNames(ctx, path, plain, names)
}

// printOf is the ContentPrint of the database copy at path.
func printOf(ctx context.Context, path string) (string, error) {
	db, err := openCopyReadOnly(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = db.Close() }() // read only
	return ContentPrint(ctx, db)
}

// removeCopy removes a work copy and its journal (HOPS's own temporary files; one left is removed by the next try).
func removeCopy(path string) {
	_ = os.Remove(path + "-journal")
	_ = os.Remove(path)
}

// writePictureNames writes, into the old-form copy at path, which fingerprint each old picture address had
// (the names table; any earlier one replaced). plain is the words of a failure.
func writePictureNames(ctx context.Context, path, plain string, names []pictureName) error {
	uri, err := sqlitefile.URI(path, "mode=rw")
	if err != nil {
		return failure(plain, "naming the backup", err)
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return failure(plain, "opening the backup", err)
	}
	defer func() { _ = db.Close() }() // the success path closes it and checks the error
	db.SetMaxOpenConns(1)
	err = inTxAs(ctx, db, plain, func(q querier) error {
		if _, err := q.ExecContext(ctx, `DROP TABLE IF EXISTS `+oldPictureNamesTable); err != nil {
			return failure(plain, "noting the backup's pictures", err)
		}
		if _, err := q.ExecContext(ctx, `CREATE TABLE `+oldPictureNamesTable+` (path TEXT PRIMARY KEY, sha256 TEXT NOT NULL) STRICT`); err != nil {
			return failure(plain, "noting the backup's pictures", err)
		}
		for _, n := range names {
			if _, err := q.ExecContext(ctx, `INSERT INTO `+oldPictureNamesTable+` (path, sha256) VALUES (?, ?)`, n.path, n.sha); err != nil {
				return failure(plain, "noting the backup's pictures", err)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := db.Close(); err != nil {
		return failure(plain, "finishing the backup", err)
	}
	return nil
}

// ---- the older backups' sign-ins (owner, 2026-12-17: "Yes, clean them") ------------------------------------------

// A released HOPS's own backups (the plain .db files 2.x, 3.0 and 3.1 made in backups/) held its admin password and
// sign-ins that hadn't run out (f4 research). After the upgrade's commit each loses them, by the one older-form scrub
// (scrubOldForm), as every backup HOPS adds does (R17: backups hold nothing that can sign in); everything else in it
// stays, so it can still be restored here (a restore asks for a new password) or put back under its own release
// (`hops reset-password` gives it one). HOPS's own backups (.db.gz) are scrubbed already.
//
// Each is scrubbed in a copy beside it, which replaces it only when the scrub checked out, with the file's own saved
// date and permissions, so a failed clean leaves the file as it was. One that couldn't be cleaned is a listing line
// naming it, what it still holds and what to do (ChangeBackupNotCleaned); the upgrade carries on.

const (
	// ChangeBackupsCleaned: Count backups an older HOPS made lost its admin password and sign-ins.
	ChangeBackupsCleaned = "backups-cleaned"
	// ChangeBackupNotCleaned: a backup an older HOPS made (Old, its file; At, when it was made) that HOPS couldn't
	// clean (Cause why): it may still hold the old admin password and sign-ins.
	ChangeBackupNotCleaned = "backup-not-cleaned"
)

// upgradeCleanWork is the copy a backup is cleaned in, in the backups folder (swept at start, SweepBackupTemps).
const upgradeCleanWork = backupTempPrefix + "upgrade-clean.db"

// Test hook: the clean's scrub, which tests make fail (as oldSafetyScrub).
var cleanBackupScrub = scrubAnyForm

// olderBackup is one of a released HOPS's own backups: its file in the backups folder, and when it was made.
type olderBackup struct {
	name   string
	madeAt int64
}

// isOlderBackupFile: the file name is one a released HOPS gave its own backups (hops-backup-….db, never this
// HOPS's .db.gz).
func isOlderBackupFile(name string) bool {
	return strings.HasPrefix(name, "hops-backup-") && strings.HasSuffix(name, ".db")
}

// cleanOlderBackups cleans each backup in list, in the backups folder of the data folder dir: the listing's lines
// (one for those cleaned, ChangeBackupsCleaned; one for each that couldn't be, ChangeBackupNotCleaned), and the new
// size of each file cleaned, for its backups row.
func cleanOlderBackups(ctx context.Context, dir string, list []olderBackup) (lines []Change, sizes map[string]int64) {
	folder := filepath.Join(dir, oldBackupsDir)
	sizes = map[string]int64{}
	for _, b := range list {
		size, err := cleanOlderBackup(ctx, folder, b.name)
		if err != nil {
			lines = append(lines, Change{Kind: ChangeBackupNotCleaned, Old: b.name, At: b.madeAt, Cause: technicalOf(err)})
			continue
		}
		sizes[b.name] = size
	}
	if len(sizes) > 0 {
		lines = append([]Change{{Kind: ChangeBackupsCleaned, Count: len(sizes)}}, lines...)
	}
	return lines, sizes
}

// cleanOlderBackup scrubs the backup file name in folder through a copy, and answers its new size.
func cleanOlderBackup(ctx context.Context, folder, name string) (int64, error) {
	src, work := filepath.Join(folder, name), filepath.Join(folder, upgradeCleanWork)
	removeCopy(work) // an earlier try's: nothing in it was used
	defer removeCopy(work)
	info, err := os.Stat(src)
	if err != nil {
		return 0, err
	}
	if err := copyTo(src, work); err != nil {
		return 0, err
	}
	if _, err := cleanBackupScrub(ctx, work); err != nil {
		return 0, err
	}
	if err := os.Chmod(work, info.Mode().Perm()); err != nil {
		return 0, err
	}
	// Its own saved date: a released HOPS listed its backups by it, and HOPS reads it for one with no time in its name.
	if err := keepSavedDate(work, info); err != nil {
		return 0, err
	}
	if err := os.Rename(work, src); err != nil {
		return 0, err
	}
	after, err := os.Stat(src)
	if err != nil {
		return 0, err
	}
	return after.Size(), nil
}

// setBackupSizes writes each cleaned backup's new size into its backups row (Settings › Backups shows it).
func setBackupSizes(ctx context.Context, q querier, sizes map[string]int64) error {
	for _, name := range sortedKeys(sizes) {
		if _, err := q.ExecContext(ctx, `UPDATE backups SET bytes = ? WHERE file_name = ?`, sizes[name], name); err != nil {
			return failure(noticeFailed, "noting a cleaned backup's size", err)
		}
	}
	return nil
}

// olderBackupsOf are the released HOPS's own backups the upgrade read in df (an empty file isn't a backup).
func olderBackupsOf(df *DataFolder) []olderBackup {
	var out []olderBackup
	for _, b := range df.backups {
		if b.size > 0 && isOlderBackupFile(b.name) {
			out = append(out, olderBackup{name: b.name, madeAt: b.madeAt})
		}
	}
	return out
}

// olderBackupsListed are the released HOPS's own backups HOPS lists (Settings › Backups), for a start that resumes
// the upgrade's tidy (tidyAtStart).
func olderBackupsListed(ctx context.Context, db *sql.DB) ([]olderBackup, error) {
	rows, err := ListBackups(ctx, db)
	if err != nil {
		return nil, err
	}
	var out []olderBackup
	for _, b := range rows {
		if isOlderBackupFile(b.FileName) {
			out = append(out, olderBackup{name: b.FileName, madeAt: b.MadeAt})
		}
	}
	return out, nil
}
