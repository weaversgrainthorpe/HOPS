package store

import (
	"context"
	"encoding/json"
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
			if !strings.Contains(c.Words(), "a link with no address") {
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

// A picture that can't be kept is nothing chosen: HOPS's generic icon, never No icon (controller's
// correction, per the owner's ruling for removed pictures), on a folder or tab as on a tile.
func TestRemovedIconIsGenericEverywhere(t *testing.T) {
	got := mustConvert(t, doc3(t, folder3("f", "0", `"icon": "iconoir:internet"`, ""), ""), nil)
	if ic := itemOf(t, got, "f").Icon; ic != "" {
		t.Fatalf("icon %q, want nothing chosen", ic)
	}
	if w := changeOf(t, got, "f", "icon").Words(); !strings.HasSuffix(w, "it now shows HOPS's generic icon") {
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
		if c.Kind == ChangeFolderGrown || c.Kind == ChangeInnerClosed || c.Kind == ChangeTextColourCleared {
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
