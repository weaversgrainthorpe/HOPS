package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Task 93: an "Admin only" dashboard. Without a full sign-in, no answer carries it, its tiles, or
// its name, id or path; every answer about it is the one a made-up id gets. Every assertion is on
// the raw response body.

const (
	hiddenDashID  = "secretdash1"
	hiddenName    = "Hidden Lab"
	hiddenPath    = "hidden-lab"
	hiddenTile    = "hiddentile"
	hiddenScript  = "hiddenscript"
	hiddenAddress = "hidden.example.lan"
	madeUpDash    = "nosuchdash9"
	madeUpTile    = "nosuchtile9"
)

// hiddenMarkers are what no viewer answer may carry.
var hiddenMarkers = []string{hiddenDashID, hiddenName, hiddenPath, hiddenTile, hiddenScript, hiddenAddress}

// seedAdminOnly stores "home" (public: a link tile "pubtile") and the admin-only dashboard
// (a link tile with a status check and a kept "up" result, and an SSH script tile set to Anyone on
// computer). withHome false stores the admin-only one alone.
func seedAdminOnly(t *testing.T, g *helperRig, computer string, withHome bool) {
	t.Helper()
	tab := func(id string, children ...any) []any {
		for i, c := range children {
			c.(configdoc.Obj)["placement"] = configdoc.Obj{"x": float64(0), "y": float64(4 * i), "w": float64(4), "h": float64(4)}
		}
		return []any{configdoc.Obj{"id": id, "name": "Main", "root": configdoc.Obj{"columns": 48, "children": children}}}
	}
	// Every dashboard setting present and inheriting, as the editor stores them.
	settings := func() configdoc.Obj {
		o := configdoc.Obj{}
		for _, k := range configdoc.KnownFields()["settings"] {
			o[k] = nil
		}
		return o
	}
	hidden := configdoc.Obj{
		"id": hiddenDashID, "name": hiddenName, "path": "/" + hiddenPath, "revision": float64(1), "order": float64(1),
		"adminOnly": true, "settings": settings(),
		"tabs": tab("hiddentab",
			configdoc.Obj{"kind": "tile", "id": hiddenTile, "name": "Secret NAS", "url": "http://" + hiddenAddress,
				"statusCheck": configdoc.Obj{"enabled": true}},
			configdoc.Obj{"kind": "tile", "id": hiddenScript, "type": "sshScript", "name": "Wipe", "action": "wipe.sh",
				"computer": computer, "signedInOnly": false},
		),
	}
	dashes := []any{hidden}
	if withHome {
		home := configdoc.Obj{
			"id": "home", "name": "Home", "path": "/home", "revision": float64(1), "order": float64(0), "settings": settings(),
			"tabs": tab("main", configdoc.Obj{"kind": "tile", "id": "pubtile", "name": "Plex", "url": "http://plex.example.lan",
				"statusCheck": configdoc.Obj{"enabled": true}}),
		}
		dashes = []any{home, hidden}
	}
	if err := configdoc.Save(g.db, configdoc.Obj{"layoutVersion": configdoc.LayoutVersion, "dashboards": dashes}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{hiddenTile, "pubtile"} {
		if _, err := g.db.Exec(`INSERT INTO status_cache (entry_id, status, response_time, detail) VALUES (?, 'up', 12, '')`, id); err != nil {
			t.Fatal(err)
		}
	}
}

// noMarkers fails when a viewer's answer carries anything of the admin-only dashboard.
func noMarkers(t *testing.T, what string, body string) {
	t.Helper()
	for _, m := range hiddenMarkers {
		if strings.Contains(body, m) {
			t.Errorf("%s: a viewer's answer carries %q: %s", what, m, body)
		}
	}
}

// sameAsMadeUp fails unless the viewer's answer about the admin-only dashboard is exactly the answer
// about a made-up one (with the asked-for id put back as the made-up one), and carries nothing of it.
func sameAsMadeUp(t *testing.T, what string, hidden, madeUp *httptest.ResponseRecorder, swaps ...string) {
	t.Helper()
	got := hidden.Body.String()
	for i := 0; i+1 < len(swaps); i += 2 {
		got = strings.ReplaceAll(got, swaps[i], swaps[i+1])
	}
	if hidden.Code != madeUp.Code || got != madeUp.Body.String() {
		t.Errorf("%s: admin-only answer %d %s\n  differs from the made-up id's %d %s", what, hidden.Code, hidden.Body, madeUp.Code, madeUp.Body)
	}
	noMarkers(t, what, got)
}

// viewerAs sends a request with the given cookie (none: no session).
func (g *helperRig) viewerAs(cookie, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	return g.do(req)
}

// viewerChecks runs every dashboard-carrying public endpoint as the caller `as` (a cookie, or none)
// and asserts nothing of the admin-only dashboard comes back. runID is a run the admin started on it.
func viewerChecks(t *testing.T, g *helperRig, who, cookie, runID string) {
	t.Helper()
	v := func(method, path, body string) *httptest.ResponseRecorder {
		return g.viewerAs(cookie, method, path, body)
	}

	// The dashboards: GET /api/config, its index-plus-one form (every key), and one dashboard.
	for _, path := range []string{"/api/config", "/api/config?dashboard=", "/api/config?dashboard=home"} {
		w := v("GET", path, "")
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"home"`) {
			t.Fatalf("%s %s: %d %s", who, path, w.Code, w.Body)
		}
		noMarkers(t, who+" "+path, w.Body.String())
		if strings.Contains(w.Body.String(), "allAdminOnly") {
			t.Errorf("%s %s: allAdminOnly with a visible dashboard: %s", who, path, w.Body)
		}
	}
	for _, key := range []string{hiddenPath, "/" + hiddenPath, hiddenDashID} {
		sameAsMadeUp(t, who+" ?dashboard="+key,
			v("GET", "/api/config?dashboard="+key, ""), v("GET", "/api/config?dashboard="+madeUpDash, ""),
			key, madeUpDash)
	}
	sameAsMadeUp(t, who+" /api/config/dashboard/{id}",
		v("GET", "/api/config/dashboard/"+hiddenDashID, ""), v("GET", "/api/config/dashboard/"+madeUpDash, ""))

	// Status: one tile, and the page's batch read.
	sameAsMadeUp(t, who+" /api/status/{id}", v("GET", "/api/status/"+hiddenTile, ""), v("GET", "/api/status/"+madeUpTile, ""))
	sameAsMadeUp(t, who+" /api/status?id=",
		v("GET", "/api/status?id="+hiddenTile+"&id=pubtile", ""), v("GET", "/api/status?id="+madeUpTile+"&id=pubtile", ""),
		hiddenTile, madeUpTile)

	// SSH script tiles: start, the tile check, the computers' dots, the run list, its events and Stop.
	start := func(dash string) string {
		return `{"dashboardId":"` + dash + `","tileId":"` + hiddenScript + `"}`
	}
	sameAsMadeUp(t, who+" POST /api/runs", v("POST", "/api/runs", start(hiddenDashID)), v("POST", "/api/runs", start(madeUpDash)))
	sameAsMadeUp(t, who+" /api/runs/tile",
		v("GET", "/api/runs/tile?dashboardId="+hiddenDashID+"&tileId="+hiddenScript, ""),
		v("GET", "/api/runs/tile?dashboardId="+madeUpDash+"&tileId="+hiddenScript, ""))
	sameAsMadeUp(t, who+" /api/runs/computers",
		v("GET", "/api/runs/computers?dashboardId="+hiddenDashID, ""), v("GET", "/api/runs/computers?dashboardId="+madeUpDash, ""))
	sameAsMadeUp(t, who+" GET /api/runs",
		v("GET", "/api/runs?dashboardId="+hiddenDashID, ""), v("GET", "/api/runs?dashboardId="+madeUpDash, ""))
	const madeUpRun = "0123456789abcdef0123456789abcdef"
	sameAsMadeUp(t, who+" /api/runs/{id}/events",
		v("GET", "/api/runs/"+runID+"/events", ""), v("GET", "/api/runs/"+madeUpRun+"/events", ""))
	sameAsMadeUp(t, who+" /api/runs/{id}/stop",
		v("POST", "/api/runs/"+runID+"/stop", "{}"), v("POST", "/api/runs/"+madeUpRun+"/stop", "{}"))
}

// startHiddenRun starts the admin-only dashboard's script tile as the admin; the run keeps going.
func startHiddenRun(t *testing.T, g *helperRig, f *fakeHelper) string {
	t.Helper()
	id, _ := runIDOf(t, g.admin("POST", "/api/runs", `{"dashboardId":"`+hiddenDashID+`","tileId":"`+hiddenScript+`"}`))
	f.next()
	return id
}

func TestAdminOnlyHiddenFromViewers(t *testing.T) {
	g, f := linked(t)
	seedAdminOnly(t, g, f.id, true)
	runID := startHiddenRun(t, g, f)
	viewerChecks(t, g, "no session", "", runID)
	// A session HOPS doesn't know is a viewer.
	viewerChecks(t, g, "bad session", "hops_session=not-a-real-session", runID)
}

func TestAdminOnlyShownToTheAdmin(t *testing.T) {
	g, f := linked(t)
	seedAdminOnly(t, g, f.id, true)
	runID := startHiddenRun(t, g, f)
	for _, path := range []string{"/api/config", "/api/config?dashboard=" + hiddenPath, "/api/config/dashboard/" + hiddenDashID} {
		w := g.admin("GET", path, "")
		if w.Code != 200 {
			t.Fatalf("admin %s: %d %s", path, w.Code, w.Body)
		}
		for _, m := range []string{hiddenDashID, hiddenName, hiddenPath, hiddenTile, hiddenScript, hiddenAddress, `"adminOnly":true`} {
			if !strings.Contains(w.Body.String(), m) {
				t.Errorf("admin %s: %q missing: %s", path, m, w.Body)
			}
		}
	}
	// The index entry of the admin-only dashboard (another one open) carries the mark for the switcher.
	if w := g.admin("GET", "/api/config?dashboard=home", ""); !strings.Contains(w.Body.String(), `"adminOnly":true`) ||
		!strings.Contains(w.Body.String(), hiddenName) {
		t.Errorf("admin index: %s", w.Body)
	}
	if w := g.admin("GET", "/api/status/"+hiddenTile, ""); !strings.Contains(w.Body.String(), `"status":"up"`) {
		t.Errorf("admin status: %s", w.Body)
	}
	if w := g.admin("GET", "/api/runs/computers?dashboardId="+hiddenDashID, ""); w.Code != 200 || !strings.Contains(w.Body.String(), hiddenScript) {
		t.Errorf("admin computers: %d %s", w.Code, w.Body)
	}
	if w := g.admin("GET", "/api/runs?dashboardId="+hiddenDashID, ""); !strings.Contains(w.Body.String(), runID) {
		t.Errorf("admin runs: %s", w.Body)
	}
	// The public dashboard's tile status is unchanged for a viewer.
	if w := g.anon("GET", "/api/status/pubtile", ""); !strings.Contains(w.Body.String(), `"status":"up"`) {
		t.Errorf("viewer public status: %s", w.Body)
	}
}

func TestAdminOnlyExpiredAndPasswordOwingSessionsAreViewers(t *testing.T) {
	g, f := linked(t)
	seedAdminOnly(t, g, f.id, true)
	runID := startHiddenRun(t, g, f)
	admin := "hops_session=" + g.session + "; hops_csrf=" + g.csrf

	mustChange(t, g)
	viewerChecks(t, g, "password owed", admin, runID)
	if _, err := g.db.Exec("UPDATE users SET must_change_password = 0"); err != nil {
		t.Fatal(err)
	}
	if w := g.viewerAs(admin, "GET", "/api/config", ""); !strings.Contains(w.Body.String(), hiddenName) {
		t.Fatalf("signed in again: %s", w.Body)
	}
	if _, err := g.db.Exec("UPDATE sessions SET expires_at = '2000-01-01 00:00:00'"); err != nil {
		t.Fatal(err)
	}
	if w := g.viewerAs(admin, "GET", "/api/config", ""); w.Code != 200 {
		t.Fatalf("expired: %d %s", w.Code, w.Body)
	} else {
		noMarkers(t, "expired session /api/config", w.Body.String())
	}
	if w := g.viewerAs(admin, "GET", "/api/status/"+hiddenTile, ""); strings.Contains(w.Body.String(), `"up"`) {
		t.Errorf("expired session status: %s", w.Body)
	}
}

// Every dashboard admin only: a viewer gets none, and allAdminOnly says why (the one hint allowed).
func TestAdminOnlyAllHidden(t *testing.T) {
	g, f := linked(t)
	seedAdminOnly(t, g, f.id, false)
	for _, path := range []string{"/api/config", "/api/config?dashboard="} {
		w := g.anon("GET", path, "")
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"allAdminOnly":true`) || !strings.Contains(w.Body.String(), `"dashboards":[]`) {
			t.Errorf("viewer %s: %d %s", path, w.Code, w.Body)
		}
		noMarkers(t, "all hidden "+path, w.Body.String())
		if a := g.admin("GET", path, ""); strings.Contains(a.Body.String(), "allAdminOnly") || !strings.Contains(a.Body.String(), hiddenName) {
			t.Errorf("admin %s: %s", path, a.Body)
		}
	}
	// No dashboards at all is not "all admin only".
	if err := configdoc.Save(g.db, configdoc.Obj{"layoutVersion": configdoc.LayoutVersion, "dashboards": []any{}}); err != nil {
		t.Fatal(err)
	}
	if w := g.anon("GET", "/api/config", ""); strings.Contains(w.Body.String(), "allAdminOnly") {
		t.Errorf("no dashboards: %s", w.Body)
	}
}

// adminDashboard is the admin's whole copy of one dashboard, as the editor saves it.
func adminDashboard(t *testing.T, g *helperRig, id string) map[string]any {
	t.Helper()
	w := g.admin("GET", "/api/config/dashboard/"+id, "")
	var got struct {
		Dashboard map[string]any `json:"dashboard"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil {
		t.Fatalf("read %s: %d %s", id, w.Code, w.Body)
	}
	return got.Dashboard
}

func putDashboard(g *helperRig, d map[string]any) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]any{"schema": 3, "dashboard": d, "revision": d["revision"], "layoutVersion": configdoc.LayoutVersion})
	return g.admin("PUT", "/api/dashboards/"+d["id"].(string), string(body))
}

func TestAdminOnlySaveAndLoad(t *testing.T) {
	g, f := linked(t)
	seedAdminOnly(t, g, f.id, true)

	d := adminDashboard(t, g, "home")
	d["adminOnly"] = true
	if w := putDashboard(g, d); w.Code != 200 {
		t.Fatalf("PUT adminOnly true: %d %s", w.Code, w.Body)
	}
	if got := adminDashboard(t, g, "home"); got["adminOnly"] != true {
		t.Errorf("not kept: %v", got["adminOnly"])
	}
	// Now both are admin only: the viewer has none.
	if w := g.anon("GET", "/api/config", ""); strings.Contains(w.Body.String(), "Plex") || !strings.Contains(w.Body.String(), `"allAdminOnly":true`) {
		t.Errorf("viewer after marking home: %s", w.Body)
	}

	// Anything but true or false is refused by name, and nothing is saved.
	d = adminDashboard(t, g, "home")
	d["adminOnly"] = "yes"
	if w := putDashboard(g, d); w.Code != 400 || !strings.Contains(w.Body.String(), "adminOnly") {
		t.Errorf("PUT adminOnly \"yes\": %d %s", w.Code, w.Body)
	}

	d = adminDashboard(t, g, "home")
	d["adminOnly"] = false
	if w := putDashboard(g, d); w.Code != 200 {
		t.Fatalf("PUT adminOnly false: %d %s", w.Code, w.Body)
	}
	if w := g.anon("GET", "/api/config", ""); !strings.Contains(w.Body.String(), "Plex") {
		t.Errorf("viewer after unmarking home: %s", w.Body)
	}
}

func TestAdminOnlyKeptByExportImportAndDuplicate(t *testing.T) {
	g, f := linked(t)
	seedAdminOnly(t, g, f.id, true)
	c := &apiClient{t: t, h: g.h, token: g.session, csrf: g.csrf}

	code, resp := c.do("POST", "/api/dashboards/"+hiddenDashID+"/duplicate", nil)
	if code != 200 {
		t.Fatalf("duplicate: %d %v", code, resp)
	}
	copyID, _ := resp["id"].(string)
	if got := storedDashboards(storedDoc(t, g.db))[copyID]; got["adminOnly"] != true {
		t.Errorf("duplicate lost adminOnly: %v", got)
	}

	for _, q := range []string{"", "?format=yaml"} {
		all := dashList(storedDoc(t, g.db))
		before, want := len(all), 0
		for _, d := range all {
			if d["adminOnly"] == true {
				want++
			}
		}
		export := c.export(q)
		if !strings.Contains(string(export), "adminOnly") {
			t.Errorf("export%s lacks adminOnly", q)
		}
		if code, resp := c.importFile(export); code != 200 {
			t.Fatalf("import%s: %d %v", q, code, resp)
		}
		ds := dashList(storedDoc(t, g.db))
		marked := 0
		for _, d := range ds[before:] {
			if d["adminOnly"] == true {
				marked++
			}
		}
		// Every admin-only dashboard, brought in again: still admin only (and only those).
		if marked != want || want < 2 {
			t.Errorf("import%s: %d imported dashboards admin only, want %d", q, marked, want)
		}
	}
	// None of them reaches a viewer.
	w := g.anon("GET", "/api/config", "")
	noMarkers(t, "after import", w.Body.String())
}
