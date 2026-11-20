package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// Background categories (the Manage categories dialog), checked as Settings › Icons checks its own: names unique ignoring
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

	// Create: the answer carries the stored id; a suggested id that is taken is replaced. No icon
	// sent is no icon (Task 87: a category's icon is optional).
	code, out := c.do("POST", "/api/backgrounds/categories", map[string]string{"id": "network", "name": "  Rack room  "})
	if code != 200 {
		t.Fatalf("create: %d %v", code, out)
	}
	rackID, _ := out["id"].(string)
	if rackID == "" || rackID == "network" || out["name"] != "Rack room" || out["icon"] != "" {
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
	// moveTo is honoured: the picture goes to the category named, not to Uploads.
	code, out = c.do("POST", "/api/backgrounds/categories", map[string]string{"name": "Shelves"})
	if code != 200 {
		t.Fatalf("create shelves: %d %v", code, out)
	}
	shelvesID, _ := out["id"].(string)
	if code, out := c.do("DELETE", "/api/backgrounds/categories/"+rackID+"?moveTo="+shelvesID, nil); code != 200 || out["moved"] != float64(1) {
		t.Fatalf("delete moving to Shelves: %d %v", code, out)
	}
	if data, err := r.loadBackgroundData(); err != nil {
		t.Fatal(err)
	} else if data.Images[0].Category != shelvesID {
		t.Fatalf("picture after moveTo Shelves: %+v", data.Images[0])
	}
	if code, out := c.do("DELETE", "/api/backgrounds/categories/"+shelvesID+"?moveTo=uploaded", nil); code != 200 || out["moved"] != float64(1) {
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

// Many category adds at once are all kept: backgrounds.json is changed under one lock, so no save
// overwrites another (I1). Without the lock this loses most of them.
func TestBackgroundCategoriesConcurrentAddsAllKept(t *testing.T) {
	dir := t.TempDir()
	r, h, _ := setupTestRouterInDir(t, dir)
	c := newClient(t, h)
	const n = 30
	var wg sync.WaitGroup
	codes := make([]int, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b, _ := json.Marshal(map[string]string{"name": fmt.Sprintf("Cat %02d", i)})
			req := authedRequest("POST", "/api/backgrounds/categories", bytes.NewReader(b), c.token, c.csrf)
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			codes[i] = w.Code
		}()
	}
	wg.Wait()
	for i, code := range codes {
		if code != 200 {
			t.Errorf("add %d: %d", i, code)
		}
	}
	data, err := r.loadBackgroundData()
	if err != nil {
		t.Fatal(err)
	}
	if got := len(data.Categories) - len(defaultCategories); got != n {
		t.Fatalf("kept %d of %d categories added at once", got, n)
	}
	// The save leaves no temporary files behind.
	if left, _ := filepath.Glob(filepath.Join(dir, "backgrounds-*.json.tmp")); len(left) > 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

// An upload into a category that no longer exists is refused with a plain sentence, and its file
// is not kept (M1).
func TestBackgroundUploadIntoDeletedCategoryRefused(t *testing.T) {
	dir := t.TempDir()
	r, h, _ := setupTestRouterInDir(t, dir)
	c := newClient(t, h)

	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	upload := func(category string) *httptest.ResponseRecorder {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		_ = mw.WriteField("category", category)
		hdr := map[string][]string{
			"Content-Disposition": {`form-data; name="file"; filename="p.png"`},
			"Content-Type":        {"image/png"},
		}
		fw, err := mw.CreatePart(hdr)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write(pic.Bytes())
		_ = mw.Close()
		req := authedRequest("POST", "/api/backgrounds", &body, c.token, c.csrf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}

	w := upload("gone")
	if w.Code != http.StatusBadRequest || !bytes.Contains(w.Body.Bytes(), []byte("That category doesn't exist. Reload the page and choose another.")) {
		t.Fatalf("upload into a deleted category: %d %s", w.Code, w.Body.String())
	}
	if files, _ := filepath.Glob(filepath.Join(dir, "backgrounds", "*.png")); len(files) != 0 {
		t.Errorf("refused upload left files: %v", files)
	}
	if w := upload("servers"); w.Code != 200 {
		t.Fatalf("upload into a built-in category: %d %s", w.Code, w.Body.String())
	}
	data, err := r.loadBackgroundData()
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Images) != 1 || data.Images[0].Category != "servers" {
		t.Errorf("images: %+v", data.Images)
	}
}
