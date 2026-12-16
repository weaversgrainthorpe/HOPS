package database

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
)

// "Isn't there" and "can't look" are different answers (R2, no silent failures). Each place that
// checks for a restore or move-aside file treats only fs.ErrNotExist as absence; any other error
// reaches its caller: the attic sweep's "couldn't be read" list and the log (the move-back's error: restoreswap's
// TestLstatFailureIsNotAbsence).
func TestLstatFailureIsNotAbsence(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "hops.db")
	old := lstatFile
	t.Cleanup(func() { lstatFile = old })
	lstatFile = func(p string) (fs.FileInfo, error) {
		return nil, &fs.PathError{Op: "lstat", Path: p, Err: fs.ErrPermission}
	}

	bm := NewBackupManager(dbPath)
	_, unreadable := bm.keepSetLocked()
	if !strings.Contains(strings.Join(unreadable, "; "), filepath.Base(restoreswap.PendingRestorePath(dbPath))) {
		t.Errorf("attic keep set with an unreadable staged restore: unreadable = %q, want it named", unreadable)
	}

	floor := revisionFloorPath(dbPath)
	if err := os.WriteFile(floor, []byte("7"), 0o600); err != nil {
		t.Fatal(err)
	}
	RaiseFloorFromOutgoing(dbPath)
	if b, _ := os.ReadFile(floor); string(b) != "7" {
		t.Errorf("floor = %q after an unreadable staged restore, want it kept as staged (7)", b)
	}
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Error("created hops.db")
	}

	// Absent really is absent: nothing to move back, nothing named unreadable.
	lstatFile = os.Lstat
	_, unreadable = bm.keepSetLocked()
	if strings.Contains(strings.Join(unreadable, "; "), filepath.Base(restoreswap.PendingRestorePath(dbPath))) {
		t.Errorf("no staged restore, but it is named unreadable: %q", unreadable)
	}
}
