package configdoc

import (
	"strings"
	"testing"
)

// Task 111: a note may have a pin (push, round, flat or tack), a pin colour (#rgb or #rrggbb), a thumbtack
// metal (brass or silver) and a tape position (top, top-corners or corners). Each is validated like shape:
// an unknown value is refused, naming the field and what it wants, and only a note may have them. They are
// accepted on a note of any shape (a note keeps its last pin or tape when its shape changes).

func TestVerify_NotePinAndTape(t *testing.T) {
	good := map[string][]any{
		"pin":      {"push", "round", "flat", "tack"},
		"pinColor": {"#ef4444", "#FFF", "#000000", "#3B82F6"},
		"pinMetal": {"brass", "silver"},
		"tape":     {"top", "top-corners", "corners"},
		// Task 139: where the tail, pin and fold go, and a pinned note's droop.
		"noteTail":  {"left", "centre", "right"},
		"notePinAt": {"centre", "left", "right"},
		"noteFold":  {"right", "left"},
		"noteDroop": {true, false},
	}
	bad := map[string][]any{
		"pin":       {"Push", "thumbtack", "", 1.0, true, Obj{"svg": "<path/>"}, "sticky"},
		"pinColor":  {"red", "#ef444", "#ef44444", "ef4444", "", "url(#x)", "rgb(0,0,0)", 3.0, "#ggg"},
		"pinMetal":  {"gold", "Brass", "", false},
		"tape":      {"bottom", "Top", "all-corners", "", 0.0},
		"noteTail":  {"center", "Left", "bottom", "", 1.0, true},
		"notePinAt": {"center", "Right", "top", "", false},
		"noteFold":  {"centre", "top", "Right", "", 0.0},
		"noteDroop": {"true", "yes", 1.0, 0.0, "", Obj{}},
	}
	wants := map[string][]string{
		"pin":       {`"push"`, `"tack"`},
		"pinColor":  {"colour"},
		"pinMetal":  {`"brass"`, `"silver"`},
		"tape":      {`"top"`, `"top-corners"`, `"corners"`},
		"noteTail":  {`"left"`, `"centre"`, `"right"`},
		"notePinAt": {`"centre"`, `"left"`, `"right"`},
		"noteFold":  {`"right"`, `"left"`},
		"noteDroop": {"true or false"},
	}
	for name, verify := range noteVerifiers {
		for key, vals := range good {
			for _, shape := range []string{"", "pinned", "taped", "sticky"} {
				for _, w := range []int{8, 30} {
					for _, v := range vals {
						n := noteTile("n", "large", 0, 0, w, 8)
						if shape != "" {
							n["shape"] = shape
						}
						n[key] = v
						if err := verify(currentDash(n)); err != nil {
							t.Errorf("%s: %s %v on a %q note %d wide refused: %v", name, key, v, shape, w, err)
						}
					}
				}
			}
			// In a folder too.
			note := inner(noteTile("n2", "medium", 0, 0, 4, 4))
			note[key] = vals[0]
			if err := verify(currentDash(currentFolder("f", 4, 0, 14, 14, note))); err != nil {
				t.Errorf("%s: a note in a folder with %s refused: %v", name, key, err)
			}
		}
		for key, vals := range bad {
			for _, v := range vals {
				n := noteTile("n", "large", 0, 0, 8, 8)
				n["shape"] = "pinned"
				n[key] = v
				err := verify(currentDash(n))
				if err == nil {
					t.Errorf("%s: %s %v accepted", name, key, v)
					continue
				}
				for _, part := range append([]string{key}, wants[key]...) {
					if !strings.Contains(err.Error(), part) {
						t.Errorf("%s: %v does not mention %s", name, err, part)
					}
				}
			}
		}
		// On any other tile, on a tab or in a folder, each is refused.
		for key, vals := range good {
			link := currentTile("l", "medium", 0, 0)
			link[key] = vals[0]
			if err := verify(currentDash(link)); err == nil || !strings.Contains(err.Error(), "only a note tile") || !strings.Contains(err.Error(), key) {
				t.Errorf("%s: a link tile with %s: %v, want a refusal", name, key, err)
			}
			inFolder := inner(currentTile("l2", "medium", 0, 0))
			inFolder[key] = vals[0]
			if err := verify(currentDash(currentFolder("f", 4, 0, 14, 14, inFolder))); err == nil || !strings.Contains(err.Error(), "only a note tile") {
				t.Errorf("%s: a link tile in a folder with %s: %v, want a refusal", name, key, err)
			}
		}
	}
}

func TestNotePinAndTape_Lists(t *testing.T) {
	if got := strings.Join(NotePins, " "); got != "push round flat tack" {
		t.Errorf("NotePins = %s", got)
	}
	if got := strings.Join(PinMetals, " "); got != "brass silver" {
		t.Errorf("PinMetals = %s", got)
	}
	if got := strings.Join(NoteTapes, " "); got != "top top-corners corners" {
		t.Errorf("NoteTapes = %s", got)
	}
	// Task 139: twins of geometry.ts NOTE_TAILS, NOTE_PIN_ATS and NOTE_FOLDS (notePositions.test.ts pins the
	// same strings there), the default first.
	if got := strings.Join(NoteTails, " "); got != "left centre right" {
		t.Errorf("NoteTails = %s", got)
	}
	if got := strings.Join(NotePinAts, " "); got != "centre left right" {
		t.Errorf("NotePinAts = %s", got)
	}
	if got := strings.Join(NoteFolds, " "); got != "right left" {
		t.Errorf("NoteFolds = %s", got)
	}
}
