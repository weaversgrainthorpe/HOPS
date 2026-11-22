package discovery

import (
	"testing"
)

// Task 119 fix round 1: a scan can be cancelled from the moment it is
// submitted, while it is still pending; it ends cancelled, never complete.
func TestCancelWhilePendingHolds(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	if _, err := store.CreateScan("pend", "127.0.0.1", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	if !o.Reserve() {
		t.Fatal("reserve")
	}
	o.Submit("pend")
	if !o.Cancel("pend") {
		t.Fatal("Cancel found no worker for a scan just submitted")
	}
	o.wg.Wait()
	sc, err := store.GetScan("pend")
	if err != nil || sc.State != StateCancelled {
		t.Fatalf("scan = %+v, %v; want cancelled", sc, err)
	}
	// Its worker has gone: nothing to cancel, and it isn't live.
	if o.Cancel("pend") || o.Live("pend") {
		t.Fatal("a finished scan still has a worker")
	}
}

// A scan left running with no worker is marked failed with why; one with a
// worker, or a finished one, is left alone.
func TestSettleStuck(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	for _, id := range []string{"stuck", "done"} {
		if _, err := store.CreateScan(id, "127.0.0.1", IntensityLight, "", 0); err != nil {
			t.Fatal(err)
		}
	}
	_ = store.SetScanState("stuck", StateRunning, "")
	_ = store.SetScanState("done", StateComplete, "")

	// Reserved, no worker yet: may be about to run, so not marked.
	if !o.Reserve() {
		t.Fatal("reserve")
	}
	sc, _ := store.GetScan("stuck")
	if ok, err := o.SettleStuck(sc); ok || err != nil {
		t.Fatalf("settled while the slot was reserved: %v %v", ok, err)
	}
	o.Release()

	if ok, err := o.SettleStuck(sc); !ok || err != nil || sc.State != StateFailed {
		t.Fatalf("settle = %v %v, scan %+v", ok, err, sc)
	}
	if got, _ := store.GetScan("stuck"); got.State != StateFailed || got.ErrorMessage != StuckScanReason {
		t.Fatalf("stored = %+v", got)
	}
	done, _ := store.GetScan("done")
	if ok, _ := o.SettleStuck(done); ok {
		t.Fatal("a finished scan was marked")
	}
}
