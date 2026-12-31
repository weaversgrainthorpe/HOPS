package discovery

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"
)

// Task 9.13, A13-01: a machine whose firewall drops what it doesn't let in (Windows Firewall, ufw) gives no answer at
// all on its closed ports, so each try lasts the whole time per port.

// firstSilentPort starts the ports that never answer in these tests: none of them is ever connected to.
const firstSilentPort = 60000

// withSilentPorts makes every port from firstSilentPort one that never answers, and answers n of them.
func withSilentPorts(t *testing.T, n int) []int {
	t.Helper()
	old := tcpConnectProbe
	t.Cleanup(func() { tcpConnectProbe = old })
	tcpConnectProbe = func(ctx context.Context, host string, port int, timeout time.Duration) bool {
		if port < firstSilentPort {
			return old(ctx, host, port, timeout)
		}
		select {
		case <-time.After(timeout):
		case <-ctx.Done():
		}
		return false
	}
	ports := make([]int, n)
	for i := range ports {
		ports[i] = firstSilentPort + i
	}
	return ports
}

// A Thorough scan's port count, all silent: 15 rounds of 8 last as long as the machine's whole time for its app checks.
const thoroughPorts = 120

// Nothing is open: there is no app to recognise, so the scan doesn't say it ran out of time on the machine.
func TestAMachineWithNothingOpenIsNeverOutOfTime(t *testing.T) {
	silent := withSilentPorts(t, thoroughPorts)
	o, _ := newLimitsOrchestrator(t)
	o.requestTimeout = 20 * time.Millisecond
	o.hostBudget = 15 * o.requestTimeout
	scan := startTestScan(t, o, ScanParams{Ranges: "127.0.0.1", Intensity: IntensityFull})
	if hit, open := o.probeHostAs(context.Background(), scan, "127.0.0.1", silent, nil, nil, nil); hit || len(open) != 0 {
		t.Fatalf("hit=%v open=%v, want nothing open", hit, open)
	}
	if slow := sinkSlow(t, o); len(slow) != 0 {
		t.Errorf("slow machines = %+v, want none: nothing was open", slow)
	}
}

// One port is open behind such a firewall: its page is read and its app checks run, whichever place it has in the list.
func TestSilentPortsLeaveTimeForTheAppChecks(t *testing.T) {
	ps := newPathServer(t, neutralPage, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/about" {
			fmt.Fprint(w, "<html><title>x</title>SAMPLE app</html>")
			return
		}
		http.NotFound(w, r)
	})
	silent := withSilentPorts(t, thoroughPorts)
	dets := []Detector{httpFingerprintDetector{id: "test/app", name: "Sample app", ports: []int{ps.port}, paths: []string{"/about"}, bodyContains: []string{"SAMPLE"}}}
	for name, ports := range map[string][]int{
		"tried first": append([]int{ps.port}, silent...),
		"tried last":  append(append([]int(nil), silent...), ps.port),
	} {
		o, _ := newLimitsOrchestrator(t)
		o.requestTimeout = testRequestTimeout / 2
		o.hostBudget = 15 * o.requestTimeout
		scan := startTestScan(t, o, ScanParams{Ranges: "127.0.0.1", Intensity: IntensityFull})
		o.probeHostAs(context.Background(), scan, "127.0.0.1", ports, nil, dets, nil)
		if rows := sinkResults(t, o); len(rows) != 1 || rows[0].Detector != "test/app" {
			t.Errorf("%s: rows = %+v, want the app recognised", name, rows)
		}
		if slow := sinkSlow(t, o); len(slow) != 0 {
			t.Errorf("%s: slow machines = %+v, want none", name, slow)
		}
	}
}
