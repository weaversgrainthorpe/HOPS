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

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// hitName runs the bundled detectors over one fetched page, as a scan does, and answers the name the scan's
// row would get from a detector ("" none matched).
func hitName(t *testing.T, srvURL string, dets []Detector) string {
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
			return hp.emit(&Probe{Host: u.Hostname()}, 80, snap, "/", false).SuggestedName
		}
	}
	return ""
}

func TestRouteTileIcon(t *testing.T) {
	for _, c := range []struct{ in, name, url string }{
		{"", "", ""},
		{"mdi:server", "mdi:server", ""},
		// A packaged icon's pointer, as detectors name it (owner ruling 2026-12-11); never a path out of the folder.
		{"app:proxmox", "", "/api/icons/dashboard/proxmox.svg"},
		{"app:../hops", "", ""},
		{"app:", "", ""},
		// A packaged icon's own address: the tile's picture as it is.
		{"/api/icons/dashboard/plex.svg", "", "/api/icons/dashboard/plex.svg"},
		// Never another site or any other path (older, unchecked data): no icon.
		{"//tracker.example.invalid/p.png", "", ""},
		{"/anything", "", ""},
		{"/icons/../hops.db", "", ""},
		{"/icons/", "", ""},
		// Never an address of HOPS's old icons or backgrounds folders (Task 3.12 b9): every picture of yours is at
		// /pictures/ since 3.11, and nothing HOPS stores names the old folders, so Discovery never suggests one.
		{"/icons/addr-1a2b.png", "", ""},
		{"/icons/router.png", "", ""},
		{"/backgrounds/a.jpg", "", ""},
		// A bare name is no icon: nothing names one so since the owner's ruling of 2026-12-11 (the one-off
		// upgrade turns released data's bare names into "app:" pointers), so it never draws a guessed picture.
		{"proxmox", "", ""},
		{"Plex", "", ""},
	} {
		if n, u := RouteTileIcon(c.in); n != c.name || u != c.url {
			t.Errorf("RouteTileIcon(%q) = %q, %q; want %q, %q", c.in, n, u, c.name, c.url)
		}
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
			name := hitName(t, srv.URL, coreDetectors())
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

// The icon order's page step: with no app and no shipped icon, the lookup gives the page's own favicon (as a
// data: address); an app's icon still wins over it. (Discovery's rows keep the page icon's address beside the
// detector's icon: TestD2_ScanAndLookupAgree.)
func TestIconOrder_PageFaviconByBothRoutes(t *testing.T) {
	srv := siteWithFavicon(page(200, "<title>Plain</title>"))
	defer srv.Close()
	look := lookupOf(t, srv.URL, LookupDeps{Detectors: coreDetectors(), HasPackagedIcon: func(string) bool { return true }})
	want := FaviconDataURL("image/png", fakeIcon)
	if look.IconURL != want || look.IconSource != IconFromPage {
		t.Fatalf("lookup %q (%s), want the page's favicon", look.IconURL, look.IconSource)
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
		// Task 9.13, A13-14: Traefik's own certificate names itself, not the machine: neither of its names is used. A
		// certificate's name that isn't a host name is passed over for one that is.
		{"Traefik's own certificate: the address", NameInputs{Page: &HTTPSnapshot{Status: 200, TLSCertCN: "TRAEFIK DEFAULT CERT",
			TLSCertSANs: []string{"0123456789abcdef0123456789abcdef.0123456789abcdef0123456789abcdef.traefik.default"}}, Host: "192.0.2.5", Port: 443},
			"192.0.2.5 (port 443)", NameFromAddress, ""},
		{"a certificate named in words, then a host name", NameInputs{Page: &HTTPSnapshot{Status: 200, TLSCertCN: "Sample Corp Device", TLSCertSANs: []string{"nas.example.lan"}},
			Host: "192.0.2.5"}, "nas", NameFromHost, "nas.example.lan"},
		{"a reverse name keeps its underscore", NameInputs{Host: "192.0.2.5", ReverseNames: rdns("home_assistant.internal")}, "home_assistant", NameFromHost, "home_assistant.internal"},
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

// A row whose address is a public site gets the shipped icon named after it as its icon pointer, as the tile
// dialog's lookup does (lookupURL's order): a detector's own icon still wins, and a LAN address or a site with
// no shipped icon gets none. Every row is written through saveResult, so scans and file checks alike.
func TestARowOfAPublicSiteGetsTheShippedIconNamedAfterIt(t *testing.T) {
	o, _ := newLimitsOrchestrator(t)
	key := startTestScan(t, o, ScanParams{Ranges: "192.0.2.0/24", Intensity: IntensityLight})
	cases := []struct{ url, icon, want string }{
		{"https://www.github.com/", "", "app:github"},
		{"https://photos.google.com:8443/albums", "", "app:google-photos"},
		{"http://github.com/", "mdi:star", "mdi:star"}, // the detector's own icon wins
		{"http://github.com/", "app:gitea", "app:gitea"},
		{"http://github.com/", "none", "none"}, // a detector that says no icon
		{"http://192.0.2.5/", "", ""},
		{"http://nas.home.lan/", "", ""},                  // not a public site
		{"https://www.no-such-shipped-icon.org/", "", ""}, // no icon of that name ships
		{"ssh://github.com/", "", ""},                     // not a web page
	}
	for i, c := range cases {
		o.saveResult(key, scanfacts.NewResult{Host: "192.0.2.5", Port: 80 + i, URL: c.url,
			Detector: "core/http-fallback", Confidence: ConfidenceMedium, Category: CategoryOther, Name: "Thing",
			Icon: c.icon}, FoundIcon{})
	}
	rows := sinkResults(t, o)
	if len(rows) != len(cases) {
		t.Fatalf("%d rows written, want %d", len(rows), len(cases))
	}
	for i, c := range cases {
		if rows[i].Icon != c.want {
			t.Errorf("%s with icon %q: the row's icon is %q, want %q", c.url, c.icon, rows[i].Icon, c.want)
		}
	}
}
