//go:build dev

package api

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// With --frontend on disk (dev), index.html is hashed as served, so a UI
// rebuild while the server runs stays allowed.
func TestDiskFrontendCSPFollowsIndexHTML(t *testing.T) {
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	dir := t.TempDir()
	SetDevFrontendDir(dir)
	t.Cleanup(func() { SetDevFrontendDir("") })
	write := func(body string) {
		if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<script>"+body+"</script>"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, body := range []string{"first()", "second()"} {
		write(body)
		for _, p := range []string{"/", "/index.html", "/d/kitchen"} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
			if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, cspHash(body)) {
				t.Errorf("GET %s after writing %q: CSP %q lacks its hash", p, body, csp)
			}
		}
	}
}

// With --frontend on disk (dev), an unknown build file answers not found with the asset policy, as in the embedded
// UI (serveSPAFromFS): never the page with a 200. A real build file and a page still load.
func TestDiskFrontendUnknownBuildFileIsNotFound(t *testing.T) {
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	dir := t.TempDir()
	SetDevFrontendDir(dir)
	t.Cleanup(func() { SetDevFrontendDir("") })
	if err := os.MkdirAll(filepath.Join(dir, "_app", "immutable"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"index.html": "<title>HOPS</title>", "_app/immutable/app.js": "x()"} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	get := func(p string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		return w
	}
	if w := get("/_app/immutable/app.js"); w.Code != 200 || w.Body.String() != "x()" {
		t.Errorf("a real build file: %d %q", w.Code, w.Body.String())
	}
	if w := get("/kitchen"); w.Code != 200 || !strings.Contains(w.Body.String(), "<title>HOPS") {
		t.Errorf("a page: %d %q", w.Code, w.Body.String())
	}
	for _, p := range []string{"/_app/immutable/old.js", "/_app/version.json", "/_app/"} {
		w := get(p)
		if w.Code != 404 || strings.Contains(w.Body.String(), "<title>HOPS") {
			t.Errorf("%s: %d %q, want not found and no page", p, w.Code, w.Body.String())
		}
		if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") {
			t.Errorf("%s: CSP %q, want the sandbox asset policy", p, csp)
		}
	}
}
