package discovery

import (
	"slices"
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
