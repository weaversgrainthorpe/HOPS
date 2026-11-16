package discovery

import (
	"strings"
	"testing"
)

// Task 32: a scan left pending (created, its worker not yet started) or
// running when HOPS stopped has no worker after the restart. Start marks
// each failed with a plain reason the scan list shows, instead of leaving it
// pending or running for ever; finished scans are left alone.
func TestStartFailsScansARestartInterrupted(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	for _, id := range []string{"s-pending", "s-running", "s-done", "s-cancelled"} {
		if _, err := store.CreateScan(id, "192.0.2.0/24", "light", "", "", 1); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SetScanState("s-running", StateRunning, ""); err != nil {
		t.Fatal(err)
	}
	if err := store.SetScanState("s-done", StateComplete, ""); err != nil {
		t.Fatal(err)
	}
	if err := store.SetScanState("s-cancelled", StateCancelled, "cancelled by you"); err != nil {
		t.Fatal(err)
	}

	o.Start()

	if p := o.StartProblem(); p != "" {
		t.Fatalf("StartProblem = %q", p)
	}
	for id, want := range map[string]string{"s-pending": StateFailed, "s-running": StateFailed, "s-done": StateComplete, "s-cancelled": StateCancelled} {
		sc, err := store.GetScan(id)
		if err != nil {
			t.Fatal(err)
		}
		if sc.State != want {
			t.Errorf("%s: state %q, want %q", id, sc.State, want)
		}
		if want == StateFailed {
			if sc.ErrorMessage != "HOPS restarted before this scan finished. Start it again." || sc.FinishedAt == "" {
				t.Errorf("%s: reason %q, finished %v", id, sc.ErrorMessage, sc.FinishedAt)
			}
		} else if strings.Contains(sc.ErrorMessage, "restarted") {
			t.Errorf("%s: a finished scan was given the restart reason", id)
		}
	}
}

// If the marking itself fails, the scan list is told (StartProblem), not
// only the log.
func TestStartProblemWhenScansCantBeMarked(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	if _, err := store.db.Exec(`DROP TABLE scans`); err != nil {
		t.Fatal(err)
	}
	o.Start()
	if p := o.StartProblem(); !strings.Contains(p, "couldn't check for scans that a restart interrupted") {
		t.Fatalf("StartProblem = %q", p)
	}
}
