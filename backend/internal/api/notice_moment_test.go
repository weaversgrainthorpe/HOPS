package api

import (
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/status"
)

// A notice whose text names a moment in the server's clock also carries the
// moment (RFC 3339, UTC) and the exact words it replaces, so the page shows it
// in the viewer's own time zone and date style (Task 71).
func TestNoticesCarryTheirMoment(t *testing.T) {
	at := time.Date(2026, 11, 18, 14, 2, 33, 0, time.FixedZone("X", 3*3600))
	wantAt := "2026-11-18T11:02:33Z"

	r := &Router{}
	r.SetStatusHealth(func() status.Health {
		return status.Health{SaveError: "database is locked", SaveErrorAt: at, Took: time.Second, Interval: 5 * time.Minute}
	})
	got := r.statusNotices(at)
	if len(got) != 1 {
		t.Fatalf("status notices: %+v", got)
	}
	if got[0].At != wantAt || got[0].AtText == "" || !strings.Contains(got[0].Text, "since "+got[0].AtText+":") {
		t.Errorf("status notice moment: at %q, atText %q, text %q", got[0].At, got[0].AtText, got[0].Text)
	}

	kinds := []string{database.ProblemBackupFailed, database.ProblemRotationFailed, database.ProblemRestoreFailed,
		database.ProblemCeilingDeleted, database.ProblemRestoreRecovered, database.ProblemRestoreImages, database.ProblemJournalMode, "something-new"}
	for _, k := range kinds {
		n := backupProblemNotice(database.BackupProblem{Kind: k, At: at, Trigger: "startup", Reason: "why it happened"})
		if n.At != wantAt || n.AtText == "" || !strings.Contains(n.Text, n.AtText) {
			t.Errorf("%s: at %q, atText %q, text %q", k, n.At, n.AtText, n.Text)
		}
	}
}
