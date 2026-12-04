package api

import (
	"bytes"
	"context"
	"image/color"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// The icon picker's "From address": the server fetches a pasted picture
// address once (the lookup's fetcher and SSRF policy), shows it as a preview,
// and Add saves it into Uploads (or the category sent, Task 95) with a found
// icon's de-duplication. Every refusal says what happened and what to do next.

func pictureSite(t *testing.T, pic []byte) *httptest.Server {
	t.Helper()
	big := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, settings.MB+10)...)
	mux := http.NewServeMux()
	mux.HandleFunc("/logo.png", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pic)
	})
	// A picture sent with a wrong type: its bytes decide.
	mux.HandleFunc("/mislabelled", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(pic)
	})
	mux.HandleFunc("/page", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<!doctype html><html><head><title>Gallery</title></head><body><img src=/logo.png></body></html>"))
	})
	mux.HandleFunc("/data.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"a":1}`))
	})
	mux.HandleFunc("/huge.png", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(big)
	})
	mux.HandleFunc("/missing.png", func(w http.ResponseWriter, _ *http.Request) {
		http.NotFound(w, nil)
	})
	mux.HandleFunc("/moved", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/logo.png", http.StatusFound)
	})
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/loop", http.StatusFound)
	})
	mux.HandleFunc("/to-metadata", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/icon.png", http.StatusFound)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func setIconLimit(t *testing.T, r *Router, n int) {
	t.Helper()
	if _, err := r.settings.Set(context.Background(), settings.KeyUploadMaxBytesIcon, strconv.Itoa(n)); err != nil {
		t.Fatal(err)
	}
}

func TestIconFromAddress_PreviewThenAddOnce(t *testing.T) {
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	pic := solidPNG(t, color.RGBA{10, 120, 200, 255})
	srv := pictureSite(t, pic)

	for _, path := range []string{"/logo.png", "/mislabelled", "/moved"} {
		code, prev := c.do("POST", "/api/icons/from-address", map[string]any{"url": srv.URL + path})
		data, _ := prev["dataUrl"].(string)
		if code != 200 || !strings.HasPrefix(data, "data:image/png;base64,") {
			t.Fatalf("%s preview: %d %v", path, code, prev)
		}
	}
	if n := foundIconCount(t, db); n != 0 {
		t.Fatalf("a preview saved %d icons; only Add saves", n)
	}
	_, prev := c.do("POST", "/api/icons/from-address", map[string]any{"url": srv.URL + "/logo.png"})
	code, saved := c.do("POST", "/api/icons/from-address", map[string]any{"dataUrl": prev["dataUrl"], "name": "Logo"})
	url, _ := saved["url"].(string)
	if code != 200 || saved["created"] != true || !strings.HasPrefix(url, "/icons/addr-") || saved["name"] != "Logo" || saved["id"] == "" {
		t.Fatalf("add: %d %v", code, saved)
	}
	var cat string
	if err := db.QueryRow("SELECT category_id FROM icons WHERE id = ?", saved["id"]).Scan(&cat); err != nil || cat != database.UploadsCategoryID {
		t.Fatalf("saved in %q (%v), want Uploads (no category sent, Task 95)", cat, err)
	}

	// The same picture again, by address or as a page's favicon: the one icon, not a copy;
	// the first saved wins, so it keeps its "From an address" id.
	code, again := c.do("POST", "/api/icons/from-address", map[string]any{"dataUrl": prev["dataUrl"], "name": "Logo again"})
	if code != 200 || again["created"] != false || again["url"] != url || again["id"] != saved["id"] || again["name"] != "Logo" {
		t.Fatalf("duplicate add: %d %v (want the existing icon, %s)", code, again, url)
	}
	code, fav := c.do("POST", "/api/icons/found", map[string]any{"dataUrl": prev["dataUrl"], "name": "Favicon"})
	if code != 200 || fav["url"] != url || fav["created"] != false {
		t.Fatalf("the same picture as a favicon: %d %v", code, fav)
	}
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM icons WHERE image_url = ?", url).Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d library icons for one picture (%v), want 1", n, err)
	}
}

func TestIconFromAddress_RefusalsSayWhatToDo(t *testing.T) {
	r, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	setIconLimit(t, r, settings.MB)
	srv := pictureSite(t, solidPNG(t, color.Black))
	for _, tc := range []struct {
		path string
		code int
		want []string
	}{
		{"/page", 400, []string{"didn't return a picture (it returned a web page)", "right-click the picture › Copy image address"}},
		{"/data.json", 400, []string{"didn't return a picture (it returned application/json)", "Copy image address"}},
		{"/huge.png", 413, []string{"larger than the largest icon file allowed (1 MB)", "Settings › Global settings › Uploads"}},
		{"/missing.png", 400, []string{"answered with an error (HTTP 404 Not Found)", "Copy image address"}},
		{"/loop", 400, []string{"Couldn't get the picture from that address: more than 3 redirects"}},
		{"/to-metadata", 400, []string{"Couldn't get the picture from that address: HOPS does not connect to that kind of address"}},
	} {
		code, resp := c.do("POST", "/api/icons/from-address", map[string]any{"url": srv.URL + tc.path})
		msg, _ := resp["error"].(string)
		if code != tc.code {
			t.Errorf("%s: %d %v, want %d", tc.path, code, resp, tc.code)
		}
		for _, w := range tc.want {
			if !strings.Contains(msg, w) {
				t.Errorf("%s: %q lacks %q", tc.path, msg, w)
			}
		}
	}
	for _, bad := range []string{"", "ftp://example.invalid/x.png", "logo.png", "file:///etc/passwd"} {
		code, resp := c.do("POST", "/api/icons/from-address", map[string]any{"url": bad})
		if msg, _ := resp["error"].(string); code != 400 || !strings.Contains(msg, "starting with http:// or https://") {
			t.Errorf("%q: %d %v", bad, code, resp)
		}
	}
	// A picture HOPS can't read (PNG header, garbage after) is refused at the preview, in words.
	code, resp := c.do("POST", "/api/icons/from-address", map[string]any{"dataUrl": "data:image/png;base64,iVBORw0KGgpnYXJiYWdl", "name": "x"})
	if msg, _ := resp["error"].(string); code != 400 || !strings.Contains(msg, "the icon isn't a picture HOPS can read") {
		t.Errorf("garbage add: %d %v", code, resp)
	}
	if n := foundIconCount(t, db); n != 0 {
		t.Fatalf("%d icons saved by refusals", n)
	}
}

// A data: address of a picture near the icon limit is not cut off by the
// default 1 MiB body cap (the route enforces its own limit).
func TestIconFromAddress_TakesAnIconSizedBody(t *testing.T) {
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	body := "data:image/png;base64," + strings.Repeat("A", 1500*1024)
	code, resp := c.do("POST", "/api/icons/from-address", map[string]any{"dataUrl": body, "name": "x"})
	if msg, _ := resp["error"].(string); code == http.StatusRequestEntityTooLarge || strings.Contains(msg, "more than HOPS accepts in one go") {
		t.Fatalf("a 1.5 MB picture was cut off by the default cap: %d %v", code, resp)
	}
}

// The same picture as a page's favicon first, then From address: the favicon's
// icon is reused and keeps its source (the first saved wins).
func TestIconFromAddress_FaviconFirstWins(t *testing.T) {
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	srv := pictureSite(t, solidPNG(t, color.RGBA{1, 2, 3, 255}))
	_, prev := c.do("POST", "/api/icons/from-address", map[string]any{"url": srv.URL + "/logo.png"})
	code, fav := c.do("POST", "/api/icons/found", map[string]any{"dataUrl": prev["dataUrl"], "name": "Favicon"})
	favURL, _ := fav["url"].(string)
	if code != 200 || !strings.HasPrefix(favURL, "/icons/found-") || fav["created"] != true {
		t.Fatalf("favicon: %d %v", code, fav)
	}
	code, addr := c.do("POST", "/api/icons/from-address", map[string]any{"dataUrl": prev["dataUrl"], "name": "Logo"})
	if code != 200 || addr["url"] != favURL || addr["created"] != false || !strings.HasPrefix(addr["id"].(string), "found-") || addr["name"] != "Favicon" {
		t.Fatalf("address after favicon: %d %v, want the favicon's icon", code, addr)
	}
	if n := foundIconCount(t, db); n != 1 {
		t.Fatalf("%d icons for one picture", n)
	}
}

// An SVG fetched From address is kept as SVG and served like an uploaded SVG
// (the sandbox asset CSP); an XML answer that is not an SVG is not a picture.
func TestIconFromAddress_SVG(t *testing.T) {
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	svg := `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"><rect width="16" height="16" fill="red"/></svg>`
	mux := http.NewServeMux()
	mux.HandleFunc("/logo.svg", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write([]byte(svg))
	})
	mux.HandleFunc("/feed.xml", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = w.Write([]byte(`<?xml version="1.0"?><rss><channel><title>x</title></channel></rss>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	code, prev := c.do("POST", "/api/icons/from-address", map[string]any{"url": srv.URL + "/logo.svg"})
	if code != 200 || !strings.HasPrefix(prev["dataUrl"].(string), "data:image/svg+xml;base64,") {
		t.Fatalf("svg preview: %d %v", code, prev)
	}
	code, saved := c.do("POST", "/api/icons/from-address", map[string]any{"dataUrl": prev["dataUrl"], "name": "Logo"})
	url, _ := saved["url"].(string)
	if code != 200 || !strings.HasSuffix(url, ".svg") {
		t.Fatalf("svg add: %d %v", code, saved)
	}
	req := httptest.NewRequest("GET", url, nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/svg+xml" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("served svg: %d %v", w.Code, w.Header())
	}

	code, resp := c.do("POST", "/api/icons/from-address", map[string]any{"url": srv.URL + "/feed.xml"})
	if msg, _ := resp["error"].(string); code != 400 || !strings.Contains(msg, "didn't return a picture") {
		t.Fatalf("xml: %d %v", code, resp)
	}
}

// A body over the route's own limit is refused with the worded message.
func TestIconFromAddress_BodyOverItsLimit(t *testing.T) {
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	setIconLimit(t, r, settings.MB)
	body := "data:image/png;base64," + strings.Repeat("A", 2*settings.MB)
	code, resp := c.do("POST", "/api/icons/from-address", map[string]any{"dataUrl": body, "name": "x"})
	if msg, _ := resp["error"].(string); code != http.StatusRequestEntityTooLarge || !strings.Contains(msg, "the largest icon file allowed is 1 MB") {
		t.Fatalf("over the limit: %d %v", code, resp)
	}
}

// From address puts the picture in the category sent (Uploads when none, Task 95), and
// refuses one that doesn't exist before anything is saved (Task 68b fix round 1, UI3).
func TestIconFromAddress_IntoTheChosenCategory(t *testing.T) {
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	srv := pictureSite(t, solidPNG(t, color.RGBA{1, 2, 3, 255}))
	_, prev := c.do("POST", "/api/icons/from-address", map[string]any{"url": srv.URL + "/logo.png"})
	code, resp := c.do("POST", "/api/icons/from-address", map[string]any{"dataUrl": prev["dataUrl"], "name": "Logo", "category": "no-such-category"})
	if msg, _ := resp["error"].(string); code != 400 || !strings.Contains(msg, "That category doesn't exist") {
		t.Fatalf("unknown category: %d %v", code, resp)
	}
	if n := foundIconCount(t, db); n != 0 {
		t.Fatalf("a refused add saved %d icons", n)
	}
	code, saved := c.do("POST", "/api/icons/from-address", map[string]any{"dataUrl": prev["dataUrl"], "name": "Logo", "category": "uploads"})
	if code != 200 || saved["created"] != true {
		t.Fatalf("add: %d %v", code, saved)
	}
	var cat string
	if err := db.QueryRow("SELECT category_id FROM icons WHERE id = ?", saved["id"]).Scan(&cat); err != nil || cat != "uploads" {
		t.Fatalf("saved in %q (%v), want uploads", cat, err)
	}
}
