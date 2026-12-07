package configdoc

import (
	"strings"
	"testing"
)

// Task 108: a note tile on a tab may be wider than its size's square (its height follows its text), and
// a note may have a shape from a fixed list. Every other tile stays exactly its size's square and has no
// shape; anything else is refused on save and import, naming the field.

func noteTile(id, size string, x, y, w, h int) Obj {
	n := currentTile(id, size, x, y)
	n["type"] = "note"
	n["placement"] = Obj{"x": x, "y": y, "w": w, "h": h}
	return n
}

var noteVerifiers = map[string]func(Obj) error{"save": VerifyDashboard, "import": VerifyImportedDashboard}

func TestVerify_WideNoteAccepted(t *testing.T) {
	for name, verify := range noteVerifiers {
		for _, c := range []struct {
			size string
			w, h int
			why  string
		}{
			{"large", 8, 8, "its square"},
			{"large", 48, 3, "the full row, three rows high"},
			{"small", 3, 2, "one cell wider than Small"},
			{"medium", 20, 1, "one row high"},
			{"medium", 6, 9, "taller than wide, but wider than its size"},
		} {
			if err := verify(currentDash(noteTile("n", c.size, 0, 0, c.w, c.h))); err != nil {
				t.Errorf("%s: a %s note %d×%d (%s) is refused: %v", name, c.size, c.w, c.h, c.why, err)
			}
		}
	}
}

func TestVerify_WidePlacementRefusedForOtherTilesAndNarrowNotes(t *testing.T) {
	for name, verify := range noteVerifiers {
		cases := map[string]Obj{
			"a link tile wide": func() Obj {
				n := currentTile("l", "medium", 0, 0)
				n["placement"] = Obj{"x": 0, "y": 0, "w": 12, "h": 4}
				return n
			}(),
			"an SSH script wide": func() Obj {
				n := currentTile("s", "medium", 0, 0)
				n["type"] = "sshScript"
				n["placement"] = Obj{"x": 0, "y": 0, "w": 12, "h": 4}
				return n
			}(),
			"a typeless tile wide": func() Obj {
				n := currentTile("u", "large", 0, 0)
				n["placement"] = Obj{"x": 0, "y": 0, "w": 48, "h": 3}
				return n
			}(),
			"a note narrower":             noteTile("n1", "large", 0, 0, 6, 8),
			"a note at its width, taller": noteTile("n2", "medium", 0, 0, 4, 9),
			"a note past the grid":        noteTile("n3", "medium", 10, 0, 40, 3),
		}
		for what, tile := range cases {
			if err := verify(currentDash(tile)); err == nil {
				t.Errorf("%s: %s is accepted", name, what)
			}
		}
		// The refusal says the tile is its size's square and that only a note may be wider, with no grid size
		// (owner 2026-12-07, R4).
		n := currentTile("l", "medium", 0, 0)
		n["placement"] = Obj{"x": 0, "y": 0, "w": 12, "h": 4}
		err := verify(currentDash(n))
		if err == nil || !strings.Contains(err.Error(), `isn't the square its size "medium" takes`) || !strings.Contains(err.Error(), "only a note may be wider") || strings.Contains(err.Error(), "×") {
			t.Errorf("%s: a wide link tile: %v, want its size's square and that only a note may be wider, no grid size", name, err)
		}
	}
}

func TestVerify_WideNoteOverlapStillRefused(t *testing.T) {
	d := currentDash(noteTile("n", "medium", 0, 0, 20, 3), currentTile("t", "medium", 16, 2))
	if err := VerifyDashboard(d); err == nil || !strings.Contains(err.Error(), "overlap") {
		t.Errorf("a wide note over a tile: %v, want an overlap refusal", err)
	}
}

func TestVerify_NoteShape(t *testing.T) {
	for name, verify := range noteVerifiers {
		if err := verify(currentDash(noteTile("n", "large", 0, 0, 8, 8))); err != nil {
			t.Errorf("%s: a note with no shape refused: %v", name, err)
		}
		for _, s := range NoteShapes {
			for _, w := range []int{8, 30} {
				n := noteTile("n", "large", 0, 0, w, 8)
				n["shape"] = s
				if err := verify(currentDash(n)); err != nil {
					t.Errorf("%s: shape %q (%d wide) refused: %v", name, s, w, err)
				}
			}
		}
		for _, bad := range []any{"cloud", "Sticky", "", 2.0, true, Obj{"svg": "<path/>"}, "rounded", "folder-flat"} {
			n := noteTile("n", "large", 0, 0, 8, 8)
			n["shape"] = bad
			err := verify(currentDash(n))
			if err == nil {
				t.Errorf("%s: note shape %v accepted", name, bad)
				continue
			}
			for _, part := range []string{"shape", `"plain"`, `"index-card"`} {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("%s: %v does not mention %s", name, err, part)
				}
			}
		}
		// A shape on any other tile, in a folder too, is refused.
		link := currentTile("l", "medium", 0, 0)
		link["shape"] = "sticky"
		if err := verify(currentDash(link)); err == nil || !strings.Contains(err.Error(), "only a note tile") {
			t.Errorf("%s: a link tile with a shape: %v, want a refusal", name, err)
		}
		inFolder := inner(currentTile("l2", "medium", 0, 0))
		inFolder["shape"] = "plain"
		if err := verify(currentDash(currentFolder("f", 4, 0, 14, 14, inFolder))); err == nil || !strings.Contains(err.Error(), "only a note tile") {
			t.Errorf("%s: a link tile in a folder with a shape: %v, want a refusal", name, err)
		}
		note := inner(noteTile("n2", "medium", 0, 0, 4, 4))
		note["shape"] = "thought"
		if err := verify(currentDash(currentFolder("f", 4, 0, 14, 14, note))); err != nil {
			t.Errorf("%s: a shaped note in a folder refused: %v", name, err)
		}
	}
}

func TestNoteShapes_List(t *testing.T) {
	if got := strings.Join(NoteShapes, " "); got != "plain speech thought sticky pinned taped index-card" {
		t.Errorf("NoteShapes = %s", got)
	}
}

func TestIsWideNote(t *testing.T) {
	cases := map[string]struct {
		n    Obj
		want bool
	}{
		"wide note":      {noteTile("n", "medium", 0, 0, 12, 3), true},
		"square note":    {noteTile("n", "medium", 0, 0, 4, 4), false},
		"note in folder": {inner(noteTile("n", "medium", 0, 0, 12, 3)), false},
		"wide link": {func() Obj {
			n := currentTile("l", "medium", 0, 0)
			n["placement"] = Obj{"x": 0, "y": 0, "w": 12, "h": 3}
			return n
		}(), false},
	}
	for what, c := range cases {
		if got := IsWideNote(c.n); got != c.want {
			t.Errorf("IsWideNote(%s) = %v, want %v", what, got, c.want)
		}
	}
}
