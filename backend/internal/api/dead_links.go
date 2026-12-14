package api

import (
	"log/slog"
	"net/http"
	"sort"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	statuspkg "github.com/weaversgrainthorpe/HOPS/internal/status"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// deadLink is one tile whose status check has failed without a break for
// longer than status.dead_after_hours, with where it lives so the admin can
// find it ("Locate") and fix or remove it.
type deadLink struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	URL           string   `json:"url"`
	DashboardID   string   `json:"dashboardId"`
	DashboardPath string   `json:"dashboardPath"`
	DashboardName string   `json:"dashboardName"`
	TabID         string   `json:"tabId"`
	FolderIDs     []string `json:"folderIds"`
	// Path is the names from the dashboard down to the tile's folder:
	// dashboard, tab, folders (outermost first).
	Path         []string `json:"path"`
	FailingSince string   `json:"failingSince"`
	LastChecked  string   `json:"lastChecked"`
	LastError    string   `json:"lastError"`
}

// The Dead links report's failures: the page shows them in its "couldn't load" look, with Retry.
const (
	deadLinksTilesUnreadable   = "HOPS couldn't read your dashboards, so it can't list dead links. " + plainerr.ReloadAgain
	deadLinksHistoryUnreadable = "HOPS couldn't read its record of failed checks, so it can't list dead links. " + plainerr.ReloadAgain
)

// handleDeadLinks serves GET /api/dead-links (admin). It reads the tables (phase 3.10 b4b): every link tile and
// its place (store.CheckedTiles), the checked tiles' last results (store.ReadResults: failing_since_at, checked_at
// and the fact), and when status tracking began (data_facts). It never answers with a bare empty list: it says
// whether checks are on globally, how many tiles are checked at all, and when failure tracking began, so the UI
// can tell "nothing is dead" from "nothing is being watched" (and, in a dev build's look-only preview, that the checks
// don't run there: checksNotRunning). The route is the signed-in admin's, so a tile on an
// Admin only dashboard is listed like any other (the badges hide those only from a viewer). Every moment is sent
// as UTC with a Z (tenet 13).
func (r *Router) handleDeadLinks(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.storeDB == nil {
		slog.Error("dead links: cannot read the dashboards", "component", "api", "error", errNoTables)
		writeJSONError(w, deadLinksTilesUnreadable, http.StatusServiceUnavailable)
		return
	}
	ctx := req.Context()
	tiles, err := store.CheckedTiles(ctx, r.storeDB)
	if err != nil {
		slog.Error("dead links: cannot read the dashboards", "component", "api", "error", err)
		writeJSONError(w, deadLinksTilesUnreadable, http.StatusServiceUnavailable)
		return
	}
	// A record of when tracking began is always there (the upgrade writes it, a restore or reset re-stamps it): a
	// missing one is a fault, never an undated history (R3).
	facts, err := store.ReadDataFacts(ctx, r.storeDB)
	if err != nil {
		slog.Error("dead links: cannot read when status tracking began", "component", "api", "error", err)
		writeJSONError(w, deadLinksHistoryUnreadable, http.StatusInternalServerError)
		return
	}
	checked := map[string]store.CheckedTile{}
	ids := []string{}
	for _, t := range tiles {
		if t.On {
			checked[t.ID] = t
			ids = append(ids, t.ID)
		}
	}
	results, err := store.ReadResults(ctx, r.storeDB, ids)
	if err != nil {
		slog.Error("dead links: cannot read the status results", "component", "api", "error", err)
		writeJSONError(w, deadLinksHistoryUnreadable, http.StatusInternalServerError)
		return
	}

	hours := r.settings.Int(settings.KeyStatusDeadAfterHours)
	if hours < 1 {
		hours = 168
	}
	// HOPS's one clock (hopstime), the same one that stamped failing_since_at.
	cutoff := time.UnixMilli(hopstime.NowMillis()).UTC().Add(-time.Duration(hours) * time.Hour)

	// In a dev build's look-only preview the checks don't run: the page says so (notRunning), and the copy's kept
	// failures aren't listed as today's (as its badges, lookOnlyStatus). Always "" in a release build.
	notRunning := lookOnlyDeadLinks(r.config)
	if notRunning != "" {
		results = nil
	}

	links := []deadLink{}
	for _, row := range results {
		t, ok := checked[row.ItemID]
		if !ok || row.Outcome == store.OutcomeOK {
			continue
		}
		// A failure whose start isn't kept stays in the report (its start unknown, sent as ""), never quietly
		// dropped (Task 162, L8).
		failingSince := ""
		if !row.FailingSince.IsZero() {
			if !row.FailingSince.Before(cutoff) {
				continue
			}
			failingSince = hopstime.MillisText(row.FailingSince.UnixMilli())
		}
		fact := statuspkg.Fact{Outcome: row.Outcome, HTTPCode: row.HTTPCode}
		links = append(links, deadLink{
			ID: t.ID, Name: t.Name, URL: t.URL,
			DashboardID: t.DashboardID, DashboardPath: t.DashboardPath, DashboardName: t.Dashboard,
			TabID: t.TabID, FolderIDs: append([]string{}, t.FolderIDs...),
			Path:         append([]string{t.Dashboard, t.Tab}, t.Folders...),
			FailingSince: failingSince, LastChecked: hopstime.MillisText(row.CheckedAt.UnixMilli()),
			LastError: fact.DeadLinksWords(t),
		})
	}
	// Longest-failing first (an unknown start first of all: it may be the oldest), then by name.
	sort.SliceStable(links, func(i, j int) bool {
		if links[i].FailingSince != links[j].FailingSince {
			return links[i].FailingSince < links[j].FailingSince
		}
		return links[i].Name < links[j].Name
	})

	historyStarted := ""
	if facts.StatusTrackingSinceAt > 0 {
		historyStarted = hopstime.MillisText(facts.StatusTrackingSinceAt)
	}
	writeJSON(w, map[string]any{
		"checksEnabled":    r.settings.Bool(settings.KeyStatusChecksEnabled),
		"thresholdHours":   hours,
		"historyStartedAt": historyStarted,
		"checkedTiles":     len(ids),
		"checksNotRunning": notRunning,
		"links":            links,
	})
}
