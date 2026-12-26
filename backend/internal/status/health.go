package status

import (
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// checkWorkers is how many probes run at once. A probe mostly waits on the
// network, so this is cheap even on a Pi Zero; it is a fixed pool, so the
// number of goroutines doesn't grow with the number of checked tiles.
const checkWorkers = 16

// Results are saved every saveBatch results or every saveEvery, whichever
// comes first.
const (
	saveBatch = 50
	saveEvery = 2 * time.Second
)

// Health is what the checker reports about itself, so a slow or failing
// checker is shown to the admin instead of only logged.
type Health struct {
	// Running is set while a pass is in progress.
	Running bool
	// Started, Total and Done describe the pass in progress, or the last one.
	Started time.Time
	Total   int
	Done    int
	// Took is how long the last finished pass took (zero while the first runs).
	Took time.Duration
	// Interval is the shortest check interval among the pass's tiles.
	Interval time.Duration
	// SaveError is the last failure to save results ("" once a save works).
	SaveError   string
	SaveErrorAt time.Time
	// LoadError is why the last pass couldn't read the dashboards, so it
	// checked nothing ("" once a pass reads them); LoadErrorAt is when that
	// began (Task 162, M3).
	LoadError   string
	LoadErrorAt time.Time
}

// Behind reports whether checks can't keep up with their interval: the pass
// in progress has run longer than the interval, or the last one took longer.
func (h Health) Behind(now time.Time) bool {
	if h.Interval <= 0 {
		return false
	}
	if h.Running && now.Sub(h.Started) > h.Interval {
		return true
	}
	return !h.Running && h.Took > h.Interval
}

type healthState struct {
	mu sync.Mutex
	h  Health
}

// Health returns a snapshot of the checker's state.
func (c *Checker) Health() Health {
	c.health.mu.Lock()
	defer c.health.mu.Unlock()
	return c.health.h
}

func (c *Checker) beginPass(total, shortestMinutes int) {
	c.health.mu.Lock()
	defer c.health.mu.Unlock()
	c.health.h.Running = true
	c.health.h.Started = c.now()
	c.health.h.Total = total
	c.health.h.Done = 0
	c.health.h.Interval = time.Duration(shortestMinutes) * time.Minute
}

func (c *Checker) passProgress(n int) {
	c.health.mu.Lock()
	defer c.health.mu.Unlock()
	c.health.h.Done += n
}

func (c *Checker) endPass() {
	c.health.mu.Lock()
	defer c.health.mu.Unlock()
	h := &c.health.h
	h.Running = false
	h.Took = c.now().Sub(h.Started)
	if h.Interval > 0 && h.Took > h.Interval {
		slog.Warn("status check pass took longer than the check interval", "component", "status",
			"tiles", h.Total, "took", h.Took.Round(time.Second), "interval", h.Interval)
	}
}

// noteSave records the outcome of a save of results (store.WriteResults): an error is kept (and
// logged), with the moment saving first failed, until a later save works. Only a save that works
// clears it; a clean-up that works (notePrune) proves nothing about saving results.
func (c *Checker) noteSave(err error) {
	c.health.mu.Lock()
	defer c.health.mu.Unlock()
	if err == nil {
		c.health.h.SaveError = ""
		c.health.h.SaveErrorAt = time.Time{}
		return
	}
	slog.Error("failed to save status check results", "component", "status", "error", err)
	c.recordSaveErrorLocked(err)
}

// notePrune records a clean-up (pruneResults) that failed, the same way as a failed save, so it is
// never only logged; a clean-up that works clears nothing.
func (c *Checker) notePrune(err error) {
	if err == nil {
		return
	}
	c.health.mu.Lock()
	defer c.health.mu.Unlock()
	slog.Error("failed to remove the status results of tiles no longer checked", "component", "status", "error", err)
	c.recordSaveErrorLocked(err)
}

// nothingToCheck records a pass that found no tile to check at all (status checks turned off, or no tile with one):
// the last round's length says nothing any more, and with the old results cleaned up there is none left to save. No
// round runs again to clear either, so without this "can't keep up" and "couldn't save" stayed until HOPS restarted.
// Not for a pass with nothing due yet: its tiles are checked again (TestHealth_SaveErrorOutlivesAGoodPrune).
func (c *Checker) nothingToCheck(cleaned bool) {
	c.health.mu.Lock()
	defer c.health.mu.Unlock()
	c.health.h.Took, c.health.h.Interval = 0, 0
	if cleaned {
		c.health.h.SaveError = ""
		c.health.h.SaveErrorAt = time.Time{}
	}
}

// recordSaveErrorLocked keeps the first moment of a run of failures (as noteLoad does). c.health.mu is held.
func (c *Checker) recordSaveErrorLocked(err error) {
	if c.health.h.SaveError == "" {
		c.health.h.SaveErrorAt = c.now()
	}
	c.health.h.SaveError = plainerr.Reason(err) // marks the notice (api.statusNotices), which never shows it; the raw error is logged by the caller
}

// noteLoad records whether a pass could read the tiles to check: an error is kept
// (and logged), with the moment it began, until a later pass reads them.
func (c *Checker) noteLoad(err error) {
	c.health.mu.Lock()
	defer c.health.mu.Unlock()
	if err == nil {
		c.health.h.LoadError = ""
		c.health.h.LoadErrorAt = time.Time{}
		return
	}
	detail := ""
	var f *store.Failure
	if errors.As(err, &f) {
		detail = f.Detail()
	}
	slog.Error("status check pass skipped: couldn't read the tiles to check", "component", "status", "error", err,
		"detail", detail)
	if c.health.h.LoadError == "" {
		c.health.h.LoadErrorAt = c.now()
	}
	c.health.h.LoadError = plainerr.Reason(err) // marks the notice (api.statusNotices), which never shows it; the raw error is logged above
}
