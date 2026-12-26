package status

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// manyConfig is one dashboard with n checked tiles: /t0 … /t(n-1).
func manyConfig(base string, n int) string {
	var es []string
	for i := 0; i < n; i++ {
		es = append(es, fmt.Sprintf(`{"id":"t%d","url":"%s/t%d","statusCheck":{"type":"http","enabled":true}}`, i, base, i))
	}
	return `{"dashboards":[{"id":"d1","name":"D","path":"/d1","tabs":[{"groups":[{"entries":[` + strings.Join(es, ",") + `]}]}]}]}`
}

func TestCheckAllEntries_FixedWorkerPool(t *testing.T) {
	var mu sync.Mutex
	inFlight, peak := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		inFlight++
		if inFlight > peak {
			peak = inFlight
		}
		mu.Unlock()
		time.Sleep(20 * time.Millisecond)
		mu.Lock()
		inFlight--
		mu.Unlock()
	}))
	t.Cleanup(srv.Close)
	c, db, _ := newTestChecker(t, manyConfig(srv.URL, 120))
	c.checkAllEntries()
	if got := len(cachedIDs(t, db)); got != 120 {
		t.Fatalf("cached %d results, want 120", got)
	}
	if peak > checkWorkers || peak < 2 {
		t.Fatalf("peak concurrent probes = %d, want 2..%d", peak, checkWorkers)
	}
	h := c.Health()
	if h.Running || h.Total != 120 || h.Done != 120 || h.Took <= 0 {
		t.Fatalf("health after the pass: %+v", h)
	}
}

// Results are saved as they come in: the tiles that answer show their badge
// while one that hangs is still being waited for.
func TestCheckAllEntries_SavesResultsBeforeThePassEnds(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/t0" {
			<-release
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})
	c, db, _ := newTestChecker(t, manyConfig(srv.URL, 30))
	done := make(chan struct{})
	go func() {
		c.checkAllEntries()
		close(done)
	}()

	deadline := time.Now().Add(5 * time.Second)
	for len(cachedIDs(t, db)) < 29 {
		if time.Now().After(deadline) {
			t.Fatalf("only %d of the 29 answered tiles saved while one hangs", len(cachedIDs(t, db)))
		}
		time.Sleep(20 * time.Millisecond)
	}
	if cachedIDs(t, db)["t0"] {
		t.Fatal("the hanging tile has a result before it answered")
	}
	if h := c.Health(); !h.Running || h.Total != 30 || h.Done != 29 {
		t.Fatalf("health mid-pass: %+v", h)
	}
	close(release)
	<-done
	if !cachedIDs(t, db)["t0"] {
		t.Fatal("the last tile's result was not saved")
	}
}

func TestHealth_Behind(t *testing.T) {
	t0 := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	five := 5 * time.Minute
	cases := []struct {
		name string
		h    Health
		now  time.Time
		want bool
	}{
		{"running, within the interval", Health{Running: true, Started: t0, Interval: five}, t0.Add(4 * time.Minute), false},
		{"running, past the interval", Health{Running: true, Started: t0, Interval: five}, t0.Add(6 * time.Minute), true},
		{"last pass quick", Health{Took: time.Minute, Interval: five}, t0, false},
		{"last pass slow", Health{Took: 22 * time.Minute, Interval: five}, t0, true},
		{"no pass yet", Health{}, t0, false},
	}
	for _, c := range cases {
		if got := c.h.Behind(c.now); got != c.want {
			t.Errorf("%s: Behind = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestHealth_SaveErrorIsKeptUntilASaveWorks(t *testing.T) {
	h := newHitCounter(t)
	c, db, _ := newTestChecker(t, configWith(h.srv.URL))
	mustExec(t, db, "ALTER TABLE tile_status RENAME TO tile_status_gone")
	c.checkAllEntries()
	// Shown in a notice, so plain words (N11); the raw error ("tile_status") is in the log.
	if got := c.Health().SaveError; got == "" || strings.Contains(got, "tile_status") {
		t.Fatalf("SaveError = %q, want the failure in plain words", got)
	}
	mustExec(t, db, "ALTER TABLE tile_status_gone RENAME TO tile_status")
	c.lastChecked = map[string]time.Time{} // due again
	c.checkAllEntries()
	if got := c.Health().SaveError; got != "" {
		t.Fatalf("SaveError = %q after a good save, want none", got)
	}
}

// Task 162, M3: a pass that can't read the tiles is recorded (with when it began) for the
// admin's notice, never only logged; it clears once a pass reads them again.
func TestCheckAllEntries_TablesUnreadableIsRecorded(t *testing.T) {
	c, db, _ := newTestChecker(t, manyConfig("http://192.0.2.1", 0))
	t0 := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	now := t0
	c.now = func() time.Time { return now }
	mustExec(t, db, `ALTER TABLE link_tiles RENAME TO link_tiles_gone`)
	c.checkAllEntries()
	h := c.Health()
	if h.LoadError == "" || !h.LoadErrorAt.Equal(t0) || strings.Contains(h.LoadError, "link_tiles") {
		t.Fatalf("tiles that can't be read: want LoadError in plain words since %v, got %+v", t0, h)
	}
	now = t0.Add(10 * time.Minute)
	c.checkAllEntries()
	if h := c.Health(); !h.LoadErrorAt.Equal(t0) {
		t.Fatalf("the notice says when it began, not the latest pass: %v", h.LoadErrorAt)
	}
	mustExec(t, db, `ALTER TABLE link_tiles_gone RENAME TO link_tiles`)
	c.checkAllEntries()
	if h := c.Health(); h.LoadError != "" {
		t.Fatalf("readable tiles again: want no LoadError, got %q", h.LoadError)
	}
}

// Review 3.10 I2: only a save that works clears the couldn't-save notice; a pass whose
// clean-up works but saves nothing leaves it, with the moment it began.
func TestHealth_SaveErrorOutlivesAGoodPrune(t *testing.T) {
	h := newHitCounter(t)
	c, db, _ := newTestChecker(t, configWith(h.srv.URL))
	t0 := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	now := t0
	c.now = func() time.Time { return now }
	mustExec(t, db, "ALTER TABLE tile_status RENAME TO tile_status_gone")
	c.checkAllEntries()
	if hh := c.Health(); hh.SaveError == "" || !hh.SaveErrorAt.Equal(t0) {
		t.Fatalf("a failing save: want SaveError since %v, got %+v", t0, hh)
	}
	mustExec(t, db, "ALTER TABLE tile_status_gone RENAME TO tile_status")
	now = t0.Add(time.Minute) // nothing is due yet: this pass only prunes, and that works
	c.checkAllEntries()
	if hh := c.Health(); hh.SaveError == "" || !hh.SaveErrorAt.Equal(t0) {
		t.Fatalf("a good prune cleared the couldn't-save notice: %+v", hh)
	}
	c.lastChecked = map[string]time.Time{} // due again
	c.checkAllEntries()
	if hh := c.Health(); hh.SaveError != "" || !hh.SaveErrorAt.IsZero() {
		t.Fatalf("a good save: want no SaveError, got %+v", hh)
	}
}

// Review 3.10 I2: failures in a row keep the first moment, so the notice says when saving stopped.
func TestHealth_SaveErrorKeepsTheFirstMoment(t *testing.T) {
	h := newHitCounter(t)
	c, db, _ := newTestChecker(t, configWith(h.srv.URL))
	t0 := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	now := t0
	c.now = func() time.Time { return now }
	mustExec(t, db, "ALTER TABLE tile_status RENAME TO tile_status_gone")
	c.checkAllEntries()
	now = t0.Add(10 * time.Minute)
	c.lastChecked = map[string]time.Time{} // due again
	c.checkAllEntries()
	if hh := c.Health(); hh.SaveError == "" || !hh.SaveErrorAt.Equal(t0) {
		t.Fatalf("two failures in a row: want SaveError since %v, got %+v", t0, hh)
	}
}

// Review 3.10 I2: a clean-up (prune) that fails is recorded, never only logged.
func TestHealth_PruneFailureIsRecorded(t *testing.T) {
	c, db, _ := newTestChecker(t, manyConfig("http://192.0.2.1", 0))
	t0 := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return t0 }
	mustExec(t, db, "ALTER TABLE tile_status RENAME TO tile_status_gone")
	c.checkAllEntries()
	if hh := c.Health(); hh.SaveError == "" || !hh.SaveErrorAt.Equal(t0) || strings.Contains(hh.SaveError, "tile_status") {
		t.Fatalf("a failing prune: want SaveError in plain words since %v, got %+v", t0, hh)
	}
}

// Task 6.2, R3-2: "status checks can't keep up" and "couldn't save the results" go once there is nothing to check at
// all, as the first one's own advice (turn the checks off) leaves it: no round runs again that could clear them, so
// they stayed until HOPS restarted. A clean-up that fails then keeps its own error.
func TestHealth_NothingToCheckClearsTheNotices(t *testing.T) {
	h := newHitCounter(t)
	c, db, svc := newTestChecker(t, configWith(h.srv.URL))
	t0 := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	n := 0
	c.now = func() time.Time { n++; return t0.Add(time.Duration(n) * 20 * time.Minute) } // every look at the clock is 20 minutes on
	mustExec(t, db, `CREATE TRIGGER no_results BEFORE INSERT ON tile_status BEGIN SELECT raise(ABORT, 'disk full'); END`)
	c.checkAllEntries()
	if hh := c.Health(); !hh.Behind(t0) || hh.SaveError == "" {
		t.Fatalf("setup: a slow round that couldn't save: %+v", hh)
	}
	if err := svc.Set(settings.KeyStatusChecksEnabled, "false"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, "ALTER TABLE tile_status RENAME TO tile_status_gone")
	c.checkAllEntries()
	if hh := c.Health(); hh.Behind(t0.Add(1000*time.Hour)) || hh.SaveError == "" {
		t.Fatalf("nothing to check, and the clean-up failed: %+v, want not behind, and its error kept", hh)
	}
	mustExec(t, db, "ALTER TABLE tile_status_gone RENAME TO tile_status")
	c.checkAllEntries()
	if hh := c.Health(); hh.Behind(t0.Add(1000*time.Hour)) || hh.SaveError != "" || !hh.SaveErrorAt.IsZero() {
		t.Fatalf("nothing to check: %+v, want neither notice", hh)
	}
}
