package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// apiError is an error that carries the HTTP status and JSON body to send.
type apiError struct {
	status int
	body   map[string]interface{}
	// cause is what the plain words stand for (HOPS's own check's problems, kept off the screen), for a caller that
	// tells refusals apart by their type (Settings › Database check, saveRefusalFinding); nil for most.
	cause error
}

func (e *apiError) Error() string { return fmt.Sprint(e.body["error"]) }
func (e *apiError) Unwrap() error { return e.cause }

// dashboardGoneText is the refusal for a dashboard that no longer exists (it
// was deleted, or this page is out of date). It never names the id.
const dashboardGoneText = "That dashboard is no longer on HOPS. Reload the page."

func newAPIError(status int, msg string) *apiError {
	return &apiError{status: status, body: map[string]interface{}{"error": msg, "status": status}}
}

func conflictError(dashboardID string, current int) *apiError {
	e := newAPIError(http.StatusConflict, "conflict")
	e.body["detail"] = "This dashboard was changed by someone else since you loaded it. Reload and re-apply your change."
	e.body["dashboardId"] = dashboardID
	e.body["currentRevision"] = current
	return e
}

func writeAPIError(w http.ResponseWriter, err error) {
	var ae *apiError
	if !errors.As(err, &ae) {
		// Not an answer HOPS worded: the raw error goes to the log only.
		ae = plainAPIError(http.StatusInternalServerError, "HOPS hit a problem", err)
	}
	if ae.cause != nil {
		// HOPS's own check's problems, kept off the screen: logged here, once for each refusal (review 3.6c list r18, R18-3).
		slog.Warn("a change was refused by HOPS's own check", "component", "dashboards", "problems", verifyProblems(ae.cause))
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(ae.status)
	if err := json.NewEncoder(w).Encode(ae.body); err != nil {
		slog.Error("failed to encode error response", "error", err)
	}
}

// migrationGuard writes the 503 for a failed start-up upgrade and returns false when it failed. Every endpoint touching the config doc calls it. Only the signed-in admin is told what happened (the
// kind and what will help, in plain words; the technical words are in HOPS's log, written when it failed, never sent:
// owner, 2026-12-08, "failure technical details should go"); anyone else is sent only that HOPS isn't available
// ("unavailable", no words, kind or hint: owner, 2026-11-30, R2 "Who is told why"), and the page says so with a
// Sign in.
func (r *Router) migrationGuard(w http.ResponseWriter, req *http.Request) bool {
	if !r.upgrade.Failed {
		return true
	}
	admin, err := r.adminState(req)
	if err != nil {
		writeSessionStoreError(w, err)
		return false
	}
	if !admin {
		writeAPIError(w, &apiError{status: http.StatusServiceUnavailable, body: map[string]interface{}{
			"error": unavailableCode, "status": http.StatusServiceUnavailable}})
		return false
	}
	body := map[string]interface{}{
		"error":  "migration_failed",
		"status": http.StatusServiceUnavailable,
		"kind":   UpgradeFailedKind,
		// The upgrade's words end bare (they are also put inside other sentences): the page shows them as a sentence
		// (review R24-6).
		"backupHint": sentence(r.upgrade.Plain),
	}
	if r.upgrade.Report {
		body["report"] = true // the upgrade's words ask for a report: the page gives where
	}
	writeAPIError(w, &apiError{status: http.StatusServiceUnavailable, body: body})
	return false
}

// unavailableCode is the whole answer anyone but the signed-in admin gets while HOPS is unavailable.
const unavailableCode = "unavailable"

// publicLoadErrText is what a signed-out caller is told when the stored
// dashboards can't be read: a visible failure, but no internal error text.
const publicLoadErrText = "HOPS couldn't read its dashboards. The details are in HOPS's log."

// intRevision reads a JSON-decoded revision number.
func intRevision(v any) (int, bool) {
	f, ok := v.(float64)
	if !ok || f != float64(int(f)) {
		return 0, false
	}
	return int(f), true
}

// storedDashboards indexes the stored doc's dashboards by id.
func storedDashboards(doc configdoc.Obj) map[string]configdoc.Obj {
	out := map[string]configdoc.Obj{}
	l, _ := doc["dashboards"].([]any)
	for _, d := range l {
		if m, ok := d.(configdoc.Obj); ok {
			if id, ok := m["id"].(string); ok {
				out[id] = m
			}
		}
	}
	return out
}

// normPath compares dashboard paths the way the UI routes them: every
// leading "/" is dropped and one is added back ("x", "/x" and "//x" reach the
// same dashboard). The frontend's normPath (stores/config.ts) uses the same rule.
func normPath(p string) string { return "/" + strings.TrimLeft(p, "/") }

// reservedDashboardSegments are first path segments HOPS itself serves (configdoc's one list, which the store's
// address rule uses too).
var reservedDashboardSegments = configdoc.ReservedDashboardSegments

// handleDashboards dispatches /api/dashboards/{id}, /api/dashboards/{id}/settings and
// /api/dashboards/{id}/edit-lease (edit_lease.go).
func (r *Router) handleDashboards(w http.ResponseWriter, req *http.Request) {
	if !r.migrationGuard(w, req) {
		return
	}
	rest := strings.TrimPrefix(req.URL.Path, "/api/dashboards/")
	id, sub, _ := strings.Cut(rest, "/")
	if id == "" {
		writeDevRefusal(w, "Dashboard id required", http.StatusBadRequest)
		return
	}
	// Every write and read here is the tables' (dashboards_tables.go). The literal segments "delete", "order" and
	// "transfer" are collection routes, not dashboard ids, and are matched before any {id} route.
	switch {
	case id == "delete" && sub == "" && req.Method == http.MethodPost:
		r.deleteDashboardsInTables(w, req)
	case id == "order" && sub == "" && req.Method == http.MethodPut:
		r.reorderDashboardsInTables(w, req)
	case id == "transfer" && sub == "" && req.Method == http.MethodPost:
		r.transferInTables(w, req)
	case id == "transfer" && sub == "undo" && req.Method == http.MethodPost:
		r.undoInTables(w, req)
	case sub == "" && (id == "order" || id == "transfer"):
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	case sub == "" && req.Method == http.MethodPut:
		r.saveDashboardInTables(w, req, id)
	case sub == "" && req.Method == http.MethodDelete:
		r.deleteDashboardInTables(w, req, id)
	case sub == "settings" && req.Method == http.MethodGet:
		r.dashboardSettingsFromTables(w, req, id)
	case sub == "duplicate" && req.Method == http.MethodPost:
		r.duplicateDashboardInTables(w, req, id)
	case sub == "edit-lease":
		r.handleEditLease(w, req, id)
	case sub == "" || sub == "settings" || sub == "duplicate":
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	default:
		writeJSONError(w, "That's no longer on HOPS. Reload the page.", http.StatusNotFound)
	}
}

// settingJSONKeys are the six per-dashboard override keys.
func settingJSONKeys() []string {
	keys := make([]string, 0, len(configdoc.SettingKeys))
	for k := range configdoc.SettingKeys {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
