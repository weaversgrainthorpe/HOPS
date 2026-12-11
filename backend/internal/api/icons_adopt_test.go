package api

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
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

	if n := len(r.adoptOrphanIcons()); n != 3 {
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
	if n := len(r.adoptOrphanIcons()); n != 0 {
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

	if n := len(r.adoptOrphanIcons()); n != 0 {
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
	// The place in words, as the Old files list says it; the server's path is for HOPS's log only (review M3, R29).
	const lead = "HOPS couldn't add 2 icon files in the folder icons in HOPS's data folder to Settings › Icons: "
	const tail = ". Tiles that use them may show no icon. Check that HOPS can use its data folder (About HOPS, ⓘ in the " +
		"top bar, shows where). HOPS tries again when the files change."
	if !strings.HasPrefix(text, lead) || !strings.HasSuffix(text, tail) || strings.Contains(text, dir) {
		t.Errorf("notice's words: %q\nwant %q … %q, with no path", text, lead, tail)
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
	if resp["iconsAdded"] != 1.0 || !strings.Contains(resp["message"].(string), "The import also added 1 picture from the file: 1 icon, to Uploads in Settings › Icons.") {
		t.Errorf("answer: iconsAdded %v message %q", resp["iconsAdded"], resp["message"])
	}
}

// Fix round 1 (M2): files a system or file share leaves in any folder, and
// other non-icon files nothing uses, are left alone without a notice.
func TestAdoptLeavesOSFilesAndUnusedNonIconsAlone(t *testing.T) {
	dir := t.TempDir()
	r, h, db := setupTestRouterInDir(t, dir)
	c := newClient(t, h)
	icons := filepath.Join(dir, "icons")
	os.MkdirAll(filepath.Join(icons, "sub"), 0o755)
	for _, f := range []string{".DS_Store", "._a.png", "Thumbs.db", "desktop.ini", "notes.txt"} {
		os.WriteFile(filepath.Join(icons, f), []byte("x"), 0o644)
	}
	if n := len(r.adoptOrphanIcons()); n != 0 {
		t.Errorf("adopted %d", n)
	}
	var total int
	db.QueryRow(`SELECT COUNT(*) FROM icons WHERE is_preset = 0`).Scan(&total)
	if total != 0 {
		t.Errorf("rows %d", total)
	}
	if r.iconAdopt.any() {
		files, _, folder, _ := r.iconAdopt.snapshot()
		t.Errorf("a notice for files that are not icons: %v %q", files, folder)
	}
	code, body := c.do("GET", "/api/config", nil)
	if code != 200 {
		t.Fatal(code)
	}
	if strings.Contains(fmt.Sprint(body["notices"]), "icon-adopt-failed") {
		t.Errorf("notice shown: %v", body["notices"])
	}
}

// M4: an unreadable icons folder is said as the folder, not as a file.
func TestAdoptUnreadableFolderIsANoticeAboutTheFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads any folder")
	}
	dir := t.TempDir()
	r, h, _ := setupTestRouterInDir(t, dir)
	c := newClient(t, h)
	icons := filepath.Join(dir, "icons")
	os.MkdirAll(icons, 0o755)
	os.WriteFile(filepath.Join(icons, "abcd.png"), pngBytes(t), 0o644)
	os.Chmod(icons, 0o000)
	t.Cleanup(func() { os.Chmod(icons, 0o755) })
	r.adoptOrphanIcons()
	_, body := c.do("GET", "/api/config", nil)
	var text string
	for _, n := range body["notices"].([]any) {
		if m := n.(map[string]any); m["id"] == "icon-adopt-failed" {
			text = m["text"].(string)
		}
	}
	// The place in words, as the Old files list says it; the server's path is for HOPS's log only (review M3, R29).
	const lead = "HOPS couldn't look in the folder icons in HOPS's data folder for icon files to add to Settings › Icons: " +
		"the folder can't be read"
	const tail = ". Some of your icons may be missing from that list. Check that HOPS can use its data folder (About HOPS, ⓘ " +
		"in the top bar, shows where). HOPS tries again each time this page loads."
	if !strings.HasPrefix(text, lead) || !strings.HasSuffix(text, tail) || strings.Contains(text, dir) || strings.Contains(text, "1 icon file") {
		t.Errorf("notice: %q\nwant %q … %q, with no path", text, lead, tail)
	}
	// Fixed: the next load adds the file and the notice goes.
	os.Chmod(icons, 0o755)
	_, body = c.do("GET", "/api/config", nil)
	if strings.Contains(fmt.Sprint(body["notices"]), "icon-adopt-failed") {
		t.Errorf("notice after the fix: %v", body["notices"])
	}
	if rows := iconRowsByURL(t, r, "/icons/abcd.png"); len(rows) != 1 {
		t.Errorf("adopted after the fix: %+v", rows)
	}
}

func importWithIcon(t *testing.T, c *apiClient, file, tileName string) (int, map[string]any) {
	t.Helper()
	v2 := map[string]any{
		"dashboards": []any{map[string]any{
			"id": "imp-" + file, "name": "Imported " + file, "path": "/imported-" + strings.TrimSuffix(file, ".png"),
			"tabs": []any{map[string]any{
				"id": "imptab-" + file, "name": "Main", "order": 0,
				"groups": []any{map[string]any{"id": "g-" + file, "name": "G", "entries": []any{
					map[string]any{"id": "e-" + file, "name": tileName, "url": "http://g.invalid", "iconUrl": "/icons/" + file},
				}}},
			}},
		}},
		"assets": map[string]any{
			"/icons/" + file: map[string]any{"contentType": "image/png", "data": base64.StdEncoding.EncodeToString(pngBytes(t))},
		},
	}
	b, _ := json.Marshal(v2)
	return c.importFile(b)
}

// M3: iconsAdded counts only the import's own icons.
func TestImportCountsOnlyItsOwnIcons(t *testing.T) {
	dir := t.TempDir()
	_, h, _ := setupTestRouterInDir(t, dir)
	c := newClient(t, h)
	os.MkdirAll(filepath.Join(dir, "icons"), 0o755)
	os.WriteFile(filepath.Join(dir, "icons", "0ther0.png"), pngBytes(t), 0o644) // arrives after start
	code, resp := importWithIcon(t, c, "a1a1a1.png", "Grafana")
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	if resp["iconsAdded"] != 1.0 {
		t.Errorf("iconsAdded %v, want 1 (the other file is not this import's)", resp["iconsAdded"])
	}
}

// M3: an import that isn't saved removes the pictures it wrote; nothing is adopted.
func TestImportNotSavedRemovesItsPictures(t *testing.T) {
	dir := t.TempDir()
	r, h, db := setupTestRouterInDir(t, dir)
	c := newClient(t, h)
	for _, q := range []string{
		`CREATE TRIGGER no_insert BEFORE INSERT ON config BEGIN SELECT RAISE(ABORT, 'synthetic save failure'); END`,
		`CREATE TRIGGER no_update BEFORE UPDATE ON config BEGIN SELECT RAISE(ABORT, 'synthetic save failure'); END`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	code, resp := importWithIcon(t, c, "b2b2b2.png", "Grafana")
	if code == 200 || !strings.HasPrefix(fmt.Sprint(resp["error"]), "Not saved") || strings.Contains(fmt.Sprint(resp["error"]), "synthetic save failure") {
		t.Fatalf("want the save to fail after the pictures were written: %d %v", code, resp)
	}
	if _, err := os.Stat(filepath.Join(dir, "icons", "b2b2b2.png")); !os.IsNotExist(err) {
		t.Errorf("the picture of an import that wasn't saved is still there: %v", err)
	}
	if rows := iconRowsByURL(t, r, "/icons/b2b2b2.png"); len(rows) != 0 {
		t.Errorf("rows %+v", rows)
	}
}
