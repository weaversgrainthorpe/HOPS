package store

import (
	"compress/gzip"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
)

// Making a backup on the new tables (design §4.5; plan phase 3.6a). A backup is a copy of the database
// (copyKept: every table, without the rows the scrub empties), scrubbed (scrub.go), checked, compressed, and recorded:
// its row in backups and its picture set are written in the same step as the file is put in place. If the row can't be
// written the file is deleted and the failure said, so a file never stands without its facts except after
// a crash, and then Settings › Backups lists it as a file with no row (CompareBackupFiles).
//
// Nothing here holds a backup in memory: the copy is made by SQLite on disk and compressed as a stream
// (Pi Zero, tenet 4).

// BackupsFolder is the backups' folder, in the data folder.
const BackupsFolder = "backups"

// The names of backup files (decision 13: the file name carries the UTC time the backup was made, written once
// from made_at and never read back). After the time comes a word for why it was made, as every release has
// named them, so a backups folder reads the same before and after the upgrade; it is never read back either.
const (
	backupNamePrefix = "hops-backup-"
	backupNameSuffix = ".db.gz"
	backupTempPrefix = ".making-" // a backup still being made: swept at the next start (SweepBackupTemps)
)

// backupNameWord is the word a backup's file name carries for its reason (as releases 3.0 to 3.1 named them).
func backupNameWord(reason, upgradeTo string) string {
	switch reason {
	case backupStartup:
		return "startup"
	case backupBeforeSave:
		return "pre-config-update"
	case backupByYou:
		return "manual"
	case backupAdded:
		return "uploaded"
	case backupBeforeRestore:
		return "pre-restore"
	case backupBeforeReset:
		return "pre-factory-reset"
	case backupBeforeUpgrade:
		return "pre-upgrade-to-" + safeNamePart(upgradeTo)
	}
	return "backup"
}

// safeNamePart keeps only what a backup's file name may hold.
func safeNamePart(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	return b.String()
}

// SaveBackupWait is how long the backup before a save waits for another backup that is still being made
// (tenet 9: "when another backup is still being made after a 10-second wait"); then it is skipped, and said.
var SaveBackupWait = 10 * time.Second

// BackupBusy: another backup was still being made after the wait, so this automatic one was skipped. The
// change it was for still goes ahead; the caller says so (tenet 9).
type BackupBusy struct{ Waited time.Duration }

func (e *BackupBusy) Error() string {
	return "another backup was still being made after " + hopstime.DurationWords(e.Waited)
}

// DatabaseDamaged: the database is damaged, so no backup was made and no older backup deleted (tenet 9: "A
// damaged database is never backed up, so a damaged copy never pushes out a sound one").
type DatabaseDamaged struct{ Detail string }

func (e *DatabaseDamaged) Error() string {
	return "HOPS's database is damaged (" + e.Detail + "), so no backup was made and no older backup was deleted"
}

// The plain words of a backup that couldn't be made.
const (
	// backupMakeAdvice: the backups folder is in the data folder, so HOPS's one data-folder sentence (the room advice
	// only when the cause is a full disk: backupMakeAdviceFor).
	backupMakeAdvice  = plainerr.DataFolderCheckSentence
	backupMakeLead    = "couldn't make the backup, and none was kept"
	backupMakeFailed  = backupMakeLead + ". " + backupMakeAdvice + ", then try again"
	backupCheckFailed = "couldn't make the backup: the new copy failed its check, so it wasn't kept. Try again; if it " +
		"keeps happening, run Check database on Settings › Database"
)

// makeFailed is a backup that couldn't be made at step (err why): its plain words say the cause when it is known
// (the disk is full, HOPS may not write there), so the admin sees why, never only what to check.
func makeFailed(step string, err error) *Failure {
	f := failure(backupMakeFailed, step, err)
	if c := plainerr.Cause(err); c != "" {
		f.What = backupMakeLead + ": " + c + ". " + backupMakeAdviceFor(err) + ", then try again"
	}
	return f
}

// BackupMakeAdvice is what to do about a backup that couldn't be made (ok false for any other failure, whose own plain
// words say it).
func BackupMakeAdvice(err error) (advice string, ok bool) {
	var f *Failure
	if errors.As(err, &f) && strings.HasPrefix(f.What, backupMakeLead) {
		return backupMakeAdviceFor(f.Err), true
	}
	return "", false
}

// backupMakeAdviceFor is what to check after a backup couldn't be made for err: the room advice only when the disk
// is full (dispatch 3.6e item 6).
func backupMakeAdviceFor(err error) string {
	return plainerr.Capital(plainerr.DataFolderCheckFor(err))
}

// BackupHooks are test seams: each does nothing unless a test sets it (tenet 2's named exception for a seam
// other packages' tests need).
type BackupHooks struct {
	// Create, when set, runs before a backup of that reason is made; its error fails the backup.
	Create func(reason string) error
	// BeforeRecord, when set, runs after the file is in place and before its row is written.
	BeforeRecord func() error
	// Remove, when set, replaces deleting a file.
	Remove func(path string) error
	// Check, when set, runs before the check of the database before a backup; its error stands for the check
	// failing to run.
	Check func() error
	// ReadContent, when set, runs before Add a backup from a file reads what the file holds; its error stands for
	// that read failing.
	ReadContent func() error
	// Copied, when set, runs with the new backup's copy of the database once it is made, before it is scrubbed; its
	// error fails the backup.
	Copied func(path string) error
}

// BackupService makes, lists and deletes backups of the database it is given, in dataDir's backups folder.
// One per running HOPS.
type BackupService struct {
	db       *sql.DB
	dataDir  string
	pictures *Pictures
	now      func() int64

	makeMu sync.Mutex // one backup at a time; also guards lastStem and lastN
	// stageMu: one restore got ready at a time (StageRestore takes it or refuses): there is one staging file (Task
	// 5.A5b, pen test B3).
	stageMu sync.Mutex
	// lastStem and lastN: the last name given (its time part, and its number in that second).
	lastStem string
	lastN    int

	mu   sync.Mutex // the fields below
	keep func() BackupKeep
	// listensAt is where HOPS listens now, which a restore keeps (StageRestore); nil: as saved in today's settings.
	listensAt func() ListenAt
	hooks     BackupHooks
	facts     backupFacts
	made      map[string]bool // the reasons a backup was made for since HOPS started
	checks    *DatabaseChecks // the database check on this database (Checks)

	oldFacts factsMemo // what reading each old file told (OldFiles; its own lock)
}

// BackupKeep is the Number of backups kept setting as the rotation uses it.
type BackupKeep struct {
	Count int
	// Unusable: the saved number couldn't be used, so Count is the default (said on Settings › Backups).
	Unusable bool
}

// NewBackupService is the backup service for db, whose file is in dataDir. keep reads Number of backups kept.
func NewBackupService(db *sql.DB, dataDir string, pictures *Pictures, keep func() BackupKeep) *BackupService {
	return &BackupService{db: db, dataDir: filepath.Clean(dataDir), pictures: pictures, keep: keep, now: hopstime.NowMillis}
}

// Dir is the backups folder.
func (s *BackupService) Dir() string { return filepath.Join(s.dataDir, BackupsFolder) }

// SetListensAt says where HOPS listens now: the running HOPS knows, which can differ from what is saved (a change
// waiting for a restart, or a port it couldn't use).
func (s *BackupService) SetListensAt(at func() ListenAt) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listensAt = at
}

// SetHooks sets the test seams.
func (s *BackupService) SetHooks(h BackupHooks) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hooks = h
}

func (s *BackupService) hook() BackupHooks {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hooks
}

// remove deletes a file (through the test seam when one is set).
func (s *BackupService) remove(path string) error {
	if h := s.hook(); h.Remove != nil {
		return h.Remove(path)
	}
	return os.Remove(path)
}

// Made is a backup that was made.
type Made struct {
	Backup Backup
	// Rotation is what the clean-up after it did (nil when it was held or had nothing to do).
	Rotation *RotationDone
}

// Make makes a backup for reason (upgradeTo: the release a before-upgrade backup is for), records it, then
// runs the clean-up. Every outcome is kept as a fact (Facts), so a backup HOPS made by itself that failed is
// shown, never only logged.
func (s *BackupService) Make(ctx context.Context, reason, upgradeTo string) (*Made, error) {
	b, err := s.make(ctx, reason, upgradeTo)
	s.noteMade(reason, err)
	if err != nil {
		return nil, err
	}
	made := &Made{Backup: *b}
	// The clean-up's failures are kept as facts by Rotate itself (and returned to the admin's own click).
	made.Rotation, _ = s.Rotate(ctx) // kept as a fact by Rotate, shown on Settings › Backups
	return made, nil
}

// MakeBeforeChange is the backup before a change to the tables. Its clean-up waits for the change: ChangeDone
// runs it once the change went ahead; ChangeRefused deletes this backup again when the change was refused, so a
// refused change leaves no backup and deletes no older one (tenet 9: the backups kept are the changes made).
//
// change is the change it comes before, in plain words and HOPS's on-screen names, as Settings › Backups shows it after
// "Before " (saving "My Lab"): recorded with the backup (before_change), so a label that can't be written fails the
// backup as any other row that can't be (owner 2026-12-22: "yes to backup labels").
func (s *BackupService) MakeBeforeChange(ctx context.Context, change string) (*Backup, error) {
	b, err := s.makeLabelled(ctx, backupBeforeSave, "", change)
	s.noteMade(backupBeforeSave, err)
	return b, err
}

// ChangeDone: the change MakeBeforeChange's backup was for went ahead, so the clean-up runs.
func (s *BackupService) ChangeDone(ctx context.Context) {
	_, _ = s.Rotate(ctx) // kept as a fact by Rotate, shown on Settings › Backups
}

// ChangeRefused: the change b was made for was refused, so nothing changed and b (a copy of the same data as
// the backup before it) is deleted, file then row. If it can't be, it stays: a sound backup, listed as any
// other, and the next clean-up treats it as one.
func (s *BackupService) ChangeRefused(ctx context.Context, b *Backup) {
	if b == nil {
		return
	}
	if err := s.remove(filepath.Join(s.Dir(), b.FileName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("a refused change's backup couldn't be deleted; it is kept as a backup", "component", "backup",
			"name", b.FileName, "error", err)
		return
	}
	if err := DeleteBackupRow(ctx, s.db, b.ID); err != nil && !errors.Is(err, ErrNoBackup) {
		slog.Warn("a refused change's backup row couldn't be deleted; it is listed as a backup whose file is gone",
			"component", "backup", "name", b.FileName, "error", err)
	}
}

func (s *BackupService) make(ctx context.Context, reason, upgradeTo string) (*Backup, error) {
	return s.makeLabelled(ctx, reason, upgradeTo, "")
}

// makeLabelled is make, with the change a backup before a change came before (change; "" for every other backup).
func (s *BackupService) makeLabelled(ctx context.Context, reason, upgradeTo, change string) (*Backup, error) {
	if h := s.hook(); h.Create != nil {
		if err := h.Create(reason); err != nil {
			return nil, makeFailed("the test seam", err)
		}
	}
	if err := s.lockMake(reason); err != nil {
		return nil, err
	}
	defer s.makeMu.Unlock()

	uncheckedWhy, err := s.gate(ctx)
	if err != nil {
		return nil, err
	}
	s.noteUnchecked(uncheckedWhy)
	unchecked := uncheckedWhy != nil
	dir := s.Dir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, makeFailed("making the backups folder", err)
	}
	madeAt := s.now()
	name, err := s.newName(ctx, madeAt, reason, upgradeTo)
	if err != nil {
		return nil, err
	}
	tmp := filepath.Join(dir, backupTempPrefix+name+".tmp")
	tmpGz := tmp + ".gz"
	final := filepath.Join(dir, name)
	cleanTemps := func() {
		for _, p := range []string{tmp, tmp + "-journal", tmpGz} {
			_ = os.Remove(p) // a leftover temp is swept and said at the next start (SweepBackupTemps)
		}
	}
	// A stopped earlier try's files (a start stopped while its backup was being made, in the same second), so the copy,
	// which is never made over a file (makeEmptyCopy), finds none there. One that can't be removed fails the backup with
	// its own cause (HOPS may not write to the folder; backups-safety, R3.6c round 2).
	for _, p := range []string{tmp, tmp + "-journal", tmpGz} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, makeFailed("removing an earlier try's leftover "+filepath.Base(p), err)
		}
	}
	defer cleanTemps()

	if err := copyKept(ctx, s.db, tmp); err != nil {
		return nil, makeFailed("copying the database", err)
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return nil, makeFailed("restricting the copy to HOPS", err)
	}
	if h := s.hook(); h.Copied != nil {
		if err := h.Copied(tmp); err != nil {
			return nil, makeFailed("the test seam", err)
		}
	}
	if err := Scrub(ctx, tmp); err != nil {
		return nil, err
	}
	pictures, content, err := checkBackupCopy(ctx, tmp)
	if err != nil {
		return nil, err
	}
	if err := gzipTo(tmp, tmpGz); err != nil {
		return nil, makeFailed("compressing the copy", err)
	}
	info, err := os.Stat(tmpGz)
	if err != nil {
		return nil, makeFailed("reading the new backup's size", err)
	}
	if err := os.Rename(tmpGz, final); err != nil {
		return nil, makeFailed("putting the backup in place", err)
	}
	if err := restoreswap.SyncDir(dir); err != nil {
		_ = os.Remove(final) // the failure returned says no backup was kept; a file left is listed as a file with no row
		return nil, makeFailed("saving the backups folder", err)
	}
	if h := s.hook(); h.BeforeRecord != nil {
		err = h.BeforeRecord()
	}
	var id int64
	if err == nil {
		id, err = RecordBackup(ctx, s.db, NewBackup{FileName: name, MadeAt: madeAt, Reason: reason, UpgradeTo: upgradeTo,
			BeforeChange: change, MadeWithoutCheck: unchecked, Bytes: info.Size(), ContentSHA256: content}, pictures)
	}
	if err != nil {
		// No file without its facts (design §4.5): the file goes, and the failure says so. If it can't be deleted
		// either, that is said too, and Settings › Backups lists it as a file with no row, with Delete.
		var f *Failure
		if !errors.As(err, &f) {
			f = failure(backupRecordFailed, "recording "+name, err)
		}
		if rmErr := s.remove(final); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			return nil, failure("couldn't record the backup's details, and couldn't delete its file either. It is listed on "+
				"Settings › Backups as a file HOPS has no details of: delete it there", f.Technical+"; deleting "+name, rmErr)
		}
		return nil, f
	}
	b, err := GetBackup(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	return b, nil
}

// lockMake takes the one-backup-at-a-time lock. The backup before a save waits SaveBackupWait and is then
// skipped (BackupBusy); every other backup waits its turn.
func (s *BackupService) lockMake(reason string) error {
	if reason != backupBeforeSave {
		s.makeMu.Lock()
		return nil
	}
	deadline := time.Now().Add(SaveBackupWait)
	for {
		if s.makeMu.TryLock() {
			return nil
		}
		if !time.Now().Before(deadline) {
			return &BackupBusy{Waited: SaveBackupWait}
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// gate checks the database before it is backed up (tenet 9). Damaged (known already, or found now): refused,
// and the damage recorded. Couldn't be checked: the backup goes ahead, marked "made without check", and why is
// answered (unchecked), for the fact Settings › Backups and the notices show.
func (s *BackupService) gate(ctx context.Context) (unchecked *UncheckedFact, err error) {
	h, herr := ReadHealth(ctx, s.db)
	if herr == nil && h.DamagedAt != 0 {
		return nil, &DatabaseDamaged{Detail: h.DamageDetail}
	}
	var problems []string
	qerr := error(nil)
	if hk := s.hook(); hk.Check != nil {
		qerr = hk.Check()
	}
	if qerr == nil {
		problems, qerr = quickCheck(ctx, s.db)
	}
	if qerr == nil && len(problems) > 0 {
		detail := strings.Join(problems, "; ")
		if rerr := RecordDatabaseDamage(ctx, s.db, s.now(), "backup-check", detail); rerr != nil {
			detail += " (and HOPS couldn't record that: " + rerr.Error() + ")"
		}
		return nil, &DatabaseDamaged{Detail: detail}
	}
	switch {
	case qerr != nil:
		return &UncheckedFact{At: s.now(), Why: "its check of the database file couldn't run", Detail: "quick_check: " + qerr.Error(),
			FileUnchecked: true}, nil
	case herr != nil:
		return &UncheckedFact{At: s.now(), Why: "it couldn't read its record of whether the database was found damaged before",
			Detail: "reading db_health: " + herr.Error()}, nil
	}
	return nil, nil
}

// quickCheck is SQLite's quick check of db: its problems (none: sound). An error: it couldn't be checked.
func quickCheck(ctx context.Context, q querier) ([]string, error) {
	rows, err := q.QueryContext(ctx, `PRAGMA quick_check(100)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var problems []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return nil, err
		}
		if line != "ok" {
			problems = append(problems, trunc(line))
		}
	}
	return problems, rows.Err()
}

// newName is a backup file name no file and no row has yet, and never one this HOPS gave before in the same
// second (a backup deleted since must not lend its name to a newer one: a page loaded before the delete would
// act on the newer backup). The caller holds makeMu.
func (s *BackupService) newName(ctx context.Context, madeAt int64, reason, upgradeTo string) (string, error) {
	stem := backupNamePrefix + hopstime.FileStamp(time.UnixMilli(madeAt))
	word := backupNameWord(reason, upgradeTo)
	start := 1
	if stem == s.lastStem {
		start = s.lastN + 1
	}
	for n := start; n < 1000; n++ {
		name := stem + "_" + word + backupNameSuffix
		if n > 1 {
			name = fmt.Sprintf("%s-%d_%s%s", stem, n, word, backupNameSuffix)
		}
		var rows int
		if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM backups WHERE file_name IN (?, ?)`, name,
			strings.TrimSuffix(name, ".gz")).Scan(&rows); err != nil {
			return "", makeFailed("checking the new backup's name is free", err)
		}
		_, gzErr := os.Lstat(filepath.Join(s.Dir(), name))
		_, dbErr := os.Lstat(filepath.Join(s.Dir(), strings.TrimSuffix(name, ".gz")))
		if rows == 0 && errors.Is(gzErr, os.ErrNotExist) && errors.Is(dbErr, os.ErrNotExist) {
			s.lastStem, s.lastN = stem, n
			return name, nil
		}
	}
	return "", makeFailed("naming the new backup", errors.New("1,000 backups in one second"))
}

// copyKept makes a backup's copy of db, a new file at path: every table and index db has, as SQLite wrote them, and
// the rows of every table but those the scrub empties (scrubEmpty), all read in one read transaction, so the copy is
// one moment of the data. The emptied tables' rows are never copied (Task 5.A7b): the backups' own list and its
// pictures, which grow with backups × pictures, and the sign-ins and secrets, which a backup never holds (R17). So the
// copy, and the scrub after it, do the same work however many backups there are. The scrub then runs on it as on any
// copy, and checks it. Nothing is held in memory: SQLite copies the rows from file to file.
func copyKept(ctx context.Context, db *sql.DB, path string) (err error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }() // returns the connection to the pool
	type object struct{ kind, name, sql string }
	var schema []object
	if err := eachRow(ctx, conn, `SELECT type, name, sql FROM main.sqlite_master WHERE sql IS NOT NULL
  AND type IN ('table', 'index') AND name NOT LIKE 'sqlite\_%' ESCAPE '\' ORDER BY rowid`, func(sc scanner) error {
		var o object
		if err := sc.Scan(&o.kind, &o.name, &o.sql); err != nil {
			return err
		}
		schema = append(schema, o)
		return nil
	}); err != nil {
		return fmt.Errorf("reading the database's tables: %w", err)
	}
	header := map[string]int64{"page_size": 0, "auto_vacuum": 0, "user_version": 0, "application_id": 0}
	for p := range header {
		var v int64
		if err := conn.QueryRowContext(ctx, `PRAGMA main.`+p).Scan(&v); err != nil {
			return fmt.Errorf("reading the database's %s: %w", p, err)
		}
		header[p] = v
	}
	if err := makeEmptyCopy(ctx, path, header, func(q querier) error {
		for _, o := range schema {
			if _, err := q.ExecContext(ctx, o.sql); err != nil {
				return fmt.Errorf("making %s %s: %w", o.kind, o.name, err)
			}
		}
		return nil
	}); err != nil {
		return err
	}
	// The key checks are off while the rows are copied, as VACUUM INTO copied them: the rows come from a database
	// whose keys were checked as each was written, and checked one by one as they are copied, each icon would look
	// through every tile for those showing it (icons × tiles: 150 ms of a 230 ms copy in A7b's load run). The copy's
	// keys are checked once, whole, before it is kept, and the connection gets its key checks back before it goes
	// back to the pool; if it can't, it is closed, never reused without them.
	var keys int
	if err := conn.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&keys); err != nil {
		return fmt.Errorf("reading the key checks: %w", err)
	}
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys=OFF`); err != nil {
		return fmt.Errorf("pausing the key checks: %w", err)
	}
	defer func() {
		if _, kerr := conn.ExecContext(context.WithoutCancel(ctx), fmt.Sprintf(`PRAGMA foreign_keys=%d`, keys)); kerr != nil {
			_ = conn.Raw(func(any) error { return driver.ErrBadConn }) // closes the connection
			if err == nil {
				err = fmt.Errorf("turning the key checks back on: %w", kerr)
			}
		}
	}()
	if _, err := conn.ExecContext(ctx, `ATTACH DATABASE ? AS hops_copy`, path); err != nil {
		return fmt.Errorf("opening the copy: %w", err)
	}
	defer func() {
		if _, derr := conn.ExecContext(context.WithoutCancel(ctx), `DETACH DATABASE hops_copy`); derr != nil && err == nil {
			err = fmt.Errorf("closing the copy: %w", derr)
		}
	}()
	if _, err := conn.ExecContext(ctx, `PRAGMA hops_copy.journal_mode=MEMORY`); err != nil {
		return fmt.Errorf("opening the copy: %w", err)
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("starting the copy: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // after Commit: does nothing
	// Read in this transaction: the copy's tables are the ones being copied from, never ones changed since.
	same, err := sameSchema(ctx, tx)
	if err != nil {
		return fmt.Errorf("comparing the copy's tables: %w", err)
	}
	if !same {
		return errors.New("the database's tables changed while the copy was being made")
	}
	for _, o := range schema {
		if o.kind != "table" || scrubRules[o.name] == scrubEmpty {
			continue
		}
		quoted := `"` + strings.ReplaceAll(o.name, `"`, `""`) + `"`
		// Into an empty table of the same form, SQLite copies the table and its indexes page by page, as VACUUM does.
		if _, err := tx.ExecContext(ctx, `INSERT INTO hops_copy.`+quoted+` SELECT * FROM main.`+quoted); err != nil {
			return fmt.Errorf("copying %s: %w", o.name, err)
		}
	}
	// AUTOINCREMENT's record of the ids given, as the database has it (an id is never given twice, in the copy too).
	var seq int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM main.sqlite_master WHERE name = 'sqlite_sequence'`).Scan(&seq); err != nil {
		return fmt.Errorf("copying the ids given: %w", err)
	}
	if seq > 0 {
		for _, q := range []string{`DELETE FROM hops_copy.sqlite_sequence`, `INSERT INTO hops_copy.sqlite_sequence SELECT * FROM main.sqlite_sequence`} {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return fmt.Errorf("copying the ids given: %w", err)
			}
		}
	}
	// Every key in the copy points at a row the copy has: none points into a table whose rows were left out.
	broken := 0
	if err := eachRow(ctx, tx, `PRAGMA hops_copy.foreign_key_check`, func(scanner) error { broken++; return nil }); err != nil {
		return fmt.Errorf("checking the copy's keys: %w", err)
	}
	if broken > 0 {
		return fmt.Errorf("checking the copy's keys: %d rows point at rows the copy doesn't have", broken)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("finishing the copy: %w", err)
	}
	return nil
}

// makeEmptyCopy makes the new database file at path (only HOPS may read it: 0600; never over a file there) with the
// header values given (page size, auto-vacuum, user version, application id) and the schema fill writes.
func makeEmptyCopy(ctx context.Context, path string, header map[string]int64, fill func(q querier) error) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	uri, err := sqlitefile.URI(path, "mode=rw")
	if err != nil {
		return err
	}
	cp, err := sql.Open("sqlite", uri)
	if err != nil {
		return err
	}
	defer func() { _ = cp.Close() }() // the success path closes it and checks the error
	cp.SetMaxOpenConns(1)
	// The page size and auto-vacuum take effect only before the first table is made.
	for _, p := range []string{"page_size", "auto_vacuum"} {
		if _, err := cp.ExecContext(ctx, fmt.Sprintf(`PRAGMA %s=%d`, p, header[p])); err != nil {
			return fmt.Errorf("making the copy: %w", err)
		}
	}
	var mode string
	if err := cp.QueryRowContext(ctx, `PRAGMA journal_mode=MEMORY`).Scan(&mode); err != nil {
		return fmt.Errorf("making the copy: %w", err)
	}
	err = inTxAs(ctx, cp, backupMakeFailed, func(q querier) error {
		if err := fill(q); err != nil {
			return err
		}
		for _, p := range []string{"user_version", "application_id"} {
			if _, err := q.ExecContext(ctx, fmt.Sprintf(`PRAGMA %s=%d`, p, header[p])); err != nil {
				return fmt.Errorf("making the copy: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return cp.Close()
}

// sameSchema: the copy (hops_copy) has exactly the tables, indexes and their text the database (main) has.
func sameSchema(ctx context.Context, q querier) (bool, error) {
	read := func(db string) ([]string, error) {
		var out []string
		err := eachRow(ctx, q, `SELECT type || ' ' || name || ' ' || tbl_name || ' ' || coalesce(sql, '') FROM `+db+
			`.sqlite_master ORDER BY type, name`, func(sc scanner) error {
			var line string
			if err := sc.Scan(&line); err != nil {
				return err
			}
			out = append(out, line)
			return nil
		})
		return out, err
	}
	live, err := read("main")
	if err != nil {
		return false, err
	}
	cp, err := read("hops_copy")
	if err != nil {
		return false, err
	}
	return slices.Equal(live, cp), nil
}

// checkBackupCopy checks the scrubbed copy at path before it is kept: sound, in this HOPS's form, and which
// pictures it needs (read from the copy itself, so the list is exactly the copy's).
func checkBackupCopy(ctx context.Context, path string) (pictures []string, content string, err error) {
	db, err := openCopyReadOnly(path)
	if err != nil {
		return nil, "", failure(backupCheckFailed, "opening the copy", err)
	}
	defer func() {
		if cerr := db.Close(); cerr != nil && err == nil {
			err = failure(backupCheckFailed, "closing the copy", cerr)
		}
	}()
	problems, err := quickCheck(ctx, db)
	if err != nil {
		return nil, "", failure(backupCheckFailed, "checking the copy", err)
	}
	if len(problems) > 0 {
		return nil, "", failure(backupCheckFailed, "checking the copy", errors.New(strings.Join(problems, "; ")))
	}
	form, err := FindForm(ctx, db)
	if err != nil {
		return nil, "", failure(backupCheckFailed, "reading the copy's form", err)
	}
	if form != FormNew {
		return nil, "", failure(backupCheckFailed, "reading the copy's form", fmt.Errorf("form %q", form))
	}
	pictures, err = NeededPictures(ctx, db)
	if err != nil {
		return nil, "", err
	}
	if content, err = ContentPrint(ctx, db); err != nil {
		return nil, "", failure(backupCheckFailed, "reading what the copy holds", err)
	}
	return pictures, content, nil
}

// openCopyReadOnly opens a database copy without changing it.
func openCopyReadOnly(path string) (*sql.DB, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, err // never open (and so make) an empty file in its place
	}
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

// gzipTo compresses src into a new file dst (0600, never over an existing file), as a stream, and saves it to disk.
func gzipTo(src, dst string) (err error) {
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
		if err != nil {
			_ = os.Remove(dst) // the error returned says the backup wasn't kept
		}
	}()
	zw := gzip.NewWriter(out)
	if _, err = io.Copy(zw, in); err != nil {
		return err
	}
	if err = zw.Close(); err != nil {
		return err
	}
	return out.Sync()
}

// gunzipTo unpacks the compressed file src into a new file dst (0600), as a stream, writing at most limit bytes
// (0: no limit). errTooLarge when it holds more. The file is always one made here: a file or a link that is at dst already is refused.
func gunzipTo(src, dst string, limit int64) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }() // read only
	out, err := gunzip(in, limit, func() (*os.File, error) { return os.OpenFile(dst, newFileOnly, 0o600) })
	if out == nil {
		return err
	}
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(dst) // the error returned says nothing was unpacked
	}
	return err
}

// newFileOnly opens a file for writing only by making it: never one that is there, nor through a link.
const newFileOnly = os.O_WRONLY | os.O_CREATE | os.O_EXCL | noFollow

// gunzip unpacks in into the file that create makes, writing at most limit bytes (0: no limit), and answers that file still open,
// with an error too: the caller closes it, and removes it after an error.
func gunzip(in io.Reader, limit int64, create func() (*os.File, error)) (*os.File, error) {
	zr, err := gzip.NewReader(in)
	if err != nil {
		return nil, unpackFailed(err)
	}
	out, err := create()
	if err != nil {
		return nil, err
	}
	var r io.Reader = zr
	if limit > 0 {
		r = io.LimitReader(zr, limit+1)
	}
	n, err := io.Copy(out, r)
	if err != nil {
		return out, unpackFailed(err)
	}
	if limit > 0 && n > limit {
		return out, errTooLarge
	}
	if err := zr.Close(); err != nil {
		return out, unpackFailed(err)
	}
	return out, nil
}

// damagedFile: a compressed file's bytes are damaged (not a disk failure of HOPS's own).
type damagedFile struct{ err error }

func (e *damagedFile) Error() string { return "the compressed file is damaged: " + e.err.Error() }
func (e *damagedFile) Unwrap() error { return e.err }

// unpackFailed is err, met while unpacking a compressed file, as what it is: a file HOPS couldn't read or write (the
// disk is full, say), as it is; anything else is the compressed bytes' own damage.
func unpackFailed(err error) error {
	if isFileFailure(err) {
		return err
	}
	return &damagedFile{err}
}

// isFileFailure: err is a failed read or write of a file on disk, never the fault of what is being unpacked.
func isFileFailure(err error) bool {
	var pe *fs.PathError
	return errors.As(err, &pe)
}

var errTooLarge = errors.New("larger than the limit")

// SweepBackupTemps removes what a stopped backup, download or upload left in the backups folder, and what a picture
// being added when HOPS stopped left in the pictures folder (HOPS's own temporary files, this HOPS's and a released
// HOPS's: ownTemps; sweepFolderTemps, one sweep for both), and what a stopped restore left in the data folder
// (sweepRestoreStaging).
// What it couldn't remove is a fact (TempsLeft: Settings › Backups and a notice say it) and is returned, for the log;
// a sweep that removes them all clears it.
func (s *BackupService) SweepBackupTemps() error {
	backupsErr := s.sweepFolderTemps(s.Dir(), BackupsFolder, true)
	var picturesErr error
	if s.pictures != nil {
		// Under filesMu, as an add writes its temporary file: one being written now is never taken for a leftover.
		filesMu.Lock()
		picturesErr = s.sweepFolderTemps(s.pictures.Dir(), newPicturesDir, false)
		filesMu.Unlock()
	}
	restoreErr := s.sweepRestoreStaging()
	err := errors.Join(backupsErr, picturesErr, restoreErr)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.facts.TempsLeft = nil
	if err != nil {
		s.facts.TempsLeft = &BackupFact{At: s.now(), Why: tempsLeftWords(backupsErr, picturesErr, restoreErr), Detail: err.Error()}
	}
	return err
}

// tempsLeft says, for each folder the start sweeps, what leaves HOPS's temporary files there and where that is: said
// as "left in its <where> by <what>", each folder's part reading on its own (Task 4.3).
var tempsLeft = map[string]struct{ what, where string }{
	BackupsFolder:  {"an interrupted backup, upload or download", "backups folder"},
	newPicturesDir: {"a picture HOPS was adding when it stopped", "pictures folder"},
	"":             {"an interrupted restore", "data folder"},
}

// tempsLeftWords says which temporary files the sweep couldn't remove, and where: the backups folder's (backups), the
// pictures folder's (pictures), the data folder's of a stopped restore (restore), each one that failed.
func tempsLeftWords(backups, pictures, restore error) string {
	var said []string
	var cause error
	for _, f := range []struct {
		folder string
		err    error
	}{{BackupsFolder, backups}, {newPicturesDir, pictures}, {"", restore}} {
		if f.err == nil {
			continue
		}
		if cause == nil {
			cause = f.err
		}
		said = append(said, "in its "+tempsLeft[f.folder].where+" by "+tempsLeft[f.folder].what)
	}
	// Each folder's part holds commas of its own ("a backup, upload or download"), so the last part follows ", and ".
	parts := said[0]
	if n := len(said); n > 1 {
		parts = strings.Join(said[:n-1], ", ") + ", and " + said[n-1]
	}
	return "HOPS couldn't remove the temporary files left " + parts + " (" + plainerr.Reason(cause) + "). " +
		"They take room but change nothing; HOPS tries again when it next starts. If this stays, " + plainerr.DataFolderCheck
}

// sweepRestoreStaging removes what a stopped restore left in the data folder: HOPS's own temporary files there
// (ownTemps: a journal being written, never read, so it goes whatever else is there), and what a restore stopped while
// it was being got ready (StageRestore) left: the file it unpacks the backup into and what SQLite keeps beside it
// (stagingFiles). Those only when no restore waits: hops.db.restore-pending, a restore that waits, is never touched.
// (At a start none waits by then: the start applies it, or sets it aside, before the sweep, and its recovery is done;
// a staging the admin starts later clears these files itself.)
func (s *BackupService) sweepRestoreStaging() error {
	paths, lookErr := sweptRestoreTemps(s.dataDir)
	var failed []string
	var errs []error
	for _, p := range paths {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			failed = append(failed, filepath.Base(p))
			errs = append(errs, err)
		}
	}
	var removeErr error
	if len(failed) > 0 {
		removeErr = failure("couldn't remove the temporary files left in the data folder by an interrupted restore. They take "+
			"room but change nothing; HOPS tries again when it next starts",
			"removing temporary files ("+strings.Join(failed, ", ")+")", errors.Join(errs...))
	}
	return errors.Join(lookErr, removeErr)
}

// sweepFolderTemps removes HOPS's own temporary files (ownTemps) in dir, folder of the data folder; folders too when
// dirs (a backups folder's: 3.1's upload of a compressed backup unpacked into one), else only files (a folder of that
// name isn't one HOPS made). Nothing else there is touched. What it couldn't remove is said (R2), with what left it.
func (s *BackupService) sweepFolderTemps(dir, folder string, dirs bool) error {
	left := tempsLeft[folder]
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return failure("couldn't look for temporary files in the "+left.where, "reading the "+left.where, err)
	}
	var failed []string
	var errs []error
	for _, e := range entries {
		n := e.Name()
		if !isOwnTemp(folder, n) || (!dirs && !e.Type().IsRegular()) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, n)); err != nil {
			failed = append(failed, n)
			errs = append(errs, err)
		}
	}
	if len(failed) > 0 {
		return failure("couldn't remove the temporary files left in the "+left.where+" by "+left.what+". They take room but "+
			"change nothing; HOPS tries again when it next starts",
			"removing temporary files ("+strings.Join(failed, ", ")+")", errors.Join(errs...))
	}
	return nil
}

// The temp-file prefixes of the download archive and Add from a file (backup_archive.go).
const (
	archiveTempPrefix = ".download-"
	uploadTempPrefix  = ".upload-"
)

// ownTemps match the names of HOPS's own temporary files, by the folder of the data folder they are in ("" the data
// folder itself): this HOPS's, and those a released HOPS (3.0, 3.1) made. The one list of them: a new temporary file
// gets its name here. The upgrade's list never names one (listUnknown, readPictureFolders, tidyOldFiles: it would
// call HOPS's own file unknown, or name a file that is gone). The start's sweep removes those in the data folder
// (sweepRestoreStaging), the backups folder and the pictures folder (sweepFolderTemps), and says one it can't remove
// (TempsLeft); those in
// the old pictures folders and the attic, which only a released HOPS's data has, go with their folder (tidyOldFiles).
// oldRestoreImagesSuffix ends the name of the marker a 3.x staged restore left beside hops.db.restore-pending (the
// pictures it would put back), which 3.x wrote through a temporary file.
const oldRestoreImagesSuffix = ".restore-images"

var ownTemps = map[string][]string{
	"": {
		filepath.Base(restoreswap.RestoreJournalTempPath(liveDBName)),                                       // a restore's journal being written; 3.1's too
		"." + filepath.Base(restoreswap.PendingRestorePath(liveDBName)) + oldRestoreImagesSuffix + "-*.tmp", // 3.x: a staged restore's pictures marker being written
	},
	BackupsFolder: {
		backupTempPrefix + "*",           // a backup being made or compared, the upgrade's work copy (upgradePrintWork)
		archiveTempPrefix + "*",          // a download, or a damaged copy's work folder; 3.1's download
		uploadTempPrefix + "*",           // Add from a file; 3.1's upload (a file, or a folder for a compressed one)
		checkTempPrefix + "*",            // a backup unpacked for Check database
		oldSafetyTempPrefix + "*",        // the safety backup before an upgrade, being made
		".*" + oldImageRecord + "-*.tmp", // a backup's record of its pictures being written (that safety backup's; 3.1's)
		oldNoticesFile + ".tmp",          // 3.1's backup notices being written
	},
	newPicturesDir:    {addingTempPrefix + "*"},         // a picture being added (Pictures.writeFileWith)
	oldIconsDir:       {".install-*.tmp"},               // 3.0/3.1: a picture being put in place
	oldBackgroundsDir: {".install-*.tmp"},               // 3.0/3.1: a picture being put in place
	oldAtticDir:       {"." + oldAtticIndex + "-*.tmp"}, // 3.0/3.1: the attic's list being written
}

// isOwnTemp: name, in folder of the data folder ("" the data folder itself), is one of HOPS's own temporary files
// (ownTemps).
func isOwnTemp(folder, name string) bool {
	for _, p := range ownTemps[folder] {
		if ok, err := path.Match(p, name); err == nil && ok { // the patterns are fixed: TestOwnBackupTempPatternsAreValid
			return true
		}
	}
	return false
}

// isOwnBackupTemp: name, in the backups folder, is one of HOPS's own temporary files (ownTemps).
func isOwnBackupTemp(name string) bool { return isOwnTemp(BackupsFolder, name) }
