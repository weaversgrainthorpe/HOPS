package store

import (
	"encoding/json"
	"os"
	"testing"
)

// THE cells an item takes when it lands on a tab, shared with the browser's tabSpan (decision 16).
func TestTabSpanSharedCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/tab_span_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Cases []struct {
			Name string
			Item Item
			Want struct{ W, H int }
		}
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Cases) == 0 {
		t.Fatal("tab_span_cases.json has no cases")
	}
	for _, c := range file.Cases {
		w, h, ok := TabSpan(&c.Item)
		if !ok || w != c.Want.W || h != c.Want.H {
			t.Errorf("%s: %dx%d (%v), want %dx%d", c.Name, w, h, ok, c.Want.W, c.Want.H)
		}
	}
}

// A folder that must grow for what was added to it pushes what it now overlaps directly below it, and what that
// lands on below that in turn (the editor's push rule), keeping their order; never refused for room.
func TestGrowFolderHoldingPushesInACascade(t *testing.T) {
	f := &Item{ID: "f", Kind: KindFolder, Name: "Box", Folder: &Folder{Open: true, ShowTitle: true, Items: []*Item{}}}
	mw, mh := FolderMinCells(f)
	f.Placement = &Placement{X: 0, Y: 0, W: mw, H: mh}
	a := &Item{ID: "a", Kind: KindLink, Placement: &Placement{X: 0, Y: mh}, Link: &Link{URL: "https://a.example.com"}}
	b := &Item{ID: "b", Kind: KindLink, Placement: &Placement{X: 0, Y: mh + 4}, Link: &Link{URL: "https://b.example.com"}}
	tab := &Tab{ID: "t", Items: []*Item{f, a, b}}
	f.Folder.Items = append(f.Folder.Items, &Item{ID: "big", Kind: KindFolder, Name: "Big", Size: "large",
		Folder: &Folder{ContentSize: "large", ShowTitle: true, Items: []*Item{}}})
	GrowFolderHolding(tab, "big")
	nw, nh := FolderMinCells(f)
	if nh <= mh || f.Placement.W != max(mw, nw) || f.Placement.H != nh {
		t.Fatalf("the folder's box %+v, want it grown to its new minimum %d×%d (was %d×%d)", f.Placement, nw, nh, mw, mh)
	}
	if a.Placement.Y != f.Placement.H || b.Placement.Y != a.Placement.Y+4 {
		t.Fatalf("pushed: a at %d, b at %d; want a right below the folder (%d) and b right below a", a.Placement.Y, b.Placement.Y, f.Placement.H)
	}
}

// FolderBoxFor: a new folder's open box holds its items on page 1 at the reference cell, perRow of its contents size
// a row, raised to its minimum and capped at the tab's width.
func TestFolderBoxFor(t *testing.T) {
	for _, c := range []struct {
		content, sizing string
		n, perRow       int
		kids            []string
		w, h            int
	}{
		{"medium", "own", 1, 4, []string{"medium"}, 18, 8},
		{"medium", "own", 9, 4, []string{"medium", "large", "small"}, 18, 15},
		{"small", "", 30, 4, nil, 10, 19},
		{"large", "", 7, 2, nil, 18, 35},
		{"medium", "own", 200, 4, []string{"large"}, 18, 203},
	} {
		f := &Item{ID: "f", Kind: KindFolder, Folder: &Folder{ContentSize: c.content, ItemSizing: c.sizing}}
		for i := 0; i < c.n; i++ {
			size := "medium"
			if len(c.kids) > 0 {
				size = c.kids[i%len(c.kids)]
			}
			f.Folder.Items = append(f.Folder.Items, &Item{ID: "k", Kind: KindLink, Size: size})
		}
		if w, h := FolderBoxFor(f, c.n, c.perRow); w != c.w || h != c.h {
			t.Errorf("%+v: %d×%d, want %d×%d", c, w, h, c.w, c.h)
		}
	}
}
