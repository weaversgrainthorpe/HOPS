//go:build dev

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The look-only preview (owner, 2026-11-30; dev builds only, removed at phase 3.12): run with
// `go test -tags dev ./internal/api`.

func switchCopy(cfg *config.Config) { cfg.DBName = store.SwitchCopy }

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
	paths = append(paths, "/api/dashboards/"+index[0].ID, "/api/dashboards/order", "/api/dashboards/transfer/undo",
		"/api/dashboards/"+index[0].ID+"/edit-lease", "/api/backups/hops-backup-2026-11-30_06-00-00Z_manual.db.gz",
		"/api/backups/upload", "/api/backups/check", "/api/pictures/outside/remove", "/api/discovery/scans/1/promote")
	if len(paths) < 60 {
		t.Fatalf("only %d routes looked at", len(paths))
	}
	for _, p := range paths {
		for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, authedRequest(method, p, strings.NewReader("{}"), session, csrf))
			var body map[string]any
			_ = json.Unmarshal(w.Body.Bytes(), &body)
			if w.Code != http.StatusConflict || body["detail"] != lookOnlyText {
				t.Fatalf("%s %s: %d %s", method, p, w.Code, w.Body.String())
			}
		}
	}
	if after := storedDocJSON(t, r.db); after != before {
		t.Fatal("a refused change changed the data")
	}
	// Reads go on; an export is refused, saying why.
	if code, _, _ := getJSON(t, h, "/api/config?dashboard=", session); code != http.StatusOK {
		t.Fatalf("a read was refused: %d", code)
	}
	if code, body, _ := getJSON(t, h, "/api/config/export", session); code != http.StatusConflict || body["detail"] != lookOnlyExportText {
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
	if first["id"] != "look-only-preview" || first["text"] != lookOnlyBannerText || first["sticky"] != true {
		t.Fatalf("%v", first)
	}
}

// The old code's one-time copy of outside pictures doesn't run in the preview (tenet 10, "tries once"; review
// 1, finding 4): the store's upgrade made the one try, so the old code's start fetches nothing.
func TestLookOnlyOldCodeFetchesNoOutsidePictures(t *testing.T) {
	site := newPicSite(t)
	doc := outsideDoc(t, outsidePlaces{dashBg: site.url("/sky.png"), tabIcon: site.url("/moon.png")})
	r, _, db := setupTestRouterCfg(t, doc, nil, nil, t.TempDir(), switchCopy)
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
