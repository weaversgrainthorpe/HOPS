package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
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
// listed, as for any missing picture (Settings › Database › Removed pictures, event "restore"). The backgrounds
// list a released HOPS kept beside its database travels in the backup's copy (database's
// hops_backup_backgrounds table); a backup from before it had none keeps only what the dashboards name.

// restoreConvertNoAdmin: the restored backup's admin account couldn't be kept (StageRestore writes it). Only the why:
// what to do (restoreAgainAsks) is said last, after "HOPS is still running …" (review 3.6c list r9, R9-7).
const restoreConvertNoAdmin = "the backup's admin account couldn't be kept"

// restoreAgain and restoreAgainAsks are a failed restore's "try again", naming the row's icon-only Restore button the
// one way (database.RestoreButton; round 9 of the 3.6c list fixes, item 3): restoring again asks for a new password
// when the backup's admin account is what failed.
const (
	restoreAgain     = "To try again: on Settings › Backups, click " + database.RestoreButton + " on the backup's row"
	restoreAgainAsks = restoreAgain + "; HOPS then asks for a new password"
)

// RestoreConversion is what the conversion of a restored older backup did.
type RestoreConversion struct {
	// Form is the older form converted ("" when the staged file was already in this HOPS's form).
	Form string
	// Listed is how many lines its listing of changes holds.
	Listed int
	// Earlier: the staged file was converted at an earlier try (a stop before the swap); its form and listing
	// are in the file's own notices.
	Earlier bool
	// Removed: the pictures the conversion couldn't find or copy, removed (their addresses as the backup had them).
	Removed []string
	// NoBackgroundsList: the backup was made before backups held the backgrounds list, so the restored list holds
	// only the backgrounds its picture names name.
	NoBackgroundsList bool
	// changes: its list's lines (read back from the staged file when Earlier), written to HOPS's log by ApplyRestore
	// once the restored data is in place, never before (review r22, R22-1).
	changes []Change
}

// ConvertRestored converts the staged file at stagedPath, when it is in an older form, in place: one
// transaction, all or nothing (a stop leaves it as it was, and the next start tries again). dataDir is HOPS's
// data folder (its pictures folder, and the one-time copy's temporary files); release is this HOPS's.
func ConvertRestored(ctx context.Context, stagedPath, dataDir, release string, fetch Fetch, now int64) (*RestoreConversion, error) {
	out := &RestoreConversion{}
	if _, err := os.Stat(stagedPath); err != nil {
		return nil, failure(restoreConvertFailed, "finding the staged file", err)
	}
	uri, err := database.SQLiteFileURI(stagedPath, "mode=rw&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, failure(restoreConvertFailed, "naming the staged file", err)
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return nil, failure(restoreConvertFailed, "opening the staged file", err)
	}
	defer func() { _ = db.Close() }() // the conversion's own transaction says whether it took
	db.SetMaxOpenConns(1)
	form, doc, err := findForm(ctx, db)
	if err != nil {
		return nil, err
	}
	switch form {
	case FormNew:
		_, out.Earlier, err = DoneOnce(ctx, db, onceRestoreConverted)
		if err != nil {
			return nil, err
		}
		if out.Earlier {
			if _, out.NoBackgroundsList, err = DoneOnce(ctx, db, onceRestoreNoBackgroundsList); err != nil {
				return nil, err
			}
			// The list the earlier try made, for HOPS's log when the restore is in place (that try logged nothing).
			if out.changes, err = readListing(ctx, db, upgradeNoticeKind, ReleaseOf(release)); err != nil {
				return nil, err
			}
		}
		return out, nil
	case FormEmpty:
		return nil, failure(restoreConvertFailed, "reading the staged file", errors.New("an empty database"))
	}
	out.Form = form
	dir := filepath.Clean(dataDir)
	u := &upgrade{ctx: ctx, db: db, dir: dir, release: release, form: OldForm(form), doc: doc, now: now, restore: true}
	if u.old, err = ReadOldTables(ctx, db, u.form); err != nil {
		return nil, err
	}
	if u.df, err = restoredFolder(ctx, db, dir); err != nil {
		return nil, err
	}
	out.NoBackgroundsList = u.df.bgList == nil
	oc, err := u.dryRunOld()
	if err != nil {
		return nil, err
	}
	addrs, err := FindOutside(doc, oc, u.df)
	if err != nil {
		return nil, err
	}
	if u.outside, err = CopyOutsideOnce(ctx, db, dir, addrs, fetch); err != nil {
		return nil, err
	}
	defer func() { _ = u.outside.Close() }() // its temporary files; one left is removed (and said) at the next start
	var changes []Change
	err = NewPictures(filepath.Join(dir, newPicturesDir)).withPicturesAs(ctx, db, restoreConvertFailed, "the restore",
		func(tx *sql.Tx, add *Adder) error {
			var err error
			changes, err = u.write(tx, add)
			return err
		})
	if err != nil {
		return nil, err
	}
	out.Listed, out.changes = len(changes), changes // logged once the restore is in place (ApplyRestore), never here
	if out.Removed, err = removedAt(ctx, db, now); err != nil {
		return nil, err
	}
	return out, nil
}

// removedAt are the addresses of the pictures the restore's list made at now removed.
func removedAt(ctx context.Context, db *sql.DB, now int64) ([]string, error) {
	var out []string
	err := eachRow(ctx, db, `SELECT r.address FROM removed_pictures r JOIN picture_removals p ON p.id = r.removal_id
WHERE p.event = 'restore' AND p.happened_at = ? ORDER BY r.position`, func(s scanner) error {
		var a string
		if err := s.Scan(&a); err != nil {
			return err
		}
		out = append(out, a)
		return nil
	}, now)
	if err != nil {
		return nil, failure(restoreConvertFailed, "reading the pictures the conversion removed", err)
	}
	return out, nil
}

// restoreConvertFailed: the conversion of an older backup at its restore failed.
const restoreConvertFailed = "the backup is from an older HOPS, and HOPS couldn't convert it to the form it uses now, so " +
	"nothing was restored. Choose another backup on Settings › Backups, and please report this one, with the Details, in " + plainerr.ReportWhere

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
	for _, n := range names {
		folder, file, ok := strings.Cut(n.path, "/")
		if !ok || file == "" || strings.Contains(file, "/") || (folder != oldIconsDir && folder != oldBackgroundsDir) {
			continue // not one of a released HOPS's picture folders: nothing points at it
		}
		f, err := pictureByPrint(pictures, n.sha)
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

// pictureByPrint is the picture file with fingerprint sha in HOPS's pictures folder, read and checked; nil when
// there is none with those bytes.
func pictureByPrint(pictures, sha string) (*oldFile, error) {
	if !isSHA256(sha) {
		return nil, nil
	}
	matches, err := filepath.Glob(filepath.Join(pictures, sha+".*"))
	if err != nil {
		return nil, failure(restoreConvertFailed, "looking for a picture", err)
	}
	pf := &DataFolder{dir: pictures}
	for _, m := range matches {
		f, err := pf.fingerprint(filepath.Base(m))
		if err != nil {
			return nil, err
		}
		if f.sha == sha {
			return f, nil
		}
	}
	return nil, nil
}

// readBackupBackgrounds reads the backgrounds list a released HOPS put in each backup's copy
// (hops_backup_backgrounds: present 0 when it had none); nil when there is none.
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
