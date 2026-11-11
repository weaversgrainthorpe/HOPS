package status

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
)

// This file is the one-off "Check all links now" scan of Settings ›
// Dashboards › Dead links. It probes every link tile's address (http(s), and
// ssh:// with a TCP connect), whatever its status-check settings at any level
// (tile, folder, tab, dashboard, Global), with the checker's own guarded
// client and probe code (checkEntryCtx: same SSRF guard, timeout and rules).
// The only addresses it never contacts are netguard's fixed refusals. It records nothing:
// no status_cache row, no status_failing row, no backoff, so a scan never
// starts or stops the dead-link clock.

// ScanWorkers is how many probes a scan runs at once: small, so a scan on a
// Pi Zero never competes with the regular checker for the whole machine.
const ScanWorkers = 4

// ScanTile is one link tile the scan will probe, with where it lives.
type ScanTile struct {
	Entry         Entry
	Name          string
	DashboardID   string
	DashboardPath string
	DashboardName string
	TabID         string
	// FolderIDs are the tile's folders, outermost first.
	FolderIDs []string
	// Path is the names from the dashboard down to the tile's folder.
	Path []string
	// SSH: an ssh:// address, probed with a TCP connect like the checker.
	SSH bool
	// Watched: the tile's status check is in effect (its own On and every
	// gate above it Enabled), so it already feeds the dead-link history.
	Watched bool
	// StoppedBy names the Disabled (or wrong-typed) level that stops the
	// tile's status checks ("global", "dashboard", "tab", "folder",
	// "invalid"), or "" when nothing above it does. Turning the tile's own
	// check On would not make such a tile watched.
	StoppedBy string
}

// NotChecked counts the tiles a scan does not probe, by why.
type NotChecked struct {
	SSHScripts int `json:"sshScripts"` // SSH script tiles
	Notes      int `json:"notes"`      // note tiles
	NoAddress  int `json:"noAddress"`  // link tiles with no address
	NotWeb     int `json:"notWeb"`     // an address that isn't http(s) or ssh
	// Blocked: an address HOPS never contacts, a fixed safety rule
	// (netguard: link-local, cloud metadata, multicast, unspecified,
	// reserved). Status-check settings never block the scan.
	Blocked int `json:"blocked"`
}

// ScanPlan is what a scan will probe and what it won't.
type ScanPlan struct {
	Probe      []ScanTile
	NotChecked NotChecked
}

// ScanOutcome is one probe's answer.
type ScanOutcome struct {
	Up bool
	// Blocked: the tile's own address is one HOPS never contacts (netguard;
	// e.g. a name that resolves to one), so nothing was contacted: "blocked,
	// not checked", not a failure. A redirect to such an address is a
	// failure instead (the tile's address answered).
	Blocked bool
	// Reason is short ("connection refused", "HTTP 503", "timed out after
	// 10 s", …); Detail is the full error when it says more.
	Reason string
	Detail string
}

// PlanScan reads the stored config and sorts every tile into "probe" or a
// "not checked" reason. Tiles are in config order. It returns an error when
// the config cannot be read; it never guesses an empty plan.
func (c *Checker) PlanScan() (ScanPlan, error) {
	doc, err := configdoc.Load(c.db)
	if err != nil {
		return ScanPlan{}, err
	}
	var plan ScanPlan
	eff := map[string]configdoc.Effective{}
	str := func(o configdoc.Obj, k string) string { s, _ := o[k].(string); return s }
	configdoc.Walk(doc, func(dash, tab configdoc.Obj, path []configdoc.Obj, node configdoc.Obj) bool {
		if node["kind"] != "tile" {
			return true
		}
		switch str(node, "type") {
		case "note":
			plan.NotChecked.Notes++
			return true
		case "sshScript":
			plan.NotChecked.SSHScripts++
			return true
		}
		u := strings.TrimSpace(str(node, "url"))
		if u == "" {
			plan.NotChecked.NoAddress++
			return true
		}
		// ssh:// is probed as the checker probes it (a TCP connect to its
		// port); http(s) with HEAD/GET; anything else has nothing to probe.
		var host string
		isSSH := strings.HasPrefix(strings.ToLower(u), "ssh://")
		if isSSH {
			addr, err := sshTarget(u)
			if err != nil {
				plan.NotChecked.NotWeb++
				return true
			}
			host, _, _ = net.SplitHostPort(addr)
		} else {
			parsed, perr := url.Parse(u)
			if perr != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
				plan.NotChecked.NotWeb++
				return true
			}
			host = parsed.Hostname()
		}
		// The only addresses not contacted: netguard's fixed safety rule.
		// Status-check settings (tile, folder, tab, dashboard, Global) never
		// stop the scan; they only decide whether the tile is watched.
		if netguard.CheckHost(host) != nil {
			plan.NotChecked.Blocked++
			return true
		}
		t := c.tileNow(dash, tab, path, node, 0)
		plan.Probe = append(plan.Probe, ScanTile{
			Entry:       c.entryFor(eff, dash, node),
			Name:        t.Name,
			DashboardID: t.DashboardID, DashboardPath: t.DashboardPath, DashboardName: t.DashboardName,
			TabID: t.TabID, FolderIDs: t.FolderIDs, Path: t.Path,
			SSH: isSSH, Watched: t.Watched, StoppedBy: t.StoppedBy,
		})
		return true
	})
	return plan, nil
}

// TileNow is where a tile is in the stored config now, and whether it is
// watched: what a kept scan's results are compared with, so a tile deleted,
// moved or given another address since the scan says so.
type TileNow struct {
	ID            string
	Name          string
	URL           string
	DashboardID   string
	DashboardPath string
	DashboardName string
	TabID         string
	FolderIDs     []string
	Path          []string
	Watched       bool
	StoppedBy     string
	// Order is the tile's place in reading order (dashboard, tab, folders).
	Order int
}

// LocateTiles reads the stored config and returns every tile by id. It
// returns an error when the config cannot be read, never an empty map.
func (c *Checker) LocateTiles() (map[string]TileNow, error) {
	doc, err := configdoc.Load(c.db)
	if err != nil {
		return nil, err
	}
	out := map[string]TileNow{}
	n := 0
	configdoc.Walk(doc, func(dash, tab configdoc.Obj, path []configdoc.Obj, node configdoc.Obj) bool {
		if node["kind"] != "tile" {
			return true
		}
		t := c.tileNow(dash, tab, path, node, n)
		n++
		if _, dup := out[t.ID]; !dup && t.ID != "" {
			out[t.ID] = t
		}
		return true
	})
	return out, nil
}

// tileNow is one tile's place and watched state.
func (c *Checker) tileNow(dash, tab configdoc.Obj, path []configdoc.Obj, node configdoc.Obj, order int) TileNow {
	str := func(o configdoc.Obj, k string) string { s, _ := o[k].(string); return s }
	on, src, _ := configdoc.EffectiveStatusChecks(c.settings, dash, tab, path, node)
	stoppedBy := ""
	if src != configdoc.SourceTile {
		stoppedBy = string(src)
	}
	names := []string{str(dash, "name"), str(tab, "name")}
	folderIDs := []string{}
	for _, f := range path {
		names = append(names, str(f, "name"))
		folderIDs = append(folderIDs, str(f, "id"))
	}
	return TileNow{
		ID: str(node, "id"), Name: str(node, "name"), URL: strings.TrimSpace(str(node, "url")),
		DashboardID: str(dash, "id"), DashboardPath: str(dash, "path"), DashboardName: str(dash, "name"),
		TabID: str(tab, "id"), FolderIDs: folderIDs, Path: names,
		Watched: on, StoppedBy: stoppedBy, Order: order,
	}
}

// RunScan probes tiles with at most workers at once and calls onResult (from
// the worker goroutines, so it must be safe for concurrent use) with each
// tile's index and outcome. It returns when every tile is done or ctx ends;
// a probe cut short by ctx is not reported (it has no real answer).
func (c *Checker) RunScan(ctx context.Context, tiles []ScanTile, workers int, onResult func(i int, o ScanOutcome)) {
	if workers < 1 {
		workers = 1
	}
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < workers && w < len(tiles); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				res := c.checkEntryCtx(ctx, tiles[i].Entry)
				if ctx.Err() != nil {
					continue
				}
				reason := res.reason
				if reason == "" {
					reason = res.detail
				}
				o := ScanOutcome{Up: res.status == "up", Blocked: res.blocked, Reason: reason}
				if res.detail != reason {
					o.Detail = res.detail
				}
				onResult(i, o)
			}
		}()
	}
feed:
	for i := range tiles {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()
}

// reasonOf names a failed request's cause in plain words, or "" when it is
// none of the common ones (the full error then says it).
func reasonOf(err error, timeout time.Duration) string {
	var ne net.Error
	var dns *net.DNSError
	switch {
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()):
		return timedOutText(timeout)
	case errors.Is(err, netguard.ErrBlocked):
		return "refused: blocked address"
	case errors.As(err, &dns):
		if dns.IsNotFound {
			return "name not found (DNS)"
		}
		return "name lookup failed (DNS)"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.Is(err, syscall.ECONNRESET):
		return "connection reset"
	case errors.Is(err, syscall.EHOSTUNREACH):
		return "host unreachable"
	case errors.Is(err, syscall.ENETUNREACH):
		return "network unreachable"
	}
	return ""
}
