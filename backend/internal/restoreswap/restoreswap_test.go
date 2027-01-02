package restoreswap

import (
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
)

// The restore's swap at start, moved with its tests from the old database package (restore_recovery_test.go,
// backup_restore_safety_test.go, lstat_errors_test.go). An interrupted or half-failed restore never serves an empty
// database and never deletes the originals unless the restored file is provably in place. Every outcome is visible.
//
// The swap checks nothing in the staged file itself: the caller's prepare does (the store converts and carries;
// the old database package checked it). Here prepare accepts the staged file, which is a sound copy.

func acceptStaged(string) error { return nil }

func recoverAndApply(dbPath string) (RestoreResult, error) {
	return RecoverAndApplyRestoreWith(dbPath, acceptStaged)
}

func applyPending(dbPath string) (bool, error) {
	r, err := recoverAndApply(dbPath)
	return r.Outcome == OutcomeApplied || r.Outcome == OutcomeRecoveredApplied, err
}

// newDB is a database file opened as HOPS opens one (write-ahead log), with a config row, in its own folder.
func newDB(t *testing.T, value string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := sqlitefile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE config (id INTEGER PRIMARY KEY, data TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO config (id, data) VALUES (1, ?)`, `{"v":"`+value+`"}`); err != nil {
		t.Fatal(err)
	}
	return path
}

func openDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sqlitefile.Open(path)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// copyLiveDB copies an open database with its write-ahead log and index into dstDir as hops.db.
func copyLiveDB(t *testing.T, src, dstDir string) string {
	t.Helper()
	dst := filepath.Join(dstDir, "hops.db")
	for _, suf := range []string{"", "-wal", "-shm"} {
		in, err := os.Open(src + suf)
		if err != nil {
			if os.IsNotExist(err) && suf != "" {
				continue
			}
			t.Fatal(err)
		}
		out, err := os.Create(dst + suf)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(out, in)
		in.Close()
		out.Close()
	}
	return dst
}

// restoreFixture is a data dir with a current DB (with a value in its WAL)
// and a staged restore of another DB.
func restoreFixture(t *testing.T) (dbPath string) {
	t.Helper()
	src := newDB(t, "current")
	db := openDB(t, src)
	db.Exec(`PRAGMA wal_autocheckpoint=0`)
	if _, err := db.Exec(`INSERT OR REPLACE INTO config (id, data) VALUES (1, '{"v":"current-in-wal"}')`); err != nil {
		t.Fatal(err)
	}
	dbPath = copyLiveDB(t, src, t.TempDir())
	other := newDB(t, "restored")
	if err := copyFile(other, PendingRestorePath(dbPath)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { renameFile = os.Rename; removeFile = os.Remove; crashAfter = nil })
	return dbPath
}

// The rename-in fails and so does moving hops.db back: refuse to start, keep
// every original, never leave an empty DB path to be created.
func TestRestoreRenameAndMoveBackFailRefusesToStart(t *testing.T) {
	dbPath := restoreFixture(t)
	renameFile = func(from, to string) error {
		if from == PendingRestorePath(dbPath) || from == dbPath+preApplySuffix {
			return errors.New("injected")
		}
		return os.Rename(from, to)
	}
	_, err := recoverAndApply(dbPath)
	wantUnsafe(t, err, dbPath+preApplySuffix)
	if _, err := os.Stat(dbPath + preApplySuffix); err != nil {
		t.Fatal("the original database was not kept")
	}
	// The next start (renames work again) undoes it and the data is intact.
	renameFile = os.Rename
	res, err := recoverAndApply(dbPath)
	if err != nil {
		t.Fatalf("recovery: %v", err)
	}
	if res.Outcome != OutcomeUndone {
		t.Fatalf("outcome %v, want undone", res.Outcome)
	}
	if v := configValue(t, dbPath); !strings.Contains(v, "current-in-wal") {
		t.Fatalf("current data lost: %q", v)
	}
	if len(asideFiles(dbPath)) != 0 {
		t.Fatalf("aside files left: %v", asideFiles(dbPath))
	}
}

// Only moving the WAL back fails: refuse to start, never delete it.
func TestRestoreWALMoveBackFailRefusesToStart(t *testing.T) {
	dbPath := restoreFixture(t)
	renameFile = func(from, to string) error {
		if from == PendingRestorePath(dbPath) || from == dbPath+preApplySuffix+"-wal" {
			return errors.New("injected")
		}
		return os.Rename(from, to)
	}
	_, err := recoverAndApply(dbPath)
	wantUnsafe(t, err, preApplySuffix+"-wal")
	if _, err := os.Stat(dbPath + preApplySuffix + "-wal"); err != nil {
		t.Fatal("the WAL was not kept")
	}
	renameFile = os.Rename
	if _, err := recoverAndApply(dbPath); err != nil {
		t.Fatalf("recovery: %v", err)
	}
	if v := configValue(t, dbPath); !strings.Contains(v, "current-in-wal") {
		t.Fatalf("uncheckpointed WAL write lost: %q", v)
	}
}

// A crash after each step: the next start either undoes (data as before) or
// completes (restored data), never deletes originals wrongly, never fails.
func TestRestoreCrashAfterEachStep(t *testing.T) {
	steps := []struct {
		step string
		want Outcome
		val  string
	}{
		{"journal", OutcomeUndone, "current-in-wal"},
		{"aside", OutcomeUndone, "current-in-wal"},
		{"aside-wal", OutcomeUndone, "current-in-wal"},
		{"aside-shm", OutcomeUndone, "current-in-wal"},
		{"rename-in", OutcomeRecoveredApplied, "restored"},
		{"mark-applied", OutcomeNone, "restored"}, // the restored data was in place: only its tidying up was left (A20-7)
		{"cleanup", OutcomeNone, "restored"},      // only the journal was left: the restore had finished
	}
	for _, tc := range steps {
		t.Run(tc.step, func(t *testing.T) {
			dbPath := restoreFixture(t)
			crashAfter = func(step string) bool { return step == tc.step }
			if _, err := recoverAndApply(dbPath); !errors.Is(err, ErrSimulatedCrash) {
				t.Fatalf("no crash at %s: %v", tc.step, err)
			}
			crashAfter = nil
			res, err := recoverAndApply(dbPath)
			if err != nil {
				t.Fatalf("restart after a crash at %s: %v", tc.step, err)
			}
			if res.Outcome != tc.want {
				t.Fatalf("outcome %v, want %v", res.Outcome, tc.want)
			}
			if v := configValue(t, dbPath); !strings.Contains(v, tc.val) {
				t.Fatalf("data %q, want %q", v, tc.val)
			}
			if len(asideFiles(dbPath)) != 0 {
				t.Fatalf("aside files left: %v", asideFiles(dbPath))
			}
			if _, err := os.Stat(dbPath + restoreJournalSuffix); !os.IsNotExist(err) {
				t.Fatal("journal left behind")
			}
			if tc.want == OutcomeUndone {
				if _, err := os.Stat(PendingRestorePath(dbPath)); !os.IsNotExist(err) {
					t.Fatal("an undone restore is still pending (it would be retried silently)")
				}
				if _, err := os.Stat(dbPath + FailedRestoreSuffix); err != nil {
					t.Fatal("the undone stage was not kept as .restore-failed")
				}
			}
		})
	}
}

// Ambiguous states refuse to start and delete nothing.
func TestRestoreAmbiguousStatesRefuse(t *testing.T) {
	t.Run("aside files without a journal", func(t *testing.T) {
		dbPath := restoreFixture(t)
		os.Rename(dbPath+"-wal", dbPath+preApplySuffix+"-wal")
		_, err := recoverAndApply(dbPath)
		wantUnsafe(t, err, preApplySuffix+"-wal")
		if _, err := os.Stat(dbPath + preApplySuffix + "-wal"); err != nil {
			t.Fatal("deleted")
		}
	})
	t.Run("stage pending, original aside AND a database in place", func(t *testing.T) {
		dbPath := restoreFixture(t)
		crashAfter = func(step string) bool { return step == "aside" }
		recoverAndApply(dbPath)
		crashAfter = nil
		os.WriteFile(dbPath, []byte("someone made a new file"), 0o644) // e.g. an old build created an empty DB
		_, err := recoverAndApply(dbPath)
		wantUnsafe(t, err, dbPath+preApplySuffix)
		if _, err := os.Stat(dbPath + preApplySuffix); err != nil {
			t.Fatal("original deleted")
		}
	})
	t.Run("stage gone but the database is not the restored file", func(t *testing.T) {
		dbPath := restoreFixture(t)
		crashAfter = func(step string) bool { return step == "rename-in" }
		recoverAndApply(dbPath)
		crashAfter = nil
		os.WriteFile(dbPath, []byte("changed"), 0o644)
		_, err := recoverAndApply(dbPath)
		wantUnsafe(t, err, dbPath+preApplySuffix)
		if len(asideFiles(dbPath)) == 0 {
			t.Fatal("originals deleted while the restored file is unproven")
		}
	})
	t.Run("no database and no stage", func(t *testing.T) {
		dbPath := restoreFixture(t)
		crashAfter = func(step string) bool { return step == "aside" }
		recoverAndApply(dbPath)
		crashAfter = nil
		os.Remove(PendingRestorePath(dbPath))
		_, err := recoverAndApply(dbPath)
		wantUnsafe(t, err, "")
	})
}

// A clean failure (moves back fine) is an ordinary, recorded error; startup continues.
func TestRestoreCleanFailureIsNotFatal(t *testing.T) {
	dbPath := restoreFixture(t)
	renameFile = func(from, to string) error {
		if from == PendingRestorePath(dbPath) {
			return errors.New("injected")
		}
		return os.Rename(from, to)
	}
	_, err := recoverAndApply(dbPath)
	var u *safemode.UnsafeStartError
	if err == nil || errors.As(err, &u) {
		t.Fatalf("want an ordinary error, got %v", err)
	}
	if v := configValue(t, dbPath); !strings.Contains(v, "current-in-wal") {
		t.Fatalf("data lost: %q", v)
	}
}

// The refuse-to-start steps are tailored to the files present.
func TestUnsafeStartStepsTailored(t *testing.T) {
	dbPath := restoreFixture(t)
	renameFile = func(from, to string) error {
		if from == PendingRestorePath(dbPath) || from == dbPath+preApplySuffix+"-wal" {
			return errors.New("injected")
		}
		return os.Rename(from, to)
	}
	_, err := recoverAndApply(dbPath)
	var u *safemode.UnsafeStartError
	if !errors.As(err, &u) {
		t.Fatal(err)
	}
	steps := strings.Join(u.Steps, "\n")
	for _, want := range []string{
		"Rename " + dbPath + preApplySuffix + "-wal to " + dbPath + "-wal",
		"Rename " + PendingRestorePath(dbPath) + " to " + dbPath + FailedRestoreSuffix,
		"Delete " + dbPath + restoreJournalSuffix,
		"Start HOPS again",
	} {
		if !strings.Contains(steps, want) {
			t.Errorf("missing step %q in:\n%s", want, steps)
		}
	}
	// hops.db was moved back, so it is not a step to rename it; and .pre-apply (main) isn't present.
	if strings.Contains(steps, "Rename "+dbPath+preApplySuffix+" to") {
		t.Errorf("step for a file that isn't there:\n%s", steps)
	}
	if !strings.Contains(u.Msg, "Nothing was deleted") {
		t.Error("message doesn't say nothing was deleted")
	}
	// Review R26-8: the steps say when to stop HOPS (the page adds no "Stop HOPS, then:" of its own): first, and once.
	if !strings.HasPrefix(u.Steps[0], "1. Stop HOPS") || strings.Count(strings.ToLower(steps), "stop") != 1 {
		t.Errorf("stopping HOPS isn't the first step, once:\n%s", steps)
	}
	// Review R27-6 (tenet 12, one look): each step starts with a capital, as every other can't-start page's steps do.
	for _, s := range u.Steps {
		if _, rest, _ := strings.Cut(s, ". "); rest == "" || rest[0] < 'A' || rest[0] > 'Z' {
			t.Errorf("a step that doesn't start with a capital: %q", s)
		}
	}
}

// A journal that isn't from a finished restore refuses the new restore, and says where to restart
// HOPS (shown on Settings › Backups, where the server still answers).
func TestClearLeftoverJournalSaysHowToRestart(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "hops.db")
	if err := os.WriteFile(dbPath+restoreJournalSuffix, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := ClearLeftoverJournal(dbPath)
	if err == nil || !strings.Contains(err.Error(), "restart HOPS (Settings › Global settings › Restart HOPS) to resolve it first") {
		t.Fatalf("err = %v", err)
	}
}

// Phase 3.6b: a staged file the prepare step refuses is set aside WITH its -journal (a power cut's hot journal
// belongs to the file it was written for: moved apart, the half-written change could never be rolled back), and
// the error says where it was kept.
func TestAStagedFileSetAsideTakesItsJournalWithIt(t *testing.T) {
	dbPath := restoreFixture(t)
	pending := PendingRestorePath(dbPath)
	if err := os.WriteFile(pending+"-journal", []byte("a hot journal"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := RecoverAndApplyRestoreWith(dbPath, func(string) error { return errors.New("not usable") })
	var nu *StagedNotUsable
	if !errors.As(err, &nu) || nu.KeptAs != filepath.Base(dbPath+FailedRestoreSuffix) || nu.SetAsideErr != nil {
		t.Fatalf("want the staged file set aside, got %v", err)
	}
	for _, p := range []string{pending, pending + "-journal"} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s is still there", p)
		}
	}
	if b, err := os.ReadFile(dbPath + FailedRestoreSuffix + "-journal"); err != nil || string(b) != "a hot journal" {
		t.Fatalf("the journal didn't move with its file: %q, %v", b, err)
	}
	if v := configValue(t, dbPath); !strings.Contains(v, "current-in-wal") {
		t.Fatalf("data lost: %q", v)
	}
}

// The 1.6 review's rule holds for the swap too (3.6b review S1): a staged file that still has a journal or
// write-ahead log beside it after it was made ready is never put in place apart from it. It is set aside with
// them, nothing is left at the staged name for a later restore to pick up, and HOPS runs on its data.
func TestASwapNeverLeavesTheStagedFilesJournalBehind(t *testing.T) {
	for _, suf := range []string{"-journal", "-wal"} {
		t.Run(suf, func(t *testing.T) {
			dbPath := restoreFixture(t)
			pending := PendingRestorePath(dbPath)
			if err := os.WriteFile(pending+suf, []byte("left beside it"), 0o600); err != nil {
				t.Fatal(err)
			}
			r, err := RecoverAndApplyRestoreWith(dbPath, func(string) error { return nil })
			var nu *StagedNotUsable
			if !errors.As(err, &nu) || r.Outcome != OutcomeNone {
				t.Fatalf("want the swap refused and the staged file set aside, got %v (outcome %v)", err, r.Outcome)
			}
			for _, p := range []string{pending, pending + suf} {
				if _, err := os.Stat(p); !os.IsNotExist(err) {
					t.Fatalf("%s is still there (an orphan a later restore would pick up)", p)
				}
			}
			if b, err := os.ReadFile(dbPath + FailedRestoreSuffix + suf); err != nil || string(b) != "left beside it" {
				t.Fatalf("the companion didn't move with its file: %q, %v", b, err)
			}
			if v := configValue(t, dbPath); !strings.Contains(v, "current-in-wal") {
				t.Fatalf("data lost: %q", v)
			}
		})
	}
}

// A file set aside never pairs with an older failure's companion at the new name (3.6b review S1).
func TestMoveWithCompanionsDropsAStaleCompanionAtTheTarget(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if err := os.WriteFile(from, []byte("file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to+"-journal", []byte("an older failure's journal"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := MoveWithCompanions(from, to); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(to + "-journal"); !os.IsNotExist(err) {
		t.Fatalf("the stale journal is still beside the moved file: %v", err)
	}
	if b, err := os.ReadFile(to); err != nil || string(b) != "file" {
		t.Fatalf("the file didn't move: %q, %v", b, err)
	}
}

func configValue(t *testing.T, dbPath string) string {
	t.Helper()
	var v string
	db := openDB(t, dbPath)
	if err := db.QueryRow(`SELECT data FROM config WHERE id = 1`).Scan(&v); err != nil {
		t.Fatalf("read config: %v", err)
	}
	db.Close()
	return v
}

func asideFiles(dbPath string) []string {
	m, _ := filepath.Glob(dbPath + preApplySuffix + "*")
	return m
}

func wantUnsafe(t *testing.T, err error, mention string) {
	t.Helper()
	var u *safemode.UnsafeStartError
	if !errors.As(err, &u) {
		t.Fatalf("want an UnsafeStartError (refuse to start), got %v", err)
	}
	if mention != "" && !strings.Contains(err.Error(), mention) {
		t.Fatalf("error does not name %q: %v", mention, err)
	}
}

// I1: a failed apply puts back the original database, including its WAL.
func TestApplyFailureKeepsOriginalIncludingWAL(t *testing.T) {
	srcPath := newDB(t, "current")
	db := openDB(t, srcPath)
	if _, err := db.Exec(`PRAGMA wal_autocheckpoint=0`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT OR REPLACE INTO config (id, data) VALUES (1, '{"v":"in-wal"}')`); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(srcPath + "-wal"); err != nil || st.Size() == 0 {
		t.Fatalf("no WAL to protect: %v", err)
	}
	dir := t.TempDir()
	dbPath := copyLiveDB(t, srcPath, dir)
	// Stage a valid restore (another HOPS DB).
	other := newDB(t, "other")
	if err := copyFile(other, PendingRestorePath(dbPath)); err != nil {
		t.Fatal(err)
	}

	renameFile = func(from, to string) error {
		if from == PendingRestorePath(dbPath) {
			return errors.New("injected rename failure")
		}
		return os.Rename(from, to)
	}
	t.Cleanup(func() { renameFile = os.Rename })

	applied, err := applyPending(dbPath)
	if err == nil || applied {
		t.Fatalf("apply should fail: %v %v", applied, err)
	}
	for _, suf := range []string{"", "-wal"} {
		if _, err := os.Stat(dbPath + suf); err != nil {
			t.Fatalf("original %q not put back: %v", suf, err)
		}
	}
	got := openDB(t, dbPath)
	var v string
	if err := got.QueryRow(`SELECT data FROM config WHERE id = 1`).Scan(&v); err != nil || !strings.Contains(v, "in-wal") {
		t.Fatalf("uncheckpointed WAL write lost: %q %v", v, err)
	}
	if left, _ := filepath.Glob(dbPath + ".pre-apply*"); len(left) != 0 {
		t.Fatalf("aside files left: %v", left)
	}
}

// The journal that couldn't be removed is reported (JournalLeft), and removed before the next restore is staged
// (ClearLeftoverJournal refuses while it can't). Moved from database's TestJournalLeftReportedAndRetriedBeforeNextRestore
// (its notice half stays there).
func TestJournalLeftReportedAndClearedBeforeTheNextRestore(t *testing.T) {
	dbPath := restoreFixture(t)
	removeFile = func(p string) error {
		if strings.HasSuffix(p, restoreJournalSuffix) {
			return errors.New("injected")
		}
		return os.Remove(p)
	}
	res, err := recoverAndApply(dbPath)
	if err != nil || res.Outcome != OutcomeApplied || !strings.Contains(res.JournalLeft, "injected") {
		t.Fatalf("%+v %v", res, err)
	}
	if err := ClearLeftoverJournal(dbPath); err == nil || !strings.Contains(err.Error(), "journal") {
		t.Fatalf("a journal that can't be removed didn't refuse the next restore: %v", err)
	}
	removeFile = os.Remove
	if err := ClearLeftoverJournal(dbPath); err != nil {
		t.Fatalf("after the journal can be removed: %v", err)
	}
	if _, err := os.Stat(RestoreJournalPath(dbPath)); !os.IsNotExist(err) {
		t.Fatal("journal not removed")
	}
}

// On the undone path, a stage that can't be set aside is in the result's detail (its notice: database's
// TestUndoneStageSetAsideFailureInDetail).
func TestUndoneStageSetAsideFailureInDetail(t *testing.T) {
	dbPath := restoreFixture(t)
	crashAfter = func(step string) bool { return step == "aside" }
	recoverAndApply(dbPath)
	crashAfter = nil
	renameFile = func(from, to string) error {
		if strings.HasSuffix(to, FailedRestoreSuffix) {
			return errors.New("injected")
		}
		return os.Rename(from, to)
	}
	res, err := recoverAndApply(dbPath)
	if err != nil || res.Outcome != OutcomeUndone || !strings.Contains(res.Detail, "couldn't be put aside, so it was deleted") || strings.Contains(res.Detail, "injected") {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := os.Stat(PendingRestorePath(dbPath)); !os.IsNotExist(err) {
		t.Fatal("undone stage left pending")
	}
}

// "Isn't there" and "can't look" are different answers (R2): the move-back treats only fs.ErrNotExist as absence
// (moved from database's TestLstatFailureIsNotAbsence; its attic and floor halves stay there).
func TestLstatFailureIsNotAbsence(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "hops.db")
	old := lstatFile
	t.Cleanup(func() { lstatFile = old })
	lstatFile = func(p string) (fs.FileInfo, error) {
		return nil, &fs.PathError{Op: "lstat", Path: p, Err: fs.ErrPermission}
	}
	if err := moveAsideBack(dbPath); err == nil || !strings.Contains(err.Error(), "can't check") {
		t.Errorf("moveAsideBack with unreadable move-aside files = %v, want a can't-check error", err)
	}
	lstatFile = os.Lstat
	if err := moveAsideBack(dbPath); err != nil {
		t.Errorf("moveAsideBack with nothing moved aside = %v, want nil", err)
	}
}

// The journal is written to a temporary file and renamed over the journal in one step
// (writeJournal), so a temporary file a crash left was never the journal: the next start's recovery goes by the
// journal alone, whatever the temporary file holds (it only ever writes a new one over it); what is left is the
// start's sweep's (the store's SweepBackupTemps), which runs after the recovery.
func TestARestoreJournalTempLeftByACrashChangesNothingInTheRecovery(t *testing.T) {
	for _, step := range []string{"journal", "aside", "rename-in", "mark-applied", "cleanup"} {
		t.Run(step, func(t *testing.T) {
			dbPath := restoreFixture(t)
			crashAfter = func(s string) bool { return s == step }
			if _, err := recoverAndApply(dbPath); !errors.Is(err, ErrSimulatedCrash) {
				t.Fatalf("no crash at %s: %v", step, err)
			}
			crashAfter = nil
			tmp := RestoreJournalTempPath(dbPath)
			if err := os.WriteFile(tmp, []byte(`{"stageSha256":"0000","state":"appl`), 0o600); err != nil { // a write cut short
				t.Fatal(err)
			}
			res, err := recoverAndApply(dbPath)
			if err != nil {
				t.Fatalf("restart after a crash at %s: %v", step, err)
			}
			want := map[string]Outcome{"journal": OutcomeUndone, "aside": OutcomeUndone, "rename-in": OutcomeRecoveredApplied,
				"mark-applied": OutcomeNone, "cleanup": OutcomeNone}[step]
			if res.Outcome != want {
				t.Fatalf("outcome %v, want %v (as with no temporary file: TestRestoreCrashAfterEachStep)", res.Outcome, want)
			}
			val := map[Outcome]string{OutcomeUndone: "current-in-wal", OutcomeRecoveredApplied: "restored", OutcomeNone: "restored"}[want]
			if v := configValue(t, dbPath); !strings.Contains(v, val) {
				t.Fatalf("data %q, want %q", v, val)
			}
			if _, err := os.Stat(dbPath + restoreJournalSuffix); !os.IsNotExist(err) {
				t.Fatal("journal left behind")
			}
		})
	}
}

// stuckFor makes every rename and delete of the files named fail, as a file another program holds open does on
// Windows, until the returned function lets them go.
func stuckFor(t *testing.T, paths ...string) (letGo func()) {
	t.Helper()
	stuck := func(p string) bool { return slices.Contains(paths, p) }
	renameFile = func(from, to string) error {
		if stuck(from) {
			return errors.New("injected: held open")
		}
		return os.Rename(from, to)
	}
	removeFile = func(p string) error {
		if stuck(p) {
			return errors.New("injected: held open")
		}
		return os.Remove(p)
	}
	letGo = func() { renameFile, removeFile = os.Rename, os.Remove }
	t.Cleanup(letGo)
	return letGo
}

// saveSomething changes the data in use, as a day of work in HOPS does.
func saveSomething(t *testing.T, dbPath string) {
	t.Helper()
	db := openDB(t, dbPath)
	if _, err := db.Exec(`UPDATE config SET data = '{"v":"saved-since"}' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	db.Close()
}

// A restore HOPS undid is never applied by a later start (A20-1, R20-1): while the staged file can be neither set aside
// nor deleted the journal is kept and says "undone", so each start only tries again to set it aside. That the data is as
// it was before the restore is told once, by the start that undid it (R20-6): later starts say only that the file is
// still there (JournalLeft), and nothing once it has gone.
func TestAnUndoneRestoreThatCantBeSetAsideIsNeverAppliedLater(t *testing.T) {
	for name, undone := range map[string]func(t *testing.T, dbPath string) RestoreResult{
		"an interrupted restore undone at a start": func(t *testing.T, dbPath string) RestoreResult {
			res, err := recoverAndApply(dbPath)
			if err != nil || res.Outcome != OutcomeUndone {
				t.Fatalf("the start that undid it: %+v, %v", res, err)
			}
			return res
		},
		"a restore that couldn't be put in place": func(t *testing.T, dbPath string) RestoreResult {
			res, err := recoverAndApply(dbPath)
			var nu *StagedNotUsable
			if !errors.As(err, &nu) || nu.SetAsideErr == nil {
				t.Fatalf("the start that undid it: %+v, %v", res, err)
			}
			return res
		},
	} {
		t.Run(name, func(t *testing.T) {
			dbPath := restoreFixture(t)
			if strings.HasPrefix(name, "an interrupted") {
				crashAfter = func(step string) bool { return step == "aside-shm" }
				recoverAndApply(dbPath)
				crashAfter = nil
			}
			letGo := stuckFor(t, PendingRestorePath(dbPath))
			if res := undone(t, dbPath); !strings.Contains(res.JournalLeft, "held open") {
				t.Errorf("the restore that couldn't be set aside isn't said: %+v", res)
			}
			saveSomething(t, dbPath)
			res, err := recoverAndApply(dbPath) // still held open
			if err != nil || res.Outcome != OutcomeNone || !strings.Contains(res.JournalLeft, "held open") {
				t.Fatalf("the next start: %+v, %v; want no news but the file still there", res, err)
			}
			if !JournalSays(dbPath, StateUndone) {
				t.Error("the journal doesn't say the restore was undone")
			}
			letGo()
			res, err = recoverAndApply(dbPath)
			if v := configValue(t, dbPath); err != nil || res != (RestoreResult{}) || !strings.Contains(v, "saved-since") {
				t.Fatalf("the start after it could be moved: %+v, %v, on the data %s; want the undone restore left out, no news, "+
					"and what was saved since kept", res, err, v)
			}
			for _, p := range []string{PendingRestorePath(dbPath), RestoreJournalPath(dbPath)} {
				if _, err := os.Stat(p); !os.IsNotExist(err) {
					t.Errorf("%s is still there once it could be moved", p)
				}
			}
			if _, err := os.Stat(dbPath + FailedRestoreSuffix); err != nil {
				t.Error("the undone restore wasn't set aside")
			}
		})
	}
}

// An undone restore's staged file that a later start can delete but not set aside (R20b-1): that start brings no news, so
// HOPS's log is where it says that the file was deleted.
func TestAnUndoneRestoreDeletedByALaterStartIsInTheLog(t *testing.T) {
	dbPath := restoreFixture(t)
	letGo := stuckFor(t, PendingRestorePath(dbPath))
	if _, err := recoverAndApply(dbPath); err == nil {
		t.Fatal("the restore was put in place")
	}
	letGo()
	renameFile = func(from, to string) error {
		if from == PendingRestorePath(dbPath) {
			return errors.New("injected: the older copy is held open")
		}
		return os.Rename(from, to)
	}
	var logs strings.Builder
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	res, err := recoverAndApply(dbPath)
	if err != nil || res.Outcome != OutcomeNone || res.JournalLeft != "" {
		t.Fatalf("%+v, %v; want no news", res, err)
	}
	if _, err := os.Stat(PendingRestorePath(dbPath)); !os.IsNotExist(err) {
		t.Fatal("the staged file wasn't deleted")
	}
	if !strings.Contains(logs.String(), "level=WARN") || !strings.Contains(logs.String(), "so HOPS deleted it; the backup it came from is untouched") {
		t.Errorf("the log doesn't say that it was deleted:\n%s", logs.String())
	}
}

// Neither the staged file nor the journal can be changed: the journal still says "moving", which means the same to the
// next start, so the restore is undone again and never applied (R20-1).
func TestAnUndoneRestoreThatCantBeNotedIsUndoneAgain(t *testing.T) {
	dbPath := restoreFixture(t)
	letGo := stuckFor(t, PendingRestorePath(dbPath))
	crashAfter = func(step string) bool {
		if step == "journal" { // the journal is written; from here on it can't be written again
			os.Mkdir(RestoreJournalTempPath(dbPath), 0o700)
		}
		return false
	}
	if res, err := recoverAndApply(dbPath); err == nil || !strings.Contains(res.JournalLeft, "held open") {
		t.Fatalf("the start that undid it: %+v, %v", res, err)
	}
	crashAfter = nil
	saveSomething(t, dbPath)
	letGo()
	res, err := recoverAndApply(dbPath)
	if v := configValue(t, dbPath); err != nil || res.Outcome != OutcomeUndone || !strings.Contains(v, "saved-since") {
		t.Fatalf("the next start: %+v, %v, on the data %s; want it undone again and what was saved since kept", res, err, v)
	}
}

// The journal says "undone" and can't be deleted once the staged file has gone: it is said while it lasts, with no news
// of a restore, and goes when it can (R20-6).
func TestAnUndoneJournalThatCantBeDeletedIsOnlySaidToBeLeft(t *testing.T) {
	dbPath := restoreFixture(t)
	letGo := stuckFor(t, PendingRestorePath(dbPath))
	if _, err := recoverAndApply(dbPath); err == nil {
		t.Fatal("the restore was put in place")
	}
	saveSomething(t, dbPath)
	letGo()
	letGo = stuckFor(t, RestoreJournalPath(dbPath))
	for range 2 { // the start that sets the file aside, and the one after it
		res, err := recoverAndApply(dbPath)
		if err != nil || res.Outcome != OutcomeNone || !strings.Contains(res.JournalLeft, "held open") {
			t.Fatalf("%+v, %v; want only the journal still there said", res, err)
		}
	}
	letGo()
	if res, err := recoverAndApply(dbPath); err != nil || res != (RestoreResult{}) || JournalSays(dbPath, StateUndone) {
		t.Fatalf("once it can be deleted: %+v, %v", res, err)
	}
	if v := configValue(t, dbPath); !strings.Contains(v, "saved-since") {
		t.Fatalf("data %s", v)
	}
}

// A journal that couldn't be deleted after an undo never stops the next start (A20-2): the staged file is set aside
// and nothing is moved aside, so the data in use is the data from before the restore. It is said while it lasts.
func TestAJournalLeftAfterAnUndoDoesntStopTheNextStart(t *testing.T) {
	for name, undone := range map[string]func(t *testing.T, dbPath string) (letGo func(), res RestoreResult){
		"an interrupted restore undone at a start": func(t *testing.T, dbPath string) (func(), RestoreResult) {
			crashAfter = func(step string) bool { return step == "aside-shm" }
			recoverAndApply(dbPath)
			crashAfter = nil
			letGo := stuckFor(t, RestoreJournalPath(dbPath))
			res, err := recoverAndApply(dbPath)
			if err != nil || res.Outcome != OutcomeUndone {
				t.Fatalf("%+v, %v", res, err)
			}
			return letGo, res
		},
		"a restore that couldn't be put in place": func(t *testing.T, dbPath string) (func(), RestoreResult) {
			letGo := stuckFor(t, RestoreJournalPath(dbPath))
			rename := renameFile
			renameFile = func(from, to string) error {
				if to == dbPath && from == PendingRestorePath(dbPath) {
					return errors.New("injected")
				}
				return rename(from, to)
			}
			res, err := recoverAndApply(dbPath)
			var nu *StagedNotUsable
			if !errors.As(err, &nu) || nu.KeptAs == "" {
				t.Fatalf("%+v, %v", res, err)
			}
			return letGo, res
		},
	} {
		t.Run(name, func(t *testing.T) {
			dbPath := restoreFixture(t)
			letGo, res := undone(t, dbPath)
			if !strings.Contains(res.JournalLeft, "held open") {
				t.Errorf("the journal left isn't said: %+v", res)
			}
			saveSomething(t, dbPath)
			res, err := recoverAndApply(dbPath) // still held open
			if err != nil || res.Outcome != OutcomeNone || !strings.Contains(res.JournalLeft, "held open") {
				t.Fatalf("the next start: %+v, %v; want HOPS to run, and say the journal is still there", res, err)
			}
			letGo()
			if res, err = recoverAndApply(dbPath); err != nil || res != (RestoreResult{}) {
				t.Fatalf("the start after the journal could be deleted: %+v, %v", res, err)
			}
			if v := configValue(t, dbPath); !strings.Contains(v, "saved-since") {
				t.Fatalf("data %s, want what was saved since", v)
			}
			if _, err := os.Stat(RestoreJournalPath(dbPath)); !os.IsNotExist(err) {
				t.Error("journal left behind")
			}
		})
	}
}

// A restore that finished is never told as one that was interrupted (A20-7): a file of the replaced database that
// can't be deleted yet is said as tidying up left (JournalLeft), at each start until it goes.
func TestAFinishedRestoreWithAFileLeftIsntToldAsInterrupted(t *testing.T) {
	dbPath := restoreFixture(t)
	aside := dbPath + preApplySuffix
	letGo := stuckFor(t, aside)
	res, err := recoverAndApply(dbPath)
	if err != nil || res.Outcome != OutcomeApplied || !strings.Contains(res.JournalLeft, "held open") {
		t.Fatalf("the start that applied it: %+v, %v; want applied, and the file left said", res, err)
	}
	res, err = recoverAndApply(dbPath)
	if err != nil || res.Outcome != OutcomeNone || !strings.Contains(res.JournalLeft, "held open") {
		t.Fatalf("the next start: %+v, %v; want no news of a restore, and the file still left said", res, err)
	}
	letGo()
	if res, err = recoverAndApply(dbPath); err != nil || res != (RestoreResult{}) || len(asideFiles(dbPath)) != 0 {
		t.Fatalf("once it can be deleted: %+v, %v, left %v", res, err, asideFiles(dbPath))
	}
	if v := configValue(t, dbPath); !strings.Contains(v, "restored") {
		t.Fatalf("data %s", v)
	}
}

// A finished restore's note isn't written again (R20-2): the journal already says "applied", so with a replaced file left
// and a journal that can't be written (a full disk, say), HOPS starts on the restored data, which is sound.
func TestAFinishedRestoreIsTidiedUpWithoutWritingItsNoteAgain(t *testing.T) {
	dbPath := restoreFixture(t)
	aside := dbPath + preApplySuffix + "-wal"
	letGo := stuckFor(t, aside)
	if res, err := recoverAndApply(dbPath); err != nil || res.Outcome != OutcomeApplied {
		t.Fatalf("the start that applied it: %+v, %v", res, err)
	}
	if err := os.Mkdir(RestoreJournalTempPath(dbPath), 0o700); err != nil { // the journal can't be written
		t.Fatal(err)
	}
	res, err := recoverAndApply(dbPath)
	if err != nil || res.Outcome != OutcomeNone || !strings.Contains(res.JournalLeft, "held open") {
		t.Fatalf("the next start: %+v, %v; want HOPS to run, and the file still left said", res, err)
	}
	letGo()
	if res, err = recoverAndApply(dbPath); err != nil || res != (RestoreResult{}) || len(asideFiles(dbPath)) != 0 {
		t.Fatalf("once it can be deleted: %+v, %v, left %v", res, err, asideFiles(dbPath))
	}
	if v := configValue(t, dbPath); !strings.Contains(v, "restored") {
		t.Fatalf("data %s", v)
	}
}

// The can't-start page says a refusal in plain words, with the raw errors in HOPS's log alone (A20-6; R4): What is what
// the page shows, Msg is the log's.
func TestARefusalShowsNoRawErrors(t *testing.T) {
	stuckBack := func(dbPath string) {
		renameFile = func(from, to string) error {
			if from == PendingRestorePath(dbPath) || from == dbPath+preApplySuffix {
				return errors.New("rename " + from + " " + to + ": injected")
			}
			return os.Rename(from, to)
		}
	}
	const putBack = "HOPS couldn't put back the data you had before the restore: "
	const finishFirst = "1. Restart HOPS the way you installed it: it tries to finish the restore. If this page comes back, go on with the steps below"
	for name, c := range map[string]struct {
		refused     func(dbPath string) // leaves what recoverAndApply then refuses
		what, first string
	}{
		"the restore failed and so did going back": {stuckBack, putBack, "1. Stop HOPS"},
		"an interrupted restore couldn't be undone": {func(dbPath string) {
			crashAfter = func(step string) bool { return step == "aside" }
			recoverAndApply(dbPath)
			crashAfter = nil
			stuckBack(dbPath)
		}, putBack, "1. Stop HOPS"},
		"the restored data is in place but not noted": {func(dbPath string) {
			crashAfter = func(step string) bool {
				if step == "rename-in" {
					os.Mkdir(RestoreJournalTempPath(dbPath), 0o700)
				}
				return false
			}
		}, "the restored data is in place, but HOPS couldn't note that the restore is finished: ", finishFirst},
		"the journal can't be read": {func(dbPath string) {
			os.Mkdir(RestoreJournalPath(dbPath), 0o700)
		}, "HOPS couldn't read its own note of how far the restore got: ", "1. Stop HOPS"},
	} {
		t.Run(name, func(t *testing.T) {
			dbPath := restoreFixture(t)
			c.refused(dbPath)
			_, err := recoverAndApply(dbPath)
			var u *safemode.UnsafeStartError
			if !errors.As(err, &u) {
				t.Fatalf("want a refusal to start, got %v", err)
			}
			if u.What != c.what+plainerr.LogHasReasonAtStart {
				t.Errorf("the page says %q, want %q", u.What, c.what+plainerr.LogHasReasonAtStart)
			}
			reason := strings.Contains(u.Msg, "injected") || strings.Contains(u.Msg, "is a directory")
			var readErr *os.PathError
			if _, e := os.ReadFile(RestoreJournalPath(dbPath)); errors.As(e, &readErr) && !errors.Is(e, os.ErrNotExist) {
				reason = strings.Contains(u.Msg, readErr.Err.Error()) // Windows has its own words for reading a folder
			}
			if !reason {
				t.Errorf("the log has no technical reason: %q", u.Msg)
			}
			if u.Steps[0] != c.first {
				t.Errorf("first step %q, want %q", u.Steps[0], c.first)
			}
			if c.first == finishFirst { // and that is what the next start does
				crashAfter = nil
				os.Remove(RestoreJournalTempPath(dbPath))
				if res, err := recoverAndApply(dbPath); err != nil || res.Outcome != OutcomeRecoveredApplied {
					t.Errorf("the next start: %+v, %v", res, err)
				}
			}
		})
	}
}

func TestTheRestoreJournalsTempIsBesideTheJournal(t *testing.T) {
	if got := RestoreJournalTempPath("/d/hops.db"); got != RestoreJournalPath("/d/hops.db")+".tmp" {
		t.Fatal(got)
	}
}
