package configdoc

import "testing"

func openSizeDash(openSize any, onTab bool) Obj {
	sub := inner(currentFolder("sub", 0, 0, 0, 0, inner(currentTile("b", "small", 0, 0))))
	if openSize != nil {
		sub["openSize"] = openSize
	}
	f := currentFolder("f", 0, 0, 12, 12, sub)
	if onTab {
		f = currentFolder("f", 0, 0, 12, 12, inner(currentTile("b", "small", 0, 0)))
		f["openSize"] = openSize
	}
	return currentDash(f)
}

func TestOpenSize_AcceptsInsideFolder(t *testing.T) {
	for _, os := range []Obj{{"rows": 1, "cols": 1}, {"rows": 3, "cols": 4}, {"rows": 48, "cols": 48}, {"rows": 2.0, "cols": 2.0}} {
		if err := VerifyDashboard(openSizeDash(os, false)); err != nil {
			t.Errorf("%v: %v", os, err)
		}
	}
}

func TestOpenSize_RefusedOnTab(t *testing.T) {
	wantProblem(t, VerifyDashboard(openSizeDash(Obj{"rows": 3, "cols": 3}, true)),
		"has an openSize on a tab, want none (its placement is its open size)")
}

func TestOpenSize_RefusesBad(t *testing.T) {
	for name, os := range map[string]any{
		"zero rows":    Obj{"rows": 0, "cols": 2},
		"49 cols":      Obj{"rows": 2, "cols": 49},
		"fractional":   Obj{"rows": 1.5, "cols": 2},
		"string":       Obj{"rows": "2", "cols": 2},
		"missing rows": Obj{"cols": 2},
		"missing cols": Obj{"rows": 2},
		"not object":   "big",
	} {
		t.Run(name, func(t *testing.T) {
			wantProblem(t, VerifyDashboard(openSizeDash(os, false)), "openSize")
		})
	}
}

func TestOneOpen_TwoExpandedSiblingsRefused(t *testing.T) {
	mk := func(a, b string) Obj {
		s1 := inner(currentFolder("s1", 0, 0, 0, 0, inner(currentTile("x", "small", 0, 0))))
		s2 := inner(currentFolder("s2", 0, 0, 0, 0, inner(currentTile("y", "small", 0, 0))))
		s1["display"], s2["display"] = a, b
		return currentDash(currentFolder("f", 0, 0, 12, 12, s1, s2))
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
		return currentDash(currentFolder("f", 0, 0, 12, 12, s1, s2))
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

func TestKnownFields_OpenSize(t *testing.T) {
	if !containsString(FolderFields, "openSize") {
		t.Error("FolderFields lacks openSize")
	}
	if got := KnownFields()["openSize"]; len(got) != 2 || got[0] != "cols" || got[1] != "rows" {
		t.Errorf("openSize fields = %v, want [cols rows]", got)
	}
	d := openSizeDash(Obj{"rows": 2, "cols": 2, "bogus": 1}, false)
	var found bool
	for _, u := range UnknownFields(d) {
		if u.Path == "tabs[0].root.children[0].content.children[0].openSize.bogus" {
			found = true
		}
	}
	if !found {
		t.Errorf("unknown openSize key not named: %v", UnknownFields(d))
	}
}
