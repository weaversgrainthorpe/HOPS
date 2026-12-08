package database

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An interrupted or half-failed restore never serves an empty
// database and never deletes the originals unless the restored file is
// provably in place. Every outcome is visible.

// restoreFixture is a data dir with a current DB (with a value in its WAL)
// and a staged restore of another DB.
func restoreFixture(t *testing.T) (dbPath string) {
	t.Helper()
	_, src := setupBackupTest(t)
	db := openDB(t, src)
	db.Exec(`PRAGMA wal_autocheckpoint=0`)
	if _, err := db.Exec(`INSERT OR REPLACE INTO config (id, data) VALUES (1, '{"v":"current-in-wal"}')`); err != nil {
		t.Fatal(err)
	}
	dbPath = copyLiveDB(t, src, t.TempDir())
	_, other := setupBackupTest(t)
	odb := openDB(t, other)
	odb.Exec(`INSERT OR REPLACE INTO config (id, data) VALUES (1, '{"v":"restored"}')`)
	odb.Close()
	if err := copyFile(other, PendingRestorePath(dbPath)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { renameFile = os.Rename; crashAfter = nil })
	return dbPath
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
	var u *UnsafeStartError
	if !errors.As(err, &u) {
		t.Fatalf("want an UnsafeStartError (refuse to start), got %v", err)
	}
	if mention != "" && !strings.Contains(err.Error(), mention) {
		t.Fatalf("error does not name %q: %v", mention, err)
	}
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
	_, err := RecoverAndApplyRestore(dbPath)
	wantUnsafe(t, err, dbPath+preApplySuffix)
	if _, err := os.Stat(dbPath + preApplySuffix); err != nil {
		t.Fatal("the original database was not kept")
	}
	// The next start (renames work again) undoes it and the data is intact.
	renameFile = os.Rename
	res, err := RecoverAndApplyRestore(dbPath)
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
	_, err := RecoverAndApplyRestore(dbPath)
	wantUnsafe(t, err, preApplySuffix+"-wal")
	if _, err := os.Stat(dbPath + preApplySuffix + "-wal"); err != nil {
		t.Fatal("the WAL was not kept")
	}
	renameFile = os.Rename
	if _, err := RecoverAndApplyRestore(dbPath); err != nil {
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
		{"mark-applied", OutcomeRecoveredApplied, "restored"},
		{"cleanup", OutcomeNone, "restored"}, // only the journal was left: the restore had finished
	}
	for _, tc := range steps {
		t.Run(tc.step, func(t *testing.T) {
			dbPath := restoreFixture(t)
			crashAfter = func(step string) bool { return step == tc.step }
			if _, err := RecoverAndApplyRestore(dbPath); !errors.Is(err, errSimulatedCrash) {
				t.Fatalf("no crash at %s: %v", tc.step, err)
			}
			crashAfter = nil
			res, err := RecoverAndApplyRestore(dbPath)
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
		_, err := RecoverAndApplyRestore(dbPath)
		wantUnsafe(t, err, preApplySuffix+"-wal")
		if _, err := os.Stat(dbPath + preApplySuffix + "-wal"); err != nil {
			t.Fatal("deleted")
		}
	})
	t.Run("stage pending, original aside AND a database in place", func(t *testing.T) {
		dbPath := restoreFixture(t)
		crashAfter = func(step string) bool { return step == "aside" }
		RecoverAndApplyRestore(dbPath)
		crashAfter = nil
		os.WriteFile(dbPath, []byte("someone made a new file"), 0o644) // e.g. an old build created an empty DB
		_, err := RecoverAndApplyRestore(dbPath)
		wantUnsafe(t, err, dbPath+preApplySuffix)
		if _, err := os.Stat(dbPath + preApplySuffix); err != nil {
			t.Fatal("original deleted")
		}
	})
	t.Run("stage gone but the database is not the restored file", func(t *testing.T) {
		dbPath := restoreFixture(t)
		crashAfter = func(step string) bool { return step == "rename-in" }
		RecoverAndApplyRestore(dbPath)
		crashAfter = nil
		os.WriteFile(dbPath, []byte("changed"), 0o644)
		_, err := RecoverAndApplyRestore(dbPath)
		wantUnsafe(t, err, dbPath+preApplySuffix)
		if len(asideFiles(dbPath)) == 0 {
			t.Fatal("originals deleted while the restored file is unproven")
		}
	})
	t.Run("no database and no stage", func(t *testing.T) {
		dbPath := restoreFixture(t)
		crashAfter = func(step string) bool { return step == "aside" }
		RecoverAndApplyRestore(dbPath)
		crashAfter = nil
		os.Remove(PendingRestorePath(dbPath))
		_, err := RecoverAndApplyRestore(dbPath)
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
	_, err := RecoverAndApplyRestore(dbPath)
	var u *UnsafeStartError
	if err == nil || errors.As(err, &u) {
		t.Fatalf("want an ordinary error, got %v", err)
	}
	if v := configValue(t, dbPath); !strings.Contains(v, "current-in-wal") {
		t.Fatalf("data lost: %q", v)
	}
}

// Recovery outcomes become dismissible, persisted notices.
func TestRecoveryOutcomeNotice(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	bm.RecordRestoreRecovery(OutcomeUndone)
	again := NewBackupManager(dbPath)
	ps := again.Problems()
	if len(ps) != 1 || ps[0].Kind != ProblemRestoreRecovered || !strings.Contains(ps[0].Reason, "undone") {
		t.Fatalf("%+v", ps)
	}
	if !again.DismissProblem(ProblemRestoreRecovered) {
		t.Fatal("not dismissible")
	}
	bm.RecordRestoreRecovery(OutcomeRecoveredApplied)
	if ps := bm.Problems(); len(ps) != 1 || !strings.Contains(ps[0].Reason, "applied") {
		t.Fatalf("%+v", ps)
	}
}

// Notices-file problems.
func TestNoticesFileProblems(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	os.MkdirAll(bm.backupDir, 0o755)
	os.WriteFile(filepath.Join(bm.backupDir, noticesFile), []byte("{damaged"), 0o644)
	m := NewBackupManager(dbPath)
	has := func(b *BackupManager, kind string) bool {
		for _, p := range b.Problems() {
			if p.Kind == kind {
				return true
			}
		}
		return false
	}
	if !has(m, ProblemNoticesUnreadable) {
		t.Fatal("damaged notices file not shown")
	}
	// A cleanup that works doesn't clear it.
	if err := m.CleanupOldBackups(); err != nil {
		t.Fatal(err)
	}
	if !has(m, ProblemNoticesUnreadable) {
		t.Fatal("cleared by a cleanup success")
	}
	// A successful save doesn't clear it either: only dismissing does.
	m.RecordRestoreFailure(errors.New("x"))
	if !has(m, ProblemNoticesUnreadable) {
		t.Fatal("cleared by a save; it should stay until dismissed")
	}
	if !m.DismissProblem(ProblemNoticesUnreadable) || has(m, ProblemNoticesUnreadable) {
		t.Fatal("not dismissible")
	}

	// A save that fails is a non-dismissible notice until a save works.
	if os.Geteuid() == 0 {
		t.Skip("root ignores permissions")
	}
	os.Chmod(m.backupDir, 0o555)
	t.Cleanup(func() { os.Chmod(m.backupDir, 0o755) })
	m.RecordRestoreFailure(errors.New("y"))
	if !has(m, ProblemNoticesUnsaved) {
		t.Fatal("failed save not shown")
	}
	if m.DismissProblem(ProblemNoticesUnsaved) {
		t.Fatal("a failed save notice was dismissible")
	}
	os.Chmod(m.backupDir, 0o755)
	m.DismissProblem(ProblemRestoreFailed) // triggers a save (clearing → remove file)
	if has(m, ProblemNoticesUnsaved) {
		t.Fatal("not cleared by the next successful save")
	}
}

// The journal that couldn't be removed is reported, and removed
// before the next restore is staged.
func TestJournalLeftReportedAndRetriedBeforeNextRestore(t *testing.T) {
	dbPath := restoreFixture(t)
	removeFile = func(p string) error {
		if strings.HasSuffix(p, restoreJournalSuffix) {
			return errors.New("injected")
		}
		return os.Remove(p)
	}
	t.Cleanup(func() { removeFile = os.Remove })
	res, err := RecoverAndApplyRestore(dbPath)
	if err != nil || res.Outcome != OutcomeApplied || !strings.Contains(res.JournalLeft, "injected") {
		t.Fatalf("%+v %v", res, err)
	}
	bm := NewBackupManager(dbPath)
	bm.RecordJournalLeft(res.JournalLeft)
	found := false
	for _, p := range bm.Problems() {
		if p.Kind == ProblemJournalLeft {
			found = true
		}
	}
	if !found || bm.DismissProblem(ProblemJournalLeft) {
		t.Fatal("journal-left notice missing or dismissible")
	}
	// The next restore removes it first (refused while it can't).
	p, err := bm.CreateBackup("manual")
	if err != nil {
		t.Fatal(err)
	}
	if err := bm.RestoreBackup(nil, filepath.Base(p), testRestoreHash); err == nil || !strings.Contains(err.Error(), "journal") {
		t.Fatalf("a restore was staged over a journal that can't be removed: %v", err)
	}
	removeFile = os.Remove
	if err := bm.RestoreBackup(nil, filepath.Base(p), testRestoreHash); err != nil {
		t.Fatalf("restore after the journal can be removed: %v", err)
	}
	if _, err := os.Stat(dbPath + restoreJournalSuffix); !os.IsNotExist(err) {
		t.Fatal("journal not removed before staging")
	}
	for _, p := range bm.Problems() {
		if p.Kind == ProblemJournalLeft {
			t.Fatal("journal-left notice not cleared")
		}
	}
}

// On the undone path, a stage that can't be set aside is in the notice detail.
func TestUndoneStageSetAsideFailureInDetail(t *testing.T) {
	dbPath := restoreFixture(t)
	crashAfter = func(step string) bool { return step == "aside" }
	RecoverAndApplyRestore(dbPath)
	crashAfter = nil
	renameFile = func(from, to string) error {
		if strings.HasSuffix(to, FailedRestoreSuffix) {
			return errors.New("injected")
		}
		return os.Rename(from, to)
	}
	res, err := RecoverAndApplyRestore(dbPath)
	if err != nil || res.Outcome != OutcomeUndone || !strings.Contains(res.Detail, "couldn't be put aside, so it was deleted") || strings.Contains(res.Detail, "injected") {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := os.Stat(PendingRestorePath(dbPath)); !os.IsNotExist(err) {
		t.Fatal("undone stage left pending")
	}
	bm := NewBackupManager(dbPath)
	bm.RecordRestoreRecovery(res.Outcome, res.Detail)
	if ps := bm.Problems(); len(ps) != 1 || !strings.Contains(ps[0].Reason, "couldn't be put aside, so it was deleted") {
		t.Fatalf("%+v", ps)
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
	_, err := RecoverAndApplyRestore(dbPath)
	var u *UnsafeStartError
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

// Review N-1: start-up runs RaiseFloorFromOutgoing before RecoverAndApplyRestore (main.go). After
// a crash with the current database moved aside and the stage not yet in place, it must not
// create a hops.db: the recovery then still undoes the restore by itself.
func TestRaiseFloorBeforeRecoveryKeepsAnInterruptedRestoreUndoable(t *testing.T) {
	for _, step := range []string{"journal", "aside", "aside-wal", "aside-shm"} {
		t.Run(step, func(t *testing.T) {
			dbPath := restoreFixture(t)
			if err := os.WriteFile(revisionFloorPath(dbPath), []byte("3"), 0o600); err != nil {
				t.Fatal(err)
			}
			crashAfter = func(s string) bool { return s == step }
			if _, err := RecoverAndApplyRestore(dbPath); !errors.Is(err, errSimulatedCrash) {
				t.Fatalf("no crash at %s: %v", step, err)
			}
			crashAfter = nil
			_, absentBefore := os.Stat(dbPath)

			RaiseFloorFromOutgoing(dbPath) // main.go's order
			if _, err := os.Stat(dbPath); os.IsNotExist(absentBefore) && !os.IsNotExist(err) {
				t.Fatal("RaiseFloorFromOutgoing created hops.db during an interrupted restore")
			}
			res, err := RecoverAndApplyRestore(dbPath)
			if err != nil || res.Outcome != OutcomeUndone {
				t.Fatalf("recovery: %v %v, want undone", res.Outcome, err)
			}
			if v := configValue(t, dbPath); !strings.Contains(v, "current-in-wal") {
				t.Fatalf("data %q, want the original", v)
			}
		})
	}
}

// RaiseFloorFromOutgoing never creates a database that isn't there.
func TestRaiseFloorWithoutADatabaseCreatesNone(t *testing.T) {
	dir := t.TempDir()
	dbPath := dir + "/hops.db"
	for _, f := range []string{PendingRestorePath(dbPath), revisionFloorPath(dbPath)} {
		if err := os.WriteFile(f, []byte("1"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	RaiseFloorFromOutgoing(dbPath)
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatal("created hops.db")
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

// A restore that failed at a start keeps its words and when its backup was made, in UTC with a Z, across a restart
// (3.6b reviews S5, S13; its technical cause is in HOPS's log, never on screen: fix round 25).
func TestARestoreFailureKeepsItsWordsAndItsBackupsTime(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	if err := os.MkdirAll(bm.backupDir, 0o755); err != nil {
		t.Fatal(err)
	}
	m := NewBackupManager(dbPath)
	m.RecordRestoreFailureWords("HOPS couldn't put it in place of today's data", 1764927015000)
	again := NewBackupManager(dbPath)
	for _, p := range again.Problems() {
		if p.Kind != ProblemRestoreFailed {
			continue
		}
		if p.Reason != "HOPS couldn't put it in place of today's data" || p.BackupAt != "2025-12-05T09:30:15Z" || p.At.Location().String() != "UTC" {
			t.Fatalf("kept: %+v", p)
		}
		return
	}
	t.Fatal("the failure wasn't kept")
}
