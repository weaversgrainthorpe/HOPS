package api

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The legacy (v2-shaped) view and editor are retired. Everything
// reads and writes the v3 document.

// GET /api/config is the tables' document (design §4.1): exactly its format, dashboards and configRevision, plus
// the viewer's signedOutButtons, dateStyle and timeZone (and partyCycle in the owner's internal builds, and
// the signed-in admin's restartPortWaiting, 0 when no new port waits for a restart), with no
// groups/entries anywhere and none of the old document's keys (schemaVersion, layoutVersion, the retired view-only
// ones). Every dashboard is served, each exactly as the tables hold it, apart from what a read adds to each (its
// computed display, and the pictures it points at).
func TestGetConfig_IsTheV3Document(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addShowcase(t, db)
	v := getView(t, c)
	want := map[string]bool{"format": true, "dashboards": true, "configRevision": true, "signedOutButtons": true,
		"dateStyle": true, "timeZone": true, "partyCycle": partyCycle}
	for k := range v {
		if !want[k] && k != "restartPortWaiting" { // the signed-in admin's, 0 when no new port waits
			t.Errorf("unexpected top-level key %q in GET /api/config", k)
		}
	}
	for k, on := range want {
		if _, has := v[k]; on && !has && k != "partyCycle" {
			t.Errorf("GET /api/config has no %q", k)
		}
	}
	if v["format"] != float64(store.ReadFormat) {
		t.Fatalf("format = %v", v["format"])
	}
	b, _ := json.Marshal(v)
	for _, bad := range []string{`"groups"`, `"entries"`, "v3OnlyDashboards", "dashboardRevisions", `"layout":{`,
		`"schemaVersion"`, `"layoutVersion"`, `"theme"`, `"gridUnit"`} {
		if strings.Contains(string(b), bad) {
			t.Errorf("GET /api/config contains %s", bad)
		}
	}
	served := map[string]map[string]any{}
	for _, d := range wireDashboards(v) {
		id, _ := d["id"].(string)
		if _, ok := d["display"].(map[string]any); !ok {
			t.Fatalf("dashboard %v lacks display", id)
		}
		if d["partial"] != nil {
			t.Fatalf("dashboard %v is only an index entry in the whole set", id)
		}
		for _, k := range []string{"display", "icons", "backgrounds"} {
			delete(d, k)
		}
		served[id] = d
	}
	trees := tablesTrees(t, db)
	if len(served) != len(trees) || served["d1"] == nil || served["s1"] == nil {
		t.Fatalf("every dashboard (Showcase included) is served: %v", served)
	}
	for _, tree := range trees {
		stored, _ := json.Marshal(tree.Dashboard)
		got, _ := json.Marshal(served[tree.Dashboard.ID])
		var a, bb any
		_ = json.Unmarshal(stored, &a)
		_ = json.Unmarshal(got, &bb)
		sa, _ := json.Marshal(a)
		sb, _ := json.Marshal(bb)
		if string(sa) != string(sb) {
			t.Fatalf("dashboard %s served differs from stored:\n%s\n%s", tree.Dashboard.ID, sa, sb)
		}
	}
}

// The whole-config PUT is gone: import and restore have their own endpoints.
func TestPutConfig_Gone(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	before := tablesDump(t, db)
	code, _ := c.do("PUT", "/api/config", map[string]interface{}{"dashboards": []interface{}{}})
	if code != 405 {
		t.Fatalf("PUT /api/config = %d, want 405", code)
	}
	assertNothingChanged(t, db, before, "PUT /api/config")
}

// A dashboard PUT in the old document's shape (no format, a v2 dashboard) is refused visibly: as a page from before
// HOPS was updated, saying to reload. The same dashboard sent with today's format is refused by the name of what
// HOPS doesn't know. Nothing changes either way.
func TestPutDashboard_LegacyShapeRefused(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	before := tablesDump(t, db)
	legacy := legacyDash("X")
	code, resp := c.do("PUT", "/api/dashboards/d1", map[string]interface{}{"dashboard": legacy, "revision": 1})
	if detail, _ := resp["detail"].(string); code != 409 || resp["error"] != "layout_version_mismatch" ||
		!strings.Contains(detail, "reload the page, then make the change again") {
		t.Fatalf("legacy PUT: %d %v", code, resp)
	}
	code, resp = c.do("PUT", "/api/dashboards/d1", saveBody(legacy, 1))
	if msg, _ := resp["error"].(string); code != 400 || !strings.Contains(msg, "a setting HOPS doesn't know") {
		t.Fatalf("legacy dashboard at today's format: %d %v", code, resp)
	}
	assertNothingChanged(t, db, before, "a legacy-shaped PUT")
}

// The Showcase (previously "view-only") saves through the v3 PUT.
func TestShowcase_IsEditable(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addShowcase(t, db)
	rev := currentRev(t, c, "s1")
	d := v3Body(t, c, "s1")
	d["name"] = "Showcase edited"
	code, resp := v3Put(c, "s1", d, rev)
	if code != 200 || resp["revision"] != float64(rev+1) {
		t.Fatalf("v3 PUT on the Showcase: %d %v", code, resp)
	}
	if v3Body(t, c, "s1")["name"] != "Showcase edited" {
		t.Fatal("not stored")
	}
}

// No non-test Go code references the retired legacy machinery.
func TestNoLegacyReferencesInBackend(t *testing.T) {
	banned := []string{"ToLegacy", "FromLegacy", "LegacyCache", "LegacyEditable", "v3Only", "V3Only", "dashboardRevisions", "applyLegacyView", "TabPanel"}
	root := filepath.Join("..", "..")
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "build" || d.Name() == "testdata" || d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, perr := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if perr != nil {
			return perr
		}
		check := func(s string, pos token.Pos) {
			for _, b := range banned {
				if strings.Contains(s, b) {
					t.Errorf("%s: references %s", fset.Position(pos), b)
				}
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.Ident:
				check(x.Name, x.Pos())
			case *ast.BasicLit:
				check(x.Value, x.Pos())
			}
			return true
		})
		for _, cg := range f.Comments {
			check(cg.Text(), cg.Pos())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
