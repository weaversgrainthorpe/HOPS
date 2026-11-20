//go:build dev

package status

import (
	"context"
	"errors"
	"net/netip"
	"strings"
)

var errLoopbackOnly = errors.New("this dev test build checks only addresses on this computer (--status-loopback-only)")

// OnlyLoopback makes every Checker made from now on resolve "localhost" only, to 127.0.0.1: any
// other name is refused before it is looked up, and the tile's status says why (never silently
// nothing). For the test server: a test run must not look up or contact a public site (the
// Sample's status-checked tiles are real public sites). Addresses typed as numbers are not
// looked up, so they are unchanged.
func OnlyLoopback() {
	devLookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		if strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		}
		return nil, errLoopbackOnly
	}
}
