package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
)

// Converting an older backup at its restore (design §4.5 step 2a; plan phase 3.6b). The one-off converter is
// the upgrade's own (upgrade.go: the old tables, the dashboards document, the pictures through the one door, the
// one-time copy of outside pictures, tenet 10, listed with the event "restore"), run on the staged file, before
// the carry and the swap. What differs is only where the old pictures are: a released HOPS kept them in icons/
// and backgrounds/ beside its database; a backup of it holds only addresses ("/icons/router.png"). Which picture
// each address was is in the backup's own copy (oldPictureNamesTable: "icons/router.png" → its fingerprint), whose
// file is in HOPS's pictures folder:
//   - a backup added from an old archive got the table from the archive's pictures (phase 3.6a);
//   - a backup HOPS already had at the upgrade: HOPS kept that release's record of the picture versions it uses
//     in its own database (backup_picture_names, at the upgrade), and StageRestore writes it into the staged copy
//     (nameOldPictures); the user's backup file is never written (the controller's ruling on S9).
//
// An address the table doesn't name (a backup whose record couldn't tell which version a name had, or had no
// record), or whose picture isn't in the pictures folder, is a picture the converter can't find: removed and
// listed, as for any missing picture (Settings › Database › Removed pictures, event "restore"). A released HOPS
// (3.1.0 and older) kept its backgrounds list beside its database and put it in no backup, so a backup it made
// brings only the backgrounds its dashboards name: the usual case. Only the safety backup this HOPS makes of older
// data before its upgrade holds the list (the hops_backup_backgrounds table, old_safety_backup.go).

// restoreConvertNoAdmin: the restored backup's admin account couldn't be kept (StageRestore writes it). Only the why:
// what to do (restoreAgainAsks) is said last, after "HOPS is still running …" (review 3.6c list r9, R9-7).
const restoreConvertNoAdmin = "the backup's admin account couldn't be kept"

// restoreAgain and restoreAgainAsks are a failed restore's "try again", naming the row's icon-only Restore button the
// one way (dbcheck.RestoreButton; round 9 of the 3.6c list fixes, item 3): restoring again asks for a new password
// when the backup's admin account is what failed.
const (
	restoreAgain     = "To try again: on Settings › Backups, click " + dbcheck.RestoreButton + " on the backup's row"
	restoreAgainAsks = restoreAgain + "; HOPS then asks for a new password"
)

// ConvertRestored converts the staged file at stagedPath, when it is in an older form, in place: one
// transaction, all or nothing (a stop leaves it as it was, and the next start tries again). dataDir is HOPS's
// data folder (its pictures folder, and the one-time copy's temporary files); release is this HOPS's.
func ConvertRestored(ctx context.Context, stagedPath, dataDir, release string, fetch Fetch, now int64) error {
	if _, err := os.Stat(stagedPath); err != nil {
		return failure(restoreConvertFailed, "finding the staged file", err)
	}
	uri, err := sqlitefile.URI(stagedPath, "mode=rw&_pragma=foreign_keys(1)")
	if err != nil {
		return failure(restoreConvertFailed, "naming the staged file", err)
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return failure(restoreConvertFailed, "opening the staged file", err)
	}
	defer func() { _ = db.Close() }() // the conversion's own transaction says whether it took
	db.SetMaxOpenConns(1)
	form, doc, err := findForm(ctx, db)
	if err != nil {
		return err
	}
	switch form {
	case FormNew:
		return nil // made by this HOPS, or converted at an earlier start that stopped before the swap
	case FormEmpty:
		return failure(restoreConvertFailed, "reading the staged file", errors.New("an empty database"))
	}
	dir := filepath.Clean(dataDir)
	u := &upgrade{ctx: ctx, db: db, dir: dir, release: release, form: OldForm(form), doc: doc, now: now, restore: true}
	if u.old, err = ReadOldTables(ctx, db, u.form); err != nil {
		return err
	}
	if u.df, err = restoredFolder(ctx, db, dir); err != nil {
		return err
	}
	oc, err := u.dryRunOld()
	if err != nil {
		return err
	}
	addrs, err := FindOutside(doc, oc, u.df)
	if err != nil {
		return err
	}
	if u.outside, err = CopyOutsideOnce(ctx, db, dir, addrs, fetch); err != nil {
		return err
	}
	defer func() { _ = u.outside.Close() }() // its temporary files; one left is removed (and said) at the next start
	// Its list of changes is logged once the restore is in place (logRestored), never here.
	return NewPictures(filepath.Join(dir, newPicturesDir)).withPicturesAs(ctx, db, restoreConvertFailed, "the restore",
		func(tx *sql.Tx, add *Adder) error {
			_, err := u.write(tx, add)
			return err
		})
}

// restoreConvertFailed: the conversion of an older backup at its restore failed.
const restoreConvertFailed = "the backup is from an older HOPS, and HOPS couldn't convert it to the form it uses now, so " +
	"nothing was restored. Choose another backup on Settings › Backups, and please report this one" + plainerr.ReportWithLogs

// restoredFolder is the "old data folder" of a restored backup: its picture names (each found in HOPS's
// pictures folder by its fingerprint) and its backgrounds list, read from the staged copy.
func restoredFolder(ctx context.Context, db *sql.DB, dataDir string) (*DataFolder, error) {
	df := &DataFolder{dir: dataDir, icons: map[string]*oldFile{}, bgFiles: map[string]*oldFile{}, attic: map[string]*oldFile{},
		atticNames: map[string][]string{}, atticUnknown: map[string][]string{}, restored: true}
	names, err := readOldPictureNames(ctx, db)
	if err != nil {
		return nil, err
	}
	pictures := filepath.Join(dataDir, newPicturesDir)
	// Not being able to look in the folder is never "the pictures are gone": the restore stops, and takes nothing out.
	files, err := os.ReadDir(pictures)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, restoreRefused(causePicturesUnseen, err.Error())
	}
	for _, n := range names {
		folder, file, ok := strings.Cut(n.path, "/")
		if !ok || file == "" || strings.Contains(file, "/") || (folder != oldIconsDir && folder != oldBackgroundsDir) {
			continue // not one of a released HOPS's picture folders: nothing points at it
		}
		f, err := pictureByPrint(pictures, files, n.sha)
		if err != nil {
			return nil, err
		}
		if f == nil {
			continue // not in the pictures folder: the converter lists it as missing where it is used
		}
		f.rel = n.path
		if folder == oldIconsDir {
			df.icons[file] = f
		} else {
			df.bgFiles[file] = f
		}
	}
	list, err := readBackupBackgrounds(ctx, db)
	if err != nil {
		return nil, err
	}
	df.bgList = list
	return df, nil
}

type pictureName struct{ path, sha string }

// readOldPictureNames reads the staged copy's names table; none when it has none.
func readOldPictureNames(ctx context.Context, db *sql.DB) ([]pictureName, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, oldPictureNamesTable).Scan(&n); err != nil {
		return nil, failure(restoreConvertFailed, "looking for the backup's picture names", err)
	}
	if n == 0 {
		return nil, nil
	}
	var out []pictureName
	err := eachRow(ctx, db, `SELECT path, sha256 FROM `+oldPictureNamesTable+` ORDER BY path`, func(s scanner) error {
		var p pictureName
		if err := s.Scan(&p.path, &p.sha); err != nil {
			return err
		}
		out = append(out, p)
		return nil
	})
	if err != nil {
		return nil, failure(restoreConvertFailed, "reading the backup's picture names", err)
	}
	return out, nil
}

// pictureByPrint is the picture file with fingerprint sha in HOPS's pictures folder (files: what is in it), read and
// checked; nil when there is none with those bytes. One HOPS can't read stops the restore, as the folder does.
func pictureByPrint(pictures string, files []fs.DirEntry, sha string) (*oldFile, error) {
	if !isSHA256(sha) {
		return nil, nil
	}
	pf := &DataFolder{dir: pictures}
	for _, e := range files {
		if !strings.HasPrefix(e.Name(), sha+".") {
			continue
		}
		f, err := pf.fingerprint(e.Name())
		if err != nil {
			return nil, restoreRefused(causePicturesUnseen, err.Error())
		}
		if f.sha == sha {
			return f, nil
		}
	}
	return nil, nil
}

// readBackupBackgrounds reads the backgrounds list this HOPS put in the safety backup it made of older data before its
// upgrade (hops_backup_backgrounds: present 0 when there was no list); nil when there is none, as in every backup a
// released HOPS made.
func readBackupBackgrounds(ctx context.Context, db *sql.DB) (*oldBackgroundList, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'hops_backup_backgrounds'`).Scan(&n); err != nil {
		return nil, failure(restoreConvertFailed, "looking for the backup's backgrounds list", err)
	}
	if n == 0 {
		return nil, nil
	}
	var present int
	var data sql.NullString
	err := db.QueryRowContext(ctx, `SELECT present, data FROM hops_backup_backgrounds LIMIT 1`).Scan(&present, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, failure(restoreConvertFailed, "reading the backup's backgrounds list", err)
	}
	if present == 0 || strings.TrimSpace(data.String) == "" {
		return nil, nil
	}
	var l oldBackgroundList
	if err := json.Unmarshal([]byte(data.String), &l); err != nil {
		return nil, failure(restoreConvertFailed, "reading the backup's backgrounds list", fmt.Errorf("it isn't what HOPS wrote: %w", err))
	}
	return &l, nil
}
