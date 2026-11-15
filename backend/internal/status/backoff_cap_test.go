package status

import (
	"testing"
	"time"
)

// A tile that keeps failing is re-checked less often, but never waits more
// than an hour (unless its own interval is longer).
func TestBackoffWaitIsCappedAtOneHour(t *testing.T) {
	cases := []struct {
		failures int
		interval time.Duration
		want     time.Duration
	}{
		{1, 5 * time.Minute, 5 * time.Minute},
		{2, 5 * time.Minute, 10 * time.Minute},
		{4, 5 * time.Minute, 40 * time.Minute},
		{5, 5 * time.Minute, time.Hour}, // 80 min, capped
		{50, 5 * time.Minute, time.Hour},
		{3, 30 * time.Minute, time.Hour}, // 120 min, capped
		{1, 1440 * time.Minute, 1440 * time.Minute},
		{9, 1440 * time.Minute, 1440 * time.Minute}, // never less than the interval
	}
	for _, c := range cases {
		if got := backoffWait(c.failures, c.interval); got != c.want {
			t.Errorf("backoffWait(%d, %v) = %v, want %v", c.failures, c.interval, got, c.want)
		}
	}
}

// recordOutcome uses the cap: after many failures at the longest interval
// below an hour, the next check is at most an hour away.
func TestRecordOutcomeBackoffCap(t *testing.T) {
	c := &Checker{backoff: map[string]*entryBackoff{}}
	now := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	e := Entry{ID: "t1", IntervalMinutes: 20}
	for i := 0; i < 10; i++ {
		c.recordOutcome(e, "down", now)
	}
	if got := c.backoff["t1"].skipUntil.Sub(now); got != time.Hour {
		t.Fatalf("wait after 10 failures at 20 min = %v, want 1h", got)
	}
	c.recordOutcome(e, "up", now)
	if c.shouldSkip("t1", now) {
		t.Fatal("a tile found working must be back to normal")
	}
}
