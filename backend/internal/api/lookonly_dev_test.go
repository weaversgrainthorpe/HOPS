//go:build dev

package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/status"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The look-only preview (owner, 2026-11-30; dev builds only, removed at phase 3.12): run with
// `go test -tags dev ./internal/api`.

// switchCopy marks cfg as the look-only preview's (previews).
func switchCopy(cfg *config.Config) { previews.Store(cfg, struct{}{}) }

// ONE refusal for every change, on every route: the dashboards' saves, a restore (named, or uploaded), Check
// database and its Remove them, settings, icons, backups, discovery, helpers, scripts: each answers the one
// sentence and changes nothing. Signing in and out and changing the password go ahead; reads go on; an export is
// refused with its own words.
func TestLookOnlyRefusesEveryChange(t *testing.T) {
	r, h, db := tablesInstallCfg(t, "v2_basic.v31.json", switchCopy)
	index, _ := store.Index(t.Context(), db)
	session, csrf := loginTestUserWithCSRF(t, h)
	before := storedDocJSON(t, r.db)
	var paths []string
	for _, p := range r.routes {
		if !strings.HasPrefix(p, "/api/") || lookOnlyOpen[p] {
			continue
		}
		if strings.HasSuffix(p, "/") {
			p += "x"
		}
		paths = append(paths, p)
	}
	id := index[0].ID
	// Every route under /api/dashboards/ by its shape, and some that don't exist, so an opening can't widen
	// unseen (review 1 of 3.2a, finding 5).
	for _, sub := range []string{"", "/settings", "/unknown-fields", "/unknown-fields/remove", "/duplicate", "/edit-lease", "/edit-lease/x", "/no-such"} {
		paths = append(paths, "/api/dashboards/"+id+sub)
	}
	paths = append(paths, "/api/dashboards", "/api/dashboards/order", "/api/dashboards/delete", "/api/dashboards/transfer",
		"/api/dashboards/transfer/undo", "/api/dashboards/order/x", "/api/dashboards/delete/x",
		"/api/backups/hops-backup-2026-11-30_06-00-00Z_manual.db.gz",
		"/api/backups/upload", "/api/backups/check", "/api/backups/cleanup", "/api/backups/leftover", "/api/backups/pending-restore",
		"/api/backups/damaged-copy", "/api/backups/attic-unknown", "/api/pictures/outside/remove",
		"/api/discovery/detectors/reset-bundled", "/api/discovery/detectors/core/plex/keep", "/api/helpers/address",
		"/api/helpers/codes", "/api/helpers/install-info", "/api/helpers/x/actions",
		"/api/runs/0123456789abcdef0123456789abcdef/stop", "/api/runs/0123456789abcdef0123456789abcdef/events", "/api/runs/tile")
	if len(paths) < 60 {
		t.Fatalf("only %d routes looked at", len(paths))
	}
	// shape names a dashboard's own route by {id}, whichever id it was walked with.
	shape := func(p string) string {
		if p == "/api/settings/x" {
			return "/api/settings/{key}"
		}
		for _, prefix := range []string{"/api/icons/", "/api/backgrounds/categories/", "/api/backgrounds/", "/api/icon-categories/"} {
			if ref, ok := strings.CutPrefix(p, prefix); ok && ref == "x" {
				return prefix + "{ref}"
			}
		}
		if id, ok := strings.CutPrefix(p, "/api/runs/"); ok && strings.HasSuffix(id, "/stop") {
			return "/api/runs/{id}/stop"
		}
		if strings.HasPrefix(p, "/api/backups/hops-backup-") || p == "/api/backups/x" {
			return "/api/backups/{name}"
		}
		rest, ok := strings.CutPrefix(p, "/api/dashboards/")
		if !ok {
			return p
		}
		first, sub, _ := strings.Cut(rest, "/")
		if first == "order" || first == "delete" || first == "transfer" {
			return p
		}
		if sub != "" {
			sub = "/" + sub
		}
		return "/api/dashboards/{id}" + sub
	}
	opened := map[string]bool{}
	for _, p := range paths {
		for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
			if lookOnlyAreaOpen(method, p) {
				opened[method+" "+shape(p)] = true // phase 3.2: saving dashboards, checked below
				continue
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, authedRequest(method, p, strings.NewReader("{}"), session, csrf))
			var body map[string]any
			_ = json.Unmarshal(w.Body.Bytes(), &body)
			// The words in every field a page reads a refusal from, never a code (R4).
			if w.Code != http.StatusConflict || body["detail"] != lookOnlyText || body["error"] != lookOnlyText || body["message"] != lookOnlyText {
				t.Fatalf("%s %s: %d %s", method, p, w.Code, w.Body.String())
			}
		}
	}
	if after := storedDocJSON(t, r.db); after != before {
		t.Fatal("a refused change changed the data")
	}
	// Phase 3.2 lifts the refusal for saving dashboards: Save, create, duplicate, delete (one or several), reorder
	// and the edit lease reach their handlers; phase 3.3 for Move to, Copy to and their Undo (POST only); the later
	// phases each open what is listed under their name below (Discovery's Add since phase 3.7b). Removing
	// unrecognised fields and every other change stay refused (above). Exactly these, no more.
	want := map[string]bool{
		"POST /api/dashboards": true, "PUT /api/dashboards/{id}": true, "DELETE /api/dashboards/{id}": true,
		"POST /api/dashboards/{id}/duplicate": true, "POST /api/dashboards/delete": true, "PUT /api/dashboards/order": true,
		"POST /api/dashboards/{id}/edit-lease": true, "DELETE /api/dashboards/{id}/edit-lease": true,
		"POST /api/dashboards/transfer": true, "POST /api/dashboards/transfer/undo": true,
		// Phase 3.4: pictures.
		"POST /api/icons/upload": true, "POST /api/icons/found": true, "POST /api/icons/from-address": true,
		"PUT /api/icons/{ref}": true, "DELETE /api/icons/{ref}": true,
		"POST /api/icon-categories": true, "PUT /api/icon-categories/{ref}": true, "DELETE /api/icon-categories/{ref}": true,
		"POST /api/backgrounds": true, "POST /api/backgrounds/from-address": true,
		"PUT /api/backgrounds/{ref}": true, "DELETE /api/backgrounds/{ref}": true,
		"POST /api/backgrounds/categories": true, "PUT /api/backgrounds/categories/{ref}": true,
		"DELETE /api/backgrounds/categories/{ref}": true,
		// Phase 3.5: settings (save and Reset of one setting), and syslog's Send a test line (it changes nothing).
		// Phase 3.8 a1: the HOPS address for helpers (Settings › HOPS helpers), on the settings row since then.
		"PUT /api/settings/{key}": true, "DELETE /api/settings/{key}": true, "POST /api/syslog/test": true,
		"PUT /api/helpers/address": true,
		// Phase 3.8 a2: HOPS helpers (a computer's pairing, its reports, its own unpair, Add a computer's code,
		// Rename and Remove from HOPS).
		"POST /api/helpers/pair": true, "POST /api/helpers/report": true, "POST /api/helpers/unpair": true,
		"POST /api/helpers/codes": true, "PATCH /api/helpers/x": true, "DELETE /api/helpers/x": true,
		// Phase 3.8 a3: a script tile's run and its Stop (they change no data).
		"POST /api/runs": true, "POST /api/runs/{id}/stop": true,
		// Phase 3.6a: backups (Create backup, Add from a file, Clean up now, a leftover's Delete, pin, unpin and
		// Delete). Phase 3.6b: restoring one (POST /api/backups/{name}), cancelling the waiting restore, and a
		// damaged copy's Delete.
		"POST /api/backups": true, "POST /api/backups/upload": true, "POST /api/backups/cleanup": true,
		"DELETE /api/backups/leftover": true, "PATCH /api/backups/{name}": true, "DELETE /api/backups/{name}": true,
		"POST /api/backups/{name}": true, "DELETE /api/backups/pending-restore": true, "DELETE /api/backups/damaged-copy": true,
		// Phase 3.6d: Settings › Database (Check database, and Delete of a record on Removed pictures).
		"POST /api/backups/check": true, "DELETE /api/pictures/removed/x": true,
		// Phase 3.7b: Discovery's latest scan (start, a file's check, Cancel, Clear, a row's changes, Add).
		"POST /api/discovery/scan": true, "DELETE /api/discovery/scan": true, "POST /api/discovery/scan/cancel": true,
		"POST /api/discovery/scan/file": true, "PATCH /api/discovery/scan/results/x": true, "POST /api/discovery/scan/add": true,
		// Phase 3.7b b12: the detectors (Add, Edit…, on or off, Delete or Reset, Keep mine, Reset all).
		"POST /api/discovery/detectors": true, "PUT /api/discovery/detectors/x": true, "PATCH /api/discovery/detectors/x": true,
		"DELETE /api/discovery/detectors/x": true, "POST /api/discovery/detectors/core/plex/keep": true,
		"POST /api/discovery/detectors/reset-bundled": true,
		// Phase 3.7b b13: the Discovery categories (Add category, Edit…, Delete).
		"POST /api/discovery/categories": true, "PATCH /api/discovery/categories/x": true, "DELETE /api/discovery/categories/x": true,
		// Phase 3.9 b7: an import and its preview (no picture at another website is fetched: lookOnlyFetchRefusal).
		"POST /api/config/import": true,
		// Phase 3.9 b10: the factory reset (it changes only the preview's own data, the tables).
		"POST /api/config/reset": true,
	}
	if fmt.Sprint(opened) != fmt.Sprint(want) {
		t.Fatalf("open in the preview:\n%v\nwant exactly:\n%v", opened, want)
	}
	// And the routes open on their own (signing in and out, the password, Restart HOPS, Dismiss): exactly these.
	if got := fmt.Sprint(lookOnlyOpen); got != "map[/api/auth/change-password:true /api/auth/login:true /api/auth/logout:true /api/notices/:true /api/restart:true]" {
		t.Fatalf("open routes: %s", got)
	}
	// Saving a dashboard in the preview goes to the tables, and HOPS backs them up first (phase 3.6a): no warning,
	// and the backup is on the list with its file.
	d := wireOf(t, h, session, id)
	code, body := send(t, h, http.MethodPut, "/api/dashboards/"+id, saveBody(d, d["revision"]), session, csrf)
	if code != http.StatusOK || fmt_(body["warning"]) != "" {
		t.Fatalf("a save in the preview: %d %v", code, body)
	}
	listed, err := store.ListBackups(t.Context(), db)
	if err != nil || len(listed) != 2 || listed[0].Reason != store.BackupBeforeSave { // and the install's own upgrade backup
		t.Fatalf("the backup before the save: %+v %v", listed, err)
	}
	if _, err := os.Stat(filepath.Join(r.config.DataDir, "backups", listed[0].FileName)); err != nil {
		t.Fatalf("the backup's file: %v", err)
	}
	if after := storedDocJSON(t, r.db); after != before {
		t.Fatal("a save in the preview changed the old code's copy")
	}
	// The HOPS address for helpers is saved in the preview, to the settings row (phase 3.8 a1).
	if code, body := send(t, h, http.MethodPut, "/api/helpers/address", map[string]any{"helperAddress": "http://hops.example.lan:8080"},
		session, csrf); code != http.StatusOK || body["helperAddress"] != "http://hops.example.lan:8080" {
		t.Fatalf("the address for helpers in the preview: %d %v", code, body)
	}
	if a, err := store.HelpersAddress(t.Context(), db); err != nil || a != "http://hops.example.lan:8080" {
		t.Fatalf("the settings row holds %q %v", a, err)
	}
	// Dismiss on a notice goes ahead (owner, 2026-11-30); it answers as it always does, never the look-only words.
	w0 := httptest.NewRecorder()
	h.ServeHTTP(w0, authedRequest(http.MethodPost, "/api/notices/no-such-notice/dismiss", nil, session, csrf))
	if strings.Contains(w0.Body.String(), lookOnlyText) {
		t.Fatalf("dismiss: %d %s", w0.Code, w0.Body.String())
	}
	// A visitor's change is told only that HOPS isn't available, never about the preview (review 2, N9).
	// (Creating a dashboard is open since phase 3.2: a visitor gets its normal answer there, the sign-in refusal.)
	w1 := httptest.NewRecorder()
	h.ServeHTTP(w1, httptest.NewRequest(http.MethodPost, "/api/dashboards", strings.NewReader("{}")))
	if w1.Code != http.StatusUnauthorized || strings.Contains(w1.Body.String(), "look") {
		t.Fatalf("visitor creating a dashboard: %d %s", w1.Code, w1.Body.String())
	}
	// (Move to, Copy to and their Undo are open since phase 3.3: a visitor gets the sign-in refusal there too.)
	for _, p := range []string{"/api/dashboards/transfer", "/api/dashboards/transfer/undo"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, p, strings.NewReader("{}")))
		if w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "look") {
			t.Fatalf("visitor %s: %d %s", p, w.Code, w.Body.String())
		}
	}
	// A run is open since phase 3.8 a3: a visitor's start reaches the run itself, which says what it needs.
	if w := httptest.NewRecorder(); true {
		req := httptest.NewRequest(http.MethodPost, "/api/runs", strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest || strings.Contains(w.Body.String(), "look") {
			t.Fatalf("visitor POST /api/runs: %d %s", w.Code, w.Body.String())
		}
	}
	for _, p := range []string{"/api/settings/x"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, p, strings.NewReader("{}")))
		var body map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		if w.Code != http.StatusServiceUnavailable || len(body) != 2 || body["error"] != unavailableCode {
			t.Fatalf("visitor %s: %d %s", p, w.Code, w.Body.String())
		}
	}
	// No backup is cleaned up in the preview (review 2, N6).
	if wait := r.backupManager.CleanupWait(); wait.Before(time.Now().AddDate(50, 0, 0)) {
		t.Fatalf("clean-ups wait only until %v", wait)
	}
	// Reads go on, an export too: it is made from the tables, the dashboards shown (phase 3.9 b2).
	if code, _, _ := getJSON(t, h, "/api/config?dashboard=", session); code != http.StatusOK {
		t.Fatalf("a read was refused: %d", code)
	}
	if code, body, hdr := getJSON(t, h, "/api/config/export?scope=dashboards", session); code != http.StatusOK ||
		body["format"] != store.ExportFormat || !strings.HasPrefix(hdr.Get("Content-Disposition"), "attachment;") {
		t.Fatalf("export: %d %v", code, body)
	}
	// Signing out, signing in, and changing the password go ahead.
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest(http.MethodPost, "/api/auth/logout", nil, session, csrf))
	if w.Code != http.StatusOK {
		t.Fatalf("sign out: %d %s", w.Code, w.Body.String())
	}
	session, csrf = loginTestUserWithCSRF(t, h)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest(http.MethodPost, "/api/auth/change-password",
		strings.NewReader(`{"oldPassword":"admin","newPassword":"a-new-long-password"}`), session, csrf))
	if w.Code != http.StatusOK {
		t.Fatalf("change password: %d %s", w.Code, w.Body.String())
	}
}

// The admin's banner says the preview is look-only; a viewer is sent no notice.
func TestLookOnlyBannerForTheAdmin(t *testing.T) {
	_, h, _ := tablesInstallCfg(t, "v2_basic.v31.json", switchCopy)
	_, body, _ := getJSON(t, h, "/api/config?dashboard=", "")
	if body["notices"] != nil {
		t.Fatalf("a viewer was sent notices: %v", body["notices"])
	}
	_, body, _ = getJSON(t, h, "/api/config?dashboard=", loginTestUser(t, h))
	notices, _ := body["notices"].([]any)
	if len(notices) == 0 {
		t.Fatal("no banner")
	}
	first, _ := notices[0].(map[string]any)
	// The banner names what works, from the one list (lookOnlyAreas); restoring a backup is part of backups (phase 3.6b).
	const want = "Look-only preview: while HOPS moves to its new storage, only saving dashboards, moving or copying to another " +
		"dashboard, pictures, settings, backups, Settings › Database, Discovery, HOPS helpers, importing dashboards and factory reset work; everything else is switched off."
	if first["id"] != "look-only-preview" || first["text"] != want || first["sticky"] != true {
		t.Fatalf("%v", first)
	}
}

// The old code's one-time copy of outside pictures doesn't run in the preview (tenet 10, "tries once"; review
// 1, finding 4): the store's upgrade made the one try, so the old code's start fetches nothing.
func TestLookOnlyOldCodeFetchesNoOutsidePictures(t *testing.T) {
	site := newPicSite(t)
	doc := outsideDoc(t, outsidePlaces{dashBg: site.url("/sky.png"), tabIcon: site.url("/moon.png")})
	r, _, db := setupTestRouterCfg(t, doc, nil, nil, t.TempDir(), switchCopy, nil)
	if n := site.hits.Load(); n != 0 {
		t.Fatalf("the old code fetched %d times", n)
	}
	if state, err := outsidePassState(db); err != nil || state != "" {
		t.Fatalf("the old code's pass ran: %q %v", state, err)
	}
	// Without the switch the same start fetches (the check can see a fetch).
	setupTestRouterCore(t, doc, nil, nil, t.TempDir())
	if site.hits.Load() == 0 {
		t.Fatal("the pass never fetches here")
	}
	_ = r
}

// The banner is made from the one list of what works: a phase adding an area changes the banner with it.
func TestLookOnlyBannerFollowsTheList(t *testing.T) {
	saved := lookOnlyAreas
	t.Cleanup(func() { lookOnlyAreas = saved })
	lookOnlyAreas = append(append(lookOnlyAreas[:0:0], saved...), saved[0])
	lookOnlyAreas[len(lookOnlyAreas)-1].words = "a later area"
	if got := lookOnlyBanner(); got != "Look-only preview: while HOPS moves to its new storage, only saving dashboards, moving or copying "+
		"to another dashboard, pictures, settings, backups, Settings › Database, Discovery, HOPS helpers, importing dashboards, factory reset and a later area work; everything else is switched off." {
		t.Fatal(got)
	}
}

// The preview's refusal comes after the sign-in and CSRF checks (controller's ruling, 2026-12-02, review step 17 #1:
// api/boundaries): a request those checks refuse gets their answer, never the look-only one, so the security
// tests still see them in the preview. With no session, an export (a refused read) is 401; signed in, a change
// without its CSRF token is 403. A visitor's change is still told only that HOPS isn't available (review 2, N9).
func TestLookOnlyAfterSignInAndCSRF(t *testing.T) {
	_, h, _ := tablesInstallCfg(t, "v2_basic.v31.json", switchCopy)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/config/export", nil))
	if w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "look") {
		t.Fatalf("an export with no session: %d %s", w.Code, w.Body.String())
	}
	session, _ := loginTestUserWithCSRF(t, h)
	req := httptest.NewRequest(http.MethodPut, "/api/settings/auth.login_rate_limit_per_min", strings.NewReader(`{"value":"999"}`))
	req.Header.Set("Authorization", "Bearer "+session)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), "look") {
		t.Fatalf("a change with no CSRF token: %d %s", w.Code, w.Body.String())
	}
}

// The preview runs on a copy of the owner's data and contacts none of the sites in it: the tile dialog's Inside
// HOPS check is refused with the preview's words, and the site is never asked (IH-1).
func TestLookOnlyRefusesTheInsideHOPSCheck(t *testing.T) {
	var hits atomic.Int32
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	t.Cleanup(site.Close)
	r, h, storeDB := tablesInstallCfg(t, "v2_basic.v31.json", switchCopy)
	r.SetLinkScanner(status.NewChecker(storeDB, r.settings))
	session, csrf := loginTestUserWithCSRF(t, h)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest(http.MethodPost, "/api/frame-check", strings.NewReader(`{"url":"`+site.URL+`/"}`), session, csrf))
	if w.Code == http.StatusOK || !strings.Contains(w.Body.String(), lookOnlyText) {
		t.Fatalf("answer %d %s, want the look-only refusal", w.Code, w.Body.String())
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("the site was asked %d times in the preview", n)
	}
}

// The tile dialog's address lookup (the name and icon, on leaving the Address box) is refused in the preview with
// its words, and the site is never asked.
func TestLookOnlyRefusesTheAddressLookup(t *testing.T) {
	var hits atomic.Int32
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("<html><head><title>Site</title></head></html>"))
	}))
	t.Cleanup(site.Close)
	_, h, _ := tablesInstallCfg(t, "v2_basic.v31.json", switchCopy)
	session, csrf := loginTestUserWithCSRF(t, h)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest(http.MethodPost, "/api/lookup", strings.NewReader(`{"url":"`+site.URL+`/"}`), session, csrf))
	if w.Code == http.StatusOK || !strings.Contains(w.Body.String(), lookOnlyText) {
		t.Fatalf("answer %d %s, want the look-only refusal", w.Code, w.Body.String())
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("the site was asked %d times in the preview", n)
	}
}

// Icons › From address and Backgrounds › From address fetch the picture from the site: refused in the preview with
// the same words as the lookup and the Inside HOPS check, and the site is never asked (fix round 26). Adding a picture
// the browser already holds (a dataUrl) is a pictures change, which phase 3.4 opened, and asks no site.
func TestLookOnlyRefusesFromAddressFetches(t *testing.T) {
	for _, path := range []string{"/api/icons/from-address", "/api/backgrounds/from-address"} {
		t.Run(path, func(t *testing.T) {
			var hits atomic.Int32
			png := pngBytes(t)
			site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				w.Header().Set("Content-Type", "image/png")
				_, _ = w.Write(png)
			}))
			t.Cleanup(site.Close)
			_, h, _ := tablesInstallCfg(t, "v2_basic.v31.json", switchCopy)
			session, csrf := loginTestUserWithCSRF(t, h)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, authedRequest(http.MethodPost, path, strings.NewReader(`{"url":"`+site.URL+`/picture.png"}`), session, csrf))
			if w.Code == http.StatusOK || !strings.Contains(w.Body.String(), lookOnlyText) {
				t.Fatalf("answer %d %s, want the look-only refusal", w.Code, w.Body.String())
			}
			if n := hits.Load(); n != 0 {
				t.Fatalf("the site was asked %d times in the preview", n)
			}
		})
	}
}

// The status checks don't run in the preview (status.Checker.LookOnly), so a tile's badge says so in the preview's
// words, never the copy's stored result as if it were today's: one tile and a batch, signed in and out.
func TestLookOnlyStatusBadgeSaysChecksAreOff(t *testing.T) {
	_, h, storeDB := statusRouterWith(t, switchCopy)
	putResult(t, storeDB, "e1", store.OutcomeRefused, 0, nil) // the copy's kept result, never shown as today's
	c := newClient(t, h)
	_, one := c.do(http.MethodGet, "/api/status/e1", nil)
	_, batch := c.do(http.MethodGet, "/api/status?id=e1", nil)
	statuses, _ := batch["statuses"].(map[string]any)
	for name, got := range map[string]map[string]any{"one": one, "batch": asObj(statuses["e1"])} {
		if got["status"] != "unknown" || got["detail"] != lookOnlyStatusText || got["lastChecked"] != nil {
			t.Errorf("%s: %v", name, got)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/status/e1", nil))
	var anon map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &anon)
	if anon["status"] != "unknown" || anon["detail"] != lookOnlyStatusText {
		t.Errorf("signed out: %d %v", w.Code, anon)
	}
}

// The e2e's test server (--status-loopback-only) is look-only too, yet its status checks run (status.Checker.LookOnly
// lets them, controller 2026-12-14, Q1), so its badges show their results: never the preview's "checks are switched
// off" words over a result the checker has just written (b5: ssh-tile.spec.ts's dot stayed "unknown").
func TestLookOnlyTestServerBadgeShowsItsResult(t *testing.T) {
	old := checksRunInPreview
	checksRunInPreview = func() bool { return true }
	t.Cleanup(func() { checksRunInPreview = old })
	_, h, storeDB := statusRouterWith(t, switchCopy)
	putResult(t, storeDB, "e1", store.OutcomeOK, 200, 12)
	c := newClient(t, h)
	_, one := c.do(http.MethodGet, "/api/status/e1", nil)
	_, batch := c.do(http.MethodGet, "/api/status?id=e1", nil)
	statuses, _ := batch["statuses"].(map[string]any)
	for name, got := range map[string]map[string]any{"one": one, "batch": asObj(statuses["e1"])} {
		if got["status"] != "up" || got["lastChecked"] == nil || got["detail"] == lookOnlyStatusText {
			t.Errorf("%s: %v, want its result (up, with when it was checked)", name, got)
		}
	}
}

func asObj(v any) map[string]any { m, _ := v.(map[string]any); return m }

// Phase 3.7b: the preview lets Discovery's moved changes reach their handlers (Clear, Cancel here), with no backup
// first (D1 "a").
func TestLookOnlyLetsDiscoveryScanChangesThrough(t *testing.T) {
	r, h, db := tablesInstallCfg(t, "v2_basic.v31.json", switchCopy)
	t.Cleanup(r.discoveryOrch.Stop)
	session, csrf := loginTestUserWithCSRF(t, h)
	if code, body := send(t, h, http.MethodDelete, "/api/discovery/scan", nil, session, csrf); code != http.StatusOK || body["cleared"] != true {
		t.Fatalf("Clear in the preview: %d %v", code, body)
	}
	if code, body := send(t, h, http.MethodPost, "/api/discovery/scan/cancel", nil, session, csrf); code != http.StatusNotFound ||
		body["error"] != noScanToCancelText {
		t.Fatalf("Cancel in the preview: %d %v", code, body)
	}
	// A change to a result (b8) goes through: here no scan, so it is said as gone, never the look-only refusal.
	if code, body := send(t, h, http.MethodPatch, "/api/discovery/scan/results/1", map[string]any{"choice": "ticked"}, session, csrf); code != http.StatusNotFound ||
		body["error"] != resultGoneText {
		t.Fatalf("a change to a result in the preview: %d %v", code, body)
	}
	if n := tableCount(t, db, `SELECT count(*) FROM backups WHERE reason <> 'before-upgrade'`); n != 0 {
		t.Fatalf("%d backups made by Discovery's changes in the preview", n)
	}
}

// Phase 3.7b b9: Add from the latest scan goes through in the preview, with the backup HOPS makes before it (D1
// "a"); a page's own icon HOPS doesn't hold is never fetched there (the preview asks no site): the tile is added
// without it, and the answer says so and why.
func TestLookOnlyAddsFromTheLatestScanWithoutFetching(t *testing.T) {
	r, h, db := tablesInstallCfg(t, "v2_basic.v31.json", switchCopy)
	t.Cleanup(r.discoveryOrch.Stop)
	seedTransfer(t, r)
	site := newIconSite(t)
	ids := latestRows(t, r, store.NewResult{Name: "Thing", URL: "http://192.0.2.5/", PageIconURL: site.URL + "/favicon.ico"})
	session, csrf := loginTestUserWithCSRF(t, h)
	backups := tableCount(t, db, `SELECT count(*) FROM backups WHERE reason <> 'before-upgrade'`)
	code, body := send(t, h, http.MethodPost, scanAddPath, scanAddBody(labTab, ids...), session, csrf)
	if code != http.StatusOK || !strings.Contains(fmt_(body["warning"]), `Added "Thing" without its icon: HOPS couldn't get the `+
		`picture from its page again (this look-only preview fetches no pictures from sites).`) {
		t.Fatalf("Add in the preview: %d %v", code, body)
	}
	if n := site.count("/favicon.ico"); n != 0 {
		t.Fatalf("the preview fetched the page's icon %d times", n)
	}
	if n := tableCount(t, db, `SELECT count(*) FROM backups WHERE reason <> 'before-upgrade'`); n != backups+1 {
		t.Fatalf("%d backups made before Add in the preview, want 1", n-backups)
	}
}

// Phase 3.7b b15b: a row's page icon HOPS holds is a read, so the preview serves it as any read, from HOPS itself;
// the site is never asked.
func TestLookOnlyServesAHeldPageIcon(t *testing.T) {
	r, h, _ := tablesInstallCfg(t, "v2_basic.v31.json", switchCopy)
	t.Cleanup(r.discoveryOrch.Stop)
	site := newIconSite(t)
	png := solidPNG(t, color.White)
	ids := latestRows(t, r, store.NewResult{Name: "Thing", URL: "http://192.0.2.5/", PageIconURL: site.URL + "/favicon.ico"})
	heldPictures(t, map[int64]discovery.FoundIcon{ids[0]: {ContentType: "image/png", Body: png}})
	session, csrf := loginTestUserWithCSRF(t, h)
	w := getRaw(h, pageIconPath(ids[0]), session, csrf)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/png" || !bytes.Equal(w.Body.Bytes(), png) {
		t.Fatalf("a held page icon in the preview: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	if n := site.count("/favicon.ico"); n != 0 {
		t.Fatalf("the preview asked the site for its icon %d times", n)
	}
}

// Phase 3.7b b12: the detectors' changes go through in the preview (the detector-icon test from 3.4 was skipped for
// this refusal), each with the backup HOPS makes before it (D1 "a").
func TestLookOnlyLetsDetectorChangesThrough(t *testing.T) {
	r, h, db := tablesInstallCfg(t, "v2_basic.v31.json", switchCopy)
	t.Cleanup(r.discoveryOrch.Stop)
	session, csrf := loginTestUserWithCSRF(t, h)
	backups := tableCount(t, db, `SELECT count(*) FROM backups WHERE reason <> 'before-upgrade'`)
	code, body := send(t, h, http.MethodPost, detectorsPath, detectorBody("Lab"), session, csrf)
	ref, _ := body["ref"].(string)
	if code != http.StatusCreated || ref == "" {
		t.Fatalf("Add detector in the preview: %d %v", code, body)
	}
	if code, body := send(t, h, http.MethodPut, detectorPath("core/pihole"), detectorBody("My Pi-hole"), session, csrf); code != http.StatusOK {
		t.Fatalf("a built-in's copy in the preview: %d %v", code, body)
	}
	if code, body := send(t, h, http.MethodDelete, detectorPath(ref), nil, session, csrf); code != http.StatusOK {
		t.Fatalf("Delete in the preview: %d %v", code, body)
	}
	if n := tableCount(t, db, `SELECT count(*) FROM backups WHERE reason <> 'before-upgrade'`); n != backups+3 {
		t.Fatalf("%d backups made before 3 detector changes in the preview, want 3", n-backups)
	}
}

// Phase 3.7b b13: the Discovery categories' changes go through in the preview, each with the backup HOPS makes before
// it (D1 "a").
func TestLookOnlyLetsDiscoveryCategoryChangesThrough(t *testing.T) {
	r, h, db := tablesInstallCfg(t, "v2_basic.v31.json", switchCopy)
	t.Cleanup(r.discoveryOrch.Stop)
	session, csrf := loginTestUserWithCSRF(t, h)
	backups := tableCount(t, db, `SELECT count(*) FROM backups WHERE reason <> 'before-upgrade'`)
	code, body := send(t, h, http.MethodPost, dcPath, map[string]any{"name": "Lab", "icon": "mdi:flask"}, session, csrf)
	ref, _ := body["ref"].(string)
	if code != http.StatusCreated || ref == "" {
		t.Fatalf("Add category in the preview: %d %v", code, body)
	}
	if code, body := send(t, h, http.MethodPatch, dcItem(ref), map[string]any{"name": "Bench"}, session, csrf); code != http.StatusOK {
		t.Fatalf("Edit… in the preview: %d %v", code, body)
	}
	if code, body := send(t, h, http.MethodDelete, dcItem(ref), nil, session, csrf); code != http.StatusOK {
		t.Fatalf("Delete in the preview: %d %v", code, body)
	}
	if n := tableCount(t, db, `SELECT count(*) FROM backups WHERE reason <> 'before-upgrade'`); n != backups+3 {
		t.Fatalf("%d backups made before 3 category changes in the preview, want 3", n-backups)
	}
}

// Phase 3.8 a2: in the preview a computer pairs (with a code made on Add a computer), says hello, is listed with
// what it said, renamed and removed, all in the tables; the old code's copy is untouched.
func TestLookOnlyLetsAHelperPairAndReport(t *testing.T) {
	r, h, db := tablesInstallCfg(t, "v2_basic.v31.json", switchCopy)
	session, csrf := loginTestUserWithCSRF(t, h)
	before := storedDocJSON(t, r.db)
	code, body := send(t, h, http.MethodPost, "/api/helpers/codes", nil, session, csrf)
	if code != http.StatusOK || fmt_(body["code"]) == "" {
		t.Fatalf("Add a computer's code in the preview: %d %v", code, body)
	}
	pair := httptest.NewRequest(http.MethodPost, "/api/helpers/pair", strings.NewReader(
		`{"code":"`+fmt_(body["code"])+`","name":"pgdev","os":"linux","arch":"amd64","version":"3.2.0","account":"jo"}`))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, pair)
	var paired struct{ HelperID, Secret string }
	if err := json.Unmarshal(w.Body.Bytes(), &paired); w.Code != http.StatusOK || err != nil || paired.Secret == "" {
		t.Fatalf("pairing in the preview: %d %s", w.Code, w.Body.String())
	}
	report := httptest.NewRequest(http.MethodPost, "/api/helpers/report", strings.NewReader(
		`{"hello":{"version":"3.2.5","os":"linux","arch":"arm64","account":"jo","link":1,"runs":[]}}`))
	report.Header.Set("Authorization", "HOPS-Helper "+paired.HelperID+"."+paired.Secret)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, report)
	if w.Code != http.StatusNoContent {
		t.Fatalf("a hello in the preview: %d %s", w.Code, w.Body.String())
	}
	if n := tableCount(t, db, `SELECT count(*) FROM helpers WHERE id = ? AND hello_version = '3.2.5'`, paired.HelperID); n != 1 {
		t.Fatal("the hello isn't in the tables")
	}
	if code, body := send(t, h, http.MethodPatch, "/api/helpers/"+paired.HelperID, map[string]any{"name": "Plex box"}, session, csrf); code != http.StatusOK ||
		body["name"] != "Plex box" {
		t.Fatalf("Rename in the preview: %d %v", code, body)
	}
	if code, body := send(t, h, http.MethodDelete, "/api/helpers/"+paired.HelperID, nil, session, csrf); code != http.StatusNoContent {
		t.Fatalf("Remove from HOPS in the preview: %d %v", code, body)
	}
	if after := storedDocJSON(t, r.db); after != before {
		t.Fatal("the helper's changes changed the old code's copy")
	}
}

// Review 3.10 N3: the Dead links report in the look-only preview says the checks don't run there, in the preview's own
// words, and lists none of the copy's kept failures as if they were today's.
func TestLookOnlyDeadLinksSaysChecksAreOff(t *testing.T) {
	router, storeDB := deadLinksRouterCfg(t, deadLinksFixture, []string{"nas", "fresh"}, nil, switchCopy)
	checked := time.Now().UTC().Add(-time.Minute).Truncate(time.Millisecond)
	putFailing(t, storeDB, "nas", store.OutcomeCode, 502, checked.Add(-10*24*time.Hour), checked)
	out := getDeadLinks(t, router)
	if out.ChecksNotRunning == nil || *out.ChecksNotRunning != lookOnlyDeadLinksText {
		t.Fatalf("checksNotRunning = %v, want the preview's words", out.ChecksNotRunning)
	}
	if out.Links == nil || len(out.Links) != 0 {
		t.Fatalf("links = %+v, want an empty list (the copy's kept failures aren't today's)", out.Links)
	}
}

func TestLookOnlyDeadLinksWords(t *testing.T) {
	if want := "This preview is look-only, so status checks are switched off and no tile is watched for dead links."; lookOnlyDeadLinksText != want {
		t.Fatalf("lookOnlyDeadLinksText = %q, want %q", lookOnlyDeadLinksText, want)
	}
}
