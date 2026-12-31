package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Facts about backups (design §2.8, §4.5; plan phase 1.6). Each backup file has one row in backups:
// when it was made (made_at, HOPS's clock), why, whether it is pinned (one value, Task 198), whether it
// was found damaged, and its size; its picture set (backup_picture_sets, backup_set_pictures) lists the pictures it
// needs, so a picture stays while any backup needs it (the sweep, usage.go). Backups needing the same pictures as the
// newest share its set (Task 5.A7b), so backups of the same pictures record them once. These tables are carried across a restore (carry.go).
//
// Wired since phase 3.6a: Settings › Backups works from these tables (api/backups_tables.go).
//
// Keep rule (owner: "Everything stored has a limit"): one row per backup file; the rotation
// (PlanRotation) deletes the older unpinned ones; a picture set goes, with its rows, once no backup uses it
// (dropUnusedPictureSets).

// BackupChangeMaxChars is the most characters a backup's before_change holds (tables.go): the change's words name at
// most a few things, each shortened (api's quoteChangeName), so a label never reaches it unless a file was altered.
const BackupChangeMaxChars = 300

// usableBackupChange: s fits before_change (BackupChangeMaxChars at most, no control characters), as HOPS writes it.
func usableBackupChange(s string) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= BackupChangeMaxChars &&
		!strings.ContainsFunc(s, unicode.IsControl)
}

// ErrNoBackup: no backup has that id (it may have been deleted meanwhile).
var ErrNoBackup = errors.New("that backup isn't there any more; reload the page")

// The plain words of the backups' failures.
const (
	backupRecordFailed = "couldn't record the backup's details. The backup file is deleted, so no backup is " +
		"listed without them. Try again; if it keeps happening, restart HOPS from Settings › Global settings"
	backupReadFailed = "couldn't read the list of backups. Reload the page; if it keeps happening, restart HOPS " +
		"from Settings › Global settings"
	backupFolderUnreadable = "couldn't look in the backups folder, so HOPS can't tell which backups are there. " +
		"Check the folder HOPS keeps its data in can be read, then reload the page"
)

// pinnedFromTheStart: the reasons whose backups start pinned (owner, Task 198; tenet 9: "The backups you make
// or add from a file, and the safety backups before an upgrade, a restore or a factory reset, start pinned").
// The rest (startup, before-save) start unpinned.
var pinnedFromTheStart = []string{backupByYou, backupAdded, backupBeforeRestore, backupBeforeReset, backupBeforeUpgrade}

// StartsPinned says whether a backup made for reason starts pinned.
func StartsPinned(reason string) bool { return slices.Contains(pinnedFromTheStart, reason) }

// NewBackup is a backup file that has just been written, to record.
type NewBackup struct {
	FileName  string
	MadeAt    int64  // when the data was backed up (an added one: its archive's own time), ms UTC
	AddedAt   int64  // an added backup only: when it was added; 0 otherwise
	Reason    string // one of BackupReasons
	UpgradeTo string // a before-upgrade backup only: the release it was for
	// BeforeChange: a backup before a change (or one added from a file that carried it) only: the change it came
	// before, in plain words ("saving \"My Lab\""); "" when not known.
	BeforeChange string
	// MadeWithoutCheck: the database couldn't be checked before this backup (the backup still went ahead).
	MadeWithoutCheck bool
	// MadeAtUnknown: an added backup whose file didn't say when it was made (MadeAt is then AddedAt).
	MadeAtUnknown bool
	Bytes         int64
	// ContentSHA256: what it holds (ContentPrint of its scrubbed database); required.
	ContentSHA256 string
}

// Backup is one backup's facts.
type Backup struct {
	ID               int64
	FileName         string
	MadeAt           int64
	AddedAt          int64 // 0: not added from a file
	Reason           string
	UpgradeTo        string
	BeforeChange     string // the change an automatic backup came before ("" when not known): NewBackup.BeforeChange
	Pinned           bool
	MadeWithoutCheck bool
	MadeAtUnknown    bool  // an added backup whose file didn't say when it was made: counted as the oldest
	DamagedAt        int64 // 0: not found damaged
	DamageDetail     string
	Bytes            int64
	ContentSHA256    string // what it holds (ContentPrint); a backup the upgrade couldn't read: its file's fingerprint
}

// RecordBackup writes a backup's row and its picture set (pictureSetFor) in one transaction, so a backup is
// never listed without the pictures it needs. Its pin is written now, from its reason (StartsPinned),
// and changed only by SetBackupPinned. A row the database refuses (a rule broken, a picture with no
// row) writes nothing: the caller deletes the file and says so (design §4.5).
func RecordBackup(ctx context.Context, db *sql.DB, b NewBackup, pictures []string) (int64, error) {
	if b.MadeAt <= 0 {
		return 0, failure(backupRecordFailed, "recording "+trunc(b.FileName), errors.New("no time it was made"))
	}
	var id int64
	err := inTxAs(ctx, db, backupRecordFailed, func(q querier) (err error) {
		id, err = recordBackupIn(ctx, q, b, pictures)
		return err
	})
	if err != nil {
		return 0, err
	}
	return id, nil
}

// recordBackupIn is RecordBackup inside the caller's transaction (Add a backup from a file: its pictures
// arrive in the same one).
func recordBackupIn(ctx context.Context, q querier, b NewBackup, pictures []string) (int64, error) {
	if b.MadeAt <= 0 {
		return 0, failure(backupRecordFailed, "recording "+trunc(b.FileName), errors.New("no time it was made"))
	}
	if b.ContentSHA256 == "" {
		return 0, failure(backupRecordFailed, "recording "+trunc(b.FileName), errors.New("no content fingerprint"))
	}
	var id int64
	err := func() error {
		set, err := pictureSetFor(ctx, q, uniqueSorted(pictures))
		if err != nil {
			return failure(backupRecordFailed, "recording the pictures "+trunc(b.FileName)+" needs", err)
		}
		r, err := q.ExecContext(ctx, `INSERT INTO backups (file_name, made_at, added_at, reason, upgrade_to, before_change, pinned,
  made_without_check, made_at_unknown, bytes, content_sha256, picture_set_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			b.FileName, b.MadeAt, nullMoment(b.AddedAt), b.Reason, nullText(b.UpgradeTo), nullText(b.BeforeChange), boolInt(StartsPinned(b.Reason)),
			boolInt(b.MadeWithoutCheck), boolInt(b.MadeAtUnknown), b.Bytes, b.ContentSHA256, set)
		if err != nil {
			return failure(backupRecordFailed, "adding the row of "+trunc(b.FileName), err)
		}
		if id, err = r.LastInsertId(); err != nil {
			return failure(backupRecordFailed, "reading the new backup's number", err)
		}
		return nil
	}()
	if err != nil {
		return 0, err
	}
	return id, nil
}

// GetBackup is one backup's facts; ErrNoBackup when there is none with that id.
func GetBackup(ctx context.Context, db *sql.DB, id int64) (*Backup, error) {
	list, err := readBackups(ctx, db, `WHERE id = ?`, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNoBackup
	}
	return &list[0], nil
}

// ListBackups is every backup, newest first (then the later file name first, so the order is the same
// every time); an added backup whose made-at time isn't known comes after all the others, as the oldest.
func ListBackups(ctx context.Context, db *sql.DB) ([]Backup, error) {
	return readBackups(ctx, db, ``)
}

func readBackups(ctx context.Context, q querier, where string, args ...any) ([]Backup, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, file_name, made_at, coalesce(added_at, 0), reason, coalesce(upgrade_to, ''), coalesce(before_change, ''),
  pinned, made_without_check, made_at_unknown, coalesce(damaged_at, 0), coalesce(damage_detail, ''), bytes, content_sha256
  FROM backups `+where+`
  ORDER BY made_at_unknown, made_at DESC, file_name DESC`, args...)
	if err != nil {
		return nil, failure(backupReadFailed, "reading the backups", err)
	}
	defer rows.Close()
	var out []Backup
	for rows.Next() {
		var b Backup
		var pinned, without, unknown int
		if err := rows.Scan(&b.ID, &b.FileName, &b.MadeAt, &b.AddedAt, &b.Reason, &b.UpgradeTo, &b.BeforeChange, &pinned, &without, &unknown,
			&b.DamagedAt, &b.DamageDetail, &b.Bytes, &b.ContentSHA256); err != nil {
			return nil, failure(backupReadFailed, "reading a backup's row", err)
		}
		b.Pinned, b.MadeWithoutCheck, b.MadeAtUnknown = pinned == 1, without == 1, unknown == 1
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, failure(backupReadFailed, "reading the backups", err)
	}
	return out, nil
}

// SetBackupPinned is the pin button: the one value, set to pinned.
func SetBackupPinned(ctx context.Context, db *sql.DB, id int64, pinned bool) error {
	return updateBackup(ctx, db, id, "changing the pin", `UPDATE backups SET pinned = ? WHERE id = ?`, boolInt(pinned), id)
}

// MarkBackupDamaged records that the backup was found damaged, when and why (shown on Settings ›
// Backups for the admin to delete; HOPS never deletes a damaged one, tenet 9). A detail is required:
// a damaged backup with no reason would say nothing.
func MarkBackupDamaged(ctx context.Context, db *sql.DB, id, at int64, detail string) error {
	if strings.TrimSpace(detail) == "" || at <= 0 {
		return failure(changeFailed, "marking backup "+fmt.Sprint(id)+" damaged", errors.New("no time or no detail"))
	}
	return updateBackup(ctx, db, id, "marking the backup damaged",
		`UPDATE backups SET damaged_at = ?, damage_detail = ? WHERE id = ?`, at, detail, id)
}

// DeleteBackupRow deletes a backup's row, and its picture set when no other backup uses it, in one transaction. The
// caller deletes the file first, or lists a file it couldn't delete; then the picture sweep may delete pictures nothing
// needs now.
func DeleteBackupRow(ctx context.Context, db *sql.DB, id int64) error {
	return inTxAs(ctx, db, changeFailed, func(q querier) error {
		r, err := q.ExecContext(ctx, `DELETE FROM backups WHERE id = ?`, id)
		if err != nil {
			return failure(changeFailed, "deleting the backup's row of backup "+fmt.Sprint(id), err)
		}
		if n, err := r.RowsAffected(); err != nil {
			return failure(changeFailed, "deleting the backup's row of backup "+fmt.Sprint(id)+": reading how many rows changed", err)
		} else if n == 0 {
			return ErrNoBackup
		}
		return dropUnusedPictureSets(ctx, q)
	})
}

// pictureSetFor is the picture set of a backup that needs pictures (sorted, each once): the newest backup's set when
// it holds exactly those, else a new set of them. Only the newest is compared, so a save's backup reads one set, never
// every backup's (Task 5.A7b).
func pictureSetFor(ctx context.Context, q querier, pictures []string) (int64, error) {
	var newest int64
	switch err := q.QueryRowContext(ctx, `SELECT picture_set_id FROM backups ORDER BY id DESC LIMIT 1`).Scan(&newest); {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return 0, err
	default:
		var has []string
		if err := eachRow(ctx, q, `SELECT picture_sha256 FROM backup_set_pictures WHERE set_id = ? ORDER BY picture_sha256`,
			func(sc scanner) error {
				var sha string
				if err := sc.Scan(&sha); err != nil {
					return err
				}
				has = append(has, sha)
				return nil
			}, newest); err != nil {
			return 0, err
		}
		if slices.Equal(has, pictures) {
			return newest, nil
		}
	}
	r, err := q.ExecContext(ctx, `INSERT INTO backup_picture_sets DEFAULT VALUES`)
	if err != nil {
		return 0, err
	}
	set, err := r.LastInsertId()
	if err != nil {
		return 0, err
	}
	for _, sha := range pictures {
		if _, err := q.ExecContext(ctx, `INSERT INTO backup_set_pictures (set_id, picture_sha256) VALUES (?, ?)`, set, sha); err != nil {
			return 0, fmt.Errorf("picture %s: %w", sha, err)
		}
	}
	return set, nil
}

// mergeSamePictureSets makes the picture sets that hold exactly the same pictures one set (the oldest), for the upgrade:
// it writes a set for each old backup as it reads that backup's record. Read set by set, in order: one set's list is
// built at a time, and one fingerprint of each distinct list is kept.
func mergeSamePictureSets(ctx context.Context, q querier) error {
	first := map[[32]byte]int64{} // a list of pictures → the oldest set holding it
	var into [][2]int64           // {set, the set it becomes}
	cur, have := int64(0), false
	list := sha256.New()
	done := func() {
		if !have {
			return
		}
		var key [32]byte
		copy(key[:], list.Sum(nil))
		if keep, ok := first[key]; ok {
			into = append(into, [2]int64{cur, keep})
		} else {
			first[key] = cur
		}
		list.Reset()
	}
	if err := eachRow(ctx, q, `SELECT s.id, coalesce(p.picture_sha256, '') FROM backup_picture_sets s
  LEFT JOIN backup_set_pictures p ON p.set_id = s.id ORDER BY s.id, p.picture_sha256`, func(sc scanner) error {
		var set int64
		var sha string
		if err := sc.Scan(&set, &sha); err != nil {
			return err
		}
		if !have || set != cur {
			done()
			cur, have = set, true
		}
		list.Write([]byte(sha + ","))
		return nil
	}); err != nil {
		return err
	}
	done()
	for _, m := range into {
		if _, err := q.ExecContext(ctx, `UPDATE backups SET picture_set_id = ? WHERE picture_set_id = ?`, m[1], m[0]); err != nil {
			return err
		}
		if _, err := q.ExecContext(ctx, `DELETE FROM backup_picture_sets WHERE id = ?`, m[0]); err != nil {
			return err
		}
	}
	return nil
}

// dropUnusedPictureSets deletes the picture sets no backup uses (their rows go with them), so the sweep can delete a
// picture only they held.
func dropUnusedPictureSets(ctx context.Context, q querier) error {
	if _, err := q.ExecContext(ctx, `DELETE FROM backup_picture_sets WHERE NOT EXISTS
  (SELECT 1 FROM backups b WHERE b.picture_set_id = backup_picture_sets.id)`); err != nil {
		return failure(changeFailed, "deleting the picture sets no backup uses", err)
	}
	return nil
}

func updateBackup(ctx context.Context, db *sql.DB, id int64, step, q string, args ...any) error {
	r, err := db.ExecContext(ctx, q, args...)
	if err != nil {
		return failure(changeFailed, step+" of backup "+fmt.Sprint(id), err)
	}
	n, err := r.RowsAffected()
	if err != nil {
		return failure(changeFailed, step+" of backup "+fmt.Sprint(id)+": reading how many rows changed", err)
	}
	if n == 0 {
		return ErrNoBackup
	}
	return nil
}

// NeededPictures are the fingerprints of the pictures the data in q uses (icons and backgrounds of
// yours): what a backup of that data needs. Run on the backup's own copy, it lists the backup's pictures.
func NeededPictures(ctx context.Context, q querier) ([]string, error) {
	return strings1(ctx, q, backupRecordFailed, "reading which pictures the data uses",
		`SELECT picture_sha256 FROM icons WHERE picture_sha256 IS NOT NULL
UNION SELECT picture_sha256 FROM backgrounds WHERE picture_sha256 IS NOT NULL ORDER BY 1`)
}

// RotationPlan is what a rotation would delete now.
type RotationPlan struct {
	Delete []Backup
	// Held: the database is known to be damaged, so no backup is deleted by itself (tenet 9: the older
	// ones may be the only good copies). Said on Settings › Backups.
	Held bool
}

// PlanRotation is what the rotation deletes now (tenet 9): every pinned backup is kept, every damaged
// one is kept, and of the others the newest keep are kept; the rest are deleted, oldest last in the
// list. While db_health says the database is damaged, nothing is deleted (Held).
func PlanRotation(ctx context.Context, db *sql.DB, keep int) (*RotationPlan, error) {
	// Number of backups kept is at least 3 (settings); fewer than 1 is a fault in the caller, never clamped.
	if keep < 1 {
		return nil, failure(backupReadFailed, "planning the rotation", fmt.Errorf("keep %d: fewer than one", keep))
	}
	h, err := ReadHealth(ctx, db)
	if err != nil {
		return nil, err
	}
	if h.DamagedAt != 0 {
		return &RotationPlan{Held: true}, nil
	}
	list, err := ListBackups(ctx, db)
	if err != nil {
		return nil, err
	}
	plan := &RotationPlan{}
	turn := 0
	for _, b := range list {
		if b.Pinned || b.DamagedAt != 0 {
			continue
		}
		if turn++; turn > keep {
			plan.Delete = append(plan.Delete, b)
		}
	}
	return plan, nil
}

// BackupFiles compares the backups folder with the rows (design §2.8): neither is hidden.
type BackupFiles struct {
	// FilesWithNoRow: backup files in the folder with no row (copied in by hand, or left by a crash
	// between writing the file and the row): listed below the backups, with Download (to add it back) and Delete.
	FilesWithNoRow []string
	// RowsWithNoFile: rows whose file is gone: listed as missing, with Delete.
	RowsWithNoFile []Backup
	// FolderMissing: there is no backups folder at all (so every row's file is missing): a state of its
	// own, never "no backups".
	FolderMissing bool
	// NotBackupFiles: entries named like a backup that aren't a plain file (a folder, a symbolic link): listed
	// as found but not a backup file, never skipped quietly; a row with such a name isn't "missing".
	NotBackupFiles []string
}

// CompareBackupFiles lists the backup files in dir that have no row and the rows whose file isn't in
// dir. A folder that can't be read is an error (couldn't check), never an empty answer.
func CompareBackupFiles(ctx context.Context, db *sql.DB, dir string) (*BackupFiles, error) {
	rows, err := ListBackups(ctx, db)
	if err != nil {
		return nil, err
	}
	in, err := readBackupsFolder(dir)
	if err != nil {
		return nil, failure(backupFolderUnreadable, "reading the backups folder", err)
	}
	files, odd := in.files, in.odd
	out := &BackupFiles{FolderMissing: in.missing, NotBackupFiles: slices.Sorted(maps.Keys(odd))}
	known := map[string]bool{}
	for _, b := range rows {
		known[b.FileName] = true
		if !files[b.FileName] && !odd[b.FileName] {
			out.RowsWithNoFile = append(out.RowsWithNoFile, b)
		}
	}
	for f := range files {
		if !known[f] {
			out.FilesWithNoRow = append(out.FilesWithNoRow, f)
		}
	}
	slices.Sort(out.FilesWithNoRow)
	return out, nil
}

// backupsFolderRead is what is in a backups folder under a backup's name.
type backupsFolderRead struct {
	files   map[string]bool // plain files: the backup files
	odd     map[string]bool // anything else (a folder, a symbolic link)
	missing bool            // there is no such folder
}

// readBackupsFolder reads the backups folder dir: THE rule for what in it is a backup file. A folder that can't be read
// is an error, never an empty answer.
func readBackupsFolder(dir string) (backupsFolderRead, error) {
	in := backupsFolderRead{files: map[string]bool{}, odd: map[string]bool{}}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		in.missing = true
		return in, nil
	}
	if err != nil {
		return in, err
	}
	for _, e := range entries {
		switch {
		case !isBackupFileName(e.Name()):
		case e.Type().IsRegular():
			in.files[e.Name()] = true
		default:
			in.odd[e.Name()] = true
		}
	}
	return in, nil
}

// isBackupFileName: a name the backups table's rule takes (hops-backup-*.db.gz or hops-backup-*.db).
func isBackupFileName(name string) bool {
	for _, p := range []string{"hops-backup-*.db.gz", "hops-backup-*.db"} {
		if ok, err := path.Match(p, name); err == nil && ok {
			return true
		}
	}
	return false
}

// strings1 is a one-column text query's answers.
func strings1(ctx context.Context, q querier, plain, step, query string, args ...any) ([]string, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, failure(plain, step, err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, failure(plain, step, err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, failure(plain, step, err)
	}
	return out, nil
}

// inTxAs is inTx with the plain words of what was being done.
func inTxAs(ctx context.Context, db *sql.DB, plain string, fn func(q querier) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return failure(plain, "starting the change", err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback() // the error being returned says what failed; the rollback undoes every write
		return err
	}
	if err := tx.Commit(); err != nil {
		return failure(plain, "committing the change", err)
	}
	return nil
}

func uniqueSorted(list []string) []string {
	out := slices.Clone(list)
	slices.Sort(out)
	return slices.Compact(out)
}

// nullMoment is a moment, 0 as NULL (none).
func nullMoment(n int64) any {
	if n == 0 {
		return nil
	}
	return n
}

// ClearBackupDamaged removes a backup's damaged mark: Check database found its file sound.
func ClearBackupDamaged(ctx context.Context, db *sql.DB, id int64) error {
	return updateBackup(ctx, db, id, "removing the backup's damaged mark",
		`UPDATE backups SET damaged_at = NULL, damage_detail = NULL WHERE id = ?`, id)
}
