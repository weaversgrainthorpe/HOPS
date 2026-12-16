package store

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"

	sqlite "modernc.org/sqlite"

	"github.com/weaversgrainthorpe/HOPS/internal/backupname"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
)

// The safety backup of OLDER data before the upgrade (Task 199; phase 3.12 b6a2, the controller's ruling F1): moved
// here as it was from the old database package's backup manager (CreateBackupUnlessCurrent with the reason
// "pre-upgrade-to-<release>", its automatic clean-ups held), with nothing of that manager's other jobs. It is made in
// the older backups folder (backups/), in the names and records Upgrade reads there (DataFolder.readBackups,
// holdsBackup; prepareBackups converts it):
//
//   - the newest copy for the same reason is used again when it holds the same dashboards (the config row) and the same
//     settings (every app_settings key and value), so a start that stops after the copy never piles up copies; any
//     trouble reading that copy means "not the same", and a new copy is taken, never skipped;
//   - the database is checked first: a damaged one is never backed up (*OldDataDamaged; nothing is deleted); one that
//     couldn't be checked is backed up and the backup marked (<name>.unchecked); a mark that can't be written fails
//     the backup, and nothing is kept;
//   - the copy is made with VACUUM INTO under a temporary name (never listed as a backup), the backgrounds list added,
//     the sign-ins, the secrets, the admin's password and the unchecked addresses from a file removed, and it is
//     checked; then its record of the pictures it uses (<name>.images.json) is written, and it is compressed to
//     hops-backup-<UTC time>Z[-n]_<reason>.db.gz, pinned by its reason (its kind; no mark);
//   - no older backup is ever deleted by it (the automatic clean-ups are held while it is made).

// oldSafetyCheckTimeout is how long the check before the backup may take (the old manager's BackupCheckTimeout).
var oldSafetyCheckTimeout = 30 * time.Second

// oldSafetyTempPrefix names the temporary copies made while the backup is made, in the backups folder (the old
// manager's scrubTempPrefix): never listed as backups, and swept at start.
const oldSafetyTempPrefix = ".scrub-"

// oldSafetyUncheckedMark marks a backup made while the database couldn't be checked: <name>.unchecked.
const oldSafetyUncheckedMark = ".unchecked"

// oldSafetyRequiredTables are the tables every older HOPS database has (the old manager's requiredTables).
var oldSafetyRequiredTables = []string{"users", "config", "app_settings"}

// oldSafetySignInTables are the tables a backup never holds rows of: the sign-ins and the server's secrets.
var oldSafetySignInTables = []string{"sessions", "server_secrets"}

// oldSafetyPrivateEntries picks the file-check entries a backup never holds (Task 142; the old scrub's
// privateFileEntriesWhere, the same list as oldPrivateEntries).
const oldSafetyPrivateEntries = `grp IN ('behind', 'public', 'lookup', 'not-read')`

// oldSafetyBackgroundsTable holds the copy's backgrounds list (Task 187): present 0 when there was no list file.
const oldSafetyBackgroundsTable = "hops_backup_backgrounds"

// oldSafetyBackgroundsFile is the backgrounds list beside the database.
const oldSafetyBackgroundsFile = "backgrounds.json"

// oldSafetyImageRecord names a backup's record of the pictures it uses: <name>.images.json (version 1).
const oldSafetyImageRecord = ".images.json"

// oldSafetySQLiteMagic starts every SQLite database file.
var oldSafetySQLiteMagic = []byte("SQLite format 3\x00")

// Test hooks: each step that tests make fail (the old manager's scrubSignIns, gzipFile and writeMark variables).
var (
	oldSafetyScrub     = oldSafetyScrubFile
	oldSafetyGzip      = oldSafetyGzipFile
	oldSafetyWriteMark = func(path string) error { return os.WriteFile(path, nil, 0o600) }
)

// OldDataDamaged refuses the safety backup: the database is damaged, so no backup was made and no older one deleted.
type OldDataDamaged struct{ Reason string }

func (e *OldDataDamaged) Error() string {
	return "HOPS's database is damaged (" + e.Reason + "), so no backup was made and no older backup was deleted"
}

// OldSafetyBackup is the safety backup of the older data in db (the database file at dbPath) for reason (in the upgrade's
// case backupname.UpgradeReason of the release): see above. It answers the backup's path, and whether it is an existing
// copy used again.
func OldSafetyBackup(db *sql.DB, dbPath, reason string) (path string, existing bool, err error) {
	b := oldSafety{dbPath: dbPath, backupDir: filepath.Join(filepath.Dir(dbPath), oldBackupsDir)}
	if p := b.newestHoldingCurrentData(db, reason); p != "" {
		return p, true, nil
	}
	path, err = b.create(db, reason)
	return path, false, err
}

type oldSafety struct {
	dbPath    string
	backupDir string
}

// ---- using the newest copy again --------------------------------------------------------------------------------

// oldSafetySnapshot is what a copy must hold to stand in for a new one: the config row and the settings, key by key.
func oldSafetySnapshot(db *sql.DB) (string, error) {
	var config string
	if err := db.QueryRow("SELECT data FROM config WHERE id = 1").Scan(&config); err != nil {
		return "", fmt.Errorf("reading the config row: %w", err)
	}
	rows, err := db.Query("SELECT key, value FROM app_settings ORDER BY key")
	if err != nil {
		return "", fmt.Errorf("reading the settings: %w", err)
	}
	defer func() { _ = rows.Close() }() // read only
	var b strings.Builder
	b.WriteString(config)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return "", fmt.Errorf("reading the settings: %w", err)
		}
		fmt.Fprintf(&b, "\x00%q=%q", k, v)
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("reading the settings: %w", err)
	}
	return b.String(), nil
}

// oldSafetyListed is a backup in the backups folder.
type oldSafetyListed struct {
	name, path string
	savedAt    int64 // its file's saved date (ms): only to find the newest, as the old manager did
}

// list is the backups in the backups folder, newest first by their files' saved dates (backupSavedDate), as the old
// manager listed them; the date is only compared between the backups, never shown or stored.
func (b oldSafety) list() ([]oldSafetyListed, error) {
	entries, err := os.ReadDir(b.backupDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to read backup directory: %w", err)
	}
	var out []oldSafetyListed
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasPrefix(name, backupname.Prefix) ||
			!(strings.HasSuffix(name, backupname.Suffix) || strings.HasSuffix(name, backupname.CompressedSuffix)) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			slog.Warn("a backup file couldn't be read, so it isn't listed", "component", "backup", "name", name, "error", err)
			continue
		}
		out = append(out, oldSafetyListed{name: name, path: filepath.Join(b.backupDir, name), savedAt: backupSavedDate(info)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].savedAt != out[j].savedAt {
			return out[i].savedAt > out[j].savedAt
		}
		return out[i].name > out[j].name // saved in the same millisecond: the later name (its time, then its -n)
	})
	return out, nil
}

// oldSafetyStem is a backup's name without ".db" or ".db.gz".
func oldSafetyStem(name string) string {
	if strings.HasSuffix(name, backupname.CompressedSuffix) {
		return strings.TrimSuffix(name, backupname.CompressedSuffix)
	}
	return strings.TrimSuffix(name, backupname.Suffix)
}

// oldSafetyReasonInName is reason as a backup's name holds it.
func oldSafetyReasonInName(reason string) string {
	return strings.NewReplacer(" ", "-", "/", "-").Replace(reason)
}

func (b oldSafety) newestHoldingCurrentData(db *sql.DB, reason string) string {
	if db == nil {
		return ""
	}
	list, err := b.list()
	if err != nil {
		slog.Warn("cannot list backups to look for a current protected copy; taking a new one", "component", "backup", "reason", reason, "error", err)
		return ""
	}
	suffix := "_" + oldSafetyReasonInName(reason)
	live, err := oldSafetySnapshot(db)
	if err != nil {
		slog.Warn("cannot read the live data to compare with the protected copy; taking a new one", "component", "backup", "reason", reason, "error", err)
		return ""
	}
	for _, l := range list { // newest first
		if !strings.HasSuffix(oldSafetyStem(l.name), suffix) {
			continue
		}
		got, err := b.readSnapshot(l.path)
		if err != nil {
			slog.Warn("cannot read the existing protected copy; taking a new one", "component", "backup", "name", l.name, "error", err)
			return ""
		}
		if got == live {
			return l.path
		}
		return "" // only the newest copy of this reason counts
	}
	return ""
}

// readSnapshot is oldSafetySnapshot of the backup at path, unpacked first when it is compressed, opened read-only. A
// copy that still holds sign-ins or server secrets (made before 3.2) never stands in for a new one: it is an error, so
// a new, scrubbed copy is taken.
func (b oldSafety) readSnapshot(path string) (string, error) {
	plain := path
	if strings.HasSuffix(path, backupname.CompressedSuffix) {
		if err := os.MkdirAll(b.backupDir, 0o700); err != nil {
			return "", err
		}
		f, err := os.CreateTemp(b.backupDir, oldSafetyTempPrefix+"unpack-*.tmp")
		if err != nil {
			return "", fmt.Errorf("couldn't make room to unpack the backup: %w", err)
		}
		plain = f.Name()
		defer func() { _ = os.Remove(plain) }() // best-effort; a leftover temp is swept at start
		if err := f.Close(); err != nil {
			return "", err
		}
		_ = os.Remove(plain) // gunzipTo makes it afresh
		if err := gunzipTo(path, plain, 0); err != nil {
			return "", fmt.Errorf("the backup file couldn't be unpacked: %w", err)
		}
	}
	bdb, err := oldSafetyOpenReadOnly(plain)
	if err != nil {
		return "", err
	}
	defer func() { _ = bdb.Close() }() // read-only handle on a copy
	n, err := oldSafetyCountSignIns(bdb)
	if err != nil {
		return "", err
	}
	if n > 0 {
		return "", errors.New("it was made before backups left out sign-ins")
	}
	if n, err := oldSafetyCountPasswords(bdb); err != nil {
		return "", err
	} else if n > 0 {
		return "", errors.New("it was made before backups left out the password")
	}
	return oldSafetySnapshot(bdb)
}

// oldSafetyOpenReadOnly opens a database file read-only and immutable (nothing is written, not even a journal).
func oldSafetyOpenReadOnly(path string) (*sql.DB, error) {
	uri, err := sqlitefile.URI(path, "mode=ro&immutable=1")
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

// ---- making a new copy ------------------------------------------------------------------------------------------

func (b oldSafety) create(db *sql.DB, reason string) (string, error) {
	// The database check first (Task 169): a damaged file is never backed up (and nothing older is deleted). A check
	// that couldn't run still backs up, and marks the backup (owner, Task 172: "Same rule, always").
	unchecked, err := b.gate(db, reason)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(b.backupDir, 0o700); err != nil {
		return "", fmt.Errorf("failed to create backup directory: %w", err)
	}
	backupName, backupPath := b.newPath(reason)

	// The copy is written under a temporary name (never listed as a backup), scrubbed of sign-ins and server secrets,
	// and only then given its backup name: a copy that can't be scrubbed is a failed backup, never a half-scrubbed one
	// in the list. A temp a crash leaves is swept at start.
	tmpPath := filepath.Join(b.backupDir, oldSafetyTempPrefix+backupName+".tmp")
	recordPath := filepath.Join(b.backupDir, backupName+oldSafetyImageRecord)
	dropTmp := func() {
		if err := os.Remove(tmpPath); err != nil && !os.IsNotExist(err) {
			slog.Error("could not remove a backup's temporary copy; it is removed at the next start", "component", "backup", "file", tmpPath, "error", err)
		}
	}
	// SQLite's VACUUM INTO (3.27+). Quotes doubled against SQL injection.
	if _, err := db.Exec(fmt.Sprintf("VACUUM INTO '%s'", strings.ReplaceAll(tmpPath, "'", "''"))); err != nil {
		dropTmp()
		return "", fmt.Errorf("failed to write backup: %w", err)
	}
	if err := os.Chmod(tmpPath, 0o600); err != nil { // VACUUM INTO honours the umask (0644)
		dropTmp()
		return "", fmt.Errorf("failed to restrict backup permissions: %w", err)
	}
	// The backgrounds list, kept beside the database, goes in too (Task 187).
	if err := b.addBackgrounds(tmpPath); err != nil {
		dropTmp()
		return "", fmt.Errorf("%w, so no backup was kept", err)
	}
	if err := oldSafetyScrub(tmpPath); err != nil {
		dropTmp()
		return "", fmt.Errorf("failed to remove the sign-ins from the backup, so no backup was kept: %w", err)
	}
	// Checked before it is kept (Task 187): a copy that isn't a sound HOPS database is a failed backup, never a damaged
	// one in the list.
	if err := oldSafetyCheckFile(tmpPath); err != nil {
		dropTmp()
		return "", fmt.Errorf("the new backup failed its check, so no backup was kept: %w", err)
	}
	// Which version of each picture it uses: part of the backup (read from the plain copy, before it is compressed).
	if err := b.record(recordPath, tmpPath); err != nil {
		dropTmp()
		_ = os.Remove(recordPath) // best-effort cleanup on an error path; the primary error is returned
		return "", fmt.Errorf("failed to record the backup's images: %w", err)
	}
	// Stored compressed (Task 187), under a temporary name until it is whole.
	gzTmp := tmpPath + ".gz"
	if err := oldSafetyGzip(tmpPath, gzTmp); err != nil {
		dropTmp()
		_ = os.Remove(gzTmp)      // best-effort cleanup on an error path; a leftover temp is swept at start
		_ = os.Remove(recordPath) // best-effort cleanup on an error path
		return "", fmt.Errorf("failed to compress the backup, so no backup was kept: %w", err)
	}
	dropTmp()
	// Made while the file couldn't be checked: said on its row, as it may hold the same damage. The mark is written
	// before the backup is given its name, and a mark that can't be written is a failed backup (b6a2 ruling F2): an
	// unchecked backup never stands in the list without its mark, passing as checked.
	markPath := filepath.Join(b.backupDir, backupName+oldSafetyUncheckedMark)
	if unchecked {
		if err := oldSafetyWriteMark(markPath); err != nil {
			_ = os.Remove(markPath)   // best-effort cleanup on an error path; the primary error is returned
			_ = os.Remove(gzTmp)      // best-effort cleanup on an error path; a leftover temp is swept at start
			_ = os.Remove(recordPath) // best-effort cleanup on an error path
			return "", fmt.Errorf("failed to mark the backup as made without a check, so no backup was kept: %w", err)
		}
	}
	if err := os.Rename(gzTmp, backupPath); err != nil {
		_ = os.Remove(gzTmp)      // best-effort cleanup on an error path; a leftover temp is swept at start
		_ = os.Remove(recordPath) // best-effort cleanup on an error path
		if unchecked {
			_ = os.Remove(markPath) // best-effort cleanup on an error path
		}
		return "", fmt.Errorf("failed to write backup: %w", err)
	}
	slog.Info("created backup", "component", "backup", "name", backupName)
	// The automatic clean-ups are held while it is made: no older backup is deleted.
	return backupPath, nil
}

// newPath names a new backup "hops-backup-<timestamp>[-n]_<reason>.db.gz", the timestamp in UTC marked with a Z
// ("2026-11-25_04-20-57Z", tenet 13). A second backup within the same second gets a "-2", "-3"... suffix.
func (b oldSafety) newPath(reason string) (string, string) {
	timestamp := hopstime.FileStamp(time.Now())
	safeReason := oldSafetyReasonInName(reason)
	stamp := timestamp
	for n := 2; ; n++ {
		stem := fmt.Sprintf("%s%s_%s", backupname.Prefix, stamp, safeReason)
		name := stem + backupname.CompressedSuffix
		path := filepath.Join(b.backupDir, name)
		_, errGz := os.Lstat(path)
		_, errDB := os.Lstat(filepath.Join(b.backupDir, stem+backupname.Suffix))
		if os.IsNotExist(errGz) && os.IsNotExist(errDB) {
			return name, path
		}
		stamp = fmt.Sprintf("%s-%d", timestamp, n)
	}
}

// ---- the check before the backup --------------------------------------------------------------------------------

// gate runs the check before the backup (the file, then the tables every HOPS database has) and says whether the
// backup is made unchecked. A damaged file is refused (*OldDataDamaged). A check that couldn't run in full backs up as
// usual, and the backup is marked as made without a check.
func (b oldSafety) gate(db *sql.DB, reason string) (unchecked bool, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), oldSafetyCheckTimeout)
	defer cancel()
	damaged, sound := b.check(ctx, db)
	if damaged != "" {
		slog.Error("database check: the file is damaged; no backup made, no older backup deleted", "component", "backup", "trigger", reason, "reason", damaged)
		return false, &OldDataDamaged{Reason: damaged}
	}
	if !sound {
		slog.Warn("database check couldn't check the file before a backup; the backup is made, and marked as made without a check", "component", "backup", "trigger", reason)
		return true, nil
	}
	return false, nil
}

// check is the old check's first two parts: damaged is the damage's words ("" when none was found); sound is true only
// when both parts ran and found nothing.
func (b oldSafety) check(ctx context.Context, db *sql.DB) (damaged string, sound bool) {
	couldnt := func(err error) (string, bool) {
		if oldSafetyMeansDamage(ctx, err) {
			slog.Error("database check: what SQLite reports about the damage", "component", "backup", "reason", "part of the database file can't be read", "detail", err.Error())
			return "part of the database file can't be read", false
		}
		slog.Warn("database check: a part couldn't be checked", "component", "backup", "error", err)
		return "", false
	}
	q, closeQ, err := b.checkConn(ctx, db)
	if err != nil {
		return couldnt(err)
	}
	defer closeQ()
	var detail []string
	ok, err := oldSafetyPhysicalCheck(ctx, q, func(row string) {
		if len(detail) < 20 {
			detail = append(detail, row)
		}
	})
	switch {
	case err != nil:
		return couldnt(err)
	case !ok:
		slog.Error("database check: what SQLite reports about the damage", "component", "backup", "reason", "part of the database file can't be read correctly", "detail", strings.Join(detail, "\n"))
		return "part of the database file can't be read correctly", false
	}
	missing, err := oldSafetyMissingTables(ctx, q)
	if err != nil {
		return couldnt(err)
	}
	if len(missing) > 0 {
		slog.Error("database check: what SQLite reports about the damage", "component", "backup", "reason", "part of what HOPS keeps in its database is missing", "detail", "missing tables: "+strings.Join(missing, ", "))
		return "part of what HOPS keeps in its database is missing", false
	}
	return "", true
}

// oldSafetyQuerier is what the check reads through: a read-only connection of its own, or db itself in memory.
type oldSafetyQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// checkConn is a read-only connection of its own to db's file, or db itself for an in-memory database.
func (b oldSafety) checkConn(ctx context.Context, db *sql.DB) (oldSafetyQuerier, func(), error) {
	file, err := oldSafetyMainFile(ctx, db)
	if err != nil {
		return nil, nil, err
	}
	if file == "" {
		return db, func() {}, nil // in memory: read through db itself
	}
	uri, err := sqlitefile.URI(file, "mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, nil, err
	}
	ro, err := sql.Open("sqlite", uri)
	if err != nil {
		return nil, nil, err
	}
	ro.SetMaxOpenConns(1)
	return ro, func() { _ = ro.Close() }, nil // a read-only handle
}

// oldSafetyMainFile is the file of db's main database ("" in memory).
func oldSafetyMainFile(ctx context.Context, db *sql.DB) (string, error) {
	rows, err := db.QueryContext(ctx, "PRAGMA database_list")
	if err != nil {
		return "", err
	}
	defer func() { _ = rows.Close() }() // read only
	for rows.Next() {
		var seq int
		var name, file string
		if err := rows.Scan(&seq, &name, &file); err != nil {
			return "", err
		}
		if name == "main" {
			if file == "" {
				return "", rows.Err()
			}
			return filepath.Clean(file), rows.Err()
		}
	}
	return "", rows.Err()
}

// oldSafetyPhysicalCheck runs quick_check through q, streaming each fault to each. ok only when SQLite answered "ok".
func oldSafetyPhysicalCheck(ctx context.Context, q oldSafetyQuerier, each func(string)) (ok bool, err error) {
	rows, err := q.QueryContext(ctx, "PRAGMA quick_check(100)")
	if err != nil {
		return false, err
	}
	defer func() { _ = rows.Close() }() // read only
	sawOK, faults := false, 0
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return false, err
		}
		if s == "ok" {
			sawOK = true
			continue
		}
		faults++
		each(s)
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	return sawOK && faults == 0, nil
}

// oldSafetyMissingTables lists the required tables q's database lacks.
func oldSafetyMissingTables(ctx context.Context, q oldSafetyQuerier) ([]string, error) {
	var missing []string
	for _, t := range oldSafetyRequiredTables {
		var n int
		if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, t).Scan(&n); err != nil {
			return nil, err
		}
		if n == 0 {
			missing = append(missing, t)
		}
	}
	return missing, nil
}

// oldSafetyMeansDamage: err says the file is damaged or not a database (SQLite's own "corrupt" or "not a database");
// busy, a time limit or the disk means HOPS couldn't check it, never that it is damaged.
func oldSafetyMeansDamage(ctx context.Context, err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return false
	}
	var se *sqlite.Error
	if errors.As(err, &se) {
		switch se.Code() & 0xff {
		case 5, 6: // SQLITE_BUSY, SQLITE_LOCKED
			return false
		case 11, 26: // SQLITE_CORRUPT, SQLITE_NOTADB
			return true
		}
	}
	s := strings.ToLower(err.Error())
	if strings.Contains(s, "database is locked") || strings.Contains(s, "sqlite_busy") {
		return false
	}
	return strings.Contains(s, "malformed") || strings.Contains(s, "not a database")
}

// ---- the copy's backgrounds list, scrub and check ---------------------------------------------------------------

// addBackgrounds writes the current backgrounds list into the database copy at path. A list that is there but can't
// be read fails the backup.
func (b oldSafety) addBackgrounds(path string) error {
	present, data := 1, ""
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(b.dbPath), oldSafetyBackgroundsFile))
	switch {
	case errors.Is(err, os.ErrNotExist):
		present = 0
	case err != nil:
		return fmt.Errorf("couldn't read the backgrounds list: %w", err)
	default:
		data = string(raw)
	}
	uri, err := sqlitefile.URI(path, "")
	if err != nil {
		return err
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return fmt.Errorf("couldn't add the backgrounds list: %w", err)
	}
	defer func() { _ = db.Close() }() // the success path closes it and checks the error
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("CREATE TABLE IF NOT EXISTS " + oldSafetyBackgroundsTable + " (id INTEGER PRIMARY KEY CHECK (id = 1), present INTEGER NOT NULL, data TEXT NOT NULL)"); err != nil {
		return fmt.Errorf("couldn't add the backgrounds list: %w", err)
	}
	if _, err := db.Exec("INSERT OR REPLACE INTO "+oldSafetyBackgroundsTable+" (id, present, data) VALUES (1, ?, ?)", present, data); err != nil {
		return fmt.Errorf("couldn't add the backgrounds list: %w", err)
	}
	if err := db.Close(); err != nil {
		return fmt.Errorf("couldn't add the backgrounds list: %w", err)
	}
	return nil
}

// oldSafetyScrubFile empties the sign-in tables of the database file at path, the admin's password and the addresses
// from a file that were never checked, then VACUUMs it so the deleted rows' bytes are not left in free pages. The
// rollback journal is kept in memory, so nothing is written beside the file. It checks they are gone before it
// returns. Any error means the file may still hold sign-ins: the caller must not keep it.
func oldSafetyScrubFile(path string) error {
	uri, err := sqlitefile.URI(path, "")
	if err != nil {
		return err
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return fmt.Errorf("could not open the copy: %w", err)
	}
	defer func() { _ = db.Close() }() // the success path closes it and checks the error
	db.SetMaxOpenConns(1)
	var mode string
	if err := db.QueryRow("PRAGMA journal_mode=MEMORY").Scan(&mode); err != nil {
		return fmt.Errorf("could not open the copy: %w", err)
	}
	if mode != "memory" {
		return fmt.Errorf("could not open the copy for changes (journal mode %s)", mode)
	}
	if _, err := db.Exec("PRAGMA secure_delete=ON"); err != nil {
		return fmt.Errorf("could not open the copy for changes: %w", err)
	}
	for _, table := range oldSafetySignInTables {
		exists, err := oldSafetyTableExists(db, table)
		if err != nil {
			return err
		}
		if !exists {
			continue // an older database without that table holds none
		}
		if _, err := db.Exec("DELETE FROM " + table); err != nil { // #nosec G202 -- table is one of the fixed names
			return fmt.Errorf("could not delete the %s: %w", table, err)
		}
	}
	if exists, err := oldSafetyTableExists(db, "scan_file_entries"); err != nil {
		return err
	} else if exists {
		if _, err := db.Exec("DELETE FROM scan_file_entries WHERE " + oldSafetyPrivateEntries); err != nil { // #nosec G202 -- a fixed list
			return fmt.Errorf("could not delete the names from a file that weren't checked: %w", err)
		}
	}
	if exists, err := oldSafetyTableExists(db, "users"); err != nil {
		return err
	} else if exists {
		if _, err := db.Exec("UPDATE users SET password_hash = '', must_change_password = 0"); err != nil {
			return fmt.Errorf("could not remove the password: %w", err)
		}
	}
	if _, err := db.Exec("VACUUM"); err != nil {
		return fmt.Errorf("could not compact the copy after removing the sign-ins: %w", err)
	}
	n, err := oldSafetyCountSignIns(db)
	if err != nil {
		return err
	}
	if n != 0 {
		return fmt.Errorf("the copy still holds %d sign-in rows after removing them", n)
	}
	if exists, err := oldSafetyTableExists(db, "scan_file_entries"); err != nil {
		return err
	} else if exists {
		if err := db.QueryRow("SELECT COUNT(*) FROM scan_file_entries WHERE " + oldSafetyPrivateEntries).Scan(&n); err != nil { // #nosec G202 -- a fixed list
			return fmt.Errorf("could not count the addresses from a file: %w", err)
		}
		if n != 0 {
			return fmt.Errorf("the copy still holds %d addresses from a file that were never checked", n)
		}
	}
	if n, err := oldSafetyCountPasswords(db); err != nil {
		return err
	} else if n != 0 {
		return fmt.Errorf("the copy still holds %d passwords after removing them", n)
	}
	if err := db.Close(); err != nil {
		return fmt.Errorf("could not finish writing the copy: %w", err)
	}
	return nil
}

// oldSafetyCountSignIns is how many rows the sign-in tables of db hold (a missing table holds none).
func oldSafetyCountSignIns(db *sql.DB) (int, error) {
	total := 0
	for _, table := range oldSafetySignInTables {
		exists, err := oldSafetyTableExists(db, table)
		if err != nil {
			return 0, err
		}
		if !exists {
			continue
		}
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil { // #nosec G202 -- table is one of the fixed names
			return 0, fmt.Errorf("could not count the %s: %w", table, err)
		}
		total += n
	}
	return total, nil
}

// oldSafetyCountPasswords is how many user rows of db still hold a password hash or the must-change flag.
func oldSafetyCountPasswords(db *sql.DB) (int, error) {
	exists, err := oldSafetyTableExists(db, "users")
	if err != nil || !exists {
		return 0, err
	}
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM users WHERE password_hash != '' OR must_change_password != 0").Scan(&n); err != nil {
		return 0, fmt.Errorf("could not count the passwords: %w", err)
	}
	return n, nil
}

func oldSafetyTableExists(db *sql.DB, table string) (bool, error) {
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?", table).Scan(&n); err != nil {
		return false, fmt.Errorf("could not read the copy's tables: %w", err)
	}
	return n > 0, nil
}

// oldSafetyCheckFile is the check the new copy gets before it is kept: it opens, passes SQLite's quick check, and has
// HOPS's required tables.
func oldSafetyCheckFile(path string) error {
	f, err := os.Open(path) // #nosec G304 -- a server-chosen temp path in the backups folder
	if err != nil {
		return fmt.Errorf("this file can't be read: %w", err)
	}
	head := make([]byte, len(oldSafetySQLiteMagic))
	_, rerr := io.ReadFull(f, head)
	_ = f.Close() // read only
	if rerr != nil || !bytes.Equal(head, oldSafetySQLiteMagic) {
		return errors.New("this file is not a HOPS backup")
	}
	db, err := oldSafetyOpenReadOnly(path)
	if err != nil {
		return fmt.Errorf("this file can't be read: %w", err)
	}
	defer func() { _ = db.Close() }() // read only
	ctx := context.Background()
	first := ""
	ok, err := oldSafetyPhysicalCheck(ctx, db, func(row string) {
		if first == "" {
			first = row
		}
	})
	if err != nil {
		return fmt.Errorf("this file is not a HOPS backup, or it is damaged: %w", err)
	}
	if !ok {
		return errors.New("this backup is damaged: quick_check: " + first)
	}
	missing, err := oldSafetyMissingTables(ctx, db)
	if err != nil {
		return fmt.Errorf("this file is not a HOPS backup, or it is damaged: %w", err)
	}
	if len(missing) > 0 {
		return errors.New("this file is not a HOPS backup: no " + strings.Join(missing, ", ") + " table")
	}
	return nil
}

// ---- the record of the pictures it uses, and the compression -----------------------------------------------------

// oldSafetyRecord is a backup's record of the exact pictures it refers to (<name>.images.json).
type oldSafetyRecord struct {
	Version int `json:"version"`
	// Images maps "<kind>/<name>" to the SHA-256 of the version the backup uses.
	Images map[string]string `json:"images"`
	// Unresolved: referenced, but no single version could be found when the backup was made.
	Unresolved []string `json:"unresolved"`
}

// oldSafetyImageRef finds "/icons/<name>" and "/backgrounds/<name>" in text.
var oldSafetyImageRef = regexp.MustCompile(`/(icons|backgrounds)/([A-Za-z0-9_-][A-Za-z0-9._-]{0,127})`)

// imageNamePattern is a plain uploaded-image file name: no separators, not
// hidden. The same shape the upload handlers produce.
var imageNamePattern = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]{0,127}$`)

// ValidImageName reports whether name is a plain uploaded-image file name (an older HOPS's /icons/<name> or
// /backgrounds/<name>).
func ValidImageName(name string) bool {
	return imageNamePattern.MatchString(name) && !strings.Contains(name, "..")
}

// record writes to recordPath the record of the pictures the copy at path uses: each picture it names that is in its
// folder now, with its file's fingerprint; one that isn't there is unresolved.
func (b oldSafety) record(recordPath, path string) error {
	refs, err := oldSafetyFileRefs(path)
	if err != nil {
		return fmt.Errorf("cannot read the backup's image references: %w", err)
	}
	rec := oldSafetyRecord{Version: 1, Images: map[string]string{}, Unresolved: []string{}}
	keys := make([]string, 0, len(refs))
	for k := range refs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		kind, name, _ := strings.Cut(key, "/")
		lp := filepath.Join(filepath.Dir(b.dbPath), kind, name)
		if fi, err := os.Lstat(lp); err == nil {
			if !fi.Mode().IsRegular() {
				return fmt.Errorf("cannot read %s: %s is not a regular file", key, lp)
			}
			sum, err := oldSafetyFileSHA256(lp)
			if err != nil {
				return fmt.Errorf("cannot read %s: %w", key, err)
			}
			rec.Images[key] = sum
			continue
		}
		// Not in place: which version it means can't be known for certain, so it is unresolved.
		rec.Unresolved = append(rec.Unresolved, key)
	}
	sort.Strings(rec.Unresolved)
	raw, _ := json.MarshalIndent(rec, "", "  ")
	if err := oldSafetyWriteDurable(recordPath, raw); err != nil {
		return fmt.Errorf("cannot write the backup's image record: %w", err)
	}
	return nil
}

// oldSafetyFileRefs is every uploaded picture named in any text value of any table of the database file at path.
func oldSafetyFileRefs(path string) (map[string]bool, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", filepath.Base(path))
	}
	db, err := oldSafetyOpenReadOnly(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }() // read only
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		return nil, err
	}
	var tables []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			_ = rows.Close()
			return nil, err
		}
		tables = append(tables, n)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()
	refs := map[string]bool{}
	for _, t := range tables {
		if err := oldSafetyTableRefs(db, t, refs); err != nil {
			return nil, fmt.Errorf("reading table %s: %w", t, err)
		}
	}
	return refs, nil
}

func oldSafetyTableRefs(db *sql.DB, table string, refs map[string]bool) error {
	rows, err := db.Query(`SELECT * FROM "` + strings.ReplaceAll(table, `"`, `""`) + `"`) // #nosec G202 -- a quote-escaped table name, never user input
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }() // read only
	cols, err := rows.Columns()
	if err != nil {
		return err
	}
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		for _, v := range vals {
			switch s := v.(type) {
			case string:
				oldSafetyRefsInText(s, refs)
			case []byte:
				oldSafetyRefsInText(string(s), refs)
			}
		}
	}
	return rows.Err()
}

// oldSafetyRefsInText adds to refs every uploaded-picture address in s: "/icons/<name>" or "/backgrounds/<name>" that
// starts a path (so "/api/icons/dashboard/x" and "http://host/icons/x" are not HOPS's) and isn't followed by more path.
func oldSafetyRefsInText(s string, refs map[string]bool) {
	if !strings.Contains(s, "/icons/") && !strings.Contains(s, "/backgrounds/") {
		return
	}
	for _, m := range oldSafetyImageRef.FindAllStringSubmatchIndex(s, -1) {
		start, end := m[0], m[1]
		if start > 0 && oldSafetyPathChar(s[start-1]) {
			continue
		}
		if end < len(s) && s[end] == '/' {
			continue
		}
		name := s[m[4]:m[5]]
		if !ValidImageName(name) {
			continue
		}
		refs[s[m[2]:m[3]]+"/"+name] = true
	}
}

// oldSafetyPathChar: a byte that, before "/icons/", means it is part of a longer path or a host name (or base64).
func oldSafetyPathChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
		c == '.' || c == '_' || c == '-' || c == '/' || c == '+' || c == ':' || c == '%' || c == '~'
}

func oldSafetyFileSHA256(path string) (string, error) {
	f, err := os.Open(path) // #nosec G304 -- a picture's path in the data folder, from a checked name
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }() // read only
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// oldSafetyWriteDurable writes raw to path through a temporary file, synced, then renamed into place.
func oldSafetyWriteDurable(path string, raw []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, err = tmp.Write(raw)
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(name, path)
	}
	if err != nil {
		_ = os.Remove(name) // best-effort cleanup on an error path; the primary error is returned
		return err
	}
	if d, err := os.Open(filepath.Dir(path)); err == nil {
		if serr := d.Sync(); serr != nil && !errors.Is(serr, syscall.EINVAL) && !errors.Is(serr, syscall.ENOTSUP) {
			slog.Warn("couldn't sync the backups folder after writing a backup's record", "component", "backup", "error", serr)
		}
		_ = d.Close()
	}
	return nil
}

// oldSafetyGzipFile writes src, compressed, to dst (created, owner-only), synced to the disk. On an error dst may be
// left: the caller removes it.
func oldSafetyGzipFile(src, dst string) error {
	in, err := os.Open(src) // #nosec G304 -- a server-chosen temp path in the backups folder
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()                                      // read only
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- a server-chosen path in the backups folder
	if err != nil {
		return err
	}
	zw := gzip.NewWriter(out)
	if _, err := io.Copy(zw, in); err != nil {
		_ = out.Close() // error path; the copy's error is returned
		return err
	}
	if err := zw.Close(); err != nil {
		_ = out.Close() // error path; the compressor's error is returned
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close() // error path; the sync's error is returned
		return err
	}
	return out.Close()
}
