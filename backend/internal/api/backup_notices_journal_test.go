package api

import (
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

func TestBackupProblemNotice_JournalMode(t *testing.T) {
	n := backupProblemNotice(store.BackupProblem{Kind: database.ProblemJournalMode, At: hopstime.Stamp(time.Now()),
		Reason: "the database is using journal mode \"delete\" instead of WAL (data folder /x)"})
	if n.Level != "warning" || !n.Sticky {
		t.Errorf("want a sticky warning, got %+v", n)
	}
	if !strings.Contains(n.Text, "delete") || strings.HasPrefix(n.Text, "A backup problem") {
		t.Errorf("text should be its own wording naming the mode: %q", n.Text)
	}
}

// Task 154: the app icons' start-up step (a failed re-sort, or Other apps that can't be used) is a
// sticky warning for the admin, in its own words.
func TestBackupProblemNotice_AppIcons(t *testing.T) {
	n := backupProblemNotice(store.BackupProblem{Kind: database.ProblemAppIcons, At: hopstime.Stamp(time.Now()),
		Reason: "HOPS couldn't sort its app icons into categories when it started (disk full)"})
	if n.Level != "warning" || !n.Sticky {
		t.Errorf("want a sticky warning, got %+v", n)
	}
	if !strings.HasPrefix(n.Text, "HOPS couldn't sort its app icons") || !strings.Contains(n.Text, "disk full") {
		t.Errorf("text = %q", n.Text)
	}
}
