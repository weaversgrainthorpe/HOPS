package api

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// addShowcase stores the Showcase dashboard s1 (a grid tab with a Large tile
// at its root and a folder holding a sub-folder) after the existing ones,
// directly in the stored document.
func addShowcase(t *testing.T, db *sql.DB) {
	t.Helper()
	doc := storedDoc(t, db)
	var s1 configdoc.Obj
	if err := json.Unmarshal([]byte(`{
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
					 "content": {"children": []}}]}}]}}]}`), &s1); err != nil {
		t.Fatal(err)
	}
	doc["dashboards"] = append(doc["dashboards"].([]any), s1)
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
}

func storedDashJSON(t *testing.T, db *sql.DB, id string) string {
	t.Helper()
	b, err := json.Marshal(storedDash(t, db, id))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestDeleteDashboard(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addD2(t, db)
	addShowcase(t, db)
	n := backupCount(t, c)
	before := storedRaw(db)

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
		if backupCount(t, c) != n {
			t.Fatalf("%s: rejected delete took a backup", rc.name)
		}
	}
	if storedRaw(db) != before {
		t.Fatal("rejected deletes changed the stored doc")
	}

	code, resp := c.do("DELETE", "/api/dashboards/d2?revision=1", nil)
	if code != 200 || resp["status"] != "ok" {
		t.Fatalf("delete d2: %d %v", code, resp)
	}
	if backupCount(t, c) != n+1 {
		t.Fatal("accepted delete took no pre-update backup")
	}
	// Works for the Showcase (nested folders) too.
	if code, resp := c.do("DELETE", "/api/dashboards/s1?revision=3", nil); code != 200 {
		t.Fatalf("delete s1: %d %v", code, resp)
	}
	ids := []string{}
	for _, d := range dashList(storedDoc(t, db)) {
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
	router, _ := setupTestRouterWithMigration(t, &configdoc.MigrationResult{Failed: true})
	c := newClient(t, router)
	code, resp := c.do("DELETE", "/api/dashboards/d1?revision=1", nil)
	if code != 503 || resp["error"] != "migration_failed" {
		t.Fatalf("%d %v", code, resp)
	}
}

func TestDeleteDashboard_RequiresAuth(t *testing.T) {
	router, db := setupTestRouter(t)
	seed(t, db)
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
