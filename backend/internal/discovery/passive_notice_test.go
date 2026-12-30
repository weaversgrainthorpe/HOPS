package discovery

import (
	"context"
	"errors"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// hasWarning: ws holds a warning of kind (with any values).
func hasWarning(ws []scanfacts.Warning, kind string) bool { return countKind(ws, kind) > 0 }

// countKind is how many of ws are of kind.
func countKind(ws []scanfacts.Warning, kind string) int {
	n := 0
	for _, w := range ws {
		if w.Kind == kind {
			n++
		}
	}
	return n
}

// savedWarnings are the warnings o wrote into the tables for its latest scan.
func savedWarnings(t *testing.T, o *Orchestrator) []scanfacts.Warning {
	t.Helper()
	return sinkOf(t, o).snapshot().warnings
}

// mDNS / SSDP listen loops: a read deadline or a finished context ends the
// listen normally; any other socket error is a failure, not "nothing found".
func TestListenReadErr(t *testing.T) {
	timeout := &net.OpError{Op: "read", Err: os.ErrDeadlineExceeded}
	if err := listenReadErr(context.Background(), timeout); err != nil {
		t.Errorf("timeout: %v, want nil", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := listenReadErr(ctx, errors.New("closed")); err != nil {
		t.Errorf("ctx done: %v, want nil", err)
	}
	if err := listenReadErr(context.Background(), errors.New("boom")); err == nil {
		t.Error("socket error: nil, want an error")
	}
}

// Reverse DNS: "no such name" is a real answer; any other failure is counted
// and surfaced.
func TestBulkReverseDNS_ReportsFailures(t *testing.T) {
	old := lookupAddr
	t.Cleanup(func() { lookupAddr = old })
	lookupAddr = func(_ context.Context, host string) ([]string, error) {
		switch host {
		case "10.0.0.1":
			return []string{"nas.lan."}, nil
		case "10.0.0.2":
			return nil, &net.DNSError{Err: "no such host", IsNotFound: true}
		default:
			return nil, &net.DNSError{Err: "i/o timeout", IsTimeout: true}
		}
	}
	hints := newPassiveHints()
	failed, total, firstErr := bulkReverseDNS(context.Background(), []string{"10.0.0.1", "10.0.0.2", "10.0.0.3"}, hints)
	if failed != 1 || total != 3 || firstErr == nil {
		t.Fatalf("failed=%d total=%d err=%v, want 1 of 3 with an error", failed, total, firstErr)
	}
}

func TestEnrichDNS_ReverseFailuresBecomeWarning(t *testing.T) {
	oldL := lookupAddr
	t.Cleanup(func() { lookupAddr = oldL })
	lookupAddr = func(context.Context, string) ([]string, error) {
		return nil, &net.DNSError{Err: "server misbehaving"}
	}
	names := enrichDNSForHosts(context.Background(), newHostAllowlist([]string{"10.0.0.7"}), newPassiveHints())
	if want := (scanfacts.Warning{Kind: scanfacts.WarnNamesMissing, Count: 1, Total: 1}); names == nil || *names != want {
		t.Fatalf("names warning = %+v, want the reverse-DNS failure %+v", names, want)
	}
}

func TestSNMPProbeHosts_ReportsUnprobedHosts(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := snmpProbeHosts(ctx, []string{"10.0.0.1", "10.0.0.2"})
	if err == nil || !strings.Contains(err.Error(), "2 of 2") {
		t.Fatalf("err = %v, want '2 of 2' hosts not probed", err)
	}
}

func TestSNMPProbeHosts_ReportsSendErrors(t *testing.T) {
	old := dialUDP
	t.Cleanup(func() { dialUDP = old })
	dialUDP = func(string, *net.UDPAddr, *net.UDPAddr) (*net.UDPConn, error) {
		return nil, errors.New("network is unreachable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := snmpProbeHosts(ctx, []string{"10.0.0.1"})
	if err == nil || !strings.Contains(err.Error(), "network is unreachable") {
		t.Fatalf("err = %v, want the send error", err)
	}
}

// descriptionServer answers every request with status and body, as a device's description; its address.
func descriptionServer(t *testing.T, status int, body string) string {
	return descriptionServerAt(t, "127.0.0.1", status, body)
}

// descriptionServerAt is descriptionServer at another address of this computer: each device has its own.
func descriptionServerAt(t *testing.T, ip string, status int, body string) string {
	t.Helper()
	port := loopSiteAt(t, ip, 0, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	return "http://" + net.JoinHostPort(ip, strconv.Itoa(port))
}

// SSDP: a device that answered but whose description couldn't be read is
// reported; readable ones are still returned.
func TestFetchSSDPDevices_ReportsUnreadable(t *testing.T) {
	good := descriptionServer(t, http.StatusOK, `<root><device><friendlyName>TV</friendlyName></device></root>`)
	bad := descriptionServerAt(t, "127.0.0.2", http.StatusInternalServerError, `<root><device><friendlyName>Ghost</friendlyName></device></root>`)
	devs, err := fetchSSDPDevices(context.Background(), map[string]string{
		good + "/desc.xml": "127.0.0.1",
		bad + "/desc.xml":  "127.0.0.2",
	})
	if len(devs) != 1 || devs[0].FriendlyName != "TV" {
		t.Errorf("devs = %+v, want just the TV", devs)
	}
	if err == nil || !strings.Contains(err.Error(), "1 of 2") {
		t.Errorf("err = %v, want '1 of 2' unreadable", err)
	}
}

// Task 161 (L5): mDNS questions that couldn't all be sent, and more SSDP
// devices than HOPS asks about, are each said as a scan warning.
func TestPassivePartialSaid(t *testing.T) {
	oldM, oldS, oldSn := browseMDNS, browseSSDP, snmpSweep
	t.Cleanup(func() { browseMDNS, browseSSDP, snmpSweep = oldM, oldS, oldSn })
	browseMDNS = func(context.Context, hostAllowlist) ([]mdnsInstance, error) {
		return nil, &partialSendError{unsent: 3, total: 9, err: errors.New("network is unreachable")}
	}
	browseSSDP = func(context.Context, hostAllowlist) ([]ssdpDevice, error) { return nil, &ssdpCapError{} }
	snmpSweep = func(context.Context, []string) ([]snmpResult, error) { return nil, nil }
	o := NewOrchestrator(newRecordSink(), nil)
	o.runPassivePrelude(context.Background(), "p1", newHostAllowlist(nil))
	got := o.Warnings("p1")
	for _, want := range []scanfacts.Warning{
		{Kind: scanfacts.WarnMDNSPartial, Count: 3, Total: 9, Detail: plainerr.Reason(errors.New("network is unreachable"))},
		{Kind: scanfacts.WarnSSDPCapped, Count: 64},
	} {
		if !slices.Contains(got, want) {
			t.Errorf("warnings lack %+v:\n%+v", want, got)
		}
	}
}

// Task 7.30: a scan whose every source answered warns of nothing, on every kind of computer: nothing it never uses (such as
// the computer's own list of the devices it talked to) is asked for, or said to be missing.
func TestAScanWithNothingMissingWarnsOfNothing(t *testing.T) {
	m, s, sn, l := browseMDNS, browseSSDP, snmpSweep, lookupAddr
	t.Cleanup(func() { browseMDNS, browseSSDP, snmpSweep, lookupAddr = m, s, sn, l })
	browseMDNS = func(context.Context, hostAllowlist) ([]mdnsInstance, error) {
		return []mdnsInstance{{Host: "192.0.2.1", Instance: "Speaker"}}, nil
	}
	browseSSDP = func(context.Context, hostAllowlist) ([]ssdpDevice, error) { return nil, nil }
	snmpSweep = func(context.Context, []string) ([]snmpResult, error) { return nil, nil }
	lookupAddr = func(context.Context, string) ([]string, error) { return []string{"made-up.example.lan."}, nil }
	o := NewOrchestrator(newRecordSink(), nil)
	hints := o.runPassivePrelude(context.Background(), "q1", newHostAllowlist([]string{"192.0.2.1"}))
	if hints.Hostname("192.0.2.1") == "" {
		t.Error("the device's name wasn't learnt: the sources weren't asked")
	}
	if ws := o.Warnings("q1"); len(ws) != 0 {
		t.Errorf("warnings = %+v, want none", ws)
	}
}

// Smart TVs and media players: questions that couldn't be sent, more devices than HOPS asks, and a failure of
// the same browse are each their own warning.
func TestPassiveSSDPPartialSaid(t *testing.T) {
	oldM, oldS, oldSn := browseMDNS, browseSSDP, snmpSweep
	t.Cleanup(func() { browseMDNS, browseSSDP, snmpSweep = oldM, oldS, oldSn })
	unreachable, unreadable := errors.New("network is unreachable"), errors.New("1 of 2 couldn't be read")
	browseMDNS = func(context.Context, hostAllowlist) ([]mdnsInstance, error) { return nil, nil }
	browseSSDP = func(context.Context, hostAllowlist) ([]ssdpDevice, error) {
		return nil, &partialSendError{unsent: 2, total: 5, err: unreachable, also: &ssdpCapError{err: unreadable}}
	}
	snmpSweep = func(context.Context, []string) ([]snmpResult, error) { return nil, nil }
	o := NewOrchestrator(newRecordSink(), nil)
	o.runPassivePrelude(context.Background(), "p1", newHostAllowlist(nil))
	got := o.Warnings("p1")
	for _, want := range []scanfacts.Warning{
		{Kind: scanfacts.WarnSSDPPartial, Count: 2, Total: 5, Detail: plainerr.Reason(unreachable)},
		{Kind: scanfacts.WarnSSDPCapped, Count: 64},
		{Kind: scanfacts.WarnSSDPFailed, Detail: plainerr.Reason(unreadable)},
	} {
		if !slices.Contains(got, want) {
			t.Errorf("warnings lack %+v:\n%+v", want, got)
		}
	}
}
