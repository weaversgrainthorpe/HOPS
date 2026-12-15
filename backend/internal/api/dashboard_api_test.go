package api

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

type apiClient struct {
	t           *testing.T
	h           http.Handler
	token, csrf string
	lease       string // sent as the X-HOPS-Edit-Lease header when set
	ua          string // sent as the User-Agent when set
}

// headers adds the client's lease token and User-Agent (when set).
func (c *apiClient) headers(req *http.Request) {
	if c.lease != "" {
		req.Header.Set(editLeaseHeader, c.lease)
	}
	if c.ua != "" {
		req.Header.Set("User-Agent", c.ua)
	}
}

func newClient(t *testing.T, h http.Handler) *apiClient {
	tok, csrf := loginTestUserWithCSRF(t, h)
	return &apiClient{t: t, h: h, token: tok, csrf: csrf}
}

func (c *apiClient) do(method, path string, body interface{}) (int, map[string]interface{}) {
	c.t.Helper()
	var rdr *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	} else {
		rdr = bytes.NewReader(nil)
	}
	req := authedRequest(method, path, rdr, c.token, c.csrf)
	req.Header.Set("Content-Type", "application/json")
	c.headers(req)
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, req)
	var out map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

// rawReq is a signed-in request with body sent as it is (contentType when given).
func (c *apiClient) rawReq(method, path string, body []byte, contentType string) *httptest.ResponseRecorder {
	c.t.Helper()
	req := authedRequest(method, path, bytes.NewReader(body), c.token, c.csrf)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, req)
	return w
}

func legacyDash(name string) map[string]interface{} {
	return map[string]interface{}{
		"id": "d1", "name": name, "path": "/d1", "order": 0,
		"tabs": []interface{}{map[string]interface{}{
			"id": "t1", "name": "Tab", "order": 0,
			"groups": []interface{}{map[string]interface{}{
				"id": "g1", "name": "Group", "order": 0,
				"entries": []interface{}{map[string]interface{}{
					"id": "e1", "name": "Example", "url": "https://example.com", "order": 0,
				}},
			}},
		}},
	}
}

// seed makes dashboard d1 (legacyDash "First", revision 2) the only one of a freshly started test HOPS (its own
// dashboards deleted first: deleteFreshDashboards), converted as an upgrade converts a released document (seedTables).
func seed(t *testing.T, db *sql.DB) {
	t.Helper()
	deleteFreshDashboards(t, db, "seed")
	seedTables(t, db, configdoc.Obj{"dashboards": []any{legacyDash("First")}})
}

// deleteFreshDashboards deletes the dashboards a fresh start made (the Sample 3.2 and Admin tools 3.2,
// newTestStoreDB), as the admin deletes them on Settings › Dashboards, so that what helper seeds next is all there
// is. db must hold those dashboards and nothing else: anything else is a test that seeded twice.
func deleteFreshDashboards(t *testing.T, db *sql.DB, helper string) {
	t.Helper()
	index, _, err := store.ReadAll(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	var list []store.IDRevision
	for _, e := range index {
		if !freshDashboard(db, e.ID) {
			t.Fatalf("%s is for a HOPS with only the dashboards a fresh start makes; it also has %q", helper, e.Name)
		}
		list = append(list, store.IDRevision{ID: e.ID, Revision: e.Revision})
	}
	if len(list) == 0 {
		t.Fatalf("%s: this HOPS has none of the dashboards a fresh start makes; it didn't start as one (newTestStoreDB)", helper)
	}
	if err := store.DeleteDashboards(t.Context(), db, list); err != nil {
		t.Fatal(err)
	}
}

// addD2 puts dashboard d2 (legacyDashWithID "Second", revision 2) into the tables, after the others.
func addD2(t *testing.T, db *sql.DB) {
	t.Helper()
	seedTables(t, db, configdoc.Obj{"dashboards": []any{legacyDashWithID("d2", "Second")}})
}

// seedTwo makes two dashboards the only ones of a freshly started test HOPS (deleteFreshDashboards), d1 at /first (order 1) and d2 at
// /second (order 0), then the Showcase (addShowcase): d2 is first in display order.
func seedTwo(t *testing.T, db *sql.DB) {
	t.Helper()
	deleteFreshDashboards(t, db, "seedTwo")
	a, b := legacyDash("First"), legacyDash("Second")
	a["path"], a["order"] = "/first", 1
	b["id"], b["path"], b["order"] = "d2", "/second", 0
	tab := b["tabs"].([]interface{})[0].(map[string]interface{})
	tab["id"] = "t2"
	group := tab["groups"].([]interface{})[0].(map[string]interface{})
	group["id"] = "g2"
	group["entries"].([]interface{})[0].(map[string]interface{})["id"] = "e2"
	seedTables(t, db, configdoc.Obj{"dashboards": []any{a, b}})
	addShowcase(t, db)
}

// addDash puts one more dashboard (id, name; legacyDashWithID) into the tables, after the others.
func addDash(t *testing.T, db *sql.DB, id, name string) {
	t.Helper()
	seedTables(t, db, configdoc.Obj{"dashboards": []any{legacyDashWithID(id, name)}})
}

// addShowcase puts the Showcase dashboard s1 (a grid tab with a Large tile at its root and a folder holding a
// sub-folder) into the tables, after the others, as a released 3.1 document holds it.
func addShowcase(t *testing.T, db *sql.DB) {
	t.Helper()
	var s1 configdoc.Obj
	if err := json.Unmarshal([]byte(showcaseJSON), &s1); err != nil {
		t.Fatal(err)
	}
	seedTables(t, db, configdoc.Obj{"schemaVersion": configdoc.SchemaVersion, configdoc.LayoutVersionKey: configdoc.LayoutVersion,
		"dashboards": []any{s1}})
}

// showcaseJSON is the Showcase dashboard s1 in the released 3.1 form.
const showcaseJSON = `{
		"id": "s1", "name": "Showcase", "path": "/showcase", "revision": 3,
		"settings": {"statusChecksEnabled": null, "statusCheckIntervalMinutes": null, "statusCheckTimeoutSeconds": null,
			"editIdleTimeoutMinutes": null, "animatedFolderBackgrounds": null},
		"tabs": [{"id": "s1-t1", "name": "Grid",
			"root": {"columns": 48, "children": [
				{"id": "s1-e1", "kind": "tile", "name": "Big", "url": "http://big", "size": "large", "placement": {"x": 6, "y": 10, "w": 8, "h": 8, "z": 2}},
				{"id": "s1-f1", "kind": "folder", "name": "Outer", "display": "expanded", "shape": "rounded", "showTitle": true,
				 "size": "medium", "contentSize": "medium",
				 "placement": {"x": 20, "y": 0, "w": 16, "h": 12},
				 "content": {"children": [
					{"id": "s1-f2", "kind": "folder", "name": "Inner", "size": "medium", "contentSize": "small",
					 "content": {"children": []}}]}}]}}]}`

func getView(t *testing.T, c *apiClient) map[string]interface{} {
	t.Helper()
	code, v := c.do("GET", "/api/config", nil)
	if code != 200 {
		t.Fatalf("GET config: %d %v", code, v)
	}
	return v
}

// Upgrade refused or failed (the old start's failure kinds are gone: only the upgrade's outcome is left): every
// dashboard read and write, and a reset, answers 503 in the upgrade's own words, and nothing is changed (a refused
// start never deletes the dashboards it refused to change, b13b item 10). The rest of the start-up page is
// TestTablesUpgradeFailureIsTheStartPage.
func TestGetConfig_MigrationFailed503(t *testing.T) {
	plain := "The upgrade stopped and changed nothing"
	router, db := setupTestRouterWithUpgrade(t, UpgradeOutcome{Failed: true, Plain: plain})
	before := tablesDump(t, db)
	c := newClient(t, router)
	for _, tc := range []struct{ m, p string }{
		{"GET", "/api/config"}, {"POST", "/api/dashboards"}, {"PUT", "/api/dashboards/order"},
		{"GET", "/api/dashboards/d1/settings"}, {"PUT", "/api/dashboards/d1"},
		{"POST", "/api/config/reset"}, {"POST", "/api/dashboards/transfer"},
	} {
		code, resp := c.do(tc.m, tc.p, map[string]interface{}{"dashboards": []interface{}{}})
		if code != 503 || resp["error"] != "migration_failed" || resp["detail"] != nil || resp["kind"] != UpgradeFailedKind ||
			resp["backupHint"] != plain+"." {
			t.Fatalf("%s %s: %d %v", tc.m, tc.p, code, resp)
		}
	}
	assertNothingChanged(t, db, before, "requests while the upgrade has failed")
}

func TestPutDashboard_BumpsRevision(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	d := v3Body(t, c, "d1")
	rev := d["revision"].(float64)
	d["name"] = "Renamed"
	code, resp := v3Put(c, "d1", d, rev)
	if code != 200 || resp["revision"] != rev+1 {
		t.Fatalf("%d %v", code, resp)
	}
	got := getView(t, c)["dashboards"].([]interface{})[0].(map[string]interface{})
	if got["name"] != "Renamed" || got["revision"] != rev+1 {
		t.Fatalf("not saved: %v", got)
	}
	nope := v3Body(t, c, "d1")
	nope["id"] = "nope"
	code, resp = v3Put(c, "nope", nope, 1)
	if code != 404 {
		t.Fatalf("unknown dashboard: %d %v", code, resp)
	}
}

func TestPutDashboard_StaleRevisionConflicts(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	first := v3Body(t, c, "d1")
	first["name"] = "First save"
	if code, r := v3Put(c, "d1", first, first["revision"]); code != 200 {
		t.Fatalf("%d %v", code, r)
	}
	second := v3Body(t, c, "d1")
	second["name"] = "Second save"
	code, resp := v3Put(c, "d1", second, first["revision"])
	if code != 409 || resp["error"] != "conflict" || resp["dashboardId"] != "d1" || resp["currentRevision"] != second["revision"] {
		t.Fatalf("%d %v", code, resp)
	}
	// An absent or non-numeric revision is a malformed request (a page bug, never a user's doing), not a conflict:
	// 400 developer_refusal, and nothing changes (controller's ruling N1, 2026-12-15, Task 3.12 b5f part 4).
	before := tablesDump(t, db)
	for _, rev := range []any{nil, "2"} {
		if code, resp = v3Put(c, "d1", second, rev); code != 400 || resp["code"] != devRefusalCode {
			t.Fatalf("revision %v: want 400 %s, got %d %v", rev, devRefusalCode, code, resp)
		}
		assertNothingChanged(t, db, before, fmt.Sprintf("a save with revision %v", rev))
	}
	got := wireOf(t, c.h, c.token, "d1")
	if got["name"] != "First save" || got["revision"] != second["revision"] {
		t.Fatalf("stored dashboard changed by conflicting save: %v", got)
	}
}

func TestDashboardSettings_RoundTripAndValidation(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	rev := float64(currentRev(t, c, "d1"))

	code, resp := c.do("GET", "/api/dashboards/d1/settings", nil)
	ov := resp["overrides"].(map[string]interface{})
	eff := resp["effective"].(map[string]interface{})
	if code != 200 || len(ov) != 5 || len(eff) != 5 || resp["revision"] != rev {
		t.Fatalf("%d %v", code, resp)
	}
	if _, has := eff["defaultLayout"]; has { // free layout and its setting are gone
		t.Fatalf("effective still serves defaultLayout: %v", eff)
	}
	if _, ok := eff["statusCheckIntervalMinutes"].(float64); !ok {
		t.Fatalf("effective not camelCase numbers: %v", eff)
	}

	code, resp = putSettings(t, c, "d1", map[string]interface{}{"statusCheckIntervalMinutes": 9}, rev)
	if code != 200 || resp["revision"] != rev+1 {
		t.Fatalf("valid save: %d %v", code, resp)
	}
	_, resp = c.do("GET", "/api/dashboards/d1/settings", nil)
	if resp["effective"].(map[string]interface{})["statusCheckIntervalMinutes"] != float64(9) {
		t.Fatalf("effective: %v", resp)
	}

	before := tablesDump(t, db)
	code, resp = putSettings(t, c, "d1", map[string]interface{}{"statusCheckIntervalMinutes": 0}, rev+1)
	if code != 400 || resp["error"] == nil {
		t.Fatalf("interval 0: %d %v", code, resp)
	}
	code, resp = putSettings(t, c, "d1", map[string]interface{}{"statusCheckIntervalMinutes": 5}, rev)
	if code != 409 || resp["currentRevision"] != rev+1 {
		t.Fatalf("stale: %d %v", code, resp)
	}
	assertNothingChanged(t, db, before, "rejected saves")
}

func TestDashboardSettings_MergeAndNullReset(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	rev := currentRev(t, c, "d1")
	if code, resp := putSettings(t, c, "d1", map[string]interface{}{"statusCheckIntervalMinutes": 7, "statusCheckTimeoutSeconds": 3}, rev); code != 200 {
		t.Fatalf("%d %v", code, resp)
	}
	code, resp := putSettings(t, c, "d1", map[string]interface{}{"statusCheckIntervalMinutes": 8}, rev+1)
	if code != 200 {
		t.Fatalf("%d %v", code, resp)
	}
	_, resp = c.do("GET", "/api/dashboards/d1/settings", nil)
	ov := resp["overrides"].(map[string]interface{})
	if ov["statusCheckIntervalMinutes"] != float64(8) || ov["statusCheckTimeoutSeconds"] != float64(3) {
		t.Fatalf("partial body reset others: %v", ov)
	}
	if code, resp := putSettings(t, c, "d1", map[string]interface{}{"statusCheckTimeoutSeconds": nil}, rev+2); code != 200 {
		t.Fatalf("%d %v", code, resp)
	}
	_, resp = c.do("GET", "/api/dashboards/d1/settings", nil)
	ov = resp["overrides"].(map[string]interface{})
	if ov["statusCheckTimeoutSeconds"] != nil || ov["statusCheckIntervalMinutes"] != float64(8) {
		t.Fatalf("null reset: %v", ov)
	}
}

// Final review Minor 7: the save bounds dashboard and tab names exactly as
// create/promote do (runes, not bytes), with a visible 400 and nothing stored.
func TestPutDashboard_BoundsDashboardAndTabNames(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	long := strings.Repeat("é", MaxDashboardNameRunes+1)
	ok := strings.Repeat("é", MaxDashboardNameRunes)
	before := tablesDump(t, db)

	d := v3Body(t, c, "d1")
	d["name"] = long
	if code, resp := v3Put(c, "d1", d, d["revision"]); code != 400 || fmt.Sprint(resp["error"]) != `Dashboard "`+strings.Repeat("é", 57)+"…"+`": its name is longer than 200 characters, the most HOPS allows; shorten it to 200 characters or fewer (in edit mode on that dashboard, click Dashboard in the bar at the bottom), then try again.` {
		t.Fatalf("long dashboard name: %d %v", code, resp)
	}
	d = v3Body(t, c, "d1")
	d["tabs"].([]interface{})[0].(map[string]interface{})["name"] = long
	if code, resp := v3Put(c, "d1", d, d["revision"]); code != 400 || fmt.Sprint(resp["error"]) != `Dashboard "First", tab "`+strings.Repeat("é", 57)+"…"+`": its name is longer than 200 characters, the most HOPS allows; shorten it to 200 characters or fewer (in edit mode on that dashboard, click the pencil next to the tab's name), then try again.` {
		t.Fatalf("long tab name: %d %v", code, resp)
	}
	assertNothingChanged(t, db, before, "a refused write")

	d = v3Body(t, c, "d1")
	d["name"] = ok
	d["tabs"].([]interface{})[0].(map[string]interface{})["name"] = ok
	if code, resp := v3Put(c, "d1", d, d["revision"]); code != 200 {
		t.Fatalf("names at the limit: %d %v", code, resp)
	}
}

// A body that is not a whole dashboard is refused with the reason, and the stored dashboard is untouched: a save
// with no tabs, or "tabs": null, would replace its content with nothing (released 3.1 refused both). On the tables
// both are refused as a setting left out, saying nothing was saved and what to do; a "partial" mark is a setting
// HOPS doesn't know. The same holds for Save as new. An empty list of tabs is a whole (empty) dashboard, as in 3.1.
func TestPutDashboard_RefusesLessThanAWholeDashboard(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	before := tablesDump(t, db)

	leftOut := `Not saved: this page left out a setting HOPS needs ("tabs") on the dashboard; reload the page, then make your change again.`
	noTabs := v3Body(t, c, "d1")
	delete(noTabs, "tabs")
	nullTabs := v3Body(t, c, "d1")
	nullTabs["tabs"] = nil
	marked := v3Body(t, c, "d1")
	marked["partial"] = true
	for _, x := range []struct {
		name string
		body map[string]any
		want string
	}{
		{"no tabs", noTabs, leftOut},
		{"null tabs", nullTabs, leftOut},
		{"partial", marked, `Not saved: this page sent a setting HOPS doesn't know ("partial") on the dashboard; reload the page, then make your change again.`},
	} {
		code, resp := v3Put(c, "d1", x.body, x.body["revision"])
		if code != 400 || resp["error"] != x.want {
			t.Errorf("%s: got %d %v, want 400 %q", x.name, code, resp, x.want)
		}
		code, resp = c.do("POST", "/api/dashboards", saveAsNewBody(x.body))
		if code != 400 || resp["error"] != x.want {
			t.Errorf("%s, save as new: got %d %v, want 400 %q", x.name, code, resp, x.want)
		}
		assertNothingChanged(t, db, before, x.name)
	}

	// An empty dashboard is a whole dashboard.
	empty := v3Body(t, c, "d1")
	empty["tabs"] = []any{}
	if code, resp := v3Put(c, "d1", empty, empty["revision"]); code != 200 {
		t.Fatalf("tabs: [] refused: %d %v", code, resp)
	}
	if tabs := wireOf(t, c.h, c.token, "d1")["tabs"].([]any); len(tabs) != 0 {
		t.Fatalf("tabs: [] saved %d tabs", len(tabs))
	}
}
