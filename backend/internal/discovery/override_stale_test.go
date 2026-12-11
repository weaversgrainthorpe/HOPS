package discovery

import (
	"reflect"
	"strings"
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

// The ids whose 3.1.0 definition differs from today's are exactly the
// ones 3.2 changed: their matching rules (builtinsChangedIn32), and every
// one whose icon was a bare packaged name, now its pointer "app:<name>"
// (owner ruling 2026-12-11: one way to name an icon; each such changed
// built-in shows "out of date" once). When a later release changes another
// built-in, add it here (and to builtinsChangedIn32) on purpose.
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
	rules := map[string]bool{"core/pihole": true, "core/proxmox": true, "core/unifi": true, "core/immich": true, "core/tplink-deco": true, "core/opnsense": true}
	want := map[string]bool{}
	for id := range rules {
		want[id] = true
		if !builtinsChangedIn32[id] {
			t.Errorf("%s: not in builtinsChangedIn32", id)
		}
	}
	for _, d := range NewRegistry(nil).BundledSpecific() {
		if _, was := old[d.ID()]; was && strings.HasPrefix(d.(httpFingerprintDetector).icon, "app:") {
			want[d.ID()] = true
		}
	}
	if len(builtinsChangedIn32) != len(rules) {
		t.Errorf("builtinsChangedIn32 = %v, want %v", builtinsChangedIn32, rules)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("changed since 3.1.0 = %v\nwant %v", got, want)
	}
}

func TestBundledHashGolden(t *testing.T) {
	// Pins DetectorView's field names and order: changing them re-flags
	// every customised built-in. Regenerate only on purpose. Re-pinned
	// 2026-12-11 by the owner's ruling that a detector's icon is a pointer
	// (sonarr's "sonarr" became "app:sonarr"): every built-in whose icon was
	// a bare name has a new fingerprint, and a changed copy of one shows
	// "out of date" once (accepted).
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
