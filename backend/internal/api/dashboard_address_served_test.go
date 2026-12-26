package api

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/packedfs"
)

// What a dashboard's address can meet on the server: every first part of an address the router has a route for, every
// file at the root of the built page (/robots.txt, /service-worker.js) and every page the browser's own routes have
// (/settings). A dashboard's address is one part, so each of those is either one HOPS keeps for itself
// (configdoc.ReservedDashboardSegments: a save refuses it) or answers with the page, with and without a "/" at its
// end: anything else is a dashboard that opens by a click and is "not found" on a reload or from a bookmark
// (/pictures, Task 6.2: released 3.1.0 opened one there).
func TestEveryAddressADashboardCanHaveOpensThePage(t *testing.T) {
	const page = "<!doctype html><html><body>the HOPS page</body></html>"
	files := fstest.MapFS{"index.html": {Data: []byte(page)}, "service-worker.js": {Data: []byte("a file")}}
	names := map[string]string{"service-worker.js": "a file of the built page"}
	// The built page's own files: static/ holds them in a checkout; the built page, when there is one, is read too.
	static, err := os.ReadDir("../../../frontend/static")
	if err != nil || len(static) == 0 {
		t.Fatalf("the page's own files: %d, %v", len(static), err)
	}
	add := func(e fs.DirEntry) {
		name := e.Name()
		if name == "index.html" || strings.HasPrefix(name, ".git") {
			return
		}
		names[name] = "a file of the built page"
		if e.IsDir() {
			files[name+"/inside.txt"] = &fstest.MapFile{Data: []byte("a file")}
		} else {
			files[name] = &fstest.MapFile{Data: []byte("a file")}
		}
	}
	for _, e := range static {
		add(e)
	}
	built, err := fs.ReadDir(spaFS, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range built {
		add(e)
	}
	pages, err := os.ReadDir("../../../frontend/src/routes")
	if err != nil {
		t.Fatal(err)
	}
	browserPages := 0
	for _, e := range pages {
		if e.IsDir() && !strings.HasPrefix(e.Name(), "[") {
			browserPages++
			if configdoc.HOPSPageOf("/"+e.Name()) == "" {
				t.Errorf("/%s is a page of the browser's own routes, so a dashboard there never opens; it isn't reserved", e.Name())
			}
		}
	}
	if browserPages < 3 {
		t.Fatalf("only %d pages found in the browser's routes", browserPages)
	}

	realSPA := spaFS
	spaFS = packedfs.New(files)
	t.Cleanup(func() { spaFS = realSPA })
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	for _, pattern := range r.routes {
		if first, _, _ := strings.Cut(strings.TrimPrefix(pattern, "/"), "/"); first != "" {
			names[first] = "the route " + pattern
		}
	}
	if names["pictures"] == "" || names["api"] == "" || names["robots.txt"] == "" {
		t.Fatalf("not everything HOPS serves was found: %v", names)
	}
	sorted := make([]string, 0, len(names))
	for n := range names {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)
	asked := 0
	for _, n := range sorted {
		if configdoc.HOPSPageOf("/"+n) != "" {
			continue
		}
		asked++
		for _, address := range []string{"/" + n, "/" + n + "/", "/" + n + "?tab=x"} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, address, nil))
			if w.Code != http.StatusOK || w.Body.String() != page || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
				t.Errorf("a dashboard can have the address %s (%s), but it answers %d %q, not the page", address, names[n], w.Code, w.Header().Get("Location"))
			}
		}
	}
	if asked == 0 {
		t.Fatal("no address was asked for")
	}
}

// The page at /pictures is the page every dashboard gets: the same policy, compression and cache headers. A picture's
// own address keeps its own (TestServePictures), and an address under /pictures/ that is no picture stays not found.
func TestTheDashboardAtPicturesGetsThePageAsAnyOther(t *testing.T) {
	realSPA := spaFS
	spaFS = packedfs.New(fstest.MapFS{"index.html": {Data: []byte("<!doctype html><html><body>" + strings.Repeat("page ", 500) + "</body></html>")}})
	t.Cleanup(func() { spaFS = realSPA })
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	get := func(method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		want := get(method, "/media")
		for _, p := range []string{"/pictures", "/pictures/"} {
			got := get(method, p)
			if got.Code != http.StatusOK || got.Body.String() != want.Body.String() {
				t.Errorf("%s %s: %d, not the page /media gets", method, p, got.Code)
			}
			for _, k := range []string{"Content-Security-Policy", "Content-Type", "Content-Encoding", "Cache-Control", "Etag", "Vary", "X-Frame-Options"} {
				if got.Header().Get(k) != want.Header().Get(k) {
					t.Errorf("%s %s: %s is %q, /media's is %q", method, p, k, got.Header().Get(k), want.Header().Get(k))
				}
			}
		}
	}
	for _, p := range []string{"/pictures/x", "/pictures/x/y", "/pictures/.png", "/pictures/" + strings.Repeat("a", 64) + ".png"} {
		if w := get(http.MethodGet, p); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", p, w.Code)
		}
	}
}
