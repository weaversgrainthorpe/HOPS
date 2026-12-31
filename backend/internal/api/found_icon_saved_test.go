package api

import (
	"encoding/base64"
	"image/color"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// faviconSite is a site whose /favicon.ico is body, sent as the type ct.
func faviconSite(t *testing.T, ct string, body []byte) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/favicon.ico" {
			_, _ = w.Write([]byte("<html><head><title>My NAS</title></head></html>"))
			return
		}
		w.Header().Set("Content-Type", ct)
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/"
}

const (
	svgWhole = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 2 2"><circle r="1"/></svg>`
	svgCut   = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 2 2"><circle r="1"/>`
)

// Task 9.09, A09-1: a site's own icon that the address lookup offers (and the tile dialog and Add to HOPS show) is one
// Save takes: the picture decides, never the word the site calls it by. One Save would refuse is never offered: the
// lookup says the site's icon can't be used.
func TestAnIconTheLookupOffersCanBeSaved(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	png := shadePNG(t, 91, 16, 16)
	for _, c := range []struct {
		what, ct string
		body     []byte
		offered  bool
	}{
		{"an ICO called image/ico", "image/ico", ico(png, 16, 16), true},
		{"an ICO called image/icon", "image/icon", ico(shadePNG(t, 92, 16, 16), 16, 16), true},
		{"a picture called image/jpg", "image/jpg", shadePNG(t, 93, 16, 16), true},
		{"an SVG called image/svg", "image/svg", []byte(svgWhole), true},
		{"a PNG called image/png", "image/png", shadePNG(t, 94, 16, 16), true},
		{"an SVG cut short", "image/svg+xml", []byte(svgCut), false},
		{"text called a PNG", "image/png", []byte("this is no picture at all, whatever it is called"), false},
		{"a PNG too wide to be an icon", "image/png", shadePNG(t, 95, 2049, 1), false},
	} {
		code, res := send(t, h, http.MethodPost, "/api/lookup", map[string]any{"url": faviconSite(t, c.ct, c.body)}, session, csrf)
		data, _ := res["iconUrl"].(string)
		if code != http.StatusOK || res["reached"] != true || res["name"] != "My NAS" {
			t.Fatalf("%s: the lookup: %d %v", c.what, code, res)
		}
		if !c.offered {
			if data != "" || res["iconSource"] != nil || res["iconProblem"] != discovery.IconUnreadable {
				t.Errorf("%s: offered (%.40q, source %v, problem %v), and Save refuses it", c.what, data, res["iconSource"], res["iconProblem"])
			}
			continue
		}
		if !strings.HasPrefix(data, "data:image/") || res["iconSource"] != discovery.IconFromPage {
			t.Errorf("%s: not offered: %v", c.what, res)
			continue
		}
		code, saved := send(t, h, http.MethodPost, "/api/icons/found", map[string]any{"dataUrl": data, "name": "NAS"}, session, csrf)
		if code != http.StatusOK || entryOf(t, saved)["ref"] == nil {
			t.Errorf("%s: offered, then not saved: %d %v", c.what, code, saved["error"])
		}
	}
}

// Task 9.09, A09-1: From address's Preview runs the very check its Add runs, so an icon Add would refuse is refused at
// Preview, in Add's sentence; and no refusal of Add sends anyone back to Preview, which would show the same again.
func TestFromAddressPreviewRefusesWhatAddWould(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	for _, svg := range []string{svgCut, `<!DOCTYPE svg [<!ENTITY a SYSTEM "a.txt">]>` + svgWhole} {
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = w.Write([]byte(svg))
		}))
		t.Cleanup(site.Close)
		pcode, preview := send(t, h, http.MethodPost, "/api/icons/from-address", map[string]any{"url": site.URL + "/logo.svg"}, session, csrf)
		acode, add := send(t, h, http.MethodPost, "/api/icons/from-address", map[string]any{
			"dataUrl": "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg)), "name": "Logo"}, session, csrf)
		if acode != http.StatusBadRequest || pcode != acode || preview["error"] != add["error"] {
			t.Errorf("Preview: %d %v; Add: %d %v", pcode, preview["error"], acode, add["error"])
		}
	}
	for _, route := range []string{"/api/icons/found", "/api/icons/from-address", "/api/backgrounds/from-address"} {
		for _, d := range []string{"data:text/html;base64,PGI+", "data:image/tiff;base64,SUkqAA==", "data:image/png;base64,", "https://example.invalid/x.png"} {
			code, b := send(t, h, http.MethodPost, route, map[string]any{"dataUrl": d, "name": "Odd"}, session, csrf)
			if msg, _ := b["error"].(string); code != http.StatusBadRequest || msg == "" || strings.Contains(msg, "Preview") {
				t.Errorf("%s %s: %d %q", route, d, code, msg)
			}
		}
	}
}

// Task 9.09, A09-1: Create detector offers the icon HOPS holds of a result's site only when Save takes it.
func TestAHeldPageIconSaveWouldRefuseIsntOffered(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	t.Cleanup(r.discoveryOrch.Stop)
	session, csrf := loginTestUserWithCSRF(t, h)
	ids := latestRows(t, r,
		store.NewResult{Name: "Whole", URL: "http://192.0.2.5/", PageIconURL: "http://192.0.2.5/favicon.ico"},
		store.NewResult{Name: "Cut", URL: "http://192.0.2.6/", PageIconURL: "http://192.0.2.6/icon.svg"})
	heldPictures(t, map[int64]discovery.FoundIcon{
		ids[0]: {ContentType: "image/png", Body: solidPNG(t, color.White)},
		ids[1]: {ContentType: "image/svg+xml", Body: []byte(svgCut)},
	})
	if w := getRaw(h, pageIconPath(ids[0]), session, csrf); w.Code != http.StatusOK {
		t.Errorf("a whole picture: %d %s", w.Code, w.Body)
	}
	if w := getRaw(h, pageIconPath(ids[1]), session, csrf); w.Code != http.StatusNotFound || errorWords(t, w) != pageIconUnusableText {
		t.Errorf("an SVG cut short: %d %s", w.Code, w.Body)
	}
}
