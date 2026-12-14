package api

import (
	"slices"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// A tile's opacity, textOpacity and iconOpacity survive a dashboard
// save, export (JSON and YAML) and import unchanged; out-of-range values are kept (the
// renderer clamps them) and never make a document be refused.
func TestTileOpacityFields_SaveExportImportRoundTrip(t *testing.T) {
	cases := []map[string]any{
		{"opacity": 0.2, "textOpacity": 0.5, "iconOpacity": 0.75},
		{"opacity": 2.0, "textOpacity": -1.0, "iconOpacity": 7.0},
	}
	for _, want := range cases {
		for _, q := range []string{""} {
			t.Run("q"+q, func(t *testing.T) {
				router, db := setupTestRouter(t)
				c := newClient(t, router)
				seed(t, db)
				d := v3Body(t, c, "d1")
				var tile map[string]any
				configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
					if n["kind"] == "tile" {
						tile = n
						return false
					}
					return true
				})
				if tile == nil {
					t.Fatal("seeded dashboard has no tile")
				}
				for k, v := range want {
					tile[k] = v
				}
				if code, resp := v3Put(c, "d1", d, 1); code != 200 {
					t.Fatalf("save: %d %v", code, resp)
				}
				check := func(what string, dash configdoc.Obj) {
					t.Helper()
					found := false
					configdoc.Walk(configdoc.Obj{"dashboards": []any{dash}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
						if n["kind"] != "tile" {
							return true
						}
						found = true
						for k, v := range want {
							got, ok := n[k].(float64)
							if !ok {
								if i, isInt := n[k].(int); isInt {
									got, ok = float64(i), true
								}
							}
							if !ok || got != v.(float64) {
								t.Errorf("%s: tile %s = %#v, want %v", what, k, n[k], v)
							}
						}
						return false
					})
					if !found {
						t.Errorf("%s: no tile", what)
					}
				}
				ds := dashList(storedDoc(t, db))
				check("stored after save", ds[0])

				if code, resp := c.importFile(c.export(q)); code != 200 {
					t.Fatalf("import: %d %v", code, resp)
				}
				ds = dashList(storedDoc(t, db))
				if len(ds) != 2 {
					t.Fatalf("dashboards %d, want 2", len(ds))
				}
				check("imported copy", ds[1])
			})
		}
	}
}

// A folder's minimisedIcon survives save, export (JSON and YAML) and import,
// on a tab-level folder and on a folder nested inside it.
func TestFolderMinimisedIcon_SaveExportImportRoundTrip(t *testing.T) {
	// On the tables (phase 3.9 b12u): every folder of a dashboard with a folder inside a folder set to "own", saved
	// through the tables' save; the export imported as Keep both keeps it on every folder, the nested one included
	// (an import gives every folder a new id, so they are counted).
	_, router, _ := tablesInstall(t, "v3_full_fields.json")
	c := newClient(t, router)
	session, csrf := loginTestUserWithCSRF(t, router)
	d := wireOf(t, router, session, "full")
	all, nested := wireFolders(d)
	if len(all) < 2 || !slices.Contains(nested, true) || !slices.Contains(nested, false) {
		t.Fatalf("the dashboard needs a tab-level folder and a nested one: %d folders, nested %v", len(all), nested)
	}
	for _, f := range all {
		f["minimisedIcon"] = "own"
	}
	saveWire(t, router, session, csrf, d)
	check := func(what string, dash map[string]any) {
		t.Helper()
		folders, inside := wireFolders(dash)
		own, ownNested := 0, false
		for i, f := range folders {
			if f["minimisedIcon"] == "own" {
				own++
				ownNested = ownNested || inside[i]
			}
		}
		if own != len(all) || !ownNested {
			t.Errorf("%s: %d of %d folders kept minimisedIcon \"own\" (nested among them: %v), want all %d", what, own, len(folders), ownNested, len(all))
		}
	}
	check("stored after save", wireOf(t, router, session, "full"))
	if code, resp := chooseTables(t, c, c.export("?scope=dashboards"), "keep"); code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	ds := exportedDashboards(t, c)
	if len(ds) != 2 {
		t.Fatalf("dashboards %d, want 2", len(ds))
	}
	check("imported copy", ds[1])
}
