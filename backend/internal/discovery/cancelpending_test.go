package discovery

import (
	"testing"
)

// Task 119 fix round 1: a scan can be cancelled from the moment it is
// started, before its worker has looked at anything; it ends cancelled, never complete.
func TestCancelWhilePendingHolds(t *testing.T) {
	o, _, _ := newLimitsOrchestrator(t)
	run, err := o.StartScan(ScanParams{Ranges: "127.0.0.1", Intensity: IntensityLight})
	if err != nil {
		t.Fatal(err)
	}
	if !o.CancelRun(run.Token) {
		t.Fatal("Cancel found no worker for a scan just started")
	}
	o.wg.Wait()
	if d := sinkOf(t, o).snapshot(); d.token != run.Token || d.state != StateCancelled || d.end.State != StateCancelled {
		t.Fatalf("scan = %s %+v; want cancelled", d.state, d.end)
	}
	// Its worker has gone: nothing to cancel, and nothing works on it.
	if o.CancelRun(run.Token) || o.RunNow(run.Token).Working {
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

// A scan that finishes between a request's read and its settle is never
// overwritten: the old copy is refreshed to what the scan is now.
func TestSettleStuckNeverOverwritesAFinishedScan(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	if _, err := store.CreateScan("race", "127.0.0.1", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	_ = store.SetScanState("race", StateRunning, "")
	old, _ := store.GetScan("race")                   // the request's read: running
	_ = store.SetScanState("race", StateComplete, "") // the worker finishes, then goes
	settled, err := o.SettleStuck(old)
	if err != nil || settled {
		t.Fatalf("settled = %v, %v", settled, err)
	}
	if old.State != StateComplete {
		t.Errorf("the old copy says %s, want complete (re-read)", old.State)
	}
	if now, _ := store.GetScan("race"); now.State != StateComplete || now.ErrorMessage != "" {
		t.Fatalf("stored = %+v, want complete", now)
	}
	if changed, err := store.FailIfUnfinished("race", "x"); changed || err != nil {
		t.Fatalf("FailIfUnfinished on a complete scan = %v, %v", changed, err)
	}
}
