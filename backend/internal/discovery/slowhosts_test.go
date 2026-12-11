package discovery

import (
	"context"
	"errors"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"slices"
	"strings"
	"testing"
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
	// Only the machines that ran out of time are named: a port that stopped
	// answering alone is said in Diagnostics.
	w := ScanOutOfTimeWarning([]*SlowHost{{Host: "192.168.1.13", OutOfTime: true}, {Host: "192.168.1.20", StoppedPorts: []int{8080}}})
	if !strings.Contains(w, "checking 192.168.1.13,") || strings.Contains(w, "192.168.1.20") {
		t.Errorf("warning = %q", w)
	}
}

func TestSlowHostLines(t *testing.T) {
	cases := []struct {
		h    SlowHost
		want []string
	}{
		{SlowHost{Host: "192.168.1.13", Hostname: "qnap.lan", OutOfTime: true, StoppedPorts: []int{443, 8080}}, []string{
			"192.168.1.13 (qnap.lan): HOPS ran out of time before every app check had run, so an app here may be listed under a general name.",
			"Port 443 stopped answering, so HOPS stopped asking it for more pages, and an app on it may be listed under a general name.",
			"Port 8080 stopped answering, so HOPS stopped asking it for more pages, and an app on it may be listed under a general name.",
		}},
		{SlowHost{Host: "192.168.1.8", StoppedPorts: []int{80}}, []string{
			"192.168.1.8: Port 80 stopped answering, so HOPS stopped asking it for more pages, and an app on it may be listed under a general name.",
		}},
		{SlowHost{Host: "192.168.1.9", OutOfTime: true, BeforePorts: true}, []string{
			"192.168.1.9: HOPS ran out of time before it had tried every port, so a page here may be missing, and an app here may be listed under a general name.",
		}},
	}
	for _, c := range cases {
		if got := SlowHostLines(&c.h); !slices.Equal(got, c.want) {
			t.Errorf("%+v:\n got %q\nwant %q", c.h, got, c.want)
		}
	}
}

// An old scan's slow machines (the old store's read side, until 3.7b) are
// kept per scan, listed by address with their lines, and deleted with the
// scan. A second save replacing the first is the tables' now (phase 3.7a a9):
// store's TestASlowMachineSavedAgainIsReplaced.
func TestSlowHostsAreSavedPerScan(t *testing.T) {
	_, store, _ := newLimitsOrchestrator(t)
	for _, id := range []string{"a", "b"} {
		if _, err := store.CreateScan(id, "192.168.1.0/24", IntensityLight, "", 0); err != nil {
			t.Fatal(err)
		}
	}
	for _, h := range []*SlowHost{
		{ScanID: "a", Host: "192.168.1.13", Hostname: "qnap.lan", OutOfTime: true, StoppedPorts: []int{8080}},
		{ScanID: "b", Host: "192.168.1.2", OutOfTime: true},
		{ScanID: "a", Host: "192.168.1.8", OutOfTime: true, StoppedPorts: []int{80}},
	} {
		if err := store.seedSlowHost(h); err != nil {
			t.Fatal(err)
		}
	}
	got, err := store.ListSlowHosts("a")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Host != "192.168.1.8" || !got[0].OutOfTime || got[1].Host != "192.168.1.13" ||
		!slices.Equal(got[1].StoppedPorts, []int{8080}) || len(got[1].Lines) != 2 || !strings.HasPrefix(got[1].Lines[0], "192.168.1.13 (qnap.lan): ") {
		t.Fatalf("a = %+v", got)
	}
	if err := store.DeleteScan("a"); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.ListSlowHosts("a"); len(got) != 0 {
		t.Fatalf("after delete = %+v", got)
	}
	if got, _ := store.ListSlowHosts("b"); len(got) != 1 {
		t.Fatalf("b = %+v", got)
	}
}

// A machine whose port stopped answering, though it had time, gets a
// record with that port (no warning); one that can't be saved is a warning.
func TestProbeSavesPortsThatStoppedAnswering(t *testing.T) {
	ps := newPathServer(t, neutralPage, hang)
	o, store, _ := newLimitsOrchestrator(t)
	o.requestTimeout = testRequestTimeout
	o.hostBudget = 15 * testRequestTimeout
	if _, err := store.CreateScan("st", "127.0.0.1", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	startRunIn(t, o, "st")
	var dets []Detector
	for _, p := range []string{"/a", "/b", "/c", "/d", "/e", "/f"} {
		dets = append(dets, httpFingerprintDetector{id: "test" + p, name: "X", ports: []int{ps.port}, paths: []string{p}, bodyContains: []string{"never"}})
	}
	o.probeHostAs(context.Background(), "st", "127.0.0.1", []int{ps.port}, nil, dets, nil)
	// It had time (Stopped ""), so the scan's out-of-time warning doesn't name it.
	got := sinkSlow(t, o)
	if h, ok := got["127.0.0.1"]; len(got) != 1 || !ok || h.Stopped != "" || !slices.Equal(h.Ports, []int{ps.port}) {
		t.Fatalf("slow = %+v", got)
	}

	if _, err := store.CreateScan("st2", "127.0.0.1", IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	startRunIn(t, o, "st2")
	sinkOf(t, o).failWrites = errors.New("disk I/O error")
	o.probeHostAs(context.Background(), "st2", "127.0.0.1", []int{ps.port}, nil, dets, nil)
	if w := o.Warnings("st2"); !hasWarning(w, scanfacts.WarnSlowHostNotSaved) {
		t.Errorf("warnings = %+v, want the not-saved warning", w)
	}
}
