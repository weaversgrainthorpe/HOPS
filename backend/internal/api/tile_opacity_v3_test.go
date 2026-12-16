package api

import (
	"slices"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// A tile's opacity, textOpacity and iconOpacity survive a dashboard save, export and import unchanged. On the tables
// (phase 3.9 b12w): the export imported as Keep both. Out-of-range values: decided in the data rework, the tables' save
// refuses them (it names each) and a file's are brought into range as they come in, each listed under You may want to
// look at (the upgrade's rows); never a refusal of the whole file.
func TestTileOpacityFields_SaveExportImportRoundTrip(t *testing.T) {
	want := map[string]any{"opacity": 0.2, "textOpacity": 0.5, "iconOpacity": 0.75}
	saved, imp := roundTripFirstTile(t, func(tile map[string]any) {
		for k, v := range want {
			tile[k] = v
		}
	})
	for what, n := range map[string]map[string]any{"stored after save": saved, "imported copy": imp} {
		for k, v := range want {
			if got, ok := n[k].(float64); !ok || got != v.(float64) {
				t.Errorf("%s: tile %s = %#v, want %v", what, k, n[k], v)
			}
		}
	}

	t.Run("out of range in a file", func(t *testing.T) {
		r, router, _ := tablesInstall(t, "v2_basic.v31.json")
		c := newClient(t, router)
		cfg := v31CfgOf(t, "v2_basic.v31.json") // an older HOPS's file (3.1's; Task 3.12 b9c)
		tile := textNode(configdoc.Obj(cfg), 0, "tile")
		tile["opacity"], tile["textOpacity"], tile["iconOpacity"] = 2.0, -1.0, 7.0
		code, resp := c.importFile(v3ExportOf(t, cfg))
		if code != 200 {
			t.Fatalf("import: %d %v", code, resp)
		}
		lines := strings.Join(stringsOf(resp["changes"]), "\n")
		for _, w := range []string{"had its opacity set to 200%, outside what HOPS allows, so it is now 100%",
			"had its text opacity set to -100%, outside what HOPS allows, so it is now 0%",
			"had its icon opacity set to 700%, outside what HOPS allows, so it is now 100%"} {
			if !strings.Contains(lines, w) {
				t.Errorf("result lines %q do not hold %q", lines, w)
			}
		}
		ds := fileDashboards(exportAllOf(t, r))
		f := ds[len(ds)-1].(map[string]any)["tabs"].([]any)[0].(map[string]any)["items"].([]any)[0].(map[string]any)
		n := f["folder"].(map[string]any)["items"].([]any)[0].(map[string]any)
		if n["name"] != tile["name"] || n["opacity"] != 1.0 || n["textOpacity"] != 0.0 || n["iconOpacity"] != 1.0 {
			t.Errorf("imported tile %v, want opacity and icon opacity 100%% and text opacity 0%%", n)
		}
	})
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
