package configdoc

import (
	"fmt"
	"testing"
)

// emptyFolderMinCells is the smallest open box of an empty folder of
// contentSize: one item at that size inside the chrome.
func emptyFolderMinCells(contentSize any) (w, h int) {
	return FolderMinCellsOf(Obj{"kind": "folder", "contentSize": contentSize})
}

// FolderMinCellsOf reads an older file's folder into the one minimum rule (whose cases are
// store/testdata/folder_min_cases.json, run by store.FolderMinCells and the browser). These are the
// shapes only a document can hold: content that is not an object, a size that is not text, a folder
// inside with no content object.
func TestFolderMinCellsOf_DocumentShapes(t *testing.T) {
	for _, c := range []struct {
		name   string
		folder Obj
		w, h   int
	}{
		{"malformed content is no children", Obj{"kind": "folder", "contentSize": "small", "content": Obj{"children": "nope"}}, 4, 6},
		{"content not an object is no children", Obj{"kind": "folder", "contentSize": "small", "content": "nope"}, 4, 6},
		{"a contents size that is not text is Medium", Obj{"kind": "folder", "contentSize": 3}, 6, 8},
		{"an item size that is not text is Medium", Obj{"kind": "folder", "itemSizing": "own", "contentSize": "small",
			"content": Obj{"children": []any{Obj{"kind": "link", "size": 8}}}}, 6, 8},
		{"a folder inside with no content object counts as an item", Obj{"kind": "folder", "contentSize": "small",
			"content": Obj{"children": []any{Obj{"kind": "folder", "contentSize": "large"}}}}, 4, 6},
		{"a folder inside is read in", Obj{"kind": "folder", "contentSize": "small",
			"content": Obj{"children": []any{Obj{"kind": "folder", "contentSize": "large", "content": Obj{"children": []any{}}}}}}, 13, 13},
	} {
		if w, h := FolderMinCellsOf(c.folder); w != c.w || h != c.h {
			t.Errorf("%s: FolderMinCellsOf = %dx%d, want %dx%d", c.name, w, h, c.w, c.h)
		}
	}
}

// itemsPerRow is how many items of span cells fit across a w-cell open box
// at the reference cell: the content width less the padding.
func itemsPerRow(w, span int) int {
	return (w*ReferenceCellPx - FolderPadPx) / (span * ReferenceCellPx)
}

// Every folder the v2 converter writes from the real exports is at least its
// minimum, and holds all its v2 entries on page 1 (no page bar) at the
// reference cell (narrower grids grow it on screen).
func TestConvert_RealFoldersMeetMinimumAndFitPageOne(t *testing.T) {
	for _, f := range []string{"testdata/real_weavers.json", "testdata/real_sample.json"} {
		t.Run(f, func(t *testing.T) {
			v2 := realV2(t, f)
			v3, _, sizes, err := migrateV2Full(v2)
			if err != nil {
				t.Fatal(err)
			}
			if err := VerifyMigrationFull(v2, v3, nil, sizes); err != nil {
				t.Fatal(err)
			}
			n := 0
			Walk(v3, func(_, _ Obj, path []Obj, node Obj) bool {
				if node["kind"] != "folder" || len(path) != 0 {
					return true
				}
				n++
				p := node["placement"].(Obj)
				w, h := int(toNum(p["w"])), int(toNum(p["h"]))
				mw, mh := FolderMinCellsOf(node)
				if w < mw || h < mh {
					t.Errorf("folder %v box %dx%d is below its minimum %dx%d", node["id"], w, h, mw, mh)
				}
				span, _ := SizeSpan(node["contentSize"])
				kids, _ := node["content"].(Obj)["children"].([]any)
				perRow := itemsPerRow(w, span)
				rows := (h*ReferenceCellPx - FolderTitlePx - FolderTabPx - FolderPadPx) / (span * ReferenceCellPx)
				if perRow*rows < len(kids) {
					t.Errorf("folder %v box %dx%d holds %d×%d items on page 1, want all %d", node["id"], w, h, perRow, rows, len(kids))
				}
				return true
			})
			if n == 0 {
				t.Fatal("no tab-level folders converted")
			}
		})
	}
}

func toNum(x any) float64 { f, _ := numberValue(x); return f }

// Rule 2 (synthetic, the prod shape): an 11-entry full-width v2 group
// and a one-entry one convert to 24×4 — one Medium row at the 77 px reference
// cell, all on page 1 with no page bar — never the old 6 rows.
func TestConvert_FullWidthGroupsSizedAtReference(t *testing.T) {
	entries := func(n int) []any {
		var out []any
		for i := 0; i < n; i++ {
			out = append(out, Obj{"id": fmt.Sprintf("e%d-%d", n, i), "name": "S", "url": "http://s.example.lan"})
		}
		return out
	}
	v2 := Obj{"dashboards": []any{Obj{"id": "d", "name": "D", "path": "/d", "tabs": []any{Obj{
		"id": "t", "name": "T", "groups": []any{
			Obj{"id": "g11", "name": "Eleven", "width": "full", "entries": entries(11)},
			Obj{"id": "g1", "name": "One", "width": "full", "entries": entries(1)},
		}}}}}}
	v3, _, _, err := migrateV2Full(v2)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Obj{}
	Walk(v3, func(_, _ Obj, path []Obj, node Obj) bool {
		if node["kind"] == "folder" && len(path) == 0 {
			got[node["id"].(string)] = node["placement"].(Obj)
		}
		return true
	})
	for _, id := range []string{"g11", "g1"} {
		p := got[id]
		w, h := int(toNum(p["w"])), int(toNum(p["h"]))
		if w != 48 || h != 8 {
			t.Errorf("%s: box %d×%d, want 48×8 (3.1's 24×4 doubled)", id, w, h)
		}
		if perRow := itemsPerRow(w, 2); perRow < 11 {
			t.Errorf("%s: %d a row at the reference cell, want 11 (all on page 1)", id, perRow)
		}
	}
}
