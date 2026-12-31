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
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
	"github.com/weaversgrainthorpe/HOPS/internal/updatecheck"
	"github.com/weaversgrainthorpe/HOPS/internal/version"
)

// Reading dashboards from the tables. GET /api/config and GET /api/config/dashboard/{id} are written from the tables by
// the store's Assemble, in the wire form (store/wire.go): an Admin only dashboard is never sent to a viewer, and a
// viewer gets the signed-out view (R17).

// UpgradeOutcome is what start-up's upgrade left for the admin to see.
type UpgradeOutcome struct {
	// Failed: the upgrade was refused or failed, so no dashboard is served; the start-up page says Plain (what
	// happened, whether the safety backup holds a copy, what to do) to the signed-in admin only. The technical words
	// are logged where the failure happens (owner, 2026-12-08: "failure technical details should go"; review R24-7).
	Failed bool
	Plain  string
	// Report: what to do is to report the problem, so the page gives the address to report it at.
	Report bool
	// Failure: the store's own failure, when it is one: its what and its step said apart, for a start that can't go on
	// to the page above (review R26-1: data still in its older form has no settings to start with).
	Failure *store.UpgradeFailure
	// Notices: what start-up left to say (what went wrong after a conversion committed, a restore's outcome), for
	// the admin after sign-in: raised in the store's notices (SetUpgradeOutcome); one that can't be is shown for
	// the run, saying so.
	Notices []store.NewNotice
	// RestoreJournalLeft: why a restore's journal is still there: it, or a file it is kept for, couldn't be removed ("":
	// it is gone): shown while it lasts.
	RestoreJournalLeft string
	// SlowSavingFolder: the data folder, when SQLite wouldn't take its fast way of saving (WAL) there at this start (a
	// network share, say): the admin is told for the run (slowSavingNotice); "" when it did.
	SlowSavingFolder string
	// Reported: this start made a report: it converted older data (the upgrade's report) or applied a restore (the
	// restore's report). The check at start is then a line of that report (reportOrWaitStartCheck:
	// decided by this start, never by a report that has no file yet, which an earlier start may have left).
	Reported bool
	// SampleAddProblem: why the 3.2 Sample, due after an upgrade, couldn't be added (nil: added, or none was due).
	// Shown for the run as the sample-add notice; the next start tries again.
	SampleAddProblem error
}

// UpgradeFailedKind is the start-up page's kind for an upgrade that was refused or failed: its words are the
// upgrade's own (backupHint).
const UpgradeFailedKind = "upgrade"

// useStore makes the dashboard reads come from the tables in db and starts their backups (NewRouter, once; a test
// may call it again for a later start). The paired computers are the tables' too (phase 3.8 a2). A picture whose file is missing is found by the check at start (SetUpgradeOutcome; phase 3.6d) and said
// as its problems are, never only drawn as the plain icon.
func (r *Router) useStore(db *sql.DB) {
	r.storeDB = db
	// The GitHub version check keeps its last answer in hops.db's version_check row. Made here, before main.go
	// gives it its client (SetVersionCheckClient).
	r.versionCheck = updatecheck.New(version.String(), db)
	r.startBackups()
	r.devMintHelperCode() // -tags dev only (--test-helper-code-file), in the tables; nothing in a release build
}

// UseReader hands the router the second, read-only way into hops.db (sqlitefile.OpenReader) for the reads a viewer's
// page makes, or why it couldn't be opened (err): those reads then fail (readDB), the signed-in admin told to restart
// HOPS (readerUnopened). main.go calls it once, before HOPS serves, and only for a database in WAL.
func (r *Router) UseReader(db *sql.DB, err error) {
	r.reader, r.readerErr = db, err
	r.wholeReads = nil
	if db != nil {
		r.wholeReads = make(chan struct{}, max(1, db.Stats().MaxOpenConnections-1))
	}
}

// readerUnopened is why a read that goes through the reader failed when it couldn't be opened at the start: until
// HOPS restarts, every such read fails. Its plain words are the signed-in admin's (Task 5.A7c, R29): what is wrong for
// whom, what to do and where the reason is, said whole, so nothing is added to them (no "try again": it would fail
// again). A visitor or viewer is told only that HOPS couldn't read its dashboards (publicLoadErrText; R2's who is told
// why, owner 2026-11-30).
type readerUnopened struct{ err error }

// readerUnopenedText is the admin's words for readerUnopened. Restart HOPS works while it is so: Settings never
// reads through the reader.
const readerUnopenedText = "HOPS couldn't open its database to show dashboards when it started, so no one, you " +
	"included, can see a dashboard until HOPS restarts. Restart HOPS from Settings › Global settings. " +
	plainerr.LogsHaveReason + "."

func (e *readerUnopened) Error() string {
	return "the database couldn't be opened for reading at the start: " + e.err.Error()
}
func (e *readerUnopened) Unwrap() error { return e.err }
func (e *readerUnopened) Plain() string { return readerUnopenedText }

// readDB is what the reads a viewer's page makes go through (the dashboards, the whole setup for search, the status
// dots, the pictures): the reader when there is one; an error when it couldn't be opened (the read fails, in
// readerUnopened's words for the admin: never read from storeDB instead, never an empty answer); storeDB when HOPS runs without one
// (UseReader). Nothing read here decides a save: every save reads what it needs on storeDB, in its own transaction.
func (r *Router) readDB() (*sql.DB, error) {
	switch {
	case r.readerErr != nil:
		return nil, &readerUnopened{r.readerErr}
	case r.reader != nil:
		return r.reader, nil
	}
	return r.storeDB, nil
}

// SetUpgradeOutcome hands the router what start-up's upgrade did. A failure stops every dashboard read and
// write on the start-up page, as a failed migration does (migrationGuard).
func (r *Router) SetUpgradeOutcome(o UpgradeOutcome) {
	r.upgrade = o // a failure's technical side is logged where it failed
	r.RaiseStartNotices(o.Notices)
	r.reportOrWaitStartCheck(r.startTablesCheck())
	r.writeReports() // everything this start says is raised: its reports are whole (round 29)
}

// RaiseStartNotices records notices start-up has to say in the store; one it can't record is shown for this run. Start
// hands over its outcome's first (SetUpgradeOutcome), before it opens its listener, so a start that ends there never
// loses them; the start-page notice, which needs the address HOPS listens on, comes after (review 3.6c list r3, P1).
// Called only before HOPS serves (main.go).
func (r *Router) RaiseStartNotices(ns []store.NewNotice) {
	r.upgradeUnsaved = append(r.upgradeUnsaved, r.raiseStartNotices(ns, len(r.upgradeUnsaved))...)
}

// gate is what every request meets first, for the start-up's outcome: while a start-up upgrade has failed,
// HOPS serves nothing but the start-up page, signing in, and the backups that page points the admin at
// (review 1, finding 3: anything else would run on data the next start replaces).
func (r *Router) gate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasPrefix(req.URL.Path, "/api/") {
			if r.upgrade.Failed && !openWhileFailed(req) {
				r.migrationGuard(w, req)
				return
			}
		}
		next.ServeHTTP(w, req)
	})
}

// openWhileFailed: what a failed start-up upgrade still serves: signing in and out, changing the password, HOPS's health and
// version (the page's own checks), and reading the backups (the start-up page names the safety backup on
// Settings › Backups). Nothing that changes anything: a rejected upgrade leaves the data as it was, and the HOPS the
// admin had before still opens it (owner, 2026-12-08: no Restore-while-failed).
func openWhileFailed(req *http.Request) bool {
	switch req.URL.Path {
	// Changing the password too: after `hops reset-password` the admin must change it before being told why
	// (review 2, N2).
	case "/api/auth/login", "/api/auth/logout", "/api/auth/check", "/api/auth/change-password", "/api/health", "/api/version":
		return true
	}
	read := req.Method == http.MethodGet || req.Method == http.MethodHead
	return read && (req.URL.Path == "/api/backups" || strings.HasPrefix(req.URL.Path, "/api/backups/"))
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
		index, tree, err = readIndexAndOne(req.Context(), r, func(all []store.IndexEntry) string {
			chose = pickForRoute(visibleEntries(all, signedIn), key[0])
			return chose
		})
		if tree != nil {
			trees = []*store.Tree{tree}
		}
	} else {
		index, trees, err = readAll(req.Context(), r)
	}
	if err != nil {
		writeAPIError(w, tablesReadErr(req.Context(), err, signedIn))
		return
	}
	view, err := r.tablesView(index, trees, signedIn)
	if err != nil {
		writeAPIError(w, tablesReadErr(req.Context(), err, signedIn))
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
	index, tree, err := readIndexAndOne(req.Context(), r, func(all []store.IndexEntry) string {
		for _, e := range visibleEntries(all, signedIn) {
			if id != "" && e.ID == id {
				return e.ID
			}
		}
		return ""
	})
	if err != nil {
		writeAPIError(w, tablesReadErr(req.Context(), err, signedIn))
		return
	}
	if tree == nil {
		writeJSONError(w, "Dashboard not found", http.StatusNotFound)
		return
	}
	view, err := r.tablesView(index, []*store.Tree{tree}, signedIn)
	if err != nil {
		writeAPIError(w, tablesReadErr(req.Context(), err, signedIn))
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

// readAll is store.ReadAll through readDB. It is the long read (every dashboard: seconds on a small computer with
// thousands of tiles), so it waits for a place in wholeReads: several pages opened at once never keep the short reads
// that draw a dashboard waiting behind it (Task 5.B2).
func readAll(ctx context.Context, r *Router) ([]store.IndexEntry, []*store.Tree, error) {
	db, err := r.readDB()
	if err != nil {
		return nil, nil, err
	}
	if places := r.wholeReads; places != nil {
		select {
		case places <- struct{}{}:
			defer func() { <-places }()
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
	}
	return store.ReadAll(ctx, db)
}

// readIndexAndOne is store.ReadIndexAndOne through readDB.
func readIndexAndOne(ctx context.Context, r *Router, pick func([]store.IndexEntry) string) ([]store.IndexEntry, *store.Tree, error) {
	db, err := r.readDB()
	if err != nil {
		return nil, nil, err
	}
	return store.ReadIndexAndOne(ctx, db, pick)
}

// tablesReadStart is what every read starts with: the answer varies by session, an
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
	want := configdoc.OneAddressForm(key)
	for _, e := range visible {
		if configdoc.OneAddressForm(e.Path) == want {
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
			e.Position = i // a viewer never sees how many Admin only dashboards sit between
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
			// A viewer is sent where each picture is, never its name in the admin's library (R17,
			// least exposure; review 1, finding 18): the page draws from the address alone.
			for _, list := range [][]store.PictureEntry{t.Icons, t.Backgrounds} {
				for i := range list {
					list[i].Name = ""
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

// wireDisplay is a dashboard's display block, computed by the one rule (store.DashSettings.Effective) from its own
// setting and the global ones; never stored.
func (r *Router) wireDisplay(s store.DashSettings) store.WireDisplay {
	return store.WireDisplay{
		AnimatedFolderBackgrounds: s.Effective(r.settings).AnimatedFolderBackgrounds,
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
func tablesReadErr(ctx context.Context, err error, signedIn bool) *apiError {
	if pageClosed(ctx, err, "its dashboards") {
		return newAPIError(http.StatusServiceUnavailable, pageClosedText)
	}
	if !signedIn {
		slog.Error("couldn't read the dashboards from the tables", "component", "config", "error", err)
		return plainAPIError(http.StatusInternalServerError, publicLoadErrText, err)
	}
	var unopened *readerUnopened
	if errors.As(err, &unopened) {
		logRaw("couldn't read the dashboards: the reader couldn't be opened at the start", err)
		return newAPIError(http.StatusInternalServerError, unopened.Plain())
	}
	words := "HOPS couldn't read your saved dashboards"
	var p interface{ Plain() string }
	if errors.As(err, &p) {
		words = p.Plain()
	}
	return plainAPIError(http.StatusInternalServerError, words, err)
}

// picturesPrefix is where HOPS serves the admin's own pictures, each named by its fingerprint: a
// replaced picture has a new address, so no cache can show the old one as the new.
const picturesPrefix = "/pictures/"

// pictureExtTypes are the endings a picture file can have, and the type each is sent as (store's mediaExt).
var pictureExtTypes = map[string]string{"png": "image/png", "jpg": "image/jpeg", "gif": "image/gif",
	"webp": "image/webp", "svg": "image/svg+xml", "mp4": "video/mp4", "webm": "video/webm"}

// servePictures serves /pictures/<sha256>.<ext> of a picture an icon or background uses from the data folder's pictures/, with today's asset headers
// (the sandbox CSP; nosniff on every answer, csp.go), so an SVG can never run as a page. Anything not named as
// HOPS names its pictures is a 404, as is a file that is missing: the page then shows the plain icon (or
// what's behind), as for a missing uploaded icon today, and the database check names it, with where it is used
// (the check at start and Check database: Settings › Database). "/pictures/" itself names no picture: it is the page,
// as "/pictures" is, for a dashboard at that address.
func (r *Router) servePictures(w http.ResponseWriter, req *http.Request) {
	name := strings.TrimPrefix(req.URL.Path, picturesPrefix)
	if name == "" {
		r.serveSPA(w, req)
		return
	}
	sha, ext, ok := strings.Cut(name, ".")
	ctype, known := pictureExtTypes[ext]
	if !ok || !known || !isFingerprint(sha) {
		http.NotFound(w, req)
		return
	}
	// Only a picture an icon or background of yours uses: a deleted one's file is kept on disk for the backups that
	// use it, but nothing serves it until a restore brings its icon or background back (owner, 2026-12-05: "No,
	// 'not found', as 3.1"). A read that fails is a 500, never served as if it were in use.
	db, err := r.readDB()
	used := false
	if err == nil {
		used, err = store.PictureServed(req.Context(), db, sha)
	}
	if err != nil && pageClosed(req.Context(), err, "whether a picture is in use") {
		http.Error(w, pageClosedText, http.StatusServiceUnavailable)
		return
	}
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
