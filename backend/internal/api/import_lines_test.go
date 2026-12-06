package api

import (
	"reflect"
	"testing"
)

// Review 3.6c list r4, R4-9: the import's HOPS 2 settings lines are kept by what they are, not by where they sit in
// the list, so a line from a converter (or the addresses, or the clean-up) before them is never dropped, and HOPS 2's
// lines are never listed twice once they are worded again after the admin's choices. (Today's converters never hand
// back HOPS 2 settings, so the import route can't put a converter line before them; this holds when one does.)
func TestHOPS2LinesArePickedByWhatTheyAre(t *testing.T) {
	l := importLines{other: []string{"Not brought in: a converter's line"}}
	l.v2 = []string{"Settings: HOPS 2's Theme, as the preview says it"}
	l.other = append(l.other, "an address line")
	if got, want := l.preview(), []string{"Settings: HOPS 2's Theme, as the preview says it",
		"Not brought in: a converter's line", "an address line"}; !reflect.DeepEqual(got, want) {
		t.Errorf("preview:\ngot  %q\nwant %q", got, want)
	}
	if got, want := l.after([]string{"Settings: HOPS 2's Theme, after the choices"}), []string{
		"Settings: HOPS 2's Theme, after the choices", "Not brought in: a converter's line", "an address line"}; !reflect.DeepEqual(got, want) {
		t.Errorf("after the choices:\ngot  %q\nwant %q", got, want)
	}
	if got := (importLines{}).preview(); got == nil || len(got) != 0 {
		t.Errorf("no lines: %#v, want an empty list (never null)", got)
	}
}
