package api

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Batch T part 3: a note tile may carry an icon (the tile's own icon fields).
// The save accepts it, and export/import keeps it, in JSON and YAML.
func TestNoteTile_IconSavesAndRoundTrips(t *testing.T) {
	for _, q := range []string{"", "?format=yaml"} {
		t.Run("q"+q, func(t *testing.T) {
			router, db := setupTestRouter(t)
			c := newClient(t, router)
			seed(t, db)
			d := v3Body(t, c, "d1")
			kids := d["tabs"].([]interface{})[0].(map[string]interface{})["root"].(map[string]interface{})["children"].([]interface{})
			tile := kids[0].(map[string]interface{})["content"].(map[string]interface{})["children"].([]interface{})[0].(map[string]interface{})
			tile["type"] = "note"
			tile["url"] = ""
			delete(tile, "statusCheck")
			tile["icon"] = "mdi:note-text"
			tile["iconBgColor"] = "#ffffff"
			tile["iconOpacity"] = 0.5
			code, resp := c.do("PUT", "/api/dashboards/d1", map[string]interface{}{"schema": 3, "dashboard": d, "revision": 1, "layoutVersion": configdoc.LayoutVersion})
			if code != 200 {
				t.Fatalf("save of a note with an icon: %d %v", code, resp)
			}
			saved := textNode(storedDoc(t, db), 0, "tile")
			if saved["type"] != "note" || saved["icon"] != "mdi:note-text" {
				t.Fatalf("stored note lost its icon: %v", saved)
			}
			if code, resp := c.importFile(c.export(q)); code != 200 {
				t.Fatalf("import: %d %v", code, resp)
			}
			imp := textNode(storedDoc(t, db), 1, "tile")
			if imp["type"] != "note" || imp["icon"] != "mdi:note-text" || imp["iconBgColor"] != "#ffffff" || imp["iconOpacity"] != 0.5 {
				t.Errorf("imported note lost its icon fields: %v", imp)
			}

			// An uploaded-style icon address is checked like any tile's.
			d = v3Body(t, c, "d1")
			kids = d["tabs"].([]interface{})[0].(map[string]interface{})["root"].(map[string]interface{})["children"].([]interface{})
			tile = kids[0].(map[string]interface{})["content"].(map[string]interface{})["children"].([]interface{})[0].(map[string]interface{})
			tile["iconUrl"] = "javascript:alert(1)"
			rev := d["revision"]
			if code, resp := c.do("PUT", "/api/dashboards/d1", map[string]interface{}{"schema": 3, "dashboard": d, "revision": rev, "layoutVersion": configdoc.LayoutVersion}); code != 400 {
				t.Errorf("a note's bad iconUrl: %d %v, want 400", code, resp)
			}
		})
	}
}
