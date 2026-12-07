package configdoc

import (
	"strings"
	"testing"
)

// itemSizingDash is a tab-level folder (or, nested, a folder inside it) with
// itemSizing v; nil leaves the field absent.
func itemSizingDash(v any, nested bool) Obj {
	f := currentFolder("f1", 0, 0, 14, 14, inner(currentTile("t1", "medium", 0, 0)))
	target := f
	if nested {
		sub := inner(currentFolder("f2", 0, 0, 0, 0))
		f["content"].(Obj)["children"] = append(f["content"].(Obj)["children"].([]any), sub)
		target = sub
	}
	if v != nil {
		target["itemSizing"] = v
	}
	return currentDash(f)
}

func TestFolderItemSizing_OwnOneAndAbsentAccepted(t *testing.T) {
	if !containsString(FolderFields, "itemSizing") {
		t.Error("FolderFields lacks itemSizing")
	}
	for _, nested := range []bool{false, true} {
		for _, v := range []any{nil, "one", "own"} {
			d := itemSizingDash(v, nested)
			if err := VerifyDashboard(d); err != nil {
				t.Errorf("nested=%v itemSizing %s refused: %v", nested, describeMinimisedIcon(v), err)
			}
			if fs := UnknownFields(d); len(fs) != 0 {
				t.Errorf("nested=%v itemSizing %s named unknown: %v", nested, describeMinimisedIcon(v), fs)
			}
		}
	}
}

func TestFolderItemSizing_OtherValuesRefused(t *testing.T) {
	for _, nested := range []bool{false, true} {
		for _, bad := range []any{"each", "", 1.0, true, "<b>"} {
			err := VerifyDashboard(itemSizingDash(bad, nested))
			if err == nil {
				t.Errorf("nested=%v itemSizing %#v accepted", nested, bad)
				continue
			}
			for _, part := range []string{"itemSizing", `"one" or "own"`} {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("%v does not mention %q", err, part)
				}
			}
		}
	}
}

func TestFolderMinimisedIcon_Contents9Accepted(t *testing.T) {
	for _, nested := range []bool{false, true} {
		if err := VerifyDashboard(minimisedIconDash("contents9", nested)); err != nil {
			t.Errorf("nested=%v minimisedIcon contents9 refused: %v", nested, err)
		}
	}
	err := VerifyDashboard(minimisedIconDash("contents16", false))
	if err == nil || !strings.Contains(err.Error(), `"contents", "contents9" or "own"`) {
		t.Errorf("contents16: %v, want a refusal naming the three values", err)
	}
}

// An own-size folder's minimum counts its largest item: a box too small for its
// Large tile is refused (the client grows it first), a one-size one is not.
func TestFolderItemSizing_OwnMinimumCountsLargestItem(t *testing.T) {
	mk := func(sizing string) Obj {
		f := currentFolder("f1", 0, 0, 10, 8, inner(currentTile("t1", "large", 0, 0)))
		f["itemSizing"] = sizing
		return currentDash(f)
	}
	if err := VerifyDashboard(mk("one")); err != nil {
		t.Errorf("one size, 10x8 with a Large tile: %v", err)
	}
	wantProblem(t, VerifyDashboard(mk("own")), "is too small for what's in it.")
}
