package discovery

import (
	"context"
	"net/http"
	"testing"
	"time"
)

// Task 9.11, A11-09: a scan with more addresses than HOPS may ask the name server about at once asks for their names at
// the shared pace (HomeDNSPacer), so a Pi-hole doesn't refuse HOPS's computer for the rest of the minute; it is given the
// time that needs, up to a limit. A smaller scan asks at once, as before.
func TestReverseNamesAreAskedAtThePaceOfABigScan(t *testing.T) {
	oldL, oldP := lookupAddr, HomeDNSPacer
	t.Cleanup(func() { lookupAddr, HomeDNSPacer = oldL, oldP })
	lookupAddr = func(context.Context, string) ([]string, error) { return []string{"made-up.example.lan."}, nil }
	hosts := make([]string, ptrUnpaced+1)
	for i := range hosts {
		hosts[i] = "192.0.2.1"
	}
	HomeDNSPacer = NewDNSPacer(5000)
	if failed, _, _ := bulkReverseDNS(context.Background(), hosts[:ptrUnpaced], newPassiveHints()); failed != 0 || !HomeDNSPacer.next.IsZero() {
		t.Errorf("%d addresses: %d failed, paced %v; want all asked at once", ptrUnpaced, failed, !HomeDNSPacer.next.IsZero())
	}
	start := time.Now()
	failed, _, _ := bulkReverseDNS(context.Background(), hosts, newPassiveHints())
	if want := start.Add(time.Duration(len(hosts)) * HomeDNSPacer.interval); failed != 0 || HomeDNSPacer.next.Before(want) {
		t.Errorf("%d addresses: %d failed; the questions weren't each given a place in the shared pace", len(hosts), failed)
	}
	// Time for every one of them at that pace; a very large range stops at the limit, and what wasn't asked is said.
	if got := ptrSweepTime(1022); got < 1022*time.Second/DNSQueriesPerSecond || got > ptrSweepMax {
		t.Errorf("a /22 may take %v", got)
	}
	if ptrSweepTime(254) != 4*time.Second || ptrSweepTime(65534) != ptrSweepMax {
		t.Errorf("a /24 may take %v, a /16 %v", ptrSweepTime(254), ptrSweepTime(65534))
	}
}

// Task 9.11, A11-11: a scan learns its addresses' names from the reverse questions alone (it never asks the name server for
// its whole list), and a site whose page names nothing is listed under that name.
func TestAScanNamesAnAddressFromTheReverseLookup(t *testing.T) {
	old := lookupAddr
	t.Cleanup(func() { lookupAddr = old })
	lookupAddr = func(_ context.Context, ip string) ([]string, error) {
		if ip != "127.0.0.1" {
			t.Errorf("asked the name of %s, not in the scan", ip)
		}
		return []string{"workshop.example.lan."}, nil
	}
	port := loopSite(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<html><body>x</body></html>"))
	}))
	o, _ := newLimitsOrchestrator(t)
	scanID := startTestScan(t, o, ScanParams{Ranges: "127.0.0.1/32", Intensity: IntensityLight})
	hints := o.runPassivePrelude(context.Background(), scanID, newHostAllowlist([]string{"127.0.0.1"}))
	o.probeHost(context.Background(), scanID, "127.0.0.1", []int{port}, hints, nil)
	rows := sinkResults(t, o)
	if len(rows) != 1 || rows[0].HostName != "workshop.example.lan" || rows[0].Port != port {
		t.Errorf("rows = %+v, want one named workshop.example.lan", rows)
	}
}
