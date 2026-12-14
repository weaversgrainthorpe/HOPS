//go:build dev

package status

import (
	"context"
	"net/netip"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
)

// errLoopbackOnly is the refusal of every address not on this computer: an address HOPS never contacts, so it is
// netguard.ErrBlocked to errors.Is, and the tile's result is the blocked fact (nothing was contacted).
var errLoopbackOnly error = loopbackOnlyError{}

type loopbackOnlyError struct{}

func (loopbackOnlyError) Error() string {
	return "this dev test build checks only addresses on this computer (--status-loopback-only)"
}

func (loopbackOnlyError) Is(target error) bool { return target == netguard.ErrBlocked }

// OnlyLoopback makes every Checker made from now on contact only this computer: it resolves
// "localhost" only, to 127.0.0.1 (any other name is refused before it is looked up), and an
// address typed as numbers is dialled only when it is this computer's (a loopback address); the
// tile's status says why (never silently nothing). For the test server: a test run must not look
// up or contact a public site (the Sample's status-checked tiles are real public sites), nor any
// other computer. It also lets a look-only test server's checks run (LookOnly).
func OnlyLoopback() {
	devThisComputerOnly = func(a netip.Addr) error {
		if netguard.Normalize(a).IsLoopback() {
			return nil
		}
		return errLoopbackOnly
	}
	devLookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		if strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		}
		return nil, errLoopbackOnly
	}
}

// ChecksRunInLookOnly: this is the e2e's test server (OnlyLoopback was called), whose status checks run although it is
// look-only (Checker.LookOnly), so its badges show their results.
func ChecksRunInLookOnly() bool { return devThisComputerOnly != nil }
