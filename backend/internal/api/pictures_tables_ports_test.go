package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// The behaviour the old code's icon and background tests checked, on the tables (the only handlers
// of these routes now): From address's Preview and its refusals, the category Add goes into, a found icon's words,
// where used that can't be read, an upload's name from its file, Delete of one that's gone, background categories
// and a category's icon.

func pngBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{255, 0, 0, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func solidPNG(t *testing.T, c color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for x := 0; x < 16; x++ {
		for y := 0; y < 16; y++ {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// pictureSite is a made-up site on 127.0.0.1 with a picture, pages that aren't pictures, one too big, redirects and
// a redirect to a blocked address.
func pictureSite(t *testing.T, pic []byte) *httptest.Server {
	t.Helper()
	big := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, settings.MB+10)...)
	mux := http.NewServeMux()
	mux.HandleFunc("/logo.png", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pic)
	})
	// A picture sent with a wrong type: its bytes decide.
	mux.HandleFunc("/mislabelled", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(pic)
	})
	mux.HandleFunc("/logo.svg", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 2 2"><circle r="1"/></svg>`))
	})
	mux.HandleFunc("/page", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<!doctype html><html><head><title>Gallery</title></head><body><img src=/logo.png></body></html>"))
	})
	mux.HandleFunc("/data.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"a":1}`))
	})
	mux.HandleFunc("/huge.png", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(big)
	})
	mux.HandleFunc("/missing.png", func(w http.ResponseWriter, _ *http.Request) {
		http.NotFound(w, nil)
	})
	mux.HandleFunc("/moved", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/logo.png", http.StatusFound)
	})
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/loop", http.StatusFound)
	})
	mux.HandleFunc("/to-metadata", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/icon.png", http.StatusFound)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func setUploadLimit(t *testing.T, r *Router, key string, n int) {
	t.Helper()
	if _, err := r.settings.Set(context.Background(), key, strconv.Itoa(n)); err != nil {
		t.Fatal(err)
	}
}

// Preview fetches the picture and stores nothing; each refusal says what happened and what to do; then Add keeps it.
func TestTablesFromAddressPreview(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	setUploadLimit(t, r, settings.KeyUploadMaxBytesIcon, settings.MB)
	setUploadLimit(t, r, settings.KeyUploadMaxBytesBackground, settings.MB)
	srv := pictureSite(t, solidPNG(t, color.RGBA{10, 120, 200, 255}))
	files := func() int { return tableCount(t, db, `SELECT count(*) FROM picture_files`) }
	before := files()

	for _, route := range []string{"/api/icons/from-address", "/api/backgrounds/from-address"} {
		for _, path := range []string{"/logo.png", "/mislabelled", "/moved"} {
			code, prev := send(t, h, http.MethodPost, route, map[string]any{"url": srv.URL + path}, session, csrf)
			if data, _ := prev["dataUrl"].(string); code != http.StatusOK || !strings.HasPrefix(data, "data:image/png;base64,") {
				t.Fatalf("%s %s preview: %d %v", route, path, code, prev)
			}
		}
	}
	if n := files(); n != before {
		t.Fatalf("a preview stored %d pictures; only Add stores", n-before)
	}

	for _, tc := range []struct {
		route, url string
		code       int
		want       []string
	}{
		{"/api/icons/from-address", "/page", 400, []string{"didn't return a picture (it returned a web page)", "Copy image address"}},
		{"/api/icons/from-address", "/data.json", 400, []string{"didn't return a picture (it returned application/json)"}},
		{"/api/icons/from-address", "/huge.png", 413, []string{"larger than the largest icon file allowed (1 MB)", "Settings › Global settings › Uploads"}},
		{"/api/icons/from-address", "/missing.png", 400, []string{"HTTP 404 Not Found"}},
		{"/api/icons/from-address", "/loop", 400, []string{"it kept sending HOPS on to another page, too many times"}},
		{"/api/icons/from-address", "/to-metadata", 400, []string{sentOnFromAddress}},
		{"/api/backgrounds/from-address", "/logo.svg", 400, []string{"That background can't be used"}},
		{"/api/backgrounds/from-address", "/huge.png", 413, []string{"larger than the largest background", "Settings › Global settings › Uploads"}},
		{"/api/backgrounds/from-address", "/to-metadata", 400, []string{sentOnFromAddress}},
	} {
		code, b := send(t, h, http.MethodPost, tc.route, map[string]any{"url": srv.URL + tc.url}, session, csrf)
		msg, _ := b["error"].(string)
		if code != tc.code {
			t.Errorf("%s %s: %d %v, want %d", tc.route, tc.url, code, b, tc.code)
		}
		for _, w := range tc.want {
			if !strings.Contains(msg, w) {
				t.Errorf("%s %s: %q lacks %q", tc.route, tc.url, msg, w)
			}
		}
	}
	// Task 5.A4c: a redirect to a refused kind of address says the address sent HOPS on (above), never that the typed
	// address is that kind; an address that is itself that kind keeps its words.
	for _, route := range []string{"/api/icons/from-address", "/api/backgrounds/from-address"} {
		code, b := send(t, h, http.MethodPost, route, map[string]any{"url": "http://169.254.169.254/latest/meta-data/icon.png"}, session, csrf)
		if msg, _ := b["error"].(string); code != 400 || msg != "Couldn't get the picture from that address: HOPS does not connect "+
			"to that kind of address. Check the address, or save the picture and upload it instead." {
			t.Errorf("%s, a refused address typed itself: %d %v", route, code, b)
		}
		_, b = send(t, h, http.MethodPost, route, map[string]any{"url": srv.URL + "/to-metadata"}, session, csrf)
		if msg, _ := b["error"].(string); strings.Contains(msg, "HOPS does not connect to that kind of address") || strings.Contains(msg, "Check the address") {
			t.Errorf("%s, a redirect to a refused address blames the typed address: %q", route, msg)
		}
	}
	for _, bad := range []string{"", "ftp://example.invalid/x.png", "logo.png", "file:///etc/passwd"} {
		code, b := send(t, h, http.MethodPost, "/api/icons/from-address", map[string]any{"url": bad}, session, csrf)
		if msg, _ := b["error"].(string); code != 400 || !strings.Contains(msg, "starting with http:// or https://") {
			t.Errorf("%q: %d %v", bad, code, b)
		}
	}
	code, prev := send(t, h, http.MethodPost, "/api/icons/from-address", map[string]any{"url": srv.URL + "/logo.svg"}, session, csrf)
	if data, _ := prev["dataUrl"].(string); code != http.StatusOK || !strings.HasPrefix(data, "data:image/svg+xml") {
		t.Fatalf("an SVG icon's preview: %d %v", code, prev)
	}
	if n := files(); n != before {
		t.Fatalf("a refused preview stored %d pictures", n-before)
	}
	_, prev = send(t, h, http.MethodPost, "/api/icons/from-address", map[string]any{"url": srv.URL + "/logo.png"}, session, csrf)
	if code, saved := send(t, h, http.MethodPost, "/api/icons/from-address", map[string]any{"dataUrl": prev["dataUrl"], "name": "Logo"}, session, csrf); code != http.StatusOK || saved["reused"] != false {
		t.Fatalf("Add after the preview: %d %v", code, saved)
	}
}

// Add goes into the category sent; one that's gone is refused and nothing is stored.
func TestTablesFromAddressCategory(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(solidPNG(t, color.RGBA{1, 2, 3, 255}))
	before := tableCount(t, db, `SELECT count(*) FROM picture_files`)
	for _, route := range []string{"/api/icons/from-address", "/api/backgrounds/from-address"} {
		code, b := send(t, h, http.MethodPost, route, map[string]any{"dataUrl": dataURL, "name": "Gone", "category": "yours:99999"}, session, csrf)
		if msg, _ := b["error"].(string); code != http.StatusBadRequest || msg == "" {
			t.Errorf("%s into a category that's gone: %d %v", route, code, b)
		}
	}
	if n := tableCount(t, db, `SELECT count(*) FROM picture_files`); n != before {
		t.Fatalf("a refused Add stored %d pictures", n-before)
	}
	_, cat := send(t, h, http.MethodPost, "/api/backgrounds/categories", map[string]any{"name": "Holidays"}, session, csrf)
	ref, _ := cat["ref"].(string)
	code, b := send(t, h, http.MethodPost, "/api/backgrounds/from-address", map[string]any{"dataUrl": dataURL, "name": "Beach", "category": ref}, session, csrf)
	if code != http.StatusOK || tableCount(t, db, `SELECT count(*) FROM backgrounds WHERE id = ? AND category_id = ?`,
		strings.TrimPrefix(entryOf(t, b)["ref"].(string), "yours:"), strings.TrimPrefix(ref, "yours:")) != 1 {
		t.Fatalf("Add into the category sent: %d %v (category %v)", code, b, cat)
	}
}

// A found icon HOPS can't use is refused in words, never the decoder's.
func TestTablesFoundIconWords(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	garbage := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\nnot really"))
	for _, d := range []string{"data:text/html;base64,PGI+eDwvYj4=", garbage, "https://example.invalid/x.png"} {
		code, b := send(t, h, http.MethodPost, "/api/icons/found", map[string]any{"dataUrl": d, "name": "Odd"}, session, csrf)
		msg, _ := b["error"].(string)
		if code != http.StatusBadRequest || msg == "" || strings.Contains(msg, "image:") || strings.Contains(msg, "unknown format") {
			t.Errorf("%.30s: %d %q", d, code, msg)
		}
	}
}

// Where used that can't be read is a failure in words, never "not used".
func TestTablesUsageThatCantBeReadIsAFailure(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, _ := loginTestUserWithCSRF(t, h)
	mustExecT(t, db, `ALTER TABLE items RENAME TO items_gone`)
	for _, route := range []string{"/api/icons/usage", "/api/backgrounds/usage"} {
		code, b, _ := getJSON(t, h, route, session)
		if msg, _ := b["error"].(string); code != http.StatusInternalServerError || !strings.HasPrefix(msg, "Couldn't") || b["uses"] != nil {
			t.Errorf("%s: %d %v", route, code, b)
		}
	}
}

// An upload with no name is named after its file; Delete of one that's gone says so; your backgrounds carry their
// size in the list.
func TestTablesUploadNameDeleteGoneAndSizes(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	code, up := uploadTo(t, h, "/api/icons/upload", "grafana-logo.png", "image/png", pngBytes(t), nil, session, csrf)
	if code != http.StatusOK || entryOf(t, up)["name"] != "grafana-logo" {
		t.Fatalf("an upload with no name: %d %v", code, up)
	}
	if code, b := send(t, h, http.MethodDelete, "/api/icons/yours:99999", nil, session, csrf); code != http.StatusBadRequest || !strings.Contains(b["error"].(string), "isn't there any more") {
		t.Fatalf("Delete of an icon that's gone: %d %v", code, b)
	}
	if code, b := uploadTo(t, h, "/api/backgrounds", "sea.png", "image/png", solidPNG(t, color.RGBA{0, 90, 160, 255}), map[string]string{"name": "Sea"}, session, csrf); code != http.StatusOK {
		t.Fatalf("background upload: %d %v", code, b)
	}
	code, list, _ := getJSON(t, h, "/api/backgrounds?source=yours", session)
	rows, _ := list["rows"].([]any)
	if code != http.StatusOK || len(rows) != 1 {
		t.Fatalf("your backgrounds: %d %v", code, list)
	}
	row := rows[0].(map[string]any)
	for _, k := range []string{"width", "height", "bytes"} {
		if n, _ := row[k].(float64); n <= 0 {
			t.Errorf("your background's %s: %v", k, row)
		}
	}
}

// Background categories: "Uploads" is HOPS's own name; one that holds a background isn't deleted without somewhere
// to move it; a category's icon is one HOPS has or one of yours, kept by a rename and cleared by "none".
func TestTablesBackgroundCategoriesAndCategoryIcons(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	if code, b := send(t, h, http.MethodPost, "/api/backgrounds/categories", map[string]any{"name": "uploads"}, session, csrf); code != http.StatusBadRequest ||
		!strings.Contains(b["error"].(string), "already a category called") {
		t.Fatalf(`a background category called "uploads": %d %v`, code, b)
	}
	for _, route := range []string{"/api/icon-categories", "/api/backgrounds/categories"} {
		for i, icon := range []string{"plex", "javascript:alert(1)", "https://example.invalid/x.png", "not an icon", "yours:99999"} {
			code, b := send(t, h, http.MethodPost, route, map[string]any{"name": "Odd " + strconv.Itoa(i), "icon": icon}, session, csrf)
			if msg, _ := b["error"].(string); code != http.StatusBadRequest || msg == "" {
				t.Errorf("%s with icon %q: %d %v", route, icon, code, b)
			}
		}
	}
	_, pic := uploadTo(t, h, "/api/icons/upload", "cat.png", "image/png", pngBytes(t), map[string]string{"name": "Cat"}, session, csrf)
	picRef := entryOf(t, pic)["ref"].(string)
	code, cat := send(t, h, http.MethodPost, "/api/backgrounds/categories", map[string]any{"name": "Pets", "icon": picRef}, session, csrf)
	if code != http.StatusOK {
		t.Fatalf("a background category with an icon of yours: %d %v", code, cat)
	}
	ref := cat["ref"].(string)
	if code, b := send(t, h, http.MethodPut, "/api/backgrounds/categories/"+ref, map[string]any{"name": "Animals"}, session, csrf); code != http.StatusOK {
		t.Fatalf("rename: %d %v", code, b)
	}
	listed := func() map[string]any {
		_, list, _ := getJSON(t, h, "/api/backgrounds/categories", session)
		cats, _ := list["categories"].([]any)
		for _, c := range cats {
			if m := c.(map[string]any); m["ref"] == ref {
				return m
			}
		}
		t.Fatalf("%s not listed: %v", ref, list)
		return nil
	}
	if c := listed(); c["name"] != "Animals" || c["noIcon"] == true || fmt.Sprint(c["icon"].(map[string]any)["ref"]) != picRef {
		t.Fatalf("a rename kept the icon? %v", c)
	}
	if code, b := send(t, h, http.MethodPut, "/api/backgrounds/categories/"+ref, map[string]any{"icon": "none"}, session, csrf); code != http.StatusOK {
		t.Fatalf("clear the icon: %d %v", code, b)
	}
	if c := listed(); c["noIcon"] != true {
		t.Fatalf(`"none" left an icon: %v`, c)
	}
	if code, b := uploadTo(t, h, "/api/backgrounds", "dog.png", "image/png", solidPNG(t, color.RGBA{200, 10, 10, 255}), map[string]string{"name": "Dog", "category": ref}, session, csrf); code != http.StatusOK {
		t.Fatalf("upload into it: %d %v", code, b)
	}
	if code, b := send(t, h, http.MethodDelete, "/api/backgrounds/categories/"+ref, nil, session, csrf); code != http.StatusConflict ||
		b["inCategory"] != float64(1) || !strings.Contains(b["error"].(string), "1 background") {
		t.Fatalf("delete with a background in it, nowhere to move: %d %v", code, b)
	}
}

// On the tables (phase 3.9 b12x): an icon an older file brings in with no name of its own is named after the tile
// that uses it ("Grafana", as the old import named it; never its file name "beefcafe"), in Uploads in Settings ›
// Icons, and the result counts it. The upgrade keeps the same rule: store
// TestUpgradeNamesAnUnnamedIconFileAfterTheTileUsingIt.
func TestImportedIconFilesJoinTheLibrary(t *testing.T) {
	_, h, storeDB := tablesInstall(t, "v2_basic.v31.json")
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
	var name, cat string
	err := storeDB.QueryRow(`SELECT i.name, COALESCE(c.name, '') FROM icons i LEFT JOIN icon_categories c ON c.id = i.category_id
		WHERE i.picture_sha256 IS NOT NULL`).Scan(&name, &cat)
	if err != nil {
		t.Fatalf("the imported icon in the library: %v", err)
	}
	if name != "Grafana" || cat != "" {
		t.Errorf("imported icon: name %q category %q, want Grafana in Uploads (no category of yours)", name, cat)
	}
	if !strings.Contains(resp["message"].(string), "The import also added 1 picture from the file: 1 icon, to Uploads in Settings › Icons.") {
		t.Errorf("answer: message %q", resp["message"])
	}
}

// sentOnFromAddress: From address's words for a picture address that sent HOPS on to a kind of address HOPS never
// connects to (Task 5.A4c).
const sentOnFromAddress = "Couldn't get the picture from that address: it sent HOPS on to a kind of address HOPS " +
	"never connects to, for safety. Save the picture and upload it instead."
