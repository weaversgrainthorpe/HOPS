package discovery

import (
	"context"
	"fmt"
	"net"
	"net/netip"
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

// The shared pacer keeps HOPS under Pi-hole's default 1,000 queries a minute.
func TestHomeDNSPacerUnderPiholeLimit(t *testing.T) {
	if DNSQueriesPerSecond*60 >= 1000 {
		t.Fatalf("%d a second is %d a minute, not under 1,000", DNSQueriesPerSecond, DNSQueriesPerSecond*60)
	}
	if HomeDNSPacer.interval != time.Second/DNSQueriesPerSecond {
		t.Fatalf("HomeDNSPacer interval %v", HomeDNSPacer.interval)
	}
}

// F1: the file lookups are paced by DNS questions, not names. A real-speed
// pacer and a fake DNS server that counts every question: each name asks two
// (IPv4 and IPv6), and no one-second window holds more than
// DNSQueriesPerSecond questions.
func TestFileLookupsPacedByQuestion(t *testing.T) {
	old, oldQ := fileDNSPacer, fileQuery
	t.Cleanup(func() { fileDNSPacer, fileQuery = old, oldQ })
	fileDNSPacer = NewDNSPacer(DNSQueriesPerSecond)
	var (
		mu    sync.Mutex
		times []time.Time
		kinds = map[string]int{}
	)
	fileQuery = func(_ context.Context, network, host string) ([]netip.Addr, error) {
		mu.Lock()
		times = append(times, time.Now())
		kinds[network]++
		mu.Unlock()
		if network == "ip4" {
			return []netip.Addr{netip.MustParseAddr("10.0.0.9")}, nil
		}
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	const names = 12 // 24 questions: more than one second's worth
	var addrs []FileAddress
	for i := range names {
		addrs = append(addrs, FileAddress{Host: fmt.Sprintf("n%d.example.com", i)})
	}
	res := KeepHome(context.Background(), addrs, func(ctx context.Context, n string) ([]net.IP, error) {
		got, err := fileResolve(ctx, n)
		var ips []net.IP
		for _, a := range got {
			ips = append(ips, net.IP(a.AsSlice()))
		}
		return ips, err
	})
	if len(res.Kept) != names {
		t.Fatalf("kept %d of %d (an IPv4 answer must keep a name even when its IPv6 question finds nothing)", len(res.Kept), names)
	}
	if kinds["ip4"] != names || kinds["ip6"] != names {
		t.Fatalf("questions %v, want %d IPv4 and %d IPv6", kinds, names, names)
	}
	// Slack of one for timer jitter at the window's edges.
	for i := range times {
		in := 0
		for j := range times {
			if d := times[j].Sub(times[i]); d >= 0 && d < time.Second-30*time.Millisecond {
				in++
			}
		}
		if in > DNSQueriesPerSecond {
			t.Fatalf("%d DNS questions within one second, want at most %d", in, DNSQueriesPerSecond)
		}
	}
}
