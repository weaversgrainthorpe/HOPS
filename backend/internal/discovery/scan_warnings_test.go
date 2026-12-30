package discovery

import (
	"context"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// What the first step of a scan (runPassivePrelude) warns of.

// preludeWith runs the first step of a scan over ranges with ssdp and snmp as its sources (nil: nothing answers) and
// every other source answering with nothing, and answers what it warned of.
func preludeWith(t *testing.T, ctx context.Context, ranges string, ssdp func(context.Context, hostAllowlist) ([]ssdpDevice, error),
	snmp func(context.Context, []string) ([]snmpResult, error)) []scanfacts.Warning {
	t.Helper()
	oldM, oldS, oldSn := browseMDNS, browseSSDP, snmpSweep
	t.Cleanup(func() { browseMDNS, browseSSDP, snmpSweep = oldM, oldS, oldSn })
	browseMDNS = func(context.Context, hostAllowlist) ([]mdnsInstance, error) { return nil, nil }
	browseSSDP = func(context.Context, hostAllowlist) ([]ssdpDevice, error) { return nil, nil }
	snmpSweep = func(context.Context, []string) ([]snmpResult, error) { return nil, nil }
	if ssdp != nil {
		browseSSDP = ssdp
	}
	if snmp != nil {
		snmpSweep = snmp
	}
	hosts, err := expandTargets(ranges)
	if err != nil {
		t.Fatal(err)
	}
	o := NewOrchestrator(newRecordSink(), nil)
	o.runPassivePrelude(ctx, "w1", newHostAllowlist(hosts))
	return o.Warnings("w1")
}

// Task 9.13, A13-04: 7 smart TVs and media players answer, and one's description can't be read. HOPS did ask, so it says
// how many it couldn't read, never that it couldn't ask for them.
func TestADeviceHOPSCouldntReadIsNotSaidAsNotAsked(t *testing.T) {
	good := descriptionServer(t, 200, `<root><device><friendlyName>TV</friendlyName></device></root>`)
	bad := descriptionServer(t, 500, "no")
	pending := map[string]string{bad + "/dev.xml": "127.0.0.1"}
	for _, n := range []string{"1", "2", "3", "4", "5", "6"} {
		pending[good+"/"+n+".xml"] = "127.0.0.1"
	}
	got := preludeWith(t, context.Background(), "192.0.2.1", func(ctx context.Context, _ hostAllowlist) ([]ssdpDevice, error) {
		return fetchSSDPDevices(ctx, pending)
	}, nil)
	if want := (scanfacts.Warning{Kind: scanfacts.WarnSSDPUnread, Count: 1, Total: 7}); len(got) != 1 || got[0] != want {
		t.Errorf("warnings = %+v, want only %+v", got, want)
	}
}
