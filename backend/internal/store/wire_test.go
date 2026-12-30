package store

import (
	"context"
	"strings"
	"testing"
)

// The index lists every dashboard in its order, with only what a viewer reads of a dashboard that isn't open;
// the one picked comes in full from the same read.
func TestReadIndexAndOne(t *testing.T) {
	db := created(t)
	if _, err := db.Exec(handRows); err != nil {
		t.Fatal(err)
	}
	var offered []string
	index, tree, err := ReadIndexAndOne(context.Background(), db, func(es []IndexEntry) string {
		for _, e := range es {
			offered = append(offered, e.ID)
		}
		return "d1"
	})
	if err != nil {
		t.Fatal(err)
	}
	sameJSON(t, index, `[
	 {"id": "d1", "name": "Home", "path": "/home", "position": 0, "revision": 7, "adminOnly": true,
	  "header": {"left": "own", "leftText": "Left", "title": "own", "titleText": "Middle"},
	  "settings": {"statusChecksEnabled": false, "statusCheckIntervalMinutes": 5, "animatedFolderBackgrounds": true}},
	 {"id": "d2", "name": "Other", "path": "/other", "position": 1, "revision": 1, "adminOnly": false}]`)
	if strings.Join(offered, ",") != "d1,d2" {
		t.Fatalf("offered %v", offered)
	}
	sameJSON(t, tree, handTree)

	if _, tree, err := ReadIndexAndOne(context.Background(), db, func([]IndexEntry) string { return "" }); err != nil || tree != nil {
		t.Fatalf("none picked: %v %v", tree, err)
	}
	// A pick that names no dashboard is said, never an empty one.
	if _, _, err := ReadIndexAndOne(context.Background(), db, func([]IndexEntry) string { return "gone" }); err != ErrNoDashboard {
		t.Fatalf("got %v", err)
	}
}

// Every dashboard in full, in order.
func TestReadAll(t *testing.T) {
	db := created(t)
	if _, err := db.Exec(handRows); err != nil {
		t.Fatal(err)
	}
	index, trees, err := ReadAll(context.Background(), db)
	if err != nil || len(index) != 2 || len(trees) != 2 || trees[0].Dashboard.ID != "d1" || trees[1].Dashboard.ID != "d2" {
		t.Fatalf("%v %v %v", index, trees, err)
	}
}

// What a signed-out viewer may not see is left out (R17): a signed-in-only remote script tile's computer, script and
// time limit, and a status check's rules. Everything else stays.
func TestRedactForSignedOut(t *testing.T) {
	db := created(t)
	if _, err := db.Exec(handRows); err != nil {
		t.Fatal(err)
	}
	tree, err := Assemble(context.Background(), db, "d1")
	if err != nil {
		t.Fatal(err)
	}
	tree.Dashboard.Walk(func(_ *Tab, _ []*Item, it *Item) {
		if it.ID == "link1" {
			it.Link.TimeoutSeconds = new(37)
		}
	})
	tree.Dashboard.RedactForSignedOut()
	var scr, link *Item
	tree.Dashboard.Walk(func(_ *Tab, _ []*Item, it *Item) {
		switch it.ID {
		case "scr":
			scr = it
		case "link1":
			link = it
		}
	})
	if s := scr.Script; s.Computer != "" || s.Action != "" || s.StopAfterMinutes != nil || s.WhenClicked != "confirm" {
		t.Fatalf("script %+v", s)
	}
	if l := link.Link; l.MustContain != "" || l.UpCodes != nil || l.TimeoutSeconds != nil || l.URL != "https://plex.example.com" || !l.StatusCheck {
		t.Fatalf("link %+v", l)
	}
	// A remote script tile that visitors may run keeps what it runs.
	d := &Dashboard{Tabs: []*Tab{{Items: []*Item{{ID: "s", Kind: KindScript, Script: &Script{Computer: "h1", Action: "a"}}}}}}
	d.RedactForSignedOut()
	if d.Tabs[0].Items[0].Script.Computer != "h1" {
		t.Fatal("a script visitors may run lost its computer")
	}
}

// A built-in's address comes from the running HOPS; yours keep theirs; a set icon and an unknown built-in have
// none.
func TestFillBuiltInAddresses(t *testing.T) {
	keys := BuiltInBackgroundKeys()
	if len(keys) == 0 {
		t.Fatal("no built-in backgrounds")
	}
	icons := []PictureEntry{{Ref: "mdi:home"}, {Ref: "yours:3", Address: "/pictures/x.png"}, {Ref: "app:no-such-app-xyz"}}
	bgs := []PictureEntry{{Ref: keys[0]}, {Ref: "preset:no-such.jpg"}}
	if err := FillBuiltInAddresses(icons, bgs); err != nil {
		t.Fatal(err)
	}
	if icons[0].Address != "" || icons[1].Address != "/pictures/x.png" || icons[2].Address != "" {
		t.Fatalf("%+v", icons)
	}
	if !strings.HasPrefix(bgs[0].Address, "/") || bgs[1].Address != "" {
		t.Fatalf("%+v", bgs)
	}
}
