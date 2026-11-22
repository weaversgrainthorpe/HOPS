//go:build dev

package discovery

import "testing"

// The dev build's --test-held-scans: a named scan counts as live, so it is
// never marked as stopped; any other is.
func TestHoldScans(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	HoldScans("live")
	t.Cleanup(func() { devHeldScan = nil })
	for _, id := range []string{"live1", "other"} {
		if _, err := store.CreateScan(id, "127.0.0.1", IntensityLight, "", 0); err != nil {
			t.Fatal(err)
		}
		_ = store.SetScanState(id, StateRunning, "")
	}
	held, _ := store.GetScan("live1")
	if ok, _ := o.SettleStuck(held); ok || !o.Live("live1") {
		t.Fatal("a held scan was marked as stopped")
	}
	other, _ := store.GetScan("other")
	if ok, _ := o.SettleStuck(other); !ok {
		t.Fatal("a scan that isn't held wasn't marked")
	}
}
