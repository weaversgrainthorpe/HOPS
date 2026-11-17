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
	for _, u := range []string{"/presets/pink-gradient.jpg", "/presets/storage-cloud.jpg", "/presets/raspberry-pi.jpg", "/presets/weather-snow.webp", "/presets/modern-smart-home.jpg"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", u, nil))
		b := w.Body.Bytes()
		if w.Code != 200 || w.Header().Get("Content-Type") != "image/webp" || len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
			t.Errorf("%s: %d %q, %d bytes; want 200 image/webp", u, w.Code, w.Header().Get("Content-Type"), len(b))
		}
		if w.Header().Get("Cache-Control") != "no-cache" || w.Header().Get("ETag") == "" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") {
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

// Task 32 fix round 1 (I1): Orange glow and Raspberry Pi changed picture under
// the same URL. The UI draws presets with ?v=<build hash> (one-year
// immutable); a bare URL must revalidate (no-cache, ETag, 304), so no browser
// keeps the old picture as if it were current.
func TestPresetCachingByVersion(t *testing.T) {
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	get := func(u, inm string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", u, nil)
		if inm != "" {
			r.Header.Set("If-None-Match", inm)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	v := get("/presets/orange-glow.jpg?v=abc123", "")
	if v.Code != 200 || v.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Errorf("versioned: %d %q", v.Code, v.Header().Get("Cache-Control"))
	}
	bare := get("/presets/orange-glow.jpg", "")
	tag := bare.Header().Get("ETag")
	if bare.Code != 200 || bare.Header().Get("Cache-Control") != "no-cache" || !strings.HasPrefix(tag, `"`) || len(tag) < 10 {
		t.Fatalf("bare: %d Cache-Control %q ETag %q", bare.Code, bare.Header().Get("Cache-Control"), tag)
	}
	if w := get("/presets/orange-glow.jpg", tag); w.Code != 304 || w.Body.Len() != 0 {
		t.Errorf("revalidation with the current ETag: %d, %d bytes; want 304", w.Code, w.Body.Len())
	}
	if w := get("/presets/orange-glow.jpg", `"an-old-tag"`); w.Code != 200 {
		t.Errorf("revalidation with an old ETag: %d, want 200 and the picture", w.Code)
	}
	if other := get("/presets/raspberry-pi.jpg", "").Header().Get("ETag"); other == tag {
		t.Error("two presets share an ETag")
	}
	// Task 58: Cloud storage was a copy of Data center's picture; now each has its own (and its own ETag).
	if get("/presets/storage-cloud.jpg", "").Header().Get("ETag") == get("/presets/data-center.jpg", "").Header().Get("ETag") {
		t.Error("storage-cloud and data-center still share a picture")
	}
}
