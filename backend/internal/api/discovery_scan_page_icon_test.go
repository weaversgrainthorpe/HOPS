package api

import (
	"bytes"
	"image/color"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// GET /api/discovery/scan/results/{id}/page-icon (phase 3.7b step b15b): the picture HOPS holds of a row's page icon
// is sent by HOPS itself, never drawn from the site's address (R1), as the kind its bytes are (never the type the
// site claimed), with every picture's headers; each row says whether HOPS holds it, so the browser asks only then.
// A picture HOPS doesn't hold (after a restart, past what it holds, a row from a scan replaced since) is a 404 in
// plain words. Made-up addresses only: nothing is fetched.

func pageIconPath(id int64) string {
	return "/api/discovery/scan/results/" + strconv.FormatInt(id, 10) + pageIconSuffix
}

// getRaw is a GET of path as the signed-in admin, answered as it is.
func getRaw(h http.Handler, path, session, csrf string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest(http.MethodGet, path, nil, session, csrf))
	return w
}

// heldPictures has HOPS hold pictures by result id for the test.
func heldPictures(t *testing.T, held map[int64]discovery.FoundIcon) {
	t.Helper()
	was := heldPageIcon
	heldPageIcon = func(id int64) (discovery.FoundIcon, bool) {
		f, ok := held[id]
		return f, ok
	}
	t.Cleanup(func() { heldPageIcon = was })
}

var (
	// icoBytes: an ICO file's header (the bytes tell it is an ICO).
	icoBytes = append([]byte{0, 0, 1, 0, 1, 0, 16, 16, 0, 0, 1, 0, 32, 0}, bytes.Repeat([]byte{0}, 40)...)
	svgBytes = []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><rect width="1" height="1"/></svg>`)
)

func TestAHeldPageIconIsServedByHOPSItself(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	t.Cleanup(r.discoveryOrch.Stop)
	png := solidPNG(t, color.White)
	ids := latestRows(t, r,
		store.NewResult{Name: "PNG", URL: "http://192.0.2.5/", PageIconURL: "http://192.0.2.5/favicon.png"},
		store.NewResult{Name: "ICO", URL: "http://192.0.2.6/", PageIconURL: "http://192.0.2.6/favicon.ico"},
		store.NewResult{Name: "SVG", URL: "http://192.0.2.7/", PageIconURL: "http://192.0.2.7/icon.svg"},
		store.NewResult{Name: "Not held", URL: "http://192.0.2.8/", PageIconURL: "http://192.0.2.8/favicon.ico"},
		store.NewResult{Name: "Not a picture", URL: "http://192.0.2.9/", PageIconURL: "http://192.0.2.9/favicon.ico"},
		store.NewResult{Name: "No icon", URL: "http://192.0.2.10/"})
	heldPictures(t, map[int64]discovery.FoundIcon{
		// The site's claimed type is never what HOPS sends: the bytes say what the picture is.
		ids[0]: {URL: "http://192.0.2.5/favicon.png", ContentType: "text/html", Body: png},
		ids[1]: {URL: "http://192.0.2.6/favicon.ico", ContentType: "image/png", Body: icoBytes},
		ids[2]: {URL: "http://192.0.2.7/icon.svg", ContentType: "image/svg+xml", Body: svgBytes},
		ids[4]: {URL: "http://192.0.2.9/favicon.ico", ContentType: "image/png", Body: []byte("<html><body>Not found, but said as a picture</body></html>")},
	})
	session, csrf := loginTestUserWithCSRF(t, h)

	for i, want := range []struct {
		kind string
		body []byte
	}{{"image/png", png}, {"image/x-icon", icoBytes}, {"image/svg+xml", svgBytes}} {
		w := getRaw(h, pageIconPath(ids[i]), session, csrf)
		hd := w.Header()
		if w.Code != http.StatusOK || hd.Get("Content-Type") != want.kind || !bytes.Equal(w.Body.Bytes(), want.body) {
			t.Fatalf("row %d's page icon: %d %q (%d bytes)", i, w.Code, hd.Get("Content-Type"), w.Body.Len())
		}
		if hd.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(hd.Get("Content-Security-Policy"), "sandbox") ||
			!strings.Contains(hd.Get("Cache-Control"), "no-store") {
			t.Fatalf("row %d's page icon headers: %v", i, hd)
		}
	}

	for name, c := range map[string]struct {
		path, words string
	}{
		"not held":        {pageIconPath(ids[3]), pageIconNotHeldText},
		"no icon":         {pageIconPath(ids[5]), pageIconNotHeldText},
		"no such result":  {pageIconPath(ids[5] + 100), pageIconNotHeldText},
		"not a result id": {"/api/discovery/scan/results/x" + pageIconSuffix, pageIconNotHeldText},
		"not a picture":   {pageIconPath(ids[4]), pageIconUnusableText},
	} {
		w := getRaw(h, c.path, session, csrf)
		if w.Code != http.StatusNotFound || errorWords(t, w) != c.words || strings.HasPrefix(w.Header().Get("Content-Type"), "image/") {
			t.Errorf("%s: %d %q %q", name, w.Code, w.Header().Get("Content-Type"), w.Body.String())
		}
	}
	if code, body := send(t, h, http.MethodPost, pageIconPath(ids[0]), nil, session, csrf); code != http.StatusMethodNotAllowed {
		t.Fatalf("POST to a page icon: %d %v", code, body)
	}
	// Never for anyone but the admin.
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, pageIconPath(ids[0]), nil))
	if w.Code != http.StatusUnauthorized || bytes.Contains(w.Body.Bytes(), png[:16]) {
		t.Fatalf("a page icon for a visitor: %d", w.Code)
	}
}

// heldFlags is each row's pageIconHeld in rows, by name.
func heldFlags(t *testing.T, rows any) map[string]bool {
	t.Helper()
	list, ok := rows.([]any)
	if !ok {
		t.Fatalf("not a list of rows: %v", rows)
	}
	out := map[string]bool{}
	for _, row := range list {
		m := objOf(row)
		held, ok := m["pageIconHeld"].(bool)
		if !ok {
			t.Fatalf("a row without pageIconHeld: %v", m)
		}
		out[m["name"].(string)] = held
	}
	return out
}

func TestEveryRowSaysWhetherHOPSHoldsItsPageIcon(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	t.Cleanup(r.discoveryOrch.Stop)
	ids := latestRows(t, r,
		store.NewResult{Name: "Held", URL: "http://192.0.2.5/", PageIconURL: "http://192.0.2.5/favicon.ico", Detector: "core/http-fallback", Confidence: "medium"},
		store.NewResult{Name: "Not held", URL: "http://192.0.2.6/", PageIconURL: "http://192.0.2.6/favicon.ico", Detector: "core/http-fallback", Confidence: "medium"},
		store.NewResult{Name: "Plex", URL: "http://192.0.2.7/"})
	heldPictures(t, map[int64]discovery.FoundIcon{
		ids[0]: {ContentType: "image/png", Body: solidPNG(t, color.White)},
		ids[2]: {ContentType: "image/png"}, // nothing in it: not a picture HOPS holds
	})
	session, csrf := loginTestUserWithCSRF(t, h)
	want := map[string]bool{"Held": true, "Not held": false, "Plex": false}

	code, body := send(t, h, http.MethodGet, "/api/discovery/scan", nil, session, csrf)
	if code != http.StatusOK {
		t.Fatalf("the latest scan: %d %v", code, body)
	}
	if got := heldFlags(t, objOf(body["scan"])["results"]); !maps.Equal(got, want) {
		t.Fatalf("the latest scan's rows: %v, want %v", got, want)
	}
	code, body = send(t, h, http.MethodGet, "/api/discovery/scan/diagnostics", nil, session, csrf)
	if code != http.StatusOK {
		t.Fatalf("diagnostics: %d %v", code, body)
	}
	if got := heldFlags(t, objOf(body["scan"])["results"]); !maps.Equal(got, want) {
		t.Fatalf("the diagnostics' scan rows: %v, want %v", got, want)
	}
	if got := heldFlags(t, body["unidentified"]); !maps.Equal(got, map[string]bool{"Held": true, "Not held": false}) {
		t.Fatalf("the unrecognised rows: %v", got)
	}
	code, body = send(t, h, http.MethodPatch, "/api/discovery/scan/results/"+strconv.FormatInt(ids[0], 10),
		map[string]any{"choice": "ticked"}, session, csrf)
	if code != http.StatusOK || objOf(body["result"])["pageIconHeld"] != true {
		t.Fatalf("a ticked row's answer: %d %v", code, body)
	}
}

// objOf is v as a JSON object (nil when it isn't one).
func objOf(v any) map[string]any { m, _ := v.(map[string]any); return m }
