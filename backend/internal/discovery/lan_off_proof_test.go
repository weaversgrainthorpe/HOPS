package discovery

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// forgetRefusedFrom drops the LAN sends refused since n (a test that reached them on purpose).
func forgetRefusedFrom(n int) {
	lanRefused.Lock()
	defer lanRefused.Unlock()
	lanRefused.sends = lanRefused.sends[:n]
}

// runTestScan runs one scan of a made-up range (TEST-NET-1) to its end, as a test does with no seam of its own.
func runTestScan(t *testing.T, intensity string) []scanfacts.Warning {
	t.Helper()
	o, store, _ := newLimitsOrchestrator(t)
	id := "lan-" + intensity
	if _, err := store.CreateScan(id, "192.0.2.0/30", intensity, "", 0); err != nil {
		t.Fatal(err)
	}
	o.runScan(id)
	return sinkOf(t, o).snapshot().warnings
}

// Decision 5 (Task R3.7b): an untagged test's passive or light scan sends nothing onto the LAN. Every LAN
// question the scan asks goes to a stand-in, and no real sender is reached.
func TestATestScanSendsNothingOntoTheLAN(t *testing.T) {
	for _, intensity := range []string{IntensityPassive, IntensityLight} {
		t.Run(intensity, func(t *testing.T) {
			var mdns, ssdp, snmp, ptr atomic.Int32
			m, s, sn, l := browseMDNS, browseSSDP, snmpSweep, lookupAddr
			t.Cleanup(func() { browseMDNS, browseSSDP, snmpSweep, lookupAddr = m, s, sn, l })
			browseMDNS = func(ctx context.Context, a hostAllowlist) ([]mdnsInstance, error) { mdns.Add(1); return m(ctx, a) }
			browseSSDP = func(ctx context.Context, a hostAllowlist) ([]ssdpDevice, error) { ssdp.Add(1); return s(ctx, a) }
			snmpSweep = func(ctx context.Context, h []string) ([]snmpResult, error) { snmp.Add(1); return sn(ctx, h) }
			lookupAddr = func(ctx context.Context, h string) ([]string, error) { ptr.Add(1); return l(ctx, h) }

			before := len(lanSendsRefused())
			ws := runTestScan(t, intensity)
			if sent := lanSendsRefused()[before:]; len(sent) > 0 {
				t.Fatalf("the scan reached the LAN senders: %v", sent)
			}
			// The scan asked every source, and each one was the stand-in.
			if mdns.Load() != 1 || ssdp.Load() != 1 || snmp.Load() != 1 || ptr.Load() == 0 {
				t.Fatalf("sources asked: mDNS %d, SSDP %d, SNMP %d, names %d; want each asked", mdns.Load(), ssdp.Load(), snmp.Load(), ptr.Load())
			}
			if !hasWarning(ws, scanfacts.WarnMDNSFailed) || !hasWarning(ws, scanfacts.WarnSSDPFailed) {
				t.Fatalf("warnings = %+v, want mDNS and SSDP said off", ws)
			}
		})
	}
}

// Under the stand-ins, the real senders refuse: a scan that used the real mDNS, SSDP and SNMP sources would
// have each of its sends refused and counted (TestMain fails a run that reaches one), never sent.
func TestTheRealLANSendersRefuseInTests(t *testing.T) {
	m, s, sn := browseMDNS, browseSSDP, snmpSweep
	t.Cleanup(func() { browseMDNS, browseSSDP, snmpSweep = m, s, sn })
	browseMDNS, browseSSDP, snmpSweep = browseMDNSForHosts, browseSSDPForHosts, snmpProbeHosts

	before := len(lanSendsRefused())
	t.Cleanup(func() { forgetRefusedFrom(before) }) // reached on purpose here
	ws := runTestScan(t, IntensityPassive)
	sent := lanSendsRefused()[before:]
	for _, want := range []string{"mDNS question", "SSDP search", "SNMP question to 192.0.2."} {
		if !slices.ContainsFunc(sent, func(s string) bool { return strings.HasPrefix(s, want) }) {
			t.Errorf("refused sends = %v, want one starting %q", sent, want)
		}
	}
	for _, kind := range []string{scanfacts.WarnMDNSFailed, scanfacts.WarnSSDPFailed, scanfacts.WarnSNMPPartial} {
		if !hasWarning(ws, kind) {
			t.Errorf("warnings = %+v, want %s (the refusal said, never silent)", ws, kind)
		}
	}
}
