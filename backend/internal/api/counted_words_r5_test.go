package api

import (
	"strings"
	"testing"
)

// Review 3.6c list r4, R4-5 (tenet 12, one number style) and R4-7: the import result counts in the one number style
// ("1,500", never "1500"), and names what kind of things couldn't come across: parts of the file.
func TestTheImportResultCountsInTheOneNumberStyle(t *testing.T) {
	for _, c := range []struct {
		n, v2 int
		want  string
	}{
		{1500, 2, ". 1,500 parts of the file couldn't come across as they were (2 of them HOPS 2 settings); each is listed " +
			"below, under Check these"},
		{1500, 0, ". 1,500 parts of the file couldn't come across as they were; each is listed below, under Check these"},
		{1, 0, ". 1 part of the file couldn't come across as it was; it is listed below, under Check these"},
	} {
		if got := notCarriedWords(c.n, c.v2); got != c.want {
			t.Errorf("notCarriedWords(%d, %d):\ngot  %q\nwant %q", c.n, c.v2, got, c.want)
		}
	}
	if got := notCarriedWords(1500, 1500); !strings.HasPrefix(got, ". 1,500 of HOPS 2's settings in the file have no place") {
		t.Errorf("notCarriedWords(1500, 1500) = %q", got)
	}
}
