package discovery

import (
	"context"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"
)

// The names of a scan's addresses, by a reverse (PTR) question for each. It
// slots into the passive prelude and is enrichment only (it feeds
// PassiveHints via putHostname).
//
// Scans no longer guess app names under a home domain (Task 110): it made
// scans much slower and found almost nothing an address scan doesn't. Sites
// from a file (fileaddrs.go) covers names behind a reverse proxy.

const (
	ptrPerHostTimeout = 500 * time.Millisecond
	ptrConcurrency    = 32
	// ptrUnpaced: this many addresses' names are asked for at once; those of
	// a scan of more, at the shared pace (HomeDNSPacer), as Pi-hole refuses a
	// computer that asks over 1,000 questions a minute.
	ptrUnpaced  = 512
	ptrSweepMax = 2 * time.Minute // the most the names of the largest ranges may take
)

// lookupAddr is the reverse lookup used by the PTR sweep (a var for tests).
var lookupAddr = func(ctx context.Context, host string) ([]string, error) {
	return (&net.Resolver{}).LookupAddr(ctx, host)
}

// enrichDNSForHosts asks for the scan's addresses' names. It returns the
// warning for those that couldn't be looked up (nil when none): a passive
// source never fails a scan.
func enrichDNSForHosts(ctx context.Context, allow hostAllowlist, hints *PassiveHints) *scanfacts.Warning {
	if hints == nil || len(allow) == 0 {
		return nil
	}
	failed, total, firstErr := bulkReverseDNS(ctx, allowHostList(allow), hints)
	if failed == 0 {
		return nil
	}
	slog.Warn("discovery: reverse DNS failed for some addresses", "component", "discovery", "failed", failed, "total", total, "error", firstErr)
	return &scanfacts.Warning{Kind: scanfacts.WarnNamesMissing, Count: failed, Total: total}
}

// ptrSweepTime is how long the names of n addresses may take: time to ask for
// every one of them at the pace used, and a little over, at most ptrSweepMax.
// What wasn't asked then is said (WarnNamesMissing).
func ptrSweepTime(n int) time.Duration {
	if n <= ptrUnpaced {
		return 4 * time.Second
	}
	return min(time.Duration(n)*time.Second/DNSQueriesPerSecond+4*time.Second, ptrSweepMax)
}

// bulkReverseDNS resolves every IP in hosts to a hostname via the
// system resolver, capped at ptrConcurrency in-flight queries. Cheap;
// runs through the OS so /etc/resolv.conf + systemd-resolved routing
// domains "just work". Results land in hints via putHostname (which
// sanitises annotation noise like "name [mac]").
func bulkReverseDNS(ctx context.Context, hosts []string, hints *PassiveHints) (failed, total int, firstErr error) {
	if len(hosts) == 0 {
		return 0, 0, nil
	}
	var mu sync.Mutex
	fail := func(err error) {
		mu.Lock()
		failed++
		if firstErr == nil {
			firstErr = err
		}
		mu.Unlock()
	}
	sem := make(chan struct{}, ptrConcurrency)
	var wg sync.WaitGroup
	for i, h := range hosts {
		if len(hosts) > ptrUnpaced {
			_ = HomeDNSPacer.Wait(ctx) // its only error is ctx's, seen next
		}
		if ctx.Err() != nil {
			// Out of time: the rest were never looked up.
			for range hosts[i:] {
				fail(fmt.Errorf("ran out of time: %w", ctx.Err()))
			}
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(host string) {
			defer wg.Done()
			defer func() { <-sem }()
			rctx, rcancel := context.WithTimeout(ctx, ptrPerHostTimeout)
			defer rcancel()
			names, err := lookupAddr(rctx, host)
			if err != nil {
				// "No such name" is a real answer: the host has no PTR.
				var dnsErr *net.DNSError
				if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
					return
				}
				fail(err)
				return
			}
			if len(names) == 0 {
				return
			}
			hints.putHostname(host, names[0])
		}(h)
	}
	wg.Wait()
	return failed, len(hosts), firstErr
}

// allowHostList is the scan's addresses in order, so a sweep cut short leaves
// out the same ones every time.
func allowHostList(allow hostAllowlist) []string {
	out := make([]string, 0, len(allow))
	for h := range allow {
		out = append(out, h)
	}
	slices.SortFunc(out, func(a, b string) int {
		x, _ := netip.ParseAddr(a)
		y, _ := netip.ParseAddr(b)
		return x.Compare(y)
	})
	return out
}
