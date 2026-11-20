package api

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Task 108: a wide note moved to another tab by the server (Move or copy to…) keeps its own box, as a
// folder does; every other tile takes its size's square, and a note with no placement (out of a folder)
// its square too.
func TestTabSpan_WideNoteKeepsItsBox(t *testing.T) {
	note := func(p configdoc.Obj) configdoc.Obj {
		n := configdoc.Obj{"kind": "tile", "type": "note", "name": "N", "size": "medium"}
		if p != nil {
			n["placement"] = p
		}
		return n
	}
	cases := map[string]struct {
		n    configdoc.Obj
		w, h float64
	}{
		"wide note":      {note(configdoc.Obj{"x": 0.0, "y": 0.0, "w": 30.0, "h": 3.0}), 30, 3},
		"square note":    {note(configdoc.Obj{"x": 0.0, "y": 0.0, "w": 4.0, "h": 4.0}), 4, 4},
		"note in folder": {note(nil), 4, 4},
		"wide link":      {configdoc.Obj{"kind": "tile", "type": "link", "size": "medium", "placement": configdoc.Obj{"x": 0.0, "y": 0.0, "w": 30.0, "h": 3.0}}, 4, 4},
	}
	for what, c := range cases {
		w, h, ae := tabSpan(c.n)
		if ae != nil || w != c.w || h != c.h {
			t.Errorf("%s: tabSpan = %v×%v (%v), want %v×%v", what, w, h, ae, c.w, c.h)
		}
	}
}
