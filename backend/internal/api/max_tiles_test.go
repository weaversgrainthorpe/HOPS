package api

import (
	"fmt"
	"strings"
	"testing"
)

// 3.2 (batch D2, R4): a folder's maxTiles is a known field; it saves and
// survives export/import in JSON and YAML, and a value outside 1..12 (or not
// whole) is refused with a 400 naming the folder and the field, never clamped.
// On the tables: a folder inside a folder (the only one with a most per page: on a tab it is left out and said,
// decision 4), from the fixture that has one; the refusal names it in plain words, the log the rule and the value.
func TestFolder_MaxTilesSavesRoundTripsAndRefusesBadValues(t *testing.T) {
	_, router, db := tablesInstall(t, "v3_full_fields.json")
	c := newClient(t, router)
	id := fmt.Sprint(exportedDashboards(t, c)[0]["id"])
	nestedOf := func(d map[string]any) map[string]any {
		folders, nested := wireFolders(d)
		for i, f := range folders {
			if nested[i] {
				return f
			}
		}
		t.Fatal("the fixture has no folder inside a folder")
		return nil
	}
	d := v3Body(t, c, id)
	nestedName := itemNameOfFolder(d, nestedOf(d))
	before := tablesDump(t, db)
	for _, tc := range []struct {
		bad  map[string]any
		logs string
	}{
		{map[string]any{"cols": 13, "rows": 2}, "folders.max_cols: from 1 to 12 (given 13)"},
		{map[string]any{"cols": 5, "rows": 0}, "folders.max_rows: from 1 to 12 (given 0)"},
	} {
		bad := tc.bad
		nestedOf(d)["maxTiles"] = bad
		logs := problemLog(t)
		code, resp := v3Put(c, id, d, d["revision"])
		msg, _ := resp["error"].(string)
		what := fmt.Sprintf("maxTiles %v", bad)
		if code != 400 || !strings.HasPrefix(msg, fmt.Sprintf("Couldn't save the dashboard, nothing was changed: the folder %q ", nestedName)) {
			t.Fatalf("%s: %d %v, want 400 naming the folder", what, code, resp)
		}
		noDeveloperWords(t, what, msg)
		loggedLine(t, what, logs, "a dashboard change was refused", "dashboard="+id)
		if l := logs.String(); !strings.Contains(l, tc.logs) {
			t.Errorf("%s: the log %q does not name the rule and the value (%q)", what, l, tc.logs)
		}
		assertNothingChanged(t, db, before, what)
	}
	nestedOf(d)["maxTiles"] = map[string]any{"cols": 4, "rows": 3}
	if code, resp := v3Put(c, id, d, d["revision"]); code != 200 {
		t.Fatalf("save with maxTiles 4 x 3: %d %v", code, resp)
	}
	m, _ := nestedOf(v3Body(t, c, id))["maxTiles"].(map[string]any)
	for k, v := range map[string]float64{"cols": 4, "rows": 3} {
		if n, ok := asFloat(m[k]); !ok || n != v {
			t.Errorf("stored maxTiles.%s = %v, want %v", k, m[k], v)
		}
	}
	// The export and import: TestFolderTables_MaxTilesRoundTrips.
}

// A nested folder's maxTiles survives export and import on the tables, with no warning about it (phase 3.9 b12u; was
// the export/import half of TestFolder_MaxTilesSavesRoundTripsAndRefusesBadValues): the fixture's nested folder holds
// 5 x 2; the export imported as Keep both keeps it.
func TestFolderTables_MaxTilesRoundTrips(t *testing.T) {
	_, router, _ := tablesInstall(t, "v3_full_fields.json")
	c := newClient(t, router)
	want := func(where string, d map[string]any) {
		t.Helper()
		var got []any
		folders, _ := wireFolders(d)
		for _, f := range folders {
			if m, ok := f["maxTiles"]; ok {
				got = append(got, m)
			}
		}
		if len(got) != 1 {
			t.Fatalf("%s: want one folder with maxTiles, got %v", where, got)
		}
		m, _ := got[0].(map[string]any)
		for k, v := range map[string]float64{"cols": 5, "rows": 2} {
			if n, ok := asFloat(m[k]); !ok || n != v {
				t.Errorf("%s maxTiles.%s = %v, want %v", where, k, m[k], v)
			}
		}
	}
	want("stored", exportedDashboards(t, c)[0])
	code, resp := chooseTables(t, c, c.export("?scope=dashboards"), "keep")
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	if strings.Contains(strings.ToLower(fmt.Sprint(resp)), "maxtiles") {
		t.Errorf("import warned about maxTiles: %v", resp)
	}
	ds := exportedDashboards(t, c)
	if len(ds) != 2 {
		t.Fatalf("dashboards %d, want 2", len(ds))
	}
	want("imported", ds[1])
}

func asFloat(x interface{}) (float64, bool) {
	switch n := x.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint64:
		return float64(n), true
	}
	return 0, false
}

// An import with a bad maxTiles is refused the same way (a 400 naming the
// folder's field), and nothing is written. On the tables (phase 3.9 b12v): an
// older HOPS 3 export whose folder has maxTiles.rows 0.
func TestImport_BadMaxTilesRefused(t *testing.T) {
	r, router, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	cfg := v31CfgOf(t, "v2_basic.v31.json") // 3.1's (Task 3.12 b9c)
	cfgFirstFolder(t, cfg)["maxTiles"] = map[string]interface{}{"cols": 4, "rows": 0}
	before, backups := tablesDump(t, db), backupsMade(t, r)
	logs := problemLog(t)
	code, resp := c.importFile(v3ExportOf(t, cfg))
	msg := fmt.Sprint(resp["error"])
	if code != 400 {
		t.Fatalf("import with maxTiles.rows 0: %d %v, want 400", code, resp)
	}
	refusedByTheCheck(t, "maxTiles.rows 0", msg, logs, "maxTiles.rows")
	if tablesDump(t, db) != before || backupsMade(t, r) != backups {
		t.Error("refused import changed the stored dashboards or kept a backup")
	}
}

// itemNameOfFolder is the name of the item on d whose folder part is f.
func itemNameOfFolder(d map[string]any, f map[string]any) string {
	var name string
	var walk func(items []any)
	walk = func(items []any) {
		for _, x := range items {
			it, _ := x.(map[string]any)
			if ff, ok := it["folder"].(map[string]any); ok {
				if fmt.Sprintf("%p", ff) == fmt.Sprintf("%p", f) {
					name, _ = it["name"].(string)
				}
				inner, _ := ff["items"].([]any)
				walk(inner)
			}
		}
	}
	tabs, _ := d["tabs"].([]any)
	for _, tb := range tabs {
		tm, _ := tb.(map[string]any)
		items, _ := tm["items"].([]any)
		walk(items)
	}
	return name
}
