package discovery

import (
	"context"
	"slices"
	"testing"
)

// Task 8.35: the first step of every kind of scan listens for devices that announce themselves, and it also sends each
// address one question (SNMP). While it asks, the scan says both, in Help's own words for Listen only.
func TestTheListeningStepSaysThatItAsksToo(t *testing.T) {
	old := snmpSweep
	t.Cleanup(func() { snmpSweep = old })
	for _, kind := range []string{IntensityPassive, IntensityLight, IntensityFull} {
		o, _ := newLimitsOrchestrator(t)
		var said []string
		snmpSweep = func(_ context.Context, ips []string) ([]snmpResult, error) {
			o.phaseMu.RLock()
			defer o.phaseMu.RUnlock()
			for _, phase := range o.phase {
				said = append(said, phase)
			}
			if !slices.Contains(ips, "127.0.0.1") {
				t.Errorf("%s: asked %q, want the scan's own address too", kind, ips)
			}
			return nil, nil
		}
		scanToEnd(t, o, ScanParams{Ranges: "127.0.0.1", Intensity: kind})
		if want := []string{"Listening for devices that announce themselves, and asking each address one simple question…"}; !slices.Equal(said, want) {
			t.Errorf("%s: %q, want %q", kind, said, want)
		}
	}
}
