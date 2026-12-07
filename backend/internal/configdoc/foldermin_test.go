package configdoc

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

// folderMinCases is testdata/folder_min_cases.json: the old copy's own open-folder
// minimum cases, until phase 3.12 (the shared table is store/testdata/folder_min_cases.json).
type folderMinCases struct {
	MinOpen []struct {
		ContentSize any            `json:"contentSize"`
		Want        map[string]int `json:"want"`
	} `json:"minOpen"`
	Folders []struct {
		Name   string         `json:"name"`
		Folder Obj            `json:"folder"`
		Min    map[string]int `json:"min"`
	} `json:"folders"`
}

// emptyFolderMinCells is the smallest open box of an empty folder of
// contentSize: one item at that size inside the chrome (the minOpen table).
func emptyFolderMinCells(contentSize any) (w, h int) {
	return FolderMinCellsOf(Obj{"kind": "folder", "contentSize": contentSize})
}

func TestFolderMinCells_SharedCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/folder_min_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var c folderMinCases
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	if len(c.MinOpen) == 0 || len(c.Folders) == 0 {
		t.Fatal("folder_min_cases.json has no cases")
	}
	for _, tc := range c.MinOpen {
		w, h := emptyFolderMinCells(tc.ContentSize)
		if w != tc.Want["w"] || h != tc.Want["h"] {
			t.Errorf("empty folder of %v: FolderMinCellsOf = %dx%d, want %dx%d", tc.ContentSize, w, h, tc.Want["w"], tc.Want["h"])
		}
	}
	for _, tc := range c.Folders {
		w, h := FolderMinCellsOf(tc.Folder)
		if w != tc.Min["w"] || h != tc.Min["h"] {
			t.Errorf("%s: FolderMinCellsOf = %dx%d, want %dx%d", tc.Name, w, h, tc.Min["w"], tc.Min["h"])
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
			v3, _, sizes, err := MigrateV2Full(v2)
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

// A tab-level folder box below its minimum is refused on import and save,
// naming the folder and both sizes (Important 2): never stored to be clipped.
func TestVerifyDashboard_RefusesUndersizedFolderBox(t *testing.T) {
	d := Obj{
		"id": "d1", "path": "home", "revision": 1,
		"tabs": []any{Obj{"id": "t1", "name": "T", "root": Obj{"columns": RootColumns, "children": []any{
			Obj{"id": "f1", "kind": "folder", "name": "Services", "size": "medium", "contentSize": "small",
				"placement": Obj{"x": 0, "y": 0, "w": 48, "h": 6},
				"content": Obj{"children": []any{
					Obj{"id": "f2", "kind": "folder", "name": "Inner", "size": "small", "contentSize": "medium", "content": Obj{"children": []any{}}},
				}}},
		}}}},
	}
	settings := Obj{}
	for _, k := range settingsKeys {
		settings[k] = nil
	}
	d["settings"] = settings
	for name, verify := range map[string]func(Obj) error{"import": VerifyImportedDashboard, "save": VerifyDashboard} {
		err := verify(d)
		if err == nil {
			t.Fatalf("%s: undersized box accepted", name)
		}
		// Named in plain words, with no grid size (owner 2026-12-07, R4). Its minimum, Ruling E's 13 × 9 (Medium
		// contents 6 × 8 plus one inner chrome cell each way, at least the title bar's 11 across), is
		// FolderMinCellsOf's, tested on its own.
		if strings.Contains(err.Error(), "×") {
			t.Errorf("%s: %v names a grid size", name, err)
		}
		for _, part := range []string{`"Services"`, "too small for what's in it"} {
			if !strings.Contains(err.Error(), part) {
				t.Errorf("%s: %v does not name %q", name, err, part)
			}
		}
	}
	// At its minimum it is accepted.
	root := d["tabs"].([]any)[0].(Obj)["root"].(Obj)
	root["children"].([]any)[0].(Obj)["placement"] = Obj{"x": 0, "y": 0, "w": 13, "h": 9}
	if err := VerifyDashboard(d); err != nil {
		t.Fatalf("box at its minimum refused: %v", err)
	}
}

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
	v3, _, _, err := MigrateV2Full(v2)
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
