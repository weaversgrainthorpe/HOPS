// Package restoreswap is the restore's swap at start (moved as it was from the old database
// package): before the database is opened, a restore staged beside it is put in place under a journal, and a swap a
// crash or a failure interrupted is undone or finished with certainty, or HOPS refuses to start
// (*safemode.UnsafeStartError) and nothing is deleted. It is a leaf below the store and the start, which both use it.
package restoreswap

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
)

const (
	// PendingRestoreSuffix is appended to the DB path for a restore staged
	// to be applied on the next start.
	PendingRestoreSuffix = ".restore-pending"
	// FailedRestoreSuffix is where a stage that could not be applied is set
	// aside (so it is not retried on every start), for the admin to inspect.
	FailedRestoreSuffix = ".restore-failed"
	// preApplySuffix: the current database (and its -wal/-shm) is moved
	// aside to this while a staged restore is put in place.
	preApplySuffix = ".pre-apply"
)

// ErrRestoreNeedsPassword: a restore was asked for without a new admin
// password (Task 187): nothing is restored.
var ErrRestoreNeedsPassword = errors.New("a restore needs a new admin password")

// PendingRestorePath is where a restore is staged until the next start.
func PendingRestorePath(dbPath string) string { return dbPath + PendingRestoreSuffix }

// renameFile is os.Rename; tests inject failures.
var renameFile = os.Rename

// crashAfter, when set (tests), makes RecoverAndApplyRestoreWith stop dead after
// the named step, as a power cut would, so the next start's recovery is tested.
var crashAfter func(step string) bool

// SetRestoreCrashAfter sets crashAfter for another package's tests (the store's restore tests stop a start in the
// middle of its swap); a test seam that does nothing unless a test sets it (tenet 2). nil: no stop.
func SetRestoreCrashAfter(f func(step string) bool) { crashAfter = f }

// ErrSimulatedCrash is what a stop set by SetRestoreCrashAfter returns (tests only).
var ErrSimulatedCrash = errors.New("simulated crash")

func crashed(step string) bool { return crashAfter != nil && crashAfter(step) }

// dbFileSuffixes are the database file and its WAL-mode companions, in the
// order they are moved aside.
var dbFileSuffixes = []string{"", "-wal", "-shm"}

// restoreJournalSuffix names the journal an apply writes before it moves
// anything, so an interrupted apply can be resolved with certainty.
const restoreJournalSuffix = ".restore-journal"

// RestoreJournalPath is the journal a restore's apply writes beside the database at dbPath (gone once the restore
// is finished and tidied up).
func RestoreJournalPath(dbPath string) string { return dbPath + restoreJournalSuffix }

// RestoreJournalTempPath is where the journal is written before it is renamed over the journal in one step
// (writeJournal): a leftover was never the journal, so nothing reads it; the start's sweep removes it, after the
// recovery at start (the store's SweepBackupTemps).
func RestoreJournalTempPath(dbPath string) string { return RestoreJournalPath(dbPath) + ".tmp" }

type restoreJournal struct {
	StageSHA256 string `json:"stageSha256"` // the staged file: proves hops.db IS the restored file
	State       string `json:"state"`       // stateMoving until the stage is in place, then StateApplied, or StateUndone
}

// What a restore's journal says.
const (
	stateMoving = "moving" // the swap has begun: a start that finds it undoes it, or finishes it once the stage is in place
	// StateApplied: the restored file is in place; only tidying up is left.
	StateApplied = "applied"
	// StateUndone: the restore was undone and told, and its staged file couldn't be set aside. Each start tries that
	// again; the file is never put in place.
	StateUndone = "undone"
)

// JournalSays: the restore's journal beside the database at dbPath says state. One that isn't there or can't be read
// says nothing (RecoverAndApplyRestoreWith refuses to start on one it can't read).
func JournalSays(dbPath, state string) bool {
	raw, err := os.ReadFile(RestoreJournalPath(dbPath)) // #nosec G304 -- path is built from a validated name under the data dir or a server-chosen temp/backup path, never raw user input
	var j restoreJournal
	return err == nil && json.Unmarshal(raw, &j) == nil && j.State == state
}

// couldntPutBack is what a refusal says when the files moved aside couldn't be moved back.
const couldntPutBack = "HOPS couldn't put back the data you had before the restore"

// unsafeStart is the refusal to start after an interrupted or half-failed restore: the can't-start page
// (safemode.UnsafeStartError) names exactly the files present and the steps for them. what is in plain words; err (nil
// for none) is why, told on the page as plainerr.ReasonAtStart says it and in full in Msg, which is for HOPS's log (R4).
// first are steps to try before those that stop HOPS and go by hand.
func unsafeStart(dbPath, what string, err error, first ...string) error {
	exists := func(f string) bool { _, err := os.Lstat(f); return err == nil }
	var present []string
	for _, f := range []string{dbPath, PendingRestorePath(dbPath), dbPath + restoreJournalSuffix} {
		if exists(f) {
			present = append(present, f)
		}
	}
	var asides []string
	for _, suf := range dbFileSuffixes {
		if exists(dbPath + preApplySuffix + suf) {
			present = append(present, dbPath+preApplySuffix+suf)
			asides = append(asides, suf)
		}
	}
	// Steps for exactly the files present, after stopping HOPS (the page adds no "stop" of its own; review R26-8), each
	// starting with a capital as every can't-start page's steps do (review R27-6).
	steps := append(first, "Stop HOPS")
	if len(asides) > 0 {
		for _, suf := range asides {
			if exists(dbPath + suf) {
				steps = append(steps, fmt.Sprintf("Move %s out of the way (e.g. rename it to %s.unknown)", dbPath+suf, dbPath+suf))
			}
		}
		for _, suf := range asides {
			steps = append(steps, fmt.Sprintf("Rename %s to %s (this is the data you had before the restore)", dbPath+preApplySuffix+suf, dbPath+suf))
		}
	} else if exists(dbPath) {
		steps = append(steps, fmt.Sprintf("Check that %s is the data you want HOPS to use (keep a copy of it first)", dbPath))
	}
	if exists(PendingRestorePath(dbPath)) {
		steps = append(steps, fmt.Sprintf("Rename %s to %s to keep it (you can restore again later)", PendingRestorePath(dbPath), dbPath+FailedRestoreSuffix))
	}
	if exists(dbPath + restoreJournalSuffix) {
		steps = append(steps, fmt.Sprintf("Delete %s", dbPath+restoreJournalSuffix))
	}
	steps = append(steps, "Start HOPS again")
	for n := range steps {
		steps[n] = fmt.Sprintf("%d. %s", n+1, steps[n])
	}
	logged, shown := what, what
	if err != nil {
		logged, shown = what+" ("+err.Error()+")", what+": "+plainerr.ReasonAtStart(err)
	}
	return &safemode.UnsafeStartError{
		Msg: fmt.Sprintf("HOPS will not start: a restore was interrupted and %s. Nothing was deleted. Files present: %s. "+
			"To recover: %s.", logged, strings.Join(present, ", "), strings.Join(steps, "; ")),
		Files: present,
		Steps: steps,
		What:  shown,
	}
}

// Outcome is what RecoverAndApplyRestoreWith did.
type Outcome int

const (
	OutcomeNone             Outcome = iota // nothing staged, nothing to recover
	OutcomeApplied                         // the staged restore was applied
	OutcomeRecoveredApplied                // an interrupted apply had put the restore in place; it was completed
	OutcomeUndone                          // an interrupted apply was undone: the data is as before the restore
)

// RestoreResult reports RecoverAndApplyRestoreWith's outcome. Detail adds what
// the admin must know about it (e.g. the stage couldn't be set aside);
// JournalLeft is why the restore's journal is still there: it, or a file it is kept for, couldn't be removed.
type RestoreResult struct {
	Outcome     Outcome
	Detail      string
	JournalLeft string
}

// RecoverAndApplyRestoreWith runs before the database is opened. It first resolves an apply that was interrupted
// (journal present), then applies a staged restore:
//
//  1. write the journal (the stage's SHA-256, state "moving");
//  2. move hops.db, -wal and -shm aside to hops.db.pre-apply*;
//  3. rename the stage to hops.db;
//  4. mark the journal "applied";
//  5. delete the aside files, then the journal.
//
// The aside files are deleted only once the restored file is provably in place (journal "applied", or the stage
// gone and hops.db's hash equal to the stage's). On a failure the aside files are moved back and the stage is kept
// as .restore-failed (an ordinary error: HOPS runs on its data); a stage that can't be kept so stays with the journal,
// which then says "undone", and no later start applies it. If moving back fails, or the state is ambiguous, a
// *safemode.UnsafeStartError is returned: the caller must exit without opening the database.
//
// prepare is the check of the staged file: it runs on the staged file before the journal is written (the new storage converts an older backup there and
// carries today's facts into it, phase 3.6b), and a failure sets the staged file aside, with everything SQLite
// keeps beside it, and HOPS runs on its data.
func RecoverAndApplyRestoreWith(dbPath string, prepare func(pending string) error) (RestoreResult, error) {
	if r, done, err := recoverInterrupted(dbPath); done || err != nil {
		return r, err
	}
	pending := PendingRestorePath(dbPath)
	if _, err := os.Lstat(pending); err != nil {
		if os.IsNotExist(err) {
			return RestoreResult{}, nil
		}
		return RestoreResult{}, fmt.Errorf("cannot read the staged restore: %w", err)
	}
	setAside := func(err error) *StagedNotUsable {
		if rerr := MoveWithCompanions(pending, dbPath+FailedRestoreSuffix); rerr != nil {
			return &StagedNotUsable{Err: err, SetAsideErr: rerr}
		}
		return &StagedNotUsable{Err: err, KeptAs: filepath.Base(dbPath + FailedRestoreSuffix)}
	}
	if err := prepare(pending); err != nil {
		return RestoreResult{}, setAside(err)
	}
	// Made ready, the staged file stands alone: a journal or write-ahead log still beside it holds changes that
	// belong to it, and the swap moves only the file, so it is never put in place apart from them (3.6b review
	// S1: the orphan would sit at the name the next restore is staged under). The file is set aside with them.
	for _, suf := range []string{"-journal", "-wal"} {
		if _, err := os.Lstat(pending + suf); err == nil {
			return RestoreResult{}, setAside(fmt.Errorf("the staged restore still had its %s beside it after it was made ready", strings.TrimPrefix(suf, "-")))
		} else if !os.IsNotExist(err) {
			return RestoreResult{}, setAside(fmt.Errorf("cannot check beside the staged restore: %w", err))
		}
	}
	if err := os.Remove(pending + "-shm"); err != nil && !os.IsNotExist(err) {
		return RestoreResult{}, setAside(fmt.Errorf("cannot remove the staged restore's shared-memory file: %w", err))
	}
	sum, err := FileSHA256(pending)
	if err != nil {
		return RestoreResult{}, setAside(fmt.Errorf("cannot read the staged restore: %w", err))
	}
	if err := writeJournal(dbPath, restoreJournal{StageSHA256: sum, State: stateMoving}); err != nil {
		os.Remove(dbPath + restoreJournalSuffix) // #nosec G104 -- best-effort cleanup on an error path; the primary error is returned (logged); a leftover temporary file (RestoreJournalTempPath) is removed by the start's sweep
		return RestoreResult{}, setAside(fmt.Errorf("cannot start the restore: %w", err))
	}
	if crashed("journal") {
		return RestoreResult{}, ErrSimulatedCrash
	}

	// undo moves the aside files back. Any failure is unsafe: the stage and
	// journal stay, so the next start resolves it (or a person does). The stage is set aside before the journal goes: a
	// stage with no journal is a restore that waits, and the next start would put it in place over everything saved since.
	undo := func(cause error) (RestoreResult, error) {
		if err := moveAsideBack(dbPath); err != nil {
			return RestoreResult{}, unsafeStart(dbPath, couldntPutBack, fmt.Errorf("%w; then moving the current database back: %w", cause, err))
		}
		failed := setAside(cause)
		if failed.SetAsideErr != nil {
			noteUndone(dbPath, sum)
			return RestoreResult{JournalLeft: failed.SetAsideErr.Error()}, failed
		}
		return RestoreResult{JournalLeft: tryRemoveJournal(dbPath)}, failed
	}
	for _, suf := range dbFileSuffixes {
		if err := renameFile(dbPath+suf, dbPath+preApplySuffix+suf); err != nil && !os.IsNotExist(err) {
			return undo(fmt.Errorf("cannot move the current database aside: %w", err))
		}
		if err := SyncDir(filepath.Dir(dbPath)); err != nil {
			slog.Warn("could not sync the data directory", "component", "backup", "error", err)
		}
		if crashed("aside" + suf) {
			return RestoreResult{}, ErrSimulatedCrash
		}
	}
	if err := syncFile(pending); err != nil {
		return undo(fmt.Errorf("cannot flush the staged restore to disk: %w", err))
	}
	if err := renameFile(pending, dbPath); err != nil {
		return undo(fmt.Errorf("cannot put the restored database in place: %w", err))
	}
	if err := SyncDir(filepath.Dir(dbPath)); err != nil {
		slog.Warn("could not sync the data directory", "component", "backup", "error", err)
	}
	if crashed("rename-in") {
		return RestoreResult{}, ErrSimulatedCrash
	}
	left, err := finishApplied(dbPath, sum)
	if err != nil {
		return RestoreResult{}, err
	}
	return RestoreResult{Outcome: OutcomeApplied, JournalLeft: left}, nil
}

// finishApplied marks the journal applied, then tidies up (tidyApplied). If the journal can't be marked, HOPS must not
// start: opening the restored DB would change it, and the next start could no longer prove it is the restored file,
// leaving the originals unresolvable.
func finishApplied(dbPath, sum string) (string, error) {
	if err := writeJournal(dbPath, restoreJournal{StageSHA256: sum, State: StateApplied}); err != nil {
		return "", unsafeStart(dbPath, "the restored data is in place, but HOPS couldn't note that the restore is finished", err,
			"Restart HOPS the way you installed it: it tries to finish the restore. If this page comes back, go on with the steps below")
	}
	if crashed("mark-applied") {
		return "", ErrSimulatedCrash
	}
	return tidyApplied(dbPath)
}

// tidyApplied removes the aside files, then the journal, of a restore whose journal says "applied"; left is why one of
// them is still there.
func tidyApplied(dbPath string) (left string, err error) {
	for _, suf := range dbFileSuffixes {
		if err := removeFile(dbPath + preApplySuffix + suf); err != nil && !os.IsNotExist(err) {
			// Journal stays "applied": the next start removes them.
			slog.Warn("could not remove the replaced database file; retried at the next start", "component", "backup", "file", dbPath+preApplySuffix+suf, "error", err)
			return err.Error(), nil
		}
	}
	if crashed("cleanup") {
		return "", ErrSimulatedCrash
	}
	return tryRemoveJournal(dbPath), nil
}

// sqliteCompanions are the files SQLite keeps beside a database file: its rollback journal (a hot one holds
// what an interrupted transaction must undo), its WAL and the WAL's index. They move with the file, never apart
// (the 1.6 review: a staged restore moved apart from its -journal would keep a half-written transaction).
var sqliteCompanions = []string{"-journal", "-wal", "-shm"}

// MoveWithCompanions renames the database file from to to, with each SQLite file beside it (the companions
// first, so the file never stands at its new name without them). A companion that isn't there is fine; one
// already at the new name that the file doesn't have (an older file's, set aside there before) is removed, so the
// file never pairs with another file's journal (3.6b review S1).
func MoveWithCompanions(from, to string) error {
	for _, suf := range sqliteCompanions {
		err := renameFile(from+suf, to+suf)
		if os.IsNotExist(err) {
			err = os.Remove(to + suf)
		}
		if err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return renameFile(from, to)
}

// StagedNotUsable: the staged restore couldn't be made ready (its check, or the new storage's conversion or
// carry, failed), so nothing was swapped and HOPS runs on its data. KeptAs is the name the staged file was set
// aside as ("" when even that failed: SetAsideErr says why).
type StagedNotUsable struct {
	Err         error
	KeptAs      string
	SetAsideErr error
}

func (e *StagedNotUsable) Error() string {
	if e.SetAsideErr != nil {
		return fmt.Sprintf("the staged restore is not usable: %v (and the staged file could not be set aside: %v)", e.Err, e.SetAsideErr)
	}
	return fmt.Sprintf("the staged restore is not usable: %v; the staged file was kept as %s", e.Err, e.KeptAs)
}
func (e *StagedNotUsable) Unwrap() error { return e.Err }

// noteUndone marks the journal "undone", kept while the undone restore's staged file (its SHA-256: sum) can't be set
// aside. One that can't be marked still says "moving", so the next start undoes the restore again, which moves nothing,
// and says so again.
func noteUndone(dbPath, sum string) {
	if err := writeJournal(dbPath, restoreJournal{StageSHA256: sum, State: StateUndone}); err != nil {
		slog.Warn("could not note that the restore was undone; the next start undoes it again", "component", "backup", "error", err)
	}
}

// removeJournal deletes the restore journal (fine if absent).
func removeJournal(dbPath string) error {
	if err := removeFile(dbPath + restoreJournalSuffix); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// tryRemoveJournal deletes the restore journal; one that stays is logged, and why is returned for the admin
// (RestoreResult.JournalLeft).
func tryRemoveJournal(dbPath string) string {
	if err := removeJournal(dbPath); err != nil {
		slog.Warn("could not remove the restore journal; retried at the next start", "component", "backup", "error", err)
		return err.Error()
	}
	return ""
}

// removeFile is os.Remove; tests inject failures.
var removeFile = os.Remove

// lstatFile is os.Lstat, a test seam (nil-free: tests swap it for a failing one) so the "can't look"
// errors, as opposed to "isn't there", can be proven to reach the caller.
var lstatFile = os.Lstat

// ClearLeftoverJournal removes a journal left by a completed restore (state
// "applied", nothing moved aside, nothing staged). Staging a restore calls it
// before staging; a journal it can't remove refuses the new restore.
func ClearLeftoverJournal(dbPath string) error {
	raw, err := os.ReadFile(dbPath + restoreJournalSuffix) // #nosec G304 -- path is built from a validated name under the data dir or a server-chosen temp/backup path, never raw user input
	if os.IsNotExist(err) {
		return nil
	}
	var j restoreJournal
	if err != nil || json.Unmarshal(raw, &j) != nil || j.State != StateApplied {
		return fmt.Errorf("an earlier restore's journal (%s) is still there and isn't from a finished restore; restart HOPS (Settings › Global settings › Restart HOPS) to resolve it first", dbPath+restoreJournalSuffix)
	}
	for _, suf := range dbFileSuffixes {
		if _, err := os.Lstat(dbPath + preApplySuffix + suf); err == nil {
			return fmt.Errorf("an earlier restore isn't finished (%s exists); restart HOPS (Settings › Global settings › Restart HOPS) to resolve it first", dbPath+preApplySuffix+suf)
		}
	}
	if err := removeJournal(dbPath); err != nil {
		return fmt.Errorf("an earlier restore's journal couldn't be removed: %w", err)
	}
	return nil
}

// SyncDir writes a folder's list of files to disk, so a rename in it survives a power cut. It is the one way HOPS does
// that. Windows can't sync a folder (it answers "Access is denied"; its file systems record a rename in their own
// journal), so there it does nothing: until Task 5.B3 every restore failed on Windows for that. A file system that
// can't sync a folder (EINVAL, ENOTSUP) is let be too.
func SyncDir(dir string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	d, err := os.Open(filepath.Clean(dir))
	if err != nil {
		return err
	}
	if err := d.Sync(); err != nil && !errors.Is(err, syscall.EINVAL) && !errors.Is(err, syscall.ENOTSUP) {
		_ = d.Close() // already failing; the error returned says why
		return err
	}
	return d.Close()
}

// syncFile fsyncs a file's contents.
func syncFile(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0) // #nosec G304 -- path is built from a validated name under the data dir or a server-chosen temp/backup path, never raw user input
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

// moveAsideBack renames each hops.db.pre-apply* file back, refusing to
// overwrite anything at the target name.
func moveAsideBack(dbPath string) error {
	var errs []string
	for _, suf := range dbFileSuffixes {
		from := dbPath + preApplySuffix + suf
		if _, err := lstatFile(from); err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				errs = append(errs, fmt.Sprintf("can't check %s: %v", from, err))
			}
			continue
		}
		if _, err := os.Lstat(dbPath + suf); err == nil {
			errs = append(errs, fmt.Sprintf("%s already exists", dbPath+suf))
			continue
		}
		if err := renameFile(from, dbPath+suf); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

// recoverInterrupted resolves what an interrupted apply left. done is true
// when it decided the outcome (the caller stops there).
func recoverInterrupted(dbPath string) (RestoreResult, bool, error) {
	journalPath := dbPath + restoreJournalSuffix
	raw, jerr := os.ReadFile(journalPath) // #nosec G304 -- path is built from a validated name under the data dir or a server-chosen temp/backup path, never raw user input
	asides := false
	for _, suf := range dbFileSuffixes {
		if _, err := os.Lstat(dbPath + preApplySuffix + suf); err == nil {
			asides = true
		}
	}
	if jerr != nil {
		if !os.IsNotExist(jerr) {
			return RestoreResult{}, true, unsafeStart(dbPath, "HOPS couldn't read its own note of how far the restore got", jerr)
		}
		if asides {
			return RestoreResult{}, true, unsafeStart(dbPath, "files it moved aside are present without its journal", nil)
		}
		return RestoreResult{}, false, nil
	}
	var j restoreJournal
	if err := json.Unmarshal(raw, &j); err != nil || j.StageSHA256 == "" {
		return RestoreResult{}, true, unsafeStart(dbPath, "its journal is damaged", nil)
	}
	pending := PendingRestorePath(dbPath)
	_, stageErr := os.Lstat(pending)
	stageThere := stageErr == nil
	_, dbErr := os.Lstat(dbPath)
	dbThere := dbErr == nil

	if j.State == StateApplied {
		if stageThere {
			return RestoreResult{}, true, unsafeStart(dbPath, "the journal says it was applied but the staged file is still there", nil)
		}
		if !dbThere {
			return RestoreResult{}, true, unsafeStart(dbPath, "the journal says it was applied but there is no database", nil)
		}
		// The restored database was in place at an earlier start; only its tidying up was left (a file that couldn't
		// be removed then, say): no news. The journal says so already, so it isn't written again (a full disk must not
		// stop HOPS on sound data).
		left, err := tidyApplied(dbPath)
		return RestoreResult{JournalLeft: left}, true, err
	}

	if stageThere {
		// The rename-in never happened (it is atomic): hops.db, if present,
		// is the original — unless the original is ALSO aside (ambiguous).
		if _, err := os.Lstat(dbPath + preApplySuffix); err == nil && dbThere {
			return RestoreResult{}, true, unsafeStart(dbPath, "both the original database (moved aside) and another "+dbPath+" exist", nil)
		}
		if err := moveAsideBack(dbPath); err != nil {
			return RestoreResult{}, true, unsafeStart(dbPath, couldntPutBack, err)
		}
		if _, err := os.Lstat(dbPath); err != nil {
			return RestoreResult{}, true, unsafeStart(dbPath, "there is no database to go back to", nil)
		}
		res := RestoreResult{Outcome: OutcomeUndone}
		if j.State == StateUndone {
			res.Outcome = OutcomeNone // the start that undid it said so, and the data has moved on since: no news
		}
		// The staged file goes first and the journal last, as in RecoverAndApplyRestoreWith's undo.
		if err := MoveWithCompanions(pending, dbPath+FailedRestoreSuffix); err != nil {
			slog.Error("could not set the undone restore aside", "component", "backup", "error", err)
			if rerr := removeFile(pending); rerr != nil {
				slog.Error("could not remove the undone restore either; retried at the next start", "component", "backup", "file", pending, "error", rerr)
				res.JournalLeft = rerr.Error()
				if j.State != StateUndone {
					noteUndone(dbPath, j.StageSHA256)
				}
				return res, true, nil
			}
			slog.Warn("couldn't set the undone restore's unpacked copy aside, so HOPS deleted it; the backup it came from is untouched", "component", "backup", "file", pending)
			res.Detail = "The restore that was undone couldn't be put aside, so it was deleted"
		}
		res.JournalLeft = tryRemoveJournal(dbPath)
		if res.Outcome == OutcomeUndone {
			slog.Warn("undid an interrupted restore; running on the data from before it", "component", "backup")
		}
		return res, true, nil
	}

	// The stage is gone: the rename-in happened if hops.db is the staged file.
	if !dbThere {
		return RestoreResult{}, true, unsafeStart(dbPath, "neither the staged file nor a database is in place", nil)
	}
	sum, err := FileSHA256(dbPath)
	if err == nil && sum != j.StageSHA256 && !asides {
		// Nothing is moved aside, and the restored file never takes the database's place before the database is: an
		// earlier start undid the restore and only its journal was left. No news.
		return RestoreResult{JournalLeft: tryRemoveJournal(dbPath)}, true, nil
	}
	if err != nil || sum != j.StageSHA256 {
		return RestoreResult{}, true, unsafeStart(dbPath, "the database in place can't be proven to be the restored file", nil)
	}
	left, err := finishApplied(dbPath, j.StageSHA256)
	if err != nil {
		return RestoreResult{}, true, err
	}
	slog.Warn("completed a restore that was interrupted after the restored database was put in place", "component", "backup")
	return RestoreResult{Outcome: OutcomeRecoveredApplied, JournalLeft: left}, true, nil
}

func writeJournal(dbPath string, j restoreJournal) error {
	raw, _ := json.Marshal(j)
	tmp := RestoreJournalTempPath(dbPath)
	f, err := os.Create(tmp) // #nosec G304 -- path is built from a validated name under the data dir or a server-chosen temp/backup path, never raw user input
	if err != nil {
		return err
	}
	if _, err := f.Write(raw); err != nil {
		f.Close() // #nosec G104 -- Close on an error path or after a read-only/bounded read; the primary error is already surfaced and nothing was written
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close() // #nosec G104 -- Close on an error path or after a read-only/bounded read; the primary error is already surfaced and nothing was written
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, dbPath+restoreJournalSuffix); err != nil {
		return err
	}
	return SyncDir(filepath.Dir(dbPath))
}

// FileSHA256 is the SHA-256 of the file at path, in hex.
func FileSHA256(path string) (string, error) {
	f, err := os.Open(path) // #nosec G304 -- path is built from a validated name under the data dir or a server-chosen temp/backup path, never raw user input
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
