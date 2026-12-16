package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// inFolder strips n's placement: folder contents are an ordered list.
func inFolder(n map[string]interface{}) map[string]interface{} {
	delete(n, "placement")
	return n
}

// tileJSON is a Small (2×2) tab-level tile in slot x, y (slots are 2×2 cells
// of the 48-column grid, so slot x, y sits at cell 2x, 2y).
func tileJSON(id string, x, y int) map[string]interface{} {
	return map[string]interface{}{"id": id, "kind": "tile", "name": id, "url": "http://x", "size": "small",
		"placement": map[string]interface{}{"x": 2 * x, "y": 2 * y, "w": 2, "h": 2}}
}

func rootOf(d map[string]interface{}) map[string]interface{} {
	return d["tabs"].([]interface{})[0].(map[string]interface{})["root"].(map[string]interface{})
}

// tablesTile is a Small tab-level link tile at cell x, y, in the tables' wire form (§4.1).
func tablesTile(id string, x, y int) map[string]any {
	return map[string]any{"id": id, "kind": "link", "name": id, "size": "small",
		"placement": map[string]any{"x": x, "y": y}, // a tile's box is its size's square
		"link":      map[string]any{"url": "http://x.example", "statusCheck": false}}
}

// firstTab is the first tab of wire dashboard d.
func firstTab(d map[string]any) map[string]any {
	return d["tabs"].([]any)[0].(map[string]any)
}

func TestV3Put_RoundTripKeepsSettingsAndBumpsRevision(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	rev := float64(currentRev(t, c, "d1"))
	// Give d1 a stored setting.
	if code, r := putSettings(t, c, "d1", map[string]any{"statusChecksEnabled": false}, rev); code != 200 {
		t.Fatalf("settings: %d %v", code, r)
	}
	d := v3Body(t, c, "d1")
	d["name"] = "Renamed"
	kids := firstTab(d)["items"].([]any)
	firstTab(d)["items"] = append(kids, tablesTile("tile-new", 0, 10)) // below the seeded folder
	code, resp := v3Put(c, "d1", d, d["revision"])
	if code != 200 || resp["revision"] != rev+2 {
		t.Fatalf("put: %d %v", code, resp)
	}
	if layoutDashName(resp, "d1") != "Renamed" {
		t.Fatalf("response lacks the fresh layout: %v", resp)
	}
	got := wireOf(t, c.h, c.token, "d1")
	if got["name"] != "Renamed" || got["revision"] != rev+2 {
		t.Fatalf("stored: %v", got)
	}
	if s, _ := got["settings"].(map[string]any); s["statusChecksEnabled"] != false {
		t.Fatalf("stored settings lost: %v", got["settings"])
	}
	if len(firstTab(got)["items"].([]any)) != len(kids)+1 || itemByID(got, "tile-new") == nil {
		t.Fatal("tile not stored")
	}
}

// TestV3Put_SettingsChangesSavedInTheSameWrite (the old document's request-level "settings" beside the dashboard)
// is gone: on the tables a dashboard's settings are part of the dashboard sent (putSettings), saved in the same
// write, and a refused value refuses the whole save with nothing changed: TestDashboardSettings_RoundTripAndValidation.

func TestV3Put_Rejections(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	rev := currentRev(t, c, "d1")
	before := tablesDump(t, db)
	base := func() map[string]any { return v3Body(t, c, "d1") }
	many := func(count int) map[string]any {
		d := base()
		kids := make([]any, count)
		for i := range kids {
			kids[i] = tablesTile(fmt.Sprintf("m%d", i), 2*(i%24), 2*(i/24))
		}
		firstTab(d)["items"] = kids
		return d
	}
	deep := func(depth int) map[string]any {
		d := base()
		var node map[string]any
		for i := depth; i >= 1; i-- {
			inner := []any{}
			if node != nil {
				inner = []any{node}
			}
			node = map[string]any{"id": fmt.Sprintf("f%d", i), "kind": "folder", "name": "f", "size": "medium",
				"folder": map[string]any{"open": i == 1, "contentSize": "medium", "shape": "rounded", "showTitle": true, // closed inside: only the depth is tested
					"stopsStatusChecks": false, "items": inner}}
		}
		node["placement"] = map[string]any{"x": 0, "y": 0, "w": 48, "h": 48} // room for eleven folders inside each other
		firstTab(d)["items"] = []any{node}
		return d
	}
	noPlacement := base()
	delete(firstTab(noPlacement)["items"].([]any)[0].(map[string]any), "placement")
	badPath := base()
	badPath["path"] = "/a\\b"
	otherID := base()
	otherID["id"] = "zzz"
	unknown := base()
	unknown["id"] = "nope"
	cases := []struct {
		name string
		d    map[string]any
		rev  any
		url  string
		code int
		msg  string
	}{
		{"stale", base(), rev + 5, "d1", 409, "conflict"},
		// No revision is a malformed request (controller's ruling N1, 2026-12-15): 400, nothing changed.
		{"missing revision", base(), nil, "d1", 400, devRefusalCode},
		{"unknown", unknown, rev, "nope", 404, ""},
		{"id mismatch", otherID, rev, "d1", 400, "does not match"},
		{"5001 tiles", many(5001), rev, "d1", 400, "more than 5,000 tiles and folders"},
		{"depth 13", deep(13), rev, "d1", 400, "more than 12 deep"},
		{"no placement", noPlacement, rev, "d1", 400, "has no place on it"},
		{"unsafe path", badPath, rev, "d1", 400, "address"},
	}
	for _, tc := range cases {
		code, resp := v3Put(c, tc.url, tc.d, tc.rev)
		if code != tc.code || !strings.Contains(fmt.Sprint(resp), tc.msg) {
			t.Errorf("%s: %d %.300v", tc.name, code, resp)
		}
		if msg, _ := resp["error"].(string); tc.code == 400 && resp["code"] != devRefusalCode {
			noDeveloperWords(t, tc.name, msg)
		}
	}
	assertNothingChanged(t, db, before, "a refused save")
	// 5000 tiles and folders, and folders 12 deep, are within the limits.
	if code, resp := v3Put(c, "d1", many(5000), rev); code != 200 {
		t.Fatalf("5000 tiles: %d %.300v", code, resp)
	}
	if code, resp := v3Put(c, "d1", deep(12), rev+1); code != 200 {
		t.Fatalf("12 deep: %d %.300v", code, resp)
	}
}

func TestV3Put_DuplicateIDAcrossDashboards400(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addD2(t, db)
	d2 := v3Body(t, c, "d2")
	d2["path"] = "/d2"
	kids := firstTab(d2)["items"].([]any)
	firstTab(d2)["items"] = append(kids, tablesTile("e1", 0, 10)) // e1 belongs to d1
	before := tablesDump(t, db)
	code, resp := v3Put(c, "d2", d2, d2["revision"])
	if code != 400 {
		t.Fatalf("duplicate id: %d %v", code, resp)
	}
	noDeveloperWords(t, "duplicate id", fmt.Sprint(resp["error"]))
	assertNothingChanged(t, db, before, "a save reusing another dashboard's tile id")
}

func TestV3Put_PathClash409AndSamePathOK(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addD2(t, db)
	d2 := v3Body(t, c, "d2")
	d2["path"] = "d1" // normalises onto /d1
	before := tablesDump(t, db)
	code, resp := v3Put(c, "d2", d2, d2["revision"])
	// The answer names the address in its stored form (released 3.1 echoed it as sent, "d1"; the page shows only the
	// detail: reported to the controller, b5f part 5).
	if code != 409 || resp["error"] != "path_taken" || resp["dashboardId"] != "d1" || resp["path"] != "/d1" ||
		resp["detail"] != `/d1 is already the address of "First"; choose another.` {
		t.Fatalf("v3 put clash: %d %v", code, resp)
	}
	assertNothingChanged(t, db, before, "a clashing address")
	d2["path"] = "/d2"
	if code, resp := v3Put(c, "d2", d2, d2["revision"]); code != 200 {
		t.Fatalf("own path: %d %v", code, resp)
	}
}

func TestCreateDashboard(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	code, resp := c.do("POST", "/api/dashboards", map[string]any{"name": "Fresh", "path": "/fresh"})
	if code != 200 || resp["revision"] != float64(1) || resp["id"] == nil || resp["id"] == "" {
		t.Fatalf("create: %d %v", code, resp)
	}
	id := resp["id"].(string)
	d := wireOf(t, c.h, c.token, id)
	if d["name"] != "Fresh" || d["path"] != "/fresh" {
		t.Fatalf("stored: %v", d)
	}
	tabs := d["tabs"].([]any)
	if len(tabs) != 1 || tabs[0].(map[string]any)["name"] != "Home" {
		t.Fatalf("tabs: %v", tabs)
	}
	if _, has := d["settings"]; has { // every setting follows the global one
		t.Fatalf("settings not all following the global ones: %v", d["settings"])
	}
	// GET shows it.
	found := false
	for _, dd := range getView(t, c)["dashboards"].([]any) {
		if dd.(map[string]any)["id"] == id {
			found = true
		}
	}
	if !found {
		t.Fatal("GET does not show the created dashboard")
	}
	// Clash (also after normalisation) -> 409 path_taken; nothing added.
	before := tablesDump(t, db)
	for _, p := range []string{"/fresh", "fresh", "//d1"} {
		code, resp = c.do("POST", "/api/dashboards", map[string]any{"name": "Dup", "path": p})
		other, _ := resp["dashboardId"].(string)
		if code != 409 || resp["error"] != "path_taken" || other == "" || wireOf(t, c.h, c.token, other) == nil {
			t.Fatalf("clash %q: %d %v", p, code, resp)
		}
	}
	for _, bad := range []map[string]any{
		{"name": "X", "path": "/a\\b"}, {"name": "X", "path": ""}, {"name": "", "path": "/ok"},
		{"name": strings.Repeat("n", 300), "path": "/ok"}, {"name": "X", "path": " /pad"},
	} {
		if code, resp = c.do("POST", "/api/dashboards", bad); code != 400 {
			t.Fatalf("bad create %v: %d %v", bad, code, resp)
		}
	}
	assertNothingChanged(t, db, before, "a refused create")
}

func TestOrderDashboards(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addD2(t, db)
	revBefore := currentRev(t, c, "d1")
	before := tablesDump(t, db)
	for _, bad := range [][]string{{"d1"}, {"d1", "d1"}, {"d1", "d2", "ghost"}, {"d2", "d2"}, {}} {
		if code, resp := c.do("PUT", "/api/dashboards/order", map[string]any{"order": bad}); code != 400 {
			t.Fatalf("order %v: %d %v", bad, code, resp)
		}
	}
	assertNothingChanged(t, db, before, "a refused order")
	code, resp := c.do("PUT", "/api/dashboards/order", map[string]any{"order": []string{"d2", "d1"}})
	if code != 200 || resp["layout"] == nil {
		t.Fatalf("order: %d %v", code, resp)
	}
	trees := tablesTrees(t, db)
	if len(trees) != 2 || trees[0].Dashboard.ID != "d2" || trees[1].Dashboard.ID != "d1" {
		t.Fatalf("order now: %v", trees)
	}
	if currentRev(t, c, "d1") != revBefore {
		t.Fatal("order bumped a content revision")
	}
}

// findNode lists the nodes with id in dashboard d.
func findNode(d configdoc.Obj, id string) []configdoc.Obj {
	var out []configdoc.Obj
	configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if n["id"] == id {
			out = append(out, n)
		}
		return true
	})
	return out
}

// Route classification: every new route is protected (auth + CSRF) and the
// literal segments order/transfer are not mistaken for dashboard ids.
func TestV3Routes_AuthCSRFAndDispatch(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	before := tablesDump(t, db)
	routes := []struct{ method, path, body string }{
		{"PUT", "/api/dashboards/d1", `{"schema":3,"dashboard":{},"revision":1}`},
		{"POST", "/api/dashboards", `{"name":"a","path":"/a"}`},
		{"PUT", "/api/dashboards/order", `{"order":["d1"]}`},
		{"POST", "/api/dashboards/transfer", `{}`},
	}
	for _, rt := range routes {
		// No auth at all -> 401.
		req := httptest.NewRequest(rt.method, rt.path, strings.NewReader(rt.body))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without auth: %d", rt.method, rt.path, w.Code)
		}
		// Auth but no CSRF -> 403.
		req = httptest.NewRequest(rt.method, rt.path, strings.NewReader(rt.body))
		req.Header.Set("Authorization", "Bearer "+c.token)
		w = httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Errorf("%s %s without CSRF: %d", rt.method, rt.path, w.Code)
		}
	}
	// order/transfer reach their own handlers, not the {id} handler.
	code, resp := c.do("PUT", "/api/dashboards/order", map[string]interface{}{"order": []string{}})
	if code != 400 || strings.Contains(fmt.Sprint(resp), "Dashboard not found") {
		t.Errorf("order dispatched as id: %d %v", code, resp)
	}
	if code, _ := c.do("GET", "/api/dashboards/order", nil); code != 405 {
		t.Errorf("GET order: %d", code)
	}
	if code, _ := c.do("PUT", "/api/dashboards/transfer", nil); code != 405 {
		t.Errorf("PUT transfer: %d", code)
	}
	if code, _ := c.do("DELETE", "/api/dashboards/order?revision=1", nil); code != 405 {
		t.Errorf("DELETE order: %d", code)
	}
	if code, _ := c.do("GET", "/api/dashboards", nil); code != 405 {
		t.Errorf("GET /api/dashboards: %d", code)
	}
	assertNothingChanged(t, db, before, "refused requests")
}

// TestV3Routes_MigrationFailed503 (the old start's failure kinds) is gone: only the upgrade's outcome is left, and
// every dashboard write answers 503 while the upgrade has failed, transfer included: TestGetConfig_MigrationFailed503.

func TestReservedIDs_ImportRenames(t *testing.T) {
	// On the tables (phase 3.9 b12w): every imported dashboard gets an id of HOPS's own, never the file's.
	r, router, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	imp := []byte(`{"dashboards":[{"id":"order","name":"O","path":"/o","order":0,"tabs":[{"id":"t9","name":"T","order":0,
	  "groups":[{"id":"g9","name":"G","order":0,"entries":[{"id":"e9","name":"A","url":"https://a","order":0}]}]}]},
	  {"id":"transfer","name":"T","path":"/t","order":1,"tabs":[]}]}`)
	if code, resp := c.importFile(imp); code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	names := map[string]bool{}
	for _, x := range fileDashboards(exportAllOf(t, r)) {
		d := x.(map[string]any)
		if d["id"] == "order" || d["id"] == "transfer" {
			t.Fatalf("reserved id stored: %v", d)
		}
		names[fmt.Sprint(d["name"])] = true
	}
	if !names["O"] || !names["T"] {
		t.Fatalf("imported dashboards missing: %v", names)
	}
}

// A HOPS 2 dashboard whose id is one HOPS keeps for itself is told apart, and keeps its address (its path), so a
// bookmark to it still opens it; nothing of the admin's changed, so no notice says so (review 3.6c list r4, R4-1).
func TestReservedIDs_MigrationRenamesAndKeepsTheAddress(t *testing.T) {
	router, db := setupTestRouter(t)
	deleteFreshDashboards(t, db, "this test")
	seedTables(t, db, configdoc.Obj{"dashboards": []any{
		map[string]any{"id": "order", "name": "Ord", "path": "/ord", "order": 0, "tabs": []any{}},
		map[string]any{"id": "keep", "name": "Keep", "path": "/keep", "order": 1, "tabs": []any{}}}})
	c := newClient(t, router)
	all := map[string]*store.Dashboard{}
	for _, tr := range tablesTrees(t, db) {
		all[tr.Dashboard.ID] = tr.Dashboard
	}
	if all["order"] != nil || all["transfer"] != nil || all["keep"] == nil || len(all) != 2 {
		t.Fatalf("ids after the upgrade: %v", all)
	}
	var renamed *store.Dashboard
	for id, d := range all {
		if id != "keep" {
			renamed = d
		}
	}
	if renamed.Path != "/ord" || renamed.Name != "Ord" {
		t.Fatalf("its address changed: %+v", renamed)
	}
	if v := getView(t, c); v["migrationNotices"] != nil {
		t.Fatalf("a notice about it: %v", v["migrationNotices"])
	}
	// And the dashboard is reachable for editing.
	if code, resp := c.do("GET", "/api/dashboards/"+renamed.ID+"/settings", nil); code != 200 {
		t.Fatalf("%d %v", code, resp)
	}
}

func TestFreeSpace_BudgetFallsBackBelowEverything(t *testing.T) {
	fs := &freeSpace{cols: configdoc.RootColumns, budget: 10} // starved
	for i := 0; i < 100; i++ {
		fs.add(box{float64(2 * (i % 24)), float64(2 * (i / 24)), 2, 2}) // Small tiles filling the grid's rows
	}
	bottom := fs.bottom
	cell := fs.placeCells(0, 1, 1)
	if cell.y < bottom {
		t.Fatalf("starved placement overlaps: %+v (bottom %v)", cell, bottom)
	}
}

// TestV3Put_ClashChecksOnlyWhenPathChanged (a clash already stored must not block an unrelated save) is gone: the
// tables hold each address once (dashboards.path is UNIQUE), so a stored clash can't happen.

// TestV3Put_StripsTransientKeysKeepsOthers (the old document's own keys dropped, a stored unknown key kept) is gone:
// on the tables what the read alone sends comes back and is dropped (TestReadSaveReadIsTheSameTree), and any other key
// is refused by name with nothing saved (TestPutDashboard_RefusesLessThanAWholeDashboard's "partial").

func TestV3Put_TabLimit(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	d := v3Body(t, c, "d1")
	tabs := []any{}
	for i := 0; i < 201; i++ {
		tabs = append(tabs, map[string]any{"id": fmt.Sprintf("tab%d", i), "name": "T", "stopsStatusChecks": false, "items": []any{}})
	}
	d["tabs"] = tabs
	before := tablesDump(t, db)
	code, resp := v3Put(c, "d1", d, d["revision"])
	if code != 400 || !strings.Contains(fmt.Sprint(resp["error"]), "more than 200 tabs") {
		t.Fatalf("%d %v", code, resp)
	}
	noDeveloperWords(t, "201 tabs", fmt.Sprint(resp["error"]))
	assertNothingChanged(t, db, before, "201 tabs")
	d["tabs"] = tabs[:200]
	if code, resp := v3Put(c, "d1", d, d["revision"]); code != 200 {
		t.Fatalf("200 tabs: %d %.200v", code, resp)
	}
}

func TestV3Put_RootPathRefused(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	before := tablesDump(t, db)
	for _, p := range []string{"/", "//", ""} {
		d := v3Body(t, c, "d1")
		d["path"] = p
		if code, resp := v3Put(c, "d1", d, d["revision"]); code != 400 {
			t.Errorf("path %q: %d %v", p, code, resp)
		}
	}
	assertNothingChanged(t, db, before, "a save at the root address")
}

func TestV3Routes_OversizedBody413(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	before := tablesDump(t, db)
	big := strings.Repeat("a", 2<<20) // over the 1 MiB small-body cap
	if code, _ := c.do("POST", "/api/dashboards", map[string]interface{}{"name": big, "path": "/x"}); code != 413 {
		t.Errorf("create: %d", code)
	}
	if code, _ := c.do("PUT", "/api/dashboards/order", map[string]interface{}{"order": []string{big}}); code != 413 {
		t.Errorf("order: %d", code)
	}
	huge := strings.Repeat("a", 17<<20)
	if code, _ := v3Put(c, "d1", map[string]any{"id": "d1", "pad": huge}, 1); code != 413 {
		t.Errorf("put: %d", code)
	}
	if code, _ := c.do("POST", "/api/dashboards", saveAsNewBody(map[string]any{"id": "d1", "pad": huge})); code != 413 {
		t.Errorf("save as new: %d", code)
	}
	assertNothingChanged(t, db, before, "an oversized request")
}

// TestPutDashboardV3_UnchangedAfterRefactor (the old document's prepareDashboardWrite) is gone with it; what the
// reader sees of the same rules on the tables: a stale revision (TestPutDashboard_StaleRevisionConflicts), an unknown
// dashboard (TestPutDashboard_BumpsRevision), an unknown setting refused by name
// (TestPutDashboard_RefusesLessThanAWholeDashboard), stored settings kept (TestV3Put_RoundTripKeepsSettingsAndBumpsRevision).

// clone deep-copies a JSON-decoded dashboard body.
func clone(t *testing.T, m map[string]interface{}) map[string]interface{} {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var c map[string]interface{}
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return c
}
