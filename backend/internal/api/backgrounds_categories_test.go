package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// Your background categories, checked as Settings › Icons checks its own: names unique ignoring
// case, "Uploads" reserved, built-ins fixed, and a category with pictures is only deleted when told
// where they go.
func TestBackgroundCategoriesCreateRenameDelete(t *testing.T) {
	dir := t.TempDir()
	meta := BackgroundData{Categories: append([]BackgroundCategory{}, defaultCategories...), Images: []BackgroundImage{
		{ID: "aaaa1111", Name: "A", URL: bgA, Category: "uploaded", Source: "uploaded"},
	}}
	b, _ := json.Marshal(meta)
	if err := os.WriteFile(filepath.Join(dir, "backgrounds.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	r, h, _ := setupTestRouterInDir(t, dir)
	c := newClient(t, h)

	// Create: the answer carries the stored id; a suggested id that is taken is replaced.
	code, out := c.do("POST", "/api/backgrounds/categories", map[string]string{"id": "network", "name": "  Rack room  "})
	if code != 200 {
		t.Fatalf("create: %d %v", code, out)
	}
	rackID, _ := out["id"].(string)
	if rackID == "" || rackID == "network" || out["name"] != "Rack room" || out["icon"] != "mdi:folder-image" {
		t.Fatalf("created: %v", out)
	}
	if code, out := c.do("POST", "/api/backgrounds/categories", map[string]string{"id": "spare", "name": "Spare"}); code != 200 || out["id"] != "spare" {
		t.Fatalf("create spare: %d %v", code, out)
	}

	// Names: unique ignoring case (built-in ones too), Uploads reserved, not empty.
	for _, name := range []string{"rack ROOM", "network", "uploads", "Uploaded", "   "} {
		code, out := c.do("POST", "/api/backgrounds/categories", map[string]string{"name": name})
		if code != http.StatusConflict && code != http.StatusBadRequest {
			t.Errorf("create %q: %d %v", name, code, out)
		}
		if msg, _ := out["error"].(string); msg == "" {
			t.Errorf("create %q: no message", name)
		}
	}

	// Rename: your own only; the same uniqueness.
	if code, out := c.do("PUT", "/api/backgrounds/categories/"+rackID, map[string]string{"name": "Racks"}); code != 200 {
		t.Fatalf("rename: %d %v", code, out)
	}
	if code, _ := c.do("PUT", "/api/backgrounds/categories/"+rackID, map[string]string{"name": "SPARE"}); code != http.StatusConflict {
		t.Errorf("rename to a taken name: %d", code)
	}
	if code, _ := c.do("PUT", "/api/backgrounds/categories/"+rackID, map[string]string{"name": "Uploads"}); code != http.StatusConflict {
		t.Errorf("rename to Uploads: %d", code)
	}
	if code, _ := c.do("PUT", "/api/backgrounds/categories/network", map[string]string{"name": "Net"}); code != http.StatusBadRequest {
		t.Errorf("rename a built-in: %d", code)
	}
	if code, _ := c.do("DELETE", "/api/backgrounds/categories/uploaded", nil); code != http.StatusBadRequest {
		t.Errorf("delete a built-in: %d", code)
	}
	if code, _ := c.do("DELETE", "/api/backgrounds/categories/nope", nil); code != http.StatusNotFound {
		t.Errorf("delete unknown: %d", code)
	}

	// A picture goes into Racks; deleting Racks is then refused with the count, never silent.
	if code, out := c.do("PUT", "/api/backgrounds/aaaa1111", map[string]string{"category": rackID}); code != 200 {
		t.Fatalf("move picture: %d %v", code, out)
	}
	code, out = c.do("DELETE", "/api/backgrounds/categories/"+rackID, nil)
	if code != http.StatusConflict || out["pictureCount"] != float64(1) {
		t.Fatalf("delete with pictures: %d %v", code, out)
	}
	if code, _ := c.do("DELETE", "/api/backgrounds/categories/"+rackID+"?moveTo="+rackID, nil); code != http.StatusBadRequest {
		t.Errorf("moveTo itself: %d", code)
	}
	if code, _ := c.do("DELETE", "/api/backgrounds/categories/"+rackID+"?moveTo=gone", nil); code != http.StatusBadRequest {
		t.Errorf("moveTo unknown: %d", code)
	}
	if code, out := c.do("DELETE", "/api/backgrounds/categories/"+rackID+"?moveTo=uploaded", nil); code != 200 || out["moved"] != float64(1) {
		t.Fatalf("delete moving to Uploads: %d %v", code, out)
	}
	// An empty one goes straight away.
	if code, out := c.do("DELETE", "/api/backgrounds/categories/spare", nil); code != 200 {
		t.Fatalf("delete empty: %d %v", code, out)
	}

	data, err := r.loadBackgroundData()
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Categories) != len(defaultCategories) {
		t.Errorf("categories left: %+v", data.Categories)
	}
	if data.Images[0].Category != "uploaded" {
		t.Errorf("picture after delete: %+v", data.Images[0])
	}
}
