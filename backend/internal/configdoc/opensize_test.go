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
// folder opens to its automatic shape. It is now an unknown field like any
// other — named, never validated as a field, and no longer a known level.
func TestOpenSize_NowUnknown(t *testing.T) {
	if containsString(FolderFields, "openSize") {
		t.Error("FolderFields still lists openSize")
	}
	if _, has := KnownFields()["openSize"]; has {
		t.Error("KnownFields still has an openSize level")
	}
	for _, onTab := range []bool{false, true} {
		d := openSizeDash(Obj{"rows": 2, "cols": 2}, onTab)
		if err := VerifyDashboard(d); err != nil {
			t.Errorf("onTab=%v: the verifier no longer checks openSize, got %v", onTab, err)
		}
		want := "tabs[0].root.children[0].content.children[0].openSize"
		if onTab {
			want = "tabs[0].root.children[0].openSize"
		}
		found := false
		for _, u := range UnknownFields(d) {
			if u.Path == want {
				found = true
			}
		}
		if !found {
			t.Errorf("onTab=%v: openSize not named as unknown at %s: %v", onTab, want, UnknownFields(d))
		}
		if n := RemoveUnknownFields(d); n != 1 {
			t.Errorf("onTab=%v: removed %d unknown fields, want 1 (openSize)", onTab, n)
		}
	}
}

func TestOneOpen_TwoExpandedSiblingsRefused(t *testing.T) {
	mk := func(a, b string) Obj {
		s1 := inner(currentFolder("s1", 0, 0, 0, 0, inner(currentTile("x", "small", 0, 0))))
		s2 := inner(currentFolder("s2", 0, 0, 0, 0, inner(currentTile("y", "small", 0, 0))))
		s1["display"], s2["display"] = a, b
		return currentDash(currentFolder("f", 0, 0, 13, 12, s1, s2))
	}
	wantProblem(t, VerifyDashboard(mk("expanded", "expanded")),
		`folder "f" has more than one folder open inside it ("s1" and "s2"); only one can be open`)
	if err := VerifyDashboard(mk("expanded", "collapsed")); err != nil {
		t.Errorf("one open: %v", err)
	}
	// A tab may hold any number of expanded boxes.
	d := currentDash(currentFolder("a", 0, 0, 12, 12, inner(currentTile("x", "small", 0, 0))),
		currentFolder("b", 12, 0, 12, 12, inner(currentTile("y", "small", 0, 0))))
	if err := VerifyDashboard(d); err != nil {
		t.Errorf("two expanded on a tab: %v", err)
	}
}

func TestOneOpen_DisplayMissingCountsAsOpen(t *testing.T) {
	mk := func(a, b any) Obj {
		s1 := inner(currentFolder("s1", 0, 0, 0, 0, inner(currentTile("x", "small", 0, 0))))
		s2 := inner(currentFolder("s2", 0, 0, 0, 0, inner(currentTile("y", "small", 0, 0))))
		set := func(n Obj, d any) {
			if d == nil {
				delete(n, "display")
			} else {
				n["display"] = d
			}
		}
		set(s1, a)
		set(s2, b)
		return currentDash(currentFolder("f", 0, 0, 13, 12, s1, s2))
	}
	wantProblem(t, VerifyDashboard(mk(nil, nil)), "more than one folder open")
	wantProblem(t, VerifyDashboard(mk(nil, "expanded")), "more than one folder open")
	if err := VerifyDashboard(mk(nil, "collapsed")); err != nil {
		t.Errorf("one open: %v", err)
	}
	wantProblem(t, VerifyDashboard(mk("open", "collapsed")), `display is "open"`, `"s1"`)
	// Tab level: several open boxes, some with no display, stay fine.
	a := currentFolder("a", 0, 0, 12, 12, inner(currentTile("x", "small", 0, 0)))
	b := currentFolder("b", 12, 0, 12, 12, inner(currentTile("y", "small", 0, 0)))
	delete(b, "display")
	if err := VerifyDashboard(currentDash(a, b)); err != nil {
		t.Errorf("tab level: %v", err)
	}
}
