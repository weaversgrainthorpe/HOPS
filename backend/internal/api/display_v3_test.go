package api

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

// displayOf returns dashboard id's read-only `display` block from a view.
func displayOf(t *testing.T, view map[string]interface{}, id string) map[string]interface{} {
	t.Helper()
	for _, d := range view["dashboards"].([]interface{}) {
		if dm := d.(map[string]interface{}); dm["id"] == id {
			disp, ok := dm["display"].(map[string]interface{})
			if !ok {
				t.Fatalf("dashboard %s has no display block: %v", id, dm["display"])
			}
			return disp
		}
	}
	t.Fatalf("dashboard %s not in view", id)
	return nil
}

// GET /api/config carries each dashboard's effective
// animatedFolderBackgrounds (read-only, computed), and a save never stores it (on the tables).
func TestGetConfig_DisplayAnimatedFolderBackgrounds(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)

	// Inherit: the global default (true).
	if got := displayOf(t, getView(t, c), "d1")["animatedFolderBackgrounds"]; got != true {
		t.Fatalf("inherit: animatedFolderBackgrounds = %v, want true", got)
	}

	// Override off.
	if code, r := putSettings(t, c, "d1", map[string]interface{}{"animatedFolderBackgrounds": false}, currentRev(t, c, "d1")); code != 200 {
		t.Fatalf("settings: %d %v", code, r)
	}
	if got := displayOf(t, getView(t, c), "d1")["animatedFolderBackgrounds"]; got != false {
		t.Fatalf("override off: animatedFolderBackgrounds = %v, want false", got)
	}

	// Echo the GET body (display included, and a forged value) back as a save.
	d := v3Body(t, c, "d1")
	d["display"] = map[string]interface{}{"animatedFolderBackgrounds": true}
	code, resp := v3Put(c, "d1", d, d["revision"])
	if code != 200 {
		t.Fatalf("put: %d %v", code, resp)
	}
	// Nothing of it is stored: the tables have no place for it, and the read still computes it (below).
	if got := displayOf(t, getView(t, c), "d1")["animatedFolderBackgrounds"]; got != false {
		t.Fatalf("after the forged echo: animatedFolderBackgrounds = %v, want false", got)
	}
	// The write response's layout carries display too (computed, not echoed).
	lay, _ := resp["layout"].(map[string]interface{})
	if lay == nil {
		t.Fatalf("no layout in response: %v", resp)
	}
	if got := displayOf(t, lay, "d1")["animatedFolderBackgrounds"]; got != false {
		t.Fatalf("layout display = %v, want false (computed, not the forged echo)", got)
	}

	// Override on.
	if code, r := putSettings(t, c, "d1", map[string]interface{}{"animatedFolderBackgrounds": true}, currentRev(t, c, "d1")); code != 200 {
		t.Fatalf("settings on: %d %v", code, r)
	}
	if got := displayOf(t, getView(t, c), "d1")["animatedFolderBackgrounds"]; got != true {
		t.Fatalf("override on: animatedFolderBackgrounds = %v, want true", got)
	}
}

// A hops-v3 import that carries the computed `display`
// block (or any other transient key) stores none of them. On the tables
// (phase 3.9 b12v): an older HOPS 3 export; none of them is in an export of
// this HOPS afterwards.
func TestImport_DropsDisplay(t *testing.T) {
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	cfg := v31CfgOf(t, "v2_basic.v31.json") // an older HOPS 3 export (3.1's), whose dashboards could carry these keys
	for _, d := range cfg["dashboards"].([]interface{}) {
		dm := d.(map[string]interface{})
		dm["display"] = map[string]interface{}{"animatedFolderBackgrounds": true}
		dm["migrationNotices"] = []interface{}{"x"}
		dm["notices"] = []interface{}{map[string]interface{}{"id": "x", "text": "y"}}
	}
	if code, resp := chooseTables(t, c, v3ExportOf(t, cfg), "keep"); code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	if !transientDashboardKeys["notices"] {
		t.Error("notices is not a transient key")
	}
	ds := exportedDashboards(t, c)
	if len(ds) != 2 {
		t.Fatalf("want the dashboard and its imported copy, got %d", len(ds))
	}
	for _, d := range ds {
		for k := range transientDashboardKeys {
			if _, has := d[k]; has {
				t.Errorf("dashboard %v stored transient key %q", d["name"], k)
			}
		}
	}
}

// Each dashboard's display block carries the global "Animations"
// setting (display.animations), so the editor can read it; a Settings save
// changes it for every dashboard. It has no per-dashboard override.
func TestGetConfig_DisplayAnimationsFollowsTheGlobalSetting(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	if got := displayOf(t, getView(t, c), "d1")["animations"]; got != "on" {
		t.Fatalf("default: animations = %v, want on", got)
	}
	// On / Off / Always, carried as the setting's own value.
	for _, v := range []string{"off", "always", "on"} {
		if w := putSetting(t, router, c.token, c.csrf, "display.animations", v); w.Code != 200 {
			t.Fatalf("put setting %s: %d %s", v, w.Code, w.Body.String())
		}
		if got := displayOf(t, getView(t, c), "d1")["animations"]; got != v {
			t.Fatalf("after setting %s: animations = %v", v, got)
		}
	}
}

// Each dashboard's display block carries the global "Keep the tabs and Recently
// used at the top while scrolling" setting (display.sticky_bars), to every viewer
// (signed out too); a Settings save changes it for every dashboard.
func TestGetConfig_DisplayStickyBarsFollowsTheGlobalSetting(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	if got := displayOf(t, getView(t, c), "d1")["stickyBars"]; got != true {
		t.Fatalf("default: stickyBars = %v, want true", got)
	}
	if w := putSetting(t, router, c.token, c.csrf, "display.sticky_bars", "false"); w.Code != 200 {
		t.Fatalf("put setting: %d %s", w.Code, w.Body.String())
	}
	if got := displayOf(t, getView(t, c), "d1")["stickyBars"]; got != false {
		t.Fatalf("off: stickyBars = %v, want false", got)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/api/config", nil))
	if w.Code != 200 {
		t.Fatalf("signed-out GET: %d %s", w.Code, w.Body.String())
	}
	var anon map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &anon); err != nil {
		t.Fatal(err)
	}
	if got := displayOf(t, anon, "d1")["stickyBars"]; got != false {
		t.Fatalf("signed out, off: stickyBars = %v, want false", got)
	}
}

// Every public config read carries the "buttons when signed out" setting at the
// top level, to a viewer with no session, so the navbar can follow it; the
// settings list itself stays admin-only. A write's `layout` carries it too.
func TestPublicConfigCarriesSignedOutButtons(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	anon := func(path string) map[string]interface{} {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 {
			t.Fatalf("anonymous GET %s: %d %s", path, w.Code, w.Body.String())
		}
		var v map[string]interface{}
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, path := range []string{"/api/config", "/api/config?dashboard="} {
		if got := anon(path)["signedOutButtons"]; got != true {
			t.Fatalf("default: GET %s signedOutButtons = %v, want true", path, got)
		}
	}
	if w := putSetting(t, router, c.token, c.csrf, "display.signed_out_buttons", "false"); w.Code != 200 {
		t.Fatalf("put setting: %d %s", w.Code, w.Body.String())
	}
	for _, path := range []string{"/api/config", "/api/config?dashboard="} {
		if got := anon(path)["signedOutButtons"]; got != false {
			t.Fatalf("off: GET %s signedOutButtons = %v, want false", path, got)
		}
	}
	code, resp := putSettings(t, c, "d1", map[string]interface{}{"statusCheckIntervalMinutes": 9}, currentRev(t, c, "d1"))
	if layout, ok := resp["layout"].(map[string]interface{}); !ok || layout["signedOutButtons"] != false {
		t.Fatalf("write response %d: layout.signedOutButtons missing: %v", code, resp["layout"])
	}
	// A viewer gets the one value, never the admin list.
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/api/settings", nil))
	if w.Code != 401 {
		t.Fatalf("anonymous GET /api/settings: %d, want 401", w.Code)
	}
}

// Every public config read carries the "Date and time style" setting at the
// top level, to a viewer with no session too, so dates on a public dashboard
// follow it; a write's `layout` carries it as well.
func TestPublicConfigCarriesDateStyle(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	anon := func(path string) map[string]interface{} {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 {
			t.Fatalf("anonymous GET %s: %d %s", path, w.Code, w.Body.String())
		}
		var v map[string]interface{}
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, path := range []string{"/api/config", "/api/config?dashboard="} {
		if got := anon(path)["dateStyle"]; got != "named" {
			t.Fatalf("default: GET %s dateStyle = %v, want named", path, got)
		}
	}
	if w := putSetting(t, router, c.token, c.csrf, "display.date_style", "us"); w.Code != 200 {
		t.Fatalf("put setting: %d %s", w.Code, w.Body.String())
	}
	for _, path := range []string{"/api/config", "/api/config?dashboard="} {
		if got := anon(path)["dateStyle"]; got != "us" {
			t.Fatalf("us: GET %s dateStyle = %v, want us", path, got)
		}
	}
	code, resp := putSettings(t, c, "d1", map[string]interface{}{"statusCheckIntervalMinutes": 9}, currentRev(t, c, "d1"))
	if layout, ok := resp["layout"].(map[string]interface{}); !ok || layout["dateStyle"] != "us" {
		t.Fatalf("write response %d: layout.dateStyle missing: %v", code, resp["layout"])
	}
}
