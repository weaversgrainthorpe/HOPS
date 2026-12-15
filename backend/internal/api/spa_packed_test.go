package api

import (
	"bytes"
	"compress/gzip"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/weaversgrainthorpe/HOPS/internal/packedfs"
)

// Task 32: the UI's text files are stored gzip-compressed (npm run build packs
// them). The SPA handler sends them as stored, with the same caching as
// before, unpacks for a client without gzip, and still falls back to
// index.html for the browser's own routes.
func TestSPAServesPackedFiles(t *testing.T) {
	var js bytes.Buffer
	zw := gzip.NewWriter(&js)
	_, _ = zw.Write([]byte("export const x = 1;"))
	_ = zw.Close()
	fsys := packedfs.New(fstest.MapFS{
		"index.html":                     {Data: []byte("<!doctype html><title>HOPS</title>")},
		"_app/immutable/entry/app.js.gz": {Data: js.Bytes()},
	})
	get := func(url, ae string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", url, nil)
		if ae != "" {
			r.Header.Set("Accept-Encoding", ae)
		}
		w := httptest.NewRecorder()
		serveSPAFromFS(w, r, fsys)
		return w
	}

	w := get("/_app/immutable/entry/app.js", "gzip")
	if w.Code != 200 || w.Header().Get("Content-Encoding") != "gzip" || !bytes.Equal(w.Body.Bytes(), js.Bytes()) {
		t.Fatalf("gzip client: %d %q", w.Code, w.Header().Get("Content-Encoding"))
	}
	if w.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Errorf("immutable asset Cache-Control %q", w.Header().Get("Cache-Control"))
	}
	if ct := w.Header().Get("Content-Type"); ct != "text/javascript; charset=utf-8" && ct != "application/javascript" {
		t.Errorf("Content-Type %q", ct)
	}
	tag := w.Header().Get("ETag")
	r := httptest.NewRequest("GET", "/_app/immutable/entry/app.js", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	r.Header.Set("If-None-Match", tag)
	w304 := httptest.NewRecorder()
	serveSPAFromFS(w304, r, fsys)
	if tag == "" || w304.Code != 304 {
		t.Errorf("revalidation with ETag %q: %d, want 304", tag, w304.Code)
	}

	w = get("/_app/immutable/entry/app.js", "")
	if w.Code != 200 || w.Header().Get("Content-Encoding") != "" || w.Body.String() != "export const x = 1;" {
		t.Fatalf("client without gzip: %d %q %q", w.Code, w.Header().Get("Content-Encoding"), w.Body.String())
	}

	for _, u := range []string{"/", "/settings/icons", "/home"} {
		w = get(u, "gzip")
		if w.Code != 200 || w.Body.String() != "<!doctype html><title>HOPS</title>" {
			t.Errorf("%s: %d %q; want index.html", u, w.Code, w.Body.String())
		}
	}

	// An unknown build file (an old build's chunk, asked for by a page loaded before an upgrade) answers not found,
	// with the asset policy, as an old picture folder does: never the page with a 200, which the browser's offline
	// copy would keep for good under a build file's address (they never change).
	for _, u := range []string{"/_app/immutable/missing.js", "/_app/immutable/entry/start.0ld.js", "/_app/version.json", "/_app/", "/_app"} {
		w = get(u, "gzip")
		if w.Code != 404 || strings.Contains(w.Body.String(), "<title>HOPS") || w.Header().Get("Cache-Control") != "" {
			t.Errorf("%s: %d %q %q; want not found, not the page, not cached", u, w.Code, w.Body.String(), w.Header().Get("Cache-Control"))
		}
		if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") || !strings.Contains(csp, "default-src 'none'") {
			t.Errorf("%s: CSP %q, want the sandbox asset policy", u, csp)
		}
	}
}
