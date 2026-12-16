package store

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// restoreStagingFiles are what a restore stopped while it was being got ready leaves in the data folder: the staged
// file it unpacks (hops.db.restore-pending.tmp, StageRestore) and what SQLite keeps beside it.
func restoreStagingFiles(s *BackupService) []string {
	tmp := s.PendingRestorePath() + ".tmp"
	return []string{tmp, tmp + "-journal", tmp + "-wal", tmp + "-shm"}
}

func writeFiles(t *testing.T, files ...string) {
	t.Helper()
	for _, f := range files {
		if err := os.WriteFile(f, []byte("left"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func there(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// Phase 3.12 b6a4: the start's sweep removes what a stopped restore's staging left in the data folder (HOPS's own
// files, never used again: the next staging starts over), when no restore is waiting; a restore that waits
// (hops.db.restore-pending) is never touched.
func TestTheStartSweepRemovesAStoppedRestoresStagingFiles(t *testing.T) {
	f := newBackupFixture(t)
	staging := restoreStagingFiles(f.s)
	writeFiles(t, staging...)
	if err := f.s.SweepBackupTemps(); err != nil {
		t.Fatal(err)
	}
	for _, p := range staging {
		if there(p) {
			t.Errorf("%s is still there", filepath.Base(p))
		}
	}
	if f.s.Facts().TempsLeft != nil {
		t.Fatalf("a sweep that removed them all: %+v", f.s.Facts().TempsLeft)
	}
}

func TestTheStartSweepNeverTouchesARestoreThatWaits(t *testing.T) {
	f := newBackupFixture(t)
	pending := f.s.PendingRestorePath()
	writeFiles(t, pending, pending+"-wal")
	staging := restoreStagingFiles(f.s)
	writeFiles(t, staging...)
	if err := f.s.SweepBackupTemps(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{pending, pending + "-wal"} {
		if raw, err := os.ReadFile(p); err != nil || string(raw) != "left" {
			t.Fatalf("the restore that waits: %s %q %v", filepath.Base(p), raw, err)
		}
	}
	for _, p := range staging {
		if !there(p) {
			t.Errorf("%s was removed while a restore waits", filepath.Base(p))
		}
	}
}

// What the sweep couldn't remove of a stopped restore's staging is the backups' fact (Settings › Backups and a notice
// say it), in plain words naming the data folder; the next sweep that removes them clears it.
func TestRestoreStagingFilesTheSweepCouldntRemoveAreAFact(t *testing.T) {
	f := newBackupFixture(t)
	staging := restoreStagingFiles(f.s)
	writeFiles(t, staging[0])
	if err := os.Chmod(f.s.dataDir, 0o500); err != nil { // nothing in it can be removed
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(f.s.dataDir, 0o700) })
	if err := f.s.SweepBackupTemps(); err == nil {
		t.Fatal("the sweep said nothing about a file it couldn't remove")
	}
	left := f.s.Facts().TempsLeft
	if left == nil || left.At == 0 || left.Why != "HOPS couldn't remove the temporary files an interrupted restore left in "+
		"its data folder (HOPS isn't allowed to use a file in its data folder). They take room but change nothing; HOPS "+
		"tries again when it next starts. If this stays, "+plainerr.DataFolderCheck {
		t.Fatalf("the fact: %+v", left)
	}
	if err := os.Chmod(f.s.dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SweepBackupTemps(); err != nil || f.s.Facts().TempsLeft != nil || there(staging[0]) {
		t.Fatalf("a sweep that worked: %v, %+v", err, f.s.Facts().TempsLeft)
	}
}
