package discovery

import (
	"testing"
)

// Task 119 fix round 1: a scan can be cancelled from the moment it is
// started, before its worker has looked at anything; it ends cancelled, never complete.
func TestCancelWhilePendingHolds(t *testing.T) {
	o, _ := newLimitsOrchestrator(t)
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
