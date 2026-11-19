package api

import (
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
	if code != 201 || fp["siteIcon"] != pic {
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

func TestFingerprint_SiteIconStoredAndKeptOnEdit(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	pic := "data:image/png;base64,iVBORw0KGgpzaXRlLWljb25zaXRlLWljb25zaXRlLWljb24="
	if code, out := c.do("POST", fpPath, map[string]any{"hash": 99, "name": "Pic", "category": "other", "siteIcon": pic}); code != 201 || out["siteIcon"] != pic {
		t.Fatalf("add: %d %v", code, out)
	}
	if code, out := c.do("PATCH", fpPath+"/99", map[string]any{"name": "Pic 2", "siteIcon": "data:image/png;base64,AAAA"}); code != 200 || out["siteIcon"] != pic {
		t.Fatalf("edit must keep the stored picture: %d %v", code, out)
	}
	_, list := c.do("GET", fpPath, nil)
	found := false
	for _, r := range list["fingerprints"].([]any) {
		m := r.(map[string]any)
		if m["hash"] == float64(99) {
			found = m["siteIcon"] == pic
		}
	}
	if !found {
		t.Fatal("the list doesn't carry the picture")
	}
	// Only a picture is stored, and never one larger than a site icon HOPS reads.
	for _, bad := range []string{"javascript:alert(1)", "data:text/html;base64,PGI+", "data:image/png;base64," + strings.Repeat("A", 48*1024)} {
		if code, out := c.do("POST", fpPath, map[string]any{"hash": 100, "name": "Bad", "category": "other", "siteIcon": bad}); code != 400 {
			t.Errorf("%.30q: %d %v, want 400", bad, code, out)
		}
	}
}

func TestDetector_SiteIconPicturesStored(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	pic := "data:image/png;base64,iVBORw0KGgpzaXRlLWljb25zaXRlLWljb25zaXRlLWljb24="
	code, det := c.do("POST", "/api/discovery/detectors", map[string]any{
		"name": "With pictures", "ports": []int{80}, "faviconHashes": []int32{11, 22},
		"faviconIcons": map[string]string{"11": pic, "33": pic}, "enabled": true,
	})
	if code != 201 {
		t.Fatalf("create: %d %v", code, det)
	}
	_, got := c.do("GET", "/api/discovery/detectors/"+det["id"].(string), nil)
	icons, _ := got["faviconIcons"].(map[string]any)
	if len(icons) != 1 || icons["11"] != pic {
		t.Fatalf("faviconIcons %v: want only 11's picture (22 has none, 33 isn't a site icon of it)", got["faviconIcons"])
	}
	// Removing a site icon removes its picture.
	got["faviconHashes"] = []int32{22}
	if code, out := c.do("PATCH", "/api/discovery/detectors/"+det["id"].(string), got); code != 200 {
		t.Fatalf("patch: %d %v", code, out)
	}
	_, got = c.do("GET", "/api/discovery/detectors/"+det["id"].(string), nil)
	if icons, _ := got["faviconIcons"].(map[string]any); len(icons) != 0 {
		t.Fatalf("faviconIcons %v after removing 11, want none", got["faviconIcons"])
	}
	// A bundled detector's list carries an empty map, never null.
	if raw := detectorListRaw(t, c); strings.Contains(raw, `"faviconIcons":null`) {
		t.Fatal("faviconIcons is null in the list")
	}
	if code, out := c.do("POST", "/api/discovery/detectors", map[string]any{
		"name": "Bad picture", "ports": []int{80}, "faviconHashes": []int32{5}, "faviconIcons": map[string]string{"5": "data:text/html;base64,PGI+"},
	}); code != 400 {
		t.Fatalf("bad picture: %d %v", code, out)
	}
}
