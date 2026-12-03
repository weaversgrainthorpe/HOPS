package api

import "testing"

// Task 31: the server names copies to another dashboard by the editor's rule (copyName.ts).

func TestCopyName(t *testing.T) {
	set := func(names ...string) map[string]bool {
		m := map[string]bool{}
		for _, n := range names {
			m[n] = true
		}
		return m
	}
	cases := []struct {
		name   string
		taken  map[string]bool
		always bool
		want   string
	}{
		{"Router", set("NAS"), false, "Router"},
		{"Router", set("Router"), false, "Router (Copy)"},
		{"Router", set("Router", "Router (Copy)"), false, "Router (Copy 2)"},
		{"Router (Copy)", set("Router (Copy)"), false, "Router (Copy 2)"},
		{"Router (Copy)", set("Router", "Router (Copy)"), true, "Router (Copy 2)"},
		{"Router", set("Router"), true, "Router (Copy)"},
		{"Router", set(), true, "Router (Copy)"},
		{"", set(""), false, ""},
	}
	for _, c := range cases {
		if got := copyName(c.name, c.taken, c.always); got != c.want {
			t.Errorf("copyName(%q, %v, %v) = %q, want %q", c.name, c.taken, c.always, got, c.want)
		}
	}
}

// The final review's I1: the namer reads the place's names once and adds each copy's name as it
// goes, so later copies in the same transfer still see earlier ones, and kinds stay apart.
func TestCopyNamer_SeesEarlierCopiesAndKeepsKindsApart(t *testing.T) {
	namer := newNamesCopyNamer(true)
	namer.addName("tile", "Router")
	namer.addName("folder", "Media")
	for _, c := range []struct{ kind, name, want string }{
		{"tile", "Router", "Router (Copy)"},
		{"tile", "Router", "Router (Copy 2)"},
		{"folder", "Router", "Router"}, // a folder doesn't clash with a tile
		{"tile", "Media", "Media"},     // nor a tile with a folder
	} {
		if got := namer.nameFor(c.kind, c.name); got != c.want {
			t.Errorf("%s %q: got %q, want %q", c.kind, c.name, got, c.want)
		}
	}
	tabs := newNamesCopyNamer(false)
	tabs.addName("", "Main")
	if t1, t2 := tabs.nameFor("", "Main"), tabs.nameFor("", "Main"); t1 != "Main (Copy)" || t2 != "Main (Copy 2)" {
		t.Errorf("tabs: got %q, %q", t1, t2)
	}
}
