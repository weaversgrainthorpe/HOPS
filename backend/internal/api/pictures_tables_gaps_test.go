package api

import (
	"encoding/base64"
	"image/color"
	"net/http"
	"strings"
	"testing"
)

// Phase 3.12 b5a2: admin reads of pictures and categories are never kept by a browser, and a blank From address
// name is refused.

func pngDataURL(b []byte) string {
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)
}

// The admin's reads of pictures and categories (the lists, where used, the category lists) are never kept by a
// browser, as the old where-used answer and Removed pictures (Settings › Database) aren't: each change makes them
// out of date.
func TestTablesPictureReadsAreNotCached(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, _ := loginTestUserWithCSRF(t, h)
	for _, route := range []string{"/api/icons?size=5", "/api/backgrounds?size=5", "/api/icons/usage", "/api/backgrounds/usage",
		"/api/icon-categories", "/api/backgrounds/categories", "/api/discovery/categories"} {
		code, b, hdr := getJSON(t, h, route, session)
		if code != http.StatusOK {
			t.Errorf("%s: %d %v", route, code, b)
			continue
		}
		if cc := hdr.Get("Cache-Control"); cc != "no-store" {
			t.Errorf("%s: Cache-Control %q, want no-store", route, cc)
		}
	}
}

// From address's Add refuses a blank name in words, as the page itself does, never naming the picture for the
// admin; and stores nothing, even when the picture is already one of theirs.
func TestTablesFromAddressBlankNameRefused(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	dataURL := pngDataURL(solidPNG(t, color.RGBA{7, 70, 170, 255}))
	files := func() int { return tableCount(t, db, `SELECT count(*) FROM picture_files`) }
	before := files()
	for _, route := range []string{"/api/icons/from-address", "/api/backgrounds/from-address"} {
		for _, blank := range []string{"", "   ", "​"} {
			code, b := send(t, h, http.MethodPost, route, map[string]any{"dataUrl": dataURL, "name": blank}, session, csrf)
			if msg, _ := b["error"].(string); code != http.StatusBadRequest || !strings.Contains(msg, "it needs a name. Type one, then try again") {
				t.Errorf("%s with the name %q: %d %v", route, blank, code, b)
			}
		}
	}
	if n := files(); n != before {
		t.Fatalf("a refused Add stored %d pictures", n-before)
	}
	if code, b := send(t, h, http.MethodPost, "/api/icons/from-address", map[string]any{"dataUrl": dataURL, "name": "Blue"}, session, csrf); code != http.StatusOK {
		t.Fatalf("Add with a name: %d %v", code, b)
	}
	code, b := send(t, h, http.MethodPost, "/api/icons/from-address", map[string]any{"dataUrl": dataURL, "name": " "}, session, csrf)
	if code != http.StatusBadRequest {
		t.Fatalf("a blank name for a picture already there: %d %v", code, b)
	}
}
