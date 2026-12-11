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
	type cells struct{ X, Y, W, H float64 }
	var table struct {
		Cases []struct {
			Why   string  `json:"why"`
			Taken []cells `json:"taken"`
			W     float64 `json:"w"`
			H     float64 `json:"h"`
			Want  cells   `json:"want"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	if len(table.Cases) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range table.Cases {
		space := &freeSpace{cols: configdoc.RootColumns, budget: 1 << 30}
		for _, b := range c.Taken {
			space.add(box{b.X, b.Y, b.W, b.H})
		}
		got := space.placeCells(0, c.W, c.H)
		if want := (box{c.Want.X, c.Want.Y, c.Want.W, c.Want.H}); got != want {
			t.Errorf("%s: got %+v, want %+v", c.Why, got, want)
		}
	}
}
