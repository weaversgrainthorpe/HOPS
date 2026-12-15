package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// v3Body returns the stored dashboard id as a plain JSON-decoded map (a deep
// copy), ready to edit and send as a v3 PUT.
func v3Body(t *testing.T, c *apiClient, id string) map[string]interface{} {
	t.Helper()
	v := getView(t, c)
	for _, d := range v["dashboards"].([]interface{}) {
		if dm := d.(map[string]interface{}); dm["id"] == id {
			b, _ := json.Marshal(dm)
			var out map[string]interface{}
			_ = json.Unmarshal(b, &out)
			return out
		}
	}
	t.Fatalf("dashboard %s not in GET /api/config", id)
	return nil
}

func v3Put(c *apiClient, id string, d map[string]interface{}, rev interface{}) (int, map[string]interface{}) {
	return c.do("PUT", "/api/dashboards/"+id, map[string]interface{}{"schema": 3, "dashboard": d, "revision": rev, "layoutVersion": configdoc.LayoutVersion})
}

// putSettings saves a dashboard's own settings the way the editor's Save
// does: PUT /api/dashboards/{id} with the dashboard as it is and the setting
// changes beside it (an absent key is unchanged, null resets it to inherit).
func putSettings(t *testing.T, c *apiClient, id string, overrides map[string]interface{}, rev interface{}) (int, map[string]interface{}) {
	t.Helper()
	return c.do("PUT", "/api/dashboards/"+id, map[string]interface{}{"schema": 3, "dashboard": v3Body(t, c, id), "revision": rev,
		"layoutVersion": configdoc.LayoutVersion, "settings": overrides})
}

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

func TestV3Put_RoundTripKeepsSettingsAndBumpsRevision(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	// Give d1 a stored setting via the settings endpoint.
	if code, r := putSettings(t, c, "d1", map[string]interface{}{"statusChecksEnabled": false}, 1); code != 200 {
		t.Fatalf("settings: %d %v", code, r)
	}
	d := v3Body(t, c, "d1")
	d["name"] = "Renamed"
	kids := rootOf(d)["children"].([]interface{})
	rootOf(d)["children"] = append(kids, tileJSON("tile-new", 5, 6))    // below the seeded folder
	d["settings"] = map[string]interface{}{"statusChecksEnabled": true} // must be ignored
	code, resp := v3Put(c, "d1", d, 2)
	if code != 200 || resp["revision"] != float64(3) {
		t.Fatalf("put: %d %v", code, resp)
	}
	if lay, _ := resp["layout"].(map[string]interface{}); lay == nil || lay["schemaVersion"] != float64(3) || layoutDashName(resp, "d1") != "Renamed" {
		t.Fatalf("response lacks the fresh layout: %v", resp)
	}
	got := storedDashboards(storedDocOldForB5e(t, db))["d1"]
	if got["name"] != "Renamed" || got["revision"] != float64(3) {
		t.Fatalf("stored: %v", got)
	}
	if s := got["settings"].(configdoc.Obj); s["statusChecksEnabled"] != false {
		t.Fatalf("body settings leaked / stored settings lost: %v", s)
	}
	if len(rootOf(map[string]interface{}{"tabs": got["tabs"]})["children"].([]interface{})) != len(kids)+1 {
		t.Fatal("tile not stored")
	}
}

// The editor's draft saves its settings changes in the same write (request-level "settings":
// absent key unchanged, null resets), at one revision; a bad value refuses the whole save.
func TestV3Put_SettingsChangesSavedInTheSameWrite(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	if code, r := putSettings(t, c, "d1", map[string]interface{}{"statusCheckIntervalMinutes": 7}, 1); code != 200 {
		t.Fatalf("settings: %d %v", code, r)
	}
	d := v3Body(t, c, "d1")
	d["name"] = "Renamed"
	put := func(settings map[string]interface{}, rev int) (int, map[string]interface{}) {
		return c.do("PUT", "/api/dashboards/d1", map[string]interface{}{"schema": 3, "dashboard": d, "revision": rev,
			"layoutVersion": configdoc.LayoutVersion, "settings": settings})
	}
	// A refused value: nothing is written (name, settings and revision stay).
	if code, r := put(map[string]interface{}{"statusCheckTimeoutSeconds": "soon"}, 2); code != 400 || !strings.Contains(fmt.Sprint(r["error"]), "Not saved") {
		t.Fatalf("bad setting: %d %v", code, r)
	}
	if code, r := put(map[string]interface{}{"nope": true}, 2); code != 400 {
		t.Fatalf("unknown setting: %d %v", code, r)
	}
	if got := storedDashboards(storedDocOldForB5e(t, db))["d1"]; got["name"] == "Renamed" || got["revision"] != float64(2) {
		t.Fatalf("a refused save wrote: %v", got)
	}
	code, resp := put(map[string]interface{}{"statusChecksEnabled": false, "statusCheckIntervalMinutes": nil}, 2)
	if code != 200 || resp["revision"] != float64(3) {
		t.Fatalf("put: %d %v", code, resp)
	}
	got := storedDashboards(storedDocOldForB5e(t, db))["d1"]
	s := got["settings"].(configdoc.Obj)
	if got["name"] != "Renamed" || s["statusChecksEnabled"] != false || s["statusCheckIntervalMinutes"] != nil {
		t.Fatalf("stored: %v", got)
	}
	// Without "settings" the stored ones are kept, as before.
	d2 := v3Body(t, c, "d1")
	d2["settings"] = map[string]interface{}{"statusChecksEnabled": true}
	if code, r := v3Put(c, "d1", d2, 3); code != 200 {
		t.Fatalf("put without settings: %d %v", code, r)
	}
	if s := storedDashboards(storedDocOldForB5e(t, db))["d1"]["settings"].(configdoc.Obj); s["statusChecksEnabled"] != false {
		t.Fatalf("stored settings lost: %v", s)
	}
	// GET settings says what each setting is without the override.
	_, gs := c.do("GET", "/api/dashboards/d1/settings", nil)
	inh, _ := gs["inherited"].(map[string]interface{})
	if inh == nil || inh["statusChecksEnabled"] != true {
		t.Fatalf("inherited: %v", gs)
	}
}

func TestV3Put_Rejections(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	before := storedRawOldForB5e(db)
	base := func() map[string]interface{} { return v3Body(t, c, "d1") }
	many := func(count int) map[string]interface{} {
		d := base()
		kids := make([]interface{}, count)
		for i := range kids {
			kids[i] = tileJSON(fmt.Sprintf("m%d", i), 0, i)
		}
		rootOf(d)["children"] = kids
		return d
	}
	deep := func(depth int) map[string]interface{} {
		d := base()
		var node interface{} = tileJSON("leaf", 0, 0)
		for i := depth - 1; i >= 1; i-- {
			node = map[string]interface{}{"id": fmt.Sprintf("f%d", i), "kind": "folder", "name": "f", "display": "expanded",
				"placement": map[string]interface{}{"x": 0, "y": 0, "w": 1, "h": 1},
				"content":   map[string]interface{}{"columns": 1, "children": []interface{}{node}}}
		}
		rootOf(d)["children"] = []interface{}{node}
		return d
	}
	noPlacement := base()
	delete(rootOf(noPlacement)["children"].([]interface{})[0].(map[string]interface{}), "placement")
	badPath := base()
	badPath["path"] = "/a\\b"
	otherID := base()
	otherID["id"] = "zzz"
	cases := []struct {
		name string
		d    map[string]interface{}
		rev  interface{}
		url  string
		code int
		msg  string
	}{
		{"stale", base(), 7, "d1", 409, "conflict"},
		{"missing revision", base(), nil, "d1", 409, "conflict"},
		{"unknown", base(), 1, "nope", 404, ""},
		{"id mismatch", otherID, 1, "d1", 400, "does not match"},
		// HOPS's own check's problems are in the log, the refusal in plain words (review 3.6c list r17, R17-2).
		{"5001 nodes", many(5001), 1, "d1", 400, "log:5000"},
		{"depth 13", deep(13), 1, "d1", 400, "log:12"},
		{"no placement", noPlacement, 1, "d1", 400, "log:placement"},
		{"unsafe path", badPath, 1, "d1", 400, "address"},
	}
	for _, tc := range cases {
		logs := problemLog(t)
		code, resp := v3Put(c, tc.url, tc.d, tc.rev)
		if tc.url == "nope" {
			tc.d["id"] = "nope"
			code, resp = v3Put(c, "nope", tc.d, tc.rev)
		}
		if logged, ok := strings.CutPrefix(tc.msg, "log:"); ok {
			if code != tc.code {
				t.Errorf("%s: %d %v", tc.name, code, resp)
			}
			refusedByTheCheck(t, tc.name, fmt.Sprint(resp["error"]), logs, logged)
			continue
		}
		if code != tc.code || !strings.Contains(fmt.Sprint(resp), tc.msg) {
			t.Errorf("%s: %d %v", tc.name, code, resp)
		}
	}
	if storedRawOldForB5e(db) != before {
		t.Fatal("a rejected save changed the document")
	}
	// An accepted 5000-node save passes the limit.
	if code, resp := v3Put(c, "d1", many(5000), 1); code != 200 {
		t.Fatalf("5000 nodes: %d %.200v", code, resp)
	}
}

func TestV3Put_DuplicateIDAcrossDashboards400(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	addD2OldForB5e(t, db)
	d2 := v3Body(t, c, "d2")
	d2["path"] = "/d2"
	kids := rootOf(d2)["children"].([]interface{})
	rootOf(d2)["children"] = append(kids, tileJSON("e1", 6, 6)) // e1 belongs to d1
	before := storedRawOldForB5e(db)
	logs := logsTo(t)
	code, resp := v3Put(c, "d2", d2, 1)
	faultLogged(t, "duplicate id", code, resp, computeDocFaultText, logs, `duplicate id \"e1\"`)
	if storedRawOldForB5e(db) != before {
		t.Fatal("document changed")
	}
}

func TestV3Put_PathClash409AndSamePathOK(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	addD2OldForB5e(t, db)
	d2 := v3Body(t, c, "d2")
	d2["path"] = "d1" // normalises onto /d1
	code, resp := v3Put(c, "d2", d2, 1)
	if code != 409 || resp["error"] != "path_taken" || resp["dashboardId"] != "d1" || resp["path"] != "d1" {
		t.Fatalf("v3 put clash: %d %v", code, resp)
	}
	d2["path"] = "/d2"
	if code, resp := v3Put(c, "d2", d2, 1); code != 200 {
		t.Fatalf("own path: %d %v", code, resp)
	}
}

func TestCreateDashboard(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	code, resp := c.do("POST", "/api/dashboards", map[string]interface{}{"name": "Fresh", "path": "/fresh"})
	if code != 200 || resp["revision"] != float64(1) || resp["id"] == nil || resp["id"] == "" {
		t.Fatalf("create: %d %v", code, resp)
	}
	id := resp["id"].(string)
	d := storedDashboards(storedDocOldForB5e(t, db))[id]
	if d == nil || d["name"] != "Fresh" || d["path"] != "/fresh" {
		t.Fatalf("stored: %v", d)
	}
	assertCurrentDashboard(t, d)
	tabs := d["tabs"].([]any)
	tab := tabs[0].(configdoc.Obj)
	if len(tabs) != 1 || tab["name"] != "Home" {
		t.Fatalf("tabs: %v", tabs)
	}
	for _, v := range d["settings"].(configdoc.Obj) {
		if v != nil {
			t.Fatalf("settings not all-null: %v", d["settings"])
		}
	}
	// GET shows it.
	found := false
	for _, dd := range getView(t, c)["dashboards"].([]interface{}) {
		if dd.(map[string]interface{})["id"] == id {
			found = true
		}
	}
	if !found {
		t.Fatal("GET does not show the created dashboard")
	}
	// Clash (also after normalisation) -> 409 path_taken; nothing added, no backup.
	for _, p := range []string{"/fresh", "fresh", "//d1"} {
		code, resp = c.do("POST", "/api/dashboards", map[string]interface{}{"name": "Dup", "path": p})
		if code != 409 || resp["error"] != "path_taken" || resp["dashboardId"] == "" || resp["dashboardId"] == nil ||
			storedDashboards(storedDocOldForB5e(t, db))[resp["dashboardId"].(string)] == nil {
			t.Fatalf("clash %q: %d %v", p, code, resp)
		}
	}
	for _, bad := range []map[string]interface{}{
		{"name": "X", "path": "/a\\b"}, {"name": "X", "path": ""}, {"name": "", "path": "/ok"},
		{"name": strings.Repeat("n", 300), "path": "/ok"}, {"name": "X", "path": " /pad"},
	} {
		if code, resp = c.do("POST", "/api/dashboards", bad); code != 400 {
			t.Fatalf("bad create %v: %d %v", bad, code, resp)
		}
	}
}

func TestOrderDashboards(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	addD2OldForB5e(t, db)
	revBefore := storedDashboards(storedDocOldForB5e(t, db))["d1"]["revision"]
	for _, bad := range [][]string{{"d1"}, {"d1", "d1"}, {"d1", "d2", "ghost"}, {"d2", "d2"}, {}} {
		if code, resp := c.do("PUT", "/api/dashboards/order", map[string]interface{}{"order": bad}); code != 400 {
			t.Fatalf("order %v: %d %v", bad, code, resp)
		}
	}
	code, resp := c.do("PUT", "/api/dashboards/order", map[string]interface{}{"order": []string{"d2", "d1"}})
	if code != 200 || resp["layout"] == nil {
		t.Fatalf("order: %d %v", code, resp)
	}
	s := storedDashboards(storedDocOldForB5e(t, db))
	if s["d2"]["order"] != float64(0) || s["d1"]["order"] != float64(1) {
		t.Fatalf("orders: d1=%v d2=%v", s["d1"]["order"], s["d2"]["order"])
	}
	if s["d1"]["revision"] != revBefore {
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
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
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
}

func TestV3Routes_MigrationFailed503(t *testing.T) {
	router, _ := setupOldHarnessForB5eWithMigration(t, &configdoc.MigrationResult{Failed: true})
	c := newClient(t, router)
	for _, rt := range []struct{ method, path string }{
		{"POST", "/api/dashboards"}, {"PUT", "/api/dashboards/order"}, {"POST", "/api/dashboards/transfer"},
	} {
		if code, _ := c.do(rt.method, rt.path, map[string]interface{}{}); code != 503 {
			t.Errorf("%s %s: %d", rt.method, rt.path, code)
		}
	}
}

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
// bookmark to it still opens it; nothing of the admin's changed, so no banner says so (review 3.6c list r4, R4-1).
func TestReservedIDs_MigrationRenamesAndKeepsTheAddress(t *testing.T) {
	v2 := `{"dashboards":[{"id":"order","name":"Ord","path":"/ord","order":0,"tabs":[]},
	  {"id":"keep","name":"Keep","path":"/keep","order":1,"tabs":[]}]}`
	router, db := setupOldHarnessForB5eSeeded(t, v2)
	c := newClient(t, router)
	all := storedDashboards(storedDocOldForB5e(t, db))
	if all["order"] != nil || all["order-2"] == nil || all["keep"] == nil {
		t.Fatalf("ids after migration: %v", all)
	}
	if p := all["order-2"]["path"]; p != "/ord" {
		t.Fatalf("its address changed: %v", p)
	}
	if v := getView(t, c); v["migrationNotices"] != nil {
		t.Fatalf("a banner about it: %v", v["migrationNotices"])
	}
	// And the dashboard is reachable for editing.
	if code, resp := c.do("GET", "/api/dashboards/order-2/settings", nil); code != 200 {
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

func TestV3Put_ClashChecksOnlyWhenPathChanged(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	addD2OldForB5e(t, db)
	// Force a pre-existing clash directly in the store.
	doc := storedDocOldForB5e(t, db)
	storedDashboards(doc)["d2"]["path"] = "/d1"
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	d2 := v3Body(t, c, "d2")
	d2["name"] = "Renamed only"
	if code, resp := v3Put(c, "d2", d2, 1); code != 200 {
		t.Fatalf("unchanged clashing path blocked an unrelated save: %d %v", code, resp)
	}
}

func TestV3Put_StripsTransientKeysKeepsOthers(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	// customKey is already stored (an older import kept it), so it is exempt
	// from the unknown-field refusal and stays.
	stored := storedDocOldForB5e(t, db)
	storedDashboards(stored)["d1"]["customKey"] = "keep me"
	if err := configdoc.Save(db, stored); err != nil {
		t.Fatal(err)
	}
	d := v3Body(t, c, "d1")
	for _, k := range []string{"schemaVersion", "layout", "migrationNotices", "notices", "dashboardRevisions", "v3OnlyDashboards"} {
		d[k] = "junk"
	}
	if code, resp := v3Put(c, "d1", d, 1); code != 200 {
		t.Fatalf("%d %v", code, resp)
	}
	got := storedDashboards(storedDocOldForB5e(t, db))["d1"]
	for _, k := range []string{"schemaVersion", "layout", "migrationNotices", "notices", "dashboardRevisions", "v3OnlyDashboards"} {
		if _, has := got[k]; has {
			t.Errorf("transient key %s stored", k)
		}
	}
	if got["customKey"] != "keep me" {
		t.Error("ordinary key dropped")
	}
}

func TestV3Put_TabLimit(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	d := v3Body(t, c, "d1")
	tabs := []interface{}{}
	for i := 0; i < 201; i++ {
		tabs = append(tabs, map[string]interface{}{"id": fmt.Sprintf("tab%d", i), "name": "T",
			"root": map[string]interface{}{"columns": configdoc.RootColumns, "children": []interface{}{}}})
	}
	d["tabs"] = tabs
	logs := problemLog(t)
	code, resp := v3Put(c, "d1", d, 1)
	if code != 400 {
		t.Fatalf("%d %v", code, resp)
	}
	refusedByTheCheck(t, "201 tabs", fmt.Sprint(resp["error"]), logs, "200")
	d["tabs"] = tabs[:200]
	if code, resp := v3Put(c, "d1", d, 1); code != 200 {
		t.Fatalf("200 tabs: %d %.200v", code, resp)
	}
}

func TestV3Put_RootPathRefused(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	for _, p := range []string{"/", "//", ""} {
		d := v3Body(t, c, "d1")
		d["path"] = p
		if code, resp := v3Put(c, "d1", d, 1); code != 400 {
			t.Errorf("path %q: %d %v", p, code, resp)
		}
	}
}

func TestV3Routes_OversizedBody413(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	before := storedRawOldForB5e(db)
	big := strings.Repeat("a", 2<<20) // over the 1 MiB small-body cap
	if code, _ := c.do("POST", "/api/dashboards", map[string]interface{}{"name": big, "path": "/x"}); code != 413 {
		t.Errorf("create: %d", code)
	}
	if code, _ := c.do("PUT", "/api/dashboards/order", map[string]interface{}{"order": []string{big}}); code != 413 {
		t.Errorf("order: %d", code)
	}
	huge := strings.Repeat("a", 17<<20)
	if code, _ := c.do("PUT", "/api/dashboards/d1", map[string]interface{}{"schema": 3, "revision": 1,
		"dashboard": map[string]interface{}{"id": "d1", "pad": huge}}); code != 413 {
		t.Errorf("put: %d", code)
	}
	if storedRawOldForB5e(db) != before {
		t.Fatal("oversized request changed the document")
	}
}

func TestPutDashboardV3_UnchangedAfterRefactor(t *testing.T) {
	stored, err := configdoc.MigrateV2(configdoc.Obj{"dashboards": []any{legacyDash("First")}})
	if err != nil {
		t.Fatal(err)
	}
	prev := storedDashboards(stored)["d1"]
	prev["settings"].(configdoc.Obj)["statusChecksEnabled"] = false
	cur, _ := intRevision(prev["revision"])
	in, err := deepCopyObj(prev)
	if err != nil {
		t.Fatal(err)
	}
	in["name"] = "B"
	in["display"] = configdoc.Obj{}
	in["order"] = float64(7)
	in["settings"] = configdoc.Obj{"statusChecksEnabled": true}
	nd, rev, err := prepareDashboardWrite(stored, "d1", in, float64(cur))
	if err != nil || rev != cur+1 {
		t.Fatalf("prepare: %v %d", err, rev)
	}
	if nd["revision"] != cur+1 || nd["order"] != prev["order"] || nd["name"] != "B" || nd["display"] != nil {
		t.Fatalf("prepared: %v", nd)
	}
	if s := nd["settings"].(configdoc.Obj); s["statusChecksEnabled"] != false {
		t.Fatalf("settings not kept: %v", s)
	}
	if _, _, err := prepareDashboardWrite(stored, "d1", in, float64(cur-1)); err == nil {
		t.Fatal("stale revision accepted")
	}
	if _, _, err := prepareDashboardWrite(stored, "ghost", in, float64(cur)); err == nil {
		t.Fatal("unknown dashboard accepted")
	}
	in["mystery"] = 1
	if _, _, err := prepareDashboardWrite(stored, "d1", in, float64(cur)); err == nil || !strings.Contains(err.Error(), "mystery") {
		t.Fatalf("unknown field: %v", err)
	}
	if prev["name"] != "First" {
		t.Fatal("prepare changed the stored document")
	}
}

// clone deep-copies a JSON-decoded dashboard body.
func clone(t *testing.T, m map[string]interface{}) map[string]interface{} {
	t.Helper()
	c, err := deepCopyObj(configdoc.Obj(m))
	if err != nil {
		t.Fatal(err)
	}
	return c
}
