package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// 3.2 (batch D2, R4): a folder's maxTiles is a known field; it saves and
// survives export/import in JSON and YAML, and a value outside 1..12 (or not
// whole) is refused with a 400 naming the folder and the field, never clamped.
func TestFolder_MaxTilesSavesRoundTripsAndRefusesBadValues(t *testing.T) {
	for _, q := range []string{""} {
		t.Run("q"+q, func(t *testing.T) {
			router, db := setupTestRouter(t)
			c := newClient(t, router)
			seed(t, db)
			d := v3Body(t, c, "d1")
			folder, _ := seededFolderAndTile(d)

			before := storedRaw(db)
			folder["maxTiles"] = map[string]interface{}{"cols": 13, "rows": 2}
			logs := problemLog(t)
			code, resp := v3Put(c, "d1", d, 1)
			msg, _ := resp["error"].(string)
			if code != 400 {
				t.Fatalf("save with maxTiles.cols 13: %d %v, want 400", code, resp)
			}
			// HOPS's own check: the refusal in plain words, the problem (the folder, the field, the value) in the log
			// (review 3.6c list r17, R17-2).
			refusedByTheCheck(t, "maxTiles.cols 13", msg, logs, "maxTiles.cols")
			if l := logs.String(); !strings.Contains(l, "13") || !strings.Contains(l, folder["id"].(string)) {
				t.Errorf("the log %q does not name the folder and the value", l)
			}
			if storedRaw(db) != before {
				t.Error("refused save changed the stored doc")
			}

			folder["maxTiles"] = map[string]interface{}{"cols": 5, "rows": 2}
			if code, resp := v3Put(c, "d1", d, 1); code != 200 {
				t.Fatalf("save with maxTiles 5 x 2: %d %v", code, resp)
			}
			want := func(where string, got interface{}) {
				m, _ := got.(map[string]interface{})
				if m == nil {
					t.Fatalf("%s lost maxTiles: %v", where, got)
				}
				for k, v := range map[string]float64{"cols": 5, "rows": 2} {
					if n, ok := asFloat(m[k]); !ok || n != v {
						t.Errorf("%s maxTiles.%s = %v, want %v", where, k, m[k], v)
					}
				}
			}
			want("stored", textNode(storedDoc(t, db), 0, "folder")["maxTiles"])
			// The export and import: TestFolderTables_MaxTilesRoundTrips (on the tables, phase 3.9 b12u).
		})
	}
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

func toString(x interface{}) string { return fmt.Sprint(x) }

// An import with a bad maxTiles is refused the same way (a 400 naming the
// folder's field), and nothing is written.
func TestImport_BadMaxTilesRefused(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	var exp map[string]interface{}
	if err := json.Unmarshal(c.export(""), &exp); err != nil {
		t.Fatal(err)
	}
	cfg := exp["config"].(map[string]interface{})
	folder := textNode(configdoc.Obj(cfg), 0, "folder")
	folder["maxTiles"] = map[string]interface{}{"cols": 4, "rows": 0}
	data, err := json.Marshal(exp)
	if err != nil {
		t.Fatal(err)
	}
	before := storedRaw(db)
	logs := problemLog(t)
	code, resp := c.importFile(data)
	msg := fmt.Sprint(resp["error"])
	if code != 400 {
		t.Fatalf("import with maxTiles.rows 0: %d %v, want 400", code, resp)
	}
	refusedByTheCheck(t, "maxTiles.rows 0", msg, logs, "maxTiles.rows")
	if storedRaw(db) != before {
		t.Error("refused import changed the stored doc")
	}
}
