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
}

// testsOpenNoInternet is HOPS's rule, but an internet address outside this computer is never opened.
func testsOpenNoInternet(a netip.Addr, rule FileZone) FileZone {
	if rule == FileZoneInternet && !a.IsLoopback() {
		return FileZoneNever
	}
	return rule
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
