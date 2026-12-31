package discovery

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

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
	pending := map[string]string{descriptionServer(t, 500, "no") + "/dev.xml": "127.0.0.1"}
	for _, ip := range []string{"127.0.0.2", "127.0.0.3", "127.0.0.4", "127.0.0.5", "127.0.0.6", "127.0.0.7"} {
		pending[descriptionServerAt(t, ip, 200, `<root><device><friendlyName>TV</friendlyName></device></root>`)+"/dev.xml"] = ip
	}
	got := preludeWith(t, context.Background(), "192.0.2.1", func(ctx context.Context, _ hostAllowlist) ([]ssdpDevice, error) {
		return fetchSSDPDevices(ctx, pending)
	}, nil)
	if want := (scanfacts.Warning{Kind: scanfacts.WarnSSDPUnread, Count: 1, Total: 7}); len(got) != 1 || got[0] != want {
		t.Errorf("warnings = %+v, want only %+v", got, want)
	}
}

// Task 9.13, A13-05: the question printers and switches answer has time for every address of the 2 home networks a scan
// may cover, though none answers, and the addresses are asked in order, so no scan leaves out others than the last did.
func TestEveryAddressOfALargerRangeIsAsked(t *testing.T) {
	// The names are looked up by a stand-in: their pace, which keeps to a home DNS server's limit, isn't waited for.
	oldP := HomeDNSPacer
	t.Cleanup(func() { HomeDNSPacer = oldP })
	HomeDNSPacer = NewDNSPacer(1_000_000)
	ask := func(ranges string) (ips []string, rounds float64) {
		preludeWith(t, context.Background(), ranges, nil, func(ctx context.Context, hosts []string) ([]snmpResult, error) {
			end, ok := ctx.Deadline()
			if !ok {
				t.Fatal("the question has no time limit")
			}
			ips, rounds = hosts, float64(time.Until(end))/float64(snmpPerHostTimeout)
			return nil, nil
		})
		return ips, rounds
	}
	for _, ranges := range []string{"192.0.2.0/24", "192.0.2.0/24, 198.51.100.0/24", "10.9.0.0/21"} {
		ips, rounds := ask(ranges)
		if need := float64(len(ips)) / snmpAtOnce; rounds < need {
			t.Errorf("%s: time for %.1f rounds of %d addresses, want %.1f for its %d", ranges, rounds, snmpAtOnce, need, len(ips))
		}
	}
	// The largest range a scan can have doesn't hold it up for the 25 minutes asking it all would take.
	ips, rounds := ask("10.9.0.0/16")
	if waits := time.Duration(rounds * float64(snmpPerHostTimeout)); waits > time.Minute {
		t.Errorf("a /16 is asked for %v, want a minute at most", waits)
	}
	if len(ips) != 65534 || ips[0] != "10.9.0.1" || ips[9] != "10.9.0.10" || ips[65533] != "10.9.255.254" {
		t.Errorf("%d addresses, from %q: not in order", len(ips), ips[:10])
	}
}

// What wasn't asked for want of time is said with its numbers, apart from what couldn't be sent, which keeps its own.
func TestAddressesNotAskedAreCounted(t *testing.T) {
	ended, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	got := preludeWith(t, context.Background(), "192.0.2.0/24", nil, func(_ context.Context, hosts []string) ([]snmpResult, error) {
		return snmpProbeHosts(ended, hosts)
	})
	if want := (scanfacts.Warning{Kind: scanfacts.WarnSNMPNotAsked, Count: 254, Total: 254}); len(got) != 1 || got[0] != want {
		t.Errorf("warnings = %+v, want only %+v", got, want)
	}

	// Both: 1 couldn't be sent to, and the time ended with the rest still to ask.
	old := dialUDP
	t.Cleanup(func() { dialUDP = old })
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer stop()
	dialUDP = func(string, *net.UDPAddr, *net.UDPAddr) (*net.UDPConn, error) {
		<-ctx.Done()
		return nil, errors.New("network is unreachable")
	}
	got = preludeWith(t, context.Background(), "192.0.2.0/24", nil, func(_ context.Context, hosts []string) ([]snmpResult, error) {
		return snmpProbeHosts(ctx, hosts)
	})
	if len(got) != 2 || got[0] != (scanfacts.Warning{Kind: scanfacts.WarnSNMPNotAsked, Count: 190, Total: 254}) ||
		got[1].Kind != scanfacts.WarnSNMPPartial {
		t.Errorf("warnings = %+v, want 190 of 254 not asked, and the others' failure", got)
	}
}
