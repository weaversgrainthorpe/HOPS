package configdoc

import (
	"strings"
	"testing"
)

func TestSizeSpan_FiveSizes(t *testing.T) {
	for in, want := range map[any]int{"small": 2, "smallplus": 3, "medium": 4, "mediumplus": 6, "large": 8, nil: 4, "": 4} {
		if got, ok := SizeSpan(in); !ok || got != want {
			t.Errorf("SizeSpan(%v) = %d,%v want %d", in, got, ok, want)
		}
	}
	for _, bad := range []any{"huge", "Medium", "custom", 3.0} {
		if _, ok := SizeSpan(bad); ok {
			t.Errorf("SizeSpan(%v) accepted", bad)
		}
	}
	want := []string{"small", "smallplus", "medium", "mediumplus", "large"}
	if strings.Join(ItemSizes, ",") != strings.Join(want, ",") {
		t.Errorf("ItemSizes = %v, want %v", ItemSizes, want)
	}
}

func TestVerify_RefusesUnknownSize(t *testing.T) {
	d := currentDash(currentTile("m", "medium", 0, 0))
	rootKids(d)[0].(Obj)["size"] = "huge"
	err := VerifyDashboard(d)
	wantProblem(t, err, `"small"`, `"smallplus"`, `"medium"`, `"mediumplus"`, `"large"`)
	// A folder's size and contentSize name all five too.
	d = currentDash(currentFolder("f", 0, 0, 8, 12))
	rootKids(d)[0].(Obj)["contentSize"] = "huge"
	wantProblem(t, VerifyDashboard(d), "contentSize", `"mediumplus"`)
}

func TestVerify_TabTileSpanIsSize(t *testing.T) {
	d := currentDash(currentTile("a", "smallplus", 0, 0))
	if err := VerifyDashboard(d); err != nil {
		t.Fatal(err)
	}
	if w := rootKids(d)[0].(Obj)["placement"].(Obj); w["w"] != 3 || w["h"] != 3 {
		t.Fatalf("smallplus placement = %v, want 3x3", w)
	}
	rootKids(d)[0].(Obj)["placement"] = Obj{"x": 0, "y": 0, "w": 2, "h": 2}
	wantProblem(t, VerifyDashboard(d), "isn't the square its size", `"smallplus"`)
}

func TestRootColumns_Is48(t *testing.T) {
	if RootColumns != 48 || LayoutVersion != 3 || ReferenceCellPx != 38 || MinGridCellPx != 16 {
		t.Fatalf("RootColumns %d, LayoutVersion %d, ReferenceCellPx %d, MinGridCellPx %d", RootColumns, LayoutVersion, ReferenceCellPx, MinGridCellPx)
	}
}

func TestFolderMin_Table48(t *testing.T) {
	// The shared JSON is run by TestFolderMinCells_SharedCases; this pins the
	// five values from the spec so a wrong JSON cannot hide a wrong formula.
	for size, want := range map[string][2]int{"small": {4, 6}, "smallplus": {5, 7}, "medium": {6, 8}, "mediumplus": {8, 10}, "large": {10, 12}} {
		if w, h := emptyFolderMinCells(size); w != want[0] || h != want[1] {
			t.Errorf("emptyFolderMinCells(%s) = %dx%d, want %dx%d", size, w, h, want[0], want[1])
		}
	}
	TestFolderMinCells_SharedCases(t)
}

// Every 3.1 box for its contents size (Small 4x6, Medium 6x8, Large 10x12),
// doubled, still passes.
func TestFolderMin_DoubledV31BoxesStillValid(t *testing.T) {
	boxes := map[string][2]int{"small": {4, 6}, "medium": {6, 8}, "large": {10, 12}}
	for cs, b := range boxes {
		w, h := b[0]*2, b[1]*2
		d := currentDash(currentFolder("f", 0, 0, w, h, inner(currentTile("a", "small", 0, 0))))
		rootKids(d)[0].(Obj)["contentSize"] = cs
		if err := VerifyDashboard(d); err != nil {
			t.Errorf("contentSize %s box %dx%d: %v", cs, w, h, err)
		}
		// 3.1's minimum widths (2, 3, 5) doubled are exactly the new minimum widths.
		if mw, _ := emptyFolderMinCells(cs); mw != map[string]int{"small": 4, "medium": 6, "large": 10}[cs] {
			t.Errorf("min width for %s = %d", cs, mw)
		}
	}
}
