//go:build dev

package discovery

import (
	"net/netip"
	"strings"
	"sync/atomic"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
)

// fileOnlyThisComputer: --status-loopback-only is on.
var fileOnlyThisComputer atomic.Bool

// FileChecksOnlyOnThisComputer makes every file check look up and open
// nothing but this computer (--status-loopback-only, the e2e server's flag): a
// test run must send nothing out, and a file the e2e checks holds outside
// addresses. Each one is listed, saying why (never silently left out).
func FileChecksOnlyOnThisComputer() { fileOnlyThisComputer.Store(true) }

// isLocalhost reports whether host is the name localhost.
func isLocalhost(host string) bool {
	return strings.EqualFold(strings.TrimSuffix(host, "."), "localhost")
}

// testBuildRefuses reports whether a file check must not look up or open
// host: with the switch on, anything but localhost and this computer's own
// (loopback) addresses.
func testBuildRefuses(host string) bool {
	if !fileOnlyThisComputer.Load() || isLocalhost(host) {
		return false
	}
	a, ok := netguard.ParseIP(host)
	return !ok || !a.IsLoopback()
}

// testBuildAnswer is localhost's address with the switch on, answered here, so
// not even localhost is asked of a DNS server.
func testBuildAnswer(host string) ([]netip.Addr, bool) {
	if fileOnlyThisComputer.Load() && isLocalhost(host) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, true
	}
	return nil, false
}

// testBuildOpensThisComputer: with the switch on, a file check opens this computer (127.x, ::1, localhost), the
// only computer it opens then: the e2e's sites listen there. Off (HOPS, and every test build without the flag), it
// never does (phase 3.7c d6, D6).
func testBuildOpensThisComputer() bool { return fileOnlyThisComputer.Load() }

// FileChecksAreOnlyOnThisComputer reports whether the switch is on.
func FileChecksAreOnlyOnThisComputer() bool { return fileOnlyThisComputer.Load() }
