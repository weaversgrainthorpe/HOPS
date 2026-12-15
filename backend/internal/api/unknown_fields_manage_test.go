package api

import (
	"database/sql"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// storeStray gives d1 a stray dashboard field and a stray field on its first
// tile (what an older import leaves behind).
func storeStray(t *testing.T, db *sql.DB) {
	t.Helper()
	doc := storedDocOldForB5e(t, db)
	d := storedDashboards(doc)["d1"]
	d["foo"] = "kept"
	configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if n["kind"] == "tile" {
			n["mystery"] = 1
			return false
		}
		return true
	})
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
}

func TestGetUnknownFields_ListsWhere(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	storeStray(t, db)
	code, resp := c.do("GET", "/api/dashboards/d1/unknown-fields", nil)
	fs, _ := resp["fields"].([]interface{})
	if code != 200 || len(fs) != 2 {
		t.Fatalf("got %d %v", code, resp)
	}
	var all []string
	for _, f := range fs {
		all = append(all, f.(map[string]interface{})["where"].(string))
	}
	j := strings.Join(all, "|")
	if !strings.Contains(j, "foo") || !strings.Contains(j, "mystery") || !strings.Contains(j, "tile ") {
		t.Errorf("where = %v", all)
	}
}

func TestGetUnknownFields_NoneIsEmptyList(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	code, resp := c.do("GET", "/api/dashboards/d1/unknown-fields", nil)
	fs, ok := resp["fields"].([]interface{})
	if code != 200 || !ok || len(fs) != 0 {
		t.Fatalf("got %d %v", code, resp)
	}
}

func TestGetUnknownFields_MissingDashboard404(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	if code, _ := c.do("GET", "/api/dashboards/nope/unknown-fields", nil); code != 404 {
		t.Errorf("got %d", code)
	}
	if code, _ := c.do("POST", "/api/dashboards/nope/unknown-fields/remove", map[string]interface{}{"revision": 1}); code != 404 {
		t.Errorf("remove got %d", code)
	}
}

func TestRemoveUnknown_BumpsRevisionOnceAndBacksUp(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	storeStray(t, db)
	d := v3BodyOldForB5e(t, c, "d1")
	rev := d["revision"].(float64)
	code, resp := c.do("POST", "/api/dashboards/d1/unknown-fields/remove", map[string]interface{}{"revision": rev})
	if code != 200 || resp["revision"] != rev+1 || resp["removed"] != float64(2) {
		t.Fatalf("got %d %v", code, resp)
	}
	got := storedDashboards(storedDocOldForB5e(t, db))["d1"]
	if got["revision"] != int(rev)+1 && got["revision"] != rev+1 {
		t.Errorf("stored revision %v", got["revision"])
	}
	if fs := configdoc.UnknownFields(got); len(fs) != 0 {
		t.Errorf("left %v", fs)
	}
	if _, ok := got["foo"]; ok {
		t.Error("foo still stored")
	}
	_, resp = c.do("GET", "/api/dashboards/d1/unknown-fields", nil)
	if fs, _ := resp["fields"].([]interface{}); len(fs) != 0 {
		t.Errorf("GET after remove: %v", resp)
	}
}

func TestRemoveUnknown_StaleRevision409(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	storeStray(t, db)
	before := storedRawOldForB5e(db)
	code, _ := c.do("POST", "/api/dashboards/d1/unknown-fields/remove", map[string]interface{}{"revision": 99})
	if code != 409 {
		t.Errorf("got %d", code)
	}
	if storedRawOldForB5e(db) != before {
		t.Error("stale remove changed the stored document")
	}
}

func TestRemoveUnknown_FailureLeavesStored(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	storeStray(t, db)
	// Make the dashboard fail verification after removal: an item of a kind
	// the verifier refuses.
	doc := storedDocOldForB5e(t, db)
	d := storedDashboards(doc)["d1"]
	root := d["tabs"].([]any)[0].(map[string]any)["root"].(map[string]any)
	root["children"] = append(root["children"].([]any), map[string]any{"id": "bad1", "kind": "bogus"})
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	rev := storedDashboards(storedDocOldForB5e(t, db))["d1"]["revision"]
	before := storedRawOldForB5e(db)
	code, resp := c.do("POST", "/api/dashboards/d1/unknown-fields/remove", map[string]interface{}{"revision": rev})
	if code != 400 || resp["error"] == nil || resp["error"] == "" {
		t.Fatalf("got %d %v", code, resp)
	}
	if storedRawOldForB5e(db) != before {
		t.Error("a failed removal changed the stored document")
	}
}

func TestRemoveUnknown_NothingToRemoveIsRefused(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	rev := v3BodyOldForB5e(t, c, "d1")["revision"]
	before := storedRawOldForB5e(db)
	code, resp := c.do("POST", "/api/dashboards/d1/unknown-fields/remove", map[string]interface{}{"revision": rev})
	if code != 200 || resp["removed"] != float64(0) {
		t.Fatalf("got %d %v", code, resp)
	}
	if storedRawOldForB5e(db) != before {
		t.Error("removing nothing wrote a revision")
	}
}

func TestUnknownFieldsRoutes_RequireAuth(t *testing.T) {
	router, _ := setupOldHarnessForB5e(t)
	for _, tc := range [][2]string{{"GET", "/api/dashboards/d1/unknown-fields"}, {"POST", "/api/dashboards/d1/unknown-fields/remove"}} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(tc[0], tc[1], strings.NewReader("{}")))
		if w.Code != 401 && w.Code != 403 {
			t.Errorf("%s %s unauthenticated: %d", tc[0], tc[1], w.Code)
		}
	}
}
