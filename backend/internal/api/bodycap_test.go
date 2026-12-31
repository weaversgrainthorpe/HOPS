package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLoginBodyOver4KiBRefused(t *testing.T) {
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	post := func(pw string) *httptest.ResponseRecorder {
		b, _ := json.Marshal(map[string]string{"password": pw})
		req := httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	if w := post(strings.Repeat("x", 5000)); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("5000-byte login: %d %s, want 413", w.Code, w.Body)
	}
	if w := post(strings.Repeat("x", 300)); w.Code != http.StatusUnauthorized {
		t.Errorf("300-byte wrong password: %d, want 401", w.Code)
	}
	// Declared length unknown (chunked): the reader's cap still answers 413.
	req := httptest.NewRequest("POST", "/api/auth/login", strings.NewReader(`{"password":"`+strings.Repeat("x", 5000)+`"}`))
	req.ContentLength = -1
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge || !strings.Contains(w.Body.String(), "sign-in details are too long") {
		t.Errorf("chunked 5000-byte login: %d %s", w.Code, w.Body)
	}
}

func TestDefaultCapOnEveryOtherRoute(t *testing.T) {
	rt, h, _ := setupTestRouterInDir(t, t.TempDir())
	session, csrf := loginTestUserWithCSRF(t, h)
	big := bytes.Repeat([]byte("a"), 2<<20)
	n := 0
	for _, p := range rt.routes {
		if _, own := ownBodyCap[p]; own {
			continue
		}
		for _, method := range []string{"POST", "PUT"} {
			for _, signedIn := range []bool{true, false} {
				req := httptest.NewRequest(method, concretePath(p), bytes.NewReader(big))
				req.Header.Set("Content-Type", "application/json")
				if signedIn {
					req = authedRequest(method, concretePath(p), bytes.NewReader(big), session, csrf)
					req.Header.Set("Content-Type", "application/json")
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)
				if w.Code != http.StatusRequestEntityTooLarge {
					t.Errorf("%s %s (signed in %v) with 2 MiB: %d, want 413", method, p, signedIn, w.Code)
				}
				if !strings.Contains(w.Body.String(), "more than HOPS accepts in one go (1 MB)") {
					t.Errorf("%s %s: 413 body %q", method, p, w.Body)
				}
				n++
			}
		}
	}
	if n < 100 {
		t.Errorf("only %d requests tried: routes not enumerated", n)
	}
}

func TestOwnCapRoutesTakeMoreThanTheDefault(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	d := v3Body(t, c, "d1")
	var kids []any
	for i := 0; i < 1700; i++ {
		tl := tablesTile(fmt.Sprintf("pad-%d", i), 0, 0)
		delete(tl, "placement") // an item inside a folder has no place of its own
		tl["description"] = strings.Repeat("d", 1900)
		kids = append(kids, tl)
	}
	folder := map[string]any{"id": "pad-folder", "kind": "folder", "name": "Pad", "size": "medium",
		"placement": map[string]any{"x": 0, "y": 18, "w": 6, "h": 12},
		"folder": map[string]any{"open": true, "contentSize": "medium", "showTitle": true, "stopsStatusChecks": false,
			"items": kids}}
	addToFirstTab(d, folder)
	b, _ := json.Marshal(saveBody(d, d["revision"]))
	if len(b) < 3<<20 {
		t.Fatalf("test body is only %d bytes", len(b))
	}
	code, body := c.raw("PUT", "/api/dashboards/d1", b, "application/json")
	if code == http.StatusRequestEntityTooLarge {
		t.Fatalf("3 MiB dashboard PUT refused with 413: %s", body)
	}
	if code != 200 {
		t.Fatalf("3 MiB dashboard PUT answered %d, want 200: %.300s", code, body)
	}
	if got := len(itemByID(v3Body(t, c, "d1"), "pad-folder")["folder"].(map[string]any)["items"].([]any)); got != 1700 {
		t.Fatalf("the saved folder holds %d tiles, want 1700", got)
	}

	// The same dashboard saved as a new one (the conflict banner's Save as a new dashboard): what a save takes. A new
	// dashboard's name and address keep the small limit.
	b, _ = json.Marshal(saveAsNewBody(v3Body(t, c, "d1")))
	if code, body := c.raw("POST", "/api/dashboards", b, "application/json"); code != 200 {
		t.Errorf("%d bytes saved as a new dashboard answered %d, want 200: %.300s", len(b), code, body)
	}
	b, _ = json.Marshal(map[string]any{"name": strings.Repeat("n", 2<<20), "path": "/long"})
	if code, body := c.raw("POST", "/api/dashboards", b, "application/json"); code != http.StatusRequestEntityTooLarge ||
		!strings.Contains(string(body), "(1 MB)") {
		t.Errorf("a name of 2 MiB answered %d, want 413 at 1 MB: %.300s", code, body)
	}

	// The import's own cap, on the tables (phase 3.9 b12y): the old copy's import is gone.
	_, tables, _ := tablesInstall(t, "v2_basic.v31.json")
	file := bytes.Repeat([]byte("x"), 3<<20)
	if code, _ := newClient(t, tables).importFile(file); code == http.StatusRequestEntityTooLarge {
		t.Errorf("3 MiB config import refused with 413")
	}
}

func TestOwnBodyCapListMatchesRoutes(t *testing.T) {
	rt, _, _ := setupTestRouterInDir(t, t.TempDir())
	registered := map[string]bool{}
	for _, p := range rt.routes {
		registered[p] = true
	}
	for p, why := range ownBodyCap {
		if !registered[p] {
			t.Errorf("ownBodyCap lists %q, which is not a registered route", p)
		}
		if why == "" {
			t.Errorf("ownBodyCap %q has no reason", p)
		}
	}
}

func TestChangePasswordBodyCapped(t *testing.T) {
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	session, csrf := loginTestUserWithCSRF(t, h)
	b, _ := json.Marshal(map[string]string{"oldPassword": "admin", "newPassword": strings.Repeat("n", 5000)})
	req := authedRequest("POST", "/api/auth/change-password", bytes.NewReader(b), session, csrf)
	req.Header.Set("Content-Type", "application/json")
	req.ContentLength = -1 // reach the handler's own cap, not capBody's up-front refusal
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge || !strings.Contains(w.Body.String(), "password details are too long") {
		t.Errorf("5000-byte change-password: %d %s", w.Code, w.Body)
	}
}

func TestClientBucketIPv6Slash64(t *testing.T) {
	same := [][2]string{{"2001:db8:1:2::a", "2001:db8:1:2:ffff::1"}}
	for _, p := range same {
		if clientBucket(p[0]) != clientBucket(p[1]) {
			t.Errorf("%s and %s are in different buckets", p[0], p[1])
		}
	}
	if clientBucket("2001:db8:1:2::a") == clientBucket("2001:db8:1:3::1") {
		t.Error("different /64s share a bucket")
	}
	if got := clientBucket("2001:db8:1:2::a"); got != "2001:db8:1:2::/64" {
		t.Errorf("bucket = %q", got)
	}
	for in, want := range map[string]string{
		"192.0.2.7":          "192.0.2.7",
		"::ffff:192.0.2.7":   "192.0.2.7",
		"3f2a9c1de0b44a7788": "3f2a9c1de0b44a7788",
	} {
		if got := clientBucket(in); got != want {
			t.Errorf("clientBucket(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLoginLimitSharedAcrossOneSlash64(t *testing.T) {
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	try := func(i int) int {
		b, _ := json.Marshal(map[string]string{"password": "wrong"})
		req := httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = fmt.Sprintf("[2001:db8:1:2::%x]:5555", i+1)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Code
	}
	for i := 0; i < 20; i++ {
		if c := try(i); c != http.StatusUnauthorized {
			t.Fatalf("attempt %d: %d, want 401", i+1, c)
		}
	}
	if c := try(20); c != http.StatusTooManyRequests {
		t.Errorf("21st attempt from the same /64: %d, want 429", c)
	}
}
