package packedfs

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

func gz(t *testing.T, s string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&b, gzip.BestCompression)
	if _, err := zw.Write([]byte(s)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

const iconSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect width="10" height="10"/></svg>`

func testFS(t *testing.T) *FS {
	return New(fstest.MapFS{
		"icons/proxmox.svg.gz": {Data: gz(t, iconSVG)},
		"icons/hops.svg":       {Data: []byte("<svg>plain</svg>")},
		"icons/both.svg":       {Data: []byte("<svg>plain wins</svg>")},
		"icons/both.svg.gz":    {Data: gz(t, "<svg>packed</svg>")},
		"icons/grid.png":       {Data: []byte("\x89PNG....")},
		"app/start.js.gz":      {Data: gz(t, "console.log(1)")},
		"index.html":           {Data: []byte("<!doctype html>")},
	})
}

// The wrapper is a correct fs.FS: what fstest checks for every FS.
func TestPackedFSConforms(t *testing.T) {
	if err := fstest.TestFS(testFS(t), "icons/proxmox.svg", "icons/hops.svg", "icons/both.svg", "icons/grid.png", "app/start.js", "index.html"); err != nil {
		t.Fatal(err)
	}
}

func TestPackedFSReadsPlainNames(t *testing.T) {
	f := testFS(t)
	b, err := fs.ReadFile(f, "icons/proxmox.svg")
	if err != nil || string(b) != iconSVG {
		t.Fatalf("ReadFile = %q, %v", b, err)
	}
	if b, _ := f.ReadFile("icons/both.svg"); string(b) != "<svg>plain wins</svg>" {
		t.Errorf("a file stored both ways reads its plain copy, got %q", b)
	}
	fi, err := fs.Stat(f, "icons/proxmox.svg")
	if err != nil || fi.Size() != int64(len(iconSVG)) || fi.Name() != "proxmox.svg" {
		t.Fatalf("Stat = %+v, %v; want the unpacked size %d", fi, err, len(iconSVG))
	}
	for _, n := range []string{"icons/proxmox.svg.gz", "icons/missing.svg", "../x"} {
		if _, err := f.Open(n); err == nil {
			t.Errorf("Open(%q) worked; a stored .gz is never a file of its own", n)
		}
	}
	entries, err := fs.ReadDir(f, "icons")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if got := strings.Join(names, ","); got != "both.svg,grid.png,hops.svg,proxmox.svg" {
		t.Errorf("ReadDir = %s", got)
	}
	// fs.Sub (database.ImportDashboardIcons reads a Sub) sees the same.
	sub, err := fs.Sub(f, "icons")
	if err != nil {
		t.Fatal(err)
	}
	if b, err := fs.ReadFile(sub, "proxmox.svg"); err != nil || string(b) != iconSVG {
		t.Errorf("Sub ReadFile = %q, %v", b, err)
	}
}

func get(t *testing.T, f *FS, name string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/x/"+name, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	if err := f.Serve(w, req, name); err != nil {
		t.Fatalf("Serve(%s): %v", name, err)
	}
	return w
}

func TestServePackedToGzipClient(t *testing.T) {
	f := testFS(t)
	w := get(t, f, "icons/proxmox.svg", map[string]string{"Accept-Encoding": "gzip, br"})
	if w.Code != 200 || w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("code %d, Content-Encoding %q; want 200 gzip", w.Code, w.Header().Get("Content-Encoding"))
	}
	if ct := w.Header().Get("Content-Type"); ct != "image/svg+xml" {
		t.Errorf("Content-Type %q", ct)
	}
	if !strings.Contains(w.Header().Get("Vary"), "Accept-Encoding") {
		t.Error("no Vary: Accept-Encoding")
	}
	zr, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(zr)
	if string(b) != iconSVG {
		t.Errorf("body unpacks to %q", b)
	}
	tag := w.Header().Get("ETag")
	if tag == "" {
		t.Fatal("no ETag")
	}
	again := get(t, f, "icons/proxmox.svg", map[string]string{"Accept-Encoding": "gzip", "If-None-Match": tag})
	if again.Code != http.StatusNotModified || again.Body.Len() != 0 {
		t.Errorf("If-None-Match with its ETag: %d, %d bytes; want 304, none", again.Code, again.Body.Len())
	}
	// A range request still gets the whole (encoded) file: ranges of an encoded body are not offered.
	r := get(t, f, "icons/proxmox.svg", map[string]string{"Accept-Encoding": "gzip", "Range": "bytes=0-3"})
	if r.Code != 200 || r.Header().Get("Content-Range") != "" {
		t.Errorf("Range on a packed file: %d %q; want 200 whole", r.Code, r.Header().Get("Content-Range"))
	}
}

func TestServePackedToClientWithoutGzip(t *testing.T) {
	f := testFS(t)
	for _, ae := range []string{"", "identity", "gzip;q=0"} {
		w := get(t, f, "icons/proxmox.svg", map[string]string{"Accept-Encoding": ae})
		if w.Code != 200 || w.Header().Get("Content-Encoding") != "" || w.Body.String() != iconSVG {
			t.Fatalf("Accept-Encoding %q: %d %q %q; want the plain SVG", ae, w.Code, w.Header().Get("Content-Encoding"), w.Body.String())
		}
		if w.Header().Get("Content-Length") != strconv.Itoa(len(iconSVG)) {
			t.Errorf("Content-Length %q", w.Header().Get("Content-Length"))
		}
	}
	zipped := get(t, f, "icons/proxmox.svg", map[string]string{"Accept-Encoding": "gzip"}).Header().Get("ETag")
	plain := get(t, f, "icons/proxmox.svg", nil)
	ptag := plain.Header().Get("ETag")
	if ptag == "" || ptag == zipped {
		t.Fatalf("plain ETag %q, gzip ETag %q: the two bodies differ, so must their tags", ptag, zipped)
	}
	if w := get(t, f, "icons/proxmox.svg", map[string]string{"If-None-Match": ptag}); w.Code != http.StatusNotModified {
		t.Errorf("plain client revalidating: %d, want 304", w.Code)
	}
	if w := get(t, f, "icons/proxmox.svg", map[string]string{"If-None-Match": zipped}); w.Code != 200 {
		t.Errorf("plain client sending the gzip tag: %d, want 200", w.Code)
	}
}

func TestServePlainFile(t *testing.T) {
	f := testFS(t)
	w := get(t, f, "icons/hops.svg", map[string]string{"Accept-Encoding": "gzip"})
	if w.Code != 200 || w.Header().Get("Content-Encoding") != "" || w.Body.String() != "<svg>plain</svg>" {
		t.Fatalf("plain file: %d %q %q", w.Code, w.Header().Get("Content-Encoding"), w.Body.String())
	}
	tag := w.Header().Get("ETag")
	if w := get(t, f, "icons/hops.svg", map[string]string{"If-None-Match": tag}); w.Code != http.StatusNotModified {
		t.Errorf("plain file revalidating: %d, want 304", w.Code)
	}
	if w := get(t, f, "icons/hops.svg", map[string]string{"Range": "bytes=0-3"}); w.Code != http.StatusPartialContent || w.Body.String() != "<svg" {
		t.Errorf("plain file range: %d %q", w.Code, w.Body.String())
	}
}

func TestServeHeadAndMissing(t *testing.T) {
	f := testFS(t)
	req := httptest.NewRequest(http.MethodHead, "/x", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	if err := f.Serve(w, req, "app/start.js"); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || w.Body.Len() != 0 || w.Header().Get("Content-Length") == "" {
		t.Errorf("HEAD: %d, %d bytes, length %q", w.Code, w.Body.Len(), w.Header().Get("Content-Length"))
	}
	if !strings.Contains(w.Header().Get("Content-Type"), "javascript") {
		t.Errorf("Content-Type %q", w.Header().Get("Content-Type"))
	}
	w = httptest.NewRecorder()
	if err := f.Serve(w, httptest.NewRequest(http.MethodGet, "/x", nil), "icons/nope.svg"); err == nil || w.Body.Len() != 0 {
		t.Errorf("missing file: err %v, wrote %d bytes; want ErrNotExist and nothing written", err, w.Body.Len())
	}
}

func TestAcceptsGzip(t *testing.T) {
	for h, want := range map[string]bool{"gzip": true, "br, gzip;q=0.5": true, "GZIP": true, "gzip;q=0": false, "": false, "br": false, "deflate": false} {
		if got := AcceptsGzip(h); got != want {
			t.Errorf("AcceptsGzip(%q) = %v", h, got)
		}
	}
}
