package store

import (
	"errors"
	"os"
	"strings"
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
	_, err := NewPictures(t.TempDir()).SaveDashboardAdding(bg, db, d, 1, map[string]bool{"new1": true}, nil)
	var already *AlreadyATile
	if !errors.As(err, &already) || already.ItemID != "new1" || already.URL != "https://o.example.com" {
		t.Fatalf("a site already a tile: %v", err)
	}
	if dump(t, db) != before {
		t.Fatal("a refused Add changed something")
	}
	d.Tabs[0].Items[1].Link.URL = "https://fresh.example.com"
	tree, err := NewPictures(t.TempDir()).SaveDashboardAdding(bg, db, d, 1, map[string]bool{"new1": true}, nil)
	if err != nil || tree.Dashboard.Revision != 2 || len(tree.Dashboard.Tabs[0].Items) != 2 {
		t.Fatalf("a new site: %v %+v", err, tree)
	}
	// The tiles already there aren't checked against themselves.
	if _, err := NewPictures(t.TempDir()).SaveDashboardAdding(bg, db, tree.Dashboard, 2, nil, nil); err != nil {
		t.Fatalf("nothing added: %v", err)
	}
}

// A page's own picture comes in with the tiles, in the same transaction: a refused Add leaves no picture (no row,
// no file); an Add that goes through points its tile at the new one of yours, added by Discovery.
func TestSaveDashboardAddingBringsItsPicturesInWithIt(t *testing.T) {
	db, _, b := two(t)
	dir := t.TempDir()
	pics := NewPictures(dir)
	d := clone(t, b)
	d.Tabs[0].Items = append(d.Tabs[0].Items,
		&Item{ID: "new1", Kind: KindLink, Name: "Own", Placement: &Placement{X: 4}, Link: &Link{URL: "https://own.example.com"}},
		&Item{ID: "new2", Kind: KindLink, Name: "Again", Placement: &Placement{X: 8}, Link: &Link{URL: "https://o.example.com"}})
	icons := []FoundIcon{{ItemID: "new1", Name: "Own", Bytes: pngBytes("own")}}
	before := dump(t, db)
	_, err := pics.SaveDashboardAdding(bg, db, clone(t, d), 1, map[string]bool{"new1": true, "new2": true}, icons)
	var already *AlreadyATile
	if !errors.As(err, &already) || already.ItemID != "new2" {
		t.Fatalf("want the second refused: %v", err)
	}
	if dump(t, db) != before {
		t.Fatal("a refused Add left something in the database")
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Fatalf("a refused Add left %d picture files", len(files))
	}
	d.Tabs[0].Items = d.Tabs[0].Items[:2]
	tree, err := pics.SaveDashboardAdding(bg, db, d, 1, map[string]bool{"new1": true}, icons)
	if err != nil {
		t.Fatal(err)
	}
	ref := tree.Dashboard.Tabs[0].Items[1].Icon
	var by string
	if err := db.QueryRow(`SELECT added_by FROM icons WHERE id = ?`, strings.TrimPrefix(ref, "yours:")).Scan(&by); err != nil || by != AddedByDiscovery {
		t.Fatalf("the tile's icon %q: added by %q (%v)", ref, by, err)
	}
}
