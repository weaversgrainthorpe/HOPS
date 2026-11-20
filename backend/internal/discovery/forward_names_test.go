package discovery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestForwardGuessNamesCuratedFirst(t *testing.T) {
	got := forwardGuessNames()
	if len(got) < len(curatedForwardGuesses) {
		t.Fatalf("got %d names, fewer than the %d curated", len(got), len(curatedForwardGuesses))
	}
	for i, want := range curatedForwardGuesses {
		if got[i] != want {
			t.Fatalf("entry %d = %+v, want curated %+v", i, got[i], want)
		}
	}
	// Spot-check that the curated entries keep their detector links.
	want := []forwardGuess{{"pihole", "core/pihole"}, {"pi-hole", "core/pihole"}, {"proxmox", "core/proxmox"}}
	if !slices.Equal(got[:3], want) {
		t.Fatalf("first entries = %+v, want %+v", got[:3], want)
	}
	// The icon names that follow carry no detector, and are sorted.
	rest := got[len(curatedForwardGuesses):]
	for _, g := range rest {
		if g.DetectorID != "" {
			t.Fatalf("icon name %q has detector %q", g.Sub, g.DetectorID)
		}
	}
	if !slices.IsSortedFunc(rest, func(a, b forwardGuess) int {
		switch {
		case a.Sub < b.Sub:
			return -1
		case a.Sub > b.Sub:
			return 1
		}
		return 0
	}) {
		t.Fatal("icon names are not in alphabetical order")
	}
}

func TestForwardGuessNamesCollapsesVariants(t *testing.T) {
	counts := map[string]int{}
	for _, g := range forwardGuessNames() {
		counts[g.Sub]++
		if !forwardDNSLabel.MatchString(g.Sub) {
			t.Errorf("%q can't be a DNS label", g.Sub)
		}
		if forwardIconVariant.MatchString(g.Sub) {
			t.Errorf("%q still has a variant suffix", g.Sub)
		}
	}
	for n, c := range counts {
		if c != 1 {
			t.Errorf("%q listed %d times", n, c)
		}
	}
	if counts["immich"] != 1 || counts["immich-dark"] != 0 {
		t.Fatalf("immich = %d, immich-dark = %d; want 1 and 0", counts["immich"], counts["immich-dark"])
	}
	// 2fauth ships only as 2fauth.svg and 2fauth-light.svg: one name.
	if counts["2fauth"] != 1 || counts["2fauth-light"] != 0 {
		t.Fatalf("2fauth = %d, 2fauth-light = %d; want 1 and 0", counts["2fauth"], counts["2fauth-light"])
	}
}

func TestForwardGuessNamesCount(t *testing.T) {
	a, b := forwardGuessNames(), forwardGuessNames()
	if len(a) < 1800 {
		t.Fatalf("got %d names, want at least 1800", len(a))
	}
	if !slices.Equal(a, b) {
		t.Fatal("two calls gave different lists")
	}
	// A caller changing its copy doesn't change the next one.
	a[0].Sub = "changed"
	if forwardGuessNames()[0].Sub == "changed" {
		t.Fatal("forwardGuessNames hands out its own list")
	}
	t.Logf("%d names (%d curated)", len(b), len(curatedForwardGuesses))
}

// A site found by a guessed name gets that app's shipped icon when no
// detector gave one, as a packaged slug the tile shows (RouteTileIcon).
func TestForwardResultGetsShippedIcon(t *testing.T) {
	// No detector set: immich.<domain> gets the shipped immich icon.
	r := buildForwardEnumResult("s", "immich", "home.example", "core/immich", "10.9.9.9", nil)
	if r.SuggestedIcon != "immich" {
		t.Fatalf("immich icon = %q, want immich", r.SuggestedIcon)
	}
	if _, u := RouteTileIcon(r.SuggestedIcon); u != DashboardIconPrefix+"immich.svg" {
		t.Fatalf("routed to %q", u)
	}
	// An icon-only name (no detector at all).
	if r := buildForwardEnumResult("s", "2fauth", "home.example", "", "10.9.9.9", nil); r.SuggestedIcon != "2fauth" {
		t.Fatalf("2fauth icon = %q, want 2fauth", r.SuggestedIcon)
	}
	// Only variants ship: the first one, alphabetically.
	if r := buildForwardEnumResult("s", "dagster", "home.example", "", "10.9.9.9", nil); r.SuggestedIcon != "dagster-dark" {
		t.Fatalf("dagster icon = %q, want dagster-dark", r.SuggestedIcon)
	}
	// No shipped icon: the default stays.
	if r := buildForwardEnumResult("s", "nosuchapp", "home.example", "", "10.9.9.9", nil); r.SuggestedIcon != "mdi:web" {
		t.Fatalf("nosuchapp icon = %q, want mdi:web", r.SuggestedIcon)
	}
	// A detector's icon wins over the name's.
	det := httpFingerprintDetector{id: "core/x", name: "X", icon: "proxmox"}
	if r := buildForwardEnumResult("s", "immich", "home.example", "core/x", "10.9.9.9", []Detector{det}); r.SuggestedIcon != "proxmox" {
		t.Fatalf("with a detector icon = %q, want proxmox", r.SuggestedIcon)
	}
}

// immich.<domain> found by the home-domain step, with no detector matching
// its page, gets the shipped immich icon.
func TestForwardEnumFoundNameGetsShippedIcon(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html><head><title>Photos</title></head><body>" + strings.Repeat("x", 4000) + "</body></html>"))
	}))
	defer srv.Close()
	stubForward(t, srv, func(h string) bool { return h == "immich.home.example" }, func(string) bool { return false })
	res, _, _, _, err := enumerateForwardDomain(context.Background(), "icon", "home.example", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || res[0].Hostname != "immich.home.example" {
		t.Fatalf("results = %+v, want immich.home.example only", res)
	}
	if res[0].SuggestedIcon != "immich" {
		t.Fatalf("icon = %q, want immich", res[0].SuggestedIcon)
	}
	if _, u := SettleResultIcon(res[0], nil); u != DashboardIconPrefix+"immich.svg" {
		t.Fatalf("tile icon = %q, want the shipped immich icon", u)
	}
}
