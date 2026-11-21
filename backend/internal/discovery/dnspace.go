package discovery

import (
	"context"
	"sync"
	"time"
)

// DNSQueriesPerSecond is how many DNS questions HOPS asks the home DNS server
// each second, across every lookup that goes through the shared pacer: at
// most 900 a minute, under Pi-hole's default limit of 1,000 a minute per
// client. Each question counts on its own: looking up one name asks two (its
// IPv4 and its IPv6 addresses), so that is about 7 names a second.
const DNSQueriesPerSecond = 15

// DNSPacer spaces DNS questions out evenly, so a burst never goes over its
// rate. It is safe for many goroutines at once.
type DNSPacer struct {
	mu       sync.Mutex
	interval time.Duration // 0: no pacing
	next     time.Time
}

// NewDNSPacer paces questions to at most perSecond a second; perSecond <= 0
// means no pacing.
func NewDNSPacer(perSecond int) *DNSPacer {
	p := &DNSPacer{}
	if perSecond > 0 {
		p.interval = time.Second / time.Duration(perSecond)
	}
	return p
}

// Wait blocks until the caller may ask one DNS question. It returns ctx's
// error, without the question, when ctx ends first.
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

// HomeDNSPacer is the one pacer every home-DNS question in discovery shares
// (names read from a file, and the file check), so together they stay under
// DNSQueriesPerSecond.
var HomeDNSPacer = NewDNSPacer(DNSQueriesPerSecond)
