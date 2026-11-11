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
// Dashboards › Dead links. It probes every link tile's address, status check
// on or off, with the checker's own guarded client and probe code
// (checkEntryCtx: same SSRF guard, timeout and rules). It records nothing:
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
	// Watched: the tile's own status check is already On (and nothing above
	// it is Disabled, or it would not be probed), so it already feeds the
	// dead-link history.
	Watched bool
}

// NotChecked counts the tiles a scan does not probe, by why.
type NotChecked struct {
	SSH        int `json:"ssh"`        // link tiles with an ssh:// address
	SSHScripts int `json:"sshScripts"` // SSH script tiles
	Notes      int `json:"notes"`      // note tiles
	NoAddress  int `json:"noAddress"`  // link tiles with no address
	NotWeb     int `json:"notWeb"`     // an address that isn't http(s) or ssh
	Blocked    int `json:"blocked"`    // a Disabled (or wrong-typed) gate stops their status checks
	Refused    int `json:"refused"`    // an address HOPS never contacts (link-local, cloud metadata, …)
}

// ScanPlan is what a scan will probe and what it won't.
type ScanPlan struct {
	Probe      []ScanTile
	NotChecked NotChecked
	// GlobalOff: status checks are Disabled in Global settings, so every
	// link tile is blocked and nothing is probed.
	GlobalOff bool
}

// ScanOutcome is one probe's answer.
type ScanOutcome struct {
	Up bool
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
		if strings.HasPrefix(strings.ToLower(u), "ssh://") {
			plan.NotChecked.SSH++
			return true
		}
		parsed, perr := url.Parse(u)
		if perr != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
			plan.NotChecked.NotWeb++
			return true
		}
		// The status-check gates decide as they do for the checker: a tile
		// whose dashboard, tab or folder (or Global settings) is Disabled,
		// or holds a wrong-typed value, is blocked and never probed. Only
		// the tile's own On/Off is ignored: that is what the scan is for.
		on, src, _ := configdoc.EffectiveStatusChecks(c.settings, dash, tab, path, node)
		if src == configdoc.SourceGlobal {
			plan.GlobalOff = true
		}
		if src != configdoc.SourceTile {
			plan.NotChecked.Blocked++
			return true
		}
		if netguard.CheckHost(parsed.Hostname()) != nil {
			plan.NotChecked.Refused++
			return true
		}
		names := []string{str(dash, "name"), str(tab, "name")}
		folderIDs := []string{}
		for _, f := range path {
			names = append(names, str(f, "name"))
			folderIDs = append(folderIDs, str(f, "id"))
		}
		plan.Probe = append(plan.Probe, ScanTile{
			Entry:       c.entryFor(eff, dash, node),
			Name:        str(node, "name"),
			DashboardID: str(dash, "id"), DashboardPath: str(dash, "path"), DashboardName: str(dash, "name"),
			TabID: str(tab, "id"), FolderIDs: folderIDs, Path: names,
			Watched: on,
		})
		return true
	})
	return plan, nil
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
				o := ScanOutcome{Up: res.status == "up", Reason: reason}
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
