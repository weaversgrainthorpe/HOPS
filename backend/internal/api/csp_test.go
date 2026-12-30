package api

import (
	"context"
	"crypto/sha256"
	"encoding/base64"

	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Browser security headers.

var wantSecurityHeaders = map[string]string{
	"X-Content-Type-Options": "nosniff",
	"X-Frame-Options":        "SAMEORIGIN",
	"Referrer-Policy":        "same-origin",
}

// wantConnectSrc is the whole connect-src: the app itself, and nothing else (Task 171: every icon
// comes from HOPS, so no icon service is allowed). Nothing on the viewer's own computer
// (127.0.0.1, localhost): remote script tiles run through HOPS.
const wantConnectSrc = "'self'"

// checkAppCSP asserts the deliberate shape of the app CSP.
func checkAppCSP(t *testing.T, label, csp string) {
	t.Helper()
	dirs := map[string]string{}
	for _, d := range strings.Split(csp, ";") {
		f := strings.Fields(d)
		if len(f) > 0 {
			dirs[f[0]] = strings.Join(f[1:], " ")
		}
	}
	want := map[string]string{
		"default-src":     "'self'",
		"connect-src":     wantConnectSrc,
		"frame-src":       "http: https:",
		"frame-ancestors": "'self'",
		"object-src":      "'none'",
		"base-uri":        "'self'",
		"form-action":     "'self'",
	}
	for k, v := range want {
		if dirs[k] != v {
			t.Errorf("%s: CSP %s = %q, want %q (full: %s)", label, k, dirs[k], v, csp)
		}
	}
	// Task 166: no outside pictures. Only HOPS itself, data: pictures, and (Restart HOPS's probe of a
	// new port) the very host the page was opened at, on any port; never "http:" or "https:" alone.
	img := strings.Fields(dirs["img-src"])
	if len(img) < 2 || img[0] != "'self'" || img[1] != "data:" {
		t.Errorf("%s: img-src %q must start 'self' data:", label, dirs["img-src"])
	}
	for _, src := range img[min(2, len(img)):] {
		if !regexp.MustCompile(`^https?://[A-Za-z0-9.-]+:[0-9]+$`).MatchString(src) {
			t.Errorf("%s: img-src has %q: only this HOPS's own host may be added (full: %s)", label, src, csp)
		}
	}
	script := dirs["script-src"]
	if !regexp.MustCompile(`^'self'( 'sha256-[A-Za-z0-9+/]+=*')*$`).MatchString(script) {
		t.Errorf("%s: script-src %q must be 'self' plus inline-script hashes only (no unsafe-inline/eval)", label, script)
	}
}

func TestSecurityHeadersOnRepresentativeRoutes(t *testing.T) {
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/health"},           // public API
		{"GET", "/api/config"},           // public API, dashboard content
		{"GET", "/api/icon-categories"},  // admin read of a split route (401)
		{"POST", "/api/icon-categories"}, // its guarded write (401)
		{"GET", "/api/settings"},         // protected (401)
		{"GET", "/"},                     // SPA page
		{"GET", "/some/dashboard/route"}, // SPA fallback
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		label := tc.method + " " + tc.path
		for name, v := range wantSecurityHeaders {
			if got := w.Header().Get(name); got != v {
				t.Errorf("%s: %s = %q, want %q", label, name, got, v)
			}
		}
		if pp := w.Header().Get("Permissions-Policy"); !strings.Contains(pp, "camera=()") || !strings.Contains(pp, "microphone=()") || !strings.Contains(pp, "geolocation=()") {
			t.Errorf("%s: Permissions-Policy = %q", label, pp)
		}
		checkAppCSP(t, label, w.Header().Get("Content-Security-Policy"))
		// HOPS's own mark: a 502/503/504 without it came from a proxy in front (the offline copy then answers).
		if got := w.Header().Get(safemode.AnswerHeader); got != "1" {
			t.Errorf("%s: %s = %q, want 1", label, safemode.AnswerHeader, got)
		}
	}
}

// Built-in assets keep the stricter sandbox CSP, even on a 404. (Pictures of yours, /pictures/: TestServePictures.)
func TestAssetRoutesKeepSandboxCSP(t *testing.T) {
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	for _, p := range []string{"/presets/x.png", "/api/icons/dashboard/x.svg"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		csp := w.Header().Get("Content-Security-Policy")
		if !strings.Contains(csp, "sandbox") || !strings.Contains(csp, "default-src 'none'") {
			t.Errorf("%s: CSP %q, want the sandbox asset policy", p, csp)
		}
		if w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: missing nosniff", p)
		}
	}
}

func cspHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}

// connect-src is exactly HOPS and the icon API: no loopback address.
func TestAppCSPConnectSrcIsExact(t *testing.T) {
	csp := appContentSecurityPolicy([]byte("<html></html>"))
	var got []string
	n := 0
	for _, d := range strings.Split(csp, ";") {
		f := strings.Fields(d)
		if len(f) > 0 && f[0] == "connect-src" {
			n++
			got = f[1:]
		}
	}
	if n != 1 {
		t.Fatalf("want exactly one connect-src directive, got %d: %s", n, csp)
	}
	if g := strings.Join(got, " "); g != wantConnectSrc {
		t.Errorf("connect-src = %q, want %q", g, wantConnectSrc)
	}
}

func TestAppCSPHashesInlineScripts(t *testing.T) {
	body := "\n\t\t\t{ boot(); }\n\t\t"
	html := `<html><head><script src="/x.js"></script><script type="module" src="/y.js"></script></head>` +
		`<body><script>` + body + `</script></body></html>`
	csp := appContentSecurityPolicy([]byte(html))
	checkAppCSP(t, "hashed", csp)
	if !strings.Contains(csp, "script-src 'self' "+cspHash(body)+";") {
		t.Errorf("CSP lacks exactly the inline script's hash: %s", csp)
	}
	if strings.Count(csp, "sha256-") != 1 {
		t.Errorf("external scripts must not be hashed: %s", csp)
	}
}

// Every write goes through the standard protected wrapper at registration:
// no handler may gate a method by calling r.protected itself.
func TestNoInlineProtectedGates(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	inline := regexp.MustCompile(`r\.protected\([^)]*\)\(w, req\)`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if inline.MatchString(line) {
				t.Errorf("%s:%d gates a method inline; register the write through r.protected/r.publicRead instead: %s", f, i+1, strings.TrimSpace(line))
			}
		}
	}
}

// Task 166: a picture at another site never loads (the CSP backstop of iconSrc / cssUrl): img-src is
// 'self' data: plus only the host the page was opened at, on HOPS's port and (while a port change
// waits for its restart) the saved one: never ":*". An odd or IPv6 host adds nothing, and nothing in a
// Host header can add another directive.
func TestAppCSPImgSrcIsOwnPicturesOnly(t *testing.T) {
	base := appContentSecurityPolicy([]byte("<html></html>"))
	imgSrc := func(csp string) string {
		return strings.TrimSpace(strings.TrimPrefix(imgSrcDirective(csp), "img-src"))
	}
	if got := imgSrc(base); got != "'self' data:" {
		t.Fatalf("img-src = %q, want 'self' data:", got)
	}
	for _, tc := range []struct {
		host  string
		ports []int
		want  string
	}{
		{"hops.example.com:8080", []int{8080}, "'self' data: http://hops.example.com:8080 https://hops.example.com:8080"},
		{"hops.example.com:8080", []int{8080, 9090}, "'self' data: http://hops.example.com:8080 https://hops.example.com:8080 http://hops.example.com:9090 https://hops.example.com:9090"},
		{"hops.example.com", []int{8080, 8080}, "'self' data: http://hops.example.com:8080 https://hops.example.com:8080"},
		{"localhost:8080", []int{8080}, "'self' data: http://localhost:8080 https://localhost:8080"},
		{"127.0.0.1:8080", []int{8080, 9090}, "'self' data: http://127.0.0.1:8080 https://127.0.0.1:8080 http://127.0.0.1:9090 https://127.0.0.1:9090"},
		{"192.0.2.10", []int{8080}, "'self' data: http://192.0.2.10:8080 https://192.0.2.10:8080"},
		{"hops.example.com", []int{0, 70000}, "'self' data:"},
		{"[2001:db8::1]:3000", []int{3000}, "'self' data:"},
		{"evil.example; img-src *", []int{8080}, "'self' data:"},
		{"a b", []int{8080}, "'self' data:"},
		{"", []int{8080}, "'self' data:"},
	} {
		req := httptest.NewRequest("GET", "/", nil)
		req.Host = tc.host
		csp := withOwnHostImages(base, req, tc.ports)
		if got := imgSrc(csp); got != tc.want {
			t.Errorf("Host %q ports %v: img-src = %q, want %q", tc.host, tc.ports, got, tc.want)
		}
		if strings.Count(csp, "img-src") != 1 || strings.Contains(csp, ":*") {
			t.Errorf("Host %q: %s", tc.host, csp)
		}
	}
}

// The router's pages carry HOPS's port in use and, only while a saved port change waits for its
// restart, the saved one.
func TestAppCSPImgSrcPortsFromSettings(t *testing.T) {
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	get := func() string {
		req := httptest.NewRequest("GET", "/", nil)
		req.Host = "localhost:8080"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return imgSrcDirective(w.Header().Get("Content-Security-Policy"))
	}
	r.SetServing(Serving{Port: 8080})
	if got := get(); got != "img-src 'self' data: http://localhost:8080 https://localhost:8080" {
		t.Errorf("no change waiting: %q", got)
	}
	if _, err := r.settings.Set(context.Background(), settings.KeyServerPort, "9090"); err != nil {
		t.Fatal(err)
	}
	if got := get(); got != "img-src 'self' data: http://localhost:8080 https://localhost:8080 http://localhost:9090 https://localhost:9090" {
		t.Errorf("a port change waiting: %q", got)
	}
}

// S1: a signed-in admin's config read says which port a saved change waits for (0: none), so the page
// notes it when the app loads; a signed-out read never carries it.
func TestConfigSaysRestartPortWaiting(t *testing.T) {
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	r.SetServing(Serving{Port: 8080})
	c := newClient(t, h)
	if _, cfg := c.do("GET", "/api/config", nil); cfg["restartPortWaiting"] != float64(0) {
		t.Errorf("nothing waiting: %v", cfg["restartPortWaiting"])
	}
	if _, err := r.settings.Set(context.Background(), settings.KeyServerPort, "9090"); err != nil {
		t.Fatal(err)
	}
	if _, cfg := c.do("GET", "/api/config", nil); cfg["restartPortWaiting"] != float64(9090) {
		t.Errorf("a change waiting: %v", cfg["restartPortWaiting"])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/config", nil))
	if strings.Contains(w.Body.String(), "restartPortWaiting") {
		t.Error("a signed-out read carries the port")
	}
}
