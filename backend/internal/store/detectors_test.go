package store

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Detectors as rows (design §2.11; plan phase 1.7; decision 9).

func someBuiltInDetector(t *testing.T) string {
	t.Helper()
	keys := builtInDetectorKeys()
	if len(keys) == 0 {
		t.Fatal("HOPS has no built-in detectors to test with")
	}
	return keys[0]
}

func fullDetector() Detector {
	return Detector{
		Name: "My app", Description: "A made-up app", Icon: "mdi:home", Category: "media", URLPath: "/web",
		Confidence: "high", Enabled: true, Ports: []int{8080, 443, 9000},
		Rules: map[string][]string{
			"path": {"/api/status", "/health"}, "body-contains": {"My app", "made-up"}, "title-contains": {"My app"},
			"header-key": {"x-my-app"}, "body-pattern": {"my\\s+app"}, "title-pattern": {"^My"},
			"header-pattern": {"server: myapp/.*"}, "cert-name": {"myapp.example.lan"}, "cert-pattern": {"^myapp\\."},
		},
	}
}

func TestADetectorOfYoursRoundTripsAsRows(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	want := fullDetector()
	id, err := SaveDetector(ctx, db, want, 10)
	if err != nil {
		t.Fatalf("%v (%s)", err, detailOf(err))
	}
	// Lists are rows, never JSON: one row per port and per rule.
	if n := count(t, db, `SELECT count(*) FROM detector_ports WHERE detector_id = ?`, id); n != 3 {
		t.Errorf("%d port rows, want 3", n)
	}
	if n := count(t, db, `SELECT count(*) FROM detector_rules WHERE detector_id = ?`, id); n != 11 {
		t.Errorf("%d rule rows, want 11", n)
	}
	got, err := ReadDetectors(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("%d detectors read, want 1", len(got))
	}
	g := got[0]
	want.ID, want.CreatedAt, want.UpdatedAt, want.Changed = id, 10, 10, true
	want.Ports = []int{443, 8080, 9000} // a set: read back in number order
	if !reflect.DeepEqual(g, want) {
		t.Errorf("read back:\n got %+v\nwant %+v", g, want)
	}
	// A save that changes the lists replaces them, in their new order.
	want.Ports = []int{80}
	want.Rules = map[string][]string{"title-contains": {"Second", "First"}}
	want.Icon, want.Category = "none", ""
	if _, err := SaveDetector(ctx, db, want, 20); err != nil {
		t.Fatal(err)
	}
	got, err = ReadDetectors(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	want.UpdatedAt = 20
	if !reflect.DeepEqual(got[0], want) {
		t.Errorf("after a second save:\n got %+v\nwant %+v", got[0], want)
	}
	// The built-in icon's and category's thin rows went with their last use (decision 2).
	if n := count(t, db, `SELECT count(*) FROM icons`); n != 0 {
		t.Errorf("%d icon rows left, want 0", n)
	}
	if n := count(t, db, `SELECT count(*) FROM discovery_categories`); n != 0 {
		t.Errorf("%d category rows left, want 0", n)
	}
}

func TestADetectorThatBreaksARuleWritesNothing(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	for name, change := range map[string]func(d *Detector){
		"no name":           func(d *Detector) { d.Name = "  " },
		"a port of 0":       func(d *Detector) { d.Ports = []int{80, 0} },
		"a port twice":      func(d *Detector) { d.Ports = []int{80, 80} },
		"an unknown rule":   func(d *Detector) { d.Rules = map[string][]string{"favicon-hash": {"abc"}} },
		"an empty rule":     func(d *Detector) { d.Rules = map[string][]string{"path": {"/a", ""}} },
		"a confidence":      func(d *Detector) { d.Confidence = "certain" },
		"an icon not there": func(d *Detector) { d.Icon = "yours:99" },
		"a category gone":   func(d *Detector) { d.Category = "yours:99" },
	} {
		d := fullDetector()
		change(&d)
		_, err := SaveDetector(ctx, db, d, 1)
		var r *Refused
		if !errors.As(err, &r) {
			t.Errorf("%s: got %v, want a refusal", name, err)
			continue
		}
		plainWords(t, r.Plain())
		for _, table := range []string{"detectors", "detector_ports", "detector_rules", "icons", "discovery_categories"} {
			if n := count(t, db, `SELECT count(*) FROM `+table); n != 0 {
				t.Errorf("%s: %d rows written to %s", name, n, table)
			}
		}
	}
}

// Decision 9: a built-in you changed is stored whole, with the built-in it came from and that built-in's
// fingerprint, so "out of date" shows when a release changes the built-in.
func TestAChangedBuiltInIsStoredWholeAndMarked(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	key := someBuiltInDetector(t)
	d := fullDetector()
	id, err := SaveChangedBuiltIn(ctx, db, key, d, 5)
	if err != nil {
		t.Fatalf("%v (%s)", err, detailOf(err))
	}
	fp, ok := builtInDetectorFingerprint(key)
	if !ok || len(fp) != 16 {
		t.Fatalf("built-in %s has fingerprint %q", key, fp)
	}
	got, err := ReadDetectors(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	g := got[0]
	if g.ID != id || g.BuiltinKey != key || !g.Changed || g.BasedOn != fp || g.OutOfDate || g.Unknown {
		t.Fatalf("read %+v; want built-in %s, changed, based on %s, not out of date", g, key, fp)
	}
	if g.Name != d.Name || !reflect.DeepEqual(g.Ports, []int{443, 8080, 9000}) || !reflect.DeepEqual(g.Rules, d.Rules) {
		t.Errorf("not stored whole: %+v", g)
	}
	// A later release changes the built-in: its fingerprint no longer matches.
	mustExec(t, db, `UPDATE detectors SET based_on_fingerprint = '00000000000000ff' WHERE id = ?`, id)
	got, err = ReadDetectors(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if !got[0].OutOfDate {
		t.Error("a changed built-in whose built-in has changed since isn't out of date")
	}
	// Editing it isn't a review of the changed built-in: it stays out of date, as today
	// (api/discovery_detector_handlers.go, review 1 finding 3).
	d.Description = "edited"
	if _, err := SaveChangedBuiltIn(ctx, db, key, d, 6); err != nil {
		t.Fatal(err)
	}
	got, _ = ReadDetectors(ctx, db)
	if !got[0].OutOfDate || got[0].BasedOn != "00000000000000ff" || got[0].ID != id || got[0].Description != "edited" {
		t.Errorf("edited: %+v", got[0])
	}
	// Keep mine takes the built-in's fingerprint of now.
	if err := KeepChangedBuiltIn(ctx, db, key, 7); err != nil {
		t.Fatal(err)
	}
	got, _ = ReadDetectors(ctx, db)
	if got[0].OutOfDate || got[0].BasedOn != fp || got[0].UpdatedAt != 7 {
		t.Errorf("kept: %+v", got[0])
	}
	if other := builtInDetectorKeys()[1]; other != key {
		if err := KeepChangedBuiltIn(ctx, db, other, 8); !errors.Is(err, ErrNoDetector) {
			t.Errorf("keep of a built-in not changed: %v", err)
		}
	}
	var r *Refused
	if err := KeepChangedBuiltIn(ctx, db, "core/no-such-app", 8); !errors.As(err, &r) {
		t.Errorf("keep of a built-in HOPS doesn't have: %v", err)
	}
}

func TestResetAllGoesBackToEveryBuiltIn(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	keys := builtInDetectorKeys()
	if len(keys) < 2 {
		t.Fatal("too few built-ins to test with")
	}
	for _, k := range keys[:2] {
		if _, err := SaveChangedBuiltIn(ctx, db, k, fullDetector(), 1); err != nil {
			t.Fatal(err)
		}
	}
	mine, err := SaveDetector(ctx, db, fullDetector(), 1)
	if err != nil {
		t.Fatal(err)
	}
	n, err := ResetAllBuiltIns(ctx, db)
	if err != nil || n != 2 {
		t.Fatalf("reset all: %d, %v", n, err)
	}
	got, err := ReadDetectors(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != mine {
		t.Errorf("after reset all: %+v; want only yours", got)
	}
}

// Review 1, finding 10: a list row of a detector that isn't read is damage, said, never skipped quietly.
func TestADetectorsListWithNoDetectorIsDamage(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	mustExec(t, db, `INSERT INTO detectors (id, builtin_key, created_at, updated_at) VALUES (5, 'core/x', 1, 1);
INSERT INTO detector_ports (detector_id, port) VALUES (5, 80);`)
	if _, err := ReadDetectors(ctx, db); err == nil {
		t.Error("ports of a thin row were read without a word")
	}
}

func TestABuiltInHOPSDoesntHaveIsRefusedAndAStoredOneIsShown(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	_, err := SaveChangedBuiltIn(ctx, db, "core/no-such-app", fullDetector(), 1)
	var r *Refused
	if !errors.As(err, &r) {
		t.Fatalf("got %v, want a refusal", err)
	}
	// One stored by another HOPS (a later release): read, marked unknown, never dropped.
	mustExec(t, db, `INSERT INTO detectors (builtin_key, name, confidence, changed, based_on_fingerprint, created_at, updated_at)
VALUES ('core/from-the-future', 'Future', 'high', 1, '0123456789abcdef', 1, 1)`)
	got, err := ReadDetectors(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !got[0].Unknown || !got[0].OutOfDate {
		t.Fatalf("read %+v; want the unknown built-in, marked unknown and out of date", got)
	}
}

// NC3 (controller, 2026-11-29): a changed built-in whose origin isn't known (NULL: an old copy with no record of the
// built-in it was changed from) reads out of date, and saving it again keeps it so; Keep mine stamps it.
func TestAChangedBuiltInOfUnknownOriginStaysOutOfDate(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	key := someBuiltInDetector(t)
	mustExec(t, db, `INSERT INTO detectors (builtin_key, name, confidence, changed, based_on_fingerprint, created_at, updated_at)
VALUES (?, 'Mine', 'high', 1, NULL, 1, 1)`, key)
	outOfDate := func() bool {
		got, err := ReadDetectors(ctx, db)
		if err != nil || len(got) != 1 {
			t.Fatalf("%+v %v", got, err)
		}
		return got[0].OutOfDate
	}
	if !outOfDate() {
		t.Fatal("origin not known reads up to date")
	}
	if _, err := SaveChangedBuiltIn(ctx, db, key, fullDetector(), 2); err != nil {
		t.Fatal(err)
	}
	if !outOfDate() {
		t.Fatal("saving it again made it up to date")
	}
	if err := KeepChangedBuiltIn(ctx, db, key, 3); err != nil {
		t.Fatal(err)
	}
	if outOfDate() {
		t.Fatal("Keep mine didn't stamp it")
	}
}

func TestResetGoesBackToTheBuiltIn(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	key := someBuiltInDetector(t)
	if _, err := SaveChangedBuiltIn(ctx, db, key, fullDetector(), 1); err != nil {
		t.Fatal(err)
	}
	if err := ResetBuiltIn(ctx, db, key); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"detectors", "detector_ports", "detector_rules", "icons", "discovery_categories"} {
		if n := count(t, db, `SELECT count(*) FROM `+table); n != 0 {
			t.Errorf("unused after reset: %d rows in %s", n, table)
		}
	}
	// Used by a result: it stays, as a thin row the result still points at.
	if _, err := SaveChangedBuiltIn(ctx, db, key, fullDetector(), 1); err != nil {
		t.Fatal(err)
	}
	run := startNetwork(t, db)
	if _, err := AddResult(ctx, db, run, NewResult{Host: "192.168.1.5", Port: 80, URL: "http://192.168.1.5/", Detector: key,
		Confidence: "high", Name: "App"}); err != nil {
		t.Fatal(err)
	}
	if err := ResetBuiltIn(ctx, db, key); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, `SELECT count(*) FROM detectors WHERE builtin_key = ? AND changed = 0 AND name IS NULL`, key); n != 1 {
		t.Errorf("want the thin row the result uses, got %d", n)
	}
	if n := count(t, db, `SELECT count(*) FROM detector_rules`); n != 0 {
		t.Errorf("%d rules left after reset", n)
	}
	if err := ResetBuiltIn(ctx, db, "core/not-changed"); !errors.Is(err, ErrNoDetector) {
		t.Errorf("reset of one not changed: %v", err)
	}
}

func TestDeletingADetectorOfYoursAsksAboutItsResults(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	id, err := SaveDetector(ctx, db, fullDetector(), 1)
	if err != nil {
		t.Fatal(err)
	}
	run := startNetwork(t, db)
	if _, err := AddResult(ctx, db, run, NewResult{Host: "192.168.1.5", Port: 80, URL: "http://192.168.1.5/", Detector: YoursDetectorRef(id),
		Confidence: "high", Name: "App"}); err != nil {
		t.Fatal(err)
	}
	_, err = DeleteDetector(ctx, db, id, false)
	var r *Refused
	if !errors.As(err, &r) || !strings.Contains(r.Plain(), "1 result") {
		t.Fatalf("got %v, want a refusal naming its 1 result", err)
	}
	plainWords(t, r.Plain())
	n, err := DeleteDetector(ctx, db, id, true)
	if err != nil || n != 1 {
		t.Fatalf("delete with its results: %d, %v", n, err)
	}
	for _, table := range []string{"detectors", "detector_ports", "detector_rules", "scan_results"} {
		if c := count(t, db, `SELECT count(*) FROM `+table); c != 0 {
			t.Errorf("%d rows left in %s", c, table)
		}
	}
	if _, err := DeleteDetector(ctx, db, id, true); !errors.Is(err, ErrNoDetector) {
		t.Errorf("deleting it twice: %v", err)
	}
}

func TestOnlyADefinitionCanBeSwitchedOff(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	id, err := SaveDetector(ctx, db, fullDetector(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := SetDetectorEnabled(ctx, db, id, false, 2); err != nil {
		t.Fatal(err)
	}
	got, _ := ReadDetectors(ctx, db)
	if got[0].Enabled {
		t.Error("still on")
	}
	// A built-in you never changed is switched by its key (SwitchBuiltIn), never by its row's number: its thin row
	// has no changes of yours, so the number names nothing that can be switched.
	mustExec(t, db, `INSERT INTO detectors (builtin_key, created_at, updated_at) VALUES ('core/x', 1, 1)`)
	var thin int64
	if err := db.QueryRow(`SELECT id FROM detectors WHERE builtin_key = 'core/x'`).Scan(&thin); err != nil {
		t.Fatal(err)
	}
	if err := SetDetectorEnabled(ctx, db, thin, false, 2); !errors.Is(err, ErrNoDetector) {
		t.Errorf("a thin row switched off by its number: %v", err)
	}
}

// Owner 2026-12-12, "off really means off", and the review's F1 (a): a built-in is switched off from the list as one
// of yours is. One you haven't changed is Off as a thin row (its key, Off, no copy of HOPS's definition), so it is
// never "Customised", isn't counted by Reset all, and still follows HOPS's own definition; Turn on leaves it exactly
// as a built-in nobody touched. One you changed keeps your copy and is switched as it is. Reset to built-in puts
// HOPS's own definition back, switched on.
func TestABuiltInIsSwitchedOffAndOn(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	keys := builtInDetectorKeys()
	builtIn := map[string]Detector{}
	for _, d := range discovery.BuiltInDefinitions() {
		builtIn[d.BuiltinKey] = d
	}
	for _, key := range keys {
		if err := SwitchBuiltIn(ctx, db, key, false, 2); err != nil {
			t.Fatalf("%s off: %v", key, err)
		}
	}
	if n := count(t, db, `SELECT count(*) FROM detectors WHERE changed = 0 AND enabled = 0 AND name IS NULL AND
  confidence IS NULL AND based_on_fingerprint IS NULL`); n != len(keys) {
		t.Fatalf("%d thin Off rows for %d built-ins switched off", n, len(keys))
	}
	if n := count(t, db, `SELECT count(*) FROM detector_rules`) + count(t, db, `SELECT count(*) FROM detector_ports`); n != 0 {
		t.Errorf("%d rules and ports copied for built-ins only switched off", n)
	}
	got, err := ReadDetectors(ctx, db)
	if err != nil || len(got) != len(keys) {
		t.Fatalf("%d read for %d built-ins switched off, %v", len(got), len(keys), err)
	}
	for _, d := range got {
		if d.Enabled || d.Changed || d.OutOfDate || d.Unknown || d.BuiltinKey == "" {
			t.Fatalf("%s switched off reads %+v", d.BuiltinKey, d)
		}
	}
	list, err := ReadDetectorList(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range list.Detectors {
		b := builtIn[l.Ref]
		if !l.BuiltIn || l.Enabled || l.Changed || l.OutOfDate || l.BuiltInNow != nil || l.Name != b.Name ||
			fmt.Sprint(l.Ports) != fmt.Sprint(append([]int{}, b.Ports...)) || l.Confidence != b.Confidence ||
			fmt.Sprint(l.Rules[scanfacts.RuleBodyContains]) != fmt.Sprint(append([]string{}, b.Rules[scanfacts.RuleBodyContains]...)) {
			t.Fatalf("%s listed while Off as %+v; HOPS's own is %+v", l.Ref, l, b)
		}
	}
	// Nothing to reset: switching off isn't a change of yours.
	if n, err := ResetAllBuiltIns(ctx, db); err != nil || n != 0 {
		t.Fatalf("reset all with every built-in only switched off: %d, %v", n, err)
	}
	if n := count(t, db, `SELECT count(*) FROM detectors WHERE enabled = 0`); n != len(keys) {
		t.Errorf("reset all switched %d built-ins back on", len(keys)-n)
	}
	key := keys[0]
	if err := ResetBuiltIn(ctx, db, key); !errors.Is(err, ErrNoDetector) {
		t.Errorf("reset of a built-in only switched off: %v", err)
	}
	// On again: exactly as a built-in nobody touched (no row at all, since no result points at it).
	if err := SwitchBuiltIn(ctx, db, key, true, 3); err != nil {
		t.Fatal(err)
	}
	if c := count(t, db, `SELECT count(*) FROM detectors WHERE builtin_key = ?`, key); c != 0 {
		t.Errorf("switched on again leaves %d rows", c)
	}
	// On already (no row): nothing to do, nothing written; off twice: still one thin row.
	if err := SwitchBuiltIn(ctx, db, key, true, 4); err != nil {
		t.Fatal(err)
	}
	if c := count(t, db, `SELECT count(*) FROM detectors WHERE builtin_key = ?`, key); c != 0 {
		t.Errorf("switching on a built-in that is on wrote %d rows", c)
	}
	for range 2 {
		if err := SwitchBuiltIn(ctx, db, key, false, 4); err != nil {
			t.Fatal(err)
		}
	}
	if c := count(t, db, `SELECT count(*) FROM detectors WHERE builtin_key = ? AND changed = 0 AND enabled = 0`, key); c != 1 {
		t.Errorf("off twice: %d thin Off rows", c)
	}
	// A built-in a result points at keeps its thin row: Off, the results going doesn't switch it on; on, it is the
	// thin row of a built-in nobody touched.
	used := keys[1]
	run := startNetwork(t, db)
	if _, err := AddResult(ctx, db, run, NewResult{Host: "192.168.1.5", Port: 80, URL: "http://192.168.1.5/", Detector: used,
		Confidence: "high", Name: "App"}); err != nil {
		t.Fatal(err)
	}
	if err := SwitchBuiltIn(ctx, db, used, true, 5); err != nil {
		t.Fatal(err)
	}
	if c := count(t, db, `SELECT count(*) FROM detectors WHERE builtin_key = ? AND changed = 0 AND enabled = 1`, used); c != 1 {
		t.Errorf("a used built-in switched on: %d untouched thin rows, want 1", c)
	}
	if err := SwitchBuiltIn(ctx, db, used, false, 6); err != nil {
		t.Fatal(err)
	}
	if err := ClearScan(ctx, db); err != nil {
		t.Fatal(err)
	}
	if c := count(t, db, `SELECT count(*) FROM detectors WHERE builtin_key = ? AND enabled = 0`, used); c != 1 {
		t.Errorf("clearing the scan dropped a built-in switched off (%d rows)", c)
	}
	// Your copy of a thin Off built-in: Edit… saves it as it is (Off here), and it is now yours, Customised.
	d := builtIn[used]
	d.Name, d.Enabled = "My "+d.Name, false // Edit… sends the row's On tick, unticked while it is Off
	if _, err := SaveChangedBuiltIn(ctx, db, used, d, 7); err != nil {
		t.Fatal(err)
	}
	if c := count(t, db, `SELECT count(*) FROM detectors WHERE builtin_key = ? AND changed = 1 AND enabled = 0`, used); c != 1 {
		t.Errorf("an Off built-in saved from Edit…: %d copies Off, want 1", c)
	}
	// A changed copy keeps its copy: switched on and off as it is; Reset puts HOPS's own back, still Off (the thin
	// Off row: controller, re-check 2026-12-12).
	if err := SwitchBuiltIn(ctx, db, used, true, 8); err != nil {
		t.Fatal(err)
	}
	if c := count(t, db, `SELECT count(*) FROM detectors WHERE builtin_key = ? AND changed = 1 AND enabled = 1 AND name = ?`,
		used, d.Name); c != 1 {
		t.Errorf("a changed built-in switched on lost its copy (%d)", c)
	}
	if err := SwitchBuiltIn(ctx, db, used, false, 9); err != nil {
		t.Fatal(err)
	}
	if err := ResetBuiltIn(ctx, db, used); err != nil {
		t.Fatal(err)
	}
	if c := count(t, db, `SELECT count(*) FROM detectors WHERE builtin_key = ? AND changed = 0 AND enabled = 0 AND name IS NULL`,
		used); c != 1 || count(t, db, `SELECT count(*) FROM detectors WHERE builtin_key = ?`, used) != 1 {
		t.Errorf("reset of a changed built-in that is Off: %d thin Off rows, want it alone", c)
	}
	var r *Refused
	if err := SwitchBuiltIn(ctx, db, "core/not-a-built-in", false, 10); !errors.As(err, &r) ||
		!strings.Contains(r.Plain(), "HOPS has no built-in detector of that name any more") {
		t.Errorf("a built-in HOPS doesn't have: %v", err)
	}
	if c := count(t, db, `SELECT count(*) FROM detectors WHERE builtin_key = 'core/not-a-built-in'`); c != 0 {
		t.Errorf("a built-in HOPS doesn't have was written (%d rows)", c)
	}
}

// 3.7b b12: one with nothing to match a site by (a path alone matches nothing) is never switched on; off is fine.
func TestADetectorWithNothingToMatchIsNeverSwitchedOn(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	id, err := SaveDetector(ctx, db, Detector{Name: "Hashed", Confidence: "medium", Ports: []int{80},
		Rules: map[string][]string{"path": {"/web"}}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	var r *Refused
	if err := SetDetectorEnabled(ctx, db, id, true, 2); !errors.As(err, &r) ||
		!strings.Contains(r.Plain(), "it has nothing to match a site by, so it can't be turned on. Click Edit… on its row, add something to match, tick On and save") {
		t.Fatalf("switched on with nothing to match: %v", err)
	}
	if err := SetDetectorEnabled(ctx, db, id, false, 2); err != nil {
		t.Fatalf("off: %v", err)
	}
	full, err := SaveDetector(ctx, db, fullDetector(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := SetDetectorEnabled(ctx, db, full, true, 2); err != nil {
		t.Fatalf("on with a rule: %v", err)
	}
}

func TestTheDetectorsOfYoursHaveALimit(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	for i := 0; i < discovery.MaxUserDetectors; i++ {
		mustExec(t, db, `INSERT INTO detectors (name, confidence, changed, created_at, updated_at) VALUES ('d', 'high', 1, 1, 1)`)
	}
	_, err := SaveDetector(ctx, db, fullDetector(), 1)
	var r *Refused
	if !errors.As(err, &r) || !strings.Contains(r.Plain(), "200") {
		t.Fatalf("got %v, want a refusal naming the limit", err)
	}
}

// asTheDialogSendsIt is the built-in b as Edit… sends it back when nothing is changed but On: each line trimmed,
// blank ones left out, header names in small letters (DetectorEditModal's rulesNow), then read as the server reads
// a save (DetectorSave.Definition, discovery.CheckDefinition).
func asTheDialogSendsIt(t *testing.T, b Detector, on bool) Detector {
	t.Helper()
	rules := map[string][]string{}
	for _, kind := range DetectorRuleKinds {
		var lines []string
		for _, l := range b.Rules[kind] {
			if l = strings.TrimSpace(l); l != "" {
				if kind == scanfacts.RuleHeaderKey {
					l = strings.ToLower(l)
				}
				lines = append(lines, l)
			}
		}
		rules[kind] = lines
	}
	d := DetectorSave{Name: strings.TrimSpace(b.Name), Description: strings.TrimSpace(b.Description), Icon: b.Icon,
		Category: b.Category, URLPath: b.URLPath, Confidence: b.Confidence, Enabled: on, Ports: b.Ports, Rules: rules}.Definition(0)
	if err := discovery.CheckDefinition(&d, true); err != nil {
		t.Fatalf("%s as Edit… sends it is refused: %v", b.BuiltinKey, err)
	}
	return d
}

// Re-check G1 (2026-12-12): Edit… on a built-in where only On is ticked or unticked switches it as Turn off and Turn
// on do (a thin Off row, or no row), never a Customised copy; a real change still saves a copy, keeping its On/Off.
func TestEditingOnlyOnOfABuiltInSwitchesIt(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	defs := discovery.BuiltInDefinitions()
	for _, b := range defs {
		if _, err := SaveChangedBuiltIn(ctx, db, b.BuiltinKey, asTheDialogSendsIt(t, b, false), 2); err != nil {
			t.Fatalf("%s unticked On: %v", b.BuiltinKey, err)
		}
	}
	if n := count(t, db, `SELECT count(*) FROM detectors WHERE changed = 0 AND enabled = 0 AND name IS NULL`); n != len(defs) {
		t.Fatalf("%d thin Off rows for %d built-ins whose On was unticked in Edit…", n, len(defs))
	}
	if n := count(t, db, `SELECT count(*) FROM detectors WHERE changed = 1`); n != 0 {
		t.Errorf("%d Customised copies made by unticking On", n)
	}
	if n, err := ResetAllBuiltIns(ctx, db); err != nil || n != 0 {
		t.Errorf("Reset all after only unticking On: %d, %v", n, err)
	}
	for _, b := range defs {
		if _, err := SaveChangedBuiltIn(ctx, db, b.BuiltinKey, asTheDialogSendsIt(t, b, true), 3); err != nil {
			t.Fatalf("%s ticked On: %v", b.BuiltinKey, err)
		}
	}
	if n := count(t, db, `SELECT count(*) FROM detectors`); n != 0 {
		t.Errorf("ticking On again in Edit… left %d rows; want none, as a built-in nobody touched", n)
	}
	// A real change saves a copy and keeps it Off; put back to HOPS's own in Edit…, the copy goes and it stays Off.
	b := defs[0]
	changed := asTheDialogSendsIt(t, b, false)
	changed.Name = "My " + changed.Name
	if _, err := SaveChangedBuiltIn(ctx, db, b.BuiltinKey, changed, 4); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, `SELECT count(*) FROM detectors WHERE builtin_key = ? AND changed = 1 AND enabled = 0`, b.BuiltinKey); n != 1 {
		t.Fatalf("a real change, Off: %d copies Off, want 1", n)
	}
	if _, err := SaveChangedBuiltIn(ctx, db, b.BuiltinKey, asTheDialogSendsIt(t, b, false), 5); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, `SELECT count(*) FROM detectors WHERE builtin_key = ? AND changed = 0 AND enabled = 0 AND name IS NULL`,
		b.BuiltinKey); n != 1 || count(t, db, `SELECT count(*) FROM detector_rules`)+count(t, db, `SELECT count(*) FROM detector_ports`) != 0 {
		t.Errorf("a copy put back to HOPS's own, Off: %d thin Off rows, want 1 and no rules or ports", n)
	}
	// The same On: a copy put back to HOPS's own leaves no row.
	changed.Enabled = true
	if _, err := SaveChangedBuiltIn(ctx, db, b.BuiltinKey, changed, 6); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveChangedBuiltIn(ctx, db, b.BuiltinKey, asTheDialogSendsIt(t, b, true), 7); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, `SELECT count(*) FROM detectors`); n != 0 {
		t.Errorf("a copy put back to HOPS's own, On: %d rows left", n)
	}
}

// Controller's decision on the re-check (2026-12-12, "off really means off"): Reset to built-in and Reset all throw
// away your changes but keep On or Off. A changed built-in that is Off becomes the thin Off row; one that is On, untouched.
func TestResetKeepsABuiltInOnOrOff(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	keys := builtInDetectorKeys()
	off, on, third := keys[0], keys[1], keys[2]
	for _, k := range []string{off, on, third} {
		if _, err := SaveChangedBuiltIn(ctx, db, k, fullDetector(), 1); err != nil {
			t.Fatal(err)
		}
	}
	for _, k := range []string{off, third} {
		if err := SwitchBuiltIn(ctx, db, k, false, 2); err != nil {
			t.Fatal(err)
		}
	}
	if err := ResetBuiltIn(ctx, db, off); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, `SELECT count(*) FROM detectors WHERE builtin_key = ? AND changed = 0 AND enabled = 0 AND name IS NULL`, off); n != 1 {
		t.Errorf("Reset of a changed built-in that is Off: %d thin Off rows, want 1 (it stays Off)", n)
	}
	if err := ResetBuiltIn(ctx, db, on); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, `SELECT count(*) FROM detectors WHERE builtin_key = ?`, on); n != 0 {
		t.Errorf("Reset of a changed built-in that is On left %d rows", n)
	}
	// Reset all: the Off one stays Off, and isn't counted again afterwards.
	if _, err := SaveChangedBuiltIn(ctx, db, on, fullDetector(), 3); err != nil {
		t.Fatal(err)
	}
	if n, err := ResetAllBuiltIns(ctx, db); err != nil || n != 2 {
		t.Fatalf("Reset all: %d, %v; want 2", n, err)
	}
	if n := count(t, db, `SELECT count(*) FROM detectors WHERE builtin_key = ? AND changed = 0 AND enabled = 0`, third); n != 1 {
		t.Errorf("Reset all switched a changed built-in that was Off back on (%d thin Off rows)", n)
	}
	if n := count(t, db, `SELECT count(*) FROM detectors WHERE builtin_key = ?`, on); n != 0 {
		t.Errorf("Reset all left %d rows for a changed built-in that was On", n)
	}
	list, err := ReadDetectorList(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range list.Detectors {
		wantOff := l.Ref == off || l.Ref == third
		if l.Changed || l.Enabled == wantOff {
			t.Errorf("%s after Reset: changed %v, on %v", l.Ref, l.Changed, l.Enabled)
		}
	}
}
