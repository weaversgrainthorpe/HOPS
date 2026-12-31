package discovery

import (
	"slices"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// The ports a test's scans probe. A scan of this computer's own addresses (127.0.0.x) would otherwise probe
// the light and full port lists, the router ports and every built-in detector's ports, where real services on
// the developer's machine may listen (HOPS on 8080, 9001, …). Tests never touch them: every orchestrator a
// test makes (newLimitsOrchestrator) probes no port at all until the test names the ports its own test servers
// listen on (probeOnly). Test-only: nothing here is in HOPS itself.

// testProbePorts is the ports the current test's scans may probe (nil: none).
var testProbePorts []int

// restrictProbes makes o's scans probe only testProbePorts, for the rest of test t: the port lists and the
// router ports are set to them, the built-in detectors declare no port, and your detectors keep only those
// among their ports, as the scan reads them.
func restrictProbes(t *testing.T, o *Orchestrator) {
	t.Helper()
	light, full, gw := lightActivePorts, fullActivePorts, gatewayPorts
	t.Cleanup(func() { lightActivePorts, fullActivePorts, gatewayPorts, testProbePorts = light, full, gw, nil })
	probeOnly(t)
	r := o.registry
	r.bundled = withPortsOnly(r.bundled, nil)
	if load := r.loadUser; load != nil {
		r.loadUser = func() ([]Detector, map[string]bool, []scanfacts.Warning) {
			dets, off, warnings := load()
			return withPortsOnly(dets, testProbePorts), off, warnings
		}
	}
}

// probeOnly lets the current test's scans probe ports (its own test servers' ports), and no other.
func probeOnly(t *testing.T, ports ...int) {
	t.Helper()
	testProbePorts = append([]int(nil), ports...)
	lightActivePorts = append([]int(nil), ports...)
	fullActivePorts = append([]int(nil), ports...)
	gatewayPorts = append([]int(nil), ports...)
}

// withPortsOnly is dets with each detector's ports cut to those in allowed.
func withPortsOnly(dets []Detector, allowed []int) []Detector {
	out := make([]Detector, 0, len(dets))
	for _, d := range dets {
		if h, ok := d.(httpFingerprintDetector); ok {
			var keep []int
			for _, p := range h.ports {
				if slices.Contains(allowed, p) {
					keep = append(keep, p)
				}
			}
			h.ports = keep
			d = h
		}
		out = append(out, d)
	}
	return out
}

// Task 9.13, A13-08: a Thorough scan tries every port a Light one does, and more, whatever detectors are on: a port only
// a switched-off detector names (Syncthing's 8384) is still tried. No port is there twice.
func TestThoroughTriesEveryPortLightDoes(t *testing.T) {
	light, full := portsForIntensity(IntensityLight), portsForIntensity(IntensityFull)
	for _, p := range light {
		if !slices.Contains(full, p) {
			t.Errorf("port %d is tried by a Light scan and not by a Thorough one", p)
		}
	}
	if len(full) <= len(light) {
		t.Errorf("Thorough tries %d ports, Light %d", len(full), len(light))
	}
	seen := map[int]bool{}
	for _, p := range full {
		if seen[p] {
			t.Errorf("port %d is in the list twice", p)
		}
		seen[p] = true
	}
}
