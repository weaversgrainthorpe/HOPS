package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/status"
)

// Settings › Dashboards › Dead links › "Check all links now": a one-off probe
// of every link tile's address (status check on or off) through the status
// checker's own guarded probe (status.Checker.PlanScan / RunScan). The scan
// runs on the server while the page asks for its progress; a page that stops
// asking (left, closed, asleep) lets it go: after scanIdleLimit with no poll
// the scan is cancelled, and a finished one is dropped after scanKeepFor.
// Results live only in memory, never in the failure history.
//
//	POST   /api/dead-links/check-all          start (replaces any scan in progress)
//	GET    /api/dead-links/check-all?id=…     progress and results so far
//	DELETE /api/dead-links/check-all?id=…     cancel

// LinkScanner is what the scan needs from the status checker.
type LinkScanner interface {
	PlanScan() (status.ScanPlan, error)
	RunScan(ctx context.Context, tiles []status.ScanTile, workers int, onResult func(i int, o status.ScanOutcome))
}

// SetLinkScanner wires the status checker in (main.go). Until then the
// check-all routes answer 503, never an empty result.
func (r *Router) SetLinkScanner(s LinkScanner) {
	r.linkScanMu.Lock()
	r.linkScanner = s
	r.linkScanMu.Unlock()
}

var (
	scanIdleLimit = 90 * time.Second // a running scan nobody asks about is cancelled (a background tab polls less often)
	scanKeepFor   = 10 * time.Minute // a finished scan nobody asks about is dropped
	scanWatchTick = 5 * time.Second
)

// Scan states.
const (
	scanRunning   = "running"
	scanDone      = "done"
	scanCancelled = "cancelled" // the user pressed Cancel
	scanAbandoned = "abandoned" // the page stopped asking
	scanStopped   = "stopped"   // the server is shutting down, or another scan replaced it
)

// scanFailure is one tile that didn't answer.
type scanFailure struct {
	index         int
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	URL           string   `json:"url"`
	DashboardID   string   `json:"dashboardId"`
	DashboardPath string   `json:"dashboardPath"`
	DashboardName string   `json:"dashboardName"`
	TabID         string   `json:"tabId"`
	FolderIDs     []string `json:"folderIds"`
	Path          []string `json:"path"`
	Reason        string   `json:"reason"`
	Detail        string   `json:"detail,omitempty"`
	// SSH: an ssh:// address, tested with a TCP connect to its port.
	SSH bool `json:"ssh"`
	// Watched: the tile's status check is in effect (it feeds the history).
	Watched bool `json:"watched"`
	// StoppedBy: the Disabled level that stops its status checks
	// ("global", "dashboard", "tab", "folder", "invalid"), or "".
	StoppedBy string `json:"stoppedBy,omitempty"`
}

type linkScan struct {
	id     string
	cancel context.CancelFunc
	// done is closed once the scan leaves "running" (endLocked).
	done chan struct{}

	mu         sync.Mutex
	state      string
	stopReason string
	plan       status.ScanPlan
	checked    int
	// lateBlocked: tiles whose name resolved to an address HOPS never
	// contacts, found only when the probe dialled. Not checked, not failed.
	lateBlocked int
	// lateBlockedSSH: of lateBlocked, the ssh:// tiles.
	lateBlockedSSH int
	failures       []scanFailure
	startedAt      time.Time
	finishedAt     time.Time
	lastPoll       time.Time
}

// endLocked moves a running scan to state; s.mu is held. First caller wins.
func (s *linkScan) endLocked(state, why string) {
	if s.state != scanRunning {
		return
	}
	s.state, s.stopReason, s.finishedAt = state, why, time.Now()
	close(s.done)
}

// scanView is the JSON answer for a scan.
type scanView struct {
	ID         string            `json:"id"`
	State      string            `json:"state"`
	StopReason string            `json:"stopReason,omitempty"`
	Total      int               `json:"total"`
	SSHTotal   int               `json:"sshTotal"` // of Total, the ssh:// tiles (TCP connect)
	Checked    int               `json:"checked"`
	Answered   int               `json:"answered"`
	Failed     []scanFailure     `json:"failed"`
	NotChecked status.NotChecked `json:"notChecked"`
	StartedAt  string            `json:"startedAt"`
	FinishedAt string            `json:"finishedAt,omitempty"`
}

func (s *linkScan) view() scanView {
	s.mu.Lock()
	defer s.mu.Unlock()
	failed := append([]scanFailure(nil), s.failures...)
	sshTotal := 0
	for _, t := range s.plan.Probe {
		if t.SSH {
			sshTotal++
		}
	}
	sort.Slice(failed, func(i, j int) bool { return failed[i].index < failed[j].index })
	nc := s.plan.NotChecked
	nc.Blocked += s.lateBlocked
	if failed == nil {
		failed = []scanFailure{}
	}
	v := scanView{
		ID: s.id, State: s.state, StopReason: s.stopReason,
		Total: len(s.plan.Probe) - s.lateBlocked, Checked: s.checked, Answered: s.checked - len(s.failures),
		Failed: failed, NotChecked: nc, SSHTotal: sshTotal - s.lateBlockedSSH,
		StartedAt: s.startedAt.UTC().Format(time.RFC3339),
	}
	if !s.finishedAt.IsZero() {
		v.FinishedAt = s.finishedAt.UTC().Format(time.RFC3339)
	}
	return v
}

// finish moves a running scan to state (first caller wins) and stops its probes.
func (s *linkScan) finish(state, why string) {
	s.mu.Lock()
	s.endLocked(state, why)
	s.mu.Unlock()
	s.cancel()
}

func (r *Router) handleDeadLinksCheckAll(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodPost:
		r.startLinkScan(w)
	case http.MethodGet, http.MethodDelete:
		// The scan a newer one replaced stays addressable, so its page reads
		// "stopped: a newer check replaced it" instead of a bare 404.
		id := req.URL.Query().Get("id")
		r.linkScanMu.Lock()
		s := r.linkScan
		if s == nil || s.id != id {
			s = r.linkScanPrev
		}
		r.linkScanMu.Unlock()
		if s == nil || s.id != id {
			writeJSONError(w, "This check is no longer available: it was replaced by a newer one or left unattended. Run it again.", http.StatusNotFound)
			return
		}
		if req.Method == http.MethodDelete {
			s.finish(scanCancelled, "")
		} else {
			s.mu.Lock()
			s.lastPoll = time.Now()
			s.mu.Unlock()
		}
		writeJSON(w, s.view())
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (r *Router) startLinkScan(w http.ResponseWriter) {
	r.linkScanMu.Lock()
	scanner := r.linkScanner
	r.linkScanMu.Unlock()
	if scanner == nil {
		writeJSONError(w, "Link checks are unavailable: the status checker isn't running", http.StatusServiceUnavailable)
		return
	}
	plan, err := scanner.PlanScan()
	if err != nil {
		slog.Error("check all links: cannot load config", "component", "api", "error", err)
		writeJSONError(w, "Config unavailable, so no links were checked", http.StatusServiceUnavailable)
		return
	}
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		writeJSONError(w, "Couldn't start the check", http.StatusInternalServerError)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	now := time.Now()
	s := &linkScan{id: hex.EncodeToString(b[:]), cancel: cancel, done: make(chan struct{}),
		state: scanRunning, plan: plan, startedAt: now, lastPoll: now}

	r.linkScanMu.Lock()
	old := r.linkScan
	r.linkScan = s
	r.linkScanPrev = old
	r.linkScanMu.Unlock()
	if old != nil {
		old.finish(scanStopped, "a newer check replaced it")
	}

	slog.Info("check all links started", "component", "api", "tiles", len(plan.Probe))
	go r.watchLinkScan(s, scanIdleLimit, scanKeepFor, scanWatchTick)
	go func() {
		scanner.RunScan(ctx, plan.Probe, status.ScanWorkers, func(i int, o status.ScanOutcome) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.state != scanRunning {
				return
			}
			if o.Blocked {
				// Its name resolved to an address HOPS never contacts: the
				// same fixed rule as a refused IP literal, so "blocked, not
				// checked", never "didn't answer" (and never offered to Watch).
				s.lateBlocked++
				if plan.Probe[i].SSH {
					s.lateBlockedSSH++
				}
				return
			}
			s.checked++
			if o.Up {
				return
			}
			t := plan.Probe[i]
			s.failures = append(s.failures, scanFailure{
				index: i, ID: t.Entry.ID, Name: t.Name, URL: t.Entry.URL,
				DashboardID: t.DashboardID, DashboardPath: t.DashboardPath, DashboardName: t.DashboardName,
				TabID: t.TabID, FolderIDs: append([]string{}, t.FolderIDs...), Path: t.Path,
				Reason: o.Reason, Detail: o.Detail, SSH: t.SSH, Watched: t.Watched, StoppedBy: t.StoppedBy,
			})
		})
		s.mu.Lock()
		s.endLocked(scanDone, "")
		s.mu.Unlock()
		cancel()
		vw := s.view()
		slog.Info("check all links finished", "component", "api", "state", vw.State,
			"checked", vw.Checked, "of", vw.Total, "failed", len(vw.Failed))
	}()
	writeJSON(w, s.view())
}

// watchLinkScan cancels a running scan the page stopped asking about and
// stops it when the server shuts down. It returns as soon as the scan ends,
// leaving one timer that drops the finished scan after keepFor without a poll.
func (r *Router) watchLinkScan(s *linkScan, idleLimit, keepFor, tick time.Duration) {
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		select {
		case <-r.streamsClosing:
			s.finish(scanStopped, "the server is stopping")
		case <-s.done:
			r.dropLinkScanLater(s, keepFor)
			return
		case <-t.C:
			s.mu.Lock()
			running, idle := s.state == scanRunning, time.Since(s.lastPoll)
			s.mu.Unlock()
			if running && idle > idleLimit {
				slog.Info("check all links abandoned: the page stopped asking", "component", "api")
				s.finish(scanAbandoned, "the page stopped asking for progress, for example because it was left or in the background")
			}
		}
	}
}

// dropLinkScanLater forgets a finished scan once nobody has asked about it
// for keepFor (a timer, no goroutine waiting meanwhile).
func (r *Router) dropLinkScanLater(s *linkScan, keepFor time.Duration) {
	var check func()
	check = func() {
		s.mu.Lock()
		idle := time.Since(s.lastPoll)
		s.mu.Unlock()
		r.linkScanMu.Lock()
		defer r.linkScanMu.Unlock()
		if r.linkScan != s && r.linkScanPrev != s {
			return
		}
		if idle < keepFor {
			time.AfterFunc(keepFor-idle, check)
			return
		}
		if r.linkScan == s {
			r.linkScan = nil
		}
		if r.linkScanPrev == s {
			r.linkScanPrev = nil
		}
	}
	time.AfterFunc(keepFor, check)
}

// stopLinkScan cancels any scan in progress (Router.Stop).
func (r *Router) stopLinkScan() {
	r.linkScanMu.Lock()
	s := r.linkScan
	r.linkScanMu.Unlock()
	if s != nil {
		s.finish(scanStopped, "the server is stopping")
	}
}
