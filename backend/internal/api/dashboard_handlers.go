package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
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
		return "this is data from a pre-release HOPS 3 build, which has no update path; see the detail"
	case configdoc.MigrationFailLayoutUpgrade:
		return "HOPS could not convert your dashboards to the new layout. Nothing was changed; a copy was saved first (" + upgradeBackupPlace + "). HOPS 3.1 still opens your data as before; please report the detail shown here"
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
}

func (e *apiError) Error() string { return fmt.Sprint(e.body["error"]) }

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

// layoutVersionError is the 409 layout_version_mismatch for a
// placement-carrying write whose layoutVersion is not
// configdoc.LayoutVersion, or nil when it is. A page loaded
// before HOPS was updated runs older code that holds the old layout form;
// storing it would put a layout the server no longer reads behind a "saved"
// toast. The request is refused before the document is read, so nothing
// changes.
func layoutVersionError(v any) *apiError {
	if f, ok := v.(float64); ok && f == configdoc.LayoutVersion {
		return nil
	}
	e := newAPIError(http.StatusConflict, "layout_version_mismatch")
	e.body["detail"] = "HOPS was updated since this page was loaded, so this change was not saved; reload the page, then make the change again."
	e.body["layoutVersion"] = configdoc.LayoutVersion
	return e
}

func writeAPIError(w http.ResponseWriter, err error) {
	var ae *apiError
	if !errors.As(err, &ae) {
		// Not an answer HOPS worded: the raw error goes to the log only.
		ae = plainAPIError(http.StatusInternalServerError, "HOPS hit a problem", err)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(ae.status)
	if err := json.NewEncoder(w).Encode(ae.body); err != nil {
		slog.Error("failed to encode error response", "error", err)
	}
}

// migrationGuard writes the 503 for a failed start-up (a migration or an upgrade) and returns false when it
// failed. Every endpoint touching the config doc calls it. Only the signed-in admin is told what happened (the
// kind, the detail, which can name the data folder, and what will help); anyone else is sent only that HOPS
// isn't available ("unavailable", no words, kind or hint: owner, 2026-11-30, R2 "Who is told why"), and the
// page says so with a Sign in.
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
		"detail":     r.migration.Detail,
		"backupHint": r.migrationHintFor(r.migration.Kind),
	}
	if r.migration.Kind == UpgradeFailedKind && r.upgrade.Report {
		body["report"] = true // the upgrade's words ask for a report: the page gives where
	}
	writeAPIError(w, &apiError{status: http.StatusServiceUnavailable, body: body})
	return false
}

// unavailableCode is the whole answer anyone but the signed-in admin gets while HOPS is unavailable.
const unavailableCode = "unavailable"

// loadErr maps a configdoc.Load failure to a visible 500.
func loadErr(err error) *apiError {
	return plainAPIError(http.StatusInternalServerError, "HOPS couldn't read your saved dashboards", err)
}

// renumberVisibleOrder gives the dashboards a signed-out visitor sees the
// orders 0, 1, 2… in their stored order, so gaps never show how many Admin
// only dashboards sit between them. dashes holds publicDoc's own copies, so
// the stored document is untouched. A dashboard with no usable order stays
// last, as orderKey sorts it.
func renumberVisibleOrder(dashes []any) {
	var vis []configdoc.Obj
	for _, d := range dashes {
		if dm, ok := d.(configdoc.Obj); ok {
			vis = append(vis, dm)
		}
	}
	sort.SliceStable(vis, func(i, j int) bool { return orderKey(vis[i]) < orderKey(vis[j]) })
	for i, dm := range vis {
		if math.IsInf(orderKey(dm), 1) {
			continue
		}
		dm["order"] = float64(i)
	}
}

// publicLoadErrText is what a signed-out caller is told when the stored
// dashboards can't be read: a visible failure, but no internal error text.
const publicLoadErrText = "HOPS couldn't read its dashboards. The details are in HOPS's log."

// publicLoadErr is loadErr for a public read: an admin gets the reason, a
// signed-out caller the plain words (the reason goes to HOPS's log).
func publicLoadErr(err error, signedIn bool) *apiError {
	if signedIn {
		return loadErr(err)
	}
	slog.Error("public config read: can't read the dashboards", "component", "api", "error", err)
	return newAPIError(http.StatusInternalServerError, publicLoadErrText)
}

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
	if p != strings.TrimSpace(p) {
		return "Remove the spaces at the start or end of the address"
	}
	first := strings.ToLower(strings.SplitN(strings.TrimLeft(p, "/"), "/", 2)[0])
	if reservedDashboardSegments[first] {
		return fmt.Sprintf("/%s is one of HOPS's own pages, so a dashboard can't use it. Choose another address", first)
	}
	for _, r := range p {
		if r == '\\' {
			return `The address has a backslash ("\") in it`
		}
		if r < 0x20 || r == 0x7f {
			return "The address has a character that can't be used"
		}
	}
	return ""
}

// reservedDashboardSegments are first path segments HOPS itself serves (frontend pages and server
// routes): a dashboard there would be shadowed and unreachable.
var reservedDashboardSegments = map[string]bool{
	"add": true, "admin": true, "settings": true, "api": true, "icons": true,
	"backgrounds": true, "presets": true, "_app": true,
}

// unsafePathError is the 400 for a write that would set an unsafe path on d.
func unsafePathError(d map[string]interface{}) *apiError {
	p, ok := d["path"].(string)
	if !ok {
		return nil
	}
	if why := dashboardPathProblem(p); why != "" {
		return newAPIError(http.StatusBadRequest, fmt.Sprintf("Not saved: the address of the dashboard %q can't be used. %s.", dashboardLabel(d), why))
	}
	return nil
}

// pathChanged reports whether body sets a path different from prev's (or prev
// is absent). Only a path being set is checked, so an older stored path never
// blocks unrelated saves.
func pathChanged(prev configdoc.Obj, body map[string]interface{}) bool {
	if prev == nil {
		return true
	}
	pp, _ := prev["path"].(string)
	bp, _ := body["path"].(string)
	return pp != bp
}

// storedRevision reads a stored dashboard's revision; a missing or
// non-numeric one is a visible 500, never silently 0.
func storedRevision(id string, d configdoc.Obj) (int, *apiError) {
	n, ok := intRevision(d["revision"])
	if !ok {
		return 0, newAPIError(http.StatusInternalServerError, "stored revision unreadable for dashboard "+id)
	}
	return n, nil
}

// checkRevision returns a 409 unless the incoming revision (as decoded from
// the request; nil when absent) equals the stored dashboard's revision. A
// missing or non-numeric revision on an existing dashboard is a conflict too.
func checkRevision(id string, stored configdoc.Obj, incoming any) *apiError {
	cur, serr := storedRevision(id, stored)
	if serr != nil {
		return serr
	}
	in, ok := intRevision(incoming)
	if !ok || in != cur {
		return conflictError(id, cur)
	}
	return nil
}

// docUpdateFn computes the new document and the response body from the stored
// one. It must be repeatable (it may run twice, see updateDocWithBackup): no
// side effects beyond mutating the stored doc it is handed.
type docUpdateFn func(stored configdoc.Obj) (configdoc.Obj, interface{}, error)

// docAfterFn runs inside the write transaction after the new document is
// saved (e.g. promote marking its scan results); an error rolls everything
// back.
type docAfterFn func(tx *sql.Tx) error

// publicDoc is what GET /api/config serves and every write response carries
// as `layout`: the schema version, the layout-form marker layoutVersion
// and the dashboards, nothing else from the stored document.
//
// Each dashboard also carries a read-only `display` block computed from its
// effective settings: what every viewer, signed in or not, needs to
// render it (animatedFolderBackgrounds, and the global animations and sticky-bars switches). It is never stored: a write
// drops it (transientDashboardKeys).
//
// `signedOutButtons` is the global "Show the edit and Settings buttons when
// signed out" setting: the one setting a viewer with no session needs, served
// here so nothing else from the admin-only settings list reaches them.
//
// signedIn is false for a caller with no full sign-in (no session, or one
// that still owes a password change): the admin-only dashboards are left out
// (visibleDoc), with `allAdminOnly: true` when that leaves none of several,
// and every other dashboard is deep-copied
// and redacted (redactForSignedOut), and the answer says so with
// `signedOutView: true`, so the editor never saves from it. The stored
// document is never changed.
func (r *Router) publicDoc(stored configdoc.Obj, signedIn bool) map[string]interface{} {
	// Admin-only dashboards are left out for anyone not signed in (admin_only.go).
	allHidden := !signedIn && everyDashboardAdminOnly(stored)
	stored = visibleDoc(stored, signedIn)
	raw, _ := stored["dashboards"].([]any)
	dashes := make([]any, 0, len(raw))
	for _, d := range raw {
		dm, ok := d.(configdoc.Obj)
		if !ok {
			dashes = append(dashes, d)
			continue
		}
		if !signedIn {
			// A deep copy: redaction deletes keys, and nothing shared with
			// the stored document (or another caller's view) may lose one.
			dm = cloneJSON(dm).(configdoc.Obj)
			configdoc.Walk(configdoc.Obj{"dashboards": []any{dm}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
				redactInPlace(n)
				return true
			})
		}
		out := make(configdoc.Obj, len(dm)+1)
		for k, v := range dm {
			out[k] = v
		}
		if !signedIn {
			// Each redacted dashboard says so too: a copy of it can never be
			// saved back (prepareDashboardWrite refuses it).
			out["signedOutView"] = true
		}
		eff := configdoc.Resolve(r.settings, dm)
		out["display"] = map[string]interface{}{
			"animatedFolderBackgrounds": eff.AnimatedFolderBackgrounds,
			// The global "Animations" setting; no per-dashboard override.
			"animations": r.settings.Get(settings.KeyDisplayAnimations), // "on" | "off" | "always"
			// The global "Keep the tabs and Recently used at the top while scrolling"; no per-dashboard override.
			"stickyBars": r.settings.GetBool(settings.KeyDisplayStickyBars),
		}
		dashes = append(dashes, out)
	}
	if !signedIn {
		renumberVisibleOrder(dashes)
	}
	out := map[string]interface{}{
		"schemaVersion":    configdoc.SchemaVersion,
		"dashboards":       dashes,
		"signedOutButtons": r.settings.GetBool(settings.KeyDisplaySignedOutButtons),
		// The global "Date and time style"; the browser formats every date by it.
		"dateStyle": r.settings.Get(settings.KeyDisplayDateStyle),
		// The HOPS time zone (tenet 13): the browser shows every time in it, for every viewer.
		"timeZone": hopstime.Current().Name,
	}
	// Only the owner's internal builds (partycycle_on.go) say so: the party themes then come in order.
	// A release build has no such key at all.
	if partyCycle {
		out["partyCycle"] = true
	}
	// The layout-form marker is served, so the frontend can refuse (visibly)
	// to save into a document that is not in the form it writes. Start-up
	// refuses a stored document at another version (MigrateWithBackup).
	if v, ok := stored[configdoc.LayoutVersionKey]; ok {
		out[configdoc.LayoutVersionKey] = v
	}
	if !signedIn {
		out["signedOutView"] = true
	}
	if allHidden {
		// Every dashboard is admin only: the viewer's "/" says so, not "No dashboards yet".
		out["allAdminOnly"] = true
	}
	return out
}

// scriptSignedInOnly is whether an SSH script tile runs only for people
// signed in to HOPS: safe by default, so a tile without the field is
// signed-in only, and visitors may run it only when it is explicitly false.
func scriptSignedInOnly(n configdoc.Obj) bool { return n["signedInOnly"] != false }

// signedInOnlyScriptKeys are what a signed-out viewer never sees of a
// signed-in-only SSH script tile: which computer, which script, how long.
var signedInOnlyScriptKeys = []string{"computer", "action", "stopAfterMinutes"}

// signedOutCheckKeys are a status check's rules a signed-out viewer never
// sees: the text a page must contain and the answers that count as up.
var signedOutCheckKeys = []string{"mustContain", "upCodes"}

// redactInPlace makes a node the caller owns (part of a deep copy) what a
// signed-out viewer may see: a signed-in-only SSH script tile without its
// computer, script and time limit, and a status check without its rules.
func redactInPlace(n configdoc.Obj) {
	if n["type"] == "sshScript" && scriptSignedInOnly(n) {
		for _, k := range signedInOnlyScriptKeys {
			delete(n, k)
		}
	}
	if sc, ok := n["statusCheck"].(configdoc.Obj); ok {
		for _, k := range signedOutCheckKeys {
			delete(sc, k)
		}
	}
}

// cloneJSON deep-copies a decoded JSON value (objects and arrays; every
// other value is immutable).
func cloneJSON(v any) any {
	switch x := v.(type) {
	case configdoc.Obj:
		out := make(configdoc.Obj, len(x))
		for k, e := range x {
			out[k] = cloneJSON(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = cloneJSON(e)
		}
		return out
	}
	return v
}

// attachLayout adds `layout` (the committed document, as GET /api/config
// serves it) to a write response, so a client never keeps a layout older
// than its own save.
func (r *Router) attachLayout(resp map[string]interface{}, committed configdoc.Obj) {
	// Write responses go to a signed-in admin only.
	resp["layout"] = r.publicDoc(committed, true)
}

// updateDoc runs fn on the stored config inside one transaction. fn returns
// the new document and the response body; any error rolls everything back.
func (r *Router) updateDoc(w http.ResponseWriter, fn docUpdateFn) {
	r.updateDocTx(w, loadErr, fn, nil, nil)
}

// computeDoc loads the stored config through tx, runs fn, and verifies the
// result has a well-formed tree with non-empty, document-wide unique ids, so
// no writer can store a document that import, FindTile or conflict checks
// would trip over.
func computeDoc(tx *sql.Tx, onLoadErr func(error) *apiError, fn docUpdateFn) (configdoc.Obj, interface{}, error) {
	stored, err := configdoc.Load(tx)
	if err != nil {
		return nil, nil, onLoadErr(err)
	}
	next, resp, err := fn(stored)
	if err != nil {
		return nil, nil, err
	}
	if err := configdoc.VerifyIDs(next); err != nil {
		return nil, nil, newAPIError(http.StatusBadRequest, "Not saved: "+verifyProblems(err))
	}
	return next, resp, nil
}

// updateDocWithLoadErr is updateDoc with a caller-chosen mapping for a failure
// to load the stored config (e.g. import's "refused so nothing is overwritten").
// onCommit (when given) runs once the write has committed, before the
// response is written: process state that must follow the stored document
// only (e.g. import's notices) is updated there, never on a rolled-back write.
func (r *Router) updateDocWithLoadErr(w http.ResponseWriter, onLoadErr func(error) *apiError, fn docUpdateFn, onCommit func()) {
	r.updateDocTx(w, onLoadErr, fn, nil, onCommit)
}

// updateDocTx is the one write path: load, fn, verify ids, save, then after
// (when given), all in one transaction; the response carries the committed
// document as `layout`.
func (r *Router) updateDocTx(w http.ResponseWriter, onLoadErr func(error) *apiError, fn docUpdateFn, after docAfterFn, onCommit func()) {
	if r.oldDocWriteRefused(w) {
		return
	}
	tx, err := r.db.Begin()
	if err != nil {
		writeAPIError(w, plainAPIError(http.StatusInternalServerError, "Not saved: HOPS couldn't start saving", err))
		return
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit

	next, resp, err := computeDoc(tx, onLoadErr, fn)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if err := configdoc.Save(tx, next); err != nil {
		writeAPIError(w, plainAPIError(http.StatusInternalServerError, "Not saved: HOPS couldn't write the change", err))
		return
	}
	if after != nil {
		if err := after(tx); err != nil {
			writeAPIError(w, err)
			return
		}
	}
	// Re-read what was just written (same transaction) so the response carries
	// exactly the committed document.
	var committed configdoc.Obj
	if _, ok := resp.(map[string]interface{}); ok {
		c, lerr := configdoc.Load(tx)
		if lerr != nil {
			writeAPIError(w, plainAPIError(http.StatusInternalServerError, "Not saved: HOPS couldn't check the change after writing it", lerr))
			return
		}
		committed = c
	}
	if err := tx.Commit(); err != nil {
		writeAPIError(w, plainAPIError(http.StatusInternalServerError, "Not saved: HOPS couldn't finish saving", err))
		return
	}
	if onCommit != nil {
		onCommit()
	}
	r.recheckAfterSave() // a fixed problem's notice goes at once (Task 169, M3)
	if m, ok := resp.(map[string]interface{}); ok {
		r.attachLayout(m, committed)
	}
	writeJSON(w, resp)
}

// updateDocWithBackup is updateDoc preceded by the pre-update backup, which is
// taken only for a save that will be accepted: fn first runs in a rolled-back
// dry run, so a 400/404/409 takes no backup (and so cannot rotate older
// backups away). The backup runs outside any transaction (with one pooled
// connection, VACUUM INTO would otherwise wait on the open tx), then the
// update runs for real, re-checking everything against the stored doc. A
// backup failure never blocks the save; it is attached to a map response as
// "warning" so the UI shows it.
func (r *Router) updateDocWithBackup(w http.ResponseWriter, fn docUpdateFn) {
	r.updateDocWithBackupAfter(w, fn, nil)
}

// updateDocWithBackupAfter is updateDocWithBackup with an after step run in
// the write transaction once the new document is saved.
func (r *Router) updateDocWithBackupAfter(w http.ResponseWriter, fn docUpdateFn, after docAfterFn) {
	if r.oldDocWriteRefused(w) {
		return // before the backup too: nothing is changed, so nothing is backed up or cleaned up
	}
	if err := r.dryRunDoc(fn); err != nil {
		writeAPIError(w, err)
		return
	}
	warning := r.preUpdateBackup()
	r.updateDocTx(w, loadErr, func(stored configdoc.Obj) (configdoc.Obj, interface{}, error) {
		next, resp, err := fn(stored)
		if err == nil && warning != "" {
			if m, ok := resp.(map[string]interface{}); ok {
				m["warning"] = joinWarnings(m["warning"], warning)
			}
		}
		return next, resp, err
	}, after, nil)
}

// oldDocWriteRefused refuses (and answers) a write of the old document while the new tables hold the
// dashboards (phase 3.1's switch until 3.12): a change there would be one the dashboards shown never see, and
// the next start's copy would throw it away. Every area not yet moved over meets this one refusal, whatever
// route it came by. true: refused and answered.
func (r *Router) oldDocWriteRefused(w http.ResponseWriter) bool {
	if r.storeDB == nil {
		return false
	}
	writeAPIError(w, lookOnlyAnswer(oldDocWriteText))
	return true
}

// lookOnlyAnswer is the one answer to a change refused while HOPS moves to its new storage: its words in every
// field a page reads a refusal from (error, message, detail), so no page shows a code (R4); the code stays apart.
func lookOnlyAnswer(words string) *apiError {
	return &apiError{status: http.StatusConflict, body: map[string]interface{}{
		"error": words, "message": words, "detail": words, "code": "look_only", "status": http.StatusConflict}}
}

// joinWarnings appends w to an existing response warning (if any).
func joinWarnings(existing any, w string) string {
	if s, _ := existing.(string); s != "" {
		return s + " " + w
	}
	return w
}

// dryRunDoc runs fn (and the id check) against the stored config in a
// transaction that is always rolled back.
func (r *Router) dryRunDoc(fn docUpdateFn) error {
	tx, err := r.db.Begin()
	if err != nil {
		return plainAPIError(http.StatusInternalServerError, "Not saved: HOPS couldn't start saving", err)
	}
	defer tx.Rollback() //nolint:errcheck // read-only check
	_, _, err = computeDoc(tx, loadErr, fn)
	return err
}

// preUpdateBackup takes the pre-update backup. A failure is returned as a
// warning string for the response; it never blocks the save. It must run
// before any transaction is opened.
func (r *Router) preUpdateBackup() string {
	if r.backupManager == nil {
		return ""
	}
	if _, err := r.backupManager.CreateBackupWithDB(r.db, database.ConfigUpdateReason); err != nil {
		var damaged *database.DamagedError
		if errors.As(err, &damaged) {
			// Not made on purpose (Task 169): say why, and what to do.
			return "Saved, but no backup was made first: HOPS's database is damaged (" + damaged.Reason + "). " +
				"Restore a recent backup in Settings › Backups (the red notice there says which)."
		}
		var busy *database.BackupBusyError
		if errors.As(err, &busy) {
			return "Saved, but HOPS didn't make a backup before this save: " + busy.Error() + ", so the save went ahead without one. The next save makes one."
		}
		slog.Warn("failed to create pre-update backup", "component", "backup", "error", err)
		return plainFailure("Saved, but the backup HOPS takes before each change failed", err)
	}
	return ""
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
	// Once the new tables hold the dashboards, their writes go there (dashboards_tables.go, phase 3.2).
	if r.storeDB != nil && r.dashboardsFromTables(w, req, id, sub) {
		return
	}
	// Move to, Copy to and their Undo are the tables' only (transfer_tables.go, phase 3.3): the old code has none.
	// Without the tables (never while HOPS serves: start-up stops first) they are said to have failed, never a 404.
	if id == "transfer" && (sub == "" || sub == "undo") && req.Method == http.MethodPost {
		writeAPIError(w, newAPIError(http.StatusServiceUnavailable, sentence(store.MoveOrCopy.Failed())))
		return
	}
	// POST /api/dashboards/delete: delete several at once (dashboard_v3.go). Only
	// POST, which is no per-dashboard route, so no dashboard id is shadowed.
	if id == "delete" && sub == "" && req.Method == http.MethodPost {
		r.handleDeleteDashboards(w, req)
		return
	}
	// The literal segments "order" and "transfer" are collection routes, not
	// dashboard ids, and are matched before any {id} route.
	if sub == "" && (id == "order" || id == "transfer") {
		switch {
		case id == "order" && req.Method == http.MethodPut:
			r.handleOrderDashboards(w, req)
		default:
			writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}
	switch {
	case sub == "" && req.Method == http.MethodPut:
		r.handlePutDashboard(w, req, id)
	case sub == "" && req.Method == http.MethodDelete:
		r.handleDeleteDashboard(w, req, id)
	case sub == "settings" && req.Method == http.MethodGet:
		r.handleGetDashboardSettings(w, id)
	case sub == "unknown-fields" && req.Method == http.MethodGet:
		r.handleGetUnknownFields(w, id)
	case sub == "unknown-fields/remove" && req.Method == http.MethodPost:
		r.handleRemoveUnknownFields(w, req, id)
	case sub == "duplicate" && req.Method == http.MethodPost:
		r.handleDuplicateDashboard(w, id)
	case sub == "edit-lease":
		r.handleEditLease(w, req, id)
	case sub == "" || sub == "settings" || sub == "unknown-fields" || sub == "unknown-fields/remove" || sub == "duplicate":
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	default:
		writeJSONError(w, "That's no longer on HOPS. Reload the page.", http.StatusNotFound)
	}
}

func (r *Router) handlePutDashboard(w http.ResponseWriter, req *http.Request, id string) {
	var body struct {
		Schema        any           `json:"schema"`
		Dashboard     configdoc.Obj `json:"dashboard"`
		Revision      any           `json:"revision"`
		LayoutVersion any           `json:"layoutVersion"`
		// Settings: the editor's draft changes to the dashboard's own settings, saved in the
		// same write (absent key = unchanged, null = reset to inherit; nil = none). The
		// dashboard's own "settings" field is still ignored.
		Settings configdoc.Obj `json:"settings"`
	}
	req.Body = http.MaxBytesReader(w, req.Body, maxDashboardBodyBytes)
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.Dashboard == nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeAPIError(w, newAPIError(http.StatusRequestEntityTooLarge, "Not saved: "+bodyTooLargeText(maxDashboardBodyBytes)))
			return
		}
		slog.Warn("dashboard save: unreadable body", "component", "api", "error", err)
		writeJSONError(w, "Not saved: HOPS couldn't read what this page sent; reload the page and try again.", http.StatusBadRequest)
		return
	}
	if bid, _ := body.Dashboard["id"].(string); bid != id {
		writeJSONError(w, "Dashboard id in body does not match the URL", http.StatusBadRequest)
		return
	}
	if n, ok := intRevision(body.Schema); !ok || n != configdoc.SchemaVersion {
		writeJSONError(w, fmt.Sprintf("Unsupported schema %v: this endpoint accepts schema %d dashboards ({\"schema\": 3, \"dashboard\": {...}, \"revision\": n})", body.Schema, configdoc.SchemaVersion), http.StatusBadRequest)
		return
	}
	if le := layoutVersionError(body.LayoutVersion); le != nil {
		writeAPIError(w, le)
		return
	}
	if body.Settings != nil {
		if err := configdoc.ValidateOverrides(r.settings, body.Settings); err != nil {
			writeJSONError(w, "Not saved: "+err.Error(), http.StatusBadRequest)
			return
		}
	}
	r.handlePutDashboardV3(w, id, body.Dashboard, body.Revision, body.Settings, leaseTokenOf(req))
}

// handleDeleteDashboard deletes one dashboard seen at ?revision=n. The pre-update backup is taken only once the checks
// pass (updateDocWithBackup's dry run).
func (r *Router) handleDeleteDashboard(w http.ResponseWriter, req *http.Request, id string) {
	raw := req.URL.Query().Get("revision")
	if raw == "" {
		writeDevRefusal(w, "revision query parameter required: DELETE /api/dashboards/{id}?revision=n", http.StatusBadRequest)
		return
	}
	rev, err := strconv.Atoi(raw)
	if err != nil {
		writeDevRefusal(w, "revision must be an integer", http.StatusBadRequest)
		return
	}
	r.updateDocWithBackup(w, func(stored configdoc.Obj) (configdoc.Obj, interface{}, error) {
		prev, ok := storedDashboards(stored)[id]
		if !ok {
			return nil, nil, newAPIError(http.StatusNotFound, dashboardGoneText)
		}
		if le := r.editLeaseRefusal(id, prev, leaseTokenOf(req)); le != nil {
			return nil, nil, le
		}
		if ce := checkRevision(id, prev, float64(rev)); ce != nil {
			return nil, nil, ce
		}
		l, _ := stored["dashboards"].([]any)
		kept := make([]any, 0, len(l))
		for _, d := range l {
			if m, ok := d.(configdoc.Obj); ok && m["id"] == id {
				continue
			}
			kept = append(kept, d)
		}
		stored["dashboards"] = kept
		return stored, map[string]interface{}{"status": "ok"}, nil
	})
}

// replaceDashboard swaps the dashboard with the given id in stored (in place).
func replaceDashboard(stored configdoc.Obj, id string, nd configdoc.Obj) configdoc.Obj {
	l, _ := stored["dashboards"].([]any)
	for i, d := range l {
		if m, ok := d.(configdoc.Obj); ok && m["id"] == id {
			l[i] = nd
		}
	}
	return stored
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

// mergedSettings is d's settings with changes applied: an absent key keeps its stored value, an
// explicit null resets it (inherit). Every key is present in the result.
func mergedSettings(d configdoc.Obj, changes configdoc.Obj) configdoc.Obj {
	old, _ := d["settings"].(configdoc.Obj)
	full := configdoc.Obj{}
	for _, k := range settingJSONKeys() {
		if v, present := changes[k]; present {
			full[k] = v
		} else {
			full[k] = old[k]
		}
	}
	return full
}

func (r *Router) handleGetDashboardSettings(w http.ResponseWriter, id string) {
	stored, err := configdoc.Load(r.db)
	if err != nil {
		writeAPIError(w, loadErr(err))
		return
	}
	d, ok := storedDashboards(stored)[id]
	if !ok {
		writeAPIError(w, newAPIError(http.StatusNotFound, dashboardGoneText))
		return
	}
	overrides := map[string]interface{}{}
	ov, _ := d["settings"].(configdoc.Obj)
	for _, k := range settingJSONKeys() {
		overrides[k] = ov[k] // nil when absent
	}
	eff := configdoc.Resolve(r.settings, d)
	// What each setting is without this dashboard's override (the global values): the editor's
	// draft may hold other overrides than the stored ones, and shows these for the inherited rows.
	inh := configdoc.Resolve(r.settings, configdoc.Obj{"id": id})
	rev, rerr := storedRevision(id, d)
	if rerr != nil {
		writeAPIError(w, rerr)
		return
	}
	writeJSON(w, map[string]interface{}{
		"overrides": overrides,
		"effective": map[string]interface{}{
			"statusChecksEnabled":        eff.StatusChecksEnabled,
			"statusCheckIntervalMinutes": eff.StatusCheckIntervalMinutes,
			"statusCheckTimeoutSeconds":  eff.StatusCheckTimeoutSeconds,
			"editIdleTimeoutMinutes":     eff.EditIdleTimeoutMinutes,
			"animatedFolderBackgrounds":  eff.AnimatedFolderBackgrounds,
		},
		"inherited": map[string]interface{}{
			"statusChecksEnabled":        inh.StatusChecksEnabled,
			"statusCheckIntervalMinutes": inh.StatusCheckIntervalMinutes,
			"statusCheckTimeoutSeconds":  inh.StatusCheckTimeoutSeconds,
			"editIdleTimeoutMinutes":     inh.EditIdleTimeoutMinutes,
			"animatedFolderBackgrounds":  inh.AnimatedFolderBackgrounds,
		},
		"revision": rev,
	})
}

// renameKindWord is the user-facing word for a Rename.Kind.
var renameKindWord = map[string]string{"dashboard": "dashboard", "tab": "tab", "folder": "folder", "tile": "tile"}

// migrationNotices renders this start's migration renames for the user. Each
// renamed thing is named by its name (never its id), with its dashboard's
// name, and the reason says whether the clashing first occurrence (which
// kept the id) is on the same dashboard or another one.
func migrationNotices(renames []configdoc.Rename, doc configdoc.Obj) []string {
	owner := map[string]string{} // id -> owning dashboard id
	names := map[string]string{} // dashboard id -> name ("" when it has none)
	thing := map[string]string{} // tab/folder/tile id -> its name
	for id, d := range storedDashboards(doc) {
		names[id], _ = d["name"].(string)
		owner[id] = id
		tabs, _ := d["tabs"].([]any)
		for _, t := range tabs {
			if tm, ok := t.(configdoc.Obj); ok {
				if tid, ok := tm["id"].(string); ok {
					owner[tid] = id
					thing[tid], _ = tm["name"].(string)
				}
			}
		}
	}
	where := map[string]string{} // tile/folder id -> "Main › Media" (its tab, then the folders above it)
	configdoc.Walk(doc, func(d, tab configdoc.Obj, path []configdoc.Obj, n configdoc.Obj) bool {
		if id, ok := n["id"].(string); ok {
			owner[id], _ = d["id"].(string)
			thing[id], _ = n["name"].(string)
			parts := []string{}
			if tn, _ := tab["name"].(string); strings.TrimSpace(tn) != "" {
				parts = append(parts, tn)
			}
			for _, f := range path {
				if fn, _ := f["name"].(string); strings.TrimSpace(fn) != "" && f["id"] != n["id"] {
					parts = append(parts, fn)
				}
			}
			where[id] = strings.Join(parts, " › ")
		}
		return true
	})
	out := make([]string, 0, len(renames))
	for _, rn := range renames {
		word := renameKindWord[rn.Kind]
		if word == "" {
			word = "tile or folder"
		}
		dash := fmt.Sprintf("the dashboard %q", names[rn.DashboardID])
		if w := where[rn.NewID]; w != "" {
			dash = names[rn.DashboardID] + " › " + w
		}
		if strings.TrimSpace(names[rn.DashboardID]) == "" {
			dash = "a dashboard with no name"
		}
		reason := "it shared its internal name with something else"
		if o, ok := owner[rn.OldID]; ok {
			if o == rn.DashboardID {
				reason = "it shared its internal name with something else on the same dashboard"
			} else {
				reason = "it shared its internal name with something on another dashboard"
			}
		}
		if rn.Kind == "dashboard" {
			if configdoc.IsReservedDashboardID(rn.OldID) {
				reason = "its internal name is one HOPS uses for itself"
			}
			if strings.TrimSpace(names[rn.DashboardID]) == "" {
				out = append(out, fmt.Sprintf("A dashboard with no name (%s)", reason))
			} else {
				out = append(out, fmt.Sprintf("The dashboard %q (%s)", names[rn.DashboardID], reason))
			}
			continue
		}
		prep := "on"
		if where[rn.NewID] != "" {
			prep = "in"
		}
		if n := thing[rn.NewID]; strings.TrimSpace(n) != "" {
			out = append(out, fmt.Sprintf("The %s %q %s %s (%s)", word, n, prep, dash, reason))
		} else {
			out = append(out, fmt.Sprintf("A %s with no name %s %s (%s)", word, prep, dash, reason))
		}
	}
	return out
}
