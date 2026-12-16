package store

import (
	"context"
	"testing"
	"time"
)

// Phase 3.12 b6d (RULES §5): a test's outcome never depends on the machine's speed. With the test's clock
// (testClock), even a time limit of 1 ns changes nothing for a site that answers: each gets its own outcome (copied,
// the website's own refusal, not a picture), and only the site that never answers is out of time. (With the 300 ms
// limit tests used before, a loaded machine ran out of time while copying sites that had answered.)
func TestTheTestClockNotTheMachineEndsTheTime(t *testing.T) {
	testClock(t)
	was := outsideBudget
	outsideBudget = time.Nanosecond // as if the machine were endlessly slow: the test's clock is used instead
	t.Cleanup(func() { outsideBudget = was })
	f := &fakeFetch{}
	addrs := OutsideAddresses{Icons: []string{"https://ok.example.com/a.png", "https://fail.example.com/b.png",
		"https://text.example.com/c.png", "https://slow.example.com/d.png", "https://ok.example.com/e.png",
		"https://fail.example.com/f.png"}, Backgrounds: []string{"https://ok.example.com/g.jpg"}}
	got, err := CopyOutsideOnce(context.Background(), openTest(t), t.TempDir(), addrs, f.fetch)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = got.Close() })
	for _, c := range []struct{ list, address string }{{"icons", "https://ok.example.com/a.png"},
		{"icons", "https://ok.example.com/e.png"}, {"backgrounds", "https://ok.example.com/g.jpg"}} {
		if _, ok := got.copied(c.list, c.address); !ok {
			t.Errorf("%s not copied: %+v", c.address, got.why(c.list, c.address))
		}
	}
	for a, want := range map[string]string{"https://fail.example.com/b.png": "site-error", "https://fail.example.com/f.png": "site-error",
		"https://text.example.com/c.png": "not-picture", "https://slow.example.com/d.png": "timeout"} {
		if w := got.why("icons", a); w.Reason != want {
			t.Errorf("%s: %+v, want %s", a, w, want)
		}
	}
}

// HOPS's own time limit (outsideBudget, no test clock) ends a kind's copying: tested with only sites that never
// answer, so the outcome is the same on any machine (each is out of time), and the try never waits for a fetch that
// ignores its time.
func TestTheTimeLimitEndsWhatNeverAnswers(t *testing.T) {
	was := outsideBudget
	outsideBudget = time.Millisecond
	t.Cleanup(func() { outsideBudget = was })
	f := &fakeFetch{release: make(chan struct{})}
	addrs := OutsideAddresses{Icons: []string{"https://slow.example.com/a.png", "https://stuck.example.com/b.png"}}
	start := time.Now()
	got, err := CopyOutsideOnce(context.Background(), openTest(t), t.TempDir(), addrs, f.fetch)
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("the try waited %v for a fetch that ignores its time", took)
	}
	for _, a := range addrs.Icons {
		if w := got.why("icons", a); w.Reason != "timeout" {
			t.Errorf("%s: %+v, want timeout", a, w)
		}
	}
	close(f.release)
	got.workers.Wait()
	if err := got.Close(); err != nil {
		t.Fatal(err)
	}
}
