package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

	// Anything but true or false is refused, named in the log (review 3.6c list r17, R17-2: never on screen), and
	// nothing is saved.
	logs := problemLog(t)
	d = adminDashboard(t, g, "home")
	d["adminOnly"] = "yes"
	if w := putDashboard(g, d); w.Code != 400 {
		t.Errorf("PUT adminOnly \"yes\": %d %s", w.Code, w.Body)
	} else {
		var res map[string]interface{}
		_ = json.Unmarshal(w.Body.Bytes(), &res)
		refusedByTheCheck(t, "PUT adminOnly \"yes\"", fmt.Sprint(res["error"]), logs, "adminOnly")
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

// Fix round 1, I1: the icon and picture libraries are admin-only (a found icon is named after its tile),
// while the picture files a viewer's tiles and backgrounds use still load with no session.
func TestAdminOnlyLibrariesAreAdminOnlyButPicturesLoad(t *testing.T) {
	g, f := linked(t)
	seedAdminOnly(t, g, f.id, true)
	// A found icon named after the Admin only dashboard's tile, as the tile dialog saves one.
	var cat string
	if err := g.db.QueryRow(`SELECT id FROM icon_categories ORDER BY order_num LIMIT 1`).Scan(&cat); err != nil {
		t.Fatal(err)
	}
	if _, err := g.db.Exec(`INSERT INTO icons (id, name, icon, category_id, image_url, is_preset) VALUES ('found-x', ?, '', ?, '/icons/found-x.png', 0)`, hiddenName, cat); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/icons", "/api/icons?category=uploaded", "/api/icon-categories", "/api/backgrounds"} {
		w := g.anon("GET", path, "")
		if w.Code != http.StatusUnauthorized {
			t.Errorf("viewer GET %s: %d, want 401", path, w.Code)
		}
		noMarkers(t, "viewer "+path, w.Body.String())
		if a := g.admin("GET", path, ""); a.Code != 200 {
			t.Errorf("admin GET %s: %d %s", path, a.Code, a.Body)
		}
	}
	if a := g.admin("GET", "/api/icons", ""); !strings.Contains(a.Body.String(), hiddenName) {
		t.Errorf("admin icon list lacks the found icon: %s", a.Body)
	}

	// The picture files: a public tile's own icon and a dashboard background load with no session.
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89\x00\x00\x00\rIDATx\x9cc\xf8\x0f\x00\x00\x01\x01\x00\x05\x18\xd8N\x00\x00\x00\x00IEND\xaeB`\x82")
	for _, dir := range []string{"icons", "backgrounds"} {
		if err := os.MkdirAll(filepath.Join(g.rt.config.DataDir, dir), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(g.rt.config.DataDir, dir, "pub.png"), png, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	doc, _ := configdoc.Load(g.db)
	_, tile, _ := configdoc.FindTile(doc, "pubtile")
	tile["iconUrl"] = "/icons/pub.png"
	if err := configdoc.Save(g.db, doc); err != nil {
		t.Fatal(err)
	}
	if w := g.anon("GET", "/api/config", ""); !strings.Contains(w.Body.String(), "/icons/pub.png") {
		t.Fatalf("the viewer's tile doesn't name its icon: %s", w.Body)
	}
	for _, path := range []string{"/icons/pub.png", "/backgrounds/pub.png"} {
		w := g.anon("GET", path, "")
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "image/png") {
			t.Errorf("viewer GET %s: %d %q", path, w.Code, w.Header().Get("Content-Type"))
		}
	}
}

// Fix round 1, Minor 2: a hidden dashboard whose stored revision can't be read never reaches a viewer,
// not even as an id in an error; the viewer's read still works. The admin is told.
func TestAdminOnlyBrokenHiddenRevisionNamesNothing(t *testing.T) {
	g, f := linked(t)
	seedAdminOnly(t, g, f.id, true)
	doc, _ := configdoc.Load(g.db)
	storedDashboards(doc)[hiddenDashID]["revision"] = "broken"
	if err := configdoc.Save(g.db, doc); err != nil {
		t.Fatal(err)
	}
	w := g.anon("GET", "/api/config", "")
	if w.Code != 200 {
		t.Errorf("viewer read: %d %s", w.Code, w.Body)
	}
	noMarkers(t, "viewer read, broken hidden revision", w.Body.String())
	if a := g.admin("GET", "/api/config", ""); a.Code != 500 || !strings.Contains(a.Body.String(), hiddenDashID) {
		t.Errorf("admin read: %d %s", a.Code, a.Body)
	}
	// A broken revision on a dashboard the viewer is sent: the plain public failure, no id.
	storedDashboards(doc)[hiddenDashID]["revision"] = float64(1)
	storedDashboards(doc)["home"]["revision"] = "broken"
	if err := configdoc.Save(g.db, doc); err != nil {
		t.Fatal(err)
	}
	w = g.anon("GET", "/api/config", "")
	if w.Code != 500 || !strings.Contains(w.Body.String(), publicLoadErrText) || strings.Contains(w.Body.String(), `"home"`) {
		t.Errorf("viewer read, broken visible revision: %d %s", w.Code, w.Body)
	}
}

// Fix round 1, Minor 3: a viewer following a run's output stops getting it once its dashboard is Admin only.
func TestAdminOnlyEndsAViewersOpenStream(t *testing.T) {
	g, f := linked(t)
	old := sseHeartbeat
	sseHeartbeat = 50 * time.Millisecond
	t.Cleanup(func() { sseHeartbeat = old })
	g.putTiles(scriptTile("pub", f.id))
	id, _ := runIDOf(t, g.startRun(false, "pub"))
	f.next()

	type result struct {
		code int
		evs  []sseEvent
	}
	done := make(chan result, 1)
	go func() {
		code, evs := g.readSSE(id, "")
		done <- result{code, evs}
	}()
	g.waitViewers(id, 1)
	doc, _ := configdoc.Load(g.db)
	storedDashboards(doc)["home"]["adminOnly"] = true
	if err := configdoc.Save(g.db, doc); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	select {
	case res := <-done:
		if res.code != 200 {
			t.Errorf("stream answered %d", res.code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the viewer's stream kept going after its dashboard became Admin only")
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("the stream took %s to end", time.Since(start))
	}
	// Asking again: the made-up run's answer.
	sameAsMadeUp(t, "asking again", g.anon("GET", "/api/runs/"+id+"/events", ""),
		g.anon("GET", "/api/runs/0123456789abcdef0123456789abcdef/events", ""))
}

// F4 (pentest 2026-11-21): a viewer can't count Admin only dashboards from
// gaps in `order`. Home 0, the hidden one 1, Lab 2: a viewer sees Home 0 and
// Lab 1; the admin still gets the stored orders.
func TestAdminOnlyOrderLeavesNoGap(t *testing.T) {
	g, f := linked(t)
	seedAdminOnly(t, g, f.id, true)
	doc, err := configdoc.Load(g.db)
	if err != nil {
		t.Fatal(err)
	}
	dashes := doc["dashboards"].([]any)
	lab := cloneJSON(dashes[0]).(configdoc.Obj) // a second public dashboard, after the hidden one
	lab["id"], lab["name"], lab["path"], lab["order"] = "lab", "Lab", "/lab", float64(2)
	lab["tabs"] = []any{configdoc.Obj{"id": "labtab", "name": "Main", "root": configdoc.Obj{"columns": 48, "children": []any{}}}}
	doc["dashboards"] = append(dashes, lab)
	if err := configdoc.Save(g.db, doc); err != nil {
		t.Fatal(err)
	}
	orders := func(w *httptest.ResponseRecorder) map[string]float64 {
		t.Helper()
		var body struct {
			Dashboards []struct {
				ID    string  `json:"id"`
				Order float64 `json:"order"`
			} `json:"dashboards"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		out := map[string]float64{}
		for _, d := range body.Dashboards {
			out[d.ID] = d.Order
		}
		return out
	}
	for _, path := range []string{"/api/config", "/api/config?dashboard=lab"} {
		if got := orders(g.anon("GET", path, "")); len(got) != 2 || got["home"] != 0 || got["lab"] != 1 {
			t.Errorf("viewer %s: orders %v, want home 0 and lab 1", path, got)
		}
	}
	if got := orders(g.admin("GET", "/api/config", "")); got["home"] != 0 || got[hiddenDashID] != 1 || got["lab"] != 2 {
		t.Errorf("admin: orders %v, want the stored 0, 1, 2", got)
	}
	// The stored document is unchanged.
	stored, _ := configdoc.Load(g.db)
	if o := stored["dashboards"].([]any)[2].(configdoc.Obj)["order"]; o != float64(2) {
		t.Errorf("stored lab order changed to %v", o)
	}
}
