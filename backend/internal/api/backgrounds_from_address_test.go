package api

import (
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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
	if _, err := os.Stat(filepath.Join(r.config.DataDir, "backgrounds")); err == nil {
		entries, _ := os.ReadDir(filepath.Join(r.config.DataDir, "backgrounds"))
		if len(entries) != 0 {
			t.Fatalf("a preview saved %d files", len(entries))
		}
	}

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
	if err := r.settings.Set(settings.KeyUploadMaxBytesBackground, strconv.Itoa(settings.MB)); err != nil {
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
		{svgSrv.URL + "/logo.svg", 400, []string{"a background can be a JPEG, PNG, GIF or WebP picture", "Choose another picture"}},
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
		{map[string]any{"dataUrl": prev["dataUrl"], "name": "  "}, "Give the picture a name"},
		{map[string]any{"dataUrl": prev["dataUrl"], "name": "X", "category": "no-such-category"}, "That category doesn't exist"},
		{map[string]any{"dataUrl": "data:image/png;base64,iVBORw0KGgpnYXJiYWdl", "name": "X"}, "isn't a picture HOPS can read"},
	} {
		code, resp := c.do("POST", bgFromAddress, tc.body)
		if msg, _ := resp["error"].(string); code != 400 || !strings.Contains(msg, tc.want) {
			t.Errorf("%v: %d %v, want %q", tc.body["name"], code, resp, tc.want)
		}
	}
	// Refusals leave nothing behind.
	entries, _ := os.ReadDir(filepath.Join(r.config.DataDir, "backgrounds"))
	if len(entries) != 0 {
		t.Fatalf("refusals left %d files", len(entries))
	}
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
