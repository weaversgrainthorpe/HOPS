package packedfs

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"mime"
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
	// fs.Sub sees the same.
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

// Fix round 1, M1: a packed file whose type Go's own table may lack (no
// /etc/mime.types on the Docker image) still gets a Content-Type: net/http
// won't sniff a response that carries Content-Encoding.
func TestServePackedTypesWithoutSystemTable(t *testing.T) {
	f := New(fstest.MapFS{
		"manifest.webmanifest.gz": {Data: gz(t, `{"name":"HOPS"}`)},
		"app.js.map.gz":           {Data: gz(t, `{"version":3}`)},
		"notes.txt.gz":            {Data: gz(t, "hello")},
		"blob.unknownext.gz":      {Data: gz(t, "??")},
	})
	for name, want := range map[string]string{
		"manifest.webmanifest": "application/manifest+json",
		"app.js.map":           "application/json",
		"notes.txt":            "text/plain; charset=utf-8",
		"blob.unknownext":      "application/octet-stream",
	} {
		w := get(t, f, name, map[string]string{"Accept-Encoding": "gzip"})
		if got := w.Header().Get("Content-Type"); got != want {
			t.Errorf("%s: Content-Type %q, want %q", name, got, want)
		}
	}
}

// countingFS counts the bytes read from its files with Read (not ReadAt).
type countingFS struct {
	fstest.MapFS
	read *int
}

type countingFile struct {
	fs.File
	read *int
}

func (c countingFS) Open(name string) (fs.File, error) {
	f, err := c.MapFS.Open(name)
	if err != nil {
		return nil, err
	}
	return countingFile{f, c.read}, nil
}

func (c countingFile) Read(p []byte) (int, error) {
	n, err := c.File.Read(p)
	*c.read += n
	return n, err
}

func (c countingFile) ReadAt(p []byte, off int64) (int, error) {
	return c.File.(io.ReaderAt).ReadAt(p, off)
}

// Fix round 1, M2: Stat of a packed file reads only its gzip trailer (no
// whole-file copy: lookup, export and import stat icons one by one), and
// serving it to a gzip client reads it once more than the one-time ETag hash.
func TestPackedStatAndServeDontCopyWholeFiles(t *testing.T) {
	big := strings.Repeat("<path d='M0 0h10v10z'/>", 20000)
	stored := gz(t, big)
	n := 0
	f := New(countingFS{fstest.MapFS{"icons/big.svg.gz": {Data: stored}}, &n})
	fi, err := f.Stat("icons/big.svg")
	if err != nil || fi.Size() != int64(len(big)) {
		t.Fatalf("Stat = %v, %v", fi, err)
	}
	if n != 0 {
		t.Fatalf("Stat read %d bytes; it should read only the 4-byte trailer (ReadAt)", n)
	}
	get(t, f, "icons/big.svg", map[string]string{"Accept-Encoding": "gzip"}) // hashes it once, sends it once
	if n != 2*len(stored) {
		t.Fatalf("first serve read %d bytes, want %d (hash once + send)", n, 2*len(stored))
	}
	n = 0
	w := get(t, f, "icons/big.svg", map[string]string{"Accept-Encoding": "gzip"})
	if n != len(stored) || w.Body.Len() != len(stored) {
		t.Fatalf("second serve read %d bytes and sent %d, want %d each", n, w.Body.Len(), len(stored))
	}
}

// Windows' own list of file types (the registry, which any program can change) never decides what HOPS's pages are sent
// as (A20-8): a wrong .css there left them with no styling, as browsers refuse a style sheet sent as another type.
func TestTheComputersFileTypesNeverChangeHOPSsOwn(t *testing.T) {
	for ext, want := range builtinTypes {
		was := mime.TypeByExtension(ext)
		if err := mime.AddExtensionType(ext, "application/x-something-else"); err != nil { // as a registry entry does
			t.Fatal(err)
		}
		got := contentType("app" + ext)
		if was == "" {
			was = want
		}
		if err := mime.AddExtensionType(ext, was); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s is sent as %q, want %q", ext, got, want)
		}
	}
}
