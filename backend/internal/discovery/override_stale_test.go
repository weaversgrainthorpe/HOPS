package discovery

import (
	"reflect"
	"testing"
)

func bundledByID(t *testing.T, id string) Detector {
	t.Helper()
	for _, d := range NewRegistry(nil).BundledSpecific() {
		if d.ID() == id {
			return d
		}
	}
	t.Fatalf("no bundled detector %s", id)
	return nil
}

func TestBundledHashStableAndSensitive(t *testing.T) {
	a := bundledByID(t, "core/pihole")
	h := BundledHash(a)
	if len(h) != 16 || h != BundledHash(a) {
		t.Fatalf("hash %q not 16 stable hex chars", h)
	}
	if h == BundledHash(bundledByID(t, "core/unifi")) {
		t.Error("different detectors share a hash")
	}
	hp := a.(httpFingerprintDetector)
	hp.certNames = append(append([]string(nil), hp.certNames...), "newrule")
	if BundledHash(hp) == h {
		t.Error("hash ignores the 3.2 lists")
	}
	if BundledHash(httpFallbackDetector{}) != "" {
		t.Error("non-fingerprint detector should hash to empty")
	}
}

func frozen(t *testing.T) map[string]string {
	t.Helper()
	h, err := Hashes310()
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// The ids whose 3.1.0 definition differs from today's are exactly the ones 3.2 changed in a part the admin can see in
// Compare: what finds the app (builtinsChangedIn32) or the page its tile opens. An icon stored under another form of
// the same name (3.1.0's "sonarr" is today's "app:sonarr") is no change (Task 9.11, R32-5). When a later release
// changes another built-in, add it here (and to builtinsChangedIn32 when it is its rules) on purpose.
func TestFrozen310HashesDifferExactlyForChangedBuiltins(t *testing.T) {
	old := frozen(t)
	got := map[string]bool{}
	for _, d := range NewRegistry(nil).BundledSpecific() {
		h, ok := old[d.ID()]
		if !ok {
			if !builtinsNewIn32[d.ID()] {
				t.Errorf("bundled %s missing from the 3.1.0 definitions (add it to builtinsNewIn32 if 3.2 added it)", d.ID())
			}
			continue
		}
		if h != BundledHash(d) {
			got[d.ID()] = true
		}
	}
	rules := map[string]bool{"core/pihole": true, "core/proxmox": true, "core/unifi": true, "core/immich": true, "core/tplink-deco": true, "core/opnsense": true,
		"core/pgadmin": true, "core/phpmyadmin": true, "core/adminer": true}
	want := map[string]bool{"core/guacamole": true, "core/viewpower": true} // the page their tile opens (A11-03)
	for id := range rules {
		want[id] = true
		if !builtinsChangedIn32[id] {
			t.Errorf("%s: not in builtinsChangedIn32", id)
		}
	}
	if len(builtinsChangedIn32) != len(rules) {
		t.Errorf("builtinsChangedIn32 = %v, want %v", builtinsChangedIn32, rules)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%d changed since 3.1.0 = %v\nwant %v", len(got), got, want)
	}
}

// Each part Compare shows counts as a change; the any-port rule, which Compare doesn't show and a changed copy takes
// from the built-in anyway, doesn't (R32-5).
func TestAChangeCountsOnlyWhenCompareShowsIt(t *testing.T) {
	d := bundledByID(t, "core/pihole").(httpFingerprintDetector)
	for part, change := range map[string]func(*httpFingerprintDetector){
		"Name":                 func(h *httpFingerprintDetector) { h.name = "x" },
		"Description":          func(h *httpFingerprintDetector) { h.description = "x" },
		"Icon":                 func(h *httpFingerprintDetector) { h.icon = "app:other" },
		"Category":             func(h *httpFingerprintDetector) { h.category = "x" },
		"Page to open":         func(h *httpFingerprintDetector) { h.urlPath = "/x" },
		"Confidence":           func(h *httpFingerprintDetector) { h.confidence = "low" },
		"Ports":                func(h *httpFingerprintDetector) { h.ports = []int{1} },
		"Extra pages to check": func(h *httpFingerprintDetector) { h.paths = nil },
		"Page text contains":   func(h *httpFingerprintDetector) { h.bodyContains = []string{"x"} },
		"Certificate name":     func(h *httpFingerprintDetector) { h.certNames = []string{"x"} },
	} {
		c := d
		change(&c)
		if BundledHash(c) == BundledHash(d) {
			t.Errorf("%s: a change isn't seen", part)
		}
	}
	c := d
	c.anyPort = &anyPortRule{bodyContains: []string{"x"}, headerKeys: []string{"x"}}
	if BundledHash(c) != BundledHash(d) {
		t.Error("the any-port rule counts as a change")
	}
}

func TestBundledHashGolden(t *testing.T) {
	// Pins DetectorView's field names and order: changing them re-flags
	// every customised built-in. Regenerate only on purpose. Re-pinned
	// 2026-12-11 by the owner's ruling that a detector's icon is a pointer
	// (sonarr's "sonarr" became "app:sonarr"): every built-in whose icon was
	// a bare name has a new fingerprint. That marks no changed copy out of
	// date: Hashes310 reads 3.1.0's bare names as the same pointers.
	d := bundledByID(t, "core/sonarr")
	if got, want := BundledHash(d), "e0648e90fa5fd932"; got != want {
		t.Fatalf("BundledHash(core/sonarr) = %q, want %q (did DetectorView change?)", got, want)
	}
}

// The Detectors page's built-ins (BuiltInDefinitions) lose nothing: each, compiled as the tables' definitions are,
// is the built-in itself (the same fingerprint), so the list shows exactly what HOPS runs.
func TestEachBuiltInDefinitionIsTheBuiltInItself(t *testing.T) {
	defs := BuiltInDefinitions()
	n := 0
	for _, d := range NewRegistry(nil).BundledSpecific() {
		if DetectorWireView(d) != nil {
			n++
		}
	}
	if len(defs) == 0 || len(defs) != n {
		t.Fatalf("%d definitions for %d listable built-ins", len(defs), n)
	}
	for _, def := range defs {
		c, err := compileDetector(def)
		if err != nil {
			t.Fatalf("%s: %v", def.BuiltinKey, err)
		}
		if got, want := BundledHash(c), BundledHash(bundledByID(t, def.BuiltinKey)); got != want || !def.Enabled {
			t.Errorf("%s: fingerprint %q, want %q (enabled %v)", def.BuiltinKey, got, want, def.Enabled)
		}
	}
}
