package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
)

// The layout rules the database can't hold (design §2.3), copied from configdoc/verify.go onto the
// model (phase 1.3c): each refused in words naming the item.
func TestLayoutRules(t *testing.T) {
	cases := []struct {
		name  string
		edit  func(d *Dashboard)
		where string
		rule  string
	}{
		{"overlap", func(d *Dashboard) { d.Tabs[0].Items[1].Placement = &Placement{X: 2, Y: 2} }, `the tile "A"`, `it overlaps the tile "B"; move one of them`},
		{"outside the grid", func(d *Dashboard) { d.Tabs[0].Items[1].Placement = &Placement{X: 46, Y: 30} }, `the tile "B"`, "it sticks out past the edge of the tab"},
		{"a tile's own box", func(d *Dashboard) { d.Tabs[0].Items[1].Placement = &Placement{X: 0, Y: 30, W: 6, H: 6} }, `the tile "B"`, "a tile is always its size's square"},
		{"a note not wider", func(d *Dashboard) {
			d.Tabs[1].Items = []*Item{{ID: "w", Kind: KindNote, Name: "W", Placement: &Placement{W: 4, H: 2}, Note: &Note{}}}
		}, `the note "W"`, "must be wider than its size"},
		{"a folder with no open box", func(d *Dashboard) { d.Tabs[0].Items[2].Placement = &Placement{X: 8, Y: 0} }, `the folder "F"`, "needs its open size"},
		{"two open inside", func(d *Dashboard) {
			f := d.Tabs[0].Items[2].Folder
			f.Items = append(f.Items,
				&Item{ID: "o1", Kind: KindFolder, Name: "One", Folder: &Folder{Open: true, Items: []*Item{}}},
				&Item{ID: "o2", Kind: KindFolder, Name: "Two", Folder: &Folder{Open: true, Items: []*Item{}}})
		}, `the folder "F"`, `more than one folder is open inside it ("One" and "Two")`},
		{"below its minimum", func(d *Dashboard) { d.Tabs[0].Items[2].Placement.W = 5 }, `the folder "F"`, "it is smaller than its contents need"},
		{"too many slides", func(d *Dashboard) {
			for range MaxSlides {
				d.Background.Images = append(d.Background.Images, "preset:switch-panel.jpg")
			}
		}, "the dashboard \"Home\"'s background", "a slideshow can hold at most 200 backgrounds; it has 202"},
	}
	rc := make([]refusalCase, len(cases))
	for i, c := range cases {
		rc[i] = refusalCase{c.name, c.edit, c.where, c.rule}
	}
	runRefusals(t, rc)
	// The folder that is too small says its sizes in the detail, not in the words.
	d := sample()
	d.Tabs[0].Items[2].Placement.W = 5
	var r *Refusal
	if err := CheckDashboard(d); !errors.As(err, &r) || !strings.Contains(r.Detail(), "5×14 cells; the least is 6×8") {
		t.Fatalf("got %v (detail %q), want the sizes in the detail", err, r.Detail())
	}
}

// Overlaps: three are named, and the rest are counted, never dropped silently (R2).
func TestOverlapsBeyondThreeAreCounted(t *testing.T) {
	d := sample()
	for i := range 4 {
		d.Tabs[1].Items = append(d.Tabs[1].Items, &Item{ID: "o" + string(rune('a'+i)), Kind: KindLink, Name: "O",
			Placement: &Placement{}, Link: &Link{URL: "https://o.example.com"}})
	}
	var r *Refusal
	if err := CheckDashboard(d); !errors.As(err, &r) {
		t.Fatalf("got %v, want a Refusal", err)
	}
	// Four tiles in one place: six overlapping pairs, three named and three counted.
	last := r.Problems[len(r.Problems)-1]
	if len(r.Problems) != 4 || last.Rule != "3 more problems like these" {
		t.Fatalf("problems: %v", r.Problems)
	}
}

// A folder stored below its minimum and saved again at that same box is kept (configdoc's Task 41
// rule: refused only when this save made it so); made smaller still, it is refused.
func TestFolderBelowMinimumKeptWhenUnchanged(t *testing.T) {
	db := created(t)
	d := sample()
	mustSave(t, db, d, 0)
	if _, err := db.Exec(`UPDATE folders SET open_w = 5 WHERE item_id = 'f'`); err != nil { // as old data might be
		t.Fatal(err)
	}
	d.Tabs[0].Items[2].Placement.W = 5
	d.Tabs[0].Items[2].Name = "F renamed"
	mustSave(t, db, d, 1)
	d.Tabs[0].Items[2].Placement.H = 7
	if _, err := SaveDashboard(bg, db, d, 2); err == nil || !strings.Contains(err.Error(), "smaller than its contents need; make it bigger (in edit mode, drag its handles, or right-click it and choose Make this folder big enough), then save again") {
		t.Fatalf("got %v, want the folder refused as too small", err)
	}
}

// A folder stored below its minimum and saved at that same box with contents that need more room (its contents
// size raised) is refused in the same words, and nothing is stored: the save made it worse (Task 32; released
// 3.1's rule, configdoc keptSmall). Saved at that box with contents that need less room (still more than the
// box), it is kept; resized to its new minimum, it saves.
func TestFolderBelowMinimumRefusedWhenMinimumRaised(t *testing.T) {
	db := created(t)
	d := sample()
	mustSave(t, db, d, 0)
	f := d.Tabs[0].Items[2]
	mw, mh := FolderMinCells(f)
	f.Folder.ContentSize = "large"
	lw, lh := FolderMinCells(f)
	f.Folder.ContentSize = "small"
	sw, sh := FolderMinCells(f)
	f.Folder.ContentSize = ""
	if lw <= mw && lh <= mh {
		t.Fatalf("Large contents need %d×%d, not more than %d×%d: the test needs a bigger minimum", lw, lh, mw, mh)
	}
	if sw > mw || sh > mh || (sw == mw && sh == mh) || sw < 2 {
		t.Fatalf("Small contents need %d×%d, not less than %d×%d: the test needs a smaller minimum", sw, sh, mw, mh)
	}
	w := sw - 1 // below both minimums, as old data might be
	if _, err := db.Exec(`UPDATE folders SET open_w = ? WHERE item_id = 'f'`, w); err != nil {
		t.Fatal(err)
	}
	f.Placement.W = w
	before := dump(t, db)
	f.Folder.ContentSize = "large"
	var r *Refusal
	_, err := SaveDashboard(bg, db, d, 1)
	if !errors.As(err, &r) || len(r.Problems) != 1 || r.Problems[0].Where != `the folder "F" on the "One" tab` ||
		r.Problems[0].Rule != "it is smaller than its contents need; make it bigger (in edit mode, drag its handles, or right-click it and choose Make this folder big enough), then save again" {
		t.Fatalf("raised minimum at the stored box: got %v, want the folder refused as too small", err)
	}
	if want := fmt.Sprintf("%d×14 cells; the least is %d×%d", w, lw, lh); r.Detail() != want {
		t.Errorf("detail %q, want %q", r.Detail(), want)
	}
	if after := dump(t, db); after != before {
		t.Errorf("the refused save changed what is stored:\n%s", after)
	}
	// Contents that need less room, at the stored box: kept.
	f.Folder.ContentSize = "small"
	mustSave(t, db, d, 1)
	// Made big enough for Large: saved.
	f.Folder.ContentSize = "large"
	f.Placement.W, f.Placement.H = lw, max(lh, f.Placement.H)
	mustSave(t, db, d, 2)
}

// The model's copy of the open-folder minimum passes the shared case file, in the wire form (the same file the
// browser's twin passes).
func TestFolderMinimumSharedCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/folder_min_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases struct {
		MinOpen []struct {
			ContentSize *string            `json:"contentSize"`
			Want        struct{ W, H int } `json:"want"`
		} `json:"minOpen"`
		Folders []struct {
			Name   string             `json:"name"`
			Folder *Item              `json:"folder"`
			Min    struct{ W, H int } `json:"min"`
		} `json:"folders"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases.MinOpen) == 0 || len(cases.Folders) == 0 {
		t.Fatal("folder_min_cases.json has no cases")
	}
	for _, c := range cases.MinOpen {
		f := &Item{Kind: KindFolder, Folder: &Folder{Items: []*Item{}}}
		if c.ContentSize != nil {
			f.Folder.ContentSize = *c.ContentSize
		}
		if w, h := FolderMinCells(f); w != c.Want.W || h != c.Want.H {
			t.Errorf("an empty folder of %v: %d×%d, want %d×%d", c.ContentSize, w, h, c.Want.W, c.Want.H)
		}
	}
	for _, c := range cases.Folders {
		if w, h := FolderMinCells(c.Folder); w != c.Min.W || h != c.Min.H {
			t.Errorf("%s: %d×%d, want %d×%d", c.Name, w, h, c.Min.W, c.Min.H)
		}
	}
	// Each case also goes THROUGH the check and the save (owner, 2026-11-28, "Kept while empty"): the
	// folder on a tab at exactly its minimum box is accepted, unless one of its folders keeps one size
	// for items that each have their own while it has items (decision 4); stored and read back, its
	// minimum is still the case's.
	db := created(t)
	var ids int
	var name func(it *Item) (refused bool)
	name = func(it *Item) bool {
		ids++
		it.ID, it.Name = fmt.Sprintf("i%d", ids), "Item"
		refused := false
		switch {
		case it.Folder != nil:
			refused = it.Folder.ItemSizing == "own" && it.Folder.ContentSize != "" && len(it.Folder.Items) > 0
			for _, k := range it.Folder.Items {
				refused = name(k) || refused
			}
		default:
			it.Link = &Link{URL: "https://x.example.com"}
		}
		return refused
	}
	for i, c := range cases.Folders {
		f := c.Folder
		f.Folder.ShowTitle = true
		refused := name(f)
		f.Placement = &Placement{W: c.Min.W, H: c.Min.H}
		d := &Dashboard{ID: fmt.Sprintf("d%d", i), Name: "D", Path: fmt.Sprintf("/d%d", i),
			Tabs: []*Tab{{ID: fmt.Sprintf("t%d", i), Name: "T", Items: []*Item{f}}}}
		tree, err := SaveDashboard(bg, db, d, 0)
		if refused {
			if err == nil || !strings.Contains(err.Error(), "its tiles are each at their own size, so it has no one contents size") {
				t.Errorf("%s: saved (%v), want refused: one size for items that each keep their own", c.Name, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: refused at its own minimum box: %v", c.Name, err)
			continue
		}
		back := tree.Dashboard.Tabs[0].Items[0]
		if w, h := FolderMinCells(back); w != c.Min.W || h != c.Min.H {
			t.Errorf("%s: stored and read back, %d×%d, want %d×%d", c.Name, w, h, c.Min.W, c.Min.H)
		}
	}
}
