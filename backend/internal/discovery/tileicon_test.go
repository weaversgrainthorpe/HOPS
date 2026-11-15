package discovery

import (
	"context"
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
