package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// Fix round 30, controller (2026-12-08), after review r28-29: one order for the lines of a report, the upgrade's and a
// restore's alike (tenet 12), set where the listing is read: within each group, the lines about the pictures
// themselves (Icons: …, Backgrounds: …) first, then the places, by dashboard, then tab, then folder, as the screens
// show them.
func TestAReportsLinesArePicturesFirstThenPlacesInTheScreensOrder(t *testing.T) {
	icon := func(p Place, id string) Change {
		return Change{Kind: ChangePictureMissing, Place: p, ID: id, Field: "iconUrl", ShowsNow: reasonGenericIcon}
	}
	// As found: not the screens' order.
	found := []Change{
		icon(Place{Kind: KindLink, Name: "B", Dashboard: "First", Tab: "One", Folder: "Apps"}, "l2"),
		{Kind: ChangePictureMissing, Place: Place{Kind: PlaceDashboard, Dashboard: "Later", Part: PartBackground}, ID: "da",
			Field: "value", ShowsNow: reasonBehind},
		icon(Place{Kind: PlaceTab, Dashboard: "First", Tab: "Two"}, "tb2"),
		{Kind: ChangeListPictureMissing, Field: "icons", Old: "Router logo", Cause: sha5 + ".png"},
		icon(Place{Kind: KindFolder, Name: "Media", Dashboard: "First", Tab: "One"}, "f2"),
		icon(Place{Kind: KindLink, Name: "A", Dashboard: "First", Tab: "One", Folder: "Apps"}, "l1"),
		icon(Place{Kind: PlaceTab, Dashboard: "First", Tab: "One"}, "tb1"),
		{Kind: ChangeListPictureMissing, Field: "backgrounds", Old: "Beach", Cause: sha5 + ".jpg"},
		icon(Place{Kind: PlaceTab, Dashboard: "Later", Tab: "Only"}, "ta1"),
	}
	want := []string{
		`Icons: your icon "Router logo"`,
		`Backgrounds: your background "Beach"`,
		`Dashboard "First", tab "One": the tab used`,
		`Dashboard "First", tab "One": the tile "A" in the folder "Apps"`,
		`Dashboard "First", tab "One": the tile "B" in the folder "Apps"`,
		`Dashboard "First", tab "One": the folder "Media"`,
		`Dashboard "First", tab "Two": the tab used`,
		`Dashboard "Later": the dashboard's background`,
		`Dashboard "Later", tab "Only": the tab used`,
	}
	for _, kind := range []string{upgradeNoticeKind, RestoreReportKind} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			db := openFile(t, filepath.Join(t.TempDir(), "hops.db"), "_pragma=foreign_keys(1)")
			if err := Create(ctx, db); err != nil {
				t.Fatal(err)
			}
			// The screens' order is the positions, not the ids' or the names' order.
			mustExec(t, db, `
INSERT INTO dashboards (id, name, path, position, revision) VALUES ('da', 'Later', '/later', 1, 1), ('db', 'First', '/first', 0, 1);
INSERT INTO tabs (id, dashboard_id, position, name) VALUES ('ta1', 'da', 0, 'Only'), ('tb2', 'db', 1, 'Two'), ('tb1', 'db', 0, 'One');
INSERT INTO items (id, kind, tab_id, position, x, y, name) VALUES ('f2', 'folder', 'tb1', 1, 4, 0, 'Media'), ('f1', 'folder', 'tb1', 0, 0, 0, 'Apps');
INSERT INTO folders (item_id, open, show_title) VALUES ('f1', 1, 1), ('f2', 1, 1);
INSERT INTO items (id, kind, parent_folder_id, position, name) VALUES ('l2', 'link', 'f1', 1, 'B'), ('l1', 'link', 'f1', 0, 'A');
INSERT INTO link_tiles (item_id, url) VALUES ('l1', 'https://a.example.com'), ('l2', 'https://b.example.com');`)
			subject := ""
			if kind == upgradeNoticeKind {
				subject = ReleaseOf("3.2.0")
			}
			if _, err := raiseListing(ctx, db, kind, subject, 1_700_000_000_000, found); err != nil {
				t.Fatal(err)
			}
			ns, err := ListNotices(ctx, db)
			if err != nil {
				t.Fatal(err)
			}
			r, n := reportOf(t, ns, kind)
			if n != 1 {
				t.Fatalf("%d reports", n)
			}
			var got []string
			for _, it := range r.Items {
				got = append(got, it.Words)
			}
			if len(got) != len(want) {
				t.Fatalf("%d lines, want %d:\n%s", len(got), len(want), strings.Join(got, "\n"))
			}
			for i := range want {
				if !strings.HasPrefix(got[i], want[i]) {
					t.Errorf("line %d is %q, want it to start %q\nall:\n%s", i, got[i], want[i], strings.Join(got, "\n"))
				}
			}
		})
	}
}

// R29-10 for the upgrade (controller, 2026-12-08): the upgrade's report names each picture it couldn't keep in its own
// lines, so the folded "Some pictures couldn't be kept when HOPS was upgraded" line, which only repeats them, isn't
// there, nor a notice of its own; the Removed pictures list still has them.
func TestAnUpgradesReportDoesntRepeatItsRemovedPictures(t *testing.T) {
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v3_showcase_export.json")
	mustExec(t, in.db, `UPDATE config SET data = json_set(data, '$.dashboards[0].tabs[0].root.children[0].iconUrl', '/icons/gone.png')`)
	in.mustUpgrade()
	ns, err := ListNotices(context.Background(), in.db)
	if err != nil {
		t.Fatal(err)
	}
	r, n := reportOf(t, ns, upgradeNoticeKind)
	if n != 1 {
		t.Fatalf("%d upgrade reports", n)
	}
	var lines []string
	for _, it := range r.Items {
		lines = append(lines, it.Words)
	}
	all := strings.Join(lines, "\n")
	if strings.Contains(all, "when HOPS was upgraded") {
		t.Errorf("the report repeats its removed pictures:\n%s", all)
	}
	if !strings.Contains(all, "couldn't find among its files") {
		t.Fatalf("the report doesn't name the picture it couldn't keep (the check would pass on anything):\n%s", all)
	}
	if _, n := reportOf(t, ns, "pictures-removed"); n != 0 {
		t.Errorf("a pictures-removed notice of its own beside the report")
	}
	rs, err := ListRemovals(context.Background(), in.db)
	if err != nil || len(rs) == 0 {
		t.Errorf("the Removed pictures list lost the upgrade's: %v, %v", rs, err)
	}
}
