package discovery

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// runLoopbackScan runs a scan over the given loopback targets and waits for it
// to reach a terminal state. Loopback only: nothing goes onto the LAN.
func runLoopbackScan(t *testing.T, o *Orchestrator, store *Store, id, targets, intensity string) {
	t.Helper()
	if _, err := store.CreateScan(id, targets, intensity, "", "", 0); err != nil {
		t.Fatal(err)
	}
	if !o.Reserve() {
		t.Fatal("reserve")
	}
	o.Submit(id)
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		sc, _ := store.GetScan(id)
		if sc != nil && sc.State != StatePending && sc.State != StateRunning {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("scan did not finish")
}

func TestSpecificForScanCompilesOnce(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	var calls atomic.Int32
	o.registry.loadUser = func() ([]Detector, []string) {
		calls.Add(1)
		return nil, []string{`Detector "user/x" was skipped: boom`}
	}
	runLoopbackScan(t, o, store, "once", "127.0.0.1,127.0.0.2,127.0.0.3", IntensityLight)
	if n := calls.Load(); n != 1 {
		t.Fatalf("detector loader called %d times for a 3-host scan, want 1", n)
	}
	dets, warns := o.registry.SpecificForScan()
	if len(dets) == 0 || len(warns) != 1 {
		t.Fatalf("SpecificForScan: %d detectors, warnings %q", len(dets), warns)
	}
}

func TestScanSurfacesBrokenDetectorWarning(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	d := baseUD()
	d.ID = "user/x"
	d.Enabled = true
	d.BodyContains = []string{"hello world"}
	if err := store.CreateDetector(d); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`UPDATE user_detectors SET body_patterns = '["("]' WHERE id = 'user/x'`); err != nil {
		t.Fatal(err)
	}
	// Even a passive-only scan reports it: the set is loaded at scan start.
	runLoopbackScan(t, o, store, "broken", "127.0.0.1", IntensityPassive)
	ws := o.Warnings("broken")
	if !hasWarning(ws, `Detector "user/x" was skipped`) {
		t.Fatalf("warnings = %q, want the skipped-detector warning", ws)
	}
	if strings.Count(strings.Join(ws, "\n"), "was skipped") != 1 {
		t.Errorf("warning repeated: %q", ws)
	}
}
