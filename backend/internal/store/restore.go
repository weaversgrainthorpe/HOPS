package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/backupname"
	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
)

// Restoring a backup (design §4.5; plan phase 3.6b). A restore is staged now and applied at the next start,
// before the database is opened (never under an open connection):
//
//  1. Stage (StageRestore): the backup's file is unpacked beside the database as hops.db.restore-pending.tmp,
//     checked (a HOPS backup in a form this HOPS reads, not damaged, not from a newer HOPS), scrubbed, and given
//     the new admin password (R17: a backup never holds one; the new form's admin row, with today's admin name;
//     an older form's users row, so its conversion keeps it and never makes "admin"/"admin", C5) and the port and
//     Listen on HOPS uses now (owner, 2026-12-26: HOPS stays where it is listening; the "HOPS is updating" page
//     reads them from the staged file too). Then the pinned safety backup "before a restore" of today's data; if it
//     can't be made, nothing is restored. Then the stage is renamed into place. The backup's file was unpacked first, so the safety backup's clean-up can never
//     delete the backup being restored.
//  2. Apply (ApplyRestore, at the next start): an older form is converted in the staged file by the upgrade's
//     own converter (ConvertRestored); today's facts are carried into it (Carry); then today's journal swap
//     (restoreswap.RecoverAndApplyRestoreWith). If any of it fails, HOPS keeps running on its data, the staged file
//     is set aside with everything SQLite keeps beside it, and the admin is told which step failed.

// liveDBName is HOPS's database in its data folder.
const liveDBName = "hops.db"

// LiveDBPath is HOPS's database in the data folder dataDir.
func LiveDBPath(dataDir string) string { return filepath.Join(filepath.Clean(dataDir), liveDBName) }

// The plain words of a restore that didn't happen at Restore (nothing changed).
const (
	// restoreStageFailed: getting the backup ready failed for a cause HOPS can't name (stageFailed says the disk
	// only when the disk is the cause: 3.6b review S12). The API leads it with "Couldn't restore the backup: ".
	restoreStageLead   = "HOPS couldn't get the backup ready to restore"
	restoreStageFailed = restoreStageLead + ". Try again; if it keeps happening, restart HOPS from Settings › Global settings"
	// restoreUnchecked: SQLite's check of the unpacked backup couldn't run (never "damaged": 3.6b review S11).
	restoreUnchecked = "HOPS couldn't check the backup before restoring it. Try again; if it keeps happening, restart " +
		"HOPS from Settings › Global settings"
)

// ErrRestoreNeedsPassword: a restore was asked for without a new admin password (Task 187); nothing changed.
var ErrRestoreNeedsPassword = restoreswap.ErrRestoreNeedsPassword

// ErrRestoreBeingStaged: another restore is being got ready, so this one wasn't started; nothing changed (Task 5.A5b,
// pen test B3: two at once shared one staging file).
var ErrRestoreBeingStaged = errors.New("another restore is being got ready")

// SafetyBackupFailed: the safety backup of today's data before a restore couldn't be made, so nothing was
// restored (tenet 9).
type SafetyBackupFailed struct{ Err error }

func (e *SafetyBackupFailed) Error() string {
	return "the safety backup before the restore failed: " + e.Err.Error()
}
func (e *SafetyBackupFailed) Unwrap() error { return e.Err }

// Staged is a restore that waits for the next start.
type Staged struct {
	Backup Backup
	// OldForm is the backup's older form (converted at the next start), "" for this HOPS's own.
	OldForm string
	// SafetyBackup is the safety backup's file name; "" when today's database was damaged and a copy of it was
	// kept aside instead (DamagedCopy).
	SafetyBackup string
	DamagedCopy  string
}

// stagingFile is where a restore is got ready (StageRestore) before it is renamed to pending, the restore that waits.
func stagingFile(pending string) string { return pending + ".tmp" }

// stagingFiles are the file a restore is got ready in and what SQLite keeps beside it: HOPS's own, never used again
// once the staging stops (the next one starts over), so StageRestore and the start's sweep remove them.
func stagingFiles(pending string) []string {
	tmp := stagingFile(pending)
	return []string{tmp, tmp + "-journal", tmp + "-wal", tmp + "-shm"}
}

// sweptRestoreTemps are the files, in the data folder dir, that the start's sweep removes for a stopped restore
// (sweepRestoreStaging): HOPS's own temporary files there (ownTemps), and what a restore stopped while it was being
// got ready left (stagingFiles), those only when no restore waits. err: whether a restore waits can't be told; the
// staging files are then left (and that is said by the sweep).
func sweptRestoreTemps(dir string) ([]string, error) {
	var paths []string
	for _, p := range ownTemps[""] {
		found, err := filepath.Glob(filepath.Join(dir, p)) // the patterns are fixed: TestOwnBackupTempPatternsAreValid
		if err != nil {
			return paths, failure("couldn't look for what an interrupted restore left in the data folder", "matching "+p, err)
		}
		paths = append(paths, found...)
	}
	pending := restoreswap.PendingRestorePath(LiveDBPath(dir))
	if _, err := os.Lstat(pending); err == nil {
		return paths, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return paths, failure("couldn't look for what an interrupted restore left in the data folder", "looking for a restore that waits", err)
	}
	return append(paths, stagingFiles(pending)...), nil
}

// sweptStagingNames are the names, in the data folder dir, of what the start's sweep removes for a stopped restore
// (sweptRestoreTemps). The upgrade's list never names these (listUnknown).
func sweptStagingNames(dir string) map[string]bool {
	paths, _ := sweptRestoreTemps(dir) // can't tell whether a restore waits: the sweep leaves the staging files, and says so
	names := map[string]bool{}
	for _, p := range paths {
		names[filepath.Base(p)] = true
	}
	return names
}

// PendingRestorePath is where a staged restore waits, beside the database.
func (s *BackupService) PendingRestorePath() string {
	return restoreswap.PendingRestorePath(LiveDBPath(s.dataDir))
}

// PendingRestore: a restore is staged, waiting for the next start. One with its journal beside it doesn't wait: a start
// undid it and couldn't set it aside, and the next start tries that again (restoreswap).
func (s *BackupService) PendingRestore() bool {
	_, err := os.Lstat(s.PendingRestorePath())
	_, undone := os.Lstat(restoreswap.RestoreJournalPath(LiveDBPath(s.dataDir)))
	return err == nil && undone != nil
}

// DiscardPendingRestore cancels the waiting restore (fs.ErrNotExist when none waits): the staged file and
// anything SQLite kept beside it go.
func (s *BackupService) DiscardPendingRestore() error {
	p := s.PendingRestorePath()
	if _, err := os.Lstat(p); err != nil {
		return err
	}
	for _, suf := range []string{"-journal", "-wal", "-shm", ""} {
		if err := os.Remove(p + suf); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if _, err := s.db.Exec(`DELETE FROM once_done WHERE name = ?`, onceRestoreStaged); err != nil {
		// Only the note of which backup was staged: read only while a restore is staged, replaced at the next one.
		slog.Warn("couldn't clear the note of the backup staged", "component", "backup", "error", err)
	}
	slog.Info("staged restore cancelled", "component", "backup")
	return nil
}

// StageRestore stages the restore of the backup name with the new admin password's hash (see the top of this
// file). Refusals change nothing: ErrRestoreBeingStaged, ErrNotABackupName, ErrNoBackup, ErrRestoreNeedsPassword,
// *DamagedBackup (it is then marked damaged), *NotUsableBackup, *SafetyBackupFailed, or a *Failure.
func (s *BackupService) StageRestore(ctx context.Context, name, adminHash string) (*Staged, error) {
	// One at a time: a second, while one is being got ready, would share its staging file (pen test B3).
	if !s.stageMu.TryLock() {
		return nil, ErrRestoreBeingStaged
	}
	defer s.stageMu.Unlock()
	b, err := s.ByName(ctx, name)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(adminHash, "$2") {
		return nil, ErrRestoreNeedsPassword
	}
	if b.DamagedAt != 0 {
		return nil, &DamagedBackup{FileName: b.FileName, Err: errors.New(b.DamageDetail)}
	}
	live := LiveDBPath(s.dataDir)
	if err := restoreswap.ClearLeftoverJournal(live); err != nil {
		return nil, failure("an earlier restore isn't finished. Restart HOPS from Settings › Global settings, then try "+
			"again", "the restore journal", err)
	}
	pending := s.PendingRestorePath()
	tmp := stagingFile(pending)
	clean := func() {
		for _, p := range stagingFiles(pending) {
			_ = os.Remove(p) // best-effort; a leftover is removed by the next restore (clean, below) and the start's sweep
		}
	}
	clean()
	staged := false
	defer func() {
		if !staged {
			clean()
		}
	}()
	src := filepath.Join(s.Dir(), b.FileName)
	if strings.HasSuffix(b.FileName, ".gz") {
		err = gunzipTo(src, tmp, 0)
	} else {
		err = copyTo(src, tmp)
	}
	var dmg *damagedFile
	switch {
	case errors.As(err, &dmg):
		return nil, s.markDamaged(ctx, b, err.Error())
	case errors.Is(err, fs.ErrNotExist):
		return nil, &NotUsableBackup{Why: restoreFileGone, Err: err}
	case err != nil:
		return nil, stageFailed("unpacking "+b.FileName, err)
	}
	form, err := s.checkStage(ctx, b, tmp)
	if err != nil {
		return nil, err
	}
	if _, err := scrubAnyForm(ctx, tmp); err != nil {
		return nil, err
	}
	if err := nameOldPictures(ctx, s.db, b, tmp, form, restoreStageFailed); err != nil {
		return nil, err
	}
	if err := s.giveStageTodays(ctx, tmp, form, adminHash); err != nil {
		return nil, err
	}
	out := &Staged{Backup: *b}
	if form != FormNew {
		out.OldForm = form
	}
	made, err := s.Make(ctx, backupBeforeRestore, "")
	var damaged *DatabaseDamaged
	switch {
	case errors.As(err, &damaged):
		// A damaged database can't be backed up (tenet 9): it is copied aside as it is, so the data being
		// replaced is never lost, and the restore goes on (owner 2026-11-28: "Restore anyway, say what was lost").
		copyName, _, cerr := keepDamagedCopy(ctx, s.db, live)
		if cerr != nil {
			return nil, &SafetyBackupFailed{Err: damagedCopyNotKept("", err, cerr)}
		}
		out.DamagedCopy = copyName
	case err != nil:
		return nil, &SafetyBackupFailed{Err: err}
	default:
		out.SafetyBackup = made.Backup.FileName
	}
	// Anything SQLite left at the staged name belongs to an earlier file: never paired with this one (3.6b
	// review S1; SQLite would roll the new file back with another file's pages when it is first opened).
	for _, suf := range []string{"-journal", "-wal", "-shm"} {
		if err := os.Remove(pending + suf); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, stageFailed("clearing what an earlier restore left beside the staged file", err)
		}
	}
	if err := os.Rename(tmp, pending); err != nil {
		return nil, stageFailed("putting the staged restore in place", err)
	}
	if err := restoreswap.SyncDir(s.dataDir); err != nil {
		slog.Warn("could not sync the data folder after staging a restore", "component", "backup", "error", err)
	}
	staged = true
	s.noteStagedBackup(ctx, b)
	slog.Info("restore staged; applied on the next start", "component", "backup", "name", b.FileName, "form", form)
	return out, nil
}

// onceRestoreStaged notes, in today's database, when the backup now staged was made (its done_at), so a restore
// that fails at the next start names that backup by its time (3.6b browser review S6). It is read only while a
// restore is staged; each staging replaces it and Cancel removes it.
const onceRestoreStaged = "restore-staged"

// noteStagedBackup notes b as the backup staged (onceRestoreStaged); a backup whose time isn't known clears it.
// One that can't be written only leaves the failed restore's words without the backup's time: logged.
func (s *BackupService) noteStagedBackup(ctx context.Context, b *Backup) {
	var err error
	if b.MadeAtUnknown || b.MadeAt == 0 {
		_, err = s.db.ExecContext(ctx, `DELETE FROM once_done WHERE name = ?`, onceRestoreStaged)
	} else {
		_, err = s.db.ExecContext(ctx, `INSERT INTO once_done (name, done_at) VALUES (?, ?)
  ON CONFLICT (name) DO UPDATE SET done_at = excluded.done_at`, onceRestoreStaged, b.MadeAt)
	}
	if err != nil {
		slog.Warn("couldn't note which backup is staged; a restore that fails names it without its time", "component", "backup",
			"name", b.FileName, "error", err)
	}
}

// StagedBackupMadeAt is when the backup staged in the database at livePath was made (ms), 0 when not known.
func StagedBackupMadeAt(ctx context.Context, livePath string) int64 {
	uri, err := sqlitefile.URI(livePath, "mode=ro")
	if err != nil {
		return 0
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return 0
	}
	defer func() { _ = db.Close() }() // only read
	at, _, err := DoneOnce(ctx, db, onceRestoreStaged)
	if err != nil {
		slog.Warn("couldn't read which backup was staged; the failed restore's words name it without its time", "component", "backup",
			"error", err)
		return 0
	}
	return at
}

// markDamaged marks b damaged (it can't be restored or downloaded) and answers the refusal.
func (s *BackupService) markDamaged(ctx context.Context, b *Backup, detail string) error {
	if err := MarkBackupDamaged(ctx, s.db, b.ID, s.now(), detail); err != nil {
		slog.Warn("couldn't mark a damaged backup in the list", "component", "backup", "name", b.FileName, "error", err)
	}
	return &DamagedBackup{FileName: b.FileName, Err: errors.New(detail)}
}

// checkStage checks the unpacked copy: sound (else the backup is marked damaged), a HOPS backup in a form this
// HOPS reads, not from a newer HOPS. It answers the form.
func (s *BackupService) checkStage(ctx context.Context, b *Backup, path string) (string, error) {
	db, err := openCopyReadOnly(path)
	if err != nil {
		return "", stageFailed("opening the unpacked backup", err)
	}
	problems, qerr := quickCheck(ctx, db)
	if cerr := db.Close(); cerr != nil && qerr == nil {
		qerr = cerr
	}
	if qerr == nil && len(problems) > 0 {
		return "", s.markDamaged(ctx, b, strings.Join(problems, "; "))
	}
	if qerr != nil && dbcheck.MeansDamage(qerr) {
		return "", s.markDamaged(ctx, b, qerr.Error())
	}
	if qerr != nil {
		// Couldn't check is not damaged (3.6b review S11): refused, never marked.
		return "", failure(restoreUnchecked, "checking the unpacked backup", qerr)
	}
	form, err := checkUploadedDatabase(ctx, path)
	var nu *NotUsableBackup
	var unchecked *BackupUnchecked
	switch {
	case errors.As(err, &nu) && strings.HasPrefix(nu.Why, "this backup is damaged"):
		return "", s.markDamaged(ctx, b, nu.Error())
	case errors.As(err, &unchecked):
		return "", failure(restoreUnchecked, "checking the unpacked backup", unchecked.Err)
	}
	return form, err
}

// giveStageTodays gives the staged copy what a restore never takes from the backup: the new admin password
// (stagePassword) and where HOPS listens now (stageListenAt), in one transaction. The password goes to the new form's
// admin row (today's admin name, "admin" when HOPS has none), or an older form's first user (the one its conversion
// keeps as the admin), a new "admin" user when it has none. Must-change is off: the admin chose this password in the Restore dialog.
// Today's admin row that can't be read (a damaged database, the very case a restore mends) is never a reason to
// refuse the restore: the restored admin is then named "admin" too (3.6b review S4). Sign-in asks only for the password.
func (s *BackupService) giveStageTodays(ctx context.Context, path, form, hash string) error {
	username := auth.FreshAdminName
	if form == FormNew {
		if a, err := ReadAdmin(ctx, s.db); err == nil {
			username = a.Username
		} else if !errors.Is(err, ErrNoAdmin) {
			slog.Warn("couldn't read the admin's name before a restore; the restored admin is named "+username,
				"component", "backup", "error", err)
		}
	}
	at, err := s.listensNow(ctx)
	if err != nil {
		return err
	}
	uri, err := sqlitefile.URI(path, "mode=rw")
	if err != nil {
		return stageFailed("naming the staged copy", err)
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return stageFailed("opening the staged copy", err)
	}
	defer func() { _ = db.Close() }() // the success path closes it and checks the error
	db.SetMaxOpenConns(1)
	err = inTxAs(ctx, db, restoreStageFailed, func(q querier) error {
		if err := stagePassword(ctx, q, form, username, hash); err != nil {
			return err
		}
		return stageListenAt(ctx, q, form, at)
	})
	if err != nil {
		return err
	}
	if err := db.Close(); err != nil {
		return stageFailed("finishing the staged copy", err)
	}
	return nil
}

// stagePassword gives the staged copy its new admin password (giveStageTodays).
func stagePassword(ctx context.Context, q querier, form, username, hash string) error {
	if form == FormNew {
		return SetAdmin(ctx, q, Admin{Username: username, PasswordHash: hash})
	}
	// The old form's admin is auth.TheAdmin (the first user): the one its conversion keeps.
	var id int64
	err := q.QueryRowContext(ctx, `SELECT id `+auth.TheAdmin).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		_, err := q.ExecContext(ctx, `INSERT INTO users (username, password_hash) VALUES (?, ?)`, username, hash)
		return wrapStage("adding the admin account", err)
	}
	if err != nil {
		return stageFailed("reading the backup's admin account", err)
	}
	_, err = q.ExecContext(ctx, `UPDATE users SET password_hash = ?, must_change_password = 0 WHERE id = ?`, hash, id)
	return wrapStage("setting the new admin password", err)
}

// listensNow is where HOPS listens now: what the running HOPS says (SetListensAt), else as saved in today's settings.
func (s *BackupService) listensNow(ctx context.Context) (ListenAt, error) {
	s.mu.Lock()
	at := s.listensAt
	s.mu.Unlock()
	if at != nil {
		return at(), nil
	}
	port, listen, err := SavedListen(ctx, s.db)
	if err != nil {
		return ListenAt{}, stageFailed("reading where HOPS listens", err)
	}
	return ListenAt{Port: port, Listen: listen}, nil
}

// stageListenAt gives the staged copy at, where HOPS listens now, in place of the backup's own port and Listen on. One
// at HOPS's default is stored as such: empty in the new form; in an older form's settings, which its conversion
// carries, the port as it is and no Listen on (3.1 and older had none).
func stageListenAt(ctx context.Context, q querier, form string, at ListenAt) error {
	for _, v := range []struct{ key, value string }{
		{settings.KeyServerPort, strconv.Itoa(at.Port)}, {settings.KeyServerListen, at.Listen},
	} {
		isDefault := v.value == settingDefault(v.key)
		if form != FormNew {
			var err error
			if isDefault && v.key == settings.KeyServerListen {
				_, err = q.ExecContext(ctx, `DELETE FROM app_settings WHERE key = ?`, v.key)
			} else {
				_, err = q.ExecContext(ctx, `INSERT INTO app_settings (key, value) VALUES (?, ?)
ON CONFLICT (key) DO UPDATE SET value = excluded.value`, v.key, v.value)
			}
			if err != nil {
				return stageFailed("keeping "+v.key, err)
			}
			continue
		}
		col, arg, err := checkedSetting(v.key, v.value)
		if err != nil {
			return stageFailed("keeping "+v.key, err)
		}
		if isDefault {
			arg = nil
		}
		if err := writeSetting(ctx, q, col, arg); err != nil {
			return stageFailed("keeping "+v.key, err)
		}
	}
	return nil
}

func wrapStage(step string, err error) error {
	if err == nil {
		return nil
	}
	return stageFailed(step, err)
}

// stageFailed is a restore that couldn't be got ready: its words name the disk, or HOPS's leave to write, only when
// that is the cause (plainerr.Cause, as makeFailed does).
func stageFailed(step string, err error) *Failure {
	f := failure(restoreStageFailed, step, err)
	if c := plainerr.Cause(err); c != "" {
		f.What = restoreStageLead + ": " + c + ". " + backupMakeAdviceFor(err) + ", then try again"
	}
	return f
}

// damagedCopyNotKept is a restore or a factory reset stopped (lead says which, "" when the page does) because the
// database is damaged (err) and keepDamagedCopy failed too (cerr).
func damagedCopyNotKept(lead string, err, cerr error) *Failure {
	return &Failure{What: lead + "HOPS's database is damaged, and a copy of it couldn't be kept aside either. Run Check " +
		"database on Settings › Database", Technical: "keeping a copy of the damaged database: " + cerr.Error(), Err: errors.Join(err, cerr)}
}

// keepDamagedCopy copies the damaged database at live (and its write-ahead log) as it is to
// hops.db.damaged-<UTC time> beside it, and answers that name. The files are copied while a read transaction is
// held on db: while a reader holds its snapshot SQLite never resets
// the log, so every page a checkpoint writes into the file meanwhile is still in the copied log, and the copy is
// whole (held). If the damage stops even that read, the copy is made without it: logged here, and said in the factory
// reset's notice of the copy. After a restore only the log has it: the notices then come from what the next start can
// read of this same database. It is never a backup HOPS restores; Settings › Backups lists it (DamagedCopies).
func keepDamagedCopy(ctx context.Context, db *sql.DB, live string) (name string, held bool, err error) {
	if conn, cerr := db.Conn(ctx); cerr == nil {
		defer func() { _ = conn.Close() }() // only read
		if tx, terr := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true}); terr == nil {
			defer func() { _ = tx.Rollback() }() // only read
			var n int
			held = tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master`).Scan(&n) == nil
		}
	}
	base := live + backupname.DamagedCopyPrefix + hopstime.FileStamp(time.UnixMilli(hopstime.NowMillis()))
	dst := base
	for n := 2; ; n++ {
		if _, err := os.Lstat(dst); errors.Is(err, fs.ErrNotExist) {
			break
		} else if err != nil {
			return "", false, fmt.Errorf("looking for a free name for the copy: %w", err)
		}
		dst = fmt.Sprintf("%s-%d", base, n)
	}
	if err := copyTo(live, dst); err != nil {
		_ = os.Remove(dst) // a part-made copy is never kept
		return "", false, err
	}
	if _, err := os.Lstat(live + "-wal"); err == nil {
		if err := copyTo(live+"-wal", dst+"-wal"); err != nil {
			_ = os.Remove(dst + "-wal") // a part-made copy is never kept
			_ = os.Remove(dst)
			return "", false, err
		}
	}
	slog.Warn("kept a copy of the damaged database aside instead of a safety backup", "component", "backup", "file", dst, "whole", held)
	return filepath.Base(dst), held, nil
}

// restoreFileGone is a restore's words when the backup's file is gone from the backups folder.
const restoreFileGone = "this backup's file isn't in HOPS's backups folder any more. If you moved it, put it back there " +
	"and try again; if it is gone for good, " + dbcheck.DeleteButton + " on its row takes it off the list"
