package api

import (
	"database/sql"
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
	b, err := normalizedWithoutRevision(d)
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
		"unknown field": func(_, d map[string]interface{}) { d["mystery"] = 1 },
		"name too long": func(_, d map[string]interface{}) { d["name"] = strings.Repeat("n", maxDashboardNameRunes+1) },
		"bad path":      func(s, _ map[string]interface{}) { s["path"] = `/a\b` },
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
	src["settings"] = map[string]interface{}{"statusChecksEnabled": true} // must be ignored
	src["order"] = 99                                                     // must be ignored
	code, resp = c.do("POST", "/api/dashboards/transfer/undo", undoBody(src, dst, resp["sourceRevision"], resp["targetRevision"]))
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
