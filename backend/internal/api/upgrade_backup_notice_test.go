package api

import (
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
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
		store.BackupBeforeUpgrade: "The safety backup before the upgrade failed",
	} {
		n := backupProblemWords(store.BackupProblem{Kind: database.ProblemUpgradeBackupFailed, Trigger: trigger, At: hopstime.Stamp(at), Reason: "the disk is full"})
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
	}
	if got := backupRefusedWhat(store.BackupBeforeUpgrade); got != "The safety backup before the upgrade" {
		t.Errorf("refused: %q", got)
	}
}

// Review 1, I2: the upgrade's failed safety backup and a failed start-up backup at the same second are two
// notices with two ids (the page lists notices by id, and a repeated id breaks the list).
func TestUpgradeAndStartupFailuresHaveDistinctIDs(t *testing.T) {
	at := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	a := backupProblemNotice(store.BackupProblem{Kind: database.ProblemUpgradeBackupFailed, Trigger: "pre-upgrade-to-3.2.1", At: hopstime.Stamp(at), Reason: "the disk is full"})
	b := backupProblemNotice(store.BackupProblem{Kind: database.ProblemBackupFailed, Trigger: "startup", At: hopstime.Stamp(at), Reason: "the disk is full"})
	if a.ID == b.ID {
		t.Fatalf("one id for both: %q", a.ID)
	}
	if !a.Sticky {
		t.Error("the upgrade failure isn't sticky")
	}
}
