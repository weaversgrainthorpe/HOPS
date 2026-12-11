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

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// The legacy (v2-shaped) view and editor are retired. Everything
// reads and writes the v3 document.

// GET /api/config is the v3 document: exactly schemaVersion and dashboards, plus
// the viewer's signedOutButtons, dateStyle and timeZone (and notices when there are any), with no groups/entries anywhere
// and none of the retired view-only keys.
func TestGetConfig_IsTheV3Document(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addShowcase(t, db)
	v := getView(t, c)
	for k := range v {
		if k != "schemaVersion" && k != "dashboards" && k != "signedOutButtons" && k != "dateStyle" && k != "timeZone" && k != "restartPortWaiting" && k != configdoc.LayoutVersionKey && !(k == "partyCycle" && partyCycle) { // the layout-form marker is served; partyCycle only in the owner's internal builds
			t.Errorf("unexpected top-level key %q in GET /api/config", k)
		}
	}
	if v["schemaVersion"] != float64(3) {
		t.Fatalf("schemaVersion = %v", v["schemaVersion"])
	}
	b, _ := json.Marshal(v)
	for _, bad := range []string{`"groups"`, `"entries"`, "v3OnlyDashboards", "dashboardRevisions", `"layout":{`} {
		if strings.Contains(string(b), bad) {
			t.Errorf("GET /api/config contains %s", bad)
		}
	}
	ids := map[string]bool{}
	for _, d := range v["dashboards"].([]interface{}) {
		ids[d.(map[string]interface{})["id"].(string)] = true
	}
	if !ids["d1"] || !ids["s1"] {
		t.Fatalf("every dashboard (Showcase included) is served: %v", ids)
	}
	// Exactly the stored dashboards (nothing added or left out), apart from
	// the computed read-only `display` block, which every served
	// dashboard carries.
	stored, _ := json.Marshal(storedDoc(t, db)["dashboards"])
	for _, d := range v["dashboards"].([]interface{}) {
		dm := d.(map[string]interface{})
		if _, ok := dm["display"].(map[string]interface{}); !ok {
			t.Fatalf("dashboard %v lacks display", dm["id"])
		}
		delete(dm, "display")
	}
	served, _ := json.Marshal(v["dashboards"])
	var a, bb interface{}
	_ = json.Unmarshal(stored, &a)
	_ = json.Unmarshal(served, &bb)
	sa, _ := json.Marshal(a)
	sb, _ := json.Marshal(bb)
	if string(sa) != string(sb) {
		t.Fatalf("served dashboards differ from stored:\n%s\n%s", sa, sb)
	}
}

// The stored document's other top-level keys (old v2 theme/settings) are not
// dashboard content and are never served.
func TestGetConfig_ServesOnlyDashboardContent(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	doc := storedDoc(t, db)
	doc["theme"] = configdoc.Obj{"mode": "dark", "customCss": "secret"}
	doc["settings"] = configdoc.Obj{"internal": "x"}
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	v := getView(t, c)
	if _, has := v["theme"]; has {
		t.Fatal("theme served")
	}
	if _, has := v["settings"]; has {
		t.Fatal("top-level settings served")
	}
}

// The whole-config PUT is gone: import and restore have their own endpoints.
func TestPutConfig_Gone(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	before := storedRaw(db)
	code, _ := c.do("PUT", "/api/config", map[string]interface{}{"dashboards": []interface{}{}})
	if code != 405 {
		t.Fatalf("PUT /api/config = %d, want 405", code)
	}
	if storedRaw(db) != before {
		t.Fatal("stored doc changed")
	}
}

// A dashboard PUT without schema 3 (the old legacy shape) is refused visibly.
func TestPutDashboard_LegacyShapeRefused(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	before := storedRaw(db)
	code, resp := c.do("PUT", "/api/dashboards/d1", map[string]interface{}{"dashboard": legacyDash("X"), "revision": 1})
	if code != 400 || !strings.Contains(resp["error"].(string), "schema 3") {
		t.Fatalf("legacy PUT: %d %v", code, resp)
	}
	if storedRaw(db) != before {
		t.Fatal("stored doc changed")
	}
}

// The Showcase (previously "view-only") saves through the v3 PUT.
func TestShowcase_IsEditable(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addShowcase(t, db)
	d := v3Body(t, c, "s1")
	d["name"] = "Showcase edited"
	code, resp := v3Put(c, "s1", d, 3)
	if code != 200 || resp["revision"] != float64(4) {
		t.Fatalf("v3 PUT on the Showcase: %d %v", code, resp)
	}
	if storedDash(t, db, "s1")["name"] != "Showcase edited" {
		t.Fatal("not stored")
	}
}

// findNode returns the node with id anywhere in dashboard d.
func findOne(d configdoc.Obj, id string) configdoc.Obj {
	var out configdoc.Obj
	configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if n["id"] == id {
			out = n
			return false
		}
		return true
	})
	return out
}

func contentKids(f configdoc.Obj) []any {
	c, _ := f["content"].(configdoc.Obj)
	k, _ := c["children"].([]any)
	return k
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
