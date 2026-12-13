package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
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

// saveInTables saves d in the tables through the store's own save, at the revision they hold now (0: a new
// dashboard, put after the others).
func (g *helperRig) saveInTables(d *store.Dashboard) *store.Tree {
	g.t.Helper()
	var base int64
	index, err := store.Index(context.Background(), g.sdb)
	if err != nil {
		g.t.Fatal(err)
	}
	for _, e := range index {
		if e.ID == d.ID {
			base = e.Revision
		}
	}
	tree, err := store.SaveDashboard(context.Background(), g.sdb, d, base)
	if err != nil {
		g.t.Fatalf("save %s: %v", d.ID, err)
	}
	return tree
}

// inTables is dashboard id as the tables hold it.
func (g *helperRig) inTables(id string) *store.Dashboard {
	g.t.Helper()
	tree, err := store.Assemble(context.Background(), g.sdb, id)
	if err != nil {
		g.t.Fatalf("read %s: %v", id, err)
	}
	return tree.Dashboard
}

// seedAdminOnly stores, in the tables, "home" (public: a link tile "pubtile" with a status check) and then the
// admin-only dashboard (a link tile with a status check, and an SSH script tile set to Anyone on computer, which
// must be a paired one). withHome false stores the admin-only one alone. Status checks still read the old copy,
// so the link tiles, and their kept "up" results, are seeded there too (seedAdminOnlyOldCopy).
func seedAdminOnly(t *testing.T, g *helperRig, computer string, withHome bool) {
	t.Helper()
	if withHome {
		g.saveInTables(&store.Dashboard{ID: "home", Name: "Home", Path: "/home", Tabs: []*store.Tab{{ID: "main", Name: "Main", Items: []*store.Item{
			{ID: "pubtile", Kind: store.KindLink, Name: "Plex", Placement: &store.Placement{X: 0, Y: 0},
				Link: &store.Link{URL: "http://plex.example.lan", StatusCheck: true}},
		}}}})
	}
	g.saveInTables(&store.Dashboard{ID: hiddenDashID, Name: hiddenName, Path: "/" + hiddenPath, AdminOnly: true,
		Tabs: []*store.Tab{{ID: "hiddentab", Name: "Main", Items: []*store.Item{
			{ID: hiddenTile, Kind: store.KindLink, Name: "Secret NAS", Placement: &store.Placement{X: 0, Y: 0},
				Link: &store.Link{URL: "http://" + hiddenAddress, StatusCheck: true}},
			{ID: hiddenScript, Kind: store.KindScript, Name: "Wipe", Placement: &store.Placement{X: 0, Y: 4},
				Script: &store.Script{Computer: computer, Action: "wipe.sh", ShowOutput: true, WhenClicked: "run", SignedInOnly: false}},
		}}}})
	seedAdminOnlyOldCopy(t, g.db, computer, withHome) // (phase 3.10: drop the old copy seed)
}

// seedAdminOnlyOldCopy stores the same dashboards in the old copy, which the status checks read until phase 3.10
// (and export and import until phase 3.9), with a kept "up" result for each link tile.
func seedAdminOnlyOldCopy(t *testing.T, db *sql.DB, computer string, withHome bool) {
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
	if err := configdoc.Save(db, configdoc.Obj{"layoutVersion": configdoc.LayoutVersion, "dashboards": dashes}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{hiddenTile, "pubtile"} {
		if _, err := db.Exec(`INSERT INTO status_cache (entry_id, status, response_time, detail) VALUES (?, 'up', 12, '')`, id); err != nil {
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
	if err := store.DeleteDashboards(context.Background(), g.sdb, []store.IDRevision{{ID: hiddenDashID, Revision: g.inTables(hiddenDashID).Revision}}); err != nil {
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
	body, _ := json.Marshal(saveBody(d, d["revision"]))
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

	// Anything but true or false is refused in plain words, named in the log (review 3.6c list r17, R17-2: never on
	// screen), and nothing is saved.
	logs := problemLog(t)
	d = adminDashboard(t, g, "home")
	d["adminOnly"] = "yes"
	before := tablesDump(t, g.sdb)
	if w := putDashboard(g, d); w.Code != 400 {
		t.Errorf("PUT adminOnly \"yes\": %d %s", w.Code, w.Body)
	} else {
		var res map[string]interface{}
		_ = json.Unmarshal(w.Body.Bytes(), &res)
		msg := fmt.Sprint(res["error"])
		if msg != "Not saved: HOPS couldn't read what this page sent; reload the page and try again." || strings.Contains(msg, "adminOnly") {
			t.Errorf("PUT adminOnly \"yes\": %q isn't the plain refusal", msg)
		}
		noDeveloperWords(t, "PUT adminOnly \"yes\"", msg)
		if !strings.Contains(logs.String(), "adminOnly") {
			t.Errorf("PUT adminOnly \"yes\": the log doesn't name adminOnly:\n%s", logs)
		}
	}
	if tablesDump(t, g.sdb) != before {
		t.Error("PUT adminOnly \"yes\" changed the tables")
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

	// Duplicate is the tables': the copy is Admin only too, and doesn't reach a viewer.
	code, resp := c.do("POST", "/api/dashboards/"+hiddenDashID+"/duplicate", nil)
	if code != 200 {
		t.Fatalf("duplicate: %d %v", code, resp)
	}
	copyID, _ := resp["id"].(string)
	if copyID == "" || copyID == hiddenDashID || !g.inTables(copyID).AdminOnly {
		t.Errorf("duplicate lost adminOnly: %v", resp)
	}
	noMarkers(t, "after duplicate", g.anon("GET", "/api/config", "").Body.String())
	if w := g.anon("GET", "/api/config/dashboard/"+copyID, ""); w.Code != http.StatusNotFound {
		t.Errorf("a viewer read the Admin only copy: %d %s", w.Code, w.Body)
	}

	// Export and import still read and write the old copy, and are refused while the tables hold the dashboards,
	// so they are checked on a HOPS without the tables (phase 3.9: export and import move to the tables, and this
	// part with them).
	h, db := setupTestRouter(t)
	seedAdminOnlyOldCopy(t, db, "c0ffee00c0ffee00c0ffee00c0ffee00", true)
	c = newClient(t, h)
	code, resp = c.do("POST", "/api/dashboards/"+hiddenDashID+"/duplicate", nil)
	if code != 200 {
		t.Fatalf("duplicate in the old copy: %d %v", code, resp)
	}
	copyID, _ = resp["id"].(string)
	if got := storedDashboards(storedDoc(t, db))[copyID]; got["adminOnly"] != true {
		t.Errorf("duplicate in the old copy lost adminOnly: %v", got)
	}
	for _, q := range []string{"", "?format=yaml"} {
		all := dashList(storedDoc(t, db))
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
		ds := dashList(storedDoc(t, db))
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
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/config", nil))
	noMarkers(t, "after import", w.Body.String())
}

// Fix round 1, I1: the icon and picture libraries are admin-only (a found icon is named after its tile),
// while the picture files a viewer's tiles and backgrounds use still load with no session.
func TestAdminOnlyLibrariesAreAdminOnlyButPicturesLoad(t *testing.T) {
	g, f := linked(t)
	seedAdminOnly(t, g, f.id, true)
	// A found icon named after the Admin only dashboard's tile, as the tile dialog saves one (into the tables).
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes(t))
	if w := g.admin("POST", "/api/icons/found", `{"dataUrl":"`+dataURL+`","name":"`+hiddenName+`"}`); w.Code != 200 {
		t.Fatalf("found icon: %d %s", w.Code, w.Body)
	}
	for _, path := range []string{"/api/icons", "/api/icons?source=yours", "/api/icons?category=uploaded", "/api/icon-categories", "/api/backgrounds"} {
		w := g.anon("GET", path, "")
		if w.Code != http.StatusUnauthorized {
			t.Errorf("viewer GET %s: %d, want 401", path, w.Code)
		}
		noMarkers(t, "viewer "+path, w.Body.String())
		if a := g.admin("GET", path, ""); a.Code != 200 {
			t.Errorf("admin GET %s: %d %s", path, a.Code, a.Body)
		}
	}
	if a := g.admin("GET", "/api/icons?source=yours", ""); !strings.Contains(a.Body.String(), hiddenName) {
		t.Errorf("admin icon list lacks the found icon: %s", a.Body)
	}

	// The picture files: a public tile's own icon and a dashboard background, uploaded as the admin does, load with
	// no session.
	ref := func(path string, png []byte) (string, string) {
		t.Helper()
		code, body := uploadTo(t, g.h, path, "pub.png", "image/png", png, map[string]string{"name": "Pub"}, g.session, g.csrf)
		if code != 200 {
			t.Fatalf("upload to %s: %d %v", path, code, body)
		}
		e := entryOf(t, body)
		r, _ := e["ref"].(string)
		addr, _ := e["address"].(string)
		if r == "" || !strings.HasPrefix(addr, "/pictures/") {
			t.Fatalf("upload to %s: %v", path, e)
		}
		return r, addr
	}
	iconRef, iconAddr := ref("/api/icons/upload", pngBytes(t))
	bgRef, bgAddr := ref("/api/backgrounds", otherPNG(t))
	home := g.inTables("home")
	home.Background = &store.Background{Kind: store.BackgroundPicture, Picture: bgRef}
	home.Walk(func(_ *store.Tab, _ []*store.Item, it *store.Item) {
		if it.ID == "pubtile" {
			it.Icon = iconRef
		}
	})
	g.saveInTables(home)
	w := g.anon("GET", "/api/config", "")
	for _, addr := range []string{iconAddr, bgAddr} {
		if !strings.Contains(w.Body.String(), addr) {
			t.Fatalf("the viewer's dashboard doesn't name %s: %s", addr, w.Body)
		}
	}
	for _, path := range []string{iconAddr, bgAddr} {
		w := g.anon("GET", path, "")
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "image/png") {
			t.Errorf("viewer GET %s: %d %q", path, w.Code, w.Header().Get("Content-Type"))
		}
	}
}

// otherPNG is a picture unlike pngBytes's, so it is a file of its own.
func otherPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 3, 3))
	img.Set(0, 0, color.RGBA{0, 0, 255, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// Fix round 1, Minor 2: a hidden dashboard the tables can't read never reaches a viewer, not even as an id in an
// error: the read that needs it says it couldn't read the dashboards (never an empty list), naming nothing, while a
// viewer's read of a visible dashboard still works. The admin is told.
func TestAdminOnlyUnreadableHiddenDashboardNamesNothing(t *testing.T) {
	g, f := linked(t)
	seedAdminOnly(t, g, f.id, true)
	// A link tile without its link part: the dashboard can't be put together (as TestTablesReadDamagedDashboardIsSaid).
	breakTile := func(id string) {
		t.Helper()
		if _, err := g.sdb.Exec(`DELETE FROM link_tiles WHERE item_id = ?`, id); err != nil {
			t.Fatal(err)
		}
	}
	breakTile(hiddenTile)
	w := g.anon("GET", "/api/config", "")
	if w.Code != 500 || !strings.Contains(w.Body.String(), publicLoadErrText) {
		t.Errorf("viewer read, unreadable hidden dashboard: %d %s", w.Code, w.Body)
	}
	noMarkers(t, "viewer read, unreadable hidden dashboard", w.Body.String())
	for _, path := range []string{"/api/config?dashboard=home", "/api/config/dashboard/home"} {
		w := g.anon("GET", path, "")
		if w.Code != 200 || !strings.Contains(w.Body.String(), "pubtile") {
			t.Errorf("viewer %s, unreadable hidden dashboard: %d %s", path, w.Code, w.Body)
		}
		noMarkers(t, "viewer "+path+", unreadable hidden dashboard", w.Body.String())
	}
	if a := g.admin("GET", "/api/config", ""); a.Code != 500 || !strings.Contains(a.Body.String(), hiddenName) {
		t.Errorf("admin read: %d %s", a.Code, a.Body)
	}
	// A dashboard the viewer is sent that can't be read: the plain public failure, no id.
	if _, err := g.sdb.Exec(`INSERT INTO link_tiles (item_id, url, status_check) VALUES (?, ?, 1)`, hiddenTile, "http://"+hiddenAddress); err != nil {
		t.Fatal(err)
	}
	if w := g.anon("GET", "/api/config", ""); w.Code != 200 {
		t.Fatalf("viewer read, mended: %d %s", w.Code, w.Body)
	}
	breakTile("pubtile")
	for _, path := range []string{"/api/config", "/api/config?dashboard=home", "/api/config/dashboard/home"} {
		w = g.anon("GET", path, "")
		if w.Code != 500 || !strings.Contains(w.Body.String(), publicLoadErrText) || strings.Contains(w.Body.String(), `"home"`) ||
			strings.Contains(w.Body.String(), "pubtile") {
			t.Errorf("viewer %s, unreadable visible dashboard: %d %s", path, w.Code, w.Body)
		}
		noMarkers(t, "viewer "+path+", unreadable visible dashboard", w.Body.String())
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
	home := g.inTables("home")
	home.AdminOnly = true
	g.saveInTables(home)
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
// gaps in their positions. Home 0, the hidden one 1, Lab 2: a viewer sees Home 0
// and Lab 1; the admin still gets the stored positions.
func TestAdminOnlyOrderLeavesNoGap(t *testing.T) {
	g, f := linked(t)
	seedAdminOnly(t, g, f.id, true)
	// A second public dashboard, after the hidden one.
	g.saveInTables(&store.Dashboard{ID: "lab", Name: "Lab", Path: "/lab", Tabs: []*store.Tab{{ID: "labtab", Name: "Main", Items: []*store.Item{}}}})
	positions := func(w *httptest.ResponseRecorder) map[string]float64 {
		t.Helper()
		var body struct {
			Dashboards []struct {
				ID       string  `json:"id"`
				Position float64 `json:"position"`
			} `json:"dashboards"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		out := map[string]float64{}
		for _, d := range body.Dashboards {
			out[d.ID] = d.Position
		}
		return out
	}
	for _, path := range []string{"/api/config", "/api/config?dashboard=lab"} {
		if got := positions(g.anon("GET", path, "")); len(got) != 2 || got["home"] != 0 || got["lab"] != 1 {
			t.Errorf("viewer %s: positions %v, want home 0 and lab 1", path, got)
		}
	}
	if got := positions(g.admin("GET", "/api/config", "")); got["home"] != 0 || got[hiddenDashID] != 1 || got["lab"] != 2 {
		t.Errorf("admin: positions %v, want the stored 0, 1, 2", got)
	}
	// What the tables hold is unchanged.
	if lab := g.inTables("lab"); lab.Position != 2 {
		t.Errorf("stored lab position changed to %d", lab.Position)
	}
}
