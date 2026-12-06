package api

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Review 3.6c list r5, R5-5b (tenet 12): counts and "and N more" tails a reader sees are in the one number style.
func TestTheseCountsAreInTheOneNumberStyle(t *testing.T) {
	if w := tilesInUseText(1500); !strings.HasPrefix(w, "1,500 tiles run scripts") {
		t.Errorf("in use: %q", w)
	}
	fs := make([]configdoc.UnknownField, 1500)
	for i := range fs {
		fs[i].Where = "tab"
	}
	if w := unknownFieldsText(fs, true); !strings.HasPrefix(w, "1,500 fields HOPS doesn't recognise") || strings.Contains(w, "1500") ||
		!strings.Contains(w, "more") {
		t.Errorf("unknown fields: %q", w)
	}
}
