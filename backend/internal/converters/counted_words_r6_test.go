package converters

import (
	"strings"
	"testing"
)

// Review 3.6c list r5, R5-5b (tenet 12): the limits and "and N more" tails an import's notes say are in the one number
// style ("2,000", "1,500"), never "2000".
func TestTheImportNotesCountInTheOneNumberStyle(t *testing.T) {
	f := &importFields{cut: []string{"Plex (name)"}}
	if n := f.notes(); len(n) != 1 || !strings.Contains(n[0].Text, "descriptions 2,000") || strings.Contains(n[0].Text, "2000") {
		t.Errorf("limits: %q", texts(n))
	}
	if got := keyListN([]string{"a"}, 1501, ", "); got != "a, and 1,500 more" {
		t.Errorf("tail: %q", got)
	}
}
