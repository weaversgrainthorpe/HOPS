package discovery

import (
	"context"
	"net/http"
	"net/http/httptest"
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
