package api

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every uploaded icon is in the library: an upload without a category goes
// into Uploads, and icon files without a row (3.1 and earlier, restores,
// imports) are adopted at start and after an import.

type iconRow struct{ id, name, cat, img string }

func iconRowsByURL(t *testing.T, router *Router, img string) []iconRow {
	t.Helper()
	rows, err := router.db.Query(`SELECT id, name, category_id, image_url FROM icons WHERE image_url = ? ORDER BY id`, img)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []iconRow
	for rows.Next() {
		var r iconRow
		if err := rows.Scan(&r.id, &r.name, &r.cat, &r.img); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func TestUploadWithoutCategoryGoesIntoUploads(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)

	// Named from the file name (without its extension).
	w := uploadIconForm(t, c, "grafana-logo.png", pngBytes(t), nil)
	id, url := uploadedID(t, w)
	var name, cat string
	if err := db.QueryRow(`SELECT name, category_id FROM icons WHERE id = ? AND image_url = ? AND is_preset = 0`, id, url).Scan(&name, &cat); err != nil {
		t.Fatalf("no library row for an upload without a category: %v", err)
	}
	if name != "grafana-logo" || cat != "uploads" {
		t.Errorf("row: name %q category %q, want grafana-logo / uploads", name, cat)
	}
	var resp map[string]any
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["name"] != "grafana-logo" || resp["categoryId"] != "uploads" {
		t.Errorf("answer: %v", resp)
	}

	// No usable file name: the tile's name.
	w = uploadIconForm(t, c, ".png", pngBytes(t), map[string]string{"tileName": "My NAS"})
	id, _ = uploadedID(t, w)
	if err := db.QueryRow(`SELECT name FROM icons WHERE id = ?`, id).Scan(&name); err != nil || name != "My NAS" {
		t.Errorf("named from the tile: %q %v", name, err)
	}
}

func TestAdoptOrphanIconsNamesFromTileOrHashAndIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	r, h, db := setupTestRouterInDir(t, dir)
	c := newClient(t, h)
	iconDoc(t, db) // a.png on tiles Plex, Jellyfin, Emby, a folder and a tab; b.png on a nested tile
	icons := filepath.Join(dir, "icons")
	if err := os.MkdirAll(icons, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"a.png", "b.png", "0123abcd.png"} {
		if err := os.WriteFile(filepath.Join(icons, f), pngBytes(t), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Leftovers of interrupted deletes and installs are not icons.
	os.WriteFile(filepath.Join(icons, "old.png.deleting"), pngBytes(t), 0o644)
	os.WriteFile(filepath.Join(icons, ".install-1.tmp"), pngBytes(t), 0o644)

	if n := r.adoptOrphanIcons(); n != 3 {
		t.Fatalf("adopted %d, want 3", n)
	}
	want := map[string]string{"/icons/a.png": "Plex", "/icons/b.png": "Nested <b>tile</b>", "/icons/0123abcd.png": "0123abcd"}
	for img, name := range want {
		rows := iconRowsByURL(t, r, img)
		if len(rows) != 1 || rows[0].name != name || rows[0].cat != "uploads" {
			t.Errorf("%s: rows %+v, want one named %q in uploads", img, rows, name)
		}
	}
	// Idempotent: a second run adds nothing.
	if n := r.adoptOrphanIcons(); n != 0 {
		t.Errorf("second run adopted %d", n)
	}
	var total int
	db.QueryRow(`SELECT COUNT(*) FROM icons WHERE is_preset = 0`).Scan(&total)
	if total != 3 {
		t.Errorf("user icons %d, want 3", total)
	}
	// Never deletes a file.
	for _, f := range []string{"a.png", "b.png", "0123abcd.png", "old.png.deleting", ".install-1.tmp"} {
		if _, err := os.Stat(filepath.Join(icons, f)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
	// "Where used" covers the adopted icons; the in-use protection holds.
	code, usage := getUsage(t, c)
	if code != 200 {
		t.Fatalf("usage: %d", code)
	}
	aID := iconRowsByURL(t, r, "/icons/a.png")[0].id
	if len(usage.Icons[aID]) != 5 {
		t.Errorf("a.png used in %d places, want 5: %v", len(usage.Icons[aID]), usage.Icons[aID])
	}
	if code, _ := c.do("DELETE", "/api/icons/"+aID, nil); code != 409 {
		t.Errorf("deleting an adopted icon in use: %d, want 409", code)
	}
}

func TestAdoptOrphanIconsAtStart(t *testing.T) {
	dir := t.TempDir()
	icons := filepath.Join(dir, "icons")
	os.MkdirAll(icons, 0o755)
	os.WriteFile(filepath.Join(icons, "feedface.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), 0o644)
	r, _, _ := setupTestRouterInDir(t, dir)
	rows := iconRowsByURL(t, r, "/icons/feedface.svg")
	if len(rows) != 1 || rows[0].name != "feedface" || rows[0].cat != "uploads" {
		t.Errorf("start-up adoption: %+v", rows)
	}
}

func TestAdoptOrphanIconsUnreadableFileIsANotice(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads any file")
	}
	dir := t.TempDir()
	r, h, _ := setupTestRouterInDir(t, dir)
	c := newClient(t, h)
	icons := filepath.Join(dir, "icons")
	os.MkdirAll(icons, 0o755)
	bad := filepath.Join(icons, "cafe.png")
	if err := os.WriteFile(bad, pngBytes(t), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(bad, 0o644) })
	os.WriteFile(filepath.Join(icons, "empty.png"), nil, 0o644)

	if n := r.adoptOrphanIcons(); n != 0 {
		t.Errorf("adopted %d, want 0", n)
	}
	noticeText := func() string {
		code, body := c.do("GET", "/api/config", nil)
		if code != 200 {
			t.Fatalf("config: %d", code)
		}
		ns, _ := body["notices"].([]any)
		for _, n := range ns {
			m, _ := n.(map[string]any)
			if m["id"] == "icon-adopt-failed" {
				if m["sticky"] != true || m["level"] != "warning" {
					t.Errorf("notice not a sticky warning: %v", m)
				}
				s, _ := m["text"].(string)
				return s
			}
		}
		return ""
	}
	text := noticeText()
	if !strings.Contains(text, "cafe.png (it can't be read") || !strings.Contains(text, "empty.png (it can't be read: the file is empty)") {
		t.Errorf("notice: %q", text)
	}
	// The file is still there, and once readable the next load adopts it and the notice goes.
	os.Chmod(bad, 0o644)
	os.Remove(filepath.Join(icons, "empty.png"))
	if text := noticeText(); text != "" {
		t.Errorf("notice after the fix: %q", text)
	}
	if rows := iconRowsByURL(t, r, "/icons/cafe.png"); len(rows) != 1 {
		t.Errorf("adopted after the fix: %+v", rows)
	}
}

func TestImportedIconFilesJoinTheLibrary(t *testing.T) {
	dir := t.TempDir()
	r, h, _ := setupTestRouterInDir(t, dir)
	c := newClient(t, h)
	png := base64.StdEncoding.EncodeToString(pngBytes(t))
	v2 := map[string]any{
		"dashboards": []any{map[string]any{
			"id": "imp", "name": "Imported", "path": "/imported",
			"tabs": []any{map[string]any{
				"id": "imptab", "name": "Main", "order": 0,
				"groups": []any{map[string]any{"id": "g1", "name": "G", "entries": []any{
					map[string]any{"id": "e1", "name": "Grafana", "url": "http://g.invalid", "iconUrl": "/icons/beefcafe.png"},
				}}},
			}},
		}},
		"assets": map[string]any{
			"/icons/beefcafe.png": map[string]any{"contentType": "image/png", "data": png},
		},
	}
	b, _ := json.Marshal(v2)
	code, resp := c.importFile(b)
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	rows := iconRowsByURL(t, r, "/icons/beefcafe.png")
	if len(rows) != 1 || rows[0].name != "Grafana" || rows[0].cat != "uploads" {
		t.Errorf("imported icon in the library: %+v", rows)
	}
	if resp["iconsAdded"] != 1.0 || !strings.Contains(resp["message"].(string), "Added 1 icon(s) to Settings › Icons") {
		t.Errorf("answer: iconsAdded %v message %q", resp["iconsAdded"], resp["message"])
	}
}
