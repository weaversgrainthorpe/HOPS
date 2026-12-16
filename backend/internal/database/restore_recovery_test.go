package database

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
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
	if err := copyFile(other, restoreswap.PendingRestorePath(dbPath)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { restoreswap.SetRestoreCrashAfter(nil) })
	return dbPath
}

// Recovery outcomes become dismissible, persisted notices.
func TestRecoveryOutcomeNotice(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	bm.RecordRestoreRecovery(restoreswap.OutcomeUndone)
	again := NewBackupManager(dbPath)
	ps := again.Problems()
	if len(ps) != 1 || ps[0].Kind != dbcheck.ProblemRestoreRecovered || !strings.Contains(ps[0].Reason, "undone") {
		t.Fatalf("%+v", ps)
	}
	if !again.DismissProblem(dbcheck.ProblemRestoreRecovered) {
		t.Fatal("not dismissible")
	}
	bm.RecordRestoreRecovery(restoreswap.OutcomeRecoveredApplied)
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
	if !has(m, dbcheck.ProblemNoticesUnreadable) {
		t.Fatal("damaged notices file not shown")
	}
	// A cleanup that works doesn't clear it.
	if err := m.CleanupOldBackups(); err != nil {
		t.Fatal(err)
	}
	if !has(m, dbcheck.ProblemNoticesUnreadable) {
		t.Fatal("cleared by a cleanup success")
	}
	// A successful save doesn't clear it either: only dismissing does.
	m.RecordRestoreFailure(errors.New("x"))
	if !has(m, dbcheck.ProblemNoticesUnreadable) {
		t.Fatal("cleared by a save; it should stay until dismissed")
	}
	if !m.DismissProblem(dbcheck.ProblemNoticesUnreadable) || has(m, dbcheck.ProblemNoticesUnreadable) {
		t.Fatal("not dismissible")
	}

	// A save that fails is a non-dismissible notice until a save works.
	if os.Geteuid() == 0 {
		t.Skip("root ignores permissions")
	}
	os.Chmod(m.backupDir, 0o555)
	t.Cleanup(func() { os.Chmod(m.backupDir, 0o755) })
	m.RecordRestoreFailure(errors.New("y"))
	if !has(m, dbcheck.ProblemNoticesUnsaved) {
		t.Fatal("failed save not shown")
	}
	if m.DismissProblem(dbcheck.ProblemNoticesUnsaved) {
		t.Fatal("a failed save notice was dismissible")
	}
	os.Chmod(m.backupDir, 0o755)
	m.DismissProblem(dbcheck.ProblemRestoreFailed) // triggers a save (clearing → remove file)
	if has(m, dbcheck.ProblemNoticesUnsaved) {
		t.Fatal("not cleared by the next successful save")
	}
}

// The journal that couldn't be removed is reported (the swap's half, JournalLeft: restoreswap's
// TestJournalLeftReportedAndClearedBeforeTheNextRestore), and removed before the next restore is staged.
func TestJournalLeftReportedAndRetriedBeforeNextRestore(t *testing.T) {
	dbPath := restoreFixture(t)
	bm := NewBackupManager(dbPath)
	bm.RecordJournalLeft("injected")
	found := false
	for _, p := range bm.Problems() {
		if p.Kind == dbcheck.ProblemJournalLeft {
			found = true
		}
	}
	if !found || bm.DismissProblem(dbcheck.ProblemJournalLeft) {
		t.Fatal("journal-left notice missing or dismissible")
	}
	// The next restore removes it first (refused while it can't: here, a journal that isn't a finished restore's).
	p, err := bm.CreateBackup("manual")
	if err != nil {
		t.Fatal(err)
	}
	journal := restoreswap.RestoreJournalPath(dbPath)
	if err := os.WriteFile(journal, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := bm.RestoreBackup(nil, filepath.Base(p), testRestoreHash); err == nil || !strings.Contains(err.Error(), "journal") {
		t.Fatalf("a restore was staged over a journal that can't be removed: %v", err)
	}
	if err := os.WriteFile(journal, []byte(`{"stageSha256":"x","state":"applied"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := bm.RestoreBackup(nil, filepath.Base(p), testRestoreHash); err != nil {
		t.Fatalf("restore after the journal can be removed: %v", err)
	}
	if _, err := os.Stat(journal); !os.IsNotExist(err) {
		t.Fatal("journal not removed before staging")
	}
	for _, p := range bm.Problems() {
		if p.Kind == dbcheck.ProblemJournalLeft {
			t.Fatal("journal-left notice not cleared")
		}
	}
}

// On the undone path, a stage that can't be set aside is in the notice detail (the swap's half, the detail:
// restoreswap's TestUndoneStageSetAsideFailureInDetail).
func TestUndoneStageSetAsideFailureInDetail(t *testing.T) {
	_, dbPath := setupBackupTest(t)
	bm := NewBackupManager(dbPath)
	bm.RecordRestoreRecovery(restoreswap.OutcomeUndone, "The restore that was undone couldn't be put aside, so it was deleted")
	if ps := bm.Problems(); len(ps) != 1 || !strings.Contains(ps[0].Reason, "couldn't be put aside, so it was deleted") {
		t.Fatalf("%+v", ps)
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
			restoreswap.SetRestoreCrashAfter(func(s string) bool { return s == step })
			if _, err := RecoverAndApplyRestore(dbPath); !errors.Is(err, restoreswap.ErrSimulatedCrash) {
				t.Fatalf("no crash at %s: %v", step, err)
			}
			restoreswap.SetRestoreCrashAfter(nil)
			_, absentBefore := os.Stat(dbPath)

			RaiseFloorFromOutgoing(dbPath) // main.go's order
			if _, err := os.Stat(dbPath); os.IsNotExist(absentBefore) && !os.IsNotExist(err) {
				t.Fatal("RaiseFloorFromOutgoing created hops.db during an interrupted restore")
			}
			res, err := RecoverAndApplyRestore(dbPath)
			if err != nil || res.Outcome != restoreswap.OutcomeUndone {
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
	for _, f := range []string{restoreswap.PendingRestorePath(dbPath), revisionFloorPath(dbPath)} {
		if err := os.WriteFile(f, []byte("1"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	RaiseFloorFromOutgoing(dbPath)
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatal("created hops.db")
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
		if p.Kind != dbcheck.ProblemRestoreFailed {
			continue
		}
		if p.Reason != "HOPS couldn't put it in place of today's data" || p.BackupAt != "2025-12-05T09:30:15Z" || p.At.Location().String() != "UTC" {
			t.Fatalf("kept: %+v", p)
		}
		return
	}
	t.Fatal("the failure wasn't kept")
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
