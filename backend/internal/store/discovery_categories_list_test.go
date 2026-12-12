package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// Settings › Discovery › Detectors' Manage categories and every Discovery Category drop-down read this list (3.7b
// step b13): HOPS's built-ins in HOPS's order, then yours, each with its icon as an entry and what uses it.

func discoveryCategoryByRef(t *testing.T, a *DiscoveryCategoriesAnswer, ref string) ListedDiscoveryCategory {
	t.Helper()
	for _, c := range a.Categories {
		if c.Ref == ref {
			return c
		}
	}
	t.Fatalf("no category %q in %+v", ref, a.Categories)
	return ListedDiscoveryCategory{}
}

func TestTheDiscoveryCategoriesListEveryCategoryWithItsIconAndUses(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	lab, err := AddCategory(ctx, db, DiscoveryCategories, "Lab", "mdi:flask")
	if err != nil {
		t.Fatal(err)
	}
	rack, err := AddCategory(ctx, db, DiscoveryCategories, "Rack", "app:proxmox")
	if err != nil {
		t.Fatal(err)
	}
	bare, err := AddCategory(ctx, db, DiscoveryCategories, "Bare", "none")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AddCategory(ctx, db, DiscoveryCategories, "Plain", ""); err != nil {
		t.Fatal(err)
	}
	// Two detectors of yours in Lab, your copy of a built-in moved from Media to Lab, one of yours with none (Other).
	for _, name := range []string{"Lab one", "Lab two"} {
		d := fullDetector()
		d.Name, d.Category = name, lab.Ref
		if _, err := SaveDetector(ctx, db, d, 1); err != nil {
			t.Fatal(err)
		}
	}
	d := fullDetector()
	d.Name, d.Category = "Nowhere", ""
	if _, err := SaveDetector(ctx, db, d, 1); err != nil {
		t.Fatal(err)
	}
	var plex Detector
	for _, b := range discovery.BuiltInDefinitions() {
		if b.BuiltinKey == "core/plex" {
			plex = b
		}
	}
	if plex.Category != "media" {
		t.Fatalf("Plex is in %q, the test expects Media", plex.Category)
	}
	builtInsIn := func(cat string) int {
		n := 0
		for _, b := range discovery.BuiltInDefinitions() {
			if b.Category == cat {
				n++
			}
		}
		return n
	}
	plex.Category = lab.Ref
	if _, err := SaveChangedBuiltIn(ctx, db, "core/plex", plex, 1); err != nil {
		t.Fatal(err)
	}
	// A built-in only switched off (a thin row, review F1 (a)) is still counted in its own category, not Other.
	for _, b := range discovery.BuiltInDefinitions() {
		if b.Category == "ai" {
			if err := SwitchBuiltIn(ctx, db, b.BuiltinKey, false, 1); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	// The latest scan: 3 results in Lab, 1 in Rack, 2 with no category (Other).
	run := startNetwork(t, db)
	for i, cat := range []string{lab.Ref, lab.Ref, lab.Ref, rack.Ref, "", ""} {
		h := "192.168.1." + string(rune('1'+i))
		if _, err := AddResult(ctx, db, run, NewResult{Host: h, Port: 80, URL: "http://" + h + "/", Detector: "core/plex",
			Confidence: "high", Name: "x", Category: cat}); err != nil {
			t.Fatal(err)
		}
	}

	got, err := ReadDiscoveryCategories(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if got.UsesError != "" {
		t.Fatalf("uses not counted: %s (%s)", got.UsesError, got.UsesDetail)
	}
	builtIns := BuiltInCategories(DiscoveryCategories)
	if len(got.Categories) != len(builtIns)+4 {
		t.Fatalf("%d categories, want every built-in and 4 of yours", len(got.Categories))
	}
	for i, b := range builtIns { // HOPS's order first, then yours in the order you added them
		if c := got.Categories[i]; c.Ref != b.Key || c.Name != b.Name || !c.BuiltIn || c.Icon.Ref != b.Icon {
			t.Errorf("built-in %d: %+v, want %+v", i, c, b)
		}
	}
	for i, name := range []string{"Lab", "Rack", "Bare", "Plain"} {
		if c := got.Categories[len(builtIns)+i]; c.Name != name || c.BuiltIn || !strings.HasPrefix(c.Ref, "yours:") {
			t.Errorf("yours %d: %+v, want %q", i, c, name)
		}
	}
	for ref, want := range map[string]struct {
		icon, address string
		noIcon        bool
		uses          DiscoveryCategoryUses
	}{
		lab.Ref:  {"mdi:flask", "", false, DiscoveryCategoryUses{Detectors: 3, Results: 3}},
		rack.Ref: {"app:proxmox", "/api/icons/dashboard/proxmox.svg", false, DiscoveryCategoryUses{Results: 1}},
		bare.Ref: {"", "", true, DiscoveryCategoryUses{}},
		"media":  {"mdi:play-circle", "", false, DiscoveryCategoryUses{Detectors: builtInsIn("media") - 1}},
		"other":  {"mdi:application", "", false, DiscoveryCategoryUses{Detectors: builtInsIn("other") + 1, Results: 2}},
		"ai":     {"mdi:robot", "", false, DiscoveryCategoryUses{Detectors: builtInsIn("ai")}},
	} {
		c := discoveryCategoryByRef(t, got, ref)
		if c.Icon.Ref != want.icon || c.Icon.Address != want.address || c.NoIcon != want.noIcon || c.Uses == nil || *c.Uses != want.uses {
			t.Errorf("%s: icon %+v noIcon %v uses %+v, want %+v", ref, c.Icon, c.NoIcon, c.Uses, want)
		}
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"ref":"` + lab.Ref + `"`, `"builtIn":true`, `"uses":{"detectors":3,"results":3}`, `"noIcon":true`} {
		if !strings.Contains(string(raw), key) {
			t.Errorf("the wire form lacks %s: %s", key, raw)
		}
	}
	if strings.Contains(string(raw), "usesError") || strings.Contains(string(raw), "UsesDetail") {
		t.Errorf("counted uses send no error: %s", raw)
	}
}

// What uses each category couldn't be counted (a damaged detector): the list still comes (every drop-down needs it),
// every category's uses are unknown (absent, never 0) and the answer says so in plain words.
func TestDiscoveryCategoryUsesThatCantBeCountedAreUnknownNeverZero(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	if _, err := AddCategory(ctx, db, DiscoveryCategories, "Lab", ""); err != nil {
		t.Fatal(err)
	}
	// A port kept for a built-in's row that holds no definition: damage the detectors' read refuses, never skips.
	mustExec(t, db, `INSERT INTO detectors (builtin_key, created_at, updated_at) VALUES ('core/plex', 1, 1)`)
	mustExec(t, db, `INSERT INTO detector_ports (detector_id, port) SELECT id, 80 FROM detectors WHERE builtin_key = 'core/plex'`)
	got, err := ReadDiscoveryCategories(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Categories) != len(BuiltInCategories(DiscoveryCategories))+1 {
		t.Fatalf("%d categories: the list must still come", len(got.Categories))
	}
	for _, c := range got.Categories {
		if c.Uses != nil {
			t.Errorf("%s: uses %+v sent though they couldn't be counted", c.Ref, c.Uses)
		}
	}
	if got.UsesError != discoveryUsesUncounted || !strings.Contains(got.UsesDetail, "port of detector") {
		t.Errorf("UsesError %q, detail %q", got.UsesError, got.UsesDetail)
	}
	plainWords(t, got.UsesError)
	raw, _ := json.Marshal(got)
	if strings.Contains(string(raw), `"uses"`) || strings.Contains(string(raw), "port of detector") {
		t.Errorf("the wire form: %s", raw)
	}
}

// The list itself unreadable is a failure in plain words, never fewer categories (which would put every row of
// yours in Other).
func TestDiscoveryCategoriesThatCantBeReadFailWhole(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	mustExec(t, db, `ALTER TABLE discovery_categories RENAME TO dc_gone`)
	got, err := ReadDiscoveryCategories(ctx, db)
	var f *Failure
	if !errors.As(err, &f) || got != nil || !strings.Contains(f.Plain(), "couldn't read the Discovery categories") {
		t.Fatalf("an unreadable list: %v %v", got, err)
	}
	if strings.Contains(f.Plain(), "discovery_categories") || strings.Contains(f.Plain(), "dc_gone") {
		t.Errorf("the words name a table: %q", f.Plain())
	}
}
