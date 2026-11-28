package api

import (
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// Task 199: the safety backup before an upgrade that couldn't be made is a
// sticky notice that names the upgrade, says the next start tries again, and
// where to restart HOPS (a later Create Backup wouldn't make up for it).
func TestUpgradeBackupFailedNotice(t *testing.T) {
	at := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	for trigger, names := range map[string]string{
		"pre-upgrade-to-3.2.1": "The safety backup before the upgrade to 3.2.1 failed",
		// Older names on disk read with the one name (owner, 2026-11-28).
		database.PreLayoutUpgradeReason: "The safety backup before the upgrade to 3.2 failed",
		database.PreV3MigrationReason:   "The safety backup before the upgrade to HOPS 3 failed",
	} {
		n := backupProblemWords(database.BackupProblem{Kind: database.ProblemBackupFailed, Trigger: trigger, At: at, Reason: "the disk is full"})
		for _, want := range []string{names, "the disk is full", "tries again each time it starts", "Settings › Global settings", "Restart HOPS"} {
			if !strings.Contains(n.Text, want) {
				t.Errorf("%s: %q lacks %q", trigger, n.Text, want)
			}
		}
		if strings.Contains(n.Text, "Create Backup") {
			t.Errorf("%s: %q points at Create Backup, which doesn't make the upgrade's backup", trigger, n.Text)
		}
		if !n.Sticky {
			t.Errorf("%s: not sticky", trigger)
		}
		if _, ok := dismissibleBackupNotice(n.ID); ok {
			t.Errorf("%s: dismissible", trigger)
		}
	}
	if got := backupRefusedWhat("pre-upgrade-to-3.2.1"); got != "The safety backup before the upgrade to 3.2.1" {
		t.Errorf("refused: %q", got)
	}
}

// Task 199: what HOPS couldn't read or record about the version that last ran
// is a notice the admin can dismiss.
func TestVersionNoteNotice(t *testing.T) {
	at := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	reason := "HOPS couldn't read which HOPS last used this data (the file is damaged), so it treated this start as an upgrade and made a safety backup first, pinned in Settings › Backups"
	n := backupProblemNotice(database.BackupProblem{Kind: database.ProblemVersionNote, At: at, Reason: reason})
	if !strings.HasPrefix(n.Text, reason+" (") || !strings.HasSuffix(n.Text, ").") {
		t.Fatalf("text %q", n.Text)
	}
	if strings.Contains(n.Text, "A backup problem") {
		t.Fatalf("generic words: %q", n.Text)
	}
	if kind, ok := dismissibleBackupNotice(n.ID); !ok || kind != database.ProblemVersionNote {
		t.Fatalf("not dismissible: %q", n.ID)
	}
}
