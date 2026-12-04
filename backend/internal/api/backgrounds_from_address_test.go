package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// "From address" for backgrounds: the server fetches a pasted picture address
// once (the harness's own server here: no outside host), shows it as a
// preview, and Add copies it into Your backgrounds, so it works with no
// internet. The same picture twice is one background; every refusal says
// what happened and what to do next.

const bgFromAddress = "/api/backgrounds/from-address"

func TestBackgroundFromAddress_PreviewThenAddOnce(t *testing.T) {
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	srv := pictureSite(t, solidPNG(t, color.RGBA{10, 120, 200, 255}))

	code, prev := c.do("POST", bgFromAddress, map[string]any{"url": srv.URL + "/logo.png"})
	data, _ := prev["dataUrl"].(string)
	if code != 200 || !strings.HasPrefix(data, "data:image/png;base64,") {
		t.Fatalf("preview: %d %v", code, prev)
	}
	// A preview saves nothing.
	assertNoBackgroundFiles(t, r)

	code, saved := c.do("POST", bgFromAddress, map[string]any{"dataUrl": data, "name": "Sky"})
	url, _ := saved["url"].(string)
	if code != 200 || saved["created"] != true || !strings.HasPrefix(url, "/backgrounds/addr-") || saved["name"] != "Sky" || saved["category"] != "uploaded" {
		t.Fatalf("add: %d %v", code, saved)
	}
	if _, err := os.Stat(filepath.Join(r.config.DataDir, "backgrounds", filepath.Base(url))); err != nil {
		t.Fatalf("the picture is not stored in HOPS: %v", err)
	}
	// Listed as one of Your backgrounds.
	code, list := c.do("GET", "/api/backgrounds", nil)
	if code != 200 || !strings.Contains(stringify(list), url) {
		t.Fatalf("not listed: %d %v", code, list)
	}

	// The same picture again: the one background, not a copy.
	code, again := c.do("POST", bgFromAddress, map[string]any{"dataUrl": data, "name": "Sky again"})
	if code != 200 || again["created"] != false || again["url"] != url || again["name"] != "Sky" {
		t.Fatalf("duplicate add: %d %v (want the existing %s)", code, again, url)
	}
}

func TestBackgroundFromAddress_RefusalsSayWhatToDo(t *testing.T) {
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	if _, err := r.settings.Set(context.Background(), settings.KeyUploadMaxBytesBackground, strconv.Itoa(settings.MB)); err != nil {
		t.Fatal(err)
	}
	srv := pictureSite(t, solidPNG(t, color.Black))
	svg := `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"><rect width="16" height="16" fill="red"/></svg>`
	mux := http.NewServeMux()
	mux.HandleFunc("/logo.svg", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write([]byte(svg))
	})
	svgSrv := httptest.NewServer(mux)
	defer svgSrv.Close()

	for _, tc := range []struct {
		url  string
		code int
		want []string
	}{
		{srv.URL + "/page", 400, []string{"didn't return a picture (it returned a web page)", "Copy image address"}},
		{srv.URL + "/huge.png", 413, []string{"larger than the largest background image allowed (1 MB)", "Settings › Global settings › Uploads"}},
		{srv.URL + "/missing.png", 400, []string{"answered with an error (HTTP 404 Not Found)"}},
		{svgSrv.URL + "/logo.svg", 400, []string{"a background can be a JPEG, PNG, GIF or WebP picture", "Choose another background"}},
		{"ftp://example.invalid/x.png", 400, []string{"starting with http:// or https://"}},
	} {
		code, resp := c.do("POST", bgFromAddress, map[string]any{"url": tc.url})
		msg, _ := resp["error"].(string)
		if code != tc.code {
			t.Errorf("%s: %d %v, want %d", tc.url, code, resp, tc.code)
		}
		for _, w := range tc.want {
			if !strings.Contains(msg, w) {
				t.Errorf("%s: %q lacks %q", tc.url, msg, w)
			}
		}
	}

	_, prev := c.do("POST", bgFromAddress, map[string]any{"url": srv.URL + "/logo.png"})
	for _, tc := range []struct {
		body map[string]any
		want string
	}{
		{map[string]any{"dataUrl": prev["dataUrl"], "name": "  "}, "Give the background a name"},
		{map[string]any{"dataUrl": prev["dataUrl"], "name": "X", "category": "no-such-category"}, "That category doesn't exist"},
		{map[string]any{"dataUrl": "data:image/png;base64,iVBORw0KGgpnYXJiYWdl", "name": "X"}, "isn't a picture a background can be"},
	} {
		code, resp := c.do("POST", bgFromAddress, tc.body)
		if msg, _ := resp["error"].(string); code != 400 || !strings.Contains(msg, tc.want) {
			t.Errorf("%v: %d %v, want %q", tc.body["name"], code, resp, tc.want)
		}
	}
	// Refusals leave nothing behind (no folder, or an empty one).
	assertNoBackgroundFiles(t, r)
}

func stringify(v any) string {
	var b strings.Builder
	var walk func(any)
	walk = func(x any) {
		switch t := x.(type) {
		case map[string]any:
			for k, e := range t {
				b.WriteString(k + "=")
				walk(e)
				b.WriteString(";")
			}
		case []any:
			for _, e := range t {
				walk(e)
			}
		case string:
			b.WriteString(t)
		}
	}
	walk(v)
	return b.String()
}

// assertNoBackgroundFiles fails when the backgrounds folder holds any file (a missing folder is empty).
func assertNoBackgroundFiles(t *testing.T, r *Router) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(r.config.DataDir, "backgrounds"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("reading the backgrounds folder: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("%d files were left in the backgrounds folder", len(entries))
	}
}

// The address policy and fetch limits are the icons' (the shared fetcher), said in words on this
// route too: a blocked address, a redirect to one, a redirect loop. Nothing is saved.
func TestBackgroundFromAddress_BlockedAndRedirects(t *testing.T) {
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	srv := pictureSite(t, solidPNG(t, color.Black))
	for _, tc := range []struct{ url, want string }{
		{"http://169.254.169.254/latest/meta-data/x.png", "HOPS does not connect to that kind of address"},
		{srv.URL + "/to-metadata", "HOPS does not connect to that kind of address"},
		{srv.URL + "/loop", "more than 3 redirects"},
	} {
		code, resp := c.do("POST", bgFromAddress, map[string]any{"url": tc.url})
		if msg, _ := resp["error"].(string); code != 400 || !strings.Contains(msg, tc.want) {
			t.Errorf("%s: %d %v, want %q", tc.url, code, resp, tc.want)
		}
	}
	assertNoBackgroundFiles(t, r)
}

// Add takes the category sent (HOPS's pages always send Uploads, Task 95); a name or a picture over its limit is refused.
func TestBackgroundFromAddress_CategoryNameAndLimit(t *testing.T) {
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	srv := pictureSite(t, solidPNG(t, color.RGBA{9, 8, 7, 255}))
	_, prev := c.do("POST", bgFromAddress, map[string]any{"url": srv.URL + "/logo.png"})
	code, resp := c.do("POST", bgFromAddress, map[string]any{"dataUrl": prev["dataUrl"], "name": strings.Repeat("n", maxIconNameLen+1)})
	if msg, _ := resp["error"].(string); code != 400 || !strings.Contains(msg, "The name is too long") {
		t.Errorf("long name: %d %v", code, resp)
	}
	code, saved := c.do("POST", bgFromAddress, map[string]any{"dataUrl": prev["dataUrl"], "name": "Sea", "category": "network"})
	if code != 200 || saved["category"] != "network" {
		t.Fatalf("into network: %d %v", code, saved)
	}

	// Over the background limit: refused with the limit (413), nothing more saved.
	if _, err := r.settings.Set(context.Background(), settings.KeyUploadMaxBytesBackground, strconv.Itoa(settings.MB)); err != nil {
		t.Fatal(err)
	}
	big := make([]byte, settings.MB+10)
	copy(big, solidPNG(t, color.White))
	code, resp = c.do("POST", bgFromAddress, map[string]any{"dataUrl": "data:image/png;base64," + base64.StdEncoding.EncodeToString(big), "name": "Big"})
	if msg, _ := resp["error"].(string); code != 413 || !strings.Contains(msg, "background image allowed") {
		t.Errorf("over the limit: %d %v", code, resp)
	}
}

// A JPEG that claims to be a PNG says so in the upload's words, once.
func TestBackgroundFromAddress_TypeMismatchWords(t *testing.T) {
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil); err != nil {
		t.Fatal(err)
	}
	code, resp := c.do("POST", bgFromAddress, map[string]any{"dataUrl": "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes()), "name": "X"})
	msg, _ := resp["error"].(string)
	if code != 400 || msg != "The background couldn't be added: it's really a JPEG but says it is a PNG. Choose another background." {
		t.Errorf("mismatch: %d %q", code, msg)
	}
}

// Two identical Adds at once (a double click, two tabs): one background, one file.
func TestBackgroundFromAddress_ConcurrentIdenticalAdds(t *testing.T) {
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	srv := pictureSite(t, solidPNG(t, color.RGBA{50, 60, 70, 255}))
	_, prev := c.do("POST", bgFromAddress, map[string]any{"url": srv.URL + "/logo.png"})
	const n = 8
	var wg sync.WaitGroup
	codes := make([]int, n)
	created := make([]bool, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code, out := c.do("POST", bgFromAddress, map[string]any{"dataUrl": prev["dataUrl"], "name": fmt.Sprintf("Copy %d", i)})
			codes[i] = code
			created[i] = out["created"] == true
		}()
	}
	wg.Wait()
	made := 0
	for i := range n {
		if codes[i] != 200 {
			t.Fatalf("add %d: %d", i, codes[i])
		}
		if created[i] {
			made++
		}
	}
	if made != 1 {
		t.Fatalf("%d adds said they made it, want 1", made)
	}
	data, err := r.loadBackgroundData()
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Images) != 1 {
		t.Fatalf("%d records for one picture", len(data.Images))
	}
	entries, _ := os.ReadDir(filepath.Join(r.config.DataDir, "backgrounds"))
	if len(entries) != 1 {
		t.Fatalf("%d files for one picture", len(entries))
	}
}

// Signed out: refused before anything is fetched or saved.
func TestBackgroundFromAddress_SignedOut(t *testing.T) {
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	req := httptest.NewRequest("POST", bgFromAddress, strings.NewReader(`{"url":"http://example.invalid/x.png"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized && w.Code != http.StatusForbidden {
		t.Fatalf("signed out: %d %s", w.Code, w.Body.String())
	}
	assertNoBackgroundFiles(t, r)
}
