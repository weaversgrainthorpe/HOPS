package api

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

func storedDashJSON(t *testing.T, db *sql.DB, id string) string {
	t.Helper()
	b, err := json.Marshal(storedDashOldForB5e(t, db, id))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestDeleteDashboard(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	addD2OldForB5e(t, db)
	addShowcaseOldForB5e(t, db)
	before := storedRawOldForB5e(db)

	rejects := []struct {
		name, path string
		want       int
	}{
		{"stale", "/api/dashboards/d2?revision=7", 409},
		{"unknown", "/api/dashboards/nope?revision=1", 404},
		{"missing revision", "/api/dashboards/d2", 400},
		{"bad revision", "/api/dashboards/d2?revision=abc", 400},
	}
	for _, rc := range rejects {
		code, resp := c.do("DELETE", rc.path, nil)
		if code != rc.want {
			t.Fatalf("%s: %d %v, want %d", rc.name, code, resp, rc.want)
		}
		if rc.want == 409 && (resp["error"] != "conflict" || resp["dashboardId"] != "d2" || resp["currentRevision"] != float64(1)) {
			t.Fatalf("%s: %v", rc.name, resp)
		}
	}
	if storedRawOldForB5e(db) != before {
		t.Fatal("rejected deletes changed the stored doc")
	}

	code, resp := c.do("DELETE", "/api/dashboards/d2?revision=1", nil)
	if code != 200 || resp["status"] != "ok" {
		t.Fatalf("delete d2: %d %v", code, resp)
	}
	// Works for the Showcase (nested folders) too.
	if code, resp := c.do("DELETE", "/api/dashboards/s1?revision=3", nil); code != 200 {
		t.Fatalf("delete s1: %d %v", code, resp)
	}
	ids := []string{}
	for _, d := range dashList(storedDocOldForB5e(t, db)) {
		ids = append(ids, d["id"].(string))
	}
	if strings.Join(ids, ",") != "d1" {
		t.Fatalf("stored dashboards = %v", ids)
	}
	if code, _ := c.do("DELETE", "/api/dashboards/d2?revision=1", nil); code != 404 {
		t.Fatalf("second delete: %d, want 404", code)
	}
}

func TestDeleteDashboard_MigrationFailed503(t *testing.T) {
	router, _ := setupOldHarnessForB5eWithMigration(t, &configdoc.MigrationResult{Failed: true})
	c := newClient(t, router)
	code, resp := c.do("DELETE", "/api/dashboards/d1?revision=1", nil)
	if code != 503 || resp["error"] != "migration_failed" {
		t.Fatalf("%d %v", code, resp)
	}
}

func TestDeleteDashboard_RequiresAuth(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	seedOldForB5e(t, db)
	anon := &apiClient{t: t, h: router}
	if code, _ := anon.do("DELETE", "/api/dashboards/d1?revision=1", nil); code != 401 && code != 403 {
		t.Fatalf("anonymous delete: %d", code)
	}
}

// Import renames any path clash against every stored dashboard and reports
// the renamed dashboard by label. On the tables (phase 3.9 b12w): an export of a stored dashboard, imported back.
func TestImport_TakenPathIsRenamed(t *testing.T) {
	r, router, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	cfg := v3CfgOf(t, "v2_basic.v31.json")
	d := dashOf(cfg)
	cfg["dashboards"] = []any{d}
	// the address the stored dashboard has (the fixture's form may give it by its id only)
	stored := fileDashboards(exportAllOf(t, r))[0].(map[string]any)
	name, path := fmt.Sprint(d["name"]), fmt.Sprint(stored["path"])
	if stored["name"] != name || !strings.HasPrefix(path, "/") {
		t.Fatalf("stored dashboard %v, file's %q", stored, name)
	}
	d["path"] = path
	code, resp := c.importFile(v3ExportOf(t, cfg))
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	if msg, _ := resp["message"].(string); !strings.Contains(msg, fmt.Sprintf("%q (at %s-2, because ", name+" (2)", path)) {
		t.Fatalf("message does not report the rename: %q", msg)
	}
	paths := map[string]int{}
	for _, x := range fileDashboards(exportAllOf(t, r)) {
		paths[fmt.Sprint(x.(map[string]any)["path"])]++
	}
	if paths[path] != 1 || paths[path+"-2"] != 1 {
		t.Fatalf("stored paths = %v", paths)
	}

	// The same path without its leading slash routes to the same dashboard,
	// so it is renamed too.
	d["path"] = strings.TrimPrefix(path, "/")
	if code, resp = c.importFile(v3ExportOf(t, cfg)); code != 200 {
		t.Fatalf("second import: %d %v", code, resp)
	}
	paths = map[string]int{}
	for _, x := range fileDashboards(exportAllOf(t, r)) {
		paths[strings.ToLower("/"+strings.TrimLeft(fmt.Sprint(x.(map[string]any)["path"]), "/"))]++
	}
	for p, n := range paths {
		if n != 1 {
			t.Fatalf("import kept a path that duplicates %s: %v", p, paths)
		}
	}
}
