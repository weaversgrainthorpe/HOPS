package api

import (
	"fmt"
	"strings"
	"testing"
)

// 3.2 (batch D2, R4): a folder's maxTiles is a known field; it saves and
// survives export/import in JSON and YAML, and a value outside 1..12 (or not
// whole) is refused with a 400 naming the folder and the field, never clamped.
func TestFolder_MaxTilesSavesRoundTripsAndRefusesBadValues(t *testing.T) {
	for _, q := range []string{"", "?format=yaml"} {
		t.Run("q"+q, func(t *testing.T) {
			router, db := setupTestRouter(t)
			c := newClient(t, router)
			seed(t, db)
			d := v3Body(t, c, "d1")
			folder, _ := seededFolderAndTile(d)

			before := storedRaw(db)
			folder["maxTiles"] = map[string]interface{}{"cols": 13, "rows": 2}
			code, resp := v3Put(c, "d1", d, 1)
			msg, _ := resp["error"].(string)
			if code != 400 || !strings.Contains(msg, "maxTiles.cols") || !strings.Contains(msg, "13") {
				t.Fatalf("save with maxTiles.cols 13: %d %v, want 400 naming maxTiles.cols", code, resp)
			}
			if !strings.Contains(msg, folder["name"].(string)) && !strings.Contains(msg, folder["id"].(string)) {
				t.Errorf("refusal %q does not name the folder", msg)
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
			code, resp = c.importFile(c.export(q))
			if code != 200 {
				t.Fatalf("import: %d %v", code, resp)
			}
			if w, ok := resp["warnings"]; ok && strings.Contains(strings.ToLower(toString(w)), "maxtiles") {
				t.Errorf("import warned about maxTiles: %v", w)
			}
			want("imported", textNode(storedDoc(t, db), 1, "folder")["maxTiles"])
		})
	}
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
