package configdoc

import "testing"

// A tab-level folder below its minimum — counted with its nested folders'
// contents size — is grown, its overlapped neighbour pushed aside, and the
// growth reported. A folder already big enough is untouched.
func TestGrowFolderMinimums_NestedAndPush(t *testing.T) {
	d := Obj{"id": "d1", "tabs": []any{Obj{"id": "t1", "root": Obj{"columns": RootColumns, "children": []any{
		Obj{"id": "f1", "kind": "folder", "name": "Media", "contentSize": "small",
			"placement": Obj{"x": 22, "y": 0, "w": 2, "h": 5, "z": 3},
			"content": Obj{"children": []any{
				Obj{"id": "f2", "kind": "folder", "name": "Inner", "contentSize": "large", "content": Obj{"children": []any{}}},
			}}},
		Obj{"id": "n1", "kind": "tile", "placement": Obj{"x": 20, "y": 6, "w": 2, "h": 2}},
		Obj{"id": "ok", "kind": "folder", "name": "Fine", "contentSize": "small", "placement": Obj{"x": 0, "y": 0, "w": 4, "h": 6}},
	}}}}}
	g := GrowFolderMinimums(d)
	// Large contents inside, plus one inner chrome cell each way (ruling E); its bar (11 cells)
	// is narrower than Large's 8 plus one, so it does not count here.
	mw, mh := FolderMinCellsOf(d["tabs"].([]any)[0].(Obj)["root"].(Obj)["children"].([]any)[0].(Obj))
	if lw, lh := emptyFolderMinCells("large"); mw != max(lw+1, InnerBarMinCells+MinWidthPadCells) || mh != lh+1 {
		t.Fatalf("min %d×%d, want Large's %d×%d plus one cell each way", mw, mh, lw, lh)
	}
	if len(g) != 1 || g[0].FolderID != "f1" || g[0].NewW != mw || g[0].NewH != mh || g[0].OldW != 2 || g[0].OldH != 5 {
		t.Fatalf("growth %+v, want f1 2×5 → %d×%d", g, mw, mh)
	}
	kids := d["tabs"].([]any)[0].(Obj)["root"].(Obj)["children"].([]any)
	fx, fy, fw, fh, _ := intRect(kids[0].(Obj)["placement"])
	if fw != mw || fh != mh || fx+fw > RootColumns || fy != 0 {
		t.Errorf("grown box %d,%d %d×%d", fx, fy, fw, fh)
	}
	if kids[0].(Obj)["placement"].(Obj)["z"] != 3 {
		t.Error("z dropped")
	}
	nx, ny, nw, nh, _ := intRect(kids[1].(Obj)["placement"])
	if rectsOverlap([4]int{fx, fy, fw, fh}, [4]int{nx, ny, nw, nh}) {
		t.Errorf("neighbour %d,%d still overlaps", nx, ny)
	}
	if len(g[0].Moved) != 0 {
		t.Errorf("moved %+v, want nothing (n1 was clear of the grown box)", g[0].Moved)
	}
	if p := kids[2].(Obj)["placement"].(Obj); p["w"] != 4 || p["h"] != 6 {
		t.Errorf("a big-enough folder changed: %v", p)
	}
}

// The widest minimum a folder can have, Large inside Large as deep as HOPS allows (BoundCrossed refuses a deeper one before
// any upgrade), fits a tab: growing never meets one wider (A17-7).
func TestTheWidestFolderMinimumFitsATab(t *testing.T) {
	f := Obj{"kind": "folder", "contentSize": "large", "content": Obj{"children": []any{}}}
	for range MaxNestingDepth - 1 {
		f = Obj{"kind": "folder", "contentSize": "large", "content": Obj{"children": []any{f}}}
	}
	if w, _ := FolderMinCellsOf(f); w > RootColumns {
		t.Errorf("the widest minimum is %d columns, more than a tab's %d", w, RootColumns)
	}
}

// Each neighbour a growth pushes down is reported with its name and new place, in the tab's order, so the
// upgrade names it (never moved without being listed); one left where it was is not.
func TestGrowFolderMinimums_ReportsWhatMoved(t *testing.T) {
	kids := []any{
		Obj{"id": "f", "kind": "folder", "name": "Tight", "contentSize": "medium", "placement": Obj{"x": 0.0, "y": 0.0, "w": 6.0, "h": 8.0},
			"content": Obj{"children": []any{
				Obj{"id": "sub", "kind": "folder", "name": "Sub", "contentSize": "medium", "content": Obj{"children": []any{}}},
			}}},
		Obj{"id": "beside", "kind": "tile", "name": "Beside", "placement": Obj{"x": 6.0, "y": 0.0, "w": 4.0, "h": 4.0}},
		Obj{"id": "below", "kind": "tile", "name": "Below", "placement": Obj{"x": 0.0, "y": 8.0, "w": 4.0, "h": 4.0}},
		Obj{"id": "far", "kind": "tile", "name": "Far", "placement": Obj{"x": 40.0, "y": 0.0, "w": 4.0, "h": 4.0}},
	}
	g := GrowFolderMinimums(Obj{"id": "d", "tabs": []any{Obj{"id": "t", "root": Obj{"columns": RootColumns, "children": kids}}}})
	if len(g) != 1 {
		t.Fatalf("growth %+v, want one", g)
	}
	want := []MovedItem{{ID: "beside", Name: "Beside", Kind: "link", X: 6, Y: g[0].NewH}, {ID: "below", Name: "Below", Kind: "link", X: 0, Y: g[0].NewH}}
	if len(g[0].Moved) != len(want) || g[0].Moved[0] != want[0] || g[0].Moved[1] != want[1] {
		t.Fatalf("moved %+v, want %+v", g[0].Moved, want)
	}
}

// Review 3.6c list fixes, M3: what moved is named by the kind of item it is, worked out as the converter does from
// "kind" and "type" (a note and a remote script tile are stored as "kind": "tile"): a folder, a note, a remote script
// tile, a link.
func TestGrowFolderMinimums_NamesEachMovedItemsKind(t *testing.T) {
	kids := []any{
		Obj{"id": "f", "kind": "folder", "name": "Tight", "contentSize": "medium", "placement": Obj{"x": 0.0, "y": 0.0, "w": 6.0, "h": 8.0},
			"content": Obj{"children": []any{
				Obj{"id": "sub", "kind": "folder", "name": "Sub", "contentSize": "medium", "content": Obj{"children": []any{}}},
			}}},
		Obj{"id": "n", "kind": "tile", "type": "note", "name": "Shopping", "placement": Obj{"x": 6.0, "y": 0.0, "w": 2.0, "h": 2.0}},
		Obj{"id": "s", "kind": "tile", "type": "sshScript", "name": "Back up", "placement": Obj{"x": 8.0, "y": 0.0, "w": 2.0, "h": 2.0}},
		Obj{"id": "l", "kind": "tile", "type": "link", "name": "Router", "placement": Obj{"x": 0.0, "y": 8.0, "w": 2.0, "h": 2.0}},
		Obj{"id": "g", "kind": "folder", "name": "Printers", "contentSize": "medium", "placement": Obj{"x": 2.0, "y": 8.0, "w": 6.0, "h": 8.0},
			"content": Obj{"children": []any{}}},
	}
	g := GrowFolderMinimums(Obj{"id": "d", "tabs": []any{Obj{"id": "t", "root": Obj{"columns": RootColumns, "children": kids}}}})
	if len(g) != 1 {
		t.Fatalf("growth %+v, want one", g)
	}
	got := map[string]string{}
	for _, m := range g[0].Moved {
		got[m.ID] = m.Kind
	}
	want := map[string]string{"n": "note", "s": "script", "l": "link", "g": "folder"}
	for id, k := range want {
		if got[id] != k {
			t.Errorf("moved %s is %q, want %q (all: %v)", id, got[id], k, got)
		}
	}
}

// ItemKindOf is the one rule for an item's kind (the converter's too).
func TestItemKindOf(t *testing.T) {
	for _, tc := range []struct {
		n    Obj
		want string
	}{
		{Obj{"kind": "folder"}, "folder"}, {Obj{"kind": "tile", "type": "note"}, "note"},
		{Obj{"kind": "tile", "type": "sshScript"}, "script"}, {Obj{"kind": "tile", "type": "link"}, "link"},
		{Obj{"kind": "tile"}, "link"},
	} {
		if got := ItemKindOf(tc.n); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.n, got, tc.want)
		}
	}
}
