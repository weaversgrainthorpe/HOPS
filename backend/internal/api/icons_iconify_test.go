package api

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

// Every built-in icon set's icons are served by HOPS itself (no internet), to anyone (a visitor's
// tiles draw them): Font Awesome since Task 144, Material Design and Simple Icons since Task 171.
func TestServeIconifySet(t *testing.T) {
	r := &Router{}
	get := func(url string) (int, map[string]any) {
		w := httptest.NewRecorder()
		r.serveIconifySet(w, httptest.NewRequest("GET", url, nil))
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	code, out := get("/api/icons/iconify/fa6-solid.json?icons=gauge-high,no-such-icon")
	if code != 200 {
		t.Fatalf("code %d %v", code, out)
	}
	icons, _ := out["icons"].(map[string]any)
	if icons["gauge-high"] == nil {
		t.Errorf("gauge-high missing: %v", out)
	}
	if nf, _ := out["not_found"].([]any); len(nf) != 1 {
		t.Errorf("not_found = %v", out["not_found"])
	}
	for _, ok := range []struct{ url, name string }{
		{"/api/icons/iconify/mdi.json?icons=server,test-tube", "test-tube"},
		{"/api/icons/iconify/simple-icons.json?icons=github,plex", "plex"},
	} {
		w := httptest.NewRecorder()
		r.serveIconifySet(w, httptest.NewRequest("GET", ok.url, nil))
		var out struct {
			Icons map[string]any `json:"icons"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		if w.Code != 200 || out.Icons[ok.name] == nil {
			t.Errorf("%s: code %d, %s missing", ok.url, w.Code, ok.name)
		}
		// The same cache answer as Font Awesome's.
		if cc := w.Header().Get("Cache-Control"); cc != "public, max-age=86400" {
			t.Errorf("%s: Cache-Control %q", ok.url, cc)
		}
	}
	for _, bad := range []string{
		"/api/icons/iconify/logos.json?icons=docker",        // a set HOPS doesn't include: never fetched from anywhere
		"/api/icons/iconify/fa6-solid.json?icons=../x",      // not a name
		"/api/icons/iconify/fa6-solid.json",                 // no names
		"/api/icons/iconify/fa6-solid.svg?icons=gauge-high", // not .json
	} {
		if code, _ := get(bad); code < 400 {
			t.Errorf("%s: code %d", bad, code)
		}
	}
	many := "a"
	for i := 0; i < 250; i++ {
		many += ",a"
	}
	if code, _ := get("/api/icons/iconify/fa6-solid.json?icons=" + many); code != 400 {
		t.Errorf("too many icons: code %d", code)
	}
}
