package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Tests for the R3.4 review findings on the picture routes.

// shadePNG is a small PNG of its own (each shade different bytes), w×h pixels.
func shadePNG(t *testing.T, shade uint8, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{shade, 7, 9, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func errorSays(t *testing.T, what string, code int, body map[string]any, wantCode int, says string) {
	t.Helper()
	words, _ := body["error"].(string)
	if code != wantCode || !strings.Contains(words, says) {
		t.Errorf("%s: %d %q; want %d saying %q", what, code, words, wantCode, says)
	}
}

// M1: every name the picture routes take meets the one name rule: a typed one is refused in plain words, one
// HOPS makes from outside text (a tile's or page's name, a file's name) is tidied.
func TestTablesPictureNamesOneRule(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	long := strings.Repeat("n", 101)

	code, body := uploadTo(t, h, "/api/icons/upload", "a.png", "image/png", shadePNG(t, 1, 4, 4), map[string]string{"name": "two\nlines"}, session, csrf)
	errorSays(t, "upload, a line break", code, body, http.StatusBadRequest, "line break")
	code, body = uploadTo(t, h, "/api/backgrounds", "a.png", "image/png", shadePNG(t, 2, 4, 4), map[string]string{"name": long}, session, csrf)
	errorSays(t, "background upload, too long", code, body, http.StatusBadRequest, "too long")
	code, body = uploadTo(t, h, "/api/icons/upload", ".png", "image/png", shadePNG(t, 3, 4, 4), map[string]string{"tileName": "Plex\n‮Media"}, session, csrf)
	if code != http.StatusOK || entryOf(t, body)["name"] != "Plex Media" {
		t.Errorf("upload named from the tile: %d %v", code, body)
	}

	dataURL := func(s uint8) string {
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(shadePNG(t, s, 4, 4))
	}
	code, body = send(t, h, http.MethodPost, "/api/icons/found", map[string]any{"dataUrl": dataURL(4), "name": "Router‮\n box " + long}, session, csrf)
	if code != http.StatusOK {
		t.Fatalf("found icon: %d %v", code, body)
	}
	if n, _ := entryOf(t, body)["name"].(string); !strings.HasPrefix(n, "Router box n") || len([]rune(n)) != 100 {
		t.Errorf("found icon's name %q; want it tidied to one line of at most 100 characters", n)
	}
	code, body = send(t, h, http.MethodPost, "/api/icons/from-address", map[string]any{"dataUrl": dataURL(5), "name": "a\tb"}, session, csrf)
	errorSays(t, "From address, a tab", code, body, http.StatusBadRequest, "line break")

	code, body = uploadTo(t, h, "/api/icons/upload", "ok.png", "image/png", shadePNG(t, 6, 4, 4), map[string]string{"name": "Fine"}, session, csrf)
	if code != http.StatusOK {
		t.Fatalf("upload: %d %v", code, body)
	}
	ref := entryOf(t, body)["ref"].(string)
	code, body = send(t, h, http.MethodPut, "/api/icons/"+ref, map[string]any{"name": long, "category": "uploads"}, session, csrf)
	errorSays(t, "Edit…, too long", code, body, http.StatusBadRequest, "too long")

	code, body = send(t, h, http.MethodPost, "/api/icon-categories", map[string]any{"name": long}, session, csrf)
	errorSays(t, "Add category, too long", code, body, http.StatusBadRequest, "too long")
	_, added := send(t, h, http.MethodPost, "/api/backgrounds/categories", map[string]any{"name": "Walls"}, session, csrf)
	cat, _ := added["ref"].(string)
	code, body = send(t, h, http.MethodPut, "/api/backgrounds/categories/"+cat, map[string]any{"name": "Wa\nlls"}, session, csrf)
	errorSays(t, "Edit category, a line break", code, body, http.StatusBadRequest, "line break")
	if code, b := send(t, h, http.MethodPut, "/api/backgrounds/categories/"+cat, map[string]any{"name": "‮Stone"}, session, csrf); code != http.StatusOK {
		t.Fatalf("Edit category: %d %v", code, b)
	}
	if n := tableCount(t, db, `SELECT count(*) FROM background_categories WHERE name = 'Stone'`); n != 1 {
		t.Error("the invisible character stayed in the category's name")
	}
}

// S2: a picture file HOPS couldn't remove after Delete is said in the answer, in plain words; Check database lists a
// picture file with no row, says where to delete it, and never shows its fingerprint name.
func TestTablesDeleteSaysAFileLeftBehind(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	code, body := uploadTo(t, h, "/api/icons/upload", "left.png", "image/png", shadePNG(t, 40, 4, 4), map[string]string{"name": "Left"}, session, csrf)
	if code != http.StatusOK {
		t.Fatal(code, body)
	}
	e := entryOf(t, body)
	dir := filepath.Join(r.config.DataDir, "pictures")
	if err := os.Chmod(dir, 0o555); err != nil { // the folder can't be changed: the file can't be removed
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	// No backup before this Delete: one would need the picture, and its file would rightly stay (phase 3.6a).
	r.backups.SetHooks(store.BackupHooks{Create: func(string) error { return errors.New("no backup in this test") }})
	code, done := send(t, h, http.MethodDelete, "/api/icons/"+e["ref"].(string), nil, session, csrf)
	msg, _ := done["message"].(string)
	if code != http.StatusOK || !strings.Contains(msg, "was deleted") || !strings.Contains(msg, "its file couldn't be removed") ||
		!strings.Contains(msg, "Check database") || done["fileKept"] != true {
		t.Fatalf("delete with the file left behind: %d %q", code, msg)
	}
	file := filepath.Base(e["address"].(string))
	res, err := r.dbChecks().Run(context.Background(), false, dbcheck.CheckByButton)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range res.Findings {
		if strings.Contains(f.Text, file) {
			t.Errorf("Check database shows the picture file's fingerprint name: %q", f.Text)
		}
		found = found || strings.Contains(f.Text, "holds 1 picture file that no dashboard, list or backup uses") &&
			strings.Contains(f.Text, "Settings › Backups, click Delete leftover pictures")
	}
	if !found || res.Outcome != dbcheck.CheckProblems {
		t.Fatalf("Check database doesn't list the file with no row: %+v", res.Findings)
	}
}

// S4: an icon's raster checks run on what the bytes ARE, never on the type the upload claims: a PNG sent as
// application/octet-stream or as image/svg+xml is made 128×128, and one over the pixel limit is refused.
func TestTablesIconUploadChecksWhatTheBytesAre(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	for i, ct := range []string{"application/octet-stream", "image/svg+xml"} {
		code, body := uploadTo(t, h, "/api/icons/upload", "big.png", ct, shadePNG(t, uint8(50+i), 300, 200), map[string]string{"name": "Big"}, session, csrf)
		if code != http.StatusOK {
			t.Fatalf("%s: %d %v", ct, code, body)
		}
		f, err := os.Open(filepath.Join(r.config.DataDir, filepath.FromSlash(strings.TrimPrefix(entryOf(t, body)["address"].(string), "/"))))
		if err != nil {
			t.Fatal(err)
		}
		cfg, format, err := image.DecodeConfig(f)
		f.Close()
		if err != nil || format != "png" || cfg.Width > 128 || cfg.Height > 128 {
			t.Errorf("%s: stored %s %dx%d (%v); want a PNG made to fit 128×128", ct, format, cfg.Width, cfg.Height, err)
		}
	}
	before := tableCount(t, db, `SELECT count(*) FROM picture_files`)
	for i, ct := range []string{"application/octet-stream", "image/svg+xml"} {
		code, body := uploadTo(t, h, "/api/icons/upload", "huge.png", ct, shadePNG(t, uint8(60+i), 2049, 1), map[string]string{"name": "Huge"}, session, csrf)
		errorSays(t, ct+", over the pixel limit", code, body, http.StatusBadRequest, "can't be used")
	}
	dataURL := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(shadePNG(t, 70, 2049, 1))
	code, body := send(t, h, http.MethodPost, "/api/icons/from-address", map[string]any{"dataUrl": dataURL, "name": "Huge"}, session, csrf)
	errorSays(t, "From address, a PNG called an SVG over the pixel limit", code, body, http.StatusBadRequest, "The icon couldn't be added: its size (2049×1) is too large")
	if n := tableCount(t, db, `SELECT count(*) FROM picture_files`); n != before {
		t.Fatalf("a picture over the limit was stored: %d, was %d", n, before)
	}
	// Bytes that are no picture at all are refused in the icon upload's own words, which name every kind it takes
	// (ICO included), whatever type they claim.
	for _, ct := range []string{"image/png", "application/octet-stream"} {
		code, body := uploadTo(t, h, "/api/icons/upload", "bad.png", ct, []byte("not an image"), map[string]string{"name": "Bad"}, session, csrf)
		errorSays(t, ct+", not a picture", code, body, http.StatusBadRequest, "This icon can't be used: the icon isn't a picture HOPS can read (PNG, JPEG, GIF, WebP, SVG or ICO)")
	}
}

// S6: every picture write is backed up first, as every dashboards write is (phase 3.6a): a backup that couldn't be
// made is said in the change's answer, in the same words everywhere, and the change still goes ahead.
func TestTablesPictureWritesSayNoBackup(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	// The backups folder can't be made: a file stands where it goes.
	if err := os.RemoveAll(filepath.Join(r.config.DataDir, "backups")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.config.DataDir, "backups"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	says := func(what string, code int, body map[string]any) {
		t.Helper()
		if w, _ := body["warning"].(string); code != http.StatusOK || !strings.HasPrefix(w, "Your change was made, but HOPS couldn't make the backup it takes before each change. Check that HOPS can use its data folder (About HOPS, ") ||
			strings.Contains(w, "has room") { // not a full disk: the data-folder sentence, never the room advice (3.6e item 6)
			t.Errorf("%s: %d warning %q", what, code, w)
		}
	}
	code, up := uploadTo(t, h, "/api/icons/upload", "w.png", "image/png", shadePNG(t, 80, 4, 4), map[string]string{"name": "W"}, session, csrf)
	says("upload", code, up)
	ref := entryOf(t, up)["ref"].(string)
	code, b := send(t, h, http.MethodPost, "/api/icons/found", map[string]any{"dataUrl": "data:image/png;base64," + base64.StdEncoding.EncodeToString(shadePNG(t, 81, 4, 4)), "name": "F"}, session, csrf)
	says("found icon", code, b)
	code, b = send(t, h, http.MethodPost, "/api/backgrounds/from-address", map[string]any{"dataUrl": "data:image/png;base64," + base64.StdEncoding.EncodeToString(shadePNG(t, 82, 4, 4)), "name": "A"}, session, csrf)
	says("From address", code, b)
	code, b = send(t, h, http.MethodPut, "/api/icons/"+ref, map[string]any{"name": "W2", "category": "uploads"}, session, csrf)
	says("Edit…", code, b)
	code, cat := send(t, h, http.MethodPost, "/api/icon-categories", map[string]any{"name": "Shelf"}, session, csrf)
	says("Add category", code, cat)
	code, b = send(t, h, http.MethodPut, "/api/icon-categories/"+cat["ref"].(string), map[string]any{"name": "Shelf 2"}, session, csrf)
	says("Edit category", code, b)
	code, b = send(t, h, http.MethodDelete, "/api/icon-categories/"+cat["ref"].(string), nil, session, csrf)
	says("Delete category", code, b)
	if _, err := db.Exec(`UPDATE items SET icon_choice = 'icon', icon_id = ? WHERE id = (SELECT min(id) FROM items WHERE kind = 'link')`, strings.TrimPrefix(ref, "yours:")); err != nil {
		t.Fatal(err)
	}
	code, b = send(t, h, http.MethodDelete, "/api/icons/"+ref+"?clear=1", nil, session, csrf)
	says("Delete anyway", code, b)
}

// N1: the old counts route is gone; the one list's Source counts say what ships with HOPS.
func TestPackagedIconsRouteIsGone(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	// /api/icons/{ref} takes only Edit… and Delete, so a GET there is refused as a method it doesn't take.
	if code, body := send(t, h, http.MethodGet, "/api/icons/packaged", nil, session, csrf); (code != http.StatusNotFound && code != http.StatusMethodNotAllowed) || body["dashboardIcons"] != nil {
		t.Fatalf("GET /api/icons/packaged: %d (%d fields); want it gone", code, len(body))
	}
}

// N4: a ref in the address is unescaped once (by the server), never twice: "%253A" is a literal "%3A", not a ":".
func TestTablesPictureRefUnescapedOnce(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	code, body := uploadTo(t, h, "/api/icons/upload", "once.png", "image/png", shadePNG(t, 90, 4, 4), map[string]string{"name": "Once"}, session, csrf)
	if code != http.StatusOK {
		t.Fatal(code, body)
	}
	twice := strings.Replace(entryOf(t, body)["ref"].(string), ":", "%253A", 1)
	if code, b := send(t, h, http.MethodPut, "/api/icons/"+twice, map[string]any{"name": "Twice", "category": "uploads"}, session, csrf); code == http.StatusOK {
		t.Fatalf("PUT /api/icons/%s edited the icon: %v", twice, b)
	}
	_, cat := send(t, h, http.MethodPost, "/api/icon-categories", map[string]any{"name": "Shelf"}, session, csrf)
	twiceCat := strings.Replace(cat["ref"].(string), ":", "%253A", 1)
	if code, b := send(t, h, http.MethodPut, "/api/icon-categories/"+twiceCat, map[string]any{"name": "Shelf 2"}, session, csrf); code == http.StatusOK {
		t.Fatalf("PUT /api/icon-categories/%s edited the category: %v", twiceCat, b)
	}
}
