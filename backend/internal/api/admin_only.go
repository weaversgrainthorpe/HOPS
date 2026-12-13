package api

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// "Admin only" dashboards (Task 93). A dashboard marked adminOnly is for a signed-in admin only:
// a request without a full sign-in (no session, a bad or expired one, or one that still owes a
// password change: adminState) is never sent it, its tiles, its name, id or path, nor anything
// about its tiles (status, script runs and their computers). To such a caller it is exactly as if
// it did not exist: every answer is the one an unknown id gets.
//
// visibleDoc is THE one filter. Every public read of the dashboards goes through it:
//
//	GET /api/config (and ?dashboard=)    publicDoc
//	GET /api/config/dashboard/{id}       publicDoc (loadPublicView)
//	GET /api/status/{id}, /api/status    handleGetStatus, handleGetStatusBatch (statusOf)
//
// Script runs read the tables, which decide (an Admin only dashboard there is unknown to a viewer):
//
//	POST /api/runs, GET /api/runs/tile   scriptTile (store.ScriptTileOn)
//	GET /api/runs/computers              handleRunComputers (store.ScriptTilesOf)
//	GET /api/runs?dashboardId=           handleRuns (dashboardHiddenFromViewer)
//	GET /api/runs/{id}/events, POST /api/runs/{id}/stop   runReachable (dashboardHiddenFromViewer)
//
// Everything else that carries dashboards (export, backups, Settings › Dashboards and the editor's
// writes) needs a session already. So do the icon and picture libraries (GET /api/icons,
// /api/icon-categories, /api/backgrounds: router.go adminRead), since an icon found for a tile is
// named after the tile; tiles load their pictures from the public file routes (/icons/, /backgrounds/,
// /presets/, /api/icons/dashboard/), which carry no names. A viewer's open run stream ends once its
// dashboard is hidden (runStillVisible).

// isAdminOnly reports whether a stored dashboard is for the admin only. It fails closed: any value
// but absent or false hides it (the verifier refuses anything but true or false on a save).
func isAdminOnly(d configdoc.Obj) bool {
	v, has := d["adminOnly"]
	return has && v != nil && v != false
}

// visibleDoc is the stored document as the caller may see it: itself for a signed-in admin; for
// anyone else a shallow copy without the admin-only dashboards. The stored document is never
// changed.
func visibleDoc(stored configdoc.Obj, admin bool) configdoc.Obj {
	if admin || stored == nil {
		return stored
	}
	raw, _ := stored["dashboards"].([]any)
	kept := make([]any, 0, len(raw))
	for _, d := range raw {
		if dm, ok := d.(configdoc.Obj); ok && isAdminOnly(dm) {
			continue
		}
		kept = append(kept, d)
	}
	out := make(configdoc.Obj, len(stored))
	for k, v := range stored {
		out[k] = v
	}
	out["dashboards"] = kept
	return out
}

// everyDashboardAdminOnly is true when there are dashboards and every one is admin only: a viewer
// is then told "The dashboards here are for the admin only." rather than "No dashboards yet" (the
// one hint the owner's ruling allows).
func everyDashboardAdminOnly(stored configdoc.Obj) bool {
	raw, _ := stored["dashboards"].([]any)
	if len(raw) == 0 {
		return false
	}
	for _, d := range raw {
		dm, ok := d.(configdoc.Obj)
		if !ok || !isAdminOnly(dm) {
			return false
		}
	}
	return true
}

// viewerDoc is the old document (which the status checks and script runs still read until their phases) as the
// caller may see it. Once the new tables hold the dashboards (phase 3.2: saves write there), who may see a
// dashboard is the TABLES' answer: for anyone not signed in, a dashboard is kept only when the tables have it
// and it isn't Admin only there, so a dashboard made Admin only (or deleted) by a new save is unknown to a
// viewer at once (R17). err: the tables couldn't be read; the caller answers with that failure (never
// "visible").
func (r *Router) viewerDoc(ctx context.Context, doc configdoc.Obj, signedIn bool) (configdoc.Obj, error) {
	doc = visibleDoc(doc, signedIn)
	if signedIn || r.storeDB == nil || doc == nil {
		return doc, nil
	}
	index, err := store.Index(ctx, r.storeDB)
	if err != nil {
		return nil, err
	}
	open := map[string]bool{}
	for _, e := range index {
		if !e.AdminOnly {
			open[e.ID] = true
		}
	}
	raw, _ := doc["dashboards"].([]any)
	kept := make([]any, 0, len(raw))
	for _, d := range raw {
		if dm, ok := d.(configdoc.Obj); ok {
			if id, _ := dm["id"].(string); open[id] {
				kept = append(kept, d)
			}
		}
	}
	out := make(configdoc.Obj, len(doc))
	for k, v := range doc {
		out[k] = v
	}
	out["dashboards"] = kept
	return out, nil
}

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
		writeCode(w, http.StatusServiceUnavailable, "config-unreadable", dashboardsUnreadable)
		return false, false
	}
	return hidden, true
}

// hiddenFromViewer: dashboardID is not one the tables hold open to anyone (unknown there, or Admin only). err:
// the tables couldn't be read (never "visible").
func (r *Router) hiddenFromViewer(dashboardID string) (bool, error) {
	if r.storeDB == nil {
		return false, errNoTables
	}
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
