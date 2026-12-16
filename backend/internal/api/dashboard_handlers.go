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
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
	"github.com/weaversgrainthorpe/HOPS/internal/version"
)

// upgradeBackupPlace names this HOPS's safety backup before the upgrade as Settings › Backups shows it
// (one name for every upgrade backup, owner 2026-11-28).
var upgradeBackupPlace = "Settings › Backups, the one named Before the upgrade to " + version.Release(version.String())

var migrationBackupHint = "HOPS saved a complete copy of your HOPS 2 data before upgrading (" + upgradeBackupPlace + "); HOPS 2.2.1 can restore it (the Installation & Deployment Guide, Rolling back from 3.x to 2.2.1, says how)"

// migrationHint is what will help for each kind of failed migration.
func migrationHint(kind string) string {
	switch kind {
	case configdoc.MigrationFailBackup:
		return "HOPS could not save a copy of your HOPS 2 data first, so it converted nothing; the data is untouched and HOPS 2.2.1 opens it as before"
	case configdoc.MigrationFailLayout:
		return "this is data from a pre-release HOPS 3 build, which this HOPS has no update path from, so it changed nothing"
	case configdoc.MigrationFailLayoutUpgrade:
		return "HOPS could not convert your dashboards to the new layout. Nothing was changed; a copy was saved first (" + upgradeBackupPlace + "). HOPS 3.1 still opens your data as before; please report the problem, " + plainerr.ReportWithLogFile
	case configdoc.MigrationFailLayoutUpgradeBackup:
		return "HOPS could not save a copy of your data first, so it converted nothing; your data is untouched and HOPS 3.1 opens it as before"
	case configdoc.MigrationFailCorrupt:
		return "the stored configuration can't be read; restore a recent backup (Settings › Backups, or a hops-backup-*.db file from the backups folder)"
	}
	return migrationBackupHint
}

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

// migrationGuard writes the 503 for a failed start-up (a migration or an upgrade) and returns false when it
// failed. Every endpoint touching the config doc calls it. Only the signed-in admin is told what happened (the
// kind and what will help, in plain words; the technical words are in HOPS's log, written when it failed, never sent:
// owner, 2026-12-08, "failure technical details should go"); anyone else is sent only that HOPS isn't available
// ("unavailable", no words, kind or hint: owner, 2026-11-30, R2 "Who is told why"), and the page says so with a
// Sign in.
func (r *Router) migrationGuard(w http.ResponseWriter, req *http.Request) bool {
	if !r.migration.Failed {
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
		"error":      "migration_failed",
		"status":     http.StatusServiceUnavailable,
		"kind":       r.migration.Kind,
		"backupHint": r.migrationHintFor(r.migration.Kind),
	}
	if r.migration.Kind == UpgradeFailedKind {
		// The upgrade's words end bare (they are also put inside other sentences): the page shows them as a sentence
		// (review R24-6).
		body["backupHint"] = sentence(r.upgrade.Plain)
	}
	if r.migration.Kind == UpgradeFailedKind && r.upgrade.Report {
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

// dashboardPathProblem says why p cannot be stored as a dashboard path (a
// sentence), or ""
// when it is fine. A backslash or an ASCII control character can make a
// browser resolve the path off-origin; leading/trailing whitespace is
// invisible and ambiguous. Twin of the browser's dashboardPathProblem
// (frontend/src/lib/utils/dashboardPath.ts), with the same words; shared
// cases: backend/internal/api/testdata/dashboard_name_path_rules.json.
func dashboardPathProblem(p string) string {
	if why := store.DashboardAddressSpaces(p); why != "" {
		return why
	}
	first := strings.ToLower(strings.SplitN(strings.TrimLeft(p, "/"), "/", 2)[0])
	if reservedDashboardSegments[first] {
		return fmt.Sprintf("/%s is one of HOPS's own pages, so a dashboard can't use it. Choose another address", first)
	}
	return store.DashboardAddressCharacters(p)
}

// reservedDashboardSegments are first path segments HOPS itself serves (configdoc's one list, which the store's import
// uses too).
var reservedDashboardSegments = configdoc.ReservedDashboardSegments

// unsafePathError is the 400 for a write that would set an unsafe path on d.
func unsafePathError(d map[string]interface{}) *apiError {
	p, ok := d["path"].(string)
	if !ok {
		return nil
	}
	return pathRefusal(dashboardLabel(d), p)
}

// pathRefusal is the 400 for a save that would give the dashboard called name the address p, when the shared rule
// (dashboardPathProblem) refuses it, or nil. p is checked as it was sent, before it is stored in its one form
// (normPath): " /x" would otherwise be stored as "/ /x".
func pathRefusal(name, p string) *apiError {
	if why := dashboardPathProblem(p); why != "" {
		return newAPIError(http.StatusBadRequest, fmt.Sprintf("Not saved: the address of the dashboard %q can't be used. %s.", untitled(name), why))
	}
	return nil
}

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
