package api

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// Review M1 (3.2): a packaged icon's bytes can change between releases (3.2
// redraws the HOPS icon), and its stored URL doesn't. The UI asks for it
// with ?v=<hash of the icon set>, which may be cached for a year; a request
// without a version must revalidate, so no browser keeps an old picture.
func TestDashboardIconCaching(t *testing.T) {
	_, h, _ := setupTestRouterInDir(t, t.TempDir())

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/icons/dashboard/hops.svg?v=abc123", nil))
	if w.Code != 200 || w.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Errorf("versioned: %d %q", w.Code, w.Header().Get("Cache-Control"))
	}

	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/icons/dashboard/hops.svg", nil))
	etag := w.Header().Get("ETag")
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-cache" || !strings.HasPrefix(etag, `"`) || len(etag) < 10 {
		t.Fatalf("unversioned: %d Cache-Control %q ETag %q", w.Code, w.Header().Get("Cache-Control"), etag)
	}
	if !strings.Contains(w.Body.String(), "<svg") {
		t.Fatal("no icon in the body")
	}

	// Revalidation with the same bytes: 304, no body.
	r := httptest.NewRequest("GET", "/api/icons/dashboard/hops.svg", nil)
	r.Header.Set("If-None-Match", etag)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 304 {
		t.Errorf("If-None-Match with the current ETag: %d, want 304", w.Code)
	}

	// A different icon has a different ETag.
	w2 := httptest.NewRecorder()
	h.ServeHTTP(w2, httptest.NewRequest("GET", "/api/icons/dashboard/proxmox.svg", nil))
	if w2.Code == 200 && w2.Header().Get("ETag") == etag {
		t.Error("two icons share an ETag")
	}

	// A missing icon is a 404, not a cached anything.
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/icons/dashboard/no-such-icon.svg", nil))
	if w.Code != 404 {
		t.Errorf("missing icon: %d", w.Code)
	}
}
