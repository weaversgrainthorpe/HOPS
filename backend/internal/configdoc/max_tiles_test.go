package configdoc

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// maxTilesDash is a tab-level folder holding a folder f2 whose maxTiles
// is v (nil leaves it absent).
func maxTilesDash(v any) Obj {
	f := currentFolder("f1", 0, 0, 20, 14, inner(currentTile("t1", "medium", 0, 0)))
	sub := inner(currentFolder("f2", 0, 0, 0, 0))
	f["content"].(Obj)["children"] = append(f["content"].(Obj)["children"].([]any), sub)
	if v != nil {
		sub["maxTiles"] = v
	}
	return currentDash(f)
}

// 3.2 (batch D2, R4): a folder inside a folder stores the most of its own
// tiles it shows per page, cols x rows, each a whole number 1..12; absent is
// the default 4 x 3. JSON numbers decode as float64, YAML's as int.
func TestFolderMaxTiles_ValidAccepted(t *testing.T) {
	for _, v := range []any{
		nil,
		Obj{"cols": 4.0, "rows": 3.0},
		Obj{"cols": 1.0, "rows": 1.0},
		Obj{"cols": 12.0, "rows": 12.0},
		Obj{"cols": 5, "rows": 2},
	} {
		d := maxTilesDash(v)
		if err := VerifyDashboard(d); err != nil {
			t.Errorf("maxTiles %v refused: %v", v, err)
		}
		if fs := UnknownFields(d); len(fs) != 0 {
			t.Errorf("maxTiles %v named unknown: %v", v, fs)
		}
	}
}

func TestFolderMaxTiles_OtherValuesRefusedNamingFolderAndField(t *testing.T) {
	cases := []struct {
		v    any
		part string
	}{
		{Obj{"cols": 0.0, "rows": 3.0}, "maxTiles.cols"},
		{Obj{"cols": 13.0, "rows": 3.0}, "maxTiles.cols"},
		{Obj{"cols": 2.5, "rows": 3.0}, "maxTiles.cols"},
		{Obj{"cols": "4", "rows": 3.0}, "maxTiles.cols"},
		{Obj{"cols": 4.0, "rows": -1.0}, "maxTiles.rows"},
		{Obj{"cols": 4.0}, "maxTiles.rows"},
		{Obj{"cols": 4.0, "rows": 13}, "maxTiles.rows"},
		{"4x3", "maxTiles"},
		{[]any{4.0, 3.0}, "maxTiles"},
	}
	for _, c := range cases {
		err := VerifyDashboard(maxTilesDash(c.v))
		if err == nil {
			t.Errorf("maxTiles %#v accepted", c.v)
			continue
		}
		for _, part := range []string{c.part, `"f2"`} {
			if !strings.Contains(err.Error(), part) {
				t.Errorf("maxTiles %#v: %v does not mention %s", c.v, err, part)
			}
		}
	}
}

// testdata/max_tiles.json is THE maxTiles limit and default, shared with the
// frontend (types/maxTiles.test.ts): the client reads a value outside the
// limit as the default, so the two sides must agree.
func TestMaxTilesLimit_SharedWithFrontend(t *testing.T) {
	var c struct {
		Limit int `json:"limit"`
	}
	raw, err := os.ReadFile("testdata/max_tiles.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	if c.Limit != MaxTilesLimit {
		t.Fatalf("max_tiles.json limit %d, MaxTilesLimit %d", c.Limit, MaxTilesLimit)
	}
	if err := VerifyDashboard(maxTilesDash(Obj{"cols": float64(c.Limit), "rows": float64(c.Limit)})); err != nil {
		t.Errorf("the limit itself refused: %v", err)
	}
	if err := VerifyDashboard(maxTilesDash(Obj{"cols": float64(c.Limit + 1), "rows": 1.0})); err == nil {
		t.Error("one past the limit accepted")
	}
}
