package api

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// moveSetup seeds d1 and d2, takes both dashboards as the editor holds them,
// then moves e1 from d1 to d2's first tab. It returns the pre-move bodies and
// the revisions the move left.
func moveSetup(t *testing.T) (c *apiClient, db *sql.DB, src, dst map[string]interface{}, srcRev, dstRev float64) {
	t.Helper()
	router, db := setupTestRouter(t)
	c = newClient(t, router)
	seed(t, db)
	addD2(t, db)
	src, dst = v3Body(t, c, "d1"), v3Body(t, c, "d2")
	tabID := dst["tabs"].([]interface{})[0].(map[string]interface{})["id"]
	code, resp := c.do("POST", "/api/dashboards/transfer", transferBody(map[string]interface{}{
		"mode": "move", "target": map[string]interface{}{"tabId": tabID}}))
	if code != 200 {
		t.Fatalf("move: %d %v", code, resp)
	}
	return c, db, src, dst, resp["sourceRevision"].(float64), resp["targetRevision"].(float64)
}

func undoBody(src, dst map[string]interface{}, srcRev, dstRev interface{}) map[string]interface{} {
	return map[string]interface{}{
		"source":        map[string]interface{}{"id": "d1", "revision": srcRev, "dashboard": src},
		"target":        map[string]interface{}{"id": "d2", "revision": dstRev, "dashboard": dst},
		"layoutVersion": configdoc.LayoutVersion,
	}
}

func withoutRevision(t *testing.T, d configdoc.Obj) string {
	t.Helper()
	cp := make(configdoc.Obj, len(d))
	for k, v := range d {
		if k != "revision" {
			cp[k] = v
		}
	}
	b, err := json.Marshal(cp) // map keys are sorted: stable
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestUndoTransfer_RestoresBothExactly(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addD2(t, db)
	before := storedDashboards(storedDoc(t, db))
	src, dst := v3Body(t, c, "d1"), v3Body(t, c, "d2")
	tabID := dst["tabs"].([]interface{})[0].(map[string]interface{})["id"]
	code, resp := c.do("POST", "/api/dashboards/transfer", transferBody(map[string]interface{}{
		"mode": "move", "target": map[string]interface{}{"tabId": tabID}}))
	if code != 200 {
		t.Fatalf("move: %d %v", code, resp)
	}
	n := backupCount(t, c)
	code, resp = c.do("POST", "/api/dashboards/transfer/undo", undoBody(src, dst, resp["sourceRevision"], resp["targetRevision"]))
	if code != 200 || resp["sourceRevision"] != float64(3) || resp["targetRevision"] != float64(3) {
		t.Fatalf("undo: %d %.300v", code, resp)
	}
	if lay, _ := resp["layout"].(map[string]interface{}); lay == nil || lay["schemaVersion"] != float64(3) {
		t.Fatalf("response lacks the fresh layout: %.300v", resp)
	}
	if backupCount(t, c) != n+1 {
		t.Fatal("undo took no backup")
	}
	after := storedDashboards(storedDoc(t, db))
	for _, id := range []string{"d1", "d2"} {
		if withoutRevision(t, after[id]) != withoutRevision(t, before[id]) {
			t.Errorf("%s not restored:\n got %s\nwant %s", id, withoutRevision(t, after[id]), withoutRevision(t, before[id]))
		}
		if after[id]["revision"] != float64(3) {
			t.Errorf("%s revision %v, want 3", id, after[id]["revision"])
		}
	}
	if len(findNode(after["d1"], "e1")) != 1 || len(findNode(after["d2"], "e1")) != 0 {
		t.Fatal("e1 not back in d1 only")
	}
}

func TestUndoTransfer_ConflictOnEitherRevisionChangesNothing(t *testing.T) {
	for _, stale := range []string{"d1", "d2"} {
		t.Run(stale, func(t *testing.T) {
			c, db, src, dst, srcRev, dstRev := moveSetup(t)
			// An edit after the move bumps the stale dashboard.
			cur := map[string]float64{"d1": srcRev, "d2": dstRev}
			d := v3Body(t, c, stale)
			d["name"] = "Edited"
			if code, r := v3Put(c, stale, d, cur[stale]); code != 200 {
				t.Fatalf("edit: %d %v", code, r)
			}
			beforeRaw := storedRaw(db)
			n := backupCount(t, c)
			code, resp := c.do("POST", "/api/dashboards/transfer/undo", undoBody(src, dst, srcRev, dstRev))
			if code != 409 {
				t.Fatalf("undo: %d %v, want 409", code, resp)
			}
			if resp["dashboardId"] != stale || resp["dashboardName"] != "Edited" || !strings.Contains(fmt.Sprint(resp["detail"]), `"Edited"`) {
				t.Errorf("409 does not name the dashboard: %v", resp)
			}
			if storedRaw(db) != beforeRaw || backupCount(t, c) != n {
				t.Fatal("refused undo wrote or took a backup")
			}
		})
	}
}

func TestUndoTransfer_SecondUndoIs409(t *testing.T) {
	c, db, src, dst, srcRev, dstRev := moveSetup(t)
	if code, resp := c.do("POST", "/api/dashboards/transfer/undo", undoBody(src, dst, srcRev, dstRev)); code != 200 {
		t.Fatalf("first undo: %d %v", code, resp)
	}
	before := storedRaw(db)
	code, resp := c.do("POST", "/api/dashboards/transfer/undo", undoBody(src, dst, srcRev, dstRev))
	if code != 409 || resp["dashboardId"] != "d1" {
		t.Fatalf("second undo: %d %v, want 409 naming d1", code, resp)
	}
	if storedRaw(db) != before {
		t.Fatal("second undo changed the document")
	}
}

func TestUndoTransfer_RunsSaveValidation(t *testing.T) {
	c, db, src, dst, srcRev, dstRev := moveSetup(t)
	before := storedRaw(db)
	cases := map[string]func(s, d map[string]interface{}){
		"bad url": func(s, _ map[string]interface{}) {
			kids := rootOf(s)["children"].([]interface{})
			rootOf(s)["children"] = append(kids, merge(tileJSON("tile-bad", 0, 20), map[string]interface{}{"url": "javascript:alert(1)"}))
		},
		"unknown field on a tile": func(_, d map[string]interface{}) {
			kids := rootOf(d)["children"].([]interface{})
			rootOf(d)["children"] = append(kids, merge(tileJSON("tile-odd", 0, 20), map[string]interface{}{"mystery": 1}))
		},
		"description too long": func(s, _ map[string]interface{}) {
			kids := rootOf(s)["children"].([]interface{})
			rootOf(s)["children"] = append(kids, merge(tileJSON("tile-long", 0, 20), map[string]interface{}{"description": strings.Repeat("d", maxDescriptionRunes+1)}))
		},
		// The dashboards together must keep ids unique: e1 in both is refused.
		"duplicate id": func(_, d map[string]interface{}) {
			kids := rootOf(d)["children"].([]interface{})
			rootOf(d)["children"] = append(kids, tileJSON("e1", 0, 20))
		},
	}
	for name, mutate := range cases {
		s, d := clone(t, src), clone(t, dst)
		mutate(s, d)
		code, resp := c.do("POST", "/api/dashboards/transfer/undo", undoBody(s, d, srcRev, dstRev))
		if code != 400 {
			t.Errorf("%s: %d %v, want 400", name, code, resp)
		}
		if storedRaw(db) != before {
			t.Fatalf("%s: refused undo changed the document", name)
		}
	}
	// The bad URL refusal names the dashboard.
	s := clone(t, src)
	cases["bad url"](s, nil)
	_, resp := c.do("POST", "/api/dashboards/transfer/undo", undoBody(s, dst, srcRev, dstRev))
	if resp["dashboardId"] != "d1" || !strings.Contains(fmt.Sprint(resp["error"]), `"First"`) {
		t.Errorf("refusal does not name the dashboard: %v", resp)
	}
}

func TestUndoTransfer_RefusesBadRequests(t *testing.T) {
	c, db, src, dst, srcRev, dstRev := moveSetup(t)
	before := storedRaw(db)
	ghost := clone(t, dst)
	ghost["id"] = "ghost"
	for name, tc := range map[string]struct {
		body map[string]interface{}
		want int
	}{
		"same dashboard": {merge(undoBody(src, dst, srcRev, dstRev), map[string]interface{}{
			"target": map[string]interface{}{"id": "d1", "revision": srcRev, "dashboard": src}}), 400},
		"id mismatch": {merge(undoBody(src, dst, srcRev, dstRev), map[string]interface{}{
			"target": map[string]interface{}{"id": "d2", "revision": dstRev, "dashboard": src}}), 400},
		"no dashboard": {merge(undoBody(src, dst, srcRev, dstRev), map[string]interface{}{
			"target": map[string]interface{}{"id": "d2", "revision": dstRev}}), 400},
		"no ids": {map[string]interface{}{"layoutVersion": configdoc.LayoutVersion}, 400},
		"unknown target": {merge(undoBody(src, ghost, srcRev, dstRev), map[string]interface{}{
			"target": map[string]interface{}{"id": "ghost", "revision": dstRev, "dashboard": ghost}}), 404},
		"old layout":       {merge(undoBody(src, dst, srcRev, dstRev), map[string]interface{}{"layoutVersion": 1}), 409},
		"missing revision": {undoBody(src, dst, nil, dstRev), 409},
	} {
		if code, resp := c.do("POST", "/api/dashboards/transfer/undo", tc.body); code != tc.want {
			t.Errorf("%s: %d %v, want %d", name, code, resp, tc.want)
		}
	}
	if code, _ := c.do("GET", "/api/dashboards/transfer/undo", nil); code != 405 {
		t.Errorf("GET undo: %d", code)
	}
	if storedRaw(db) != before {
		t.Fatal("a refused undo changed the document")
	}
}

func TestUndoTransfer_KeepsSettings(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addD2(t, db)
	if code, r := c.do("PUT", "/api/dashboards/d1/settings", map[string]interface{}{
		"overrides": map[string]interface{}{"statusChecksEnabled": false}, "revision": 1}); code != 200 {
		t.Fatalf("settings: %d %v", code, r)
	}
	src, dst := v3Body(t, c, "d1"), v3Body(t, c, "d2")
	tabID := dst["tabs"].([]interface{})[0].(map[string]interface{})["id"]
	code, resp := c.do("POST", "/api/dashboards/transfer", transferBody(map[string]interface{}{
		"mode": "move", "sourceRevision": 2, "target": map[string]interface{}{"tabId": tabID}}))
	if code != 200 {
		t.Fatalf("move: %d %v", code, resp)
	}
	srcRev, dstRev := resp["sourceRevision"], resp["targetRevision"]
	// Changed settings are refused, naming the field and the dashboard.
	changed := clone(t, src)
	changed["settings"] = map[string]interface{}{"statusChecksEnabled": true}
	before := storedRaw(db)
	code, resp = c.do("POST", "/api/dashboards/transfer/undo", undoBody(changed, dst, srcRev, dstRev))
	if code != 400 || resp["dashboardId"] != "d1" || !strings.Contains(fmt.Sprint(resp["error"]), `"settings"`) || !strings.Contains(fmt.Sprint(resp["error"]), `"First"`) {
		t.Fatalf("changed settings: %d %v", code, resp)
	}
	if storedRaw(db) != before {
		t.Fatal("refused undo changed the document")
	}
	// Left out, settings are kept; an older order is ignored, the stored one kept.
	delete(src, "settings")
	src["order"] = 99
	code, resp = c.do("POST", "/api/dashboards/transfer/undo", undoBody(src, dst, srcRev, dstRev))
	if code != 200 {
		t.Fatalf("undo: %d %v", code, resp)
	}
	got := storedDashboards(storedDoc(t, db))["d1"]
	if s := got["settings"].(configdoc.Obj); s["statusChecksEnabled"] != false {
		t.Fatalf("stored settings lost: %v", s)
	}
	if got["order"] == float64(99) {
		t.Fatal("body order stored")
	}
}

// A tile with a stored address v3 refuses (kept while unchanged) can be moved
// back by undo: its stored address counts as kept from the other dashboard.
func TestUndoTransfer_KeepsStoredAddressOfMovedTile(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addD2(t, db)
	doc := storedDoc(t, db)
	e1 := findNode(storedDashboards(doc)["d1"], "e1")[0]
	e1["url"] = "rdp://old-host"
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	src, dst := v3Body(t, c, "d1"), v3Body(t, c, "d2")
	tabID := dst["tabs"].([]interface{})[0].(map[string]interface{})["id"]
	code, resp := c.do("POST", "/api/dashboards/transfer", transferBody(map[string]interface{}{
		"mode": "move", "target": map[string]interface{}{"tabId": tabID}}))
	if code != 200 {
		t.Fatalf("move: %d %v", code, resp)
	}
	code, resp = c.do("POST", "/api/dashboards/transfer/undo", undoBody(src, dst, resp["sourceRevision"], resp["targetRevision"]))
	if code != 200 {
		t.Fatalf("undo: %d %v", code, resp)
	}
	if got := findNode(storedDashboards(storedDoc(t, db))["d1"], "e1"); len(got) != 1 || got[0]["url"] != "rdp://old-host" {
		t.Fatalf("e1 not restored with its address: %v", got)
	}
}

func TestUndoTransfer_AuthCSRFAndBodyLimit(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	before := storedRaw(db)
	req := httptest.NewRequest("POST", "/api/dashboards/transfer/undo", strings.NewReader(`{}`))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("without auth: %d", w.Code)
	}
	req = httptest.NewRequest("POST", "/api/dashboards/transfer/undo", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer "+c.token)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Errorf("without CSRF: %d", w.Code)
	}
	huge := strings.Repeat("a", 2*maxDashboardBodyBytes+1)
	if code, _ := c.do("POST", "/api/dashboards/transfer/undo", map[string]interface{}{"source": map[string]interface{}{"id": huge}}); code != 413 {
		t.Errorf("oversized: %d", code)
	}
	if storedRaw(db) != before {
		t.Fatal("refused request changed the document")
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

// An undo restores items only: a change to a dashboard-level field or to a tab
// is refused by name, before anything is written.
func TestUndoTransfer_RefusesDashboardAndTabChanges(t *testing.T) {
	c, db, src, dst, srcRev, dstRev := moveSetup(t)
	before := storedRaw(db)
	tab0 := func(d map[string]interface{}) map[string]interface{} {
		return d["tabs"].([]interface{})[0].(map[string]interface{})
	}
	for name, tc := range map[string]struct {
		mutate     func(s, d map[string]interface{})
		dash, what string
	}{
		"path":          {func(s, _ map[string]interface{}) { s["path"] = "/x" }, "d1", `"path"`},
		"path /x both":  {func(s, d map[string]interface{}) { s["path"], d["path"] = "/x", "/x" }, "d1", `"path"`},
		"swapped paths": {func(s, d map[string]interface{}) { s["path"], d["path"] = d["path"], s["path"] }, "d1", `"path"`},
		"name":          {func(_, d map[string]interface{}) { d["name"] = "Other" }, "d2", `"name"`},
		"description":   {func(s, _ map[string]interface{}) { s["description"] = "new" }, "d1", `"description"`},
		"icon":          {func(_, d map[string]interface{}) { d["icon"] = "mdi:home" }, "d2", `"icon"`},
		"field removed": {func(s, _ map[string]interface{}) { delete(s, "path") }, "d1", `"path"`},
		"tab name":      {func(s, _ map[string]interface{}) { tab0(s)["name"] = "Renamed" }, "d1", `of the tab`},
		"tab root field": {func(_, d map[string]interface{}) {
			tab0(d)["root"].(map[string]interface{})["columns"] = 12
		}, "d2", `"root.columns"`},
		"tab removed": {func(s, _ map[string]interface{}) { s["tabs"] = []interface{}{} }, "d1", "the tabs"},
		"tab added": {func(s, _ map[string]interface{}) {
			extra := clone(t, tab0(s))
			extra["id"] = "t-extra"
			s["tabs"] = append(s["tabs"].([]interface{}), extra)
		}, "d1", "the tabs"},
		"tab moved across": {func(s, d map[string]interface{}) {
			s["tabs"] = append(s["tabs"].([]interface{}), tab0(d))
			d["tabs"] = []interface{}{}
		}, "d1", "the tabs"},
	} {
		s, d := clone(t, src), clone(t, dst)
		tc.mutate(s, d)
		code, resp := c.do("POST", "/api/dashboards/transfer/undo", undoBody(s, d, srcRev, dstRev))
		msg := fmt.Sprint(resp["error"])
		if code != 400 || resp["dashboardId"] != tc.dash || !strings.Contains(msg, tc.what) || !strings.Contains(msg, "Nothing was changed") {
			t.Errorf("%s: %d %v, want 400 naming %s on %s", name, code, resp, tc.what, tc.dash)
		}
		if storedRaw(db) != before {
			t.Fatalf("%s: refused undo changed the document", name)
		}
	}
	// Dashboard paths stay unique.
	paths := map[string]bool{}
	for _, d := range storedDashboards(storedDoc(t, db)) {
		p := d["path"].(string)
		if paths[p] {
			t.Fatalf("two dashboards at %s", p)
		}
		paths[p] = true
	}
}

// The partner's stored address is kept only for the very tile that moved back:
// not on a new tile, not changed, and not while the tile also stays behind.
func TestUndoTransfer_StoredAddressNotPlanted(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addD2(t, db)
	doc := storedDoc(t, db)
	findNode(storedDashboards(doc)["d1"], "e1")[0]["url"] = "rdp://old-host"
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	src, dst := v3Body(t, c, "d1"), v3Body(t, c, "d2")
	tabID := dst["tabs"].([]interface{})[0].(map[string]interface{})["id"]
	code, resp := c.do("POST", "/api/dashboards/transfer", transferBody(map[string]interface{}{
		"mode": "move", "target": map[string]interface{}{"tabId": tabID}}))
	if code != 200 {
		t.Fatalf("move: %d %v", code, resp)
	}
	srcRev, dstRev := resp["sourceRevision"], resp["targetRevision"]
	movedDst := v3Body(t, c, "d2") // d2 as it is now, still holding e1
	before := storedRaw(db)
	for name, tc := range map[string]struct {
		mutate func(s, d map[string]interface{}) (map[string]interface{}, map[string]interface{})
		want   string
	}{
		"address on a new tile": {func(s, d map[string]interface{}) (map[string]interface{}, map[string]interface{}) {
			rootOf(s)["children"] = append(rootOf(s)["children"].([]interface{}),
				merge(tileJSON("tile-planted", 0, 20), map[string]interface{}{"url": "rdp://old-host"}))
			return s, d
		}, "tile-planted"},
		"address changed": {func(s, d map[string]interface{}) (map[string]interface{}, map[string]interface{}) {
			findNode(s, "e1")[0]["url"] = "rdp://old-hosx"
			return s, d
		}, "e1"},
		"tile also left behind": {func(s, _ map[string]interface{}) (map[string]interface{}, map[string]interface{}) {
			return s, clone(t, movedDst)
		}, "e1"},
	} {
		s, d := tc.mutate(clone(t, src), clone(t, dst))
		code, resp := c.do("POST", "/api/dashboards/transfer/undo", undoBody(s, d, srcRev, dstRev))
		if code != 400 || !strings.Contains(fmt.Sprint(resp["error"]), tc.want) {
			t.Errorf("%s: %d %v, want 400 naming %s", name, code, resp, tc.want)
		}
		if storedRaw(db) != before {
			t.Fatalf("%s: refused undo changed the document", name)
		}
	}
	// The duplicate-id refusal names both dashboards.
	_, resp = c.do("POST", "/api/dashboards/transfer/undo", undoBody(src, movedDst, srcRev, dstRev))
	if msg := fmt.Sprint(resp["error"]); !strings.Contains(msg, `"First"`) || !strings.Contains(msg, `"Second"`) {
		t.Errorf("duplicate id refusal does not name both dashboards: %v", resp)
	}
}

// atEnd applies to a tab only: into a folder the items are appended, unplaced.
func TestTransfer_AtEndIgnoredForFolder(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addD2(t, db)
	d2 := storedDashboards(storedDoc(t, db))["d2"]
	tab := d2["tabs"].([]any)[0].(configdoc.Obj)
	var folderID string
	for _, k := range tab["root"].(configdoc.Obj)["children"].([]any) {
		if n := k.(configdoc.Obj); n["kind"] == "folder" {
			folderID = n["id"].(string)
			break
		}
	}
	if folderID == "" {
		t.Fatal("d2 has no folder on its first tab")
	}
	code, resp := c.do("POST", "/api/dashboards/transfer", transferBody(map[string]interface{}{
		"mode": "move", "target": map[string]interface{}{"tabId": tab["id"], "folderId": folderID, "atEnd": true}}))
	if code != 200 {
		t.Fatalf("move: %d %v", code, resp)
	}
	folder := findNode(storedDashboards(storedDoc(t, db))["d2"], folderID)[0]
	kids := folder["content"].(configdoc.Obj)["children"].([]any)
	last := kids[len(kids)-1].(configdoc.Obj)
	if last["id"] != "e1" || last["placement"] != nil {
		t.Fatalf("e1 not appended unplaced into the folder: %v", last)
	}
}

// undoRoundTrip moves the nodes in body (a transfer body), then undoes the move
// with the pre-move copies, and checks both dashboards are as before.
func undoRoundTrip(t *testing.T, c *apiClient, db *sql.DB, body map[string]interface{}) {
	t.Helper()
	before := storedDashboards(storedDoc(t, db))
	src, dst := v3Body(t, c, "d1"), v3Body(t, c, "d2")
	code, resp := c.do("POST", "/api/dashboards/transfer", body)
	if code != 200 {
		t.Fatalf("move: %d %v", code, resp)
	}
	moved := storedDashboards(storedDoc(t, db))
	if withoutRevision(t, moved["d2"]) == withoutRevision(t, before["d2"]) {
		t.Fatal("the move changed nothing in d2")
	}
	code, resp = c.do("POST", "/api/dashboards/transfer/undo", undoBody(src, dst, resp["sourceRevision"], resp["targetRevision"]))
	if code != 200 {
		t.Fatalf("undo: %d %v", code, resp)
	}
	after := storedDashboards(storedDoc(t, db))
	for _, id := range []string{"d1", "d2"} {
		if withoutRevision(t, after[id]) != withoutRevision(t, before[id]) {
			t.Errorf("%s not restored:\n got %s\nwant %s", id, withoutRevision(t, after[id]), withoutRevision(t, before[id]))
		}
	}
}

func undoFixture(t *testing.T) (*apiClient, *sql.DB) {
	t.Helper()
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addD2(t, db)
	return c, db
}

func firstTabFolder(t *testing.T, d configdoc.Obj) string {
	t.Helper()
	for _, k := range d["tabs"].([]any)[0].(configdoc.Obj)["root"].(configdoc.Obj)["children"].([]any) {
		if n := k.(configdoc.Obj); n["kind"] == "folder" {
			return n["id"].(string)
		}
	}
	t.Fatalf("dashboard %v has no folder on its first tab", d["id"])
	return ""
}

// Undoing a folder's move brings the folder back with its contents, keeping
// the stored address of a tile inside it.
func TestUndoTransfer_FolderMoveKeepsInnerStoredAddress(t *testing.T) {
	c, db := undoFixture(t)
	doc := storedDoc(t, db)
	findNode(storedDashboards(doc)["d1"], "e1")[0]["url"] = "rdp://old-host"
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	folder := firstTabFolder(t, storedDashboards(doc)["d1"])
	tabID := storedDashboards(doc)["d2"]["tabs"].([]any)[0].(configdoc.Obj)["id"]
	undoRoundTrip(t, c, db, transferBody(map[string]interface{}{
		"mode": "move", "nodeIds": []string{folder}, "target": map[string]interface{}{"tabId": tabID}}))
	if got := findNode(storedDashboards(storedDoc(t, db))["d1"], "e1"); len(got) != 1 || got[0]["url"] != "rdp://old-host" {
		t.Fatalf("inner tile not restored with its address: %v", got)
	}
}

// Undoing a move into a folder on the other dashboard puts the folder back as
// it was (its contents and its grown size).
func TestUndoTransfer_MoveIntoFolder(t *testing.T) {
	c, db := undoFixture(t)
	d2 := storedDashboards(storedDoc(t, db))["d2"]
	tabID := d2["tabs"].([]any)[0].(configdoc.Obj)["id"]
	undoRoundTrip(t, c, db, transferBody(map[string]interface{}{
		"mode": "move", "target": map[string]interface{}{"tabId": tabID, "folderId": firstTabFolder(t, d2)}}))
}

// Undoing a move onto the other dashboard's second tab.
func TestUndoTransfer_MoveToAnotherTab(t *testing.T) {
	c, db := undoFixture(t)
	d2 := v3Body(t, c, "d2")
	second := clone(t, d2["tabs"].([]interface{})[0].(map[string]interface{}))
	second["id"], second["name"] = "t2-second", "Second tab"
	second["root"].(map[string]interface{})["children"] = []interface{}{tileJSON("tile-there", 0, 0)}
	d2["tabs"] = append(d2["tabs"].([]interface{}), second)
	if code, r := v3Put(c, "d2", d2, 1); code != 200 {
		t.Fatalf("add tab: %d %v", code, r)
	}
	undoRoundTrip(t, c, db, transferBody(map[string]interface{}{
		"mode": "move", "targetRevision": 2, "target": map[string]interface{}{"tabId": "t2-second"}}))
	if len(findNode(storedDashboards(storedDoc(t, db))["d2"], "e1")) != 0 {
		t.Fatal("e1 still on d2")
	}
}

// A root field absent from the stored tab is not the same as one set to null.
func TestUndoTransfer_RootNullIsAChange(t *testing.T) {
	c, db, src, dst, srcRev, dstRev := moveSetup(t)
	before := storedRaw(db)
	root := src["tabs"].([]interface{})[0].(map[string]interface{})["root"].(map[string]interface{})
	if _, has := root["extra"]; has {
		t.Fatal("fixture root already has the key")
	}
	root["extra"] = nil
	code, resp := c.do("POST", "/api/dashboards/transfer/undo", undoBody(src, dst, srcRev, dstRev))
	if code != 400 || !strings.Contains(fmt.Sprint(resp["error"]), `"root.extra"`) {
		t.Fatalf("null root field: %d %v, want 400 naming root.extra", code, resp)
	}
	if storedRaw(db) != before {
		t.Fatal("refused undo changed the document")
	}
}
