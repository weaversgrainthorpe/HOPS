package discovery

import "testing"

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

func currentHashes() map[string]string {
	out := map[string]string{}
	for _, d := range NewRegistry(nil).BundledSpecific() {
		out[d.ID()] = BundledHash(d)
	}
	return out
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

func TestLegacyOverrideUnchangedBuiltinIsStampedNotStale(t *testing.T) {
	s, _ := newDetectorStore(t)
	legacyOverride(t, s, "core/sonarr")
	cur := currentHashes()
	if err := s.StampLegacyOverrideBases(cur, builtinsChangedIn32); err != nil {
		t.Fatal(err)
	}
	b := bundledByID(t, "core/sonarr")
	d, _ := s.GetDetector("core/sonarr")
	if d.BaseHash != cur["core/sonarr"] || OverrideStale(b, d) {
		t.Errorf("unchanged built-in: base %q, stale %v", d.BaseHash, OverrideStale(b, d))
	}
}

func TestLegacyOverrideChangedBuiltinIsStale(t *testing.T) {
	s, _ := newDetectorStore(t)
	legacyOverride(t, s, "core/pihole")
	if err := s.StampLegacyOverrideBases(currentHashes(), builtinsChangedIn32); err != nil {
		t.Fatal(err)
	}
	d, _ := s.GetDetector("core/pihole")
	if d.BaseHash != "" || !OverrideStale(bundledByID(t, "core/pihole"), d) {
		t.Errorf("changed built-in must stay unstamped and stale, base %q", d.BaseHash)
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
	if err := s.StampLegacyOverrideBases(currentHashes(), nil); err != nil {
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
	err := s.StampLegacyOverrideBases(currentHashes(), builtinsChangedIn32)
	if err == nil {
		t.Fatal("stamp failure must be returned")
	}
	d, _ := s.GetDetector("core/sonarr")
	if d.BaseHash != "" || !OverrideStale(bundledByID(t, "core/sonarr"), d) {
		t.Errorf("row must stay flagged after a failed stamp, base %q", d.BaseHash)
	}
}

func TestOrchestratorStampsFromBundledAndChangedList(t *testing.T) {
	o, store, _ := newLimitsOrchestrator(t)
	legacyOverride(t, store, "core/sonarr")
	legacyOverride(t, store, "core/pihole")
	if err := o.StampOverrideBases(); err != nil {
		t.Fatal(err)
	}
	if storedBase(t, store, "core/sonarr") == "" {
		t.Error("unchanged built-in not stamped")
	}
	if storedBase(t, store, "core/pihole") != "" {
		t.Error("changed built-in was stamped")
	}
}
