package store

import (
	"strings"
	"testing"
)

// Review 3.6c list r3, P5: a line for several things named alike counts them in its step too: "each of your 2 icons
// named "router" … To add them again", never "To add it again" after a count; a tile's click path says "each tile's
// pencil", and a list's "on each one's row".
func TestAStepForSeveralNamedAlikeCountsThem(t *testing.T) {
	two := func(c Change) string {
		d := c
		d.ID = c.ID + "-2"
		items := alikeAsOne([]Change{c, d})
		if len(items) != 1 {
			t.Fatalf("%d lines for two alike: %+v", len(items), items)
		}
		return items[0].Words
	}
	for _, f := range []struct {
		name    string
		c       Change
		want    []string
		notWant []string
	}{
		{"2 icons named alike, picture lost", Change{Kind: ChangeListPictureMissing, Field: "icons", Old: "router", ID: "i1"},
			[]string{`each of your 2 icons named "router"`, "To add them again: Settings › Icons, click Upload icons"},
			[]string{"To add it again"}},
		{"2 backgrounds named alike, picture unusable", Change{Kind: ChangeListPictureUnusable, Field: "backgrounds", Old: "sea", ID: "b1"},
			[]string{`each of your 2 backgrounds named "sea"`, "To add them again: Settings › Backgrounds, click Upload backgrounds"},
			[]string{"To add it again"}},
		{"2 detectors named alike, unreadable", Change{Kind: ChangeEntryDropped, Field: "user_detectors", Old: "Media box", ID: "u1"},
			[]string{`each of your 2 detectors named "Media box"`, "To make them again: Settings › Discovery › Detectors, click Add detector"},
			[]string{"To make it again"}},
		{"2 tiles named alike, clamped", Change{Kind: ChangeClamped, Place: tilePlace, Field: "opacity", Old: 1.5, New: 1.0, ID: "t1"},
			[]string{`each of the 2 tiles named "Media server"`, "To change them: open the dashboard, click the pencil in the top bar, then each tile's pencil"},
			[]string{"To change it:", "the tile's pencil"}},
		{"2 icons named alike, colour unreadable", Change{Kind: ChangeEntryFixed, Field: "icons", Old: "router", Reason: reasonColourUnreadable, ID: "i1"},
			[]string{`each of your 2 icons named "router"`, "To colour them: Settings › Icons, click Edit… on each one's row"},
			[]string{"To colour it", "beside", "on its row"}},
	} {
		w := two(f.c)
		for _, s := range f.want {
			if !strings.Contains(w, s) {
				t.Errorf("%s: %q lacks %q", f.name, w, s)
			}
		}
		for _, s := range f.notWant {
			if strings.Contains(w, s) {
				t.Errorf("%s: %q says %q", f.name, w, s)
			}
		}
		t.Logf("LINE %s: %s", f.name, sentenceOf(w))
	}
}

// Review 3.6c list r3, P6: the versions HOPS keeps of a picture are counted in words: never "all 2 versions" or "the
// 1 version".
func TestTheVersionsKeptAreCountedInWords(t *testing.T) {
	for n, want := range map[int]string{1: "keeps the one version it has of it", 2: "keeps both versions it has of it",
		3: "keeps all 3 versions it has of it"} {
		w := WordsFor(Change{Kind: ChangeBackupPictureUnsure, Old: "a.db", New: "router", Count: n})
		if !strings.Contains(w, want) {
			t.Errorf("%d versions: %q lacks %q", n, w, want)
		}
	}
}
