package api

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"strings"
	"testing"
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
