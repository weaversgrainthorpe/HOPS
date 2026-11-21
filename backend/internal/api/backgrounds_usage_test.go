package api

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Settings › Backgrounds: GET /api/backgrounds/usage names every dashboard,
// tab and folder whose background shows a picture, and each upload's size.

const (
	bgA = "/backgrounds/aaaa1111.png"
	bgB = "/backgrounds/bbbb2222.png"
)

// bgUsageDoc stores two dashboards: Home (its own picture A; tab Media a
// slideshow of A and a preset; folder Services inside Outer with picture A;
// a folder whose picture B is switched off) and Lab (nothing).
func bgUsageDoc(t *testing.T, r *Router) {
	t.Helper()
	img := func(u string) map[string]any { return map[string]any{"type": "image", "value": u} }
	folder := func(id, name string, bg map[string]any, kids ...any) map[string]any {
		f := map[string]any{"id": id, "kind": "folder", "name": name, "display": "expanded",
			"content": map[string]any{"children": kids}}
		if bg != nil {
			f["background"] = bg
		}
		return f
	}
	services := folder("f-services", "Services", img(bgA))
	outer := folder("f-outer", "Outer", nil, services)
	outer["placement"] = map[string]any{"x": 0.0, "y": 0.0, "w": 6.0, "h": 6.0}
	off := folder("f-off", "Spare", map[string]any{"inherit": true, "type": "image", "value": bgB})
	off["placement"] = map[string]any{"x": 6.0, "y": 0.0, "w": 6.0, "h": 6.0}
	doc := configdoc.Obj{
		"schemaVersion": 3.0,
		"layoutVersion": float64(configdoc.LayoutVersion),
		"dashboards": []any{
			map[string]any{"id": "d1", "name": "Home", "path": "/home", "revision": 1.0, "background": img(bgA), "tabs": []any{
				map[string]any{"id": "tab-media", "name": "Media",
					"background": map[string]any{"type": "slideshow", "images": []any{bgA, "/presets/network-grid.jpg", bgA}},
					"root":       map[string]any{"columns": 24.0, "children": []any{outer, off}}},
			}},
			map[string]any{"id": "d2", "name": "Lab", "path": "/lab", "revision": 1.0, "tabs": []any{
				map[string]any{"id": "tab-lab", "name": "Main", "root": map[string]any{"columns": 24.0, "children": []any{}}},
			}},
		},
	}
	if err := configdoc.Save(r.db, doc); err != nil {
		t.Fatal(err)
	}
}

type bgUsageResp struct {
	FetchedAt  string             `json:"fetchedAt"`
	Uses       map[string][]bgUse `json:"uses"`
	Files      map[string]bgFile  `json:"files"`
	FilesError string             `json:"filesError"`
}

func writePNG(t *testing.T, path string, w, h int) {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func getBgUsage(t *testing.T, c *apiClient) bgUsageResp {
	t.Helper()
	w := c.rawReq("GET", "/api/backgrounds/usage", nil, "")
	if w.Code != http.StatusOK {
		t.Fatalf("usage: %d %s", w.Code, w.Body.String())
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cc)
	}
	var out bgUsageResp
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v %s", err, w.Body.String())
	}
	return out
}

func TestBackgroundUsageNamesEveryPlace(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "backgrounds"), 0o755); err != nil {
		t.Fatal(err)
	}
	r, h, _ := setupTestRouterInDir(t, dir)
	bgUsageDoc(t, r)
	c := newClient(t, h)
	u := getBgUsage(t, c)

	type place struct {
		Kind, ID, Name, Dash, Path, TabID string
		FolderIDs                         []string
		Folders                           []string
		Off                               bool
	}
	got := func(url string) []place {
		var out []place
		for _, x := range u.Uses[url] {
			out = append(out, place{x.Kind, x.ID, x.Name, x.Dashboard, x.DashboardPath, x.TabID, x.FolderIDs, x.Folders, x.Off})
		}
		return out
	}
	// A: the dashboard's single picture, the tab's slideshow (listed once
	// though it holds A twice), and the nested folder's picture, in order.
	wantA := []place{
		{Kind: "dashboard", ID: "d1", Name: "Home", Dash: "Home", Path: "/home"},
		{Kind: "tab", ID: "tab-media", Name: "Media", Dash: "Home", Path: "/home", TabID: "tab-media"},
		{Kind: "folder", ID: "f-services", Name: "Services", Dash: "Home", Path: "/home", TabID: "tab-media",
			FolderIDs: []string{"f-outer", "f-services"}, Folders: []string{"Outer", "Services"}},
	}
	if g := got(bgA); !reflect.DeepEqual(g, wantA) {
		t.Errorf("uses of A:\n got %+v\nwant %+v", g, wantA)
	}
	// A preset in a slideshow is found by its stored address.
	if s := u.Uses[bgA]; !s[1].Slideshow || s[0].Slideshow || s[2].Slideshow {
		t.Errorf("only the tab's use is a slideshow: %+v", s)
	}
	if g := got("/presets/network-grid.jpg"); len(g) != 1 || g[0].Kind != "tab" {
		t.Errorf("uses of the preset: %+v", g)
	}
	// B: kept by a switched-off folder background, and marked so.
	if g := got(bgB); len(g) != 1 || g[0].ID != "f-off" || !g[0].Off {
		t.Errorf("uses of B: %+v", g)
	}
	// A picture used nowhere is not a key.
	if _, ok := u.Uses["/backgrounds/unused.png"]; ok {
		t.Error("an unused picture is listed as used")
	}
}

func TestBackgroundUsageReportsFileSizes(t *testing.T) {
	dir := t.TempDir()
	bgDir := filepath.Join(dir, "backgrounds")
	if err := os.MkdirAll(bgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(bgDir, "aaaa1111.png"), 64, 40)
	// A recorded picture whose file is gone, and a file with no record.
	meta := BackgroundData{Categories: defaultCategories, Images: []BackgroundImage{
		{ID: "aaaa1111", Name: "A", URL: bgA, Category: "uploaded", Source: "uploaded"},
		{ID: "gone", Name: "Gone", URL: "/backgrounds/gone.png", Category: "uploaded", Source: "uploaded"},
	}}
	b, _ := json.Marshal(meta)
	if err := os.WriteFile(filepath.Join(dir, "backgrounds.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(bgDir, "cccc3333.png"), 10, 20)

	_, h, _ := setupTestRouterInDir(t, dir)
	u := getBgUsage(t, newClient(t, h))
	if f := u.Files[bgA]; f.Width != 64 || f.Height != 40 || f.Bytes <= 0 || f.Missing {
		t.Errorf("A: %+v", f)
	}
	if f := u.Files["/backgrounds/cccc3333.png"]; f.Width != 10 || f.Height != 20 {
		t.Errorf("unrecorded file: %+v", f)
	}
	if f, ok := u.Files["/backgrounds/gone.png"]; !ok || !f.Missing {
		t.Errorf("a recorded picture with no file must be marked missing: %+v (present %v)", f, ok)
	}
	if u.FilesError != "" {
		t.Errorf("filesError: %q", u.FilesError)
	}
	if u.Uses == nil {
		t.Error("uses must be an object, not null")
	}
}

func TestBackgroundUsageIsAdminOnlyAndGetOnly(t *testing.T) {
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/backgrounds/usage", nil))
	if w.Code != http.StatusUnauthorized {
		t.Errorf("anonymous GET: %d", w.Code)
	}
	c := newClient(t, h)
	if code, _ := c.do("POST", "/api/backgrounds/usage", nil); code != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d", code)
	}
	// A write without the CSRF header is refused before the method check.
	req := httptest.NewRequest("DELETE", "/api/backgrounds/usage", nil)
	req.Header.Set("Cookie", "hops_session="+c.token+"; hops_csrf="+c.csrf)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Errorf("DELETE without CSRF: %d", w.Code)
	}
}

func TestBackgroundUpdateChecksNameAndCategory(t *testing.T) {
	dir := t.TempDir()
	bgDir := filepath.Join(dir, "backgrounds")
	if err := os.MkdirAll(bgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	meta := BackgroundData{Categories: defaultCategories, Images: []BackgroundImage{
		{ID: "aaaa1111", Name: "A", URL: bgA, Category: "uploaded", Source: "uploaded"},
	}}
	b, _ := json.Marshal(meta)
	if err := os.WriteFile(filepath.Join(dir, "backgrounds.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(bgDir, "aaaa1111.png"), 4, 4)
	writePNG(t, filepath.Join(bgDir, "dddd4444.png"), 4, 4) // no record
	r, h, _ := setupTestRouterInDir(t, dir)
	c := newClient(t, h)

	if code, out := c.do("PUT", "/api/backgrounds/aaaa1111", map[string]string{"name": "  Rack  ", "category": "servers"}); code != 200 {
		t.Fatalf("edit: %d %v", code, out)
	}
	if code, _ := c.do("PUT", "/api/backgrounds/aaaa1111", map[string]string{"category": "nope"}); code != http.StatusBadRequest {
		t.Errorf("unknown category: %d", code)
	}
	if code, _ := c.do("PUT", "/api/backgrounds/aaaa1111", map[string]string{"name": "a\x01b"}); code != http.StatusBadRequest {
		t.Errorf("control character: %d", code)
	}
	// A file with no record gets one when it is edited.
	if code, out := c.do("PUT", "/api/backgrounds/dddd4444", map[string]string{"name": "Found"}); code != 200 {
		t.Fatalf("edit unrecorded: %d %v", code, out)
	}
	if code, _ := c.do("PUT", "/api/backgrounds/zzzz", map[string]string{"name": "x"}); code != http.StatusNotFound {
		t.Errorf("unknown picture: %d", code)
	}
	data, err := r.loadBackgroundData()
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]BackgroundImage{}
	for _, im := range data.Images {
		byID[im.ID] = im
	}
	if a := byID["aaaa1111"]; a.Name != "Rack" || a.Category != "servers" {
		t.Errorf("A after edit: %+v", a)
	}
	if d := byID["dddd4444"]; d.Name != "Found" || d.Category != "uploaded" || d.URL != "/backgrounds/dddd4444.png" || d.Source != "uploaded" {
		t.Errorf("adopted: %+v", d)
	}
}

// A file with no record is found whatever the case of its extension, for
// Edit… and Delete; ids that aren't such a file (a path, a non-picture, a
// symlink for Edit…) answer 404 and write nothing.
func TestBackgroundUnrecordedFiles(t *testing.T) {
	dir := t.TempDir()
	bgDir := filepath.Join(dir, "backgrounds")
	if err := os.MkdirAll(bgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(bgDir, "Photo.PNG"), 4, 4)
	writePNG(t, filepath.Join(bgDir, "Other.png"), 4, 4)
	if err := os.WriteFile(filepath.Join(bgDir, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(dir, "outside.png"), 4, 4)
	if err := os.Symlink(filepath.Join(dir, "outside.png"), filepath.Join(bgDir, "linked.png")); err != nil {
		t.Fatal(err)
	}
	r, h, _ := setupTestRouterInDir(t, dir)
	c := newClient(t, h)

	// The list gives the upper-case file the id "Photo"; Edit… finds it.
	w := c.rawReq("GET", "/api/backgrounds", nil, "")
	if !bytes.Contains(w.Body.Bytes(), []byte(`"id":"Photo"`)) {
		t.Fatalf("list ids: %s", w.Body.String())
	}
	if code, out := c.do("PUT", "/api/backgrounds/Photo", map[string]string{"name": "Upper"}); code != 200 {
		t.Fatalf("edit Photo.PNG: %d %v", code, out)
	}
	for _, id := range []string{"notes", "..%2Foutside", "linked", "missing"} {
		if code, _ := c.do("PUT", "/api/backgrounds/"+id, map[string]string{"name": "x"}); code != http.StatusNotFound {
			t.Errorf("edit %q: %d, want 404", id, code)
		}
	}
	data, err := r.loadBackgroundData()
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Images) != 1 || data.Images[0].URL != "/backgrounds/Photo.PNG" {
		t.Errorf("records: %+v", data.Images)
	}
	// Delete finds an unrecorded file too, and leaves a non-picture alone.
	if code, out := c.do("DELETE", "/api/backgrounds/Other", nil); code != 200 {
		t.Fatalf("delete Other.png: %d %v", code, out)
	}
	if _, err := os.Stat(filepath.Join(bgDir, "Other.png")); !os.IsNotExist(err) {
		t.Errorf("Other.png still there: %v", err)
	}
	if code, _ := c.do("DELETE", "/api/backgrounds/notes", nil); code != http.StatusNotFound {
		t.Errorf("delete notes: %d", code)
	}
	if _, err := os.Stat(filepath.Join(bgDir, "notes.txt")); err != nil {
		t.Errorf("notes.txt was touched: %v", err)
	}
}

// A layout that can't be read is an error in words, never "not used".
func TestBackgroundUsageUnreadableLayout(t *testing.T) {
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	if _, err := db.Exec(`UPDATE config SET data = '{not json' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	w := c.rawReq("GET", "/api/backgrounds/usage", nil, "")
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("code %d %s", w.Code, w.Body.String())
	}
	if !bytes.Contains(w.Body.Bytes(), []byte("Couldn't read the dashboards to work out where backgrounds are used")) {
		t.Errorf("body: %s", w.Body.String())
	}
	if bytes.Contains(w.Body.Bytes(), []byte(`"uses"`)) {
		t.Error("an error answer must not carry a usage map")
	}
}

// Deleting a picture in use is refused with the places, as an icon in use
// is (409 + usage), unless force=1; an unused picture deletes at once; a
// layout that can't be read refuses the delete rather than guessing.
func TestBackgroundDeleteInUseIsRefusedWithThePlaces(t *testing.T) {
	dir := t.TempDir()
	bgDir := filepath.Join(dir, "backgrounds")
	if err := os.MkdirAll(bgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(bgDir, "aaaa1111.png"), 4, 4)
	writePNG(t, filepath.Join(bgDir, "cccc3333.png"), 4, 4)
	r, h, db := setupTestRouterInDir(t, dir)
	bgUsageDoc(t, r)
	data, err := r.loadBackgroundData()
	if err != nil {
		t.Fatal(err)
	}
	data.Images = append(data.Images,
		BackgroundImage{ID: "aaaa1111", Name: "Used", URL: bgA, Category: "uploaded", Source: "uploaded"},
		BackgroundImage{ID: "cccc3333", Name: "Spare", URL: "/backgrounds/cccc3333.png", Category: "uploaded", Source: "uploaded"})
	if err := r.saveBackgroundData(data); err != nil {
		t.Fatal(err)
	}
	c := newClient(t, h)
	recorded := func(id string) bool {
		d, err := r.loadBackgroundData()
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range d.Images {
			if im.ID == id {
				return true
			}
		}
		return false
	}

	code, body := c.do("DELETE", "/api/backgrounds/aaaa1111", nil)
	if code != http.StatusConflict {
		t.Fatalf("delete in use: %d %v", code, body)
	}
	if uses, _ := body["usage"].([]any); len(uses) != 3 {
		t.Fatalf("409 lists the three places: %v", body)
	}
	if msg, _ := body["error"].(string); !bytes.Contains([]byte(msg), []byte("in use")) {
		t.Errorf("error message: %q", msg)
	}
	if !recorded("aaaa1111") {
		t.Fatal("refused delete removed the picture")
	}
	if _, err := os.Stat(filepath.Join(bgDir, "aaaa1111.png")); err != nil {
		t.Fatalf("refused delete moved the file: %v", err)
	}

	// Confirmed: force=1 deletes it.
	if code, body := c.do("DELETE", "/api/backgrounds/aaaa1111?force=1", nil); code != 200 {
		t.Fatalf("forced delete: %d %v", code, body)
	}
	if recorded("aaaa1111") {
		t.Fatal("forced delete kept the picture")
	}

	// Unused: deleted without force.
	if code, body := c.do("DELETE", "/api/backgrounds/cccc3333", nil); code != 200 {
		t.Fatalf("delete unused: %d %v", code, body)
	}

	// An unrecorded file that is in use is refused too.
	writePNG(t, filepath.Join(bgDir, "bbbb2222.png"), 4, 4)
	if code, _ := c.do("DELETE", "/api/backgrounds/bbbb2222", nil); code != http.StatusConflict {
		t.Fatalf("unrecorded file in use: %d, want 409", code)
	}
	if _, err := os.Stat(filepath.Join(bgDir, "bbbb2222.png")); err != nil {
		t.Fatalf("refused delete moved the unrecorded file: %v", err)
	}

	// A layout that can't be read: refused (even forced), nothing deleted.
	if _, err := db.Exec(`UPDATE config SET data = '{not json' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	w := c.rawReq("DELETE", "/api/backgrounds/bbbb2222?force=1", nil, "")
	if w.Code != http.StatusInternalServerError || !bytes.Contains(w.Body.Bytes(), []byte("Couldn't check where this background is used, so it was not deleted")) {
		t.Fatalf("unreadable layout: %d %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(bgDir, "bbbb2222.png")); err != nil {
		t.Fatalf("delete went ahead without a check: %v", err)
	}
}
