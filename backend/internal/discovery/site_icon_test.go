package discovery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// Task 89: a site's icon got from its address (Add fingerprint, a detector's
// Add site icon). Fake 127.0.0.1 sites only.

func siteIconOf(t *testing.T, raw string) SiteIconResult {
	t.Helper()
	u, err := ParseLookupURL(raw)
	if err != nil {
		t.Fatal(err)
	}
	return SiteIconAt(context.Background(), u, LookupDeps{})
}

func TestSiteIconAt_Icon(t *testing.T) {
	srv := iconSite(t, nil) // declares /icon.png, no /favicon.ico
	r := siteIconOf(t, srv.URL)
	if !r.Reached || r.Problem != "" || r.Hash == nil {
		t.Fatalf("got %+v, want a picture and a number", r)
	}
	if *r.Hash != faviconHashOf(fakeIcon) {
		t.Errorf("number %d, want %d", *r.Hash, faviconHashOf(fakeIcon))
	}
	if r.DataURL != FaviconDataURL("image/png", fakeIcon) {
		t.Errorf("picture %.40q…, want the declared icon", r.DataURL)
	}
	if len(r.DataURL) > faviconReadCap*4/3+64 {
		t.Errorf("picture is %d characters, over the cap", len(r.DataURL))
	}
}

// The number is the scan's: /favicon.ico's hash when it has one.
func TestSiteIconAt_SameNumberAsScan(t *testing.T) {
	srv := iconSite(t, serveBytes("image/png", otherIcon))
	r := siteIconOf(t, srv.URL)
	if r.Hash == nil || *r.Hash != faviconHashOf(otherIcon) {
		t.Fatalf("got %+v, want /favicon.ico's number", r)
	}
	withBuiltins(t, nil)
	o, store, _ := newLimitsOrchestrator(t)
	row := scanOne(t, o, store, "s1", srv, coreDetectors(), nil)
	if n, ok := storedNumber(t, row); !ok || n != *r.Hash {
		t.Errorf("scan number %d (%v), site icon number %d", n, ok, *r.Hash)
	}
}

func TestSiteIconAt_NoIcon(t *testing.T) {
	srv := pathSite(t, map[string]http.HandlerFunc{
		"/": serveBytes("text/html", []byte("<html><head><title>Plain</title></head><body>hello</body></html>")),
	})
	r := siteIconOf(t, srv.URL)
	if !r.Reached || r.Problem != SiteIconNone || r.Hash != nil || r.DataURL != "" {
		t.Fatalf("got %+v, want no-icon", r)
	}
}

func TestSiteIconAt_Unreadable(t *testing.T) {
	srv := pathSite(t, map[string]http.HandlerFunc{
		"/":            serveBytes("text/html", []byte(loginPage)),
		"/icon.png":    func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
		"/favicon.ico": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
	})
	r := siteIconOf(t, srv.URL)
	if !r.Reached || r.Problem != SiteIconUnreadable || r.Hash != nil {
		t.Fatalf("got %+v, want unreadable", r)
	}
}

func TestSiteIconAt_NoAnswer(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	addr := srv.URL
	srv.Close() // nothing answers there now
	r := siteIconOf(t, addr)
	if r.Reached || r.Problem != SiteIconNoAnswer || r.Error == "" {
		t.Fatalf("got %+v, want no-answer with a reason", r)
	}
	if strings.Contains(r.Error, "dial tcp") {
		t.Errorf("raw Go error shown: %q", r.Error)
	}
}

// Task 88 re-review N1: the address lookup's /favicon.ico request never
// follows a redirect to another host (or port), as a scan never does, so the
// lookup, the site icon and a scan all make the same number.
func TestLookup_FaviconRedirectElsewhereRefused(t *testing.T) {
	elsewhere := pathSite(t, map[string]http.HandlerFunc{
		"/fav.ico": serveBytes("image/png", otherIcon),
	})
	srv := pathSite(t, map[string]http.HandlerFunc{
		"/":            serveBytes("text/html", []byte(loginPage)),
		"/icon.png":    serveBytes("image/png", fakeIcon),
		"/favicon.ico": redirectTo(elsewhere.URL + "/fav.ico"),
	})
	want := faviconHashOf(fakeIcon) // the declared icon's: /favicon.ico has none here

	withBuiltins(t, nil)
	o, store, _ := newLimitsOrchestrator(t)
	row := scanOne(t, o, store, "s1", srv, coreDetectors(), nil)
	if n, ok := storedNumber(t, row); !ok || n != want {
		t.Fatalf("scan number %d (%v), want %d", n, ok, want)
	}
	if r := siteIconOf(t, srv.URL); r.Hash == nil || *r.Hash != want {
		t.Fatalf("site icon %+v, want number %d", r, want)
	}
	if err := store.AddFingerprint(Fingerprint{Hash: want, Name: "My Photos", Category: CategoryOther}, noClaim); err != nil {
		t.Fatal(err)
	}
	if l := lookupOf(t, srv.URL, LookupDeps{Fingerprint: store.LookupFingerprint}); l.App != "My Photos" {
		t.Errorf("lookup: %+v, want the fingerprint (the redirect elsewhere must not be followed)", l)
	}
}

// Fix round 1 (I1): Get icon reads the site's main page as a scan does, so
// its number is always the scan's number for that port.

// scanNumber scans srv once (a fresh store) and returns the stored number.
func scanNumber(t *testing.T, srv *httptest.Server) (int32, bool) {
	t.Helper()
	withBuiltins(t, nil)
	o, store, _ := newLimitsOrchestrator(t)
	return storedNumber(t, scanOne(t, o, store, "s1", srv, coreDetectors(), nil))
}

func TestSiteIconAt_MatchesScan_Normal(t *testing.T) {
	srv := pathSite(t, map[string]http.HandlerFunc{
		"/":         serveBytes("text/html", []byte(loginPage)),
		"/icon.png": serveBytes("image/png", fakeIcon),
	})
	r := siteIconOf(t, srv.URL)
	want, ok := scanNumber(t, srv)
	if !ok || r.Hash == nil || *r.Hash != want || r.UsedRoot {
		t.Fatalf("site icon %+v, scan %d (%v)", r, want, ok)
	}
}

// A typed path whose page declares another icon than the main page: the main
// page's icon is used (and said), as a scan uses it.
func TestSiteIconAt_MatchesScan_TypedPath(t *testing.T) {
	srv := pathSite(t, map[string]http.HandlerFunc{
		"/":          serveBytes("text/html", []byte(loginPage)),
		"/icon.png":  serveBytes("image/png", fakeIcon),
		"/admin":     serveBytes("text/html", []byte(`<html><head><link rel="icon" href="/other.png"></head></html>`)),
		"/other.png": serveBytes("image/png", otherIcon),
	})
	r := siteIconOf(t, srv.URL+"/admin?tab=1")
	want, ok := scanNumber(t, srv)
	if !ok || r.Hash == nil || *r.Hash != want {
		t.Fatalf("site icon %+v, scan %d (%v)", r, want, ok)
	}
	if *r.Hash != faviconHashOf(fakeIcon) || !r.UsedRoot {
		t.Errorf("want the main page's icon and usedRoot: %+v", r)
	}
}

// The main page redirects on the same host: followed once, as a scan does.
func TestSiteIconAt_MatchesScan_SameHostRedirect(t *testing.T) {
	srv := pathSite(t, map[string]http.HandlerFunc{
		"/":         redirectTo("/login"),
		"/login":    serveBytes("text/html", []byte(loginPage)),
		"/icon.png": serveBytes("image/png", fakeIcon),
	})
	r := siteIconOf(t, srv.URL)
	want, ok := scanNumber(t, srv)
	if !ok || r.Hash == nil || *r.Hash != want {
		t.Fatalf("site icon %+v, scan %d (%v)", r, want, ok)
	}
}

// The main page redirects to another port: no icon to save (a scan of this
// port makes no number either), and the answer names where it goes.
func TestSiteIconAt_RedirectToAnotherPort(t *testing.T) {
	other := pathSite(t, map[string]http.HandlerFunc{
		"/":         serveBytes("text/html", []byte(loginPage)),
		"/icon.png": serveBytes("image/png", fakeIcon),
	})
	srv := pathSite(t, map[string]http.HandlerFunc{"/": redirectTo(other.URL + "/")})
	r := siteIconOf(t, srv.URL)
	if r.Problem != SiteIconElsewhere || r.Hash != nil || r.DataURL != "" || r.Elsewhere != strings.TrimPrefix(other.URL, "http://") {
		t.Fatalf("got %+v, want elsewhere %s", r, other.URL)
	}
	// A scan of this port: no row, or a row with no number. Either way no
	// number that Get icon would have had to match.
	withBuiltins(t, nil)
	o, store, _ := newLimitsOrchestrator(t)
	if _, err := store.CreateScan("s1", "192.0.2.0/30", "normal", "", "", 0); err != nil {
		t.Fatal(err)
	}
	su := mustURL(t, srv.URL)
	port, _ := strconv.Atoi(su.Port())
	o.probeHost(context.Background(), "s1", su.Hostname(), []int{port}, nil, coreDetectors(), nil)
	rs, err := store.ListResults("s1")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rs {
		if n, ok := storedNumber(t, row); ok {
			t.Errorf("scan made number %d for a port whose main page redirects elsewhere", n)
		}
	}
}

// Fix round 2 (R1): the main page redirects to another port, but this port
// serves its own /favicon.ico. A scan of this port makes a number from it, so
// Get icon gives that same number instead of sending the admin elsewhere.
func TestSiteIconAt_RedirectElsewhereButOwnFavicon(t *testing.T) {
	other := pathSite(t, map[string]http.HandlerFunc{"/": serveBytes("text/html", []byte(loginPage))})
	srv := pathSite(t, map[string]http.HandlerFunc{
		"/":            redirectTo(other.URL + "/"),
		"/favicon.ico": serveBytes("image/png", otherIcon),
	})
	r := siteIconOf(t, srv.URL)
	if r.Problem != "" || r.Hash == nil || *r.Hash != faviconHashOf(otherIcon) {
		t.Fatalf("got %+v, want this port's /favicon.ico number", r)
	}
	// A scan of this port stores no row for a bare redirect, so compare the way
	// the number is used: a fingerprint saved with Get icon's number names this
	// port on the next scan, with that same number.
	withBuiltins(t, nil)
	o, store, _ := newLimitsOrchestrator(t)
	if err := store.AddFingerprint(Fingerprint{Hash: *r.Hash, Name: "Behind a sign-in", Category: CategoryOther}, noClaim); err != nil {
		t.Fatal(err)
	}
	row := scanOne(t, o, store, "s1", srv, coreDetectors(), o.loadFingerprintsForScan("s1"))
	if row.SuggestedName != "Behind a sign-in" {
		t.Fatalf("scan: %s %q, want the fingerprint made from Get icon", row.DetectorID, row.SuggestedName)
	}
	if n, ok := storedNumber(t, row); !ok || n != *r.Hash {
		t.Errorf("scan number %d (%v), Get icon %d", n, ok, *r.Hash)
	}
}
