package discovery

import (
	"slices"
	"strings"
	"testing"
)

// Task 161 (H2): a scan's warnings are saved with it, so its results page
// still says them after HOPS restarts (a new orchestrator over the same
// store); an older scan says its warnings may be missing; a warning that
// couldn't be saved, or saved warnings that can't be read, are said.
func TestScanWarningsKeptAfterRestart(t *testing.T) {
	o, store, svc := newLimitsOrchestrator(t)
	sc, err := store.CreateScan("w1", "192.0.2.0/24", "light", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetScanState(sc.ID, StateComplete, ""); err != nil {
		t.Fatal(err)
	}
	o.addWarning(sc.ID, "Apple TVs and printers may be missing.")
	o.addWarning(sc.ID, "Apple TVs and printers may be missing.") // once
	o.addWarning(sc.ID, "Some names may be missing.")

	restarted := NewOrchestrator(store, svc)
	t.Cleanup(restarted.Stop)
	sc, _ = store.GetScan(sc.ID)
	if got := restarted.SavedWarnings(sc); !slices.Equal(got, []string{"Apple TVs and printers may be missing.", "Some names may be missing."}) {
		t.Errorf("after a restart: %q", got)
	}

	// A scan made before warnings were kept: said, once it has finished.
	if _, err := store.db.Exec(`UPDATE scans SET keeps_warnings = 0 WHERE id = ?`, sc.ID); err != nil {
		t.Fatal(err)
	}
	sc, _ = store.GetScan(sc.ID)
	if got := restarted.SavedWarnings(sc); !slices.Contains(got, WarningsOlderScan) {
		t.Errorf("older scan: %q", got)
	}

	// Deleted with the scan.
	if err := store.DeleteScan(sc.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM scan_warnings WHERE scan_id = ?`, sc.ID).Scan(&n); err != nil || n != 0 {
		t.Errorf("warnings left after delete: %d %v", n, err)
	}
}

func TestScanWarningsNotSavedSaid(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	sc, err := store.CreateScan("w2", "192.0.2.0/24", "light", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`DROP TABLE scan_warnings`); err != nil {
		t.Fatal(err)
	}
	o.addWarning(sc.ID, "Some names may be missing.")
	got := o.SavedWarnings(sc)
	joined := strings.Join(got, "\n")
	for _, want := range []string{"Some names may be missing.", WarningsNotSaved, "couldn't read the warnings saved with this scan"} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings lack %q: %q", want, got)
		}
	}
}
