package store

import (
	"errors"
	"testing"
)

// Phase 3.3: Discovery's Add refuses a site that is already a tile on any dashboard, in the save's transaction
// (design §2.11, R15: "Added" is worked out live), and writes nothing; a new address is added.
func TestSaveDashboardAddingRefusesASiteAlreadyATile(t *testing.T) {
	db, _, b := two(t)
	before := dump(t, db)
	d := clone(t, b)
	d.Tabs[0].Items = append(d.Tabs[0].Items, &Item{ID: "new1", Kind: KindLink, Name: "Again", Placement: &Placement{X: 4},
		Link: &Link{URL: "https://o.example.com"}}) // OA's address, on this dashboard
	_, err := SaveDashboardAdding(bg, db, d, 1, map[string]bool{"new1": true})
	var already *AlreadyATile
	if !errors.As(err, &already) || already.ItemID != "new1" || already.URL != "https://o.example.com" {
		t.Fatalf("a site already a tile: %v", err)
	}
	if dump(t, db) != before {
		t.Fatal("a refused Add changed something")
	}
	d.Tabs[0].Items[1].Link.URL = "https://fresh.example.com"
	tree, err := SaveDashboardAdding(bg, db, d, 1, map[string]bool{"new1": true})
	if err != nil || tree.Dashboard.Revision != 2 || len(tree.Dashboard.Tabs[0].Items) != 2 {
		t.Fatalf("a new site: %v %+v", err, tree)
	}
	// The tiles already there aren't checked against themselves.
	if _, err := SaveDashboardAdding(bg, db, tree.Dashboard, 2, nil); err != nil {
		t.Fatalf("nothing added: %v", err)
	}
}
