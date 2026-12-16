package store

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
)

// Phase 3.12 b6d: the restore's journal is written to hops.db.restore-journal.tmp and renamed over the journal in
// one step, so a leftover temporary file was never the journal and nothing reads it. The start's sweep (after the
// restore's own recovery at start) removes it, and only it: the journal itself, which an interrupted restore's
// recovery needs, is never touched.
func TestTheStartSweepRemovesTheRestoreJournalsTemporaryFileOnly(t *testing.T) {
	f := newBackupFixture(t)
	live := LiveDBPath(f.s.dataDir)
	tmp, journal := restoreswap.RestoreJournalTempPath(live), restoreswap.RestoreJournalPath(live)
	writeFiles(t, tmp, journal)
	if err := f.s.SweepBackupTemps(); err != nil || f.s.Facts().TempsLeft != nil {
		t.Fatalf("the sweep: %v %+v", err, f.s.Facts().TempsLeft)
	}
	if there(tmp) {
		t.Errorf("%s is still there", filepath.Base(tmp))
	}
	if raw, err := os.ReadFile(journal); err != nil || string(raw) != "left" {
		t.Fatalf("the restore's journal was touched: %q %v", raw, err)
	}
}

// A restore journal's temporary file is removed even while a restore waits: nothing ever reads it.
func TestTheJournalsTemporaryFileGoesEvenWhileARestoreWaits(t *testing.T) {
	f := newBackupFixture(t)
	live := LiveDBPath(f.s.dataDir)
	tmp := restoreswap.RestoreJournalTempPath(live)
	writeFiles(t, f.s.PendingRestorePath(), tmp)
	if err := f.s.SweepBackupTemps(); err != nil {
		t.Fatal(err)
	}
	if there(tmp) || !there(f.s.PendingRestorePath()) {
		t.Fatalf("temporary file there %v, the restore that waits there %v", there(tmp), there(f.s.PendingRestorePath()))
	}
}

// One the sweep can't remove is the backups' fact (Settings › Backups and a notice say it), in the words of an
// interrupted restore's files in the data folder; a later sweep that removes it clears it.
func TestARestoreJournalTempTheSweepCantRemoveIsAFact(t *testing.T) {
	f := newBackupFixture(t)
	tmp := restoreswap.RestoreJournalTempPath(LiveDBPath(f.s.dataDir))
	writeFiles(t, tmp)
	if err := os.Chmod(f.s.dataDir, 0o500); err != nil { // nothing in it can be removed
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(f.s.dataDir, 0o700) })
	if err := f.s.SweepBackupTemps(); err == nil {
		t.Fatal("the sweep said nothing about a file it couldn't remove")
	}
	left := f.s.Facts().TempsLeft
	if left == nil || left.Why != "HOPS couldn't remove the temporary files an interrupted restore left in "+
		"its data folder (HOPS isn't allowed to use a file in its data folder). They take room but change nothing; HOPS "+
		"tries again when it next starts. If this stays, "+plainerr.DataFolderCheck {
		t.Fatalf("the fact: %+v", left)
	}
	if err := os.Chmod(f.s.dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SweepBackupTemps(); err != nil || f.s.Facts().TempsLeft != nil || there(tmp) {
		t.Fatalf("a sweep that worked: %v, %+v", err, f.s.Facts().TempsLeft)
	}
}
