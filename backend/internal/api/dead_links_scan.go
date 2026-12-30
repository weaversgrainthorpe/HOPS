package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/status"
)

// Settings › Dashboards › Dead links › "Check all links now": a one-off probe
// of every link tile's address (status check on or off) through the status
// checker's own guarded probe (status.Checker.PlanScan / RunScan). The scan
// runs on the server while the page asks for its progress; a page that stops
// asking (left, closed, asleep) lets it go: after scanIdleLimit with no poll
// the scan is cancelled. The latest scan, finished or stopped, is kept until
// a new check replaces it or HOPS restarts, so the page can show it again;
// each read of a finished scan compares its rows with the config as it is
// now (a tile deleted, moved or given another address since says so).
// Results live only in memory, never in the failure history.
//
//	POST   /api/dead-links/check-all          start (replaces any scan in progress)
//	GET    /api/dead-links/check-all          the latest scan: {"last": scan or null}
//	GET    /api/dead-links/check-all?id=…     progress and results so far
//	DELETE /api/dead-links/check-all?id=…     cancel

// LinkScanner is what the scan needs from the status checker.
type LinkScanner interface {
	PlanScan() (status.ScanPlan, error)
	RunScan(ctx context.Context, tiles []status.ScanTile, workers int, onResult func(i int, o status.ScanOutcome))
	LocateTiles() (map[string]status.TileNow, error)
	// CheckFrame: the tile dialog's "does this site open Inside HOPS?" (frame_check.go).
	CheckFrame(ctx context.Context, rawURL, hopsOrigin string) status.FrameVerdict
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
	Kind          string   `json:"kind,omitempty"`
	// SSH: an ssh:// address, tested with a TCP connect to its port.
	SSH bool `json:"ssh"`
	// Watched: the tile's status check is in effect (it feeds the history).
	Watched bool `json:"watched"`
	// StoppedBy: the Disabled level that stops its status checks
	// ("global", "dashboard", "tab", "folder"), or "".
	StoppedBy string `json:"stoppedBy,omitempty"`
	// Order: the tile's place in reading order (dashboard, tab, folders),
	// as it is now when the row was compared with the current config.
	Order int `json:"order"`
	// Compared with the config as it is now (a finished scan only):
	// Gone: no tile has this id any more (Watch these refuses it).
	Gone bool `json:"gone,omitempty"`
	// Moved: the tile is somewhere else now; the location fields say where.
	Moved bool `json:"moved,omitempty"`
	// NowURL: the tile's address now (possibly ""), when it differs from
	// the one tested; nil when it is the same.
	NowURL *string `json:"nowUrl,omitempty"`
	// NotInside: (an Inside HOPS row) the tile no longer opens Inside HOPS.
	NotInside bool `json:"notInside,omitempty"`
}

// insideHOPS is what the scan found about tiles set to open Inside HOPS: the
// sites that won't open there (each with its Reason when that isn't the site's
// own refusal to be shown inside another page), the ones whose answer
// couldn't be read, and how many Inside HOPS tiles didn't answer at all
// (those are in Failed; whether they open inside HOPS couldn't be checked).
type insideHOPS struct {
	// Checked: Inside HOPS tiles that answered (their headers were read).
	Checked    int           `json:"checked"`
	Refused    []scanFailure `json:"refused"`
	Unknown    []scanFailure `json:"unknown"`
	Unanswered int           `json:"unanswered"`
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
	inside         insideHOPS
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
	// CompareError: the rows couldn't be compared with the current config,
	// so gone/moved/changed and watched are as of the scan.
	CompareError string `json:"compareError,omitempty"`
	// InsideHOPS: the tiles set to open Inside HOPS (never null).
	InsideHOPS insideHOPS `json:"insideHops"`
}

// rowsCopy is a sorted deep copy of rows (Order from their index).
func rowsCopy(rows []scanFailure) []scanFailure {
	out := make([]scanFailure, len(rows))
	for i, f := range rows {
		f.FolderIDs = append([]string{}, f.FolderIDs...)
		f.Path = append([]string{}, f.Path...)
		f.Order = f.index
		out[i] = f
	}
	sort.Slice(out, func(i, j int) bool { return out[i].index < out[j].index })
	return out
}

func (s *linkScan) view() scanView {
	s.mu.Lock()
	defer s.mu.Unlock()
	failed := rowsCopy(s.failures)
	inside := insideHOPS{Checked: s.inside.Checked, Unanswered: s.inside.Unanswered,
		Refused: rowsCopy(s.inside.Refused), Unknown: rowsCopy(s.inside.Unknown)}
	sshTotal := 0
	for _, t := range s.plan.Probe {
		if t.SSH {
			sshTotal++
		}
	}
	nc := s.plan.NotChecked
	nc.Blocked += s.lateBlocked
	v := scanView{
		ID: s.id, State: s.state, StopReason: s.stopReason,
		Total: len(s.plan.Probe) - s.lateBlocked, Checked: s.checked, Answered: s.checked - len(s.failures),
		Failed: failed, NotChecked: nc, SSHTotal: sshTotal - s.lateBlockedSSH,
		StartedAt: hopstime.Stamp(s.startedAt), InsideHOPS: inside,
	}
	if !s.finishedAt.IsZero() {
		v.FinishedAt = hopstime.Stamp(s.finishedAt)
	}
	return v
}

// compare brings a finished scan's rows up to date with the config as it is
// now: a deleted tile is Gone, a moved one carries its new place, one with
// another address carries it (NowURL), and Watched/StoppedBy are current. A
// running scan is left as it is (it was planned moments ago).
func compareNow(v scanView, scanner LinkScanner) scanView {
	if v.State == scanRunning || scanner == nil || len(v.Failed)+len(v.InsideHOPS.Refused)+len(v.InsideHOPS.Unknown) == 0 {
		return v
	}
	now, err := scanner.LocateTiles()
	if err != nil {
		slog.Error("check all links: cannot compare with the config", "component", "api", "error", err)
		v.CompareError = "couldn't read the dashboards to compare these results with them now"
		return v
	}
	compareRows(v.Failed, now)
	compareRows(v.InsideHOPS.Refused, now)
	compareRows(v.InsideHOPS.Unknown, now)
	for _, rows := range [][]scanFailure{v.InsideHOPS.Refused, v.InsideHOPS.Unknown} {
		for i := range rows {
			if t, ok := now[rows[i].ID]; ok && !t.InsideHOPS {
				rows[i].NotInside = true
			}
		}
	}
	return v
}

// compareRows brings rows up to date with the tiles as they are now (compareNow).
func compareRows(rows []scanFailure, now map[string]status.TileNow) {
	for i := range rows {
		f := &rows[i]
		t, ok := now[f.ID]
		if !ok {
			f.Gone, f.Watched, f.StoppedBy = true, false, ""
			f.Order = len(now) + f.index
			continue
		}
		if t.DashboardID != f.DashboardID || t.TabID != f.TabID || !sameStrings(t.FolderIDs, f.FolderIDs) {
			f.Moved = true
		}
		if t.URL != strings.TrimSpace(f.URL) {
			u := t.URL
			f.NowURL = &u
		}
		f.Name, f.DashboardID, f.DashboardPath, f.DashboardName = t.Name, t.DashboardID, t.DashboardPath, t.DashboardName
		f.TabID, f.FolderIDs, f.Path = t.TabID, append([]string{}, t.FolderIDs...), append([]string{}, t.Path...)
		f.Watched, f.StoppedBy, f.Order = t.Watched, t.StoppedBy, t.Order
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Order < rows[j].Order })
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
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
		r.startLinkScan(w, req)
	case http.MethodGet, http.MethodDelete:
		r.linkScanMu.Lock()
		s, scanner := r.linkScan, r.linkScanner
		r.linkScanMu.Unlock()
		if req.Method == http.MethodGet && !req.URL.Query().Has("id") {
			// The latest scan, kept until a new check replaces it or HOPS
			// restarts; null means no check since HOPS started.
			if s == nil {
				writeJSON(w, map[string]any{"last": nil})
				return
			}
			writeJSON(w, map[string]any{"last": compareNow(s.view(), scanner)})
			return
		}
		// The scan a newer one replaced stays addressable, so its page reads
		// "stopped: a newer check replaced it" instead of a bare 404.
		id := req.URL.Query().Get("id")
		r.linkScanMu.Lock()
		if s == nil || s.id != id {
			s = r.linkScanPrev
		}
		r.linkScanMu.Unlock()
		if s == nil || s.id != id {
			writeJSONError(w, "This check is no longer available: a newer check replaced it, or HOPS restarted. Run it again.", http.StatusNotFound)
			return
		}
		if req.Method == http.MethodDelete {
			s.finish(scanCancelled, "")
		} else {
			s.mu.Lock()
			s.lastPoll = time.Now()
			s.mu.Unlock()
		}
		writeJSON(w, compareNow(s.view(), scanner))
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (r *Router) startLinkScan(w http.ResponseWriter, req *http.Request) {
	r.linkScanMu.Lock()
	scanner := r.linkScanner
	r.linkScanMu.Unlock()
	if scanner == nil {
		writeJSONError(w, "Links can't be checked yet: HOPS's status checks haven't started. Restart HOPS (Settings › Global settings › Restart HOPS).", http.StatusServiceUnavailable)
		return
	}
	plan, err := scanner.PlanScan()
	if err != nil {
		slog.Error("check all links: cannot load config", "component", "api", "error", err)
		writeJSONError(w, "HOPS couldn't read your dashboards, so no links were checked. Reload the page; "+plainerr.IfItKeepsHappening+".", http.StatusServiceUnavailable)
		return
	}
	// Tiles set to Inside HOPS also ask their site whether it lets this
	// HOPS page show it, in the same one request.
	hops := hopsOrigin(req, r.isSecureRequest(req))
	for i := range plan.Probe {
		if plan.Probe[i].InsideHOPS {
			plan.Probe[i].Entry.FrameOrigin = hops
		}
	}
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't start the check", plainerr.TryAgain, err)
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
	go r.watchLinkScan(s, scanIdleLimit, scanWatchTick)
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
			t := plan.Probe[i]
			row := func(reason, kind string) scanFailure {
				return scanFailure{
					index: i, ID: t.Entry.ID, Name: t.Name, URL: t.Entry.URL,
					DashboardID: t.DashboardID, DashboardPath: t.DashboardPath, DashboardName: t.DashboardName,
					TabID: t.TabID, FolderIDs: append([]string{}, t.FolderIDs...), Path: append([]string{}, t.Path...),
					Reason: reason, Kind: kind, SSH: t.SSH, Watched: t.Watched, StoppedBy: t.StoppedBy,
				}
			}
			if !o.Up {
				s.failures = append(s.failures, row(o.Reason, o.Kind))
				if o.Frame != nil {
					// Listed as didn't answer; whether it opens Inside HOPS couldn't be checked.
					s.inside.Unanswered++
				}
				return
			}
			if o.Frame != nil {
				s.inside.Checked++
				switch o.Frame.State {
				case status.FrameRefuses:
					s.inside.Refused = append(s.inside.Refused, row(o.Frame.Reason, "")) // "": the site's own refusal
				case status.FrameOpens:
				default:
					s.inside.Unknown = append(s.inside.Unknown, row(o.Frame.Then(status.FrameNoOriginInScan).Reason, ""))
				}
			}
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
// stops it when the server shuts down. It returns as soon as the scan ends;
// the finished scan stays (r.linkScan) until a new check replaces it.
func (r *Router) watchLinkScan(s *linkScan, idleLimit, tick time.Duration) {
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		select {
		case <-r.streamsClosing:
			s.finish(scanStopped, "HOPS was restarting or stopping")
		case <-s.done:
			return
		case <-t.C:
			s.mu.Lock()
			running, idle := s.state == scanRunning, time.Since(s.lastPoll)
			s.mu.Unlock()
			if running && idle > idleLimit {
				slog.Info("check all links abandoned: the page stopped asking", "component", "api")
				s.finish(scanAbandoned, "this page was closed or hidden, so the check stopped. Click Check again")
			}
		}
	}
}

// stopLinkScan cancels any scan in progress (Router.Stop).
func (r *Router) stopLinkScan() {
	r.linkScanMu.Lock()
	s := r.linkScan
	r.linkScanMu.Unlock()
	if s != nil {
		s.finish(scanStopped, "HOPS was restarting or stopping")
	}
}
