package api

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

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
	// Failed: the upgrade was refused or failed, so no dashboard is served; the start-up page says Plain (what
	// happened, whether the safety backup holds a copy, what to do) to the signed-in admin only. The technical words
	// are logged where the failure happens (owner, 2026-12-08: "failure technical details should go"; review R24-7).
	Failed bool
	Plain  string
	// Report: what to do is to report the problem, so the page gives the address to report it at.
	Report bool
	// Notices: what start-up left to say (what went wrong after a conversion committed, a restore's outcome), for
	// the admin after sign-in: raised in the store's notices (SetUpgradeOutcome); one that can't be is shown for
	// the run, saying so.
	Notices []store.NewNotice
	// RestoreJournalLeft: why a restore's journal couldn't be removed ("" when it was): shown while it lasts.
	RestoreJournalLeft string
	// SampleAddProblem: why the 3.2 Sample, due after an upgrade, couldn't be added (nil: added, or none was due).
	// Shown for the run as the sample-add notice; the next start tries again.
	SampleAddProblem error
}

// UpgradeFailedKind is the start-up page's kind for an upgrade that was refused or failed: its words are the
// upgrade's own (backupHint).
const UpgradeFailedKind = "upgrade"

// SetStore makes the dashboard reads come from the new tables in db (start-up converted the data), and checks
// that every picture they point at has its file (review 1, finding 11: until Check database moves over, a
// missing one is said in a notice, never only drawn as the plain icon).
func (r *Router) SetStore(db *sql.DB) {
	r.storeDB = db
	r.startBackups()
	r.picturesNotice = picturesAtStart(db, filepath.Join(r.config.DataDir, "pictures"), lookOnlyLine(r.config))
}

// picturesListed is how many missing pictures the notice names before "and N more" (R2: a capped list says so).
var picturesListed = 10 // a variable only so a test can make the cap small

// picturesAtStart is the notice naming the pictures whose files are missing (at most picturesListed, then "and N
// more"), or what stopped the check; nil when every file is there. extra ends the notice when not empty (the
// look-only preview's line: its actions are refused there).
func picturesAtStart(db *sql.DB, dir, extra string) *notice {
	c, err := store.NewPictures(dir).Check(context.Background(), db, false)
	if err != nil {
		slog.Error("couldn't check the pictures' files at start-up", "component", "pictures", "error", err)
		return &notice{ID: "pictures-not-checked", Level: "warning", Sticky: true,
			Text: plainFailure("HOPS couldn't check that the pictures your dashboards show have their files, so a missing one shows as the plain icon (or what's behind) without a word. To check again, restart HOPS (Settings › Global settings › Restart HOPS)", err)}
	}
	if len(c.Missing) == 0 {
		return nil
	}
	parts := make([]string, 0, picturesListed+1)
	for i, p := range c.Missing {
		if i == picturesListed {
			parts = append(parts, "And "+counted.Text(len(c.Missing)-picturesListed)+" more")
			break
		}
		parts = append(parts, strings.TrimSuffix(p.Plain(true), "."))
	}
	slog.Warn("pictures whose files are missing", "component", "pictures", "count", len(c.Missing))
	// Counted from every missing picture, not the capped list; each line says where it has gone (review 3.6c list r7, R7-2).
	text := counted.Words(len(c.Missing), "picture is missing: ", "pictures are missing: ") + strings.Join(parts, ". ") + "."
	if extra != "" {
		text += " " + extra
	}
	return &notice{ID: "pictures-missing", Level: "warning", Sticky: true, Text: text}
}

// SetUpgradeOutcome hands the router what start-up's upgrade did. A failure stops every dashboard read and
// write on the start-up page, as a failed migration does (migrationGuard).
func (r *Router) SetUpgradeOutcome(o UpgradeOutcome) {
	r.upgrade = o
	if o.Failed {
		r.migration = configdoc.MigrationResult{Failed: true, Kind: UpgradeFailedKind} // its technical side is logged where it failed
	}
	r.RaiseStartNotices(o.Notices)
}

// RaiseStartNotices records notices start-up has to say in the store; one it can't record is shown for this run. Start
// hands over its outcome's first (SetUpgradeOutcome), before it opens its listener, so a start that ends there never
// loses them; the start-page notice, which needs the address HOPS listens on, comes after (review 3.6c list r3, P1).
// Called only before HOPS serves (main.go).
func (r *Router) RaiseStartNotices(ns []store.NewNotice) {
	if r.storeDB != nil {
		r.upgradeUnsaved = append(r.upgradeUnsaved, r.raiseStartNotices(ns, len(r.upgradeUnsaved))...)
		return
	}
	for _, n := range ns {
		if n.At == 0 {
			n.At = hopstime.NowMillis()
		}
		r.upgradeUnsaved = append(r.upgradeUnsaved, unsavedNotice(n, errors.New("HOPS has no database for its notices"), len(r.upgradeUnsaved)))
	}
}

// migrationHintFor is what will help for kind: the upgrade's own words for a failed upgrade.
func (r *Router) migrationHintFor(kind string) string {
	if kind == UpgradeFailedKind {
		return r.upgrade.Plain
	}
	return migrationHint(kind)
}

// gate is what every request meets first, for the start-up's outcome: while a start-up upgrade has failed,
// HOPS serves nothing but the start-up page, signing in, and the backups that page points the admin at
// (review 1, finding 3: anything else would run on data the next start replaces); in the look-only preview,
// every change is refused (lookonly_dev.go).
func (r *Router) gate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasPrefix(req.URL.Path, "/api/") {
			if r.upgrade.Failed && !openWhileFailed(req) {
				r.migrationGuard(w, req)
				return
			}
			if refusal := r.lookOnlyRefusal(req); refusal != nil {
				// Only the signed-in admin is told about the preview; anyone else is told only that HOPS isn't
				// available (R2 "Who is told why"; review 2, N9). The refusal comes after the sign-in and CSRF
				// checks (controller's ruling, 2026-12-02): a refused read (the export, an admin's) with no session
				// is the sign-in's 401, and the admin's change without its CSRF token is the CSRF check's 403, as
				// outside the preview, so the security tests still see those checks.
				admin, err := r.adminState(req)
				read := req.Method == http.MethodGet || req.Method == http.MethodHead || req.Method == http.MethodOptions
				switch {
				case err != nil:
					writeSessionStoreError(w, err)
				case !admin && read:
					writeJSONError(w, "Unauthorized", http.StatusUnauthorized)
				case admin && !read && !r.checkCSRF(w, req):
					// checkCSRF has written its 403.
				case admin:
					writeAPIError(w, refusal)
				default:
					writeAPIError(w, &apiError{status: http.StatusServiceUnavailable, body: map[string]interface{}{
						"error": unavailableCode, "status": http.StatusServiceUnavailable}})
				}
				return
			}
		}
		next.ServeHTTP(w, req)
	})
}

// openWhileFailed: what a failed start-up upgrade still serves: signing in and out, changing the password, HOPS's health and
// version (the page's own checks), reading the backups (the start-up page names the safety backup on
// Settings › Backups), and Restore of a backup there (owner's ruling R24-1, 2026-12-08, "b": the restore is staged and
// put in place at the next start, before HOPS tries the upgrade again; signed in and with the CSRF token, as always).
// Nothing else that changes anything.
func openWhileFailed(req *http.Request) bool {
	switch req.URL.Path {
	// Changing the password too: after `hops reset-password` the admin must change it before being told why
	// (review 2, N2).
	case "/api/auth/login", "/api/auth/logout", "/api/auth/check", "/api/auth/change-password", "/api/health", "/api/version":
		return true
	}
	read := req.Method == http.MethodGet || req.Method == http.MethodHead
	if read {
		return req.URL.Path == "/api/backups" || strings.HasPrefix(req.URL.Path, "/api/backups/")
	}
	return req.Method == http.MethodPost && isRestorePath(req.URL.Path)
}

// isRestorePath: path is POST /api/backups/{name}'s, Restore of the backup name (not one of the page's other actions,
// which share the path: handleBackupActionsTables).
func isRestorePath(path string) bool {
	name, ok := strings.CutPrefix(path, "/api/backups/")
	if !ok || name == "" || strings.Contains(name, "/") {
		return false
	}
	switch name {
	case "check", "pending-restore", "damaged-copy", "attic-unknown", "cleanup", "leftover", "upload":
		return false
	}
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
		view.Missing = key[0]
	}
	notices, ok := r.tablesNotices(w, signedIn)
	if !ok {
		return
	}
	writeJSON(w, configAnswer{WireConfig: view, adminNoticeParts: notices})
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
	for _, d := range view.Dashboards {
		if wd, ok := d.(*store.WireDashboard); ok {
			full = wd
		}
	}
	writeJSON(w, store.WireDashboardAnswer{Format: store.ReadFormat, Dashboard: full, Revision: full.Revision,
		ConfigRevision: view.ConfigRevision, SignedOutView: !signedIn})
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
func (r *Router) tablesView(index []store.IndexEntry, trees []*store.Tree, signedIn bool) (*store.WireConfig, error) {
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
			// A viewer is sent where each picture is, never its name or colour in the admin's library (R17,
			// least exposure; review 1, finding 18): the page draws from the address alone.
			for _, list := range [][]store.PictureEntry{t.Icons, t.Backgrounds} {
				for i := range list {
					list[i].Name, list[i].Colour = "", ""
				}
			}
		}
		t.Dashboard.Position = e.Position
		dashes = append(dashes, &store.WireDashboard{Dashboard: t.Dashboard, Display: display, Icons: t.Icons,
			Backgrounds: t.Backgrounds, SignedOutView: !signedIn})
	}
	view := &store.WireConfig{
		Format:           store.ReadFormat,
		Dashboards:       dashes,
		ConfigRevision:   hex.EncodeToString(h.Sum(nil))[:16],
		SignedOutButtons: r.settings.Bool(settings.KeyDisplaySignedOutButtons),
		DateStyle:        r.settings.Text(settings.KeyDisplayDateStyle),
		TimeZone:         hopstime.Current().Name,
		PartyCycle:       partyCycle,
		SignedOutView:    !signedIn,
		// The viewer's "/" says so, not "No dashboards yet".
		AllAdminOnly: !signedIn && len(index) > 0 && len(visible) == 0,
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
		Animations:                r.settings.Text(settings.KeyDisplayAnimations),
		StickyBars:                r.settings.Bool(settings.KeyDisplayStickyBars),
	}
}

// configAnswer is GET /api/config's answer from the tables: the dashboards' wire (store.WireConfig, whose browser
// type is generated) and, for a signed-in admin, the notices beside it (the browser's own Config type).
type configAnswer struct {
	*store.WireConfig
	adminNoticeParts
}

// tablesNotices is the admin's notices on the tables path (tablesNoticeList; phase 3.6c), with the port a saved
// change waits to move to. ok false: it has written the error.
func (r *Router) tablesNotices(w http.ResponseWriter, signedIn bool) (adminNoticeParts, bool) {
	var out adminNoticeParts
	if !signedIn {
		return out, true
	}
	port := r.restartPortWaiting()
	out.RestartPortWaiting = &port
	if ns := r.tablesNoticeList(time.Now()); len(ns) > 0 {
		// Admin-only content: never stored by the service worker (which skips no-store responses).
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Add("Vary", "Authorization")
		out.Notices = ns
	}
	return out, true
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

// servePictures serves /pictures/<sha256>.<ext> of a picture an icon or background uses from the data folder's pictures/, with today's asset headers
// (the sandbox CSP; nosniff on every answer, csp.go), so an SVG can never run as a page. Anything not named as
// HOPS names its pictures is a 404, as is a file that is missing: the page then shows the plain icon (or
// what's behind), as for a missing uploaded icon today, and the admin's start-up notice names it (SetStore;
// Check database names it once it moves over to the new tables).
func (r *Router) servePictures(w http.ResponseWriter, req *http.Request) {
	name := strings.TrimPrefix(req.URL.Path, picturesPrefix)
	sha, ext, ok := strings.Cut(name, ".")
	ctype, known := pictureExtTypes[ext]
	if !ok || !known || !isFingerprint(sha) {
		http.NotFound(w, req)
		return
	}
	// Only a picture an icon or background of yours uses: a deleted one's file is kept on disk for the backups that
	// use it, but nothing serves it until a restore brings its icon or background back (owner, 2026-12-05: "No,
	// 'not found', as 3.1"). A read that fails is a 500, never served as if it were in use.
	if r.storeDB == nil {
		http.NotFound(w, req) // no new tables: nothing of yours to serve
		return
	}
	used, err := store.PictureServed(req.Context(), r.storeDB, sha)
	if err != nil {
		slog.Error("couldn't look up whether a picture is in use", "component", "pictures", "error", err)
		http.Error(w, "HOPS couldn't read its list of pictures. Reload the page.", http.StatusInternalServerError)
		return
	}
	if !used {
		http.NotFound(w, req) // never kept by a cache: a restore may bring it back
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
