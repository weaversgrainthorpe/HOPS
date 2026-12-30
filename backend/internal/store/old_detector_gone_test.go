package store

import (
	"context"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// scanDetectors is what a scan of db runs.
func scanDetectors(t *testing.T, db querier) []discovery.Detector {
	t.Helper()
	dets, warns := discovery.NewRegistry(func(ctx context.Context) ([]scanfacts.Detector, error) { return ReadDetectors(ctx, db) }).SpecificForScan()
	if len(warns) != 0 {
		t.Fatalf("warnings: %+v", warns)
	}
	return dets
}

// The built-in detectors for Loki and Caddy found only an address for programs, with no page to open (tenet R15), so
// HOPS 3.2.0 has neither. A copy changed in 3.1.0 becomes one of the admin's own: a scan runs it, and one the admin
// had switched off stays off (Task 9.10, A11-10).
func TestACopyOfABuiltInDetectorThatIsGoneBecomesOneOfYours(t *testing.T) {
	db := oldDB(t, "v3.1.0", adminRow, `INSERT INTO user_detectors (id, name, icon, ports, paths, body_contains, confidence, enabled) VALUES
  ('core/loki', 'My Loki', 'loki', '[3100]', '["/ready"]', '["loki_build_info"]', 'high', 1),
  ('core/caddy', 'Caddy', 'caddy', '[2019]', '["/config/"]', '["\"apps\":"]', 'medium', 0)`)
	out := mustUpgradeOld(t, db, OldHOPS3)
	l, err := ReadDetectorList(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, d := range l.Detectors {
		if d.Name == "My Loki" || d.Name == "Caddy" {
			if d.BuiltIn || d.Unknown || d.OutOfDate || !strings.HasPrefix(d.Ref, scanfacts.YoursPrefix) {
				t.Errorf("%s isn't one of yours: %+v", d.Name, d)
			}
			listed[d.Name] = d.Enabled
		}
	}
	if len(listed) != 2 || !listed["My Loki"] || listed["Caddy"] {
		t.Errorf("listed (and on) = %v, want My Loki on and Caddy off", listed)
	}
	run := map[string]bool{}
	for _, d := range scanDetectors(t, db) {
		run[d.Name()] = true
	}
	if !run["My Loki"] || run["Caddy"] {
		t.Errorf("a scan runs My Loki: %v (want true), the switched-off Caddy: %v (want false)", run["My Loki"], run["Caddy"])
	}
	fixed := changesOf(out, ChangeEntryFixed)
	if len(fixed) != 2 {
		t.Fatalf("%d lines, want 1 for each: %+v", len(fixed), fixed)
	}
	for _, c := range fixed {
		want := `Discovery: the built-in detector "` + textOf(c.Old) + `" you changed is one HOPS 3.2.0 no longer has, so your ` +
			`copy is now one of your own detectors and works as before. Nothing to do`
		if c.Words() != want || c.LookAt() {
			t.Errorf("said %q (to look at: %v), want %q", c.Words(), c.LookAt(), want)
		}
	}
}

// Never changed, the 2 leave nothing behind: no line, and no detector of theirs in a scan. A tile made from either in
// 3.1.0 stays a tile, with its address and its icon.
func TestTheGoneBuiltInDetectorsLeaveNothingToSay(t *testing.T) {
	db := oldDB(t, "v3.1.0", adminRow)
	out := mustUpgradeOld(t, db, OldHOPS3)
	if c := append(changesOf(out, ChangeEntryFixed), changesOf(out, ChangeEntryDropped)...); len(c) != 0 {
		t.Errorf("listed %+v", c)
	}
	for _, d := range scanDetectors(t, db) {
		if d.ID() == "core/loki" || d.ID() == "core/caddy" {
			t.Errorf("a scan still runs %s", d.ID())
		}
	}
	got := mustConvert(t, doc3(t, link("loki", "0", `"iconUrl": "/api/icons/dashboard/loki.svg"`)+", "+
		link("caddy", "4", `"iconUrl": "/api/icons/dashboard/caddy.svg"`), ""), nil)
	for _, id := range []string{"loki", "caddy"} {
		if it := itemOf(t, got, id); it.Kind != KindLink || it.Icon != "app:"+id || it.Link == nil || it.Link.URL != "https://"+id+".example.com" {
			t.Errorf("the tile %s is %+v", id, it)
		}
		noChangeFor(t, got, id)
	}
}
