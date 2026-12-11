package discovery

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// Task 24 (#9): one icon rule for every "new tile from an address" route.
// The tile dialog and Add to HOPS ask the lookup (LookupURL); Discovery's
// results settle theirs with SettleResultIcon. The same page gives the same
// icon by both.

// hitFor runs the bundled detectors over one fetched page, as a scan does, and
// returns the result the scan would store.
func hitFor(t *testing.T, srvURL string, dets []Detector) *Result {
	t.Helper()
	u, _ := url.Parse(srvURL)
	client := lookupClient(nil)
	snap, _, err := lookupFetch(context.Background(), client, srvURL, LookupMaxBody)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range dets {
		hp, ok := d.(httpFingerprintDetector)
		if !ok {
			continue
		}
		if content, _ := hp.matchKinds(snap); content {
			h := hp.emit(&Probe{Host: u.Hostname()}, 80, snap, false)
			return &Result{SuggestedName: h.SuggestedName, SuggestedIcon: h.SuggestedIcon, SuggestedURL: srvURL}
		}
	}
	return &Result{SuggestedURL: srvURL}
}

func TestSettleResultIcon_SameAsLookup(t *testing.T) {
	t.Run("a recognised app (packaged icon)", func(t *testing.T) {
		srv := httptest.NewServer(page(200, "<html><head><title>Pi-hole - raspberrypi</title></head><body>Pi-hole admin</body></html>"))
		defer srv.Close()
		look := lookupOf(t, srv.URL, LookupDeps{Detectors: coreDetectors()})
		n, u := SettleResultIcon(hitFor(t, srv.URL, coreDetectors()), nil)
		if look.IconURL == "" || n != look.Icon || u != look.IconURL {
			t.Fatalf("Discovery %q/%q, lookup %q/%q: want the same icon", n, u, look.Icon, look.IconURL)
		}
	})
	t.Run("a recognised app (Iconify icon)", func(t *testing.T) {
		srv := httptest.NewServer(page(200, "<html><body>widget-o-matic</body></html>"))
		defer srv.Close()
		det := httpFingerprintDetector{id: "user/w", name: "Widget", icon: "mdi:star", bodyContains: []string{"widget-o-matic"}}
		look := lookupOf(t, srv.URL, LookupDeps{Detectors: []Detector{det}})
		n, u := SettleResultIcon(hitFor(t, srv.URL, []Detector{det}), nil)
		if look.Icon != "mdi:star" || n != look.Icon || u != look.IconURL {
			t.Fatalf("Discovery %q/%q, lookup %q/%q: want the same icon", n, u, look.Icon, look.IconURL)
		}
	})
	t.Run("a public site with a shipped icon", func(t *testing.T) {
		srv := httptest.NewServer(page(200, "<title>Example Domain</title>"))
		defer srv.Close()
		_, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
		has := func(n string) bool { return n == "example" }
		addr := "http://www.example.com:" + port + "/"
		look := lookupOf(t, addr, LookupDeps{Lookup: resolveTo("127.0.0.1"), HasPackagedIcon: has})
		n, u := SettleResultIcon(&Result{SuggestedURL: addr}, has)
		if look.IconURL != "/api/icons/dashboard/example.svg" || n != look.Icon || u != look.IconURL {
			t.Fatalf("Discovery %q/%q, lookup %q/%q: want the same icon", n, u, look.Icon, look.IconURL)
		}
	})
	t.Run("nothing recognised on a LAN address: no icon by either", func(t *testing.T) {
		srv := httptest.NewServer(page(200, "<title>Plain</title>"))
		defer srv.Close()
		has := func(string) bool { return true }
		look := lookupOf(t, srv.URL, LookupDeps{Detectors: coreDetectors(), HasPackagedIcon: has})
		n, u := SettleResultIcon(hitFor(t, srv.URL, coreDetectors()), has)
		if n != "" || u != "" || look.Icon != "" || look.IconURL != "" {
			t.Fatalf("Discovery %q/%q, lookup %q/%q: want no icon", n, u, look.Icon, look.IconURL)
		}
	})
}

func TestRouteTileIcon(t *testing.T) {
	for _, c := range []struct{ in, name, url string }{
		{"", "", ""},
		{"mdi:server", "mdi:server", ""},
		{"proxmox", "", "/api/icons/dashboard/proxmox.svg"},
		// A packaged icon's pointer, as detectors name it (owner ruling 2026-12-11); never a path out of the folder.
		{"app:proxmox", "", "/api/icons/dashboard/proxmox.svg"},
		{"app:../hops", "", ""},
		{"app:", "", ""},
		// What the icon editor stores for a detector, fingerprint or category: the tile's picture as it is.
		{"/icons/addr-1a2b.png", "", "/icons/addr-1a2b.png"},
		{"/api/icons/dashboard/plex.svg", "", "/api/icons/dashboard/plex.svg"},
		// Never another site or any other path (older, unchecked data): no icon.
		{"//tracker.example.invalid/p.png", "", ""},
		{"/anything", "", ""},
		{"/icons/../hops.db", "", ""},
		{"/icons/", "", ""},
	} {
		if n, u := RouteTileIcon(c.in); n != c.name || u != c.url {
			t.Errorf("RouteTileIcon(%q) = %q, %q; want %q, %q", c.in, n, u, c.name, c.url)
		}
	}
}

func TestSettleResultIcon_DetectorIconWinsOverHostGuess(t *testing.T) {
	has := func(string) bool { return true }
	n, u := SettleResultIcon(&Result{SuggestedIcon: "grafana", SuggestedURL: "https://www.example.com/"}, has)
	if n != "" || u != "/api/icons/dashboard/grafana.svg" {
		t.Fatalf("got %q %q", n, u)
	}
	if n, u := SettleResultIcon(&Result{SuggestedURL: "ssh://www.example.com"}, has); n != "" || u != "" {
		t.Fatalf("a non-web address got a guessed icon: %q %q", n, u)
	}
}

// The same address gets the same name by every route: a recognised app's
// name, else the page's title (tidied), else the host. The lookup (tile
// dialog, Add to HOPS) and Discovery's rows (a detector's name, or the
// fallback's TileName) agree.
func TestNameParity_LookupAndDiscovery(t *testing.T) {
	cases := []struct {
		name string
		body string
		code int
	}{
		{"a recognised app", "<html><head><title>Pi-hole - raspberrypi</title></head><body>Pi-hole admin</body></html>", 200},
		{"a page title (tidied)", "<html><head><title>  Home  Assistant - Login </title></head></html>", 200},
		{"no title: the address", "<html><body>hello</body></html>", 200},
		{"a sign-in page titled with its status: the address", "<html><head><title>401 Authorization Required</title></head></html>", 401},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(page(c.code, c.body))
			defer srv.Close()
			look := lookupOf(t, srv.URL, LookupDeps{Detectors: coreDetectors()})
			found := hitFor(t, srv.URL, coreDetectors())
			name := found.SuggestedName
			if name == "" {
				// No detector matched: the scan's fallback detector names it.
				snap, _, err := lookupFetch(context.Background(), lookupClient(nil), srv.URL, LookupMaxBody)
				if err != nil {
					t.Fatal(err)
				}
				u, _ := url.Parse(srv.URL)
				var port int
				_, _ = fmt.Sscanf(u.Port(), "%d", &port)
				hits := httpFallbackDetector{}.Run(context.Background(), &Probe{Host: u.Hostname(), OpenPorts: []int{port}, HTTPResponses: map[int]*HTTPSnapshot{port: snap}})
				if len(hits) == 0 {
					t.Skip("the fallback drops this page as noise")
				}
				name = hits[0].SuggestedName
			}
			if name != look.Name || name == "" {
				t.Fatalf("Discovery %q, lookup %q: want the same name", name, look.Name)
			}
		})
	}
}

// The icon order's page step: with no app and no shipped icon, the page's own
// favicon (as a data: address) by both the lookup and Discovery; an app's icon
// still wins over it.
func TestIconOrder_PageFaviconByBothRoutes(t *testing.T) {
	srv := siteWithFavicon(page(200, "<title>Plain</title>"))
	defer srv.Close()
	look := lookupOf(t, srv.URL, LookupDeps{Detectors: coreDetectors(), HasPackagedIcon: func(string) bool { return true }})
	want := FaviconDataURL("image/png", fakeIcon)
	if look.IconURL != want || look.IconSource != IconFromPage {
		t.Fatalf("lookup %q (%s), want the page's favicon", look.IconURL, look.IconSource)
	}
	n, u := SettleResultIcon(&Result{SuggestedURL: srv.URL, RawFingerprint: map[string]interface{}{"favicon_data_url": want}}, nil)
	if n != "" || u != want {
		t.Fatalf("Discovery %q %q, want the same favicon", n, u)
	}
	// A recognised app's icon comes first.
	if _, u := SettleResultIcon(&Result{SuggestedIcon: "grafana", RawFingerprint: map[string]interface{}{"favicon_data_url": want}}, nil); u != "/api/icons/dashboard/grafana.svg" {
		t.Fatalf("app icon lost to the favicon: %q", u)
	}
	app := siteWithFavicon(page(200, "<html><head><title>Pi-hole</title></head><body>Pi-hole admin</body></html>"))
	defer app.Close()
	if l := lookupOf(t, app.URL, LookupDeps{Detectors: coreDetectors()}); l.IconSource != IconFromApp || l.IconURL != "/api/icons/dashboard/pi-hole.svg" {
		t.Fatalf("lookup of an app: %+v", l)
	}
}

// The name order, one step at a time: app → title → host name (the
// address's DNS name, its reverse-DNS name, a certificate name; readable,
// with the full name kept) → the address only as the last resort.
func TestTileName_Order(t *testing.T) {
	titled := &HTTPSnapshot{Status: 200, Body: []byte("<title>Grafana - Login</title>"), TLSCertCN: "grafana.example.lan"}
	untitled := &HTTPSnapshot{Status: 200, Body: []byte("<p>hi</p>"), TLSCertCN: "nas.example.lan"}
	errPage := &HTTPSnapshot{Status: 502, Body: []byte("<title>502 Bad Gateway</title>")}
	rdns := func(names ...string) func() []string { return func() []string { return names } }
	called := false
	for _, c := range []struct {
		name               string
		in                 NameInputs
		want, source, full string
	}{
		{"1. an app", NameInputs{App: "Proxmox", Page: titled, Host: "192.0.2.5"}, "Proxmox", NameFromApp, ""},
		{"2. the title", NameInputs{Page: titled, Host: "192.0.2.5", ReverseNames: rdns("x.lan")}, "Grafana", NameFromTitle, ""},
		{"3a. the address's own DNS name", NameInputs{Page: untitled, Host: "media.home.lan", ReverseNames: func() []string { called = true; return nil }}, "media", NameFromHost, "media.home.lan"},
		{"3b. reverse DNS", NameInputs{Page: untitled, Host: "192.0.2.5", ReverseNames: rdns("printer.home.lan.")}, "printer", NameFromHost, "printer.home.lan"},
		{"3c. a certificate name", NameInputs{Page: untitled, Host: "192.0.2.5"}, "nas", NameFromHost, "nas.example.lan"},
		{"3c. junk names skipped; a wildcard names no device", NameInputs{Page: &HTTPSnapshot{Status: 200, TLSCertCN: "*.home.lan", TLSCertSANs: []string{"*.home.lan", "printer.home.lan"}}, Host: "192.0.2.5", ReverseNames: rdns("localhost", "192.0.2.5")}, "printer", NameFromHost, "printer.home.lan"},
		{"a wildcard certificate alone: the address", NameInputs{Page: &HTTPSnapshot{Status: 200, TLSCertCN: "*.home.lan", TLSCertSANs: []string{"*.home.lan"}}, Host: "192.0.2.5"}, "192.0.2.5", NameFromAddress, ""},
		{"an error page's title is no name", NameInputs{Page: errPage, Host: "192.0.2.5"}, "192.0.2.5", NameFromAddress, ""},
		{"4. the address", NameInputs{Page: &HTTPSnapshot{Status: 200}, Host: "192.0.2.5"}, "192.0.2.5", NameFromAddress, ""},
		// Task 114: a name from the host or the address says the port; a
		// title or an app's name doesn't.
		{"the host with its port", NameInputs{Page: untitled, Host: "home_assistant.internal", Port: 1880}, "home_assistant (port 1880)", NameFromHost, "home_assistant.internal"},
		{"a reverse name with its port", NameInputs{Page: untitled, Host: "192.0.2.5", Port: 8123, ReverseNames: rdns("home_assistant.internal")}, "home_assistant (port 8123)", NameFromHost, "home_assistant.internal"},
		{"the address with its port", NameInputs{Page: &HTTPSnapshot{Status: 200}, Host: "192.168.1.11", Port: 8000}, "192.168.1.11 (port 8000)", NameFromAddress, ""},
		{"a real title wins, with no port", NameInputs{Page: &HTTPSnapshot{Status: 401, Body: []byte("<title>Sign in · Gitea</title>")}, Host: "git.lan", Port: 3000}, "Gitea", NameFromTitle, ""},
		{"an app's name, with no port", NameInputs{App: "Proxmox", Host: "pve.lan", Port: 8006}, "Proxmox", NameFromApp, ""},
	} {
		n, src, full := TileName(c.in)
		if n != c.want || src != c.source || full != c.full {
			t.Errorf("%s: got %q %q %q, want %q %q %q", c.name, n, src, full, c.want, c.source, c.full)
		}
	}
	if called {
		t.Error("reverse DNS was asked although the address has its own DNS name")
	}
}

// The lookup takes the reverse-DNS name and the certificate name in that order.
func TestLookup_NameFromReverseDNSAndCertificate(t *testing.T) {
	srv := httptest.NewTLSServer(page(200, "<p>no title</p>"))
	defer srv.Close()
	rev := func(context.Context, string) ([]string, error) { return []string{"nas.home.lan."}, nil }
	r := lookupOf(t, srv.URL, LookupDeps{ReverseLookup: rev})
	if !strings.HasPrefix(r.Name, "nas (port ") || r.NameSource != NameFromHost || r.NameDetail != "nas.home.lan" {
		t.Fatalf("reverse DNS: %+v", r)
	}
	// No reverse name: the test certificate's name (example.com).
	r = lookupOf(t, srv.URL, LookupDeps{ReverseLookup: func(context.Context, string) ([]string, error) { return nil, errors.New("no PTR") }})
	if r.NameSource != NameFromHost || r.NameDetail == "" {
		t.Fatalf("certificate: %+v", r)
	}
	// Neither: the address.
	plain := httptest.NewServer(page(200, "<p>no title</p>"))
	defer plain.Close()
	if r := lookupOf(t, plain.URL, LookupDeps{}); r.NameSource != NameFromAddress || r.Name != "127.0.0.1 (port "+strings.TrimPrefix(plain.URL, "http://127.0.0.1:")+")" {
		t.Fatalf("address: %+v", r)
	}
}

// A reverse lookup that couldn't be done is said (a warning), so the dialog
// never claims "no host name"; one that found none is not.
func TestLookup_ReverseDNSFailureIsSaid(t *testing.T) {
	plain := httptest.NewServer(page(200, "<p>no title</p>"))
	defer plain.Close()
	timeout := func(context.Context, string) ([]string, error) {
		return nil, &net.DNSError{Err: "i/o timeout", Name: "127.0.0.1", IsTimeout: true}
	}
	r := lookupOf(t, plain.URL, LookupDeps{ReverseLookup: timeout})
	if r.NameSource != NameFromAddress || len(r.Warnings) != 1 || !strings.HasPrefix(r.Warnings[0], ReverseDNSWarning) || !strings.Contains(r.Warnings[0], "in time") {
		t.Fatalf("timeout: %+v", r)
	}
	none := func(context.Context, string) ([]string, error) {
		return nil, &net.DNSError{Err: "no such host", Name: "127.0.0.1", IsNotFound: true}
	}
	if r := lookupOf(t, plain.URL, LookupDeps{ReverseLookup: none}); r.NameSource != NameFromAddress || len(r.Warnings) != 0 {
		t.Fatalf("not found: %+v", r)
	}
}
