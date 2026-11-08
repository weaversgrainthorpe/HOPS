package api

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// No icon (2026-11-08): a link tile's noIcon is a known field; it saves and survives
// export/import in JSON and YAML, and is never reported as an unknown field.
func TestTile_NoIconSavesAndRoundTrips(t *testing.T) {
	for _, q := range []string{"", "?format=yaml"} {
		t.Run("q"+q, func(t *testing.T) {
			router, db := setupTestRouter(t)
			c := newClient(t, router)
			seed(t, db)
			d := v3Body(t, c, "d1")
			kids := d["tabs"].([]interface{})[0].(map[string]interface{})["root"].(map[string]interface{})["children"].([]interface{})
			tile := kids[0].(map[string]interface{})["content"].(map[string]interface{})["children"].([]interface{})[0].(map[string]interface{})
			tile["icon"] = ""
			tile["noIcon"] = true
			code, resp := c.do("PUT", "/api/dashboards/d1", map[string]interface{}{"schema": 3, "dashboard": d, "revision": 1, "layoutVersion": configdoc.LayoutVersion})
			if code != 200 {
				t.Fatalf("save of a tile with No icon: %d %v", code, resp)
			}
			if saved := textNode(storedDoc(t, db), 0, "tile"); saved["noIcon"] != true {
				t.Fatalf("stored tile lost noIcon: %v", saved)
			}
			code, resp = c.importFile(c.export(q))
			if code != 200 {
				t.Fatalf("import: %d %v", code, resp)
			}
			if imp := textNode(storedDoc(t, db), 1, "tile"); imp["noIcon"] != true {
				t.Errorf("imported tile lost noIcon: %v", imp)
			}
		})
	}
}
