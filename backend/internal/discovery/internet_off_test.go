package discovery

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"testing"
)

// The tests never open anything on the internet (phase 3.7c, c1). A file check opens internet sites (owner
// 2026-12-12), so in these tests every address outside this computer that HOPS's rule puts on the internet is
// one the check never opens (fileZoneOf, set by TestMain). A test that wants an internet site marks a server on
// this computer as one (withInternetAt), so nothing leaves this computer. Test-only.

// keepFileChecksOnThisComputer installs the tests' zone rule (TestMain).
func keepFileChecksOnThisComputer() {
	fileZoneOf = testsOpenNoInternet
	ownNetworksOf = testsOwnNetworks // a check's zones never depend on the machine the tests run on
}

// testsOwnNetworks: in tests, HOPS's computer has only its loopback addresses (unless a test says otherwise:
// withOwnNetworks).
func testsOwnNetworks() ([]net.Addr, error) {
	return []net.Addr{&net.IPNet{IP: net.ParseIP("127.0.0.1"), Mask: net.CIDRMask(8, 32)},
		&net.IPNet{IP: net.ParseIP("::1"), Mask: net.CIDRMask(128, 128)}}, nil
}

// withOwnNetworks makes HOPS's computer have the given interface addresses ("2001:db8:1:2::5/64") for the test.
func withOwnNetworks(t *testing.T, cidrs ...string) {
	t.Helper()
	var addrs []net.Addr
	for _, c := range cidrs {
		ip, n, err := net.ParseCIDR(c)
		if err != nil {
			t.Fatal(err)
		}
		addrs = append(addrs, &net.IPNet{IP: ip, Mask: n.Mask})
	}
	old := ownNetworksOf
	ownNetworksOf = func() ([]net.Addr, error) { return addrs, nil }
	t.Cleanup(func() { ownNetworksOf = old })
}

// testsOpenNoInternet is HOPS's rule, but an internet address outside this computer is never opened, and this
// computer's own addresses (which a file check never opens: phase 3.7c d6, D6) stand for home sites, so the tests'
// servers can listen there. A test of HOPS's own rule for them uses withHOPSRuleForThisComputer.
func testsOpenNoInternet(a netip.Addr, rule FileZone) FileZone {
	switch {
	case rule == FileZoneInternet && !a.IsLoopback():
		return FileZoneNever
	case rule == FileZoneNever && a.IsLoopback():
		return FileZoneHome
	}
	return rule
}

// withHOPSRuleForThisComputer: for the test, this computer's addresses are in HOPS's own zone for them (a file check
// never opens them), and still nothing outside this computer is opened.
func withHOPSRuleForThisComputer(t *testing.T) {
	t.Helper()
	old := fileZoneOf
	fileZoneOf = func(a netip.Addr, rule FileZone) FileZone {
		if a.IsLoopback() {
			return rule
		}
		return old(a, rule)
	}
	t.Cleanup(func() { fileZoneOf = old })
}

// withInternetAt marks the given addresses of this computer as internet ones for the test.
func withInternetAt(t *testing.T, ips ...string) {
	t.Helper()
	marked := map[netip.Addr]bool{}
	for _, s := range ips {
		a := netip.MustParseAddr(s)
		if !a.IsLoopback() {
			t.Fatalf("%s isn't on this computer: tests mark only this computer's addresses as internet ones", s)
		}
		marked[a] = true
	}
	old := fileZoneOf
	fileZoneOf = func(a netip.Addr, rule FileZone) FileZone {
		if marked[a] {
			return FileZoneInternet
		}
		return old(a, rule)
	}
	t.Cleanup(func() { fileZoneOf = old })
}

// loopSiteAt serves h on ip (an address of this computer) at port (0: any free port) and returns its port.
func loopSiteAt(t *testing.T, ip string, port int, h http.Handler) int {
	t.Helper()
	l, err := net.Listen("tcp", net.JoinHostPort(ip, strconv.Itoa(port)))
	if err != nil {
		t.Fatalf("this test needs %s on this computer: %v", ip, err)
	}
	srv := httptest.NewUnstartedServer(h)
	srv.Listener.Close()
	srv.Listener = l
	srv.Start()
	t.Cleanup(srv.Close)
	return l.Addr().(*net.TCPAddr).Port
}
