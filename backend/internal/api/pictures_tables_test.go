package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"image/color"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Phase 3.4: Settings › Icons, Settings › Backgrounds and the pickers read and write the tables.

// uploadTo sends file as an upload to path (multipart: file, and the fields), signed in.
func uploadTo(t *testing.T, h http.Handler, path, filename, contentType string, data []byte, fields map[string]string, session, csrf string) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	part, err := mw.CreatePart(map[string][]string{
		"Content-Disposition": {`form-data; name="file"; filename="` + filename + `"`},
		"Content-Type":        {contentType},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(data)
	_ = mw.Close()
	req := authedRequest(http.MethodPost, path, &buf, session, csrf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func tableCount(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func entryOf(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	e, ok := body["entry"].(map[string]any)
	if !ok {
		t.Fatalf("no entry in %v", body)
	}
	return e
}

// The one list, from the tables, for the admin only; its query is the toolbar's.
func TestTablesIconsList(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	if code, _, _ := getJSON(t, h, "/api/icons", ""); code != http.StatusUnauthorized {
		t.Fatalf("a visitor read the icon list: %d", code)
	}
	session, _ := loginTestUserWithCSRF(t, h)
	code, body, _ := getJSON(t, h, "/api/icons?source=mdi&q=account&size=5", session)
	rows, _ := body["rows"].([]any)
	if code != http.StatusOK || len(rows) == 0 || len(rows) > 5 || body["total"] == nil {
		t.Fatalf("the list: %d %v", code, body)
	}
	row := rows[0].(map[string]any)
	if row["builtIn"] != true || !strings.HasPrefix(entryOf(t, row)["ref"].(string), "mdi:account") {
		t.Fatalf("a row: %v", row)
	}
	if code, body, _ := getJSON(t, h, "/api/icons?sort=random", session); code != http.StatusBadRequest || body["error"] == "" {
		t.Fatalf("an unknown sort: %d %v", code, body)
	}
}

// An upload goes through the door: into Uploads, tagged Uploaded; the same picture again is no second copy, and
// the answer names the entry HOPS used.
func TestTablesIconUploadAlreadyThere(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	before := tableCount(t, db, `SELECT count(*) FROM icons WHERE picture_sha256 IS NOT NULL`)
	png := pngBytes(t)
	code, body := uploadTo(t, h, "/api/icons/upload", "lab.png", "image/png", png, map[string]string{"name": "Lab"}, session, csrf)
	if code != http.StatusOK || body["reused"] != false {
		t.Fatalf("upload: %d %v", code, body)
	}
	e := entryOf(t, body)
	if !strings.HasPrefix(e["ref"].(string), "yours:") || e["name"] != "Lab" || !strings.HasPrefix(e["address"].(string), "/pictures/") {
		t.Fatalf("the entry: %v", e)
	}
	code, again := uploadTo(t, h, "/api/icons/upload", "other.png", "image/png", png, map[string]string{"name": "Other"}, session, csrf)
	if code != http.StatusOK || again["reused"] != true || !strings.Contains(again["notice"].(string), `"Lab"`) ||
		entryOf(t, again)["ref"] != e["ref"] {
		t.Fatalf("the same picture again: %d %v", code, again)
	}
	if n := tableCount(t, db, `SELECT count(*) FROM icons WHERE picture_sha256 IS NOT NULL`); n != before+1 {
		t.Fatalf("%d icons of yours, want %d", n, before+1)
	}
	if n := tableCount(t, db, `SELECT count(*) FROM icons i JOIN icon_categories c ON c.id = i.category_id WHERE c.builtin_key = 'uploads' AND i.added_by = 'upload'`); n != 1 {
		t.Fatalf("%d in Uploads tagged Uploaded", n)
	}
}

// Too big, not a picture, an SVG that can't be read: refused in one plain sentence, nothing stored.
func TestTablesIconUploadRefusals(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	before := tableCount(t, db, `SELECT count(*) FROM picture_files`)
	for name, c := range map[string]struct {
		file, ct string
		data     []byte
		says     string
	}{
		"not a picture":  {"notes.png", "image/png", []byte("just some words"), "picture"},
		"unreadable svg": {"cut.svg", "image/svg+xml", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><rect`), "SVG"},
	} {
		code, body := uploadTo(t, h, "/api/icons/upload", c.file, c.ct, c.data, map[string]string{"name": "N"}, session, csrf)
		words, _ := body["error"].(string)
		if code != http.StatusBadRequest || !strings.Contains(words, c.says) || strings.Count(words, ". ") > 1 {
			t.Errorf("%s: %d %q", name, code, words)
		}
	}
	if _, err := r.settings.Set(context.Background(), settings.KeyUploadMaxBytesIcon, "1048576"); err != nil {
		t.Fatal(err)
	}
	big := append(pngBytes(t), bytes.Repeat([]byte{0}, 1<<20)...)
	code, body := uploadTo(t, h, "/api/icons/upload", "big.png", "image/png", big, nil, session, csrf)
	if code != http.StatusRequestEntityTooLarge || !strings.Contains(body["error"].(string), "the largest icon file allowed") {
		t.Fatalf("too big: %d %v", code, body)
	}
	if n := tableCount(t, db, `SELECT count(*) FROM picture_files`); n != before {
		t.Fatalf("a refused upload stored a picture: %d, was %d", n, before)
	}
}

// Edit… renames and moves; a category that has gone is refused naming it. Delete of one in use is the question
// naming where; Delete anyway leaves no picture where it was and says how many it changed.
func TestTablesIconEditUsageAndDelete(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	code, body := uploadTo(t, h, "/api/icons/upload", "lab.png", "image/png", pngBytes(t), map[string]string{"name": "Lab"}, session, csrf)
	if code != http.StatusOK {
		t.Fatal(code, body)
	}
	ref := entryOf(t, body)["ref"].(string)
	id := strings.TrimPrefix(ref, "yours:")
	if _, err := db.Exec(`UPDATE items SET icon_choice = 'icon', icon_id = ? WHERE id = (SELECT min(id) FROM items WHERE kind = 'link')`, id); err != nil {
		t.Fatal(err)
	}
	code, cat := send(t, h, http.MethodPost, "/api/icon-categories", map[string]any{"name": "Lab things"}, session, csrf)
	if code != http.StatusOK || !strings.HasPrefix(cat["ref"].(string), "yours:") {
		t.Fatalf("add category: %d %v", code, cat)
	}
	if code, b := send(t, h, http.MethodPut, "/api/icons/"+ref, map[string]any{"name": "Lab server", "category": cat["ref"]}, session, csrf); code != http.StatusOK {
		t.Fatalf("edit: %d %v", code, b)
	}
	if code, b := send(t, h, http.MethodPut, "/api/icons/mdi:account", map[string]any{"category": cat["ref"]}, session, csrf); code != http.StatusOK {
		t.Fatalf("move a built-in: %d %v", code, b)
	}
	code, list, _ := getJSON(t, h, "/api/icons?category="+cat["ref"].(string), session)
	if code != http.StatusOK || list["total"] != float64(2) {
		t.Fatalf("the category holds: %d %v", code, list)
	}
	code, gone := send(t, h, http.MethodPut, "/api/icons/"+ref, map[string]any{"name": "X", "category": "yours:99999", "categoryName": "Old shelf"}, session, csrf)
	if code != http.StatusBadRequest || !strings.Contains(gone["error"].(string), `"Old shelf"`) {
		t.Fatalf("a category that has gone: %d %v", code, gone)
	}

	code, usage, _ := getJSON(t, h, "/api/icons/usage", session)
	var places []any
	uses, _ := usage["uses"].([]any)
	for _, u := range uses {
		if m := u.(map[string]any); m["ref"] == ref {
			places, _ = m["places"].([]any)
		}
	}
	if code != http.StatusOK || len(places) != 1 || usage["fetchedAt"] == "" {
		t.Fatalf("usage: %d %v", code, usage)
	}
	place := places[0].(map[string]any)
	if place["kind"] != "tile" || place["dashboardId"] == "" || place["id"] == "" {
		t.Fatalf("the place: %v", place)
	}

	code, refused := send(t, h, http.MethodDelete, "/api/icons/"+ref, nil, session, csrf)
	listed, _ := refused["places"].([]any)
	if code != http.StatusConflict || len(listed) != 1 || !strings.Contains(refused["error"].(string), place["name"].(string)) {
		t.Fatalf("delete in use: %d %v", code, refused)
	}
	code, done := send(t, h, http.MethodDelete, "/api/icons/"+ref+"?clear=1", nil, session, csrf)
	if code != http.StatusOK || done["changed"] != float64(1) || !strings.Contains(done["message"].(string), "1 place") {
		t.Fatalf("delete anyway: %d %v", code, done)
	}
	// Task 5.A8b, W10: the icon named, what the place really shows (HOPS's plain icon), and "shows" for one place.
	if m := done["message"].(string); !strings.HasPrefix(m, `The icon "`) || !strings.HasSuffix(m, `was deleted; 1 place that used it now shows HOPS's plain icon.`) {
		t.Errorf("delete anyway's words: %q", m)
	}
	if n := tableCount(t, db, `SELECT count(*) FROM items WHERE icon_id = ?`, id); n != 0 {
		t.Fatalf("%d items still point at the deleted icon", n)
	}
	if code, b := send(t, h, http.MethodDelete, "/api/icons/mdi:account", nil, session, csrf); code != http.StatusBadRequest {
		t.Fatalf("delete a built-in: %d %v", code, b)
	}
}

// Task 6.1, R5-2: after "delete anyway" a tile shows HOPS's plain icon, and a folder or tab has no icon (nothing is
// chosen on any of them), so the answer says which.
func TestDeletingAnIconSaysWhatEachPlaceShows(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	ids := func(q string) (out []string) {
		rows, err := db.Query(q)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			out = append(out, id)
		}
		return out
	}
	tiles, folders, tabs := ids(`SELECT id FROM items WHERE kind = 'link' ORDER BY id`), ids(`SELECT id FROM items WHERE kind = 'folder' ORDER BY id`), ids(`SELECT id FROM tabs ORDER BY id`)
	if len(tiles) < 2 || len(folders) < 1 || len(tabs) < 1 {
		t.Fatalf("the fixture has %d tiles, %d folders, %d tabs", len(tiles), len(folders), len(tabs))
	}
	for i, c := range []struct {
		items []string
		tabs  []string
		want  string
	}{
		{tiles[:2], nil, `The icon "pic" was deleted; 2 places that used it now show HOPS's plain icon.`},
		{folders[:1], nil, `The icon "pic" was deleted; 1 place that used it now has no icon.`},
		{folders[:1], tabs[:1], `The icon "pic" was deleted; 2 places that used it now have no icon.`},
		{[]string{tiles[0], tiles[1], folders[0]}, tabs[:1], `The icon "pic" was deleted. Of the 4 places that used it, tiles now show HOPS's plain icon and the others have no icon.`},
	} {
		code, up := uploadTo(t, h, "/api/icons/upload", "pic.png", "image/png", solidPNG(t, color.RGBA{uint8(10 + i), 2, 3, 255}), map[string]string{"name": "pic"}, session, csrf)
		if code != http.StatusOK {
			t.Fatalf("upload: %d %v", code, up)
		}
		ref := entryOf(t, up)["ref"].(string)
		id := strings.TrimPrefix(ref, "yours:")
		for _, it := range c.items {
			mustExecAPI(t, db, `UPDATE items SET icon_choice = 'icon', icon_id = ? WHERE id = ?`, id, it)
		}
		for _, tb := range c.tabs {
			mustExecAPI(t, db, `UPDATE tabs SET icon_choice = 'icon', icon_id = ? WHERE id = ?`, id, tb)
		}
		code, done := send(t, h, http.MethodDelete, "/api/icons/"+ref+"?clear=1", nil, session, csrf)
		if code != http.StatusOK || done["message"] != c.want {
			t.Errorf("%d %q, want %q", code, done["message"], c.want)
		}
		for _, it := range append(append([]string{}, c.items...), c.tabs...) {
			if n := tableCount(t, db, `SELECT (SELECT count(*) FROM items WHERE id = ?1 AND icon_choice IS NOT NULL) + (SELECT count(*) FROM tabs WHERE id = ?1 AND icon_choice IS NOT NULL)`, it); n != 0 {
				t.Errorf("%s still has an icon chosen", it)
			}
		}
	}
}

// Icon categories through the store: the list with icons and counts, Edit… (name, icon), Delete moving what is
// in it.
func TestTablesIconCategories(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	code, list, _ := getJSON(t, h, "/api/icon-categories", session)
	cats, _ := list["categories"].([]any)
	if code != http.StatusOK || len(cats) < 18 || list["max"] == nil {
		t.Fatalf("categories: %d %v", code, list)
	}
	_, added := send(t, h, http.MethodPost, "/api/icon-categories", map[string]any{"name": "Shelf", "icon": "mdi:bookshelf"}, session, csrf)
	ref := added["ref"].(string)
	if code, b := send(t, h, http.MethodPut, "/api/icon-categories/"+ref, map[string]any{"name": "Top shelf", "icon": "none"}, session, csrf); code != http.StatusOK {
		t.Fatalf("edit: %d %v", code, b)
	}
	if code, b := send(t, h, http.MethodPost, "/api/icon-categories", map[string]any{"name": "top SHELF"}, session, csrf); code != http.StatusBadRequest ||
		!strings.Contains(b["error"].(string), "already") {
		t.Fatalf("a name taken: %d %v", code, b)
	}
	if code, b := send(t, h, http.MethodPut, "/api/icons/mdi:account", map[string]any{"category": ref}, session, csrf); code != http.StatusOK {
		t.Fatalf("move into it: %d %v", code, b)
	}
	// A category with something in it: 409 with how many, so the page asks where they go (Task 9.30, A30-1).
	if code, b := send(t, h, http.MethodDelete, "/api/icon-categories/"+ref, nil, session, csrf); code != http.StatusConflict || b["inCategory"] != float64(1) {
		t.Fatalf("delete with something in it, nowhere to move: %d %v", code, b)
	}
	code, del := send(t, h, http.MethodDelete, "/api/icon-categories/"+ref+"?moveTo=media", nil, session, csrf)
	if code != http.StatusOK || del["moved"] != float64(1) {
		t.Fatalf("delete moving: %d %v", code, del)
	}
	if code, b := send(t, h, http.MethodDelete, "/api/icon-categories/media", nil, session, csrf); code != http.StatusBadRequest || b["inCategory"] != nil {
		t.Fatalf("delete a built-in category: %d %v", code, b)
	}
}

// A found icon (the tile dialog's lookup, Add to HOPS) and From address's Add go through the door: yours:<id> and
// its entry, in Discovered and Uploads, tagged as how they came in; the same picture twice is one.
func TestTablesFoundAndFromAddressIcons(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes(t))
	code, found := send(t, h, http.MethodPost, "/api/icons/found", map[string]any{"dataUrl": dataURL, "name": "Router"}, session, csrf)
	if code != http.StatusOK || found["reused"] != false {
		t.Fatalf("found: %d %v", code, found)
	}
	ref := entryOf(t, found)["ref"].(string)
	if n := tableCount(t, db, `SELECT count(*) FROM icons i JOIN icon_categories c ON c.id = i.category_id
WHERE i.id = ? AND c.builtin_key = 'found' AND i.added_by = 'discovery'`, strings.TrimPrefix(ref, "yours:")); n != 1 {
		t.Fatal("a found icon isn't in Discovered, tagged Discovered")
	}
	code, again := send(t, h, http.MethodPost, "/api/icons/from-address", map[string]any{"dataUrl": dataURL, "name": "Again"}, session, csrf)
	if code != http.StatusOK || again["reused"] != true || entryOf(t, again)["ref"] != ref {
		t.Fatalf("from address, the same picture: %d %v", code, again)
	}
	svg := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><circle r="2"/></svg>`))
	code, addr := send(t, h, http.MethodPost, "/api/icons/from-address", map[string]any{"dataUrl": svg, "name": "Dot"}, session, csrf)
	if code != http.StatusOK || tableCount(t, db, `SELECT count(*) FROM icons WHERE id = ? AND added_by = 'address'`,
		strings.TrimPrefix(entryOf(t, addr)["ref"].(string), "yours:")) != 1 {
		t.Fatalf("from address: %d %v", code, addr)
	}
	if code, b := send(t, h, http.MethodPost, "/api/icons/found", map[string]any{"dataUrl": "data:image/png;base64,AAAA", "name": "Bad"}, session, csrf); code != http.StatusBadRequest || b["error"] == "" {
		t.Fatalf("a found icon that can't be read: %d %v", code, b)
	}
}

var _ = store.PictureAdded{}

// Backgrounds the same way: the one list, an upload into Uploads (the same picture twice is one, named), Edit…,
// where used, Delete's question and Delete anyway, and the categories through the store.
func TestTablesBackgrounds(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	if code, _, _ := getJSON(t, h, "/api/backgrounds", ""); code != http.StatusUnauthorized {
		t.Fatalf("a visitor read the background list: %d", code)
	}
	session, csrf := loginTestUserWithCSRF(t, h)
	code, list, _ := getJSON(t, h, "/api/backgrounds?source=builtin&size=3", session)
	if rows, _ := list["rows"].([]any); code != http.StatusOK || len(rows) != 3 {
		t.Fatalf("the list: %d %v", code, list)
	}
	png := pngBytes(t)
	code, up := uploadTo(t, h, "/api/backgrounds", "sea.png", "image/png", png, map[string]string{"name": "Sea"}, session, csrf)
	if code != http.StatusOK || up["reused"] != false {
		t.Fatalf("upload: %d %v", code, up)
	}
	ref := entryOf(t, up)["ref"].(string)
	code, again := uploadTo(t, h, "/api/backgrounds", "sea2.png", "image/png", png, nil, session, csrf)
	if code != http.StatusOK || again["reused"] != true || !strings.Contains(again["notice"].(string), `"Sea"`) {
		t.Fatalf("the same picture again: %d %v", code, again)
	}
	if n := tableCount(t, db, `SELECT count(*) FROM backgrounds b JOIN background_categories c ON c.id = b.category_id
WHERE c.builtin_key = 'uploaded' AND b.picture_sha256 IS NOT NULL`); n != 1 {
		t.Fatalf("%d backgrounds of yours in Uploads", n)
	}
	if code, b := uploadTo(t, h, "/api/backgrounds", "notes.png", "image/png", []byte("words"), nil, session, csrf); code != http.StatusBadRequest || b["error"] == "" {
		t.Fatalf("not a picture: %d %v", code, b)
	}
	id := strings.TrimPrefix(ref, "yours:")
	if _, err := db.Exec(`UPDATE background_choices SET kind = 'picture', picture_id = ? WHERE dashboard_id IS NOT NULL AND id = (SELECT min(id) FROM background_choices WHERE dashboard_id IS NOT NULL)`, id); err != nil {
		t.Fatal(err)
	}
	if tableCount(t, db, `SELECT count(*) FROM background_choices WHERE picture_id = ?`, id) == 0 {
		if _, err := db.Exec(`INSERT INTO background_choices (dashboard_id, kind, picture_id) VALUES ((SELECT min(id) FROM dashboards), 'picture', ?)`, id); err != nil {
			t.Fatal(err)
		}
	}
	code, cats, _ := getJSON(t, h, "/api/backgrounds/categories", session)
	if c, _ := cats["categories"].([]any); code != http.StatusOK || len(c) < 13 {
		t.Fatalf("categories: %d %v", code, cats)
	}
	_, added := send(t, h, http.MethodPost, "/api/backgrounds/categories", map[string]any{"name": "Seaside"}, session, csrf)
	cat, _ := added["ref"].(string)
	if code, b := send(t, h, http.MethodPut, "/api/backgrounds/"+ref, map[string]any{"name": "Sea view", "category": cat}, session, csrf); code != http.StatusOK {
		t.Fatalf("edit: %d %v", code, b)
	}
	if code, b := send(t, h, http.MethodPut, "/api/backgrounds/categories/"+cat, map[string]any{"name": "By the sea"}, session, csrf); code != http.StatusOK {
		t.Fatalf("rename the category: %d %v", code, b)
	}
	code, usage, _ := getJSON(t, h, "/api/backgrounds/usage", session)
	if uses, _ := usage["uses"].([]any); code != http.StatusOK || len(uses) == 0 {
		t.Fatalf("usage: %d %v", code, usage)
	}
	if code, b := send(t, h, http.MethodDelete, "/api/backgrounds/"+ref, nil, session, csrf); code != http.StatusConflict || b["places"] == nil {
		t.Fatalf("delete in use: %d %v", code, b)
	}
	code, done := send(t, h, http.MethodDelete, "/api/backgrounds/"+ref+"?clear=1", nil, session, csrf)
	if code != http.StatusOK || done["changed"] != float64(1) || !strings.Contains(done["message"].(string), "1 place that used it now shows what's behind") ||
		!strings.HasPrefix(done["message"].(string), `The background "`) {
		t.Fatalf("delete anyway: %d %v", code, done)
	}
	if n := tableCount(t, db, `SELECT count(*) FROM background_choices WHERE picture_id = ?`, id); n != 0 {
		t.Fatalf("%d choices still show the deleted background", n)
	}
	if code, b := send(t, h, http.MethodDelete, "/api/backgrounds/categories/"+cat, nil, session, csrf); code != http.StatusOK || b["moved"] != float64(0) {
		t.Fatalf("delete the empty category: %d %v", code, b)
	}
}

// Check database's pictures read the tables (phase 3.4): a picture of yours whose file has gone and a built-in this
// HOPS doesn't have are each listed, naming where they are used; nothing wider.
func TestTablesCheckDatabasePictures(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	_, up := uploadTo(t, h, "/api/icons/upload", "lab.png", "image/png", pngBytes(t), map[string]string{"name": "Lab"}, session, csrf)
	e := entryOf(t, up)
	if err := os.Remove(filepath.Join(r.config.DataDir, filepath.FromSlash(strings.TrimPrefix(e["address"].(string), "/")))); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO icons (builtin_key, added_at) VALUES ('mdi:zz-gone-from-hops', 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE tabs SET icon_choice = 'icon', icon_id = (SELECT id FROM icons WHERE builtin_key = 'mdi:zz-gone-from-hops')
WHERE id = (SELECT min(id) FROM tabs)`); err != nil {
		t.Fatal(err)
	}
	res, err := r.dbChecks().Run(context.Background(), false, dbcheck.CheckByButton)
	if err != nil {
		t.Fatal(err)
	}
	var missing, unknown bool
	for _, f := range res.Findings {
		text := strings.ToLower(f.Text)
		missing = missing || strings.Contains(text, `the icon "lab"`) && strings.Contains(text, "has gone")
		unknown = unknown || strings.Contains(text, "a built-in icon this release of hops doesn't have") && strings.Contains(text, "tab")
	}
	if !missing || !unknown || res.Outcome != dbcheck.CheckProblems {
		t.Fatalf("missing %v unknown %v: %+v", missing, unknown, res.Findings)
	}
}

// The list can be asked for the page that holds an entry (at=<ref>), for icons and backgrounds, and the type-ahead's
// order (sort=best) puts the exact set name first.
func TestTablesListAtAndBest(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	code, body, _ := getJSON(t, h, "/api/icons?size=10&at=mdi:server", session)
	at, _ := body["at"].(map[string]any)
	if code != http.StatusOK || at == nil || at["found"] != true || at["hidden"] == true || body["page"].(float64) < 2 {
		t.Fatalf("at mdi:server: %d page %v at %v", code, body["page"], at)
	}
	code, body, _ = getJSON(t, h, "/api/icons?source=yours&at=mdi:server", session)
	at, _ = body["at"].(map[string]any)
	if code != http.StatusOK || at == nil || at["hidden"] != true || at["categoryName"] == "" {
		t.Fatalf("at mdi:server, Source Yours: %d %v", code, at)
	}
	code, body, _ = getJSON(t, h, "/api/icons?q=mdi:ser&sort=best&size=8", session)
	rows, _ := body["rows"].([]any)
	if code != http.StatusOK || len(rows) == 0 || entryOf(t, rows[0].(map[string]any))["ref"] != "mdi:server" {
		t.Fatalf("type-ahead mdi:ser: %d %v", code, rows)
	}
	png := pngBytes(t)
	code, up := uploadTo(t, h, "/api/backgrounds", "sea.png", "image/png", png, map[string]string{"name": "Sea"}, session, csrf)
	if code != http.StatusOK {
		t.Fatalf("upload: %d %v", code, up)
	}
	ref := entryOf(t, up)["ref"].(string)
	code, body, _ = getJSON(t, h, "/api/backgrounds?size=1&at="+ref, session)
	at, _ = body["at"].(map[string]any)
	rows, _ = body["rows"].([]any)
	if code != http.StatusOK || at == nil || at["found"] != true || len(rows) != 1 || entryOf(t, rows[0].(map[string]any))["ref"] != ref {
		t.Fatalf("at a background: %d %v %v", code, at, rows)
	}
}
