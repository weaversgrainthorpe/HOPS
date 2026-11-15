package discovery

import (
	"context"
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Task 37: one favicon rule for the scan and the lookup. Loopback test
// servers only.

func mustURL(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func declaredOf(t *testing.T, head, at string) string {
	t.Helper()
	page := &HTTPSnapshot{Status: 200, Body: []byte("<!doctype html><html><head>" + head + "</head><body><link rel=icon href=/in-body.png></body></html>")}
	u := DeclaredPageIcon(page, mustURL(t, at))
	if u == nil {
		return ""
	}
	return u.String()
}

func TestDeclaredPageIcon_Parsing(t *testing.T) {
	const at = "http://10.0.0.5:3000/app/"
	for _, c := range []struct{ name, head, want string }{
		{"none", `<title>x</title>`, ""},
		{"relative path", `<link rel="icon" href="assets/logo.png">`, "http://10.0.0.5:3000/app/assets/logo.png"},
		{"root-relative", `<link rel="icon" href="/assets/logo.png">`, "http://10.0.0.5:3000/assets/logo.png"},
		{"absolute, same origin", `<link rel="icon" href="http://10.0.0.5:3000/i.png">`, "http://10.0.0.5:3000/i.png"},
		{"absolute, other host: not fetched", `<link rel="icon" href="http://cdn.example.lan/i.png">`, ""},
		{"other port: not fetched", `<link rel="icon" href="http://10.0.0.5:3001/i.png">`, ""},
		{"other scheme: not fetched", `<link rel="icon" href="https://10.0.0.5:3000/i.png">`, ""},
		{"protocol-relative, same origin", `<link rel="icon" href="//10.0.0.5:3000/p.png">`, "http://10.0.0.5:3000/p.png"},
		{"javascript: ignored", `<link rel="icon" href="javascript:alert(1)">`, ""},
		{"data: ignored", `<link rel="icon" href="data:image/png;base64,AAAA">`, ""},
		{"only /favicon.ico: the fallback covers it", `<link rel="shortcut icon" href="/favicon.ico">`, ""},
		{"versioned /favicon.ico is its own icon", `<link rel="icon" href="/favicon.ico?v=2">`, "http://10.0.0.5:3000/favicon.ico?v=2"},
		{"base href", `<base href="/static/"><link rel="icon" href="i.png">`, "http://10.0.0.5:3000/static/i.png"},
		{"stylesheet is not an icon", `<link rel="stylesheet" href="/a.css">`, ""},
		{"links in the body are not read", ``, ""},
		{"fragment dropped", `<link rel=icon href="/i.svg#x">`, "http://10.0.0.5:3000/i.svg"},
		{"several: a 64px+ PNG beats ICO and small PNG",
			`<link rel="icon" href="/f.ico"><link rel="icon" sizes="16x16" href="/16.png"><link rel="icon" sizes="192x192" href="/192.png">`,
			"http://10.0.0.5:3000/192.png"},
		{"several: the smallest of at least 64px",
			`<link rel="icon" sizes="512x512" href="/512.png"><link rel="icon" sizes="96x96" href="/96.png"><link rel="icon" sizes="32x32" href="/32.png">`,
			"http://10.0.0.5:3000/96.png"},
		{"SVG first", `<link rel="icon" sizes="192x192" href="/192.png"><link rel="icon" type="image/svg+xml" href="/logo">`, "http://10.0.0.5:3000/logo"},
		{"sizes=any", `<link rel="icon" href="/a.ico"><link rel="icon" sizes="any" href="/any">`, "http://10.0.0.5:3000/any"},
		{"apple-touch-icon counts as 180px", `<link rel="icon" sizes="32x32" href="/32.png"><link rel="apple-touch-icon" href="/apple.png">`, "http://10.0.0.5:3000/apple.png"},
		{"ICO before a small PNG", `<link rel="icon" sizes="16x16" href="/16.png"><link rel="icon" type="image/x-icon" href="/f">`, "http://10.0.0.5:3000/f"},
		{"PNG of unknown size before ICO", `<link rel="icon" href="/f.ico"><link rel="icon" href="/logo.png">`, "http://10.0.0.5:3000/logo.png"},
		{"mask-icon only as a last resort", `<link rel="mask-icon" href="/mask.svg"><link rel="icon" sizes="16x16" href="/16.png">`, "http://10.0.0.5:3000/16.png"},
		{"mask-icon alone", `<link rel="mask-icon" href="/mask.svg" color="#000">`, "http://10.0.0.5:3000/mask.svg"},
		{"rel case and tokens", `<LINK REL="Shortcut Icon" HREF="/s.png">`, "http://10.0.0.5:3000/s.png"},
	} {
		if got := declaredOf(t, c.head, at); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestDeclaredPageIcon_PageMustBeUsable(t *testing.T) {
	at := mustURL(t, "http://10.0.0.5/")
	body := []byte(`<head><link rel="icon" href="/i.png"></head>`)
	for status, want := range map[int]bool{200: true, 401: true, 403: true, 404: false, 502: false} {
		if got := DeclaredPageIcon(&HTTPSnapshot{Status: status, Body: body}, at) != nil; got != want {
			t.Errorf("status %d: declared=%v, want %v", status, got, want)
		}
	}
	if DeclaredPageIcon(nil, at) != nil {
		t.Error("no page: an icon")
	}
}

var pngIcon = append([]byte("\x89PNG\r\n\x1a\n"), []byte(strings.Repeat("logo-bytes", 8))...)

func dataURLOf(ct string, b []byte) string {
	return "data:" + ct + ";base64," + base64.StdEncoding.EncodeToString(b)
}

func TestPageIconDataURL_Fallback(t *testing.T) {
	icoBody := append([]byte{0, 0, 1, 0}, make([]byte, 60)...)
	fav := &HTTPSnapshot{Status: 200, Headers: map[string]string{}, Body: icoBody}
	favURL := dataURLOf("image/x-icon", icoBody)
	declared := mustURL(t, "http://10.0.0.5/logo.png")
	for _, c := range []struct {
		name string
		got  *HTTPSnapshot
		want string
	}{
		{"declared icon used", &HTTPSnapshot{Status: 200, Headers: map[string]string{"content-type": "image/png"}, Body: pngIcon}, dataURLOf("image/png", pngIcon)},
		{"octet-stream sniffed", &HTTPSnapshot{Status: 200, Headers: map[string]string{"content-type": "application/octet-stream"}, Body: pngIcon}, dataURLOf("image/png", pngIcon)},
		{"declared 404: /favicon.ico", &HTTPSnapshot{Status: 404, Body: pngIcon}, favURL},
		{"declared is HTML: /favicon.ico", &HTTPSnapshot{Status: 200, Headers: map[string]string{"content-type": "text/html"}, Body: []byte(strings.Repeat("<p>not an icon</p>", 4))}, favURL},
		{"declared too small: /favicon.ico", &HTTPSnapshot{Status: 200, Headers: map[string]string{"content-type": "image/png"}, Body: []byte("x")}, favURL},
		{"declared over the size cap: /favicon.ico", &HTTPSnapshot{Status: 200, Headers: map[string]string{"content-type": "image/png"}, Body: append(pngIcon, make([]byte, faviconReadCap)...)}, favURL},
		{"declared unreachable: /favicon.ico", nil, favURL},
	} {
		calls := 0
		got := pageIconDataURL(declared, func(u *url.URL) *HTTPSnapshot {
			calls++
			if u.String() != declared.String() {
				t.Errorf("%s: fetched %s", c.name, u)
			}
			return c.got
		}, fav)
		if got != c.want {
			t.Errorf("%s: got %.60q, want %.60q", c.name, got, c.want)
		}
		if calls != 1 {
			t.Errorf("%s: %d fetches of the declared icon, want 1", c.name, calls)
		}
	}
	if got := pageIconDataURL(nil, nil, fav); got != favURL {
		t.Errorf("nothing declared: %q", got)
	}
	if got := pageIconDataURL(nil, nil, nil); got != "" {
		t.Errorf("no icon at all: %q", got)
	}
	big := &HTTPSnapshot{Status: 200, Headers: map[string]string{"content-type": "image/x-icon"}, Body: append(icoBody, make([]byte, faviconReadCap)...)}
	if got := pageIconDataURL(nil, nil, big); got != "" {
		t.Errorf("an oversized /favicon.ico is shown cut off: %.40q", got)
	}
	if _, ok := faviconHash(big); !ok {
		t.Error("an oversized /favicon.ico is still hashed (its first 32 KB, as fingerprints are recorded)")
	}
}

// d2Site is the owner's D2 case: a single-page app titled "Loading.." that
// declares /assets/logo.png and has no /favicon.ico. It counts requests.
type d2Site struct {
	mu   sync.Mutex
	hits map[string]int
	srv  *httptest.Server
}

func newD2Site(t *testing.T, iconDelay time.Duration) *d2Site {
	t.Helper()
	s := &d2Site{hits: map[string]int{}}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.hits[r.URL.Path]++
		s.mu.Unlock()
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<!doctype html><html><head><meta charset="utf-8"><title>Loading..</title>` +
				`<link rel="icon" href="/assets/logo.png"></head><body><div id="root"></div>` +
				`<script src="/assets/index.js"></script></body></html>`))
		case "/assets/logo.png":
			if iconDelay > 0 {
				select {
				case <-time.After(iconDelay):
				case <-r.Context().Done():
					return
				}
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngIcon)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *d2Site) count(p string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hits[p]
}

func (s *d2Site) hostPort(t *testing.T) (string, int) {
	t.Helper()
	h, ps, err := net.SplitHostPort(strings.TrimPrefix(s.srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	p, _ := strconv.Atoi(ps)
	return h, p
}

// scanOf runs the scan's per-port steps the orchestrator runs for an
// unrecognised web page: the root fetch, the generic web-page result, and the
// result's icon, with hostname as the probe's host name.
func scanOf(t *testing.T, s *d2Site, hostname string, timeout time.Duration) (name, icon string) {
	t.Helper()
	host, port := s.hostPort(t)
	p := newHostProbe(host, timeout)
	p.Hostname = hostname
	root, err := httpGetProbe(context.Background(), host, port, "/", false, timeout)
	if err != nil {
		t.Fatal(err)
	}
	p.OpenPorts, p.HTTPResponses[port] = []int{port}, root
	hits := httpFallbackDetector{}.Run(context.Background(), p)
	if len(hits) != 1 {
		t.Fatalf("generic web-page result: %d hits", len(hits))
	}
	r := &Result{SuggestedURL: hits[0].SuggestedURL, RawFingerprint: map[string]interface{}{}}
	if d := p.pageIcon(context.Background(), port); d != "" {
		r.RawFingerprint["favicon_data_url"] = d
	}
	_, iconURL := SettleResultIcon(r, func(string) bool { return false })
	return hits[0].SuggestedName, iconURL
}

func TestD2_ScanAndLookupAgree(t *testing.T) {
	s := newD2Site(t, 0)
	want := dataURLOf("image/png", pngIcon)

	scanName, scanIcon := scanOf(t, s, "immch.internal", 2*time.Second)
	if scanIcon != want {
		t.Errorf("scan icon: %.60q, want the page's logo", scanIcon)
	}
	if n := s.count("/assets/logo.png"); n != 1 {
		t.Errorf("scan fetched the declared icon %d times, want 1", n)
	}
	if n := s.count("/"); n != 1 {
		t.Errorf("scan fetched the page %d times, want 1 (icons are read from the same response)", n)
	}

	lr := lookupOf(t, s.srv.URL, LookupDeps{ReverseLookup: func(context.Context, string) ([]string, error) {
		return []string{"immch.internal."}, nil
	}})
	if lr.IconURL != want || lr.IconSource != IconFromPage {
		t.Errorf("lookup icon: %.60q (%s), want the page's logo", lr.IconURL, lr.IconSource)
	}
	if lr.IconURL != scanIcon {
		t.Error("the scan and the lookup give different icons")
	}
	if lr.Name != scanName {
		t.Errorf("names differ: lookup %q, scan %q", lr.Name, scanName)
	}
	if scanName != "Immch" || lr.NameSource != NameFromHost || lr.NameDetail != "immch.internal" {
		t.Errorf("the placeholder title was not passed over for the host name: scan %q, lookup %q (%s, %s)", scanName, lr.Name, lr.NameSource, lr.NameDetail)
	}
}

func TestPageIcon_ScanTimeoutFallsBack(t *testing.T) {
	// The declared icon never answers inside the per-request timeout: the
	// scan gives up on it and moves on (no /favicon.ico either: no icon).
	s := newD2Site(t, 5*time.Second)
	start := time.Now()
	_, icon := scanOf(t, s, "", 300*time.Millisecond)
	if icon != "" {
		t.Errorf("icon %.40q from a declared icon that timed out", icon)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("took %v: the per-request timeout did not bound the icon fetch", d)
	}
}

func TestPageIcon_RootRedirectReadsFetchedPageOnly(t *testing.T) {
	var mu sync.Mutex
	hits := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/":
			http.Redirect(w, r, "/login", http.StatusFound)
		case "/login":
			_, _ = w.Write([]byte(`<html><head><title>App</title><link rel="icon" href="/logo.png"></head></html>`))
		case "/logo.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngIcon)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	u := mustURL(t, srv.URL)
	port, _ := strconv.Atoi(u.Port())
	p := newHostProbe(u.Hostname(), 2*time.Second)
	root, err := httpGetProbe(context.Background(), u.Hostname(), port, "/", false, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	p.HTTPResponses[port] = root
	// Nothing has fetched /login yet: icons are not worth a page fetch.
	if got := p.pageIcon(context.Background(), port); got != "" || hits["/login"] != 0 {
		t.Fatalf("before /login was fetched: icon %.30q, /login fetched %d times", got, hits["/login"])
	}
	// The generic web-page check follows the redirect; the icon rule then
	// reads that page.
	if _, err := p.HTTP(context.Background(), port, "/login"); err != nil {
		t.Fatal(err)
	}
	if got := p.pageIcon(context.Background(), port); got != dataURLOf("image/png", pngIcon) {
		t.Errorf("after: icon %.40q", got)
	}
	if hits["/login"] != 1 || hits["/logo.png"] != 1 {
		t.Errorf("requests: %v", hits)
	}
}

func TestLookup_DeclaredIconFallsBackToFavicon(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(fakeIcon)
	})
	mux.HandleFunc("/big.png", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(append(pngIcon, make([]byte, faviconReadCap)...))
	})
	mux.HandleFunc("/", page(200, `<head><title>Thing</title><link rel="icon" sizes="128x128" href="/big.png"></head>`))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	r := lookupOf(t, srv.URL, LookupDeps{})
	if r.IconURL != dataURLOf("image/png", fakeIcon) || r.IconSource != IconFromPage {
		t.Errorf("an oversized declared icon did not fall back to /favicon.ico: %.60q", r.IconURL)
	}
}

// A full loopback scan of the D2 page: the stored result shows the page's
// logo and is not named "Loading..".
func TestScan_D2RowShowsDeclaredIcon(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	s := newD2Site(t, 0)
	_, port := s.hostPort(t)
	ud := &UserDetector{ID: "user/loopback", Name: "Loopback", Ports: []int{port}, BodyContains: []string{"never-present-text"}}
	det, err := ud.ToDetector()
	if err != nil {
		t.Fatal(err)
	}
	o.registry.loadUser = func() ([]Detector, []string) { return []Detector{det}, nil }
	runLoopbackScan(t, o, store, "d2", "127.0.0.1", IntensityLight)
	results, err := store.ListResults("d2")
	if err != nil {
		t.Fatal(err)
	}
	var row *Result
	for _, r := range results {
		if r.Port == port {
			row = r
		}
	}
	if row == nil {
		t.Fatalf("no row for port %d in %d results", port, len(results))
	}
	if row.SuggestedName == "Loading.." {
		t.Errorf("row named after the placeholder title")
	}
	if _, iconURL := SettleResultIcon(row, nil); iconURL != dataURLOf("image/png", pngIcon) {
		t.Errorf("row icon %.60q, want the page's logo", iconURL)
	}
	if n := s.count("/assets/logo.png"); n != 1 {
		t.Errorf("declared icon fetched %d times in the scan, want 1", n)
	}
	if n := s.count("/favicon.ico"); n != 1 {
		t.Errorf("/favicon.ico fetched %d times in the scan, want 1", n)
	}
}
