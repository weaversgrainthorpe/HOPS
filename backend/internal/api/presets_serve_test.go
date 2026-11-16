package api

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// Task 32: the presets are stored as WebP, but saved layouts keep their
// /presets/<name>.jpg URLs. An old URL (a duplicate's too) still gets its
// picture, as image/webp; an unknown one is a 404.
func TestOldPresetPathsStillServe(t *testing.T) {
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	for _, u := range []string{"/presets/pink-gradient.jpg", "/presets/storage-cloud.jpg", "/presets/raspberry-pi.jpg", "/presets/weather-snow.webp"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", u, nil))
		b := w.Body.Bytes()
		if w.Code != 200 || w.Header().Get("Content-Type") != "image/webp" || len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
			t.Errorf("%s: %d %q, %d bytes; want 200 image/webp", u, w.Code, w.Header().Get("Content-Type"), len(b))
		}
		if !strings.Contains(w.Header().Get("Cache-Control"), "max-age=31536000") || !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") {
			t.Errorf("%s: headers %v", u, w.Header())
		}
	}
	for _, u := range []string{"/presets/no-such.jpg", "/presets/data-center.png"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", u, nil))
		if w.Code != 404 {
			t.Errorf("%s: %d, want 404", u, w.Code)
		}
	}
	// Bundled pictures are never exported; an old preset URL is still one.
	if bundled, present := bundledAsset("/presets/storage-cloud.jpg"); !bundled || !present {
		t.Errorf("bundledAsset(old preset URL) = %v, %v", bundled, present)
	}
}
