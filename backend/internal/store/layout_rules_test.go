package store

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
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
		{"below its minimum", func(d *Dashboard) { d.Tabs[0].Items[2].Placement.W = 5 }, `the folder "F"`, "it is too small for what's in it"},
		{"too many slides", func(d *Dashboard) {
			for range MaxSlides {
				d.Background.Images = append(d.Background.Images, "preset:x.jpg")
			}
		}, "the dashboard \"Home\"'s background", "at most 200 pictures"},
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
	if _, err := SaveDashboard(bg, db, d, 2); err == nil || !strings.Contains(err.Error(), "too small for what's in it") {
		t.Fatalf("got %v, want the folder refused as too small", err)
	}
}

// The model's copy of the open-folder minimum passes configdoc's shared case file (the same file the
// browser's twin and configdoc's copy pass).
func TestFolderMinimumSharedCases(t *testing.T) {
	raw, err := os.ReadFile("../configdoc/testdata/folder_min_cases.json")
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
			Folder configdoc.Obj      `json:"folder"`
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
	var toModel func(o configdoc.Obj) *Item
	toModel = func(o configdoc.Obj) *Item {
		s, _ := o["size"].(string)
		it := &Item{Kind: KindLink, Size: s, Link: &Link{}}
		if o["kind"] == "folder" {
			cs, _ := o["contentSize"].(string)
			sz, _ := o["itemSizing"].(string)
			it = &Item{Kind: KindFolder, Size: s, Folder: &Folder{ContentSize: cs, ItemSizing: sz, Items: []*Item{}}}
			content, _ := o["content"].(configdoc.Obj)
			kids, _ := content["children"].([]any)
			for _, k := range kids {
				km, _ := k.(configdoc.Obj)
				it.Folder.Items = append(it.Folder.Items, toModel(km))
			}
		}
		return it
	}
	for _, c := range cases.Folders {
		if w, h := FolderMinCells(toModel(c.Folder)); w != c.Min.W || h != c.Min.H {
			t.Errorf("%s: %d×%d, want %d×%d", c.Name, w, h, c.Min.W, c.Min.H)
		}
	}
}
