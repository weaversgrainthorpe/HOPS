package discovery

import (
	"errors"
	"math"
	"strings"
	"testing"
)

// withBuiltins replaces the built-in table for one test.
func withBuiltins(t *testing.T, m map[int32]FaviconMatch) {
	t.Helper()
	old := builtinFingerprints
	builtinFingerprints = func() map[int32]FaviconMatch { return m }
	t.Cleanup(func() { builtinFingerprints = old })
}

func noClaim(int32) string { return "" }

func TestAddListLookup(t *testing.T) {
	withBuiltins(t, nil)
	s, _ := newDetectorStore(t)
	f := Fingerprint{Hash: 111, Name: "My Wiki", Category: CategoryOther, Hint: "behind proxy"}
	if err := s.AddFingerprint(f, noClaim); err != nil {
		t.Fatal(err)
	}
	if err := s.AddFingerprint(Fingerprint{Hash: 7, Name: "Alpha", Category: CategoryOther}, noClaim); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListFingerprints()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Name != "Alpha" || list[1].Name != "My Wiki" {
		t.Fatalf("list not by name: %+v", list)
	}
	if list[1].Source != "added" || !list[1].Enabled || list[1].Hint != "behind proxy" {
		t.Errorf("row: %+v", list[1])
	}
	got, ok, err := s.LookupFingerprint(111)
	if err != nil || !ok || got.Name != "My Wiki" {
		t.Fatalf("lookup: %+v %v %v", got, ok, err)
	}
	if _, ok, _ := s.LookupFingerprint(5); ok {
		t.Error("unknown hash found")
	}
	// update + delete
	f.Name = "Wiki"
	if err := s.UpdateFingerprint(f); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := s.LookupFingerprint(111); got.Name != "Wiki" {
		t.Errorf("update lost: %+v", got)
	}
	if err := s.DeleteFingerprint(111); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.LookupFingerprint(111); ok {
		t.Error("deleted row still found")
	}
}

func TestFingerprintValidation(t *testing.T) {
	withBuiltins(t, nil)
	s, _ := newDetectorStore(t)
	s.SetIconExists(func(n string) (bool, error) { return n == "sonarr", nil })
	for name, f := range map[string]Fingerprint{
		"no name":      {Hash: 1, Category: CategoryOther},
		"bad category": {Hash: 1, Name: "x", Category: "nonsense"},
		"unknown icon": {Hash: 1, Name: "x", Category: CategoryOther, Icon: "nope"},
		"bad source":   {Hash: 1, Name: "x", Category: CategoryOther, Source: "builtin"},
		"long name":    {Hash: 1, Name: strings.Repeat("a", 101), Category: CategoryOther},
		"long hint":    {Hash: 1, Name: "x", Category: CategoryOther, Hint: strings.Repeat("a", 201)},
	} {
		err := s.AddFingerprint(f, noClaim)
		if !errors.As(err, new(*ValidationError)) {
			t.Errorf("%s: want ValidationError, got %v", name, err)
		}
	}
	if err := s.AddFingerprint(Fingerprint{Hash: 1, Name: "x", Category: CategoryOther, Icon: "sonarr", Source: "imported"}, noClaim); err != nil {
		t.Errorf("valid icon/imported refused: %v", err)
	}
}

func TestAdminEntryBeatsNothingBuiltinWins(t *testing.T) {
	withBuiltins(t, map[int32]FaviconMatch{42: {Name: "Known App", Category: CategoryOther}})
	s, _ := newDetectorStore(t)
	err := s.AddFingerprint(Fingerprint{Hash: 42, Name: "Mine", Category: CategoryOther}, noClaim)
	if !errors.Is(err, ErrFingerprintExists) || !strings.Contains(err.Error(), "Known App") {
		t.Fatalf("want exists naming built-in, got %v", err)
	}
	// duplicate admin entry names the existing entry
	if err := s.AddFingerprint(Fingerprint{Hash: 9, Name: "First", Category: CategoryOther}, noClaim); err != nil {
		t.Fatal(err)
	}
	err = s.AddFingerprint(Fingerprint{Hash: 9, Name: "Second", Category: CategoryOther}, noClaim)
	if !errors.Is(err, ErrFingerprintExists) || !strings.Contains(err.Error(), "First") {
		t.Fatalf("want exists naming admin entry, got %v", err)
	}
}

func TestSwitchOffBuiltinHidesFromLookupNotFromList(t *testing.T) {
	withBuiltins(t, map[int32]FaviconMatch{42: {Name: "Known App", Category: CategoryOther}})
	s, _ := newDetectorStore(t)
	if got, ok, _ := s.LookupFingerprint(42); !ok || got.Source != "builtin" || !got.Enabled {
		t.Fatalf("builtin lookup: %+v %v", got, ok)
	}
	if err := s.SetBuiltinOff(42, true); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.LookupFingerprint(42); ok {
		t.Error("switched-off built-in still found")
	}
	list, _ := s.ListFingerprints()
	if len(list) != 1 || list[0].Enabled || list[0].Source != "builtin" {
		t.Fatalf("list: %+v", list)
	}
	// A switched-off built-in's hash can take your own row (Task 59 M3,
	// TestOwnRowOnBuiltinHashOnlyWhileSwitchedOff); here none is added.
	if err := s.SetBuiltinOff(42, false); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.LookupFingerprint(42); !ok {
		t.Error("switch back on failed")
	}
	if err := s.SetBuiltinOff(999, true); err == nil {
		t.Error("unknown built-in hash accepted")
	}
}

func TestSwitchOffDoesNotAffectDetectorFavicon(t *testing.T) {
	withBuiltins(t, map[int32]FaviconMatch{42: {Name: "Known App", Category: CategoryOther}})
	s, _ := newDetectorStore(t)
	if err := s.SetBuiltinOff(42, true); err != nil {
		t.Fatal(err)
	}
	det := httpFingerprintDetector{id: "user/mine", name: "Mine", faviconHashes: []int32{42}}
	if got := matchUserDetectorByFavicon(42, []Detector{det}); got == nil || got.ID() != "user/mine" {
		t.Fatalf("detector favicon no longer matches: %v", got)
	}
}

func TestDetectorHashClaimRefusesAdd(t *testing.T) {
	withBuiltins(t, nil)
	s, _ := newDetectorStore(t)
	claim := func(h int32) string {
		if h == 77 {
			return "Sonarr"
		}
		return ""
	}
	err := s.AddFingerprint(Fingerprint{Hash: 77, Name: "x", Category: CategoryOther}, claim)
	if !errors.Is(err, ErrFingerprintExists) || !strings.Contains(err.Error(), "Sonarr") {
		t.Fatalf("want exists naming detector, got %v", err)
	}
}

func TestRegistryFaviconClaimant(t *testing.T) {
	r := NewRegistry(nil)
	r.bundled = append(r.bundled, httpFingerprintDetector{id: "core/zz", name: "Zed", faviconHashes: []int32{5150}})
	c := r.FaviconClaimant()
	if c(5150) != "Zed" || c(1) != "" {
		t.Errorf("claimant: %q %q", c(5150), c(1))
	}
}

func TestFingerprintLimit(t *testing.T) {
	withBuiltins(t, nil)
	s, db := newDetectorStore(t)
	if _, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < ?)
		INSERT INTO favicon_fingerprints (hash, name, category, source) SELECT i, 'n' || i, 'other', 'added' FROM n`, maxFingerprints); err != nil {
		t.Fatal(err)
	}
	err := s.AddFingerprint(Fingerprint{Hash: -1, Name: "over", Category: CategoryOther}, noClaim)
	if !errors.Is(err, ErrFingerprintLimit) {
		t.Fatalf("want limit, got %v", err)
	}
}

func TestDeleteBuiltinRefused(t *testing.T) {
	withBuiltins(t, map[int32]FaviconMatch{42: {Name: "Known App", Category: CategoryOther}})
	s, _ := newDetectorStore(t)
	if err := s.DeleteFingerprint(42); err == nil {
		t.Error("deleting a built-in must be refused")
	}
	if err := s.UpdateFingerprint(Fingerprint{Hash: 42, Name: "x", Category: CategoryOther}); err == nil {
		t.Error("updating a built-in must be refused")
	}
	if err := s.DeleteFingerprint(12345); !errors.Is(err, ErrFingerprintNotFound) {
		t.Errorf("missing row: %v", err)
	}
}

func TestScanFaviconFallbackUsesAdminEntry(t *testing.T) {
	withBuiltins(t, nil)
	o, store, _ := newLimitsOrchestrator(t)
	if err := store.AddFingerprint(Fingerprint{Hash: 555, Name: "Home Wiki", Category: CategoryOther, Icon: ""}, noClaim); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateScan("scan1", "10.0.0.0/30", "normal", "", "", 0); err != nil {
		t.Fatal(err)
	}
	fps := o.loadFingerprintsForScan("scan1")
	if fps == nil {
		t.Fatal("fingerprints not loaded")
	}
	if !o.emitFaviconFingerprint("scan1", "10.0.0.2", "", 8080, false, 555, "data:image/png;base64,AAAA", fps) {
		t.Fatal("no result emitted")
	}
	if o.emitFaviconFingerprint("scan1", "10.0.0.2", "", 8081, false, 556, "x", fps) {
		t.Fatal("unknown hash emitted")
	}
	rs, err := store.ListResults("scan1")
	if err != nil || len(rs) != 1 {
		t.Fatalf("results: %v %v", rs, err)
	}
	r := rs[0]
	if r.DetectorID != "core/favicon" || r.SuggestedName != "Home Wiki" || r.Confidence != ConfidenceMedium || r.Port != 8080 {
		t.Errorf("result: %+v", r)
	}
}

func TestScanWarnsWhenFingerprintStoreFails(t *testing.T) {
	withBuiltins(t, nil)
	o, store, _ := newLimitsOrchestrator(t)
	if _, err := store.db.Exec(`DROP TABLE favicon_fingerprints`); err != nil {
		t.Fatal(err)
	}
	if fps := o.loadFingerprintsForScan("scanX"); fps != nil {
		t.Errorf("fallback must be skipped on store error, got %v", fps)
	}
	w := o.Warnings("scanX")
	if len(w) != 1 || !strings.HasPrefix(w[0], "Icon matching was skipped for this scan: HOPS couldn't read its fingerprints") {
		t.Errorf("warnings: %v", w)
	}
	if o.emitFaviconFingerprint("scanX", "h", "", 80, false, 1, "x", nil) {
		t.Error("nil table must not emit")
	}
}

func TestFingerprintIconRefusedWhenCheckNotConfigured(t *testing.T) {
	withBuiltins(t, nil)
	s, _ := newDetectorStore(t)
	err := s.AddFingerprint(Fingerprint{Hash: 1, Name: "x", Category: CategoryOther, Icon: "sonarr"}, noClaim)
	if !errors.As(err, new(*ValidationError)) || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("want not-configured refusal, got %v", err)
	}
}

func TestFingerprintNameTrimAndRunes(t *testing.T) {
	withBuiltins(t, nil)
	s, _ := newDetectorStore(t)
	if err := s.AddFingerprint(Fingerprint{Hash: 1, Name: "   ", Category: CategoryOther}, noClaim); !errors.As(err, new(*ValidationError)) {
		t.Errorf("blank name: %v", err)
	}
	if err := s.AddFingerprint(Fingerprint{Hash: 2, Name: strings.Repeat("é", 100), Category: CategoryOther}, noClaim); err != nil {
		t.Errorf("100 runes refused: %v", err)
	}
	if err := s.AddFingerprint(Fingerprint{Hash: 3, Name: " Padded ", Category: CategoryOther}, noClaim); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := s.LookupFingerprint(3); got.Name != "Padded" {
		t.Errorf("name not trimmed: %q", got.Name)
	}
}

func TestFingerprintExtremeHashesRoundTrip(t *testing.T) {
	withBuiltins(t, nil)
	s, _ := newDetectorStore(t)
	hs := []int32{-1, -123456789, math.MinInt32, math.MaxInt32, 0}
	for i, h := range hs {
		if err := s.AddFingerprint(Fingerprint{Hash: h, Name: string(rune('A' + i)), Category: CategoryOther}, noClaim); err != nil {
			t.Fatal(err)
		}
	}
	list, _ := s.ListFingerprints()
	if len(list) != len(hs) {
		t.Fatalf("list: %+v", list)
	}
	for i, h := range hs {
		got, ok, err := s.LookupFingerprint(h)
		if err != nil || !ok || got.Hash != h || list[i].Hash != h {
			t.Errorf("hash %d: %+v %v %v list=%d", h, got, ok, err, list[i].Hash)
		}
	}
}

func TestFaviconClaimantLoadsDetectorsOnce(t *testing.T) {
	r := NewRegistry(nil)
	calls := 0
	r.loadUser = func() ([]Detector, []string) {
		calls++
		return []Detector{httpFingerprintDetector{id: "user/zz", name: "Zed", faviconHashes: []int32{5150}}}, nil
	}
	c := r.FaviconClaimant()
	for i := 0; i < 50; i++ {
		if c(5150) != "Zed" || c(int32(i)+1) != "" {
			t.Fatal("wrong claimant")
		}
	}
	if calls != 1 {
		t.Fatalf("loader ran %d times, want 1", calls)
	}
}

// M3 (Task 59 fix round 1): your own row on a built-in's hash is allowed only
// while that built-in is switched off.
func TestOwnRowOnBuiltinHashOnlyWhileSwitchedOff(t *testing.T) {
	withBuiltins(t, map[int32]FaviconMatch{42: {Name: "Shipped App", Category: CategoryOther}})
	s, _ := newDetectorStore(t)
	own := Fingerprint{Hash: 42, Name: "My Service", Category: CategoryOther}

	// Built-in on: refused, naming the built-in and saying to switch it off.
	err := s.AddFingerprint(own, noClaim)
	if !errors.Is(err, ErrFingerprintExists) || !strings.Contains(err.Error(), "Shipped App (built-in)") || !strings.Contains(err.Error(), "switch the built-in off") {
		t.Fatalf("add while on: %v", err)
	}
	// Switched off: allowed, and editable/deletable as your own.
	if err := s.SetBuiltinOff(42, true); err != nil {
		t.Fatal(err)
	}
	if err := s.AddFingerprint(own, noClaim); err != nil {
		t.Fatalf("add while off: %v", err)
	}
	own.Name = "My Service 2"
	if err := s.UpdateFingerprint(own); err != nil {
		t.Fatalf("edit own row on a built-in hash: %v", err)
	}
	if got, ok, err := s.LookupFingerprint(42); err != nil || !ok || got.Name != "My Service 2" || got.Source != "added" {
		t.Fatalf("lookup: %+v %v %v", got, ok, err)
	}
}

// M3: switching the built-in back on is refused while your own row exists,
// with a plain reason; after deleting your own, it switches on.
func TestSwitchOnRefusedWhileOwnRowExists(t *testing.T) {
	withBuiltins(t, map[int32]FaviconMatch{42: {Name: "Shipped App", Category: CategoryOther}})
	s, _ := newDetectorStore(t)
	if err := s.SetBuiltinOff(42, true); err != nil {
		t.Fatal(err)
	}
	if err := s.AddFingerprint(Fingerprint{Hash: 42, Name: "My Service", Category: CategoryOther}, noClaim); err != nil {
		t.Fatal(err)
	}
	err := s.SetBuiltinOff(42, false)
	if !errors.Is(err, ErrFingerprintBuiltinShadowed) || !strings.Contains(err.Error(), `"My Service"`) || !strings.Contains(err.Error(), "Delete your own one first") {
		t.Fatalf("switch on with own row: %v", err)
	}
	if off, err := s.builtinIsOff(42); err != nil || !off {
		t.Fatalf("refused switch-on still changed it: off=%v %v", off, err)
	}
	if err := s.DeleteFingerprint(42); err != nil {
		t.Fatalf("delete own row: %v", err)
	}
	if err := s.DeleteFingerprint(42); !errors.Is(err, ErrFingerprintBuiltin) {
		t.Fatalf("deleting the built-in itself: %v", err)
	}
	if err := s.SetBuiltinOff(42, false); err != nil {
		t.Fatalf("switch on after delete: %v", err)
	}
	if got, ok, _ := s.LookupFingerprint(42); !ok || got.Source != "builtin" {
		t.Fatalf("built-in back: %+v %v", got, ok)
	}
}

// M3: one hash never has two matching rows: with your own row on a
// switched-off built-in's hash, lookups and scans see only yours.
func TestOneHashOneMatchingRow(t *testing.T) {
	withBuiltins(t, map[int32]FaviconMatch{42: {Name: "Shipped App", Category: CategoryOther}})
	o, store, _ := newLimitsOrchestrator(t)
	if err := store.SetBuiltinOff(42, true); err != nil {
		t.Fatal(err)
	}
	if err := store.AddFingerprint(Fingerprint{Hash: 42, Name: "My Service", Category: CategoryOther}, noClaim); err != nil {
		t.Fatal(err)
	}
	list, err := store.ListFingerprints()
	if err != nil {
		t.Fatal(err)
	}
	enabled := 0
	for _, f := range list {
		if f.Hash == 42 && f.Enabled {
			enabled++
			if f.Source == "builtin" {
				t.Errorf("the built-in is enabled alongside your own row")
			}
		}
	}
	if enabled != 1 {
		t.Fatalf("%d enabled rows for one hash: %+v", enabled, list)
	}
	fps := o.loadFingerprintsForScan("s")
	if len(fps) != 1 || fps[42].Name != "My Service" {
		t.Fatalf("scan fingerprints: %+v", fps)
	}
	if got, ok, _ := store.LookupFingerprint(42); !ok || got.Name != "My Service" {
		t.Fatalf("lookup: %+v", got)
	}
}

// A failed icon check (the lookup itself errs) is ErrIconCheck, never a ValidationError that reads as an
// unknown icon, and nothing is stored (Task 82 fix round 1).
func TestFingerprintIconCheckFailureIsNotARefusal(t *testing.T) {
	withBuiltins(t, nil)
	s, _ := newDetectorStore(t)
	s.SetIconExists(func(string) (bool, error) { return false, errors.New("database is locked") })
	err := s.AddFingerprint(Fingerprint{Hash: 7, Name: "x", Category: CategoryOther, Icon: "sonarr"}, noClaim)
	var ve *ValidationError
	if !errors.Is(err, ErrIconCheck) || errors.As(err, &ve) {
		t.Fatalf("err: %v", err)
	}
	if _, ok, _ := s.LookupFingerprint(7); ok {
		t.Fatal("stored")
	}
}
