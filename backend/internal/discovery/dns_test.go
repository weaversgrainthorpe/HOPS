package discovery

import (
	"context"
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
