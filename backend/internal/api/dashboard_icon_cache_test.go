package api

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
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

// Task 32: the packaged icons are stored gzip-compressed. A client that
// accepts gzip gets the stored bytes (Content-Encoding: gzip, no second
// compression by gzipMiddleware); one that doesn't gets the plain SVG. Both
// revalidate with their own ETag. The CSP and caching stay as they were.
func TestDashboardIconPackedServing(t *testing.T) {
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	plainSVG, err := assets.DashboardIcons.ReadFile("dashboard-icons/proxmox.svg")
	if err != nil {
		t.Fatal(err)
	}
	stored, packed, err := assets.DashboardIcons.Stored("dashboard-icons/proxmox.svg")
	if err != nil || !packed {
		t.Fatalf("proxmox.svg should be stored packed: packed=%v err=%v", packed, err)
	}

	do := func(hdr map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/api/icons/dashboard/proxmox.svg", nil)
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	gz := do(map[string]string{"Accept-Encoding": "gzip, deflate, br"})
	if gz.Code != 200 || gz.Header().Get("Content-Encoding") != "gzip" || !bytes.Equal(gz.Body.Bytes(), stored) {
		t.Fatalf("gzip client: %d %q, body is the stored bytes: %v", gz.Code, gz.Header().Get("Content-Encoding"), bytes.Equal(gz.Body.Bytes(), stored))
	}
	if gz.Header().Get("Content-Type") != "image/svg+xml" || !strings.Contains(gz.Header().Get("Content-Security-Policy"), "sandbox") || gz.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("gzip client headers: %v", gz.Header())
	}

	plain := do(nil)
	if plain.Code != 200 || plain.Header().Get("Content-Encoding") != "" || !bytes.Equal(plain.Body.Bytes(), plainSVG) {
		t.Fatalf("client without gzip: %d %q, %d bytes; want the plain SVG (%d bytes)", plain.Code, plain.Header().Get("Content-Encoding"), plain.Body.Len(), len(plainSVG))
	}
	if plain.Header().Get("ETag") == gz.Header().Get("ETag") {
		t.Error("the gzip and plain bodies share an ETag")
	}
	for _, c := range []struct {
		hdr  map[string]string
		name string
	}{
		{map[string]string{"Accept-Encoding": "gzip", "If-None-Match": gz.Header().Get("ETag")}, "gzip"},
		{map[string]string{"If-None-Match": plain.Header().Get("ETag")}, "plain"},
	} {
		if w := do(c.hdr); w.Code != 304 || w.Body.Len() != 0 {
			t.Errorf("%s client revalidating: %d, %d bytes; want 304", c.name, w.Code, w.Body.Len())
		}
	}
}
