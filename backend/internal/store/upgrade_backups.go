package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// The upgrade's backups (plan phase 3.6b): before its one transaction, each old backup is read once, one at a
// time, in a work folder of its own (upgradeBackupsWork):
//
//  1. unpacked (a released HOPS's .db, or the upgrade's own .db.gz safety backup) and checked;
//  2. when its release's record says which version each picture name it uses had (its .images.json), that is
//     written into the copy as its picture-names table (oldPictureNamesTable), as Add a backup from a file
//     writes it for an old archive: the restore's conversion places its pictures by it, and it travels in the
//     backup's download. A name whose version the record couldn't tell isn't named: restoring that backup lists
//     its picture as missing (the upgrade's listing says so already, ChangeBackupPictureUnsure);
//  3. its content print (ContentPrint) taken on a scrubbed copy, as Add a backup from a file takes it, so a
//     download of it added back is refused as already listed;
//
// A backup that can't be read (damaged, or not a HOPS database) is recorded marked damaged, its print the
// fingerprint of its file's bytes, and listed (ChangeBackupUnreadable); it can't be restored. A failure of HOPS's
// own (the disk) stops the upgrade, which changed nothing.
//
// The copies with their names table replace the backup files only after the commit (a failed upgrade changes
// no file); one HOPS couldn't put in place is listed (ChangeBackupNamesNotKept). A stop between the commit and
// that (a power cut) is finished at the next start (tidyAtStart), as the old files' tidy is.

// upgradeBackupsWork is the work folder in the data folder: the copies, each named as its backup.
const upgradeBackupsWork = ".upgrade-backups"

// upgradeBackupPlain is the unpacked copy being read, in the work folder.
const upgradeBackupPlain = ".plain.db"

// ChangeBackupUnreadable: a backup (Old) that couldn't be read at the upgrade (Cause why): recorded as damaged.
const ChangeBackupUnreadable = "backup-unreadable"

// ChangeBackupNamesNotKept: a backup (Old) whose copy with the names of its pictures HOPS couldn't put in place
// (Cause why): restoring it lists its pictures as missing.
const ChangeBackupNamesNotKept = "backup-names-not-kept"

// prepareBackups reads each old backup of df (in the data folder dir) (see above), filling its print, its
// damage (at now) and its copy.
func prepareBackups(ctx context.Context, dir string, df *DataFolder, now int64) error {
	work := filepath.Join(dir, upgradeBackupsWork)
	// An earlier try's work folder (a stop before its commit): nothing in it was used.
	if err := os.RemoveAll(work); err != nil {
		return failure(upgradeWriteFailed, "removing an earlier try's copies of the backups", err)
	}
	if err := os.Mkdir(work, 0o700); err != nil {
		return failure(upgradeWriteFailed, "making a folder for copies of the backups", err)
	}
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

type backupPrep struct {
	ctx context.Context
	dir string
	now int64
}

func (u *backupPrep) backup(work string, b *oldBackup) error {
	src := filepath.Join(u.dir, oldBackupsDir, b.name)
	plain := filepath.Join(work, upgradeBackupPlain)
	defer removeCopy(plain) // the work copy; the folder goes after the commit, or at the next try
	compressed := strings.HasSuffix(b.name, ".gz")
	var err error
	if compressed {
		err = gunzipTo(src, plain, 0)
	} else {
		err = copyTo(src, plain)
	}
	var damaged *damagedFile
	if errors.As(err, &damaged) {
		return u.unreadableBackup(b, src, err)
	}
	if err != nil {
		return failure(upgradeWriteFailed, "copying the backup "+trunc(b.name), err)
	}
	var notUsable *NotUsableBackup
	if _, err := checkUploadedDatabase(u.ctx, plain); errors.As(err, &notUsable) {
		return u.unreadableBackup(b, src, err)
	} else if err != nil {
		return failure(upgradeWriteFailed, "reading the backup "+trunc(b.name), err)
	}
	if names := recordNames(b.record); len(names) > 0 {
		if err := writePictureNames(u.ctx, plain, upgradeWriteFailed, names); err != nil {
			return err
		}
		repl := filepath.Join(work, b.name)
		if compressed {
			err = gzipTo(plain, repl)
		} else {
			err = copyTo(plain, repl)
		}
		if err != nil {
			removeCopy(repl)
			return failure(upgradeWriteFailed, "writing the names of the pictures into a copy of the backup "+trunc(b.name), err)
		}
		info, err := os.Stat(repl)
		if err != nil {
			return failure(upgradeWriteFailed, "reading the copy of the backup "+trunc(b.name), err)
		}
		b.replacement, b.size = repl, info.Size()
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
	f, err := os.Open(src)
	if err != nil {
		return failure(upgradeWriteFailed, "reading the backup "+trunc(b.name), err)
	}
	defer func() { _ = f.Close() }() // read only
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return failure(upgradeWriteFailed, "reading the backup "+trunc(b.name), err)
	}
	b.content = hex.EncodeToString(h.Sum(nil))
	b.damaged, b.damagedAt = trunc(why.Error()), u.now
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
	uri, err := database.SQLiteFileURI(path, "mode=rw")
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

// placeBackupCopies puts each copy left in the work folder in place of its backup, then removes the folder:
// after the upgrade's commit, and at a start that finds the folder (a stop between the commit and this). A
// copy whose backup isn't there any more is dropped; one HOPS couldn't put in place is listed.
func placeBackupCopies(dir string) []Change {
	work := filepath.Join(dir, upgradeBackupsWork)
	entries, err := os.ReadDir(work)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return []Change{{Kind: ChangeBackupNamesNotKept, Old: upgradeBackupsWork, Cause: err.Error()}}
	}
	var out []Change
	backups := filepath.Join(dir, oldBackupsDir)
	placed := false
	for _, e := range entries {
		n := e.Name()
		if !e.Type().IsRegular() || !strings.HasPrefix(n, backupNamePrefix) {
			continue // the work copy (".plain.db") or its journal: removed with the folder
		}
		target := filepath.Join(backups, n)
		if _, err := os.Stat(target); errors.Is(err, fs.ErrNotExist) {
			continue // its backup was deleted since: the copy goes with the folder
		} else if err != nil {
			out = append(out, Change{Kind: ChangeBackupNamesNotKept, Old: n, Cause: err.Error()})
			continue
		}
		if err := os.Rename(filepath.Join(work, n), target); err != nil {
			out = append(out, Change{Kind: ChangeBackupNamesNotKept, Old: n, Cause: err.Error()})
			continue
		}
		placed = true
	}
	if placed {
		if err := syncDir(backups); err != nil {
			out = append(out, Change{Kind: ChangeBackupNamesNotKept, Old: oldBackupsDir, Cause: fmt.Sprintf("saving the backups folder: %v", err)})
		}
	}
	if err := os.RemoveAll(work); err != nil {
		out = append(out, Change{Kind: ChangeCopyNotRemoved, Old: upgradeBackupsWork, Reason: reasonThisStart, Cause: err.Error()})
	}
	return out
}
