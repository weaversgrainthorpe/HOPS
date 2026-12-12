package store

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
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
	// A built-in's thin row can't be off by its number: a built-in is switched off as your copy of it (SwitchBuiltIn).
	mustExec(t, db, `INSERT INTO detectors (builtin_key, created_at, updated_at) VALUES ('core/x', 1, 1)`)
	var thin int64
	if err := db.QueryRow(`SELECT id FROM detectors WHERE builtin_key = 'core/x'`).Scan(&thin); err != nil {
		t.Fatal(err)
	}
	var r *Refused
	if err := SetDetectorEnabled(ctx, db, thin, false, 2); !errors.As(err, &r) {
		t.Errorf("a thin row switched off: %v", err)
	}
}

// Owner 2026-12-12, "off really means off": a built-in is switched off from the list as one of yours is. One you
// haven't changed becomes your copy of it, HOPS's own definition, switched off (the scan then runs neither); one
// you changed is switched as it is. Every built-in can be; switching one on that is on changes nothing; Reset to
// built-in puts HOPS's own definition back, switched on.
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
	got, err := ReadDetectors(ctx, db)
	if err != nil || len(got) != len(keys) {
		t.Fatalf("%d copies for %d built-ins, %v", len(got), len(keys), err)
	}
	for _, d := range got {
		b := builtIn[d.BuiltinKey]
		if d.Enabled || !d.Changed || d.OutOfDate || d.Name != b.Name || d.Confidence != b.Confidence ||
			d.URLPath != b.URLPath || fmt.Sprint(slices.Sorted(slices.Values(d.Ports))) != fmt.Sprint(slices.Sorted(slices.Values(b.Ports))) || fmt.Sprint(d.Rules) != fmt.Sprint(b.Rules) {
			t.Fatalf("%s switched off = %+v, built-in %+v", d.BuiltinKey, d, b)
		}
	}
	key := keys[0]
	if err := SwitchBuiltIn(ctx, db, key, true, 3); err != nil {
		t.Fatal(err)
	}
	if got, _ := ReadDetectors(ctx, db); !got[0].Enabled || got[0].BuiltinKey != key {
		t.Errorf("switched on again = %+v", got[0])
	}
	if n, err := ResetAllBuiltIns(ctx, db); err != nil || n != len(keys) {
		t.Fatalf("reset all: %d, %v", n, err)
	}
	if c := count(t, db, `SELECT count(*) FROM detectors`); c != 0 {
		t.Errorf("%d rows left after Reset all", c)
	}
	// On already (no copy): nothing to do, nothing written.
	if err := SwitchBuiltIn(ctx, db, key, true, 4); err != nil {
		t.Fatal(err)
	}
	if c := count(t, db, `SELECT count(*) FROM detectors`); c != 0 {
		t.Errorf("switching on a built-in that is on wrote %d rows", c)
	}
	// A changed copy that is switched off and reset: HOPS's own definition, on.
	if _, err := SaveChangedBuiltIn(ctx, db, key, fullDetector(), 5); err != nil {
		t.Fatal(err)
	}
	if err := SwitchBuiltIn(ctx, db, key, false, 6); err != nil {
		t.Fatal(err)
	}
	if got, _ := ReadDetectors(ctx, db); got[0].Enabled || got[0].Name != "My app" {
		t.Errorf("changed copy switched off = %+v", got[0])
	}
	if err := ResetBuiltIn(ctx, db, key); err != nil {
		t.Fatal(err)
	}
	if c := count(t, db, `SELECT count(*) FROM detectors`); c != 0 {
		t.Errorf("reset left %d rows", c)
	}
	var r *Refused
	if err := SwitchBuiltIn(ctx, db, "core/not-a-built-in", false, 7); !errors.As(err, &r) ||
		!strings.Contains(r.Plain(), "HOPS has no built-in detector of that name any more") {
		t.Errorf("a built-in HOPS doesn't have: %v", err)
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
		!strings.Contains(r.Plain(), "it has nothing to match a site by, so it can't be turned on. Click Edit… beside it") {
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
