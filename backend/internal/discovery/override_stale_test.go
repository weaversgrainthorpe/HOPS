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

func legacyOverride(t *testing.T, s *Store, id string) {
	t.Helper()
	d := baseUD()
	d.ID = id
	d.Enabled = true
	d.BodyContains = []string{"signature"}
	if err := s.CreateDetector(d); err != nil {
		t.Fatal(err)
	}
}

func storedBase(t *testing.T, s *Store, id string) string {
	t.Helper()
	d, err := s.GetDetector(id)
	if err != nil {
		t.Fatal(err)
	}
	return d.BaseHash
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

func TestOverrideStaleWhenBuiltinChanges(t *testing.T) {
	b := bundledByID(t, "core/pihole")
	if !OverrideStale(b, &UserDetector{ID: "core/pihole", BaseHash: "deadbeefdeadbeef"}) {
		t.Error("fake hash should be stale")
	}
	if !OverrideStale(b, &UserDetector{ID: "core/pihole", BaseHash: ""}) {
		t.Error("empty hash must count as stale")
	}
	if OverrideStale(b, &UserDetector{ID: "core/pihole", BaseHash: BundledHash(b)}) {
		t.Error("current hash must not be stale")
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

func TestLegacyOverrideUnchangedBuiltinIsStampedNotStale(t *testing.T) {
	s, _ := newDetectorStore(t)
	// core/homepage is unchanged since 3.1.0 (its icon was already a pointer, mdi:view-dashboard).
	legacyOverride(t, s, "core/homepage")
	if err := s.StampLegacyOverrideBases(frozen(t)); err != nil {
		t.Fatal(err)
	}
	b := bundledByID(t, "core/homepage")
	d, _ := s.GetDetector("core/homepage")
	if d.BaseHash == "" || OverrideStale(b, d) {
		t.Errorf("unchanged built-in: base %q, stale %v", d.BaseHash, OverrideStale(b, d))
	}
}

func TestLegacyOverrideChangedBuiltinIsStale(t *testing.T) {
	s, _ := newDetectorStore(t)
	legacyOverride(t, s, "core/pihole")
	if err := s.StampLegacyOverrideBases(frozen(t)); err != nil {
		t.Fatal(err)
	}
	d, _ := s.GetDetector("core/pihole")
	if d.BaseHash != frozen(t)["core/pihole"] || !OverrideStale(bundledByID(t, "core/pihole"), d) {
		t.Errorf("changed built-in must be stamped with its 3.1.0 hash and stale, base %q", d.BaseHash)
	}
}

func TestLegacyOverrideUnknownIDStaysUnstamped(t *testing.T) {
	s, _ := newDetectorStore(t)
	legacyOverride(t, s, "core/not-in-310")
	if err := s.StampLegacyOverrideBases(frozen(t)); err != nil {
		t.Fatal(err)
	}
	if got := storedBase(t, s, "core/not-in-310"); got != "" {
		t.Errorf("id absent from 3.1.0 stamped %q", got)
	}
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

func TestOverrideStaleWhenCurrentHashEmpty(t *testing.T) {
	if !OverrideStale(httpFallbackDetector{}, &UserDetector{ID: "core/x", BaseHash: ""}) {
		t.Error("empty current hash must report stale")
	}
}

func TestStampDoesNotTouchStampedOrUserRows(t *testing.T) {
	s, _ := newDetectorStore(t)
	legacyOverride(t, s, "core/sonarr")
	if err := s.SetBaseHash("core/sonarr", "oldoldoldoldold1"); err != nil {
		t.Fatal(err)
	}
	u := baseUD()
	u.BodyContains = []string{"signature"}
	if err := s.CreateDetector(u); err != nil {
		t.Fatal(err)
	}
	if err := s.StampLegacyOverrideBases(frozen(t)); err != nil {
		t.Fatal(err)
	}
	if got := storedBase(t, s, "core/sonarr"); got != "oldoldoldoldold1" {
		t.Errorf("stamped row rewritten to %q", got)
	}
	if got := storedBase(t, s, u.ID); got != "" {
		t.Errorf("user row stamped %q", got)
	}
}

func TestStampFailureLeavesRowsStale(t *testing.T) {
	s, db := newDetectorStore(t)
	legacyOverride(t, s, "core/sonarr")
	if _, err := db.Exec(`CREATE TRIGGER no_stamp BEFORE UPDATE ON user_detectors BEGIN SELECT RAISE(ABORT, 'disk says no'); END`); err != nil {
		t.Fatal(err)
	}
	err := s.StampLegacyOverrideBases(frozen(t))
	if err == nil {
		t.Fatal("stamp failure must be returned")
	}
	d, _ := s.GetDetector("core/sonarr")
	if d.BaseHash != "" || !OverrideStale(bundledByID(t, "core/sonarr"), d) {
		t.Errorf("row must stay flagged after a failed stamp, base %q", d.BaseHash)
	}
}

func TestOrchestratorStampsFrozen310Hashes(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	legacyOverride(t, store, "core/sonarr")
	legacyOverride(t, store, "core/pihole")
	if err := o.StampOverrideBases(); err != nil {
		t.Fatal(err)
	}
	if storedBase(t, store, "core/sonarr") != frozen(t)["core/sonarr"] {
		t.Error("sonarr not stamped with its 3.1.0 hash")
	}
	if d, _ := store.GetDetector("core/pihole"); !OverrideStale(bundledByID(t, "core/pihole"), d) {
		t.Error("pihole should be stale after stamping")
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
