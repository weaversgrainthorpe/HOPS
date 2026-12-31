package api

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// servedPicture uploads data as an icon named name and reads it back from the address HOPS gives it.
func servedPicture(t *testing.T, endpoint, name, ctype string, data []byte) (code int, body map[string]any, served *httptest.ResponseRecorder) {
	t.Helper()
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, router)
	code, body = uploadTo(t, router, endpoint, name, ctype, data, nil, session, csrf)
	if code != 200 {
		return code, body, nil
	}
	url, _ := entryOf(t, body)["address"].(string)
	served = httptest.NewRecorder()
	router.ServeHTTP(served, httptest.NewRequest("GET", url, nil))
	return code, body, served
}

// Task 5.A4b §4: an SVG can never run script or load anything from outside, however it tries: a <script>, an
// onload, a javascript: link, an outside picture or style. HOPS keeps the SVG as it was given (it doesn't edit it),
// so the proof is how it is served: as image/svg+xml whatever the file was called, never sniffed, with the asset
// CSP (default-src 'none' and sandbox: no script, no outside load, no form, no navigation), and the page only ever
// draws it with <img> (no {@html}: the svelte guards). The kind comes from the bytes, never the name.
func TestAnSVGCanNeverRunScriptOrLoadFromOutside(t *testing.T) {
	svgs := map[string]string{
		"script":           `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
		"onload":           `<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"><rect width="1" height="1"/></svg>`,
		"javascript: link": `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"><a xlink:href="javascript:alert(1)"><rect width="1" height="1"/></a></svg>`,
		"outside picture":  `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"><image xlink:href="https://pictures.example.com/x.png" width="1" height="1"/></svg>`,
		"outside style":    `<svg xmlns="http://www.w3.org/2000/svg"><style>@import url(https://styles.example.com/x.css);</style><rect width="1" height="1"/></svg>`,
		"foreignObject":    `<svg xmlns="http://www.w3.org/2000/svg"><foreignObject><iframe xmlns="http://www.w3.org/1999/xhtml" src="https://example.com/"></iframe></foreignObject></svg>`,
		"named as a PNG":   `<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"><rect width="1" height="1"/></svg>`,
		// The same behind a name the SVG declares for itself (Task 9.05b).
		"script by its own name":  `<!DOCTYPE svg [<!ENTITY s "<script>alert(1)</script>">]><svg xmlns="http://www.w3.org/2000/svg">&s;</svg>`,
		"onload by its own name":  `<!DOCTYPE svg [<!ENTITY s "alert(1)">]><svg xmlns="http://www.w3.org/2000/svg" onload="&s;"></svg>`,
		"outside by its own name": `<!DOCTYPE svg [<!ENTITY s "https://pictures.example.com/x.png">]><svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"><image xlink:href="&s;"/></svg>`,
		"set animate href":        `<svg xmlns="http://www.w3.org/2000/svg"><a><set attributeName="href" to="javascript:alert(1)"/><rect width="1" height="1"/></a></svg>`,
	}
	for name, svg := range svgs {
		file, ctype := "x.svg", "image/svg+xml"
		if name == "named as a PNG" {
			file, ctype = "x.png", "image/png"
		}
		code, body, w := servedPicture(t, "/api/icons/upload", file, ctype, []byte(svg))
		if code != 200 {
			t.Logf("%s: refused at upload (%d %v): it can't be served at all", name, code, body)
			continue
		}
		if w.Code != 200 {
			t.Fatalf("%s: served %d", name, w.Code)
		}
		if ct := w.Header().Get("Content-Type"); ct != "image/svg+xml" {
			t.Errorf("%s: served as %q, want image/svg+xml (from its bytes, not its name)", name, ct)
		}
		if w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: no nosniff", name)
		}
		csp := w.Header().Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'none'", "sandbox"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: CSP %q lacks %q", name, csp, want)
			}
		}
		for _, never := range []string{"script-src", "allow-scripts", "http:", "https:", "*"} {
			if strings.Contains(csp, never) {
				t.Errorf("%s: CSP %q allows %q", name, csp, never)
			}
		}
	}
}

// Task 5.A4b §4: a file's kind is told from its bytes. A web page or a script named as a picture is refused with
// the reason in words, and a PNG named .svg is served as the PNG it is.
func TestAPicturesKindIsItsBytesNotItsName(t *testing.T) {
	for name, data := range map[string]string{
		"x.png": `<!DOCTYPE html><html><script>alert(1)</script></html>`,
		"x.svg": `<html><body onload="alert(1)"></body></html>`,
		"x.gif": `alert(1)`,
	} {
		code, body, _ := servedPicture(t, "/api/icons/upload", name, "image/png", []byte(data))
		if code != 400 {
			t.Errorf("%s holding a page or script: %d %v, want refused", name, code, body)
		}
		if msg, _ := body["error"].(string); msg == "" || strings.Contains(msg, "text/html") {
			t.Errorf("%s: refusal %v, want a reason in words", name, body)
		}
	}
	_, _, w := servedPicture(t, "/api/icons/upload", "x.svg", "image/svg+xml", pngBytes(t))
	if w == nil || w.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("a PNG named .svg: %v", w)
	}
}
