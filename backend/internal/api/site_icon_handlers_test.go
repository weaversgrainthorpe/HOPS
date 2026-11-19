package api

import (
	"bytes"
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Task 89: POST /api/discovery/site-icon, the site's icon from its address,
// against fake 127.0.0.1 sites only; and the pictures a fingerprint and a
// detector store with their icon numbers.

var siteIconBytes = append([]byte("\x89PNG\r\n\x1a\n"), []byte(strings.Repeat("site-icon", 8))...)

func fakeIconSite(t *testing.T, withIcon bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html><head><title>App</title></head><body>hi</body></html>"))
		case r.URL.Path == "/favicon.ico" && withIcon:
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(siteIconBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

const siteIconPath = "/api/discovery/site-icon"

func TestSiteIcon_Endpoint(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)

	// An icon: its picture and its (internal) number.
	srv := fakeIconSite(t, true)
	code, out := c.do("POST", siteIconPath, map[string]any{"url": srv.URL})
	if code != 200 || out["reached"] != true || out["problem"] != nil || out["known"] != nil {
		t.Fatalf("icon: %d %v", code, out)
	}
	pic, _ := out["dataUrl"].(string)
	if !strings.HasPrefix(pic, "data:image/png;base64,") {
		t.Fatalf("picture %q", pic)
	}
	hash, ok := out["hash"].(float64)
	if !ok {
		t.Fatalf("no number: %v", out)
	}

	// No icon.
	code, out = c.do("POST", siteIconPath, map[string]any{"url": fakeIconSite(t, false).URL})
	if code != 200 || out["reached"] != true || out["problem"] != "no-icon" || out["hash"] != nil || out["dataUrl"] != nil {
		t.Fatalf("no icon: %d %v", code, out)
	}

	// No answer: a 200 that says so, with a reason in words.
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	closed := "http://" + l.Addr().String() + "/"
	l.Close()
	code, out = c.do("POST", siteIconPath, map[string]any{"url": closed})
	if code != 200 || out["reached"] != false || out["problem"] != "no-answer" || errText(out) == "" {
		t.Fatalf("no answer: %d %v", code, out)
	}

	// Already known: a fingerprint saved with that icon names it.
	code, fp := c.do("POST", fpPath, map[string]any{"hash": int32(hash), "name": "My App", "category": "other", "siteIcon": pic})
	if code != 201 || fp["hasSiteIcon"] != true || fp["siteIcon"] != nil {
		t.Fatalf("add with picture: %d %v", code, fp)
	}
	code, out = c.do("POST", siteIconPath, map[string]any{"url": srv.URL})
	known, _ := out["known"].(map[string]any)
	if code != 200 || known == nil || known["name"] != "My App" || known["source"] != "added" {
		t.Fatalf("known: %d %v", code, out)
	}

	// Refusals.
	for _, bad := range []any{map[string]any{"url": "ftp://x/"}, map[string]any{}, "not an object"} {
		if code, resp := c.do("POST", siteIconPath, bad); code != 400 {
			t.Errorf("%v: %d %v, want 400", bad, code, resp)
		}
	}
	if code, _ := c.do("GET", siteIconPath, nil); code != 405 {
		t.Errorf("GET: %d, want 405", code)
	}
}

// A detector that already declares the number is named too.
func TestSiteIcon_KnownByDetector(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	srv := fakeIconSite(t, true)
	_, out := c.do("POST", siteIconPath, map[string]any{"url": srv.URL})
	hash := int32(out["hash"].(float64))
	if code, det := c.do("POST", "/api/discovery/detectors", map[string]any{"name": "Claimer", "ports": []int{80}, "faviconHashes": []int32{hash}, "enabled": true}); code != 201 {
		t.Fatalf("detector: %d %v", code, det)
	}
	_, out = c.do("POST", siteIconPath, map[string]any{"url": srv.URL})
	known, _ := out["known"].(map[string]any)
	if known == nil || known["name"] != "Claimer" || known["source"] != "detector" || known["detectorId"] == nil {
		t.Fatalf("known: %v", out)
	}
}

// getRaw is a GET through the router with the session, returning the recorder.
func getRaw(t *testing.T, c *apiClient, path string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := authedRequest("GET", path, strings.NewReader(""), c.token, c.csrf)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, req)
	return w
}

const testPic = "data:image/png;base64,iVBORw0KGgpzaXRlLWljb25zaXRlLWljb25zaXRlLWljb24="

func TestFingerprint_SiteIconStoredServedAndKeptOnEdit(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	if code, out := c.do("POST", fpPath, map[string]any{"hash": 99, "name": "Pic", "category": "other", "siteIcon": testPic}); code != 201 || out["hasSiteIcon"] != true {
		t.Fatalf("add: %d %v", code, out)
	}
	if code, out := c.do("PATCH", fpPath+"/99", map[string]any{"name": "Pic 2", "siteIcon": "data:image/png;base64,AAAA"}); code != 200 || out["hasSiteIcon"] != true {
		t.Fatalf("edit: %d %v", code, out)
	}
	// The list carries no picture, only the flag (the Pi Zero tenet).
	raw := getRaw(t, c, fpPath, nil).Body.String()
	if strings.Contains(raw, "data:") || !strings.Contains(raw, `"hasSiteIcon":true`) {
		t.Fatalf("list: pictures inline or no flag: %.300s", raw)
	}
	// The picture endpoint: the stored bytes (the edit kept them), cached, never run as a page.
	w := getRaw(t, c, fpPath+"/99/site-icon", nil)
	want, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(testPic, "data:image/png;base64,"))
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || !bytes.Equal(w.Body.Bytes(), want) {
		t.Fatalf("picture: %d %q %q", w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
	etag := w.Header().Get("ETag")
	if etag == "" || w.Header().Get("Cache-Control") == "" || w.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("headers: %v", w.Header())
	}
	if w := getRaw(t, c, fpPath+"/99/site-icon", map[string]string{"If-None-Match": etag}); w.Code != http.StatusNotModified {
		t.Errorf("If-None-Match: %d, want 304", w.Code)
	}
	if code, _ := c.do("POST", fpPath, map[string]any{"hash": 98, "name": "No pic", "category": "other"}); code != 201 {
		t.Fatal(code)
	}
	if w := getRaw(t, c, fpPath+"/98/site-icon", nil); w.Code != 404 {
		t.Errorf("no picture: %d, want 404", w.Code)
	}
	// Signed out: refused.
	req := httptest.NewRequest("GET", fpPath+"/99/site-icon", nil)
	rw := httptest.NewRecorder()
	h.ServeHTTP(rw, req)
	if rw.Code != http.StatusUnauthorized {
		t.Errorf("signed out: %d, want 401", rw.Code)
	}
	// Only a picture is stored, and never one larger than a site icon HOPS reads.
	for _, bad := range []string{"javascript:alert(1)", "data:text/html;base64,PGI+", "data:image/png;base64," + strings.Repeat("A", 48*1024)} {
		if code, out := c.do("POST", fpPath, map[string]any{"hash": 100, "name": "Bad", "category": "other", "siteIcon": bad}); code != 400 {
			t.Errorf("%.30q: %d %v, want 400", bad, code, out)
		}
	}
}

func TestDetector_SiteIconPicturesStoredAndServed(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	code, det := c.do("POST", "/api/discovery/detectors", map[string]any{
		"name": "With pictures", "ports": []int{80}, "faviconHashes": []int32{11, 22},
		"faviconIcons": map[string]string{"11": testPic, "33": testPic}, "enabled": true,
	})
	if code != 201 {
		t.Fatalf("create: %d %v", code, det)
	}
	id := det["id"].(string)
	_, got := c.do("GET", "/api/discovery/detectors/"+id, nil)
	if p, _ := got["faviconPictured"].([]any); len(p) != 1 || p[0] != float64(11) || got["faviconIcons"] != nil {
		t.Fatalf("faviconPictured %v, faviconIcons %v: want [11] and no pictures", got["faviconPictured"], got["faviconIcons"])
	}
	if w := getRaw(t, c, "/api/discovery/detectors/"+id+"/site-icons/11", nil); w.Code != 200 || w.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("picture: %d %v", w.Code, w.Header())
	}
	if w := getRaw(t, c, "/api/discovery/detectors/"+id+"/site-icons/22", nil); w.Code != 404 {
		t.Errorf("no picture: %d", w.Code)
	}
	// A save without the pictures (the page never has them) keeps them.
	got["name"] = "Renamed"
	if code, out := c.do("PATCH", "/api/discovery/detectors/"+id, got); code != 200 {
		t.Fatalf("patch: %d %v", code, out)
	}
	if w := getRaw(t, c, "/api/discovery/detectors/"+id+"/site-icons/11", nil); w.Code != 200 {
		t.Fatalf("picture lost on a save without it: %d", w.Code)
	}
	// Removing a site icon removes its picture.
	got["faviconHashes"] = []int32{22}
	if code, out := c.do("PATCH", "/api/discovery/detectors/"+id, got); code != 200 {
		t.Fatalf("patch: %d %v", code, out)
	}
	if w := getRaw(t, c, "/api/discovery/detectors/"+id+"/site-icons/11", nil); w.Code != 404 {
		t.Fatalf("picture of a removed site icon still served: %d", w.Code)
	}
	// The list carries no pictures; a bundled detector's flag list is [], never null.
	raw := detectorListRaw(t, c)
	if strings.Contains(raw, "data:") || strings.Contains(raw, `"faviconPictured":null`) {
		t.Fatal("pictures inline, or faviconPictured null, in the list")
	}
	if code, out := c.do("POST", "/api/discovery/detectors", map[string]any{
		"name": "Bad picture", "ports": []int{80}, "faviconHashes": []int32{5}, "faviconIcons": map[string]string{"5": "data:text/html;base64,PGI+"},
	}); code != 400 {
		t.Fatalf("bad picture: %d %v", code, out)
	}
}

// The shared lookup rate and slots also bound Get icon (review N3).
func TestSiteIcon_RateAndConcurrencyLimits(t *testing.T) {
	srv := fakeIconSite(t, true)
	rt, h, _ := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, h)
	for i := 0; i < lookupAtOnce; i++ {
		rt.lookupSlots <- struct{}{}
	}
	if code, resp := c.do("POST", siteIconPath, map[string]any{"url": srv.URL}); code != 429 || !strings.Contains(errText(resp), "already looking up") {
		t.Errorf("slots full: %d %v, want 429", code, resp)
	}
	for i := 0; i < lookupAtOnce; i++ {
		<-rt.lookupSlots
	}
	limited := false
	for i := 0; i < lookupPerMinute+2; i++ {
		code, resp := c.do("POST", siteIconPath, map[string]any{"url": srv.URL})
		if code == 429 {
			if !strings.Contains(errText(resp), "Too many addresses") {
				t.Errorf("429 words: %v", resp)
			}
			limited = true
			break
		}
		if code != 200 {
			t.Fatalf("request %d: %d %v", i, code, resp)
		}
	}
	if !limited {
		t.Errorf("no 429 after %d requests in a minute", lookupPerMinute+2)
	}
}
