package configdoc

import (
	"encoding/json"
	"os"
	"testing"
)

// pushBelowCases is testdata/push_below_cases.json, THE tab push rule shared
// with the frontend's treeOps test (ruling K).
type pushBelowCases struct {
	Columns int `json:"columns"`
	Cases   []struct {
		Name string `json:"name"`
		Kids []struct {
			ID         string `json:"id"`
			X, Y, W, H int
		} `json:"kids"`
		Mover  *string                   `json:"mover"`
		Target map[string]int            `json:"target"`
		Want   map[string]map[string]int `json:"want"`
	} `json:"cases"`
}

func TestPushAside_SharedCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/push_below_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var c pushBelowCases
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	if c.Columns != RootColumns || len(c.Cases) == 0 {
		t.Fatalf("push_below_cases.json: %d columns, %d cases", c.Columns, len(c.Cases))
	}
	for _, tc := range c.Cases {
		kids := make([]any, 0, len(tc.Kids))
		mover := -1
		before := map[string][4]int{}
		for i, k := range tc.Kids {
			kids = append(kids, Obj{"id": k.ID, "kind": "tile", "placement": Obj{"x": k.X, "y": k.Y, "w": k.W, "h": k.H}})
			before[k.ID] = [4]int{k.X, k.Y, k.W, k.H}
			if tc.Mover != nil && *tc.Mover == k.ID {
				mover = i
			}
		}
		tg := tc.Target
		pushAside(kids, mover, [4]int{tg["x"], tg["y"], tg["w"], tg["h"]})
		for _, k := range kids {
			n := k.(Obj)
			id := n["id"].(string)
			x, y, w, h, _ := intRect(n["placement"])
			got := [4]int{x, y, w, h}
			want, moves := before[id], false
			if wm, ok := tc.Want[id]; ok {
				want, moves = [4]int{wm["x"], wm["y"], wm["w"], wm["h"]}, true
			}
			if got != want {
				t.Errorf("%s: %s at %v, want %v (moves: %v)", tc.Name, id, got, want, moves)
			}
		}
	}
}
