package api

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Reading dashboards from the new tables (the data rework, phase 3.1; design §4.1, §4.2). Once start-up has
// converted the data (SetStore), GET /api/config and GET /api/config/dashboard/{id} are written from the
// tables by the store's Assemble, in the wire form of design §4.1 (store/wire.go), with the same visibility
// as before: an Admin only dashboard is never sent to a viewer, and a viewer gets the signed-out view
// (R17). Everything else HOPS does still runs on the old code until its own phase.

// UpgradeOutcome is what start-up's upgrade left for the admin to see.
type UpgradeOutcome struct {
	// Failed: the upgrade was refused or failed, so no dashboard is served; the start-up page says Plain
	// (what happened, whether the safety backup holds a copy, what to do) to everyone, and Detail (the
	// technical words, which can name the data folder) to a signed-in admin only.
	Failed        bool
	Plain, Detail string
	// Notices: what went wrong after a conversion committed (the data is converted and in use), for the
	// admin after sign-in.
	Notices []UpgradeNotice
}

// UpgradeNotice is one such notice, in plain words.
type UpgradeNotice struct{ ID, Text string }

// UpgradeFailedKind is the start-up page's kind for an upgrade that was refused or failed: its words are the
// upgrade's own (backupHint).
const UpgradeFailedKind = "upgrade"

// SetStore makes the dashboard reads come from the new tables in db (start-up converted the data).
func (r *Router) SetStore(db *sql.DB) { r.storeDB = db }

// SetUpgradeOutcome hands the router what start-up's upgrade did. A failure stops every dashboard read and
// write on the start-up page, as a failed migration does (migrationGuard).
func (r *Router) SetUpgradeOutcome(o UpgradeOutcome) {
	r.upgrade = o
	if o.Failed {
		r.migration = configdoc.MigrationResult{Failed: true, Kind: UpgradeFailedKind, Detail: o.Detail}
	}
}

// migrationHintFor is what will help for kind: the upgrade's own words for a failed upgrade.
func (r *Router) migrationHintFor(kind string) string {
	if kind == UpgradeFailedKind {
		return r.upgrade.Plain
	}
	return migrationHint(kind)
}

// upgradeNotices are the upgrade's notices, as the admin's notices list carries them.
func (r *Router) upgradeNotices() []notice {
	out := make([]notice, 0, len(r.upgrade.Notices))
	for _, n := range r.upgrade.Notices {
		out = append(out, notice{ID: n.ID, Text: n.Text, Level: "warning", Sticky: true})
	}
	return out
}

// notSwitchedText: in the preview, saving still writes the old database, which the reads no longer come from
// (controller, 2026-11-30, Q4: refused visibly). Phase 3.2 switches saving over and removes it.
const notSwitchedText = "Saving dashboards isn't switched over yet in this preview, so nothing was saved. Your " +
	"dashboards are as they were."

// refuseUnswitchedWrite refuses a write that changes dashboards while reads come from the new tables and
// saving doesn't yet (phase 3.2 removes it): such a write would go where no read looks, and look saved.
func (r *Router) refuseUnswitchedWrite(w http.ResponseWriter, req *http.Request) bool {
	if r.storeDB == nil || req.Method == http.MethodGet || req.Method == http.MethodHead {
		return false
	}
	writeAPIError(w, &apiError{status: http.StatusConflict, body: map[string]interface{}{
		"error": "not_switched", "status": http.StatusConflict, "detail": notSwitchedText}})
	return true
}

// handleGetConfigFromTables is GET /api/config (and ?dashboard=) from the tables.
func (r *Router) handleGetConfigFromTables(w http.ResponseWriter, req *http.Request) {
	signedIn, ok := r.tablesReadStart(w, req)
	if !ok {
		return
	}
	key, keyed := req.URL.Query()["dashboard"]
	var (
		index []store.IndexEntry
		trees []*store.Tree
		err   error
		chose string
	)
	if keyed {
		var tree *store.Tree
		index, tree, err = store.ReadIndexAndOne(req.Context(), r.storeDB, func(all []store.IndexEntry) string {
			chose = pickForRoute(visibleEntries(all, signedIn), key[0])
			return chose
		})
		if tree != nil {
			trees = []*store.Tree{tree}
		}
	} else {
		index, trees, err = store.ReadAll(req.Context(), r.storeDB)
	}
	if err != nil {
		writeAPIError(w, tablesReadErr(err, signedIn))
		return
	}
	view, err := r.tablesView(index, trees, signedIn)
	if err != nil {
		writeAPIError(w, tablesReadErr(err, signedIn))
		return
	}
	if keyed && chose == "" && strings.Trim(key[0], "/") != "" {
		view["missing"] = key[0]
	}
	if !r.attachTablesNotices(w, view, signedIn) {
		return
	}
	writeJSON(w, view)
}

// handleConfigDashboardFromTables is GET /api/config/dashboard/{id} from the tables: one dashboard by id.
func (r *Router) handleConfigDashboardFromTables(w http.ResponseWriter, req *http.Request) {
	signedIn, ok := r.tablesReadStart(w, req)
	if !ok {
		return
	}
	id := strings.TrimPrefix(req.URL.Path, "/api/config/dashboard/")
	index, tree, err := store.ReadIndexAndOne(req.Context(), r.storeDB, func(all []store.IndexEntry) string {
		for _, e := range visibleEntries(all, signedIn) {
			if id != "" && e.ID == id {
				return e.ID
			}
		}
		return ""
	})
	if err != nil {
		writeAPIError(w, tablesReadErr(err, signedIn))
		return
	}
	if tree == nil {
		writeJSONError(w, "Dashboard not found", http.StatusNotFound)
		return
	}
	view, err := r.tablesView(index, []*store.Tree{tree}, signedIn)
	if err != nil {
		writeAPIError(w, tablesReadErr(err, signedIn))
		return
	}
	var full *store.WireDashboard
	for _, d := range view["dashboards"].([]any) {
		if wd, ok := d.(*store.WireDashboard); ok {
			full = wd
		}
	}
	resp := map[string]interface{}{"format": store.ReadFormat, "dashboard": full, "revision": full.Revision,
		"configRevision": view["configRevision"]}
	if !signedIn {
		resp["signedOutView"] = true
	}
	writeJSON(w, resp)
}

// tablesReadStart is what every read starts with (as loadPublicView): the answer varies by session, an
// admin's is private, and a failed start-up stops it.
func (r *Router) tablesReadStart(w http.ResponseWriter, req *http.Request) (signedIn, ok bool) {
	w.Header().Add("Vary", "Cookie")
	signedIn, err := r.adminState(req)
	if err != nil {
		writeSessionStoreError(w, err)
		return false, false
	}
	if signedIn {
		w.Header().Set("Cache-Control", "private")
	}
	if !r.migrationGuard(w, req) {
		return false, false
	}
	return signedIn, true
}

// visibleEntries are the dashboards the caller may be sent: an Admin only one never reaches a viewer, not even
// its id (Task 93).
func visibleEntries(all []store.IndexEntry, signedIn bool) []store.IndexEntry {
	if signedIn {
		return all
	}
	out := make([]store.IndexEntry, 0, len(all))
	for _, e := range all {
		if !e.AdminOnly {
			out = append(out, e)
		}
	}
	return out
}

// pickForRoute is resolveDashboardRoute (frontend stores/config.ts) over the visible dashboards: a path match
// (leading slashes ignored) wins over an id match; an empty key is "/": the first in their order.
func pickForRoute(visible []store.IndexEntry, key string) string {
	if strings.TrimLeft(key, "/") == "" {
		if len(visible) == 0 {
			return ""
		}
		return visible[0].ID
	}
	want := normPath(key)
	for _, e := range visible {
		if normPath(e.Path) == want {
			return e.ID
		}
	}
	bare := strings.TrimLeft(key, "/")
	for _, e := range visible {
		if e.ID == bare {
			return e.ID
		}
	}
	return ""
}

// tablesView is the answer: every visible dashboard, in full when trees holds it and as an index entry
// otherwise, and what every read carries (the settings a viewer needs, the time zone).
func (r *Router) tablesView(index []store.IndexEntry, trees []*store.Tree, signedIn bool) (map[string]interface{}, error) {
	full := map[string]*store.Tree{}
	for _, t := range trees {
		full[t.Dashboard.ID] = t
	}
	visible := visibleEntries(index, signedIn)
	dashes := make([]any, 0, len(visible))
	h := sha256.New()
	for i, e := range visible {
		if !signedIn {
			e.Position = i // a viewer never sees how many Admin only dashboards sit between (renumberVisibleOrder)
		}
		display := r.wireDisplay(e.Settings)
		fp, _ := json.Marshal([]any{e.ID, e.Path, e.Name, e.Position, e.Revision, display}) // plain values: can't fail
		h.Write(fp)
		t, isFull := full[e.ID]
		if !isFull {
			dashes = append(dashes, &store.WireIndexEntry{IndexEntry: e, Display: display, Partial: true})
			continue
		}
		if err := store.FillBuiltInAddresses(t.Icons, t.Backgrounds); err != nil {
			return nil, err
		}
		if !signedIn {
			t.Dashboard.RedactForSignedOut()
		}
		t.Dashboard.Position = e.Position
		dashes = append(dashes, &store.WireDashboard{Dashboard: t.Dashboard, Display: display, Icons: t.Icons,
			Backgrounds: t.Backgrounds, SignedOutView: !signedIn})
	}
	view := map[string]interface{}{
		"format":           store.ReadFormat,
		"dashboards":       dashes,
		"configRevision":   hex.EncodeToString(h.Sum(nil))[:16],
		"signedOutButtons": r.settings.GetBool(settings.KeyDisplaySignedOutButtons),
		"dateStyle":        r.settings.Get(settings.KeyDisplayDateStyle),
		"timeZone":         hopstime.Current().Name,
	}
	if partyCycle {
		view["partyCycle"] = true
	}
	if !signedIn {
		view["signedOutView"] = true
		if len(index) > 0 && len(visible) == 0 {
			view["allAdminOnly"] = true // the viewer's "/" says so, not "No dashboards yet"
		}
	}
	return view, nil
}

// wireDisplay is a dashboard's display block, computed by the one rule (configdoc.Resolve) from its own
// setting and the global ones; never stored.
func (r *Router) wireDisplay(s store.DashSettings) store.WireDisplay {
	own := configdoc.Obj{}
	if s.AnimatedFolderBackgrounds != nil {
		own["animatedFolderBackgrounds"] = *s.AnimatedFolderBackgrounds
	}
	eff := configdoc.Resolve(r.settings, configdoc.Obj{"settings": own})
	return store.WireDisplay{
		AnimatedFolderBackgrounds: eff.AnimatedFolderBackgrounds,
		Animations:                r.settings.Get(settings.KeyDisplayAnimations),
		StickyBars:                r.settings.GetBool(settings.KeyDisplayStickyBars),
	}
}

// attachTablesNotices adds the admin's notices: today's (attachNotices, which still reads the old data for the
// notices about it) and the upgrade's own. On failure it has written the error.
func (r *Router) attachTablesNotices(w http.ResponseWriter, view map[string]interface{}, signedIn bool) bool {
	if !signedIn {
		return true
	}
	stored, err := configdoc.Load(r.db)
	if err != nil {
		writeAPIError(w, loadErr(err))
		return false
	}
	r.attachNotices(w, stored, view, signedIn)
	if ns := r.upgradeNotices(); len(ns) > 0 {
		w.Header().Set("Cache-Control", "private, no-store")
		existing, _ := view["notices"].([]notice)
		view["notices"] = append(ns, existing...)
	}
	return true
}

// tablesReadErr is a failed read from the tables, said visibly: a dashboard that can't be assembled is that
// failure, never an empty dashboard (R2). A signed-out caller gets no internal words.
func tablesReadErr(err error, signedIn bool) *apiError {
	if errors.Is(err, context.Canceled) {
		return plainAPIError(http.StatusServiceUnavailable, "The read was stopped. Reload the page.", err)
	}
	if !signedIn {
		slog.Error("couldn't read the dashboards from the tables", "component", "config", "error", err)
		return plainAPIError(http.StatusInternalServerError, publicLoadErrText, err)
	}
	words := "HOPS couldn't read your saved dashboards"
	var p interface{ Plain() string }
	if errors.As(err, &p) {
		words = p.Plain()
	}
	return plainAPIError(http.StatusInternalServerError, words, err)
}

// picturesPrefix is where HOPS serves the admin's own pictures, each named by its fingerprint (design §4.6): a
// replaced picture has a new address, so no cache can show the old one as the new.
const picturesPrefix = "/pictures/"

// pictureExtTypes are the endings a picture file can have, and the type each is sent as (store's mediaExt).
var pictureExtTypes = map[string]string{"png": "image/png", "jpg": "image/jpeg", "gif": "image/gif",
	"webp": "image/webp", "svg": "image/svg+xml", "mp4": "video/mp4", "webm": "video/webm"}

// servePictures serves /pictures/<sha256>.<ext> from the data folder's pictures/, with today's asset headers
// (the sandbox CSP; nosniff on every answer, csp.go), so an SVG can never run as a page. Anything not named as
// HOPS names its pictures is a 404, as is a file that is missing: the page then shows the generic icon (or
// what's behind), as for a missing uploaded icon today, and Check database names it.
func (r *Router) servePictures(w http.ResponseWriter, req *http.Request) {
	name := strings.TrimPrefix(req.URL.Path, picturesPrefix)
	sha, ext, ok := strings.Cut(name, ".")
	ctype, known := pictureExtTypes[ext]
	if !ok || !known || !isFingerprint(sha) {
		http.NotFound(w, req)
		return
	}
	file := filepath.Join(r.config.DataDir, "pictures", sha+"."+ext)
	if fi, err := os.Stat(file); err != nil || !fi.Mode().IsRegular() {
		http.NotFound(w, req) // never kept by a cache: the file may come back (a restore)
		return
	}
	setAssetCSP(w)
	w.Header().Set("Content-Type", ctype)
	// Named by its fingerprint: the same address always holds the same bytes.
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFile(w, req, file)
}

// isFingerprint: s is a sha256 in lower-case hex.
func isFingerprint(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
