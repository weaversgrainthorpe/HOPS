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

func TestGetConfig_ReturnsV3Dashboards(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	v := getView(t, c)
	if v["schemaVersion"] != float64(3) {
		t.Fatalf("schemaVersion = %v", v["schemaVersion"])
	}
	d := v["dashboards"].([]interface{})[0].(map[string]interface{})
	if d["revision"] != float64(1) {
		t.Fatalf("revision missing: %v", d)
	}
	kids := rootOf(d)["children"].([]interface{})
	if len(kids) != 1 {
		t.Fatalf("root children: %v", kids)
	}
	f := kids[0].(map[string]interface{})
	tiles := f["content"].(map[string]interface{})["children"].([]interface{})
	if f["kind"] != "folder" || f["id"] != "g1" || len(tiles) != 1 || tiles[0].(map[string]interface{})["id"] != "e1" {
		t.Fatalf("folder/tile missing: %v", f)
	}
}

func TestGetConfig_MigrationFailed503(t *testing.T) {
	router, _ := setupOldHarnessForB5eWithMigration(t, &configdoc.MigrationResult{Failed: true})
	c := newClient(t, router)
	for _, tc := range []struct{ m, p string }{
		{"GET", "/api/config"}, {"POST", "/api/dashboards"}, {"PUT", "/api/dashboards/order"},
		{"GET", "/api/dashboards/d1/settings"}, {"PUT", "/api/dashboards/d1"},
		{"POST", "/api/config/reset"}, // a refused start never deletes the dashboards it refused to change (b13b item 10)
	} {
		code, resp := c.do(tc.m, tc.p, map[string]interface{}{"dashboards": []interface{}{}})
		if code != 503 || resp["error"] != "migration_failed" || resp["detail"] != nil ||
			resp["backupHint"] != migrationBackupHint {
			t.Fatalf("%s %s: %d %v", tc.m, tc.p, code, resp)
		}
	}
}

// Each kind of failure gets its own advice; a corrupt config never claims a
// pre-v3 copy exists or points back to 2.2.1.
func TestMigrationHint_Kinds(t *testing.T) {
	corrupt := migrationHint(configdoc.MigrationFailCorrupt)
	if !strings.Contains(corrupt, "Settings › Backups") || strings.Contains(corrupt, "pre-v3") || strings.Contains(corrupt, "2.2.1") {
		t.Errorf("corrupt hint = %q", corrupt)
	}
	if migrationHint(configdoc.MigrationFailConvert) != migrationBackupHint {
		t.Error("convert should keep the pre-v3 backup hint")
	}
	router, _ := setupOldHarnessForB5eWithMigration(t, &configdoc.MigrationResult{Failed: true, Kind: configdoc.MigrationFailCorrupt})
	code, resp := newClient(t, router).do("GET", "/api/config", nil)
	if code != 503 || resp["kind"] != "corrupt" || resp["backupHint"] != corrupt {
		t.Fatalf("GET /api/config: %d %v", code, resp)
	}
}

func TestPutDashboard_MigrationFailedLeavesRowUntouched(t *testing.T) {
	router, db := setupOldHarnessForB5eWithMigration(t, &configdoc.MigrationResult{Failed: true})
	var before string
	db.QueryRow("SELECT data FROM config WHERE id = 1").Scan(&before)
	c := newClient(t, router)
	code, _ := v3PutOldForB5e(c, "d1", map[string]interface{}{"id": "d1", "name": "X", "path": "/d1", "tabs": []interface{}{}}, 1)
	if code != 503 {
		t.Fatalf("want 503, got %d", code)
	}
	var after string
	db.QueryRow("SELECT data FROM config WHERE id = 1").Scan(&after)
	if before != after {
		t.Fatalf("stored row changed:\n%s\n%s", before, after)
	}
}

func TestPutDashboard_BumpsRevision(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	d := v3BodyOldForB5e(t, c, "d1")
	d["name"] = "Renamed"
	code, resp := v3PutOldForB5e(c, "d1", d, 1)
	if code != 200 || resp["revision"] != float64(2) {
		t.Fatalf("%d %v", code, resp)
	}
	got := getView(t, c)["dashboards"].([]interface{})[0].(map[string]interface{})
	if got["name"] != "Renamed" || got["revision"] != float64(2) {
		t.Fatalf("not saved: %v", got)
	}
	code, resp = v3PutOldForB5e(c, "nope", map[string]interface{}{"id": "nope"}, 1)
	if code != 404 {
		t.Fatalf("unknown dashboard: %d %v", code, resp)
	}
}

func TestPutDashboard_StaleRevisionConflicts(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	first := v3BodyOldForB5e(t, c, "d1")
	first["name"] = "First save"
	if code, r := v3PutOldForB5e(c, "d1", first, 1); code != 200 {
		t.Fatalf("%d %v", code, r)
	}
	second := v3BodyOldForB5e(t, c, "d1")
	second["name"] = "Second save"
	code, resp := v3PutOldForB5e(c, "d1", second, 1)
	if code != 409 || resp["error"] != "conflict" || resp["dashboardId"] != "d1" || resp["currentRevision"] != float64(2) {
		t.Fatalf("%d %v", code, resp)
	}
	// Absent and non-numeric revisions conflict too.
	for _, rev := range []interface{}{nil, "2"} {
		if code, resp = v3PutOldForB5e(c, "d1", second, rev); code != 409 {
			t.Fatalf("revision %v: want 409, got %d %v", rev, code, resp)
		}
	}
	got := getView(t, c)["dashboards"].([]interface{})[0].(map[string]interface{})
	if got["name"] != "First save" || got["revision"] != float64(2) {
		t.Fatalf("stored doc changed by conflicting save: %v", got)
	}
}

func TestDashboardSettings_RoundTripAndValidation(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)

	code, resp := c.do("GET", "/api/dashboards/d1/settings", nil)
	ov := resp["overrides"].(map[string]interface{})
	eff := resp["effective"].(map[string]interface{})
	if code != 200 || len(ov) != 5 || len(eff) != 5 || resp["revision"] != float64(1) {
		t.Fatalf("%d %v", code, resp)
	}
	if _, has := eff["defaultLayout"]; has { // free layout and its setting are gone
		t.Fatalf("effective still serves defaultLayout: %v", eff)
	}
	if _, ok := eff["statusCheckIntervalMinutes"].(float64); !ok {
		t.Fatalf("effective not camelCase numbers: %v", eff)
	}

	code, resp = putSettingsOldForB5e(t, c, "d1", map[string]interface{}{"statusCheckIntervalMinutes": 9}, 1)
	if code != 200 || resp["revision"] != float64(2) {
		t.Fatalf("valid save: %d %v", code, resp)
	}
	_, resp = c.do("GET", "/api/dashboards/d1/settings", nil)
	if resp["effective"].(map[string]interface{})["statusCheckIntervalMinutes"] != float64(9) {
		t.Fatalf("effective: %v", resp)
	}

	var before string
	db.QueryRow("SELECT data FROM config WHERE id = 1").Scan(&before)
	code, resp = putSettingsOldForB5e(t, c, "d1", map[string]interface{}{"statusCheckIntervalMinutes": 0}, 2)
	if code != 400 || resp["error"] == nil {
		t.Fatalf("interval 0: %d %v", code, resp)
	}
	code, resp = putSettingsOldForB5e(t, c, "d1", map[string]interface{}{"statusCheckIntervalMinutes": 5}, 1)
	if code != 409 || resp["currentRevision"] != float64(2) {
		t.Fatalf("stale: %d %v", code, resp)
	}
	var after string
	db.QueryRow("SELECT data FROM config WHERE id = 1").Scan(&after)
	if before != after {
		t.Fatal("rejected saves modified the stored row")
	}
}

func TestUnreadableStoredConfigIs500(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	db.Exec(`UPDATE config SET data = '{"dashboards":[]}' WHERE id = 1`) // v2 doc: not v3
	for _, tc := range []struct {
		m, p string
		body interface{}
	}{
		{"GET", "/api/config", nil},
		{"PUT", "/api/dashboards/d1", map[string]interface{}{"schema": 3, "dashboard": map[string]interface{}{"id": "d1"}, "revision": 1, "layoutVersion": configdoc.LayoutVersion}},
	} {
		code, resp := c.do(tc.m, tc.p, tc.body)
		if code != 500 || resp["error"] == nil {
			t.Fatalf("%s %s: %d %v", tc.m, tc.p, code, resp)
		}
	}
	var after string
	db.QueryRow("SELECT data FROM config WHERE id = 1").Scan(&after)
	if after != `{"dashboards":[]}` {
		t.Fatalf("row overwritten: %s", after)
	}
}

func TestDashboardSettings_MergeAndNullReset(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	putSettingsOldForB5e(t, c, "d1", map[string]interface{}{"statusCheckIntervalMinutes": 7, "statusCheckTimeoutSeconds": 3}, 1)
	code, resp := putSettingsOldForB5e(t, c, "d1", map[string]interface{}{"statusCheckIntervalMinutes": 8}, 2)
	if code != 200 {
		t.Fatalf("%d %v", code, resp)
	}
	_, resp = c.do("GET", "/api/dashboards/d1/settings", nil)
	ov := resp["overrides"].(map[string]interface{})
	if ov["statusCheckIntervalMinutes"] != float64(8) || ov["statusCheckTimeoutSeconds"] != float64(3) {
		t.Fatalf("partial body reset others: %v", ov)
	}
	putSettingsOldForB5e(t, c, "d1", map[string]interface{}{"statusCheckTimeoutSeconds": nil}, 3)
	_, resp = c.do("GET", "/api/dashboards/d1/settings", nil)
	ov = resp["overrides"].(map[string]interface{})
	if ov["statusCheckTimeoutSeconds"] != nil || ov["statusCheckIntervalMinutes"] != float64(8) {
		t.Fatalf("null reset: %v", ov)
	}
}

func TestStoredRevisionUnreadableIs500(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	db.Exec(`UPDATE config SET data = json_remove(data, '$.dashboards[0].revision') WHERE id = 1`)
	for _, tc := range []struct{ m, p string }{
		{"GET", "/api/config"}, {"GET", "/api/dashboards/d1/settings"}, {"PUT", "/api/dashboards/d1"},
	} {
		body := map[string]interface{}{"overrides": map[string]interface{}{}, "revision": 1, "schema": 3, "layoutVersion": configdoc.LayoutVersion,
			"dashboard": map[string]interface{}{"id": "d1", "name": "X", "path": "/d1", "tabs": []interface{}{}}}
		code, resp := c.do(tc.m, tc.p, body)
		if code != 500 || !strings.Contains(fmt.Sprint(resp["error"]), "stored revision unreadable for dashboard d1") {
			t.Fatalf("%s %s: %d %v", tc.m, tc.p, code, resp)
		}
	}
}

// Final review Minor 7: the v3 PUT bounds dashboard and tab names exactly as
// create/promote do (runes, not bytes), with a visible 400 and nothing stored.
func TestPutDashboard_BoundsDashboardAndTabNames(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	long := strings.Repeat("é", MaxDashboardNameRunes+1)
	ok := strings.Repeat("é", MaxDashboardNameRunes)

	d := v3BodyOldForB5e(t, c, "d1")
	d["name"] = long
	if code, resp := v3PutOldForB5e(c, "d1", d, 1); code != 400 || fmt.Sprint(resp["error"]) != `Dashboard "`+strings.Repeat("é", 57)+"…"+`": its name is longer than 200 characters, the most HOPS allows; shorten it to 200 characters or fewer (in edit mode on that dashboard, click Dashboard in the bar at the bottom), then try again.` {
		t.Fatalf("long dashboard name: %d %v", code, resp)
	}
	d = v3BodyOldForB5e(t, c, "d1")
	d["tabs"].([]interface{})[0].(map[string]interface{})["name"] = long
	if code, resp := v3PutOldForB5e(c, "d1", d, 1); code != 400 || fmt.Sprint(resp["error"]) != `Dashboard "First", tab "`+strings.Repeat("é", 57)+"…"+`": its name is longer than 200 characters, the most HOPS allows; shorten it to 200 characters or fewer (in edit mode on that dashboard, click the pencil next to the tab's name), then try again.` {
		t.Fatalf("long tab name: %d %v", code, resp)
	}
	got := getView(t, c)["dashboards"].([]interface{})[0].(map[string]interface{})
	if got["revision"] != float64(1) || got["name"] != "First" {
		t.Fatalf("a refused write changed the stored dashboard: %v", got)
	}

	d = v3BodyOldForB5e(t, c, "d1")
	d["name"] = ok
	d["tabs"].([]interface{})[0].(map[string]interface{})["name"] = ok
	if code, resp := v3PutOldForB5e(c, "d1", d, 1); code != 200 {
		t.Fatalf("names at the limit: %d %v", code, resp)
	}
}

// A body that is not a whole dashboard is refused with the reason, and the
// stored dashboard is untouched: an index entry saved over it would replace
// its content with nothing.
func TestPutDashboard_RefusesLessThanAWholeDashboard(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	var before string
	db.QueryRow("SELECT data FROM config WHERE id = 1").Scan(&before)

	noTabs := v3BodyOldForB5e(t, c, "d1")
	delete(noTabs, "tabs")
	nullTabs := v3BodyOldForB5e(t, c, "d1")
	nullTabs["tabs"] = nil
	marked := v3BodyOldForB5e(t, c, "d1")
	marked["partial"] = true
	for name, body := range map[string]map[string]interface{}{"no tabs": noTabs, "null tabs": nullTabs, "partial": marked} {
		logs := problemLog(t)
		code, resp := v3PutOldForB5e(c, "d1", body, 1)
		if code != 400 {
			t.Errorf("%s: got %d %v", name, code, resp)
		}
		refusedByTheCheck(t, name, fmt.Sprint(resp["error"]), logs, "not a whole dashboard")
	}
	var after string
	db.QueryRow("SELECT data FROM config WHERE id = 1").Scan(&after)
	if before != after {
		t.Error("config row changed")
	}

	// An empty dashboard is a whole dashboard.
	empty := v3BodyOldForB5e(t, c, "d1")
	empty["tabs"] = []interface{}{}
	if code, resp := v3PutOldForB5e(c, "d1", empty, 1); code != 200 {
		t.Fatalf("tabs: [] refused: %d %v", code, resp)
	}
}
