package api

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// showcase31 is the Showcase export as 3.1 wrote it (layoutVersion 2), with
// what 3.1 could hold and the 3.2 verifier refuses: two expanded sibling
// folders inside one folder, and an inner folder with no display. The import
// upgrades it before any check, so both import cleanly (closed).
func showcase31(t *testing.T) map[string]any {
	t.Helper()
	data, err := os.ReadFile("../configdoc/testdata/v3_showcase_export.json")
	if err != nil {
		t.Fatal(err)
	}
	var env map[string]any
	if err := json.Unmarshal(data, &env); err != nil {
		t.Fatal(err)
	}
	cfg := env["config"].(map[string]any)
	if n, _ := configdoc.LayoutVersionOf(cfg); n != 2 {
		t.Fatalf("the Showcase fixture is at layout version %v, want 2 (3.1's form)", cfg[configdoc.LayoutVersionKey])
	}
	var found bool
	configdoc.Walk(cfg, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if n["id"] != "sc-f-nest" {
			return true
		}
		found = true
		content := n["content"].(configdoc.Obj)
		content["children"] = append(content["children"].([]any),
			map[string]any{"id": "sc-up-sib", "kind": "folder", "name": "Sibling", "display": "expanded", "size": "medium",
				"contentSize": "medium", "shape": "rounded", "content": map[string]any{"children": []any{
					map[string]any{"id": "sc-up-sib-t", "kind": "tile", "name": "In sibling", "type": "link", "url": "https://sib.example.lan/", "size": "small"},
				}}},
			map[string]any{"id": "sc-up-nodisp", "kind": "folder", "name": "No display", "size": "medium",
				"contentSize": "medium", "shape": "rounded", "content": map[string]any{"children": []any{}}},
		)
		return false
	})
	if !found {
		t.Fatal("sc-f-nest not in the Showcase fixture")
	}
	return env
}

// tabPlacements maps each tab-level item id to its placement.
func tabPlacements(d configdoc.Obj) map[string]configdoc.Obj {
	out := map[string]configdoc.Obj{}
	for _, tb := range d["tabs"].([]any) {
		for _, ch := range tb.(configdoc.Obj)["root"].(configdoc.Obj)["children"].([]any) {
			n := ch.(configdoc.Obj)
			out[n["id"].(string)] = n["placement"].(configdoc.Obj)
		}
	}
	return out
}

// A 3.1 export (layout version 2, with what 3.1 could hold and 3.2 refuses) imports on the tables, one dashboard or
// a full export; store TestImportOldFilesGiveTheUpgradesRows checks its rows are the in-place upgrade's (placements
// doubled to 48 columns, inner folders closed).
func TestImport_V31ExportUpgraded(t *testing.T) {
	for _, exportType := range []string{"full", "single-dashboard"} {
		t.Run(exportType, func(t *testing.T) {
			env := showcase31(t)
			env["exportType"] = exportType
			name := env["config"].(map[string]any)["dashboards"].([]any)[0].(map[string]any)["name"].(string)
			data, err := json.Marshal(env)
			if err != nil {
				t.Fatal(err)
			}
			r, h, _ := tablesInstall(t, "v2_basic.v31.json")
			c := newClient(t, h)
			if code, resp := c.importFile(data); code != 200 || resp["success"] != true {
				t.Fatalf("import a 3.1 export: %d %v", code, resp)
			}
			names := indexNames(t, r)
			if names[len(names)-1] != name {
				t.Fatalf("dashboards %v, want %q last", names, name)
			}
		})
	}
}

func TestImport_NewerRefused(t *testing.T) {
	env := showcase31(t)
	env["config"].(map[string]any)[configdoc.LayoutVersionKey] = configdoc.LayoutVersion + 1
	data, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	before := tablesDump(t, db)
	code, resp := newClient(t, h).importFile(data)
	if code != 400 || !strings.Contains(resp["error"].(string), "Couldn't import the file, nothing was changed: its layout is from a HOPS this one doesn't know (perhaps a newer one).") {
		t.Fatalf("import of a newer export: %d %v", code, resp)
	}
	if tablesDump(t, db) != before {
		t.Error("a refused import changed the tables")
	}
}

// A 3.1 export whose dashboard can't be upgraded (a tab grid that is not
// 3.1's 24 columns) is refused with a 400 naming the dashboard, its tab and
// why, and nothing is stored.
func TestImport_V31UpgradeFailsRefused(t *testing.T) {
	env := showcase31(t)
	dash := env["config"].(map[string]any)["dashboards"].([]any)[0].(map[string]any)
	dash["tabs"].([]any)[0].(map[string]any)["root"].(map[string]any)["columns"] = 30
	data, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	tab := dash["tabs"].([]any)[0].(map[string]any)["name"]
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	before := tablesDump(t, db)
	code, resp := newClient(t, h).importFile(data)
	msg, _ := resp["error"].(string)
	if code != 400 || !strings.Contains(msg, fmt.Sprintf("dashboard %q couldn't be brought up to date", dash["name"])) || !strings.Contains(msg, "columns") ||
		!strings.Contains(msg, fmt.Sprintf("%q tab", tab)) || !strings.Contains(msg, "30 columns") || !strings.Contains(msg, "24") {
		t.Fatalf("import of an unconvertible 3.1 export: %d %v", code, resp)
	}
	if tablesDump(t, db) != before {
		t.Error("a refused import changed the tables")
	}
}

// Size limits come first, as on a save: a 3.1 dashboard over the tab limit
// is refused for that, before the upgrade walks it (here the upgrade would
// also fail, on a bad tab).
func TestImport_V31BoundsCheckedBeforeUpgrade(t *testing.T) {
	env := showcase31(t)
	dash := env["config"].(map[string]any)["dashboards"].([]any)[0].(map[string]any)
	tabs := dash["tabs"].([]any)
	tabs[0].(map[string]any)["root"].(map[string]any)["columns"] = 30
	for i := len(tabs); i <= configdoc.MaxTabs; i++ {
		tabs = append(tabs, map[string]any{"id": fmt.Sprintf("extra-%d", i), "name": "Extra",
			"root": map[string]any{"columns": 24, "children": []any{}}})
	}
	dash["tabs"] = tabs
	data, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	before := tablesDump(t, db)
	code, resp := newClient(t, h).importFile(data)
	msg, _ := resp["error"].(string)
	if code != 400 || !strings.Contains(msg, fmt.Sprintf("more than %d tabs", configdoc.MaxTabs)) ||
		!strings.Contains(msg, fmt.Sprintf("dashboard %q", dash["name"])) || strings.Contains(msg, "columns") {
		t.Fatalf("import over the tab limit: %d %v", code, resp)
	}
	if tablesDump(t, db) != before {
		t.Error("a refused import changed the tables")
	}
}

// Review Focus 1: a 3.1 page left open after the server upgraded saves with
// layoutVersion 2. It is refused with 409 (reload), and nothing is written,
// so nothing is doubled twice or stored at the old scale.
func TestSave_StaleClientLayout2Refused(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	d := v3Body(t, c, "d1")
	before := storedDocJSON(t, db)
	code, resp := c.do("PUT", "/api/dashboards/d1", map[string]any{"schema": 3, "dashboard": d, "revision": d["revision"], "layoutVersion": 2})
	if code != 409 || resp["error"] != "layout_version_mismatch" {
		t.Fatalf("save with layoutVersion 2: %d %v", code, resp)
	}
	if storedDocJSON(t, db) != before {
		t.Error("a refused save changed the stored config")
	}
}

// storedDocJSON is the raw stored config row.
func storedDocJSON(t *testing.T, db *sql.DB) string {
	t.Helper()
	var s string
	if err := db.QueryRow(`SELECT data FROM config WHERE id = 1`).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// A failed layout upgrade names its copy; a failed backup before it never
// claims one. Neither points back to 2.2.1 or the pre-v3 copy.
func TestMigrationHint_LayoutUpgrade(t *testing.T) {
	up := migrationHint(configdoc.MigrationFailLayoutUpgrade)
	if !strings.Contains(up, "a copy was saved first") || !strings.Contains(up, "Before the upgrade to 3.2") {
		t.Errorf("layout-upgrade hint = %q", up)
	}
	bk := migrationHint(configdoc.MigrationFailLayoutUpgradeBackup)
	if !strings.Contains(bk, "could not save a copy") || strings.Contains(bk, "a copy was saved") {
		t.Errorf("layout-upgrade-backup hint = %q", bk)
	}
	for _, h := range []string{up, bk} {
		if strings.Contains(h, "2.2.1") || strings.Contains(h, "pre-v3") {
			t.Errorf("hint points at HOPS 2: %q", h)
		}
	}
	router, _ := setupTestRouterWithMigration(t, &configdoc.MigrationResult{Failed: true, Kind: configdoc.MigrationFailLayoutUpgrade})
	code, resp := newClient(t, router).do("GET", "/api/config", nil)
	if code != 503 || resp["kind"] != "layout-upgrade" || resp["backupHint"] != up || resp["detail"] != nil {
		t.Fatalf("GET /api/config: %d %v", code, resp)
	}
}
