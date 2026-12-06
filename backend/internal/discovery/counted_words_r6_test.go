package discovery

import (
	"strings"
	"testing"
)

// Review 3.6c list r5, R5-5: a scan's warnings and progress agree with their counts at 1 and use the one number style.
func TestTheScanWordsAreRightAtOneAndInTheNumberStyle(t *testing.T) {
	if w := NameLinkNotReverted(1); !strings.Contains(w, "HOPS couldn't change it back to the address. Change it in the Tile address box.") {
		t.Errorf("one not reverted: %q", w)
	}
	if w := NameLinkAdded(1); !strings.Contains(w, "Check that tile's link on your dashboard.") {
		t.Errorf("one added: %q", w)
	}
	if w := NameLinkNotReverted(1500); !strings.HasPrefix(w, "1,500 results still use their link by name") {
		t.Errorf("1,500 not reverted: %q", w)
	}
	if w := lookingUpNames(1); w != "Looking up 1 name to see whether it is on your home network…" {
		t.Errorf("one name: %q", w)
	}
	if w := lookingUpNames(1500); w != "Looking up 1,500 names to see which are on your home network…" {
		t.Errorf("1,500 names: %q", w)
	}
}
