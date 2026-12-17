package sampleplace_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/sampleplace"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Status checks (owner ruling, pentest 2026-11-21 F9; Task 124; Ruling R16): off at the dashboard, for the Sample and
// for Admin tools, so no Sample tile contacts anything by itself. The Sample is put in as a new install puts it, and
// the checker's own rule judges it (store.CheckedTiles: Checkable and the gates): with the global setting Enabled
// (its default) no tile is checked, and the dashboard is what stops each one. No tab or folder has a gate of its own,
// and only the three Status dots tiles have their own check On, so turning the dashboard's checks On shows exactly
// their dots (internal/status asks the checker that too: TestSample_DashboardGate*). The notes and the Status dots
// folder say how, through the dashboard dialog.
func TestSample_StatusChecks(t *testing.T) {
	ctx := context.Background()
	db, err := sqlitefile.Open(filepath.Join(t.TempDir(), "hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.FreshInstall(ctx, db, t.TempDir(), "3.2.0", 1_700_000_000_000); err != nil {
		t.Fatal(err)
	}
	live, err := store.OpenSettings(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if !live.Bool(settings.KeyStatusChecksEnabled) {
		t.Fatal("the global status-check setting is not On by default")
	}
	tiles, err := store.CheckedTiles(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(tiles) < 20 {
		t.Fatalf("the checker finds %d tiles it could probe in the Sample; the test needs the Sample's many", len(tiles))
	}
	for _, c := range tiles {
		if c.On {
			t.Errorf("tile %s (%s tab) is status-checked; no Sample tile may be", c.ID, c.Tab)
		}
		if c.Source != store.SourceDashboard {
			t.Errorf("tile %s (%s tab) is stopped by %q, want the dashboard", c.ID, c.Tab, c.Source)
		}
	}

	doc, err := sampleplace.SampleDoc()
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range doc["dashboards"].([]any) {
		dash := d.(configdoc.Obj)
		ov, _ := dash["settings"].(configdoc.Obj)
		// false is what the dashboard dialog's Off writes (DashboardSettingsSection).
		if ov == nil || ov["statusChecksEnabled"] != false {
			t.Errorf("dashboard %v: status checks are %v, want false (Off)", dash["name"], ov["statusChecksEnabled"])
		}
	}
	ownOn := map[string]bool{}
	configdoc.Walk(doc, func(_, tab configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if n["kind"] == "folder" {
			if _, has := n["statusChecksEnabled"]; has {
				t.Errorf("folder %v has a status-check gate of its own; the dashboard is the one switch", n["id"])
			}
		}
		if n["kind"] != "tile" {
			return true
		}
		if _, has := tab["statusChecksEnabled"]; has {
			t.Errorf("tab %v has a status-check gate of its own; the dashboard is the one switch", tab["id"])
		}
		if sc, _ := n["statusCheck"].(configdoc.Obj); sc != nil && sc["enabled"] == true {
			ownOn[n["id"].(string)] = true
		}
		return true
	})
	if len(ownOn) != 3 || !ownOn["s32-st-wikipedia"] || !ownOn["s32-st-bbc"] || !ownOn["s32-st-mdn"] {
		t.Errorf("tiles with their own check On: %v, want only the three in Status dots", ownOn)
	}
	// The words say the checks are off for this dashboard, and the whole route to turn them on.
	const how = "click the pencil in the top bar, then Dashboard in the bar at the bottom, then Settings. Set Status checks for tiles in this dashboard to On, click Save in the dialog, then Save in the bar at the bottom."
	said := map[string]bool{}
	configdoc.Walk(doc, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		d, _ := n["description"].(string)
		if strings.Contains(d, how) && strings.Contains(d, "Status checks are off for this dashboard") {
			said[n["id"].(string)] = true
		}
		// The status-dot tiles say the dot is conditional, in words that fit two lines on a phone tile (Task 145).
		if (strings.HasPrefix(d, "Checked ") || strings.HasPrefix(d, "Dot ")) && d != "Dot shows when checks are on" {
			t.Errorf("%v promises a status dot: %q", n["id"], d)
		}
		if id, _ := n["id"].(string); ownOn[id] && d != "Dot shows when checks are on" {
			t.Errorf("%v says %q, want \"Dot shows when checks are on\"", id, d)
		}
		if strings.Contains(d, "are checked") || strings.Contains(d, "the pencil on a tile") {
			t.Errorf("%v still has the old words: %q", n["id"], d)
		}
		return true
	})
	for _, id := range []string{"s32-note", "s32-note-tiles", "s32-status"} {
		if !said[id] {
			t.Errorf("%s doesn't say status checks are off for this dashboard and how to turn them on", id)
		}
	}
	configdoc.Walk(doc, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if d, _ := n["description"].(string); n["id"] == "s32-note" && !strings.Contains(d, "so HOPS doesn't contact any of these sites by itself") {
			t.Errorf("the Home note no longer says HOPS contacts none of these sites by itself: %q", d)
		}
		return true
	})
}
