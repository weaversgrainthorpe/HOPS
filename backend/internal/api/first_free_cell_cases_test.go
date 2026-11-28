package api

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// testdata/first_free_cell_cases.json is THE first-free-place rule's shared cases: the browser's
// copy (frontend/src/lib/editor/treeOps.ts firstFreeCell) runs the same file (decision 16).
func TestFreeSpacePlace_SharedCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/first_free_cell_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	type box struct{ X, Y, W, H float64 }
	var table struct {
		Cases []struct {
			Why   string  `json:"why"`
			Taken []box   `json:"taken"`
			W     float64 `json:"w"`
			H     float64 `json:"h"`
			Want  box     `json:"want"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	if len(table.Cases) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range table.Cases {
		kids := []any{}
		for _, b := range c.Taken {
			kids = append(kids, configdoc.Obj{"kind": "tile", "placement": configdoc.Obj{"x": b.X, "y": b.Y, "w": b.W, "h": b.H}})
		}
		got := newFreeSpace(configdoc.Obj{"children": kids}, 1<<30).place(c.W, c.H, configdoc.Obj{})
		want := configdoc.Obj{"x": c.Want.X, "y": c.Want.Y, "w": c.Want.W, "h": c.Want.H}
		for _, k := range []string{"x", "y", "w", "h"} {
			if got[k] != want[k] {
				t.Errorf("%s: got %v, want %v", c.Why, got, want)
				break
			}
		}
	}
}
