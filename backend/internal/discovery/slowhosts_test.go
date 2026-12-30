package discovery

import (
	"context"
	"errors"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

// Task 119: the scan's warning names the machines it ran out of time on,
// and Diagnostics has a line per machine that ran out of time or whose
// ports stopped answering.

func TestOutOfTimeWarningNamesTheAddresses(t *testing.T) {
	tail := ""
	cases := []struct {
		hosts []string
		want  string
	}{
		{nil, ""},
		{[]string{"192.168.1.13"}, "HOPS ran out of time checking 192.168.1.13, so it may not have recognised every app on it." + tail},
		{[]string{"192.168.1.8", "192.168.1.13"}, "HOPS ran out of time checking 192.168.1.8 and 192.168.1.13, so it may not have recognised every app on them." + tail},
		{[]string{"192.168.1.1", "192.168.1.2", "192.168.1.3"}, "HOPS ran out of time checking 192.168.1.1, 192.168.1.2 and 192.168.1.3, so it may not have recognised every app on them." + tail},
		{[]string{"192.168.1.1", "192.168.1.2", "192.168.1.3", "192.168.1.4", "192.168.1.5"},
			"HOPS ran out of time checking 192.168.1.1, 192.168.1.2, 192.168.1.3, 192.168.1.4 and 192.168.1.5, so it may not have recognised every app on them." + tail},
		{[]string{"192.168.1.1", "192.168.1.2", "192.168.1.3", "192.168.1.4", "192.168.1.5", "192.168.1.6", "192.168.1.7"},
			"HOPS ran out of time checking 192.168.1.1, 192.168.1.2, 192.168.1.3, 192.168.1.4, 192.168.1.5 and 2 more, so it may not have recognised every app on them." + tail},
	}
	for _, c := range cases {
		if got := OutOfTimeWarning(c.hosts); got != c.want {
			t.Errorf("%v:\n got %q\nwant %q", c.hosts, got, c.want)
		}
	}
	// Only the machines that ran out of time are named (the page's words, from the tables): store
	// TestTheLatestScanNamesTheMachinesItRanOutOfTimeOn.
}

func TestSlowHostFactLines(t *testing.T) {
	cases := []struct {
		h    scanfacts.SlowHost
		want []string
	}{
		{scanfacts.SlowHost{Host: "192.168.1.13", HostName: "qnap.lan", Stopped: scanfacts.SlowStoppedChecks, Ports: []int{443, 8080}}, []string{
			"192.168.1.13 (qnap.lan): HOPS ran out of time before every app check had run, so an app here may be listed under a general name.",
			"Port 443 stopped answering, so HOPS stopped asking it for more pages, and an app on it may be listed under a general name.",
			"Port 8080 stopped answering, so HOPS stopped asking it for more pages, and an app on it may be listed under a general name.",
		}},
		{scanfacts.SlowHost{Host: "192.168.1.8", Ports: []int{80}}, []string{
			"192.168.1.8: Port 80 stopped answering, so HOPS stopped asking it for more pages, and an app on it may be listed under a general name.",
		}},
		{scanfacts.SlowHost{Host: "192.168.1.9", Stopped: scanfacts.SlowStoppedPorts}, []string{
			"192.168.1.9: HOPS ran out of time before it had tried every port, so a page here may be missing, and an app here may be listed under a general name.",
		}},
	}
	for _, c := range cases {
		if got := SlowHostFactLines(c.h); !slices.Equal(got, c.want) {
			t.Errorf("%+v:\n got %q\nwant %q", c.h, got, c.want)
		}
	}
}

// A machine whose port stopped answering, though it had time, gets a
// record with that port (no warning); one that can't be saved is a warning.
func TestProbeSavesPortsThatStoppedAnswering(t *testing.T) {
	ps := newPathServer(t, neutralPage, hang)
	o, _ := newLimitsOrchestrator(t)
	o.requestTimeout = testRequestTimeout
	o.hostBudget = 15 * testRequestTimeout
	st := startTestScan(t, o, ScanParams{Ranges: "127.0.0.1", Intensity: IntensityLight})
	var dets []Detector
	for _, p := range []string{"/a", "/b", "/c", "/d", "/e", "/f"} {
		dets = append(dets, httpFingerprintDetector{id: "test" + p, name: "X", ports: []int{ps.port}, paths: []string{p}, bodyContains: []string{"never"}})
	}
	o.probeHostAs(context.Background(), st, "127.0.0.1", []int{ps.port}, nil, dets, nil)
	// It had time (Stopped ""), so the scan's out-of-time warning doesn't name it.
	got := sinkSlow(t, o)
	if h, ok := got["127.0.0.1"]; len(got) != 1 || !ok || h.Stopped != "" || !slices.Equal(h.Ports, []int{ps.port}) {
		t.Fatalf("slow = %+v", got)
	}

	st2 := startTestScan(t, o, ScanParams{Ranges: "127.0.0.1", Intensity: IntensityLight})
	sinkOf(t, o).failWrites = errors.New("disk I/O error")
	o.probeHostAs(context.Background(), st2, "127.0.0.1", []int{ps.port}, nil, dets, nil)
	if w := o.Warnings(st2); !hasWarning(w, scanfacts.WarnSlowHostNotSaved) {
		t.Errorf("warnings = %+v, want the not-saved warning", w)
	}
}

// Task 9.13, A13-11: a machine whose time ran out only while its page's icon was fetched had every app check run, so
// nothing says it ran out of time before they had.
func TestTimeUsedUpByAnIconIsNotSaidAsAppChecksCut(t *testing.T) {
	const page = `<html><head><title>x</title><link rel="icon" href="/slow.png"></head><body>SAMPLE app</body></html>`
	ps := newPathServer(t, page, hang)
	o, _ := newLimitsOrchestrator(t)
	o.requestTimeout = 5 * time.Second
	o.hostBudget = 500 * time.Millisecond
	st := startTestScan(t, o, ScanParams{Ranges: "127.0.0.1", Intensity: IntensityLight})
	ran := &atomic.Int32{}
	det := countingDetector{Detector: httpFingerprintDetector{id: "test/app", name: "Sample app", ports: []int{ps.port}, bodyContains: []string{"SAMPLE"}}, ran: ran}
	start := time.Now()
	o.probeHostAs(context.Background(), st, "127.0.0.1", []int{ps.port}, nil, []Detector{det}, nil)
	if rows := sinkResults(t, o); len(rows) != 1 || rows[0].Detector != "test/app" || ran.Load() != 1 || time.Since(start) < o.hostBudget {
		t.Fatalf("rows = %+v after %v, want the app found and the time used up by its icon", rows, time.Since(start))
	}
	if slow := sinkSlow(t, o); len(slow) != 0 {
		t.Errorf("slow machines = %+v, want none: every app check had run", slow)
	}
}
