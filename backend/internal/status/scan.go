package status

import (
	"context"
	"log/slog"
	"net"
	"net/url"
	"strings"
	"sync"

	"github.com/weaversgrainthorpe/HOPS/internal/netguard"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// This file is the one-off "Check all links now" scan of Settings ›
// Dashboards › Dead links. It probes every link tile's address (http(s), and
// ssh:// with a TCP connect), whatever its status-check settings at any level
// (tile, folder, tab, dashboard, Global), with the checker's own guarded
// client and probe code (checkEntryCtx: same SSRF guard, timeout and rules).
// The only addresses it never contacts are netguard's fixed refusals. It records nothing:
// no tile_status row, no backoff, so a scan never starts or stops the dead-link clock.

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
	// StoppedBy names the Disabled level that stops the
	// tile's status checks ("global", "dashboard", "tab", "folder"),
	// or "" when nothing above it does. Turning the tile's own
	// check On would not make such a tile watched.
	StoppedBy string
	// InsideHOPS: the tile is set to open Inside HOPS (a web address). The
	// scan asks such a site whether it lets HOPS show it, in the same one
	// request, once the caller sets Entry.FrameOrigin.
	InsideHOPS bool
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
	// Reason is the tile badge's own words, after its status ("Offline:
	// the site didn't answer, as nothing is listening at that address", "Answering
	// with an error: page not found (404)"): never a raw error, which goes to
	// the log when it has no plain cause.
	Reason string
	// Kind groups the failure for the results list's Reason filter: timeout,
	// connect, http4, http5 or other.
	Kind string
	// Frame: whether the site opens Inside HOPS, when the tile's
	// Entry.FrameOrigin asked (nil otherwise).
	Frame *FrameVerdict
}

// PlanScan reads the tiles (store.ScanTiles, on the tables) and sorts every
// tile into "probe" or a "not checked" reason. Tiles are in reading order
// (dashboard, tab, folders). It returns an error when the tables cannot be
// read; it never guesses an empty plan.
func (c *Checker) PlanScan() (ScanPlan, error) {
	read, err := store.ScanTiles(context.Background(), c.db)
	if err != nil {
		return ScanPlan{}, err
	}
	plan := ScanPlan{NotChecked: NotChecked{Notes: read.Notes, SSHScripts: read.Scripts}}
	for i, t := range read.Tiles {
		u := strings.TrimSpace(t.URL)
		if u == "" {
			plan.NotChecked.NoAddress++
			continue
		}
		// ssh:// is probed as the checker probes it (a TCP connect to its
		// port); http(s) with HEAD/GET; anything else has nothing to probe.
		var host string
		isSSH := strings.HasPrefix(strings.ToLower(u), "ssh://")
		if isSSH {
			addr, err := sshTarget(u)
			if err != nil {
				plan.NotChecked.NotWeb++
				continue
			}
			host, _, _ = net.SplitHostPort(addr)
		} else {
			parsed, perr := url.Parse(u)
			if perr != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
				plan.NotChecked.NotWeb++
				continue
			}
			host = parsed.Hostname()
		}
		// The only addresses not contacted: netguard's fixed safety rule.
		// Status-check settings (tile, folder, tab, dashboard, Global) never
		// stop the scan; they only decide whether the tile is watched.
		if netguard.CheckHost(host) != nil {
			plan.NotChecked.Blocked++
			continue
		}
		now := tileNow(t, i)
		e := entryOf(t)
		e.URL = u
		plan.Probe = append(plan.Probe, ScanTile{
			Entry:       e,
			Name:        now.Name,
			DashboardID: now.DashboardID, DashboardPath: now.DashboardPath, DashboardName: now.DashboardName,
			TabID: now.TabID, FolderIDs: now.FolderIDs, Path: now.Path,
			SSH: isSSH, Watched: now.Watched, StoppedBy: now.StoppedBy,
			InsideHOPS: !isSSH && now.InsideHOPS,
		})
	}
	return plan, nil
}

// TileNow is where a tile is now, and whether it is watched: what a kept
// scan's results are compared with, so a tile deleted, moved or given another
// address since the scan says so.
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
	// InsideHOPS: its "When clicked, open" is Inside HOPS.
	InsideHOPS bool
	// Order is the tile's place in reading order (dashboard, tab, folders).
	Order int
}

// LocateTiles reads every link tile (store.ScanTiles; the only tiles a scan
// probes) by id. It returns an error when the tables cannot be read, never an
// empty map.
func (c *Checker) LocateTiles() (map[string]TileNow, error) {
	read, err := store.ScanTiles(context.Background(), c.db)
	if err != nil {
		return nil, err
	}
	out := make(map[string]TileNow, len(read.Tiles))
	for i, t := range read.Tiles {
		out[t.ID] = tileNow(t, i)
	}
	return out, nil
}

// tileNow is one tile's place and watched state.
func tileNow(t store.CheckedTile, order int) TileNow {
	stoppedBy := ""
	if t.Source != store.SourceTile {
		stoppedBy = string(t.Source)
	}
	return TileNow{
		ID: t.ID, Name: t.Name, URL: strings.TrimSpace(t.URL),
		DashboardID: t.DashboardID, DashboardPath: t.DashboardPath, DashboardName: t.Dashboard,
		TabID: t.TabID, FolderIDs: append([]string{}, t.FolderIDs...),
		Path:    append([]string{t.Dashboard, t.Tab}, t.Folders...),
		Watched: t.On, StoppedBy: stoppedBy, InsideHOPS: t.InsideHOPS, Order: order,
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
				o := ScanOutcome{Up: res.status == "up", Blocked: res.blocked}
				if tiles[i].Entry.FrameOrigin != "" {
					f := res.frame
					o.Frame = &f
				}
				if !o.Up {
					e := tiles[i].Entry
					o.Reason = factOf(res).DeadLinksWords(store.CheckedTile{ID: e.ID, URL: e.URL, TimeoutSeconds: e.TimeoutSeconds, Rules: e.Rules})
					o.Kind = scanKind(res)
					if res.rawLog != "" {
						slog.Warn("check all links: a tile failed with no plain cause", "component", "status", "tile", res.entryID, "error", res.rawLog)
					}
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

// scanKind is a failed check's group for the Reason filter: by its answer
// code when it answered (so "Only these answer codes" refusals group by code
// too), else by the cause of the failure.
func scanKind(res statusCheckResult) string {
	switch {
	case res.httpCode >= 400 && res.httpCode < 500:
		return "http4"
	case res.httpCode >= 500 && res.httpCode < 600:
		return "http5"
	}
	switch res.cause {
	case causeTimeout:
		return "timeout"
	case causeNameNotFound, causeNameLookup, causeRefused, causeReset, causeHostUnreachable, causeNetUnreachable:
		return "connect"
	}
	return "other"
}
