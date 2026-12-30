package store

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// The Detectors page's list (3.7b step b11): one read of every detector, HOPS's built-ins merged with your
// changes, then yours. Ports the old list's cases (api TestOverrideStaleWhenBuiltinChanges,
// TestPatchStaleOverrideStaysFlagged, TestListBundledHasEmptyArraysNotNull, TestListDetectorsNothingToMatchFlag,
// TestDetectorListSaysWhichBuiltinsRecogniseAnyPort; discovery TestOverrideStale*, TestLegacyOverride*,
// TestUserDetectorNothingToMatch) onto the tables.

func listedDetector(t *testing.T, a *DetectorsAnswer, ref string) ListedDetector {
	t.Helper()
	for _, d := range a.Detectors {
		if d.Ref == ref {
			return d
		}
	}
	t.Fatalf("%s isn't in the list", ref)
	return ListedDetector{}
}

func TestTheDetectorsListMergesYourChangesIntoTheBuiltIns(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	keys := builtInDetectorKeys()
	builtIns := discovery.BuiltInDefinitions()
	if len(builtIns) == 0 || len(builtIns) > len(keys) {
		t.Fatalf("%d built-in definitions for %d built-in keys", len(builtIns), len(keys))
	}
	changed := builtIns[0].BuiltinKey
	mine := fullDetector()
	mine.Name = "Pi-hole mine"
	copyID, err := SaveChangedBuiltIn(ctx, db, changed, mine, 5)
	if err != nil {
		t.Fatalf("%v (%s)", err, detailOf(err))
	}
	b, a := fullDetector(), fullDetector()
	b.Name, a.Name = "beta app", "Alpha app"
	bID, err := SaveDetector(ctx, db, b, 6)
	if err != nil {
		t.Fatal(err)
	}
	aID, err := SaveDetector(ctx, db, a, 7)
	if err != nil {
		t.Fatal(err)
	}
	// A built-in a result points at (its thin row) is still HOPS's own: listed as the built-in.
	thin := builtIns[1].BuiltinKey
	mustExec(t, db, `INSERT INTO detectors (builtin_key, created_at, updated_at) VALUES (?, 1, 1)`, thin)

	got, err := ReadDetectorList(ctx, db)
	if err != nil {
		t.Fatalf("%v (%s)", err, detailOf(err))
	}
	// Every built-in once, in HOPS's order, then yours by name (as the old list: name, any case).
	if len(got.Detectors) != len(builtIns)+2 {
		t.Fatalf("%d detectors listed, want %d built-ins and 2 of yours", len(got.Detectors), len(builtIns))
	}
	for i, bi := range builtIns {
		if got.Detectors[i].Ref != bi.BuiltinKey || !got.Detectors[i].BuiltIn {
			t.Fatalf("row %d is %q, want the built-in %q", i, got.Detectors[i].Ref, bi.BuiltinKey)
		}
	}
	tail := got.Detectors[len(builtIns):]
	if tail[0].Ref != YoursDetectorRef(aID) || tail[1].Ref != YoursDetectorRef(bID) || tail[0].BuiltIn ||
		tail[0].ID != aID || tail[0].Name != "Alpha app" {
		t.Errorf("yours = %+v, %+v; want Alpha app then beta app", tail[0], tail[1])
	}

	// The changed one shows your copy, with HOPS's built-in as it is now beside it (Compare).
	c := listedDetector(t, got, changed)
	if !c.Changed || c.OutOfDate || c.Unknown || c.ID != copyID || c.Name != "Pi-hole mine" ||
		!reflect.DeepEqual(c.Ports, []int{443, 8080, 9000}) || !reflect.DeepEqual(c.Rules["cert-name"], []string{"myapp.example.lan"}) {
		t.Errorf("changed built-in = %+v", c)
	}
	if c.BuiltInNow == nil || c.BuiltInNow.Ref != changed || c.BuiltInNow.Name != builtIns[0].Name || c.BuiltInNow.Changed ||
		c.BuiltInNow.BuiltInNow != nil {
		t.Errorf("the built-in beside your copy = %+v, want HOPS's %q", c.BuiltInNow, builtIns[0].Name)
	}
	// An unchanged built-in is never out of date and carries nothing beside it.
	for _, ref := range []string{thin, builtIns[2].BuiltinKey} {
		u := listedDetector(t, got, ref)
		if u.Changed || u.OutOfDate || u.BuiltInNow != nil || u.ID != 0 || !u.Enabled {
			t.Errorf("unchanged built-in %s = %+v", ref, u)
		}
	}
	if u := listedDetector(t, got, thin); u.Name != builtIns[1].Name {
		t.Errorf("thin row listed as %q, want the built-in's own %q", u.Name, builtIns[1].Name)
	}
}

// The old OverrideStale cases on the list: a copy is out of date when its built-in changed since (a different
// fingerprint), or when its origin isn't known (no fingerprint); its own edits keep it so; Keep mine clears it.
func TestTheDetectorsListSaysWhichOfYourChangedBuiltInsAreOutOfDate(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	key := someBuiltInDetector(t)
	id, err := SaveChangedBuiltIn(ctx, db, key, fullDetector(), 1)
	if err != nil {
		t.Fatal(err)
	}
	flag := func(when string) bool {
		t.Helper()
		got, err := ReadDetectorList(ctx, db)
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		return listedDetector(t, got, key).OutOfDate
	}
	if flag("just changed") {
		t.Error("a copy of the built-in as it is now is out of date")
	}
	for _, stale := range []any{"deadbeefdeadbeef", nil} {
		mustExec(t, db, `UPDATE detectors SET based_on_fingerprint = ? WHERE id = ?`, stale, id)
		if !flag("stale") {
			t.Errorf("fingerprint %v: not out of date", stale)
		}
		d := fullDetector()
		d.Description = "edited"
		if _, err := SaveChangedBuiltIn(ctx, db, key, d, 2); err != nil {
			t.Fatal(err)
		}
		if !flag("edited") {
			t.Errorf("fingerprint %v: editing it made it up to date", stale)
		}
		if err := KeepChangedBuiltIn(ctx, db, key, 3); err != nil {
			t.Fatal(err)
		}
		if flag("kept") {
			t.Errorf("fingerprint %v: Keep mine didn't clear it", stale)
		}
	}
}

// A copy changed in 3.1.0 is out of date only when its built-in changed since in a part Compare shows; the same icon
// stored under today's form of its name ("sonarr", now "app:sonarr") is no change (Task 9.11, R32-5). Keep mine clears
// the mark.
func TestACopyMadeIn310IsOutOfDateOnlyWhenItsBuiltInChangedSince(t *testing.T) {
	ctx := context.Background()
	old, err := discovery.Hashes310()
	if err != nil {
		t.Fatal(err)
	}
	// A 3.1.0 database with a changed copy of every built-in it had, upgraded.
	var rows []string
	for key := range old {
		rows = append(rows, `INSERT INTO user_detectors (id, name, ports, body_contains, confidence) VALUES ('`+key+`', 'Mine', '[80]', '["made-up"]', 'high')`)
	}
	db := oldDB(t, "v3.1.0", append([]string{adminRow}, rows...)...)
	mustUpgradeOld(t, db, OldHOPS3)
	got, err := ReadDetectorList(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	marked := 0
	for _, d := range got.Detectors {
		if d.OutOfDate {
			marked++
		}
	}
	if len(old) != 93 || marked != 11 {
		t.Errorf("%d of %d copies are out of date, want 11 of 93", marked, len(old))
	}
	if s := listedDetector(t, got, "core/sonarr"); s.OutOfDate || s.BuiltInNow == nil || s.BuiltInNow.Icon != "app:sonarr" {
		t.Errorf("sonarr (only its icon's stored name changed) = %+v, want up to date, with the built-in beside it", s)
	}
	if !listedDetector(t, got, "core/pihole").OutOfDate {
		t.Error("pihole (what finds it changed) isn't out of date")
	}
	if err := KeepChangedBuiltIn(ctx, db, "core/pihole", 2); err != nil {
		t.Fatal(err)
	}
	got, _ = ReadDetectorList(ctx, db)
	if listedDetector(t, got, "core/pihole").OutOfDate {
		t.Error("still out of date after Keep mine")
	}
}

// A changed built-in this HOPS doesn't have (stored by a later release) is listed, marked, never dropped.
func TestTheDetectorsListShowsAChangedBuiltInThisHOPSDoesntHave(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	mustExec(t, db, `INSERT INTO detectors (builtin_key, name, confidence, changed, based_on_fingerprint, created_at, updated_at)
VALUES ('core/from-the-future', 'Future', 'high', 1, '0123456789abcdef', 1, 1)`)
	got, err := ReadDetectorList(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	f := listedDetector(t, got, "core/from-the-future")
	if !f.BuiltIn || !f.Changed || !f.Unknown || !f.OutOfDate || f.BuiltInNow != nil || f.AnyPort || f.Name != "Future" {
		t.Errorf("unknown built-in = %+v", f)
	}
	if last := got.Detectors[len(got.Detectors)-1]; last.Ref != "core/from-the-future" {
		t.Errorf("last row %q, want the unknown built-in after HOPS's own", last.Ref)
	}
}

// Lists are [] never null (the old TestListBundledHasEmptyArraysNotNull): every rule kind is sent.
func TestTheDetectorsListSendsEmptyListsNotNull(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	d := Detector{Name: "Bare", Confidence: "low", Enabled: true}
	if _, err := SaveDetector(ctx, db, d, 1); err != nil {
		t.Fatal(err)
	}
	got, err := ReadDetectorList(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "null") {
		t.Errorf("the list sends null: %.400s", raw)
	}
	for _, row := range got.Detectors {
		if row.Ports == nil || len(row.Rules) != len(DetectorRuleKinds) {
			t.Fatalf("%s: ports %v, %d rule kinds; want [] and every kind", row.Ref, row.Ports, len(row.Rules))
		}
	}
	var wire struct {
		Detectors []map[string]json.RawMessage `json:"detectors"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"icons":[]`) {
		t.Errorf("no detector points at an icon of yours, but icons isn't []: %.200s", raw)
	}
	for _, k := range []string{"ref", "builtIn", "changed", "outOfDate", "unknown", "name", "icon", "category", "ports",
		"rules", "confidence", "enabled", "nothingToMatch", "anyPort"} {
		if _, ok := wire.Detectors[0][k]; !ok {
			t.Errorf("the wire has no %q", k)
		}
	}
}

// A stored detector with no rule left to match a site by (paths alone don't match: a 3.x detector whose only
// rule was its site icons) is flagged; one with a rule is not; no built-in is.
func TestTheDetectorsListFlagsADetectorWithNothingToMatch(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	empty := Detector{Name: "Hashed", Confidence: "medium", Enabled: true, Ports: []int{80},
		Rules: map[string][]string{"path": {"/web"}}}
	emptyID, err := SaveDetector(ctx, db, empty, 1)
	if err != nil {
		t.Fatal(err)
	}
	titled := Detector{Name: "Titled", Confidence: "medium", Enabled: true, Ports: []int{8123},
		Rules: map[string][]string{"title-contains": {"Titled app"}}}
	titledID, err := SaveDetector(ctx, db, titled, 2)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadDetectorList(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if !listedDetector(t, got, YoursDetectorRef(emptyID)).NothingToMatch {
		t.Error("a detector with only a path isn't flagged")
	}
	if listedDetector(t, got, YoursDetectorRef(titledID)).NothingToMatch {
		t.Error("a detector with a title rule is flagged")
	}
	for _, d := range got.Detectors {
		if d.BuiltIn && d.NothingToMatch {
			t.Errorf("built-in %s flagged as having nothing to match", d.Ref)
		}
	}
}

// Task 112 on the list: exactly PiGallery2, HOPS and OPNsense recognise their app on any port, and a changed copy
// keeps it (its any-port rule isn't the admin's to edit).
func TestTheDetectorsListSaysWhichBuiltInsRecogniseAnyPort(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	if _, err := SaveChangedBuiltIn(ctx, db, "core/opnsense", fullDetector(), 1); err != nil {
		t.Fatal(err)
	}
	got, err := ReadDetectorList(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	anyPort := map[string]bool{}
	for _, d := range got.Detectors {
		if d.AnyPort {
			anyPort[d.Ref] = true
		}
	}
	if !reflect.DeepEqual(anyPort, map[string]bool{"core/pigallery2": true, "core/hops": true, "core/opnsense": true}) {
		t.Errorf("any-port detectors = %v", anyPort)
	}
	p := listedDetector(t, got, "core/pigallery2")
	if p.Name != "PiGallery2" || p.Icon != "app:pigallery2" || p.Category != "photos" || !reflect.DeepEqual(p.Ports, []int{80, 3000}) {
		t.Errorf("PiGallery2 = %+v", p)
	}
	if o := listedDetector(t, got, "core/opnsense"); !o.Changed || !o.AnyPort {
		t.Errorf("changed OPNsense = %+v, want changed and still any port", o)
	}
}

// A detector whose category this HOPS doesn't have (a built-in category kept by a later release) shows in Other
// with the note; every built-in's own category is one HOPS has, so none of them carries it.
func TestTheDetectorsListNotesACategoryThisHOPSDoesntHave(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	mustExec(t, db, `INSERT INTO discovery_categories (id, builtin_key) VALUES (40, 'from-the-future')`)
	mustExec(t, db, `INSERT INTO detectors (id, name, confidence, changed, category_id, created_at, updated_at)
VALUES (9, 'Mine', 'high', 1, 40, 1, 1)`)
	got, err := ReadDetectorList(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	m := listedDetector(t, got, YoursDetectorRef(9))
	if m.Category != "from-the-future" || m.CategoryNote != discovery.CategoryNote("from-the-future") {
		t.Errorf("category %q, note %q; want the stored one kept with the note", m.Category, m.CategoryNote)
	}
	for _, d := range got.Detectors {
		if d.BuiltIn && d.CategoryNote != "" {
			t.Errorf("built-in %s's category %q isn't one HOPS has", d.Ref, d.Category)
		}
	}
}

// A switched-off changed built-in is listed switched off (and a scan runs neither it nor HOPS's own definition).
func TestTheDetectorsListShowsASwitchedOffCopy(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	key := someBuiltInDetector(t)
	id, err := SaveChangedBuiltIn(ctx, db, key, fullDetector(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := SetDetectorEnabled(ctx, db, id, false, 2); err != nil {
		t.Fatal(err)
	}
	got, err := ReadDetectorList(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if c := listedDetector(t, got, key); c.Enabled || c.BuiltInNow == nil || !c.BuiltInNow.Enabled {
		t.Errorf("switched-off copy = %+v", c)
	}
}

// No silent failures: a list that can't be read is an error naming the detectors, never the built-ins alone (which
// would read as "no detectors of yours"); none of yours is an answer, not an error.
func TestADetectorsListThatCantBeReadFailsWhole(t *testing.T) {
	ctx := context.Background()
	for _, table := range []string{"detectors", "detector_ports", "detector_rules"} {
		t.Run(table, func(t *testing.T) {
			db := created(t)
			if _, err := SaveDetector(ctx, db, fullDetector(), 1); err != nil {
				t.Fatal(err)
			}
			mustExec(t, db, `ALTER TABLE `+table+` RENAME TO gone_`+table)
			got, err := ReadDetectorList(ctx, db)
			if err == nil || got != nil {
				t.Fatalf("got %+v, %v; want a failure and no list", got, err)
			}
			var f *Failure
			if !errors.As(err, &f) || !strings.Contains(f.What, "couldn't read the detectors") || strings.Contains(f.What, "_") ||
				strings.Contains(f.What, "no such") {
				t.Errorf("failure %v; want the detectors' read words, no table name", err)
			}
		})
	}
	db := created(t)
	got, err := ReadDetectorList(ctx, db)
	if err != nil || got == nil {
		t.Fatalf("none of yours: %v", err)
	}
	for _, d := range got.Detectors {
		if !d.BuiltIn {
			t.Errorf("a detector of yours from nowhere: %+v", d)
		}
	}
}

// 3.7b b12: the list carries the entry of each icon a detector points at, so the page draws one of yours from its
// address (as a dashboard's icons are drawn); a set icon needs none, but its row's entry is sent too.
func TestTheDetectorsListCarriesTheEntriesOfTheirIcons(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	p := newPictures(t)
	icon, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("lab"), Name: "Lab pic"})
	if err != nil {
		t.Fatal(err)
	}
	mine := fullDetector()
	mine.Icon = icon.Ref
	if _, err := SaveDetector(ctx, db, mine, 1); err != nil {
		t.Fatal(err)
	}
	other := fullDetector()
	other.Name, other.Icon = "Other", "mdi:flask"
	if _, err := SaveDetector(ctx, db, other, 1); err != nil {
		t.Fatal(err)
	}
	got, err := ReadDetectorList(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	byRef := map[string]PictureEntry{}
	for _, e := range got.Icons {
		byRef[e.Ref] = e
	}
	if e := byRef[icon.Ref]; len(got.Icons) != 2 || e.Name != "Lab pic" || !strings.HasPrefix(e.Address, "/pictures/") {
		t.Fatalf("icons = %+v", got.Icons)
	}
	if e, ok := byRef["mdi:flask"]; !ok || e.Address != "" {
		t.Errorf("the set icon's entry: %+v %v", e, ok)
	}
}

// 3.7b b26: a detector's built-in app icon carries the address HOPS serves it at, as the dashboards' read gives it
// (FillBuiltInAddresses); without it the Detectors page called it missing.
func TestTheDetectorsListGivesABuiltInAppIconItsAddress(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	d := fullDetector()
	d.Icon = "app:hops"
	if _, err := SaveDetector(ctx, db, d, 6); err != nil {
		t.Fatalf("%v (%s)", err, detailOf(err))
	}
	want, ok, err := BuiltInIcon("app:hops")
	if err != nil || !ok || want.Address == "" {
		t.Fatalf("HOPS has no built-in app:hops to test with (%+v, %v)", want, err)
	}
	got, err := ReadDetectorList(ctx, db)
	if err != nil {
		t.Fatalf("%v (%s)", err, detailOf(err))
	}
	for _, e := range got.Icons {
		if e.Ref == "app:hops" {
			if e.Address != want.Address {
				t.Errorf("app icon's entry = %+v, want address %q", e, want.Address)
			}
			return
		}
	}
	t.Fatalf("app:hops has no entry: %+v", got.Icons)
}
