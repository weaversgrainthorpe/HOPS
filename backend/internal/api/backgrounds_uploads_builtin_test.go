package api

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Task 90: the built-in Uploads background category. The background picker always uploads there,
// and an upload with no category goes there too. It can't be renamed or deleted, it is merged back in
// when the stored file lacks it, and a category of your own already called "Uploads" is said in a
// notice (never silent), with the built-in one keeping its old name "Uploaded" meanwhile.

func uploadBackgroundForTest(t *testing.T, h http.Handler, c *apiClient, category string, send bool) *httptest.ResponseRecorder {
	t.Helper()
	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if send {
		_ = mw.WriteField("category", category)
	}
	fw, err := mw.CreatePart(map[string][]string{
		"Content-Disposition": {`form-data; name="file"; filename="p.png"`},
		"Content-Type":        {"image/png"},
	})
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

func writeBackgroundsFile(t *testing.T, dir string, doc any) {
	t.Helper()
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "backgrounds.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func categoryByID(data *BackgroundData, id string) (BackgroundCategory, bool) {
	if i := backgroundCategoryIndex(data, id); i >= 0 {
		return data.Categories[i], true
	}
	return BackgroundCategory{}, false
}

func TestBackgroundUploadsBuiltinCategory(t *testing.T) {
	dir := t.TempDir()
	r, h, _ := setupTestRouterInDir(t, dir)
	c := newClient(t, h)

	data, err := r.loadBackgroundData()
	if err != nil {
		t.Fatal(err)
	}
	up, ok := categoryByID(data, uploadedBackgroundCategoryID)
	if !ok || up.Name != "Uploads" || up.Icon != "mdi:upload" {
		t.Fatalf("built-in Uploads = %+v (found %v)", up, ok)
	}
	if !isBuiltinBackgroundCategory(uploadedBackgroundCategoryID) {
		t.Fatal("Uploads must be a built-in category")
	}

	// An upload with no category, and one with an empty category, go into Uploads.
	for _, send := range []bool{false, true} {
		w := uploadBackgroundForTest(t, h, c, "", send)
		if w.Code != 200 {
			t.Fatalf("upload (category sent: %v): %d %s", send, w.Code, w.Body.String())
		}
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		if out["category"] != uploadedBackgroundCategoryID {
			t.Fatalf("upload (category sent: %v) went into %v, want Uploads", send, out["category"])
		}
	}

	// It can't be renamed (nor its icon changed) or deleted.
	if code, out := c.do("PUT", "/api/backgrounds/categories/"+uploadedBackgroundCategoryID, map[string]string{"name": "Mine"}); code < 400 {
		t.Fatalf("rename Uploads: %d %v", code, out)
	}
	if code, out := c.do("PUT", "/api/backgrounds/categories/"+uploadedBackgroundCategoryID, map[string]string{"icon": "mdi:star"}); code < 400 {
		t.Fatalf("change Uploads' icon: %d %v", code, out)
	}
	if code, out := c.do("DELETE", "/api/backgrounds/categories/"+uploadedBackgroundCategoryID+"?moveTo=servers", nil); code < 400 {
		t.Fatalf("delete Uploads: %d %v", code, out)
	}
	data, err = r.loadBackgroundData()
	if err != nil {
		t.Fatal(err)
	}
	if up, ok := categoryByID(data, uploadedBackgroundCategoryID); !ok || up.Name != "Uploads" {
		t.Fatalf("Uploads after refused changes = %+v (found %v)", up, ok)
	}
	if n, ok := r.bgUploadsClashNotice(); ok {
		t.Fatalf("no clash, but a notice: %+v", n)
	}
}

// A stored file without the built-in categories (older, or restored by hand) gets them back at load,
// with the shipped icon, and an upload with no category still lands in Uploads (never refused as
// "That category doesn't exist").
func TestBackgroundBuiltinsMergedAtLoad(t *testing.T) {
	dir := t.TempDir()
	writeBackgroundsFile(t, dir, map[string]any{
		"categories": []map[string]string{
			{"id": "mine", "name": "Garden", "icon": ""},
			{"id": "servers", "name": "Servers", "icon": "mdi:folder"},
		},
		"images": []any{},
	})
	r, h, _ := setupTestRouterInDir(t, dir)
	c := newClient(t, h)

	data, err := r.loadBackgroundData()
	if err != nil {
		t.Fatal(err)
	}
	for _, def := range defaultCategories {
		got, ok := categoryByID(data, def.ID)
		if !ok || got != def {
			t.Errorf("built-in %s = %+v (found %v), want %+v", def.ID, got, ok, def)
		}
	}
	if got, ok := categoryByID(data, "mine"); !ok || got.Name != "Garden" {
		t.Errorf("your own category: %+v", got)
	}
	if len(data.Categories) != len(defaultCategories)+1 {
		t.Errorf("categories: %+v", data.Categories)
	}

	w := uploadBackgroundForTest(t, h, c, "", false)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"category":"uploaded"`) {
		t.Fatalf("upload with no category: %d %s", w.Code, w.Body.String())
	}
	// The save wrote the merged list.
	raw, err := os.ReadFile(filepath.Join(dir, "backgrounds.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"name": "Uploads"`) {
		t.Errorf("saved file lacks Uploads: %s", raw)
	}
}

// One of your own categories already called "Uploads" (made before 3.2 reserved the name): it is
// left as it is, the built-in one keeps "Uploaded" (never two categories with one name), and a
// notice names the clash and how to fix it. Renaming yours ends it: the built-in is "Uploads" again
// and the notice goes, without a restart.
func TestBackgroundUploadsNameClash(t *testing.T) {
	for _, withBuiltin := range []bool{true, false} {
		name := "built-in stored"
		if !withBuiltin {
			name = "built-in missing from the file"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			cats := []map[string]string{{"id": "mine", "name": "uploads", "icon": ""}}
			if withBuiltin {
				cats = append(cats, map[string]string{"id": "uploaded", "name": "Uploaded", "icon": "mdi:folder-image"})
			}
			writeBackgroundsFile(t, dir, map[string]any{"categories": cats, "images": []any{}})
			r, h, _ := setupTestRouterInDir(t, dir) // runs the start-up rename, which leaves both alone
			c := newClient(t, h)

			data, err := r.loadBackgroundData()
			if err != nil {
				t.Fatal(err)
			}
			if up, _ := categoryByID(data, uploadedBackgroundCategoryID); up.Name != "Uploaded" || up.Icon != "mdi:upload" {
				t.Fatalf("built-in during the clash = %+v, want Uploaded", up)
			}
			if mine, _ := categoryByID(data, "mine"); mine.Name != "uploads" {
				t.Fatalf("your category was changed: %+v", mine)
			}
			n, ok := r.bgUploadsClashNotice()
			if !ok || n.Level != "warning" || n.ID != noticeBgUploadsTaken || !n.Sticky {
				t.Fatalf("want the sticky clash notice, got %+v %v", n, ok)
			}
			// It says where the fix is: the Manage categories dialog (Task 96), never a removed section.
			if want := `open Settings › Backgrounds, click Manage categories at the top of the page, then click Edit… beside "uploads" and give it another name.`; !strings.Contains(n.Text, want) {
				t.Fatalf("clash notice = %q, want it to contain %q", n.Text, want)
			}
			if strings.Contains(n.Text, "Your background categories") {
				t.Fatalf("clash notice names the removed section: %q", n.Text)
			}
			// It can't be dismissed while the clash lasts: the dismissal is refused, and even a
			// dismissal on record never hides it.
			if code, _ := c.do("POST", "/api/notices/"+noticeBgUploadsTaken+"/dismiss", nil); code < 400 {
				t.Fatalf("dismissing the clash notice: %d, want a refusal", code)
			}
			r.notices.dismiss(noticeBgUploadsTaken)
			for _, want := range []string{`called "uploads"`, `called "Uploaded" for now`, "Settings › Backgrounds", "Edit…", "another name"} {
				if !strings.Contains(n.Text, want) {
					t.Errorf("notice %q lacks %q", n.Text, want)
				}
			}
			// The notice reaches GET /api/config.
			if code, out := c.do("GET", "/api/config", nil); code != 200 || !strings.Contains(mustJSON(t, out["notices"]), noticeBgUploadsTaken) {
				t.Fatalf("config notices: %d %v", code, out["notices"])
			}

			// Uploads still work meanwhile, into the built-in one.
			if w := uploadBackgroundForTest(t, h, c, "", false); w.Code != 200 || !strings.Contains(w.Body.String(), `"category":"uploaded"`) {
				t.Fatalf("upload during the clash: %d %s", w.Code, w.Body.String())
			}

			// Renaming yours ends it.
			if code, out := c.do("PUT", "/api/backgrounds/categories/mine", map[string]string{"name": "Old uploads"}); code != 200 {
				t.Fatalf("rename yours: %d %v", code, out)
			}
			data, err = r.loadBackgroundData()
			if err != nil {
				t.Fatal(err)
			}
			if up, _ := categoryByID(data, uploadedBackgroundCategoryID); up.Name != "Uploads" {
				t.Fatalf("built-in after the fix = %+v, want Uploads", up)
			}
			if n, ok := r.bgUploadsClashNotice(); ok {
				t.Fatalf("notice after the fix: %+v", n)
			}
		})
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
