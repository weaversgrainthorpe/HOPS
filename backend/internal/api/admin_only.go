package api

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// "Admin only" dashboards (Task 93). A dashboard marked adminOnly is for a signed-in admin only:
// a request without a full sign-in (no session, a bad or expired one, or one that still owes a
// password change: adminState) is never sent it, its tiles, its name, id or path, nor anything
// about its tiles (status, script runs and their computers). To such a caller it is exactly as if
// it did not exist: every answer is the one an unknown id gets.
//
// visibleEntries is THE one filter. Every public read of the dashboards goes through it:
//
//	GET /api/config (and ?dashboard=)    handleGetConfigFromTables
//	GET /api/config/dashboard/{id}       handleConfigDashboardFromTables
//
// Status badges and script runs read the tables, which decide (an Admin only dashboard there is unknown to a viewer):
//
//	GET /api/status/{id}, /api/status    handleGetStatus, handleGetStatusBatch (statusesOf: store.CheckedTilesOf)
//	POST /api/runs, GET /api/runs/tile   scriptTile (store.ScriptTileOn)
//	GET /api/runs/computers              handleRunComputers (store.ScriptTilesOf)
//	GET /api/runs?dashboardId=           handleRuns (dashboardHiddenFromViewer)
//	GET /api/runs/{id}/events, POST /api/runs/{id}/stop   runReachable (dashboardHiddenFromViewer)
//
// Everything else that carries dashboards (export, backups, Settings › Dashboards and the editor's
// writes) needs a session already. So do the icon and picture libraries (GET /api/icons,
// /api/icon-categories, /api/backgrounds: router.go adminRead), since an icon found for a tile is
// named after the tile; tiles load their pictures from the public file routes (/pictures/, /presets/,
// /api/icons/dashboard/), which carry no names. A viewer's open run stream ends once its
// dashboard is hidden (runStillVisible).

// dashboardHiddenFromViewer reports whether a caller who is not signed in must be answered as if
// dashboardID did not exist (script runs: their list and a run's events and Stop). The tables decide: a
// dashboard they don't hold, or hold as Admin only, is hidden. Signed in: never (no read). When the
// dashboards can't be read it has answered with the failure and returns ok=false.
func (r *Router) dashboardHiddenFromViewer(w http.ResponseWriter, dashboardID string, signedIn bool) (hidden, ok bool) {
	if signedIn {
		return false, true
	}
	hidden, err := r.hiddenFromViewer(dashboardID)
	if err != nil {
		slog.Error("admin-only check: can't read the dashboards", "component", "api", "error", err)
		writeCode(w, http.StatusServiceUnavailable, "config-unreadable", dashboardsUnreadable(false))
		return false, false
	}
	return hidden, true
}

// hiddenFromViewer: dashboardID is not one the tables hold open to anyone (unknown there, or Admin only). err:
// the tables couldn't be read (never "visible").
func (r *Router) hiddenFromViewer(dashboardID string) (bool, error) {
	index, err := store.Index(context.Background(), r.storeDB)
	if err != nil {
		return false, err
	}
	for _, e := range index {
		if e.ID == dashboardID {
			return e.AdminOnly, nil
		}
	}
	return true, nil
}
