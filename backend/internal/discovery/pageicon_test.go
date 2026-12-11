package discovery

import (
	"context"
	"encoding/base64"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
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
	u := DeclaredPageIcon(page, mustURL(t, at), nil)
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
		if got := DeclaredPageIcon(&HTTPSnapshot{Status: status, Body: body}, at, nil) != nil; got != want {
			t.Errorf("status %d: declared=%v, want %v", status, got, want)
		}
	}
	if DeclaredPageIcon(nil, at, nil) != nil {
		t.Error("no page: an icon")
	}
}

var pngIcon = append([]byte("\x89PNG\r\n\x1a\n"), []byte(strings.Repeat("logo-bytes", 8))...)

// bmpIcon is a picture no icon can be (a Windows bitmap).
var bmpIcon = append([]byte("BM"), make([]byte, 64)...)

func dataURLOf(ct string, b []byte) string {
	return "data:" + ct + ";base64," + base64.StdEncoding.EncodeToString(b)
}

func TestPageIconDataURL_Fallback(t *testing.T) {
	icoBody := icoIcon
	fav := &HTTPSnapshot{Status: 200, Headers: map[string]string{}, Body: icoBody}
	favURL := dataURLOf("image/x-icon", icoBody)
	declared := mustURL(t, "http://10.0.0.5/logo.png")
	favAt := mustURL(t, "http://10.0.0.5/favicon.ico")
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
		// One no icon can be (a BMP) isn't the page's icon, whatever its type says: it is never held for Add.
		{"declared is a BMP: /favicon.ico", &HTTPSnapshot{Status: 200, Headers: map[string]string{"content-type": "image/bmp"}, Body: bmpIcon}, favURL},
		{"declared says PNG, is a BMP: /favicon.ico", &HTTPSnapshot{Status: 200, Headers: map[string]string{"content-type": "image/png"}, Body: bmpIcon}, favURL},
	} {
		calls := 0
		found := pagePicture(declared, func(u *url.URL) *HTTPSnapshot {
			calls++
			if u.String() != declared.String() {
				t.Errorf("%s: fetched %s", c.name, u)
			}
			return c.got
		}, favAt, fav)
		if got := found.DataURL(); got != c.want {
			t.Errorf("%s: got %.60q, want %.60q", c.name, got, c.want)
		}
		// Its address is where the picture came from: the declared icon, or /favicon.ico.
		wantAt := declared.String()
		if c.want == favURL {
			wantAt = favAt.String()
		}
		if found.URL != wantAt {
			t.Errorf("%s: icon address %q, want %q", c.name, found.URL, wantAt)
		}
		if calls != 1 {
			t.Errorf("%s: %d fetches of the declared icon, want 1", c.name, calls)
		}
	}
	if got := pagePicture(nil, nil, favAt, fav); got.DataURL() != favURL || got.URL != favAt.String() {
		t.Errorf("nothing declared: %q from %q", got.DataURL(), got.URL)
	}
	if got := pagePicture(nil, nil, favAt, nil); got.DataURL() != "" || got.URL != "" {
		t.Errorf("no icon at all: %q from %q", got.DataURL(), got.URL)
	}
	bmpFav := &HTTPSnapshot{Status: 200, Headers: map[string]string{"content-type": "image/x-icon"}, Body: bmpIcon}
	if got := pagePicture(nil, nil, favAt, bmpFav); got.DataURL() != "" || got.URL != "" {
		t.Errorf("a BMP /favicon.ico is the page's icon: %.40q from %q", got.DataURL(), got.URL)
	}
	big := &HTTPSnapshot{Status: 200, Headers: map[string]string{"content-type": "image/x-icon"}, Body: append(icoBody, make([]byte, faviconReadCap)...)}
	if got := pagePicture(nil, nil, favAt, big); got.DataURL() != "" || got.URL != "" {
		t.Errorf("an oversized /favicon.ico is shown cut off: %.40q from %q", got.DataURL(), got.URL)
	}
}

// d2Site is the owner's D2 case: a single-page app titled "Loading.." that
// declares /assets/logo.png and has no /favicon.ico. It counts requests.
type d2Site struct {
	mu   sync.Mutex
	hits map[string]int
	srv  *httptest.Server
	// favicon: also serve /favicon.ico (an ICO). iconHref: the declared
	// icon's href ("" is /assets/logo.png). Set before the first request.
	favicon  bool
	iconHref string
}

var icoIcon = append([]byte{0, 0, 1, 0}, make([]byte, 60)...)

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
			href := s.iconHref
			if href == "" {
				href = "/assets/logo.png"
			}
			_, _ = w.Write([]byte(`<!doctype html><html><head><meta charset="utf-8"><title>Loading..</title>` +
				`<link rel="icon" href="` + href + `"></head><body><div id="root"></div>` +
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
		case "/favicon.ico":
			if !s.favicon {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "image/x-icon")
			_, _ = w.Write(icoIcon)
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
	return hits[0].SuggestedName, p.pageIcon(context.Background(), port).DataURL()
}

func TestD2_ScanAndLookupAgree(t *testing.T) {
	s := newD2Site(t, 0)
	want := dataURLOf("image/png", pngIcon)

	scanName, scanIcon := scanOf(t, s, "photos.example.lan", 2*time.Second)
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
		return []string{"photos.example.lan."}, nil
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
	if !strings.HasPrefix(scanName, "photos (port ") || lr.NameSource != NameFromHost || lr.NameDetail != "photos.example.lan" {
		t.Errorf("the placeholder title was not passed over for the host name: scan %q, lookup %q (%s, %s)", scanName, lr.Name, lr.NameSource, lr.NameDetail)
	}
}

func TestPageIcon_ScanTimeoutFallsBack(t *testing.T) {
	// The declared icon never answers inside the per-request timeout: the
	// scan gives up on it and uses /favicon.ico.
	s := newD2Site(t, 5*time.Second)
	s.favicon = true
	start := time.Now()
	_, icon := scanOf(t, s, "", 300*time.Millisecond)
	if want := dataURLOf("image/x-icon", icoIcon); icon != want {
		t.Errorf("icon %.40q, want /favicon.ico's after the declared icon timed out", icon)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("took %v: the per-request timeout did not bound the icon fetch", d)
	}
}

func TestPageIcon_ScanTimeoutNoFaviconNoIcon(t *testing.T) {
	s := newD2Site(t, 5*time.Second)
	if _, icon := scanOf(t, s, "", 300*time.Millisecond); icon != "" {
		t.Errorf("icon %.40q from a declared icon that timed out, with no /favicon.ico", icon)
	}
}

// M1: both routes read icons from the same amount of the page.
func TestDeclaredPageIcon_SameBodyCapForEveryRoute(t *testing.T) {
	at := mustURL(t, "http://10.0.0.5/")
	pad := "<style>" + strings.Repeat("a{}", httpBodyReadCap/3) + "</style>"
	far := &HTTPSnapshot{Status: 200, Body: []byte("<head>" + pad + `<link rel="icon" href="/far.png"></head>`)}
	if u := DeclaredPageIcon(far, at, nil); u != nil {
		t.Errorf("an icon past the scan's read cap was found: %s (the scan cannot see it)", u)
	}
	near := &HTTPSnapshot{Status: 200, Body: []byte(`<head><link rel="icon" href="/near.png">` + pad + "</head>")}
	if u := DeclaredPageIcon(near, at, nil); u == nil || u.Path != "/near.png" {
		t.Errorf("near: %v", u)
	}

	// The lookup reads up to 512 KB of the page, but takes icons from the
	// first 64 KB only, as a scan does.
	mux := http.NewServeMux()
	mux.HandleFunc("/far.png", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngIcon)
	})
	mux.HandleFunc("/", page(200, string(far.Body)))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if r := lookupOf(t, srv.URL, LookupDeps{}); r.IconURL != "" {
		t.Errorf("lookup found an icon the scan cannot see: %.40q", r.IconURL)
	}
}

// M2: an icon linked on the address's own host name is the same service. It
// is fetched from the address, never from a re-resolved name.
func TestDeclaredPageIcon_HostNameIsSameOrigin(t *testing.T) {
	at := mustURL(t, "http://192.0.2.23:3000/")
	pg := func(href string) *HTTPSnapshot {
		return &HTTPSnapshot{Status: 200, Body: []byte(`<head><link rel="icon" href="` + href + `"></head>`)}
	}
	asked := 0
	names := func() []string { asked++; return []string{"Photos.Example.Lan."} }
	for _, c := range []struct{ href, want string }{
		{"http://photos.example.lan:3000/logo.png", "http://192.0.2.23:3000/logo.png"},
		{"http://PHOTOS.example.lan.:3000/logo.png", "http://192.0.2.23:3000/logo.png"},
		{"http://photos.example.lan:3001/logo.png", ""},
		{"https://photos.example.lan:3000/logo.png", ""},
		{"http://other.example.lan:3000/logo.png", ""},
	} {
		got := ""
		if u := DeclaredPageIcon(pg(c.href), at, names); u != nil {
			got = u.String()
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.href, got, c.want)
		}
	}
	if asked != 3 {
		t.Errorf("names asked %d times, want once per page with a link on another host (3)", asked)
	}
	asked = 0
	_ = DeclaredPageIcon(pg("/logo.png"), at, names)
	if asked != 0 {
		t.Error("names asked for an icon on the page's own host")
	}
}

func TestD2_HostNameIconScanAndLookupAgree(t *testing.T) {
	s := newD2Site(t, 0)
	_, port := s.hostPort(t)
	// The page links its logo on its own host name, which does not resolve
	// here: it must be fetched from the address the page came from.
	s.iconHref = "http://photos.example.lan:" + strconv.Itoa(port) + "/assets/logo.png"
	want := dataURLOf("image/png", pngIcon)
	if _, icon := scanOf(t, s, "photos.example.lan", 2*time.Second); icon != want {
		t.Errorf("scan icon %.40q, want the logo", icon)
	}
	lr := lookupOf(t, s.srv.URL, LookupDeps{ReverseLookup: func(context.Context, string) ([]string, error) {
		return []string{"photos.example.lan."}, nil
	}})
	if lr.IconURL != want {
		t.Errorf("lookup icon %.40q, want the logo", lr.IconURL)
	}
	if n := s.count("/assets/logo.png"); n != 2 {
		t.Errorf("logo fetched %d times, want once per route", n)
	}
}

func TestIconRejection(t *testing.T) {
	for _, c := range []struct {
		snap *HTTPSnapshot
		want string
	}{
		{nil, "could not be fetched"},
		{&HTTPSnapshot{Status: 404}, "HTTP 404"},
		{&HTTPSnapshot{Status: 200, Body: []byte("x")}, "too small"},
		{&HTTPSnapshot{Status: 200, Headers: map[string]string{"content-type": "text/html"}, Body: []byte(strings.Repeat("<p>", 20))}, "not an image"},
		{&HTTPSnapshot{Status: 200, Headers: map[string]string{"content-type": "image/png"}, Body: append(pngIcon, make([]byte, faviconReadCap)...)}, "larger than 32 KB"},
	} {
		if got := iconRejection(c.snap); !strings.Contains(got, c.want) {
			t.Errorf("iconRejection = %q, want %q", got, c.want)
		}
	}
}

func TestPageIcon_RootRedirectReadsTargetOnce(t *testing.T) {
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
	p.OpenPorts = []int{port} // it answered (a probe asks only its open ports)
	// The icon is read from the page the root redirects to, whichever check
	// asks first, and that page is the probe's one cached request.
	if got := p.pageIcon(context.Background(), port); got.DataURL() != dataURLOf("image/png", pngIcon) || !strings.HasSuffix(got.URL, "/logo.png") {
		t.Fatalf("icon %.40q from %q, want the redirect target's declared icon", got.DataURL(), got.URL)
	}
	if _, err := p.HTTP(context.Background(), port, "/login"); err != nil { // the generic web-page check
		t.Fatal(err)
	}
	if got := p.pageIcon(context.Background(), port).DataURL(); got != dataURLOf("image/png", pngIcon) {
		t.Errorf("again: icon %.40q", got)
	}
	if hits["/login"] != 1 || hits["/logo.png"] != 1 {
		t.Errorf("requests: %v, want each once", hits)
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
	o, _ := newLimitsOrchestrator(t)
	s := newD2Site(t, 0)
	_, port := s.hostPort(t)
	probeOnly(t, port)
	sinkOf(t, o).defs = []scanfacts.Detector{defOf(1, "Loopback", []int{port}, scanfacts.RuleBodyContains, "never-present-text")}
	runLoopbackScan(t, o, "127.0.0.1", IntensityLight)
	results := sinkResults(t, o)
	var row *scanfacts.NewResult
	var id int64
	for i := range results {
		if results[i].Port == port {
			row, id = &results[i], int64(i+1) // the record sink's ids count from 1, in the order written
		}
	}
	if row == nil {
		t.Fatalf("no row for port %d in %d results", port, len(results))
	}
	// The placeholder is passed over; loopback has no usable host name
	// ("localhost" is not one), so the row is named by its address.
	if row.Name != fmt.Sprintf("127.0.0.1 (port %d)", port) {
		t.Errorf("row named %q, want the address", row.Name)
	}
	// The page's logo: its address in the tables, its picture held for Add while the scan is the latest.
	if !strings.HasSuffix(row.PageIconURL, "/assets/logo.png") {
		t.Errorf("row icon address %q, want the page's logo", row.PageIconURL)
	}
	if icon, ok := o.FoundIcon(id); !ok || icon.DataURL() != dataURLOf("image/png", pngIcon) || icon.URL != row.PageIconURL {
		t.Errorf("row icon held %v: %.60q from %q, want the page's logo", ok, icon.DataURL(), icon.URL)
	}
	if n := s.count("/assets/logo.png"); n != 1 {
		t.Errorf("declared icon fetched %d times in the scan, want 1", n)
	}
	if n := s.count("/favicon.ico"); n != 1 {
		t.Errorf("/favicon.ico fetched %d times in the scan, want 1", n)
	}
}

// Owner, 1.7: a page icon's picture is held in memory by its result while the scan is the latest, and goes
// when the next scan starts (R3: before it looks at anything); a picture from a scan a newer one replaced is
// never held.
func TestPageIconPicturesGoWhenTheNextScanStarts(t *testing.T) {
	o, _ := newLimitsOrchestrator(t)
	first := startTestScan(t, o, ScanParams{Ranges: "192.0.2.0/24", Intensity: IntensityLight})
	icon := FoundIcon{URL: "http://192.0.2.5/favicon.ico", ContentType: "image/png", Body: pngIcon}
	id := o.saveResult(first, scanfacts.NewResult{Host: "192.0.2.5", Port: 80, URL: "http://192.0.2.5/",
		Detector: "core/http-fallback", Confidence: ConfidenceMedium, Category: CategoryOther, Name: "Thing",
		PageIconURL: icon.URL}, icon)
	if got, ok := o.FoundIcon(id); id == 0 || !ok || got.DataURL() != icon.DataURL() {
		t.Fatalf("result %d: icon held %v", id, ok)
	}
	oldRun, _ := o.runOf(first)
	next := startTestScan(t, o, ScanParams{Ranges: "192.0.2.0/24", Intensity: IntensityLight})
	if _, ok := o.FoundIcon(id); ok {
		t.Error("the previous scan's picture is still held after the next scan started")
	}
	o.holdIcon(oldRun, id, icon) // an old worker's late write
	if _, ok := o.FoundIcon(id); ok {
		t.Error("a replaced scan's picture was held")
	}
	// The next scan's own result with a picture never takes the earlier id (ids never repeat, as the tables'),
	// so the page's stale id still finds nothing.
	nextIcon := FoundIcon{URL: "http://192.0.2.6/favicon.ico", ContentType: "image/png", Body: pngIcon}
	nextID := o.saveResult(next, scanfacts.NewResult{Host: "192.0.2.6", Port: 80, URL: "http://192.0.2.6/",
		Detector: "core/http-fallback", Confidence: ConfidenceMedium, Category: CategoryOther, Name: "Other",
		PageIconURL: nextIcon.URL}, nextIcon)
	if nextID == 0 || nextID == id {
		t.Fatalf("the next scan's result has id %d, the earlier one had %d", nextID, id)
	}
	if _, ok := o.FoundIcon(id); ok {
		t.Error("the earlier scan's result id found a picture")
	}
	if got, ok := o.FoundIcon(nextID); !ok || got.URL != nextIcon.URL {
		t.Errorf("the next scan's picture: %+v %v", got, ok)
	}
}

// Tenet 4 (review 3.7a N6): the held pictures stay within their cap all together; one past it isn't held (Add
// then fetches it from its address, as after a restart), and the next scan starts with the whole cap again.
func TestHeldPageIconPicturesStayWithinTheirCap(t *testing.T) {
	old := maxHeldIconBytes
	maxHeldIconBytes = 2 * len(pngIcon)
	t.Cleanup(func() { maxHeldIconBytes = old })
	o, _ := newLimitsOrchestrator(t)
	save := func(scanID, host string) int64 {
		icon := FoundIcon{URL: "http://" + host + "/favicon.ico", ContentType: "image/png", Body: pngIcon}
		return o.saveResult(scanID, scanfacts.NewResult{Host: host, Port: 80, URL: "http://" + host + "/",
			Detector: "core/http-fallback", Confidence: ConfidenceMedium, Category: CategoryOther, Name: host,
			PageIconURL: icon.URL}, icon)
	}
	first := startTestScan(t, o, ScanParams{Ranges: "192.0.2.0/24", Intensity: IntensityLight})
	a, b, c := save(first, "192.0.2.5"), save(first, "192.0.2.6"), save(first, "192.0.2.7")
	for _, id := range []int64{a, b} {
		if _, ok := o.FoundIcon(id); !ok {
			t.Errorf("result %d's picture, within the cap, isn't held", id)
		}
	}
	if _, ok := o.FoundIcon(c); ok {
		t.Error("a picture past the cap was held")
	}
	if got := sinkResults(t, o); len(got) != 3 || got[2].PageIconURL == "" {
		t.Fatalf("results %+v: the one past the cap must keep its page icon address", got)
	}
	next := startTestScan(t, o, ScanParams{Ranges: "192.0.2.0/24", Intensity: IntensityLight})
	if id := save(next, "192.0.2.8"); id == 0 {
		t.Fatal("not saved")
	} else if _, ok := o.FoundIcon(id); !ok {
		t.Error("the next scan's first picture isn't held: the cap wasn't given back")
	}
}
