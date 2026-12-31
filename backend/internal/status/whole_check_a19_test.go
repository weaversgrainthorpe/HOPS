package status

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A19-6: the loop's rounds aren't exactly a minute apart, so a round that comes a few thousandths of a second early still checks what
// is due then. It left it for a whole minute more, about every second time.
func TestCheckAllEntries_ARoundAFewMillisecondsEarlyChecksWhatIsDue(t *testing.T) {
	h := newHitCounter(t)
	c, _, _ := newTwoDash(t, h.srv.URL, `{"statusCheckIntervalMinutes":3}`)
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := start
	c.now = func() time.Time { return clock }
	c.checkAllEntries()
	for _, step := range []struct {
		after time.Duration
		b1    int // d2's tile, checked every 3 minutes
	}{
		{2*time.Minute + 5*time.Millisecond, 1}, // a round late by as little: not due before its time
		{3*time.Minute - 5*time.Millisecond, 2},
		{5*time.Minute + 5*time.Millisecond, 2},
		{6*time.Minute - 10*time.Millisecond, 3},
	} {
		clock = start.Add(step.after)
		c.checkAllEntries()
		if got := h.count("/b1"); got != step.b1 {
			t.Errorf("after %v: checked %d times, want %d", step.after, got, step.b1)
		}
	}
}

// The same for a failing tile's longer wait.
func TestShouldSkip_ARoundAFewMillisecondsEarlyIsNotSkipped(t *testing.T) {
	c := &Checker{backoff: map[string]*entryBackoff{}}
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	e := Entry{ID: "t1", IntervalMinutes: 5}
	c.recordOutcome(e, "down", now)
	c.recordOutcome(e, "down", now) // twice: 10 minutes
	if c.shouldSkip("t1", now.Add(10*time.Minute-5*time.Millisecond)) {
		t.Error("the round at 10 minutes, 5 ms early, was skipped")
	}
	if !c.shouldSkip("t1", now.Add(9*time.Minute+5*time.Millisecond)) {
		t.Error("the round at 9 minutes wasn't skipped")
	}
}

// A19-7: the tile dialog's Inside HOPS check of a site that sends visitors on to a place that doesn't answer names that place, as the
// status dot does. The site itself answered.
func TestCheckFrame_ARedirectToADownPlaceNamesIt(t *testing.T) {
	down := closedAddress(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, down+"/login", http.StatusFound)
	}))
	defer srv.Close()
	got := newBareChecker(t).CheckFrame(t.Context(), srv.URL, "http://192.168.1.5:8080")
	want := "the site sends visitors to " + down + " (port " + down[strings.LastIndex(down, ":")+1:] + "), which didn't answer (nothing is " +
		"listening at that address); check that the service at that address is running"
	if got.State != FrameUnknown || got.Reason != want {
		t.Errorf("got  %+v\nwant %s", got, want)
	}
	// Its own address that doesn't answer keeps its words.
	if got := newBareChecker(t).CheckFrame(t.Context(), down, "http://192.168.1.5:8080"); got.Reason != shownRefused {
		t.Errorf("no redirect: %+v", got)
	}
}
