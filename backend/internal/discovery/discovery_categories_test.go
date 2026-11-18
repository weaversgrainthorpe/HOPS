package discovery

import (
	"errors"
	"os"
	"regexp"
	"strings"
	"testing"
)

func countWhere(t *testing.T, s *Store, table, slug string) int {
	t.Helper()
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE category = ?`, slug).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// seedUses puts one detector, one fingerprint and two scan results (one in an
// older scan) in slug.
func seedUses(t *testing.T, s *Store, slug string) {
	t.Helper()
	d := baseUD()
	d.Category = slug
	d.BodyContains = []string{"lab rack"}
	if err := s.CreateDetector(d); err != nil {
		t.Fatal(err)
	}
	if err := s.AddFingerprint(Fingerprint{Hash: 4242, Name: "Lab thing", Category: slug}, noClaim); err != nil {
		t.Fatal(err)
	}
	for i, scan := range []string{"old-scan", "new-scan"} {
		if _, err := s.CreateScan(scan, "10.0.0.0/30", "light", "", "", 0); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(`UPDATE scans SET created_at = ? WHERE id = ?`, []string{"2026-01-01 00:00:00", "2026-02-01 00:00:00"}[i], scan); err != nil {
			t.Fatal(err)
		}
		if err := s.InsertResult(&Result{ID: scan + "-r", ScanID: scan, Host: "lab.example.lan", Port: 80, DetectorID: d.ID,
			Confidence: "high", Category: slug, SuggestedName: "Lab", SuggestedURL: "http://lab.example.lan", CurateState: CuratePending}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCategoriesMergedList(t *testing.T) {
	s, _ := newDetectorStore(t)
	list, err := s.Categories()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != len(categoryCatalogue) {
		t.Fatalf("fresh list has %d, want the %d built-ins", len(list), len(categoryCatalogue))
	}
	for _, c := range list {
		if !c.Builtin {
			t.Errorf("%s not marked built-in", c.Slug)
		}
	}
	zeta, err := s.CreateCategory("Zeta lab", "mdi:flask")
	if err != nil {
		t.Fatal(err)
	}
	alpha, err := s.CreateCategory("  alpha rack ", "mdi:server")
	if err != nil {
		t.Fatal(err)
	}
	if alpha.DisplayName != "alpha rack" || alpha.Slug != "alpha-rack" || alpha.Builtin {
		t.Errorf("created %+v", alpha)
	}
	list, _ = s.Categories()
	n := len(list)
	if n != len(categoryCatalogue)+2 || list[n-2].Slug != alpha.Slug || list[n-1].Slug != zeta.Slug {
		t.Fatalf("merged list tail: %+v", list[len(categoryCatalogue):])
	}
	if ok, _ := s.CategoryKnown(zeta.Slug); !ok {
		t.Error("your category not known")
	}
	if ok, _ := s.CategoryKnown("nope"); ok {
		t.Error("unknown slug known")
	}
}

func TestCategoryNameRules(t *testing.T) {
	s, _ := newDetectorStore(t)
	lab, err := s.CreateCategory("Lab", "mdi:flask")
	if err != nil {
		t.Fatal(err)
	}
	var ne *CategoryNameError
	for _, name := range []string{"lab", " LAB ", "Media", "smart HOME", "", "   ", strings.Repeat("x", 101), "a\x01b"} {
		if _, err := s.CreateCategory(name, "mdi:flask"); !errors.As(err, &ne) {
			t.Errorf("create %q: %v, want a name error", name, err)
		}
	}
	// A built-in's slug as a name is fine (not its display name); the slug steps aside.
	auth, err := s.CreateCategory("Auth", "mdi:key")
	if err != nil {
		t.Fatal(err)
	}
	if auth.Slug == CategoryAuth || IsBuiltinCategory(auth.Slug) {
		t.Errorf("slug %q collides with a built-in", auth.Slug)
	}
	// Rename: the same rules, its own name in another case is fine.
	if _, err := s.UpdateCategory(lab.Slug, ptr("auth"), nil); !errors.As(err, &ne) {
		t.Errorf("rename onto a taken name: %v", err)
	}
	if _, err := s.UpdateCategory(lab.Slug, ptr("Network"), nil); !errors.As(err, &ne) {
		t.Errorf("rename onto a built-in name: %v", err)
	}
	got, err := s.UpdateCategory(lab.Slug, ptr("LAB"), ptr("mdi:test-tube"))
	// The stored icon is kept, but your categories all show the one icon (Task 74).
	if err != nil || got.DisplayName != "LAB" || got.Icon != UserCategoryIcon || got.Slug != lab.Slug {
		t.Fatalf("rename+icon: %+v %v", got, err)
	}
	if _, err := s.UpdateCategory(CategoryMedia, ptr("Films"), nil); !errors.Is(err, ErrCategoryBuiltin) {
		t.Errorf("rename a built-in: %v", err)
	}
	if _, err := s.UpdateCategory(CategoryMedia, nil, ptr("mdi:film")); !errors.Is(err, ErrCategoryBuiltin) {
		t.Errorf("new icon on a built-in: %v", err)
	}
	if _, err := s.DeleteCategory(CategoryMedia, CategoryOther); !errors.Is(err, ErrCategoryBuiltin) {
		t.Errorf("delete a built-in: %v", err)
	}
	if _, err := s.UpdateCategory("gone", ptr("X"), nil); !errors.Is(err, ErrCategoryNotFound) {
		t.Errorf("rename a missing one: %v", err)
	}
}

func ptr(s string) *string { return &s }

func TestSavesAcceptYourCategories(t *testing.T) {
	s, _ := newDetectorStore(t)
	lab, _ := s.CreateCategory("Lab", "mdi:flask")
	seedUses(t, s, lab.Slug) // detector, fingerprint and results all saved in it
	if err := s.UpdateResultCategory("new-scan", "new-scan-r", lab.Slug); err != nil {
		t.Errorf("result into your category: %v", err)
	}
	var ve *ValidationError
	if err := s.UpdateResultCategory("new-scan", "new-scan-r", "nope"); !errors.As(err, &ve) {
		t.Errorf("result into an unknown category: %v", err)
	}
	d := baseUD()
	d.ID, d.Category, d.BodyContains = "user/y", "nope", []string{"yyyy"}
	if err := s.CreateDetector(d); !errors.As(err, &ve) || !strings.Contains(ve.Reason, "unknown category") {
		t.Errorf("detector in an unknown category: %v", err)
	}
	if err := s.AddFingerprint(Fingerprint{Hash: 7, Name: "Y", Category: "nope"}, noClaim); !errors.As(err, &ve) {
		t.Errorf("fingerprint in an unknown category: %v", err)
	}
}

func TestDeleteCategoryMovesEveryUse(t *testing.T) {
	s, _ := newDetectorStore(t)
	lab, _ := s.CreateCategory("Lab", "mdi:flask")
	rack, _ := s.CreateCategory("Rack", "mdi:server")
	seedUses(t, s, lab.Slug)

	uses, err := s.CategoryUsage(nil)
	if err != nil {
		t.Fatal(err)
	}
	if u := uses[lab.Slug]; u.Detectors != 1 || u.Fingerprints != 1 || u.Results != 2 || u.LatestResults != 1 {
		t.Errorf("uses %+v", u)
	}

	var iu *CategoryInUseError
	if _, err := s.DeleteCategory(lab.Slug, ""); !errors.As(err, &iu) || iu.Uses.Total() != 4 {
		t.Fatalf("delete without moveTo: %v", err)
	}
	if !strings.Contains(iu.Error(), "1 detector, 1 icon fingerprint and 2 scan results") {
		t.Errorf("refusal: %q", iu.Error())
	}
	var ve *ValidationError
	for _, to := range []string{lab.Slug, "nope"} {
		if _, err := s.DeleteCategory(lab.Slug, to); !errors.As(err, &ve) {
			t.Errorf("moveTo %q: %v", to, err)
		}
	}
	moved, err := s.DeleteCategory(lab.Slug, rack.Slug)
	if err != nil || moved.Total() != 4 {
		t.Fatalf("delete into Rack: %+v %v", moved, err)
	}
	for _, tb := range []string{"user_detectors", "favicon_fingerprints", "scan_results"} {
		if countWhere(t, s, tb, lab.Slug) != 0 {
			t.Errorf("%s still in Lab", tb)
		}
	}
	if countWhere(t, s, "user_detectors", rack.Slug) != 1 || countWhere(t, s, "favicon_fingerprints", rack.Slug) != 1 || countWhere(t, s, "scan_results", rack.Slug) != 2 {
		t.Error("not everything moved to Rack")
	}
	if ok, _ := s.CategoryKnown(lab.Slug); ok {
		t.Error("Lab still there")
	}
	// Then Rack into Other (a built-in), and an empty one needs no moveTo.
	if _, err := s.DeleteCategory(rack.Slug, CategoryOther); err != nil || countWhere(t, s, "scan_results", CategoryOther) != 2 {
		t.Fatalf("delete into Other: %v", err)
	}
	empty, _ := s.CreateCategory("Empty", "mdi:flask")
	if _, err := s.DeleteCategory(empty.Slug, ""); err != nil {
		t.Errorf("delete an empty one: %v", err)
	}
	if _, err := s.DeleteCategory(empty.Slug, ""); !errors.Is(err, ErrCategoryNotFound) {
		t.Errorf("delete it again: %v", err)
	}
}

// One transaction: when moving the scan results fails, nothing moved and the
// category is still there.
func TestDeleteCategoryIsOneTransaction(t *testing.T) {
	s, db := newDetectorStore(t)
	lab, _ := s.CreateCategory("Lab", "mdi:flask")
	seedUses(t, s, lab.Slug)
	if _, err := db.Exec(`CREATE TRIGGER no_move BEFORE UPDATE OF category ON scan_results
		BEGIN SELECT RAISE(ABORT, 'refused for the test'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteCategory(lab.Slug, CategoryOther); err == nil || !strings.Contains(err.Error(), "refused for the test") {
		t.Fatalf("delete: %v, want the trigger's failure", err)
	}
	if countWhere(t, s, "user_detectors", lab.Slug) != 1 || countWhere(t, s, "favicon_fingerprints", lab.Slug) != 1 || countWhere(t, s, "scan_results", lab.Slug) != 2 {
		t.Error("a failed delete moved some uses")
	}
	if ok, _ := s.CategoryKnown(lab.Slug); !ok {
		t.Error("a failed delete removed the category")
	}
}

func TestResolveCategoryUnknownShowsAsOtherWithNote(t *testing.T) {
	s, _ := newDetectorStore(t)
	lab, _ := s.CreateCategory("Lab", "mdi:flask")
	list, _ := s.Categories()
	if c, note := ResolveCategory(lab.Slug, list); c.DisplayName != "Lab" || note != "" {
		t.Errorf("yours: %+v %q", c, note)
	}
	if c, note := ResolveCategory("", list); c.Slug != CategoryOther || note != "" {
		t.Errorf("empty: %+v %q", c, note)
	}
	c, note := ResolveCategory("old-lab", list)
	if c.Slug != CategoryOther || !strings.Contains(note, "Its category no longer exists, so it is in Other") || strings.Contains(note, "old-lab") {
		t.Errorf("unknown: %+v %q", c, note)
	}
}

// The frontend's test fixture (frontend/src/test/discoveryCategoryFixture.ts) mocks the server's
// list for page tests; it must match the built-ins row for row, or those tests use stale data.
func TestFrontendCategoryFixtureMatchesBuiltins(t *testing.T) {
	src, err := os.ReadFile("../../../frontend/src/test/discoveryCategoryFixture.ts")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`\['([a-z]+)', '([^']+)', '([^']+)'\]`)
	m := re.FindAllStringSubmatch(string(src), -1)
	want := BuiltinCategories()
	if len(m) != len(want) {
		t.Fatalf("fixture lists %d categories, categories.go %d", len(m), len(want))
	}
	for i, c := range want {
		if m[i][1] != c.Slug || m[i][2] != c.DisplayName || m[i][3] != c.Icon {
			t.Errorf("row %d: fixture %v, categories.go %+v", i, m[i][1:], c)
		}
	}
}
