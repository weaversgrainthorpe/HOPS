package api

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// An imported file's pictures get exactly the checks an upload of their kind gets (store/upload_checks.go, one way):
// each one an upload refuses is listed with the upload's reason and never stored, and the good ones are (was
// TestRestoreAssetsAppliesTheUploadChecks, on the old copy's restoreAssetsTracked; phase 3.9 b12p). A picture nothing
// imported uses isn't brought in at all (b12b2), so each picture here is used: the icons by a tile each, the
// backgrounds by a dashboard each (HOPS 2 has no tab backgrounds of its own). A GIF named .png is what an upload makes
// of it: as an icon it is told by its bytes and kept as a PNG; as a background it is refused, as its name says PNG.
func TestImportTablesPicturesGetTheUploadChecks(t *testing.T) {
	file := uploadChecksFile(t)
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	yours := func() (int, int) {
		return countOf(t, db, `SELECT count(*) FROM icons WHERE builtin_key IS NULL`),
			countOf(t, db, `SELECT count(*) FROM backgrounds WHERE builtin_key IS NULL`)
	}
	iconsBefore, bgsBefore := yours()
	code, res := newClient(t, h).importFile(file)
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	msg, _ := res["message"].(string)
	t.Logf("IMPORT result (pictures that pass and fail the upload checks): %s", msg)
	// The tables keep a picture by what it is, so a file name with a folder in it is only a name (controller, b12m):
	// ".." is the same picture as ok.png (one icon), and "../../evil.png" a background like ok-bg.png.
	if ic, bg := yours(); ic-iconsBefore != 4 || bg-bgsBefore != 2 {
		t.Errorf("stored %d icons and %d backgrounds of yours, want 4 (ok.png and .., notpng.png as a PNG, ok.svg, big.png) "+
			"and 2 (ok-bg.png, evil.png): something refused was stored, or something good wasn't", ic-iconsBefore, bg-bgsBefore)
	}
	// The icon a GIF named .png became is a PNG, as an upload keeps it; no GIF is stored as an icon.
	if n := countOf(t, db, `SELECT count(*) FROM icons i JOIN picture_files f ON f.sha256 = i.picture_sha256 WHERE i.builtin_key IS NULL AND f.media_type = 'image/gif'`); n != 0 {
		t.Errorf("%d GIF icons stored; an icon upload keeps a raster icon as a 128×128 PNG", n)
	}
	// Each refused one named by its file name, with the upload's reason in plain words.
	want := uploadChecksRefused
	lines := append(stringsOf(res["notCarried"]), stringsOf(res["notCarriedNothingToDo"])...)
	joined := strings.Join(lines, "\n")
	t.Logf("lines:\n%s", joined)
	for name, reason := range want {
		found := false
		for _, l := range lines {
			if strings.HasPrefix(l, name+" couldn't be added: ") && strings.Contains(l, reason) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s not reported with %q:\n%s", name, reason, joined)
		}
	}
	if len(lines) != len(want) {
		t.Errorf("%d lines, want %d (one for each refused picture)", len(lines), len(want))
	}
	for _, good := range []string{`"ok.png"`, `"ok.svg"`, `"big.png"`, `"ok-bg.png"`, `"notpng.png"`, `".."`, `"evil.png"`} {
		if strings.Contains(joined, good) {
			t.Errorf("%s is listed, but it passes the checks:\n%s", good, joined)
		}
	}
}

// Phase 3.9 b12q: the preview names, from the file, every picture an upload's checks refuse, with the upload's reason,
// as it names a picture too big to import (b12n's line for each kind): nothing the import leaves out is unsaid before
// it. The checks read only each picture's header before any decode, and decode an icon only once its header is within
// the icon caps (store/upload_checks.go), as the import does, so the preview costs no more than the import.
func TestImportTablesPreviewNamesThePicturesTheUploadChecksRefuse(t *testing.T) {
	lines := tablesPreviewOf(t, uploadChecksFile(t))
	joined := strings.Join(lines, "\n")
	for start, reason := range uploadChecksRefused {
		name := start[strings.Index(start, `"`):]
		found := false
		for _, l := range lines {
			// The too-big line (b12n) says the reason after its count: "1 icon in the file is bigger than ...".
			if strings.Contains(l, name) && strings.Contains(l, strings.TrimPrefix(reason, "it ")) {
				found = true
			}
		}
		if !found {
			t.Errorf("the preview doesn't name %s with %q:\n%s", name, reason, joined)
		}
	}
	for _, good := range []string{`"ok.png"`, `"ok.svg"`, `"big.png"`, `"ok-bg.png"`, `"notpng.png"`, `".."`, `"evil.png"`} {
		if strings.Contains(joined, good) {
			t.Errorf("%s is in the preview, but it passes the checks:\n%s", good, joined)
		}
	}
}

// countOf is the one number q answers on db.
func countOf(t *testing.T, db *sql.DB, q string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(q).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// uploadChecksFile is a HOPS 2 file whose pictures pass and fail an upload's checks (TestImportTablesPicturesGetThe
// UploadChecks says which): the icons used by a tile each, the backgrounds by a dashboard each.
func uploadChecksFile(t *testing.T) []byte {
	t.Helper()
	b64 := func(b []byte) map[string]interface{} {
		return map[string]interface{}{"data": base64.StdEncoding.EncodeToString(b)}
	}
	icons := map[string][]byte{
		"/icons/phish.html":  []byte("<html><script>alert(1)</script></html>"),
		"/icons/evil.js":     []byte("alert(1)"),
		"/icons/notpng.png":  gifBytes(t), // a GIF named .png: an icon upload goes by its bytes
		"/icons/garbage.png": []byte("GIF89a not a png"),
		"/icons/bomb.png":    pngClaiming(t, 65535, 65535),
		"/icons/..":          pngBytes(t),
		"/icons/ok.png":      pngBytes(t),
		"/icons/ok.svg":      []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`),
		// Over the 2 MB icon upload setting, but pictures inside an import have their own limit (10 MB for an
		// icon): brought in.
		"/icons/big.png": append(distinctPNG(t, 3), bytes.Repeat([]byte{0}, 3<<20)...),
		// Over that own limit: named, not stored.
		"/icons/huge.png": append(distinctPNG(t, 4), bytes.Repeat([]byte{0}, 11<<20)...),
	}
	backgrounds := map[string][]byte{
		"/backgrounds/../../evil.png": distinctPNG(t, 5),
		"/backgrounds/bg.svg":         []byte("<svg/>"),
		"/backgrounds/ok-bg.png":      distinctPNG(t, 6),
		"/backgrounds/gif-bg.png":     gifBytes(t), // a GIF named .png: a background upload refuses it
		"/backgrounds/bomb-bg.png":    pngClaiming(t, 65535, 65535),
	}
	assets := map[string]interface{}{}
	var entries []interface{}
	i := 0
	for path, data := range icons {
		assets[path] = b64(data)
		entries = append(entries, map[string]interface{}{"id": fmt.Sprintf("e%d", i), "name": fmt.Sprintf("Tile %d", i),
			"url": fmt.Sprintf("https://t%d.example.lan", i), "iconUrl": path, "order": i})
		i++
	}
	tab := func(id string, es []interface{}) []interface{} {
		return []interface{}{map[string]interface{}{"id": "t" + id, "name": "Main", "order": 0,
			"groups": []interface{}{map[string]interface{}{"id": "g" + id, "name": "G", "entries": es}}}}
	}
	dashes := []interface{}{map[string]interface{}{"id": "imp", "name": "Imported", "path": "/imported", "tabs": tab("imp", entries)}}
	for path, data := range backgrounds {
		assets[path] = b64(data)
		dashes = append(dashes, map[string]interface{}{"id": fmt.Sprintf("d%d", i), "name": fmt.Sprintf("Board %d", i),
			"path": fmt.Sprintf("/board-%d", i), "background": map[string]interface{}{"type": "image", "value": path},
			"tabs": tab(fmt.Sprint(i), []interface{}{})})
		i++
	}
	file, _ := json.Marshal(map[string]interface{}{"dashboards": dashes, "assets": assets})
	return file
}

// uploadChecksRefused is each picture of uploadChecksFile an upload's checks refuse, by the start of its import line,
// with the upload's reason.
var uploadChecksRefused = map[string]string{
	`The icon "phish.html"`:        "it isn't a picture HOPS can read (PNG, JPEG, GIF, WebP, SVG or ICO)",
	`The icon "evil.js"`:           "it isn't a picture HOPS can read (PNG, JPEG, GIF, WebP, SVG or ICO)",
	`The icon "garbage.png"`:       "is too large: at most 2,048 pixels per side", // its GIF header claims a huge picture
	`The icon "huge.png"`:          "it is bigger than the 10 MB HOPS takes for an icon in an import",
	`The icon "bomb.png"`:          "its size (65535×65535) is too large: at most 2,048 pixels per side",
	`The background "bg.svg"`:      "it is of a type a background can't be (SVG); a background can be a JPEG, PNG, GIF or WebP picture",
	`The background "gif-bg.png"`:  "it's really a GIF but says it is a PNG",
	`The background "bomb-bg.png"`: "its size (65535×65535) is too large: at most 16,384 pixels per side",
}
