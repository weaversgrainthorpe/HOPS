package store

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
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

// FolderBoxFor is configdoc.FolderBoxFor's rule on the model (its copy until phase 3.12).
func TestFolderBoxForAsConfigdoc(t *testing.T) {
	for _, c := range []struct {
		content, sizing string
		n, perRow       int
		kids            []string
	}{
		{"medium", "own", 1, 4, []string{"medium"}},
		{"medium", "own", 9, 4, []string{"medium", "large", "small"}},
		{"small", "", 30, 4, nil},
		{"large", "", 7, 2, nil},
		{"medium", "own", 200, 4, []string{"large"}},
	} {
		f := &Item{ID: "f", Kind: KindFolder, Folder: &Folder{ContentSize: c.content, ItemSizing: c.sizing}}
		kids := []any{}
		for i := 0; i < c.n; i++ {
			size := "medium"
			if len(c.kids) > 0 {
				size = c.kids[i%len(c.kids)]
			}
			f.Folder.Items = append(f.Folder.Items, &Item{ID: "k", Kind: KindLink, Size: size})
			kids = append(kids, configdoc.Obj{"kind": "tile", "size": size})
		}
		obj := configdoc.Obj{"kind": "folder", "contentSize": c.content, "content": configdoc.Obj{"children": kids}}
		if c.sizing != "" {
			obj["itemSizing"] = c.sizing
		}
		ww, wh := configdoc.FolderBoxFor(obj, c.n, configdoc.FolderWidthFor(c.content, c.perRow))
		if w, h := FolderBoxFor(f, c.n, c.perRow); w != ww || h != wh {
			t.Errorf("%+v: %d×%d, configdoc %d×%d", c, w, h, ww, wh)
		}
	}
}
