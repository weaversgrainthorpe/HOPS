package discovery

import (
	"context"
	"sync"
	"time"
)

// DNSLookupsPerSecond is how many name lookups HOPS asks the home DNS server
// for each second, across every lookup that goes through the shared pacer: at
// most 900 a minute, under Pi-hole's default limit of 1,000 a minute per
// client.
const DNSLookupsPerSecond = 15

// DNSPacer spaces name lookups out evenly, so a burst never goes over its
// rate. It is safe for many goroutines at once.
type DNSPacer struct {
	mu       sync.Mutex
	interval time.Duration // 0: no pacing
	next     time.Time
}

// NewDNSPacer paces lookups to at most perSecond a second; perSecond <= 0
// means no pacing.
func NewDNSPacer(perSecond int) *DNSPacer {
	p := &DNSPacer{}
	if perSecond > 0 {
		p.interval = time.Second / time.Duration(perSecond)
	}
	return p
}

// Wait blocks until the caller may make one lookup. It returns ctx's error,
// without the lookup, when ctx ends first.
func (p *DNSPacer) Wait(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if p == nil || p.interval <= 0 {
		return nil
	}
	p.mu.Lock()
	now := time.Now()
	if p.next.Before(now) {
		p.next = now
	}
	slot := p.next
	p.next = slot.Add(p.interval)
	p.mu.Unlock()

	d := time.Until(slot)
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// HomeDNSPacer is the one pacer every home-DNS lookup in discovery shares
// (the home-domain step, its catch-all check, and names read from a file), so
// together they stay under DNSLookupsPerSecond.
var HomeDNSPacer = NewDNSPacer(DNSLookupsPerSecond)

// forwardDNSPacer is the pacer the home-domain step waits on (a var so tests
// can swap it).
var forwardDNSPacer interface {
	Wait(context.Context) error
} = HomeDNSPacer
