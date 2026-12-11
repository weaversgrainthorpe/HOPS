package discovery

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/settings/settingstest"
	_ "modernc.org/sqlite"
)

func newLimitsOrchestrator(t *testing.T) (*Orchestrator, *settingstest.Reader) {
	t.Helper()
	svc := settingstest.New()
	o := NewOrchestrator(newRecordSink(), svc)
	t.Cleanup(o.Stop)
	restrictProbes(t, o) // no port where a real service on this machine may listen (probeports_test.go)
	return o, svc
}

// The limits are GUI settings (registered definitions with sane
// defaults and bounds), and they are enforced.
func TestScanLimitsAreSettingsWithSaneDefaults(t *testing.T) {
	want := map[string][3]int{ // default, min, max
		settings.KeyDiscoveryMaxParallelProbes:  {128, 1, 1024},
		settings.KeyDiscoveryPerHostTimeoutSecs: {1, 1, 60},
		settings.KeyDiscoveryMaxScanMinutes:     {30, 1, 240},
	}
	found := 0
	for _, d := range settings.Definitions {
		w, ok := want[d.Key]
		if !ok {
			continue
		}
		found++
		if d.Default != strconv.Itoa(w[0]) || d.Min != w[1] || d.Max != w[2] {
			t.Errorf("%s: default=%s min=%d max=%d, want %v", d.Key, d.Default, d.Min, d.Max, w)
		}
	}
	if found != len(want) {
		t.Fatalf("found %d of %d discovery limit settings", found, len(want))
	}
}

func TestOneScanAtATime(t *testing.T) {
	o, _ := newLimitsOrchestrator(t)
	if !o.Reserve() {
		t.Fatal("first Reserve refused")
	}
	if o.Reserve() {
		t.Fatal("second Reserve allowed while a scan holds the slot")
	}
	o.Release()
	if !o.Reserve() {
		t.Fatal("Reserve after Release refused")
	}
	o.Release()
}

func TestScanStopsAtMaxDurationAndSaysSo(t *testing.T) {
	o, svc := newLimitsOrchestrator(t)
	if err := svc.Set(settings.KeyDiscoveryMaxScanMinutes, "1"); err != nil {
		t.Fatal(err)
	}
	o.minute = 50 * time.Millisecond
	// A passive source that takes its whole listen window (as real mDNS does), with no network.
	old := browseMDNS
	browseMDNS = func(ctx context.Context, _ hostAllowlist) ([]mdnsInstance, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	t.Cleanup(func() { browseMDNS = old })
	start := time.Now()
	// Run to its end; the slot is freed when the scan ends (scanToEnd requires both).
	_, d := scanToEnd(t, o, ScanParams{Ranges: "127.0.0.1", Intensity: IntensityPassive})
	if d.state != StateFailed || d.end.Failure != scanfacts.FailTimeLimit || d.end.TimeLimitMinutes != 1 {
		t.Fatalf("scan = %s %+v, want failed at the 1-minute limit", d.state, d.end)
	}
	if el := time.Since(start); el > 10*time.Second {
		t.Errorf("scan ran %v past a 50ms limit", el)
	}
}
