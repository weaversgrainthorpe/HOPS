package store

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Owner, 2026-11-29 (NC1, word for word): "it should stay as a link with empty address, but should be
// identified by validation/dbcheck that it is an inconsistency". NULL is the one spelling of "no address".

// The table takes no address as NULL, and refuses ” (one spelling).
func TestLinkNoAddressIsNull(t *testing.T) {
	db := created(t)
	mustExec(t, db, `INSERT INTO dashboards (id, name, path, position, revision) VALUES ('d', 'D', '/d', 0, 1)`)
	mustExec(t, db, `INSERT INTO tabs (id, dashboard_id, position, name) VALUES ('t', 'd', 0, 'T')`)
	mustExec(t, db, `INSERT INTO items (id, kind, tab_id, position, x, y, name) VALUES ('a', 'link', 't', 0, 0, 0, 'A'), ('b', 'link', 't', 1, 4, 0, 'B')`)
	mustExec(t, db, `INSERT INTO link_tiles (item_id, url) VALUES ('a', NULL)`)
	if _, err := db.Exec(`INSERT INTO link_tiles (item_id, url) VALUES ('b', '')`); err == nil {
		t.Fatal("an empty address was stored; NULL is the one spelling of no address")
	}
}

// A link tile with no address converts (kept, listed); stored, it never blocks a later save; a new or
// changed tile with no address is still refused; Assemble writes no url for it.
func TestConvertKeepsLinkWithNoAddress(t *testing.T) {
	got, err := convertFixture(t, "configdoc/testdata/v2_basic.json")
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, c := range got.conv.Changes {
		if c.Kind == ChangeNoAddress {
			listed[c.ID] = true
			if !strings.Contains(c.Words(), "has no address, so clicking it opens nothing; it was kept as it was. To give it one:") {
				t.Errorf("%q", c.Words())
			}
		}
	}
	for _, id := range []string{"e4", "e5", "e6", "e7", "e8", "e9"} {
		if !listed[id] {
			t.Errorf("%s isn't listed as a link with no address", id)
		}
		if it := itemOf(t, got, id); it.Kind != KindLink || it.Link.URL != "" {
			t.Errorf("%s: %+v", id, it)
		}
	}
	var url any
	if err := got.db.QueryRow(`SELECT url FROM link_tiles WHERE item_id = 'e4'`).Scan(&url); err != nil || url != nil {
		t.Fatalf("stored %v (%v), want NULL", url, err)
	}
	tree := got.trees["d1"]
	b, _ := json.Marshal(tree.Dashboard)
	if strings.Contains(string(b), `"url":""`) {
		t.Fatal(`the tree spells no address as "url": ""`)
	}
	// A later save that changes something else is accepted.
	d := clone(t, tree.Dashboard)
	d.Name = "Home again"
	if _, err := SaveDashboard(context.Background(), got.db, d, tree.Dashboard.Revision); err != nil {
		t.Fatalf("a stored tile with no address blocked a save: %v", err)
	}
	// A tile that had an address can't lose it, and a new tile can't come without one.
	d2 := clone(t, d)
	d2.Revision = 0
	var e1, e4 *Item
	d2.Walk(func(_ *Tab, _ []*Item, it *Item) {
		switch it.ID {
		case "e1":
			e1 = it
		case "e4":
			e4 = it
		}
	})
	e1.Link.URL = ""
	if _, err := SaveDashboard(context.Background(), got.db, d2, tree.Dashboard.Revision+1); err == nil || !strings.Contains(err.Error(), "needs an address") {
		t.Fatalf("an address removed was saved: %v", err)
	}
	e1.Link.URL = "http://a"
	e4.ID = "e4-new"
	if _, err := SaveDashboard(context.Background(), got.db, d2, tree.Dashboard.Revision+1); err == nil || !strings.Contains(err.Error(), "needs an address") {
		t.Fatalf("a new tile with no address was saved: %v", err)
	}
}

// Check database's finding: each link tile with no address, with its dashboard, tab and folder.
func TestLinksWithNoAddress(t *testing.T) {
	got, err := convertFixture(t, "configdoc/testdata/v2_basic.json")
	if err != nil {
		t.Fatal(err)
	}
	found, err := LinksWithNoAddress(context.Background(), got.db)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 6 {
		t.Fatalf("%d found, want 6: %+v", len(found), found)
	}
	f := found[0]
	if f.ItemID != "e4" || f.Dashboard != "Home" || f.Tab != "Main" || strings.Join(f.Folders, " › ") != "Half1" || f.Name != "D" {
		t.Fatalf("%+v", f)
	}
	if w := f.Words(); w != `The tile "D" (Home › Main › Half1) has no address` {
		t.Fatalf("%q", w)
	}
	clean, err := LinksWithNoAddress(context.Background(), created(t))
	if err != nil || len(clean) != 0 {
		t.Fatalf("%v %v", clean, err)
	}
}

// A picture that can't be kept is nothing chosen: HOPS's plain icon, never No icon (controller's
// correction, per the owner's ruling for removed pictures), on a folder or tab as on a tile.
func TestRemovedIconIsGenericEverywhere(t *testing.T) {
	got := mustConvert(t, doc3(t, folder3("f", "0", `"icon": "logos:docker"`, ""), ""), nil)
	if ic := itemOf(t, got, "f").Icon; ic != "" {
		t.Fatalf("icon %q, want nothing chosen", ic)
	}
	if w := changeOf(t, got, "f", "icon").Words(); !strings.Contains(w, "so it shows its plain icon. To choose another:") {
		t.Fatalf("%q", w)
	}
}

// NC3 (controller, approved): the v2 conversion's closing layout upgrade is listed too.
func TestCurrentFormListsV2LayoutUpgrade(t *testing.T) {
	doc := rawFixture(t, "configdoc/testdata/v2_basic.json")
	_, _, _, lu, err := configdoc.MigrateV2WithLayout(doc)
	if err != nil {
		t.Fatal(err)
	}
	_, changes, err := CurrentForm(doc)
	if err != nil {
		t.Fatal(err)
	}
	want := layoutChanges(lu)
	n := 0
	for _, c := range changes {
		if c.Kind == ChangeFolderGrown || c.Kind == ChangeInnerClosed || c.Kind == ChangeTextColourShown {
			n++
		}
	}
	w := 0
	for _, c := range want {
		if c.Kind != ChangeLeftovers {
			w++
		}
	}
	if n != w {
		t.Fatalf("%d layout changes listed, the upgrade made %d", n, w)
	}
}

// The tile address rule (configdoc.ValidTileURL, the old save's and the importers' one rule) at Save: an
// address outside the list (javascript:, data:, rdp: …) is refused when new or changed, in url and away url;
// one stored so (old data kept it) stays while unchanged, so it never blocks a save of its dashboard. The
// conversion keeps the old data's addresses as they were.
func TestSaveChecksTileAddresses(t *testing.T) {
	ctx := context.Background()
	doc := rawFixture(t, "configdoc/testdata/v2_basic.json")
	// The old data had an address outside the list on e1 (the old save kept such a v2 address unchanged).
	set := false
	var walk func(v any)
	walk = func(v any) {
		if o, ok := v.(configdoc.Obj); ok {
			v = map[string]any(o)
		}
		switch x := v.(type) {
		case map[string]any:
			if x["id"] == "e1" {
				x["url"], x[configdoc.AwayURLKey], set = "rdp://pc.example.lan", "vnc://pc.example.lan", true
			}
			for _, c := range x {
				walk(c)
			}
		case []any:
			for _, c := range x {
				walk(c)
			}
		}
	}
	walk(doc)
	if !set {
		t.Fatal("no e1 in the fixture")
	}
	got, err := convertInto(t, created(t), doc, nil)
	if err != nil {
		t.Fatalf("the conversion refused the old data's address: %v", err)
	}
	tree := got.trees["d1"]
	if it := itemOf(t, got, "e1"); it.Link.URL != "rdp://pc.example.lan" || it.Link.AwayURL != "vnc://pc.example.lan" {
		t.Fatalf("converted: %+v", it.Link)
	}
	// Unchanged: a save of something else is accepted.
	d := clone(t, tree.Dashboard)
	d.Name = "Home again"
	saved, err := SaveDashboard(ctx, got.db, d, tree.Dashboard.Revision)
	if err != nil {
		t.Fatalf("a stored address outside the list blocked a save: %v", err)
	}
	link := func(d *Dashboard, id string) *Link {
		var l *Link
		d.Walk(func(_ *Tab, _ []*Item, it *Item) {
			if it.ID == id {
				l = it.Link
			}
		})
		return l
	}
	for _, c := range []struct{ name, url, away string }{
		{"a javascript: address", "javascript:alert(1)", "vnc://pc.example.lan"},
		{"a javascript: away address", "rdp://pc.example.lan", "javascript:alert(1)"},
		{"a data: address", "data:text/html,hi", "vnc://pc.example.lan"},
		{"a changed address outside the list", "rdp://other.example.lan", "vnc://pc.example.lan"},
	} {
		d := clone(t, saved.Dashboard)
		l := link(d, "e1")
		l.URL, l.AwayURL = c.url, c.away
		_, err := SaveDashboard(ctx, got.db, d, saved.Dashboard.Revision)
		if err == nil || !strings.Contains(err.Error(), `the tile "A" on the "Main" tab`) || !strings.Contains(err.Error(), "javascript: and data: addresses are refused") {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	// A new tile with an address outside the list is refused even when another tile has it stored.
	d = clone(t, saved.Dashboard)
	l := link(d, "e2")
	l.URL = "rdp://pc.example.lan"
	if _, err := SaveDashboard(ctx, got.db, d, saved.Dashboard.Revision); err == nil || !strings.Contains(err.Error(), "javascript: and data: addresses are refused") {
		t.Errorf("another tile took a stored address outside the list: %v", err)
	}
}

// A picture pointer stored on a dashboard that this HOPS can't draw (a built-in it doesn't have) stays while
// unchanged: it never blocks a save of its dashboard, and isn't lost by one (one not stored is still refused:
// TestTablesSaveRefusals).
func TestSaveKeepsAStoredPictureHOPSDoesntHave(t *testing.T) {
	ctx := context.Background()
	got, err := convertFixture(t, "configdoc/testdata/v2_basic.json")
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, got.db, `INSERT INTO icons (builtin_key, added_at) VALUES ('app:gone-from-this-release', 1)`)
	mustExec(t, got.db, `UPDATE items SET icon_choice = 'icon', icon_id = (SELECT id FROM icons WHERE builtin_key = 'app:gone-from-this-release') WHERE id = 'e1'`)
	tree, err := Assemble(ctx, got.db, "d1")
	if err != nil {
		t.Fatal(err)
	}
	d := clone(t, tree.Dashboard)
	d.Name = "Home again"
	saved, err := SaveDashboard(ctx, got.db, d, tree.Dashboard.Revision)
	if err != nil {
		t.Fatalf("a stored icon HOPS doesn't have blocked a save: %v", err)
	}
	icon := map[string]string{}
	saved.Dashboard.Walk(func(_ *Tab, _ []*Item, it *Item) { icon[it.ID] = it.Icon })
	if icon["e1"] != "app:gone-from-this-release" {
		t.Fatalf("the stored icon was lost: %q", icon["e1"])
	}
}

// testdata/checkable_tile_cases.json is THE checkable-tile rule's shared cases, in the wire form: the browser's copy
// (frontend/src/lib/editor/statusChecks.ts isCheckableTile) runs the same file (decision 16). A link with no
// address is never probed.
func TestCheckableSharedCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/checkable_tile_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		Cases []struct {
			Tile *Item `json:"tile"`
			Want bool  `json:"want"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	if len(table.Cases) == 0 {
		t.Fatal("no cases")
	}
	for i, c := range table.Cases {
		if got := Checkable(c.Tile); got != c.Want {
			t.Errorf("case %d %+v: got %v, want %v", i, c.Tile, got, c.Want)
		}
	}
}

// Phase 3.9 b13f (2): the upgrade lists a tile whose address is only spaces once, as a tile with no address, never also
// as an address set to a value HOPS doesn't know.
func TestConvertSpaceOnlyAddressHasOneLine(t *testing.T) {
	got := mustConvert(t, doc3(t, link("a", "0", `"url": "   "`), ""), nil)
	if it := itemOf(t, got, "a"); it.Kind != KindLink || it.Link.URL != "" {
		t.Fatalf("%+v", it)
	}
	var lines []string
	for _, c := range got.conv.Changes {
		if c.ID == "a" && c.Field == "url" {
			lines = append(lines, c.Kind)
		}
	}
	if len(lines) != 1 || lines[0] != ChangeNoAddress {
		t.Fatalf("lines %v for the tile, want only %q", lines, ChangeNoAddress)
	}
}
