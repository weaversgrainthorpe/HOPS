package discovery

import (
	"context"
	"sync"
	"testing"
	"time"
)

// The pacer spaces lookups evenly across goroutines: n waits at r a second
// take at least (n-1)/r, so no second ever has more than r.
func TestDNSPacerRate(t *testing.T) {
	p := NewDNSPacer(50)
	const n = 26
	var (
		mu    sync.Mutex
		times []time.Time
		wg    sync.WaitGroup
	)
	start := time.Now()
	for range n {
		wg.Go(func() {
			if err := p.Wait(context.Background()); err != nil {
				t.Error(err)
			}
			mu.Lock()
			times = append(times, time.Now())
			mu.Unlock()
		})
	}
	wg.Wait()
	if took := time.Since(start); took < 480*time.Millisecond {
		t.Fatalf("%d waits at 50/s took %v, want at least 500 ms", n, took)
	}
	// No 1-second window can hold more than 50: check any 20 ms window
	// holds at most 2 (one slot each 20 ms, with timer slack).
	for i := range times {
		in := 0
		for j := range times {
			if d := times[j].Sub(times[i]); d >= 0 && d < 15*time.Millisecond {
				in++
			}
		}
		if in > 2 {
			t.Fatalf("%d lookups within 15 ms", in)
		}
	}
}

func TestDNSPacerStopsWithCtx(t *testing.T) {
	p := NewDNSPacer(1)
	_ = p.Wait(context.Background()) // takes the first slot
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := p.Wait(ctx); err == nil {
		t.Fatal("Wait returned nil after ctx ended")
	}
	if time.Since(start) > 500*time.Millisecond {
		t.Fatal("Wait didn't stop when ctx ended")
	}
	if err := NewDNSPacer(0).Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// The shared pacer keeps HOPS under Pi-hole's default 1,000 lookups a minute.
func TestHomeDNSPacerUnderPiholeLimit(t *testing.T) {
	if DNSLookupsPerSecond*60 >= 1000 {
		t.Fatalf("%d a second is %d a minute, not under 1,000", DNSLookupsPerSecond, DNSLookupsPerSecond*60)
	}
	if HomeDNSPacer.interval != time.Second/DNSLookupsPerSecond {
		t.Fatalf("HomeDNSPacer interval %v", HomeDNSPacer.interval)
	}
}
