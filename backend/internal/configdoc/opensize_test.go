package configdoc

import "testing"

func openSizeDash(openSize any, onTab bool) Obj {
	sub := inner(currentFolder("sub", 0, 0, 0, 0, inner(currentTile("b", "small", 0, 0))))
	if openSize != nil {
		sub["openSize"] = openSize
	}
	f := currentFolder("f", 0, 0, 13, 12, sub)
	if onTab {
		f = currentFolder("f", 0, 0, 12, 12, inner(currentTile("b", "small", 0, 0)))
		f["openSize"] = openSize
	}
	return currentDash(f)
}

// openSize (work-3.2b's stored inner-folder open size) is retired: an inner
// folder opens to its automatic shape, and the verifier no longer checks it.
func TestOpenSize_NotChecked(t *testing.T) {
	for _, onTab := range []bool{false, true} {
		d := openSizeDash(Obj{"rows": 2, "cols": 2}, onTab)
		if err := VerifyDashboard(d); err != nil {
			t.Errorf("onTab=%v: the verifier no longer checks openSize, got %v", onTab, err)
		}
	}
}
