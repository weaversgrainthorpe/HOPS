package database

import (
	"strings"
	"testing"
)

// Review 3.6c list r5, R5-5: counts a reader sees agree with them at 1 (R5-5a) and are in the one number style over
// 999 (R5-5b); a link between two of HOPS's own lists is said in the admin's words, HOPS's names only under Details.
func TestTheseCountsAreRightAtOneAndInTheNumberStyle(t *testing.T) {
	// The older copies of pictures kept for older backups: no folder in the words, counted at 1.
	one := atticLargeWords("12 MB", 1, 1)
	if one != `Older copies of pictures kept for older backups take 12 MB (1 copy). They are kept because backups still `+
		`use them; they are removed automatically once no backup does, so deleting backups you no longer need in Settings `+
		`› Backups frees this space. 1 of them couldn't be matched to its name: "Delete leftover pictures" in Settings › `+
		`Backups clears it` {
		t.Errorf("at 1: %q", one)
	}
	if many := atticLargeWords("12 MB", 1500, 1500); !strings.Contains(many, "(1,500 copies)") ||
		!strings.Contains(many, "1,500 of them couldn't be matched to their names") || !strings.HasSuffix(many, "clears them") {
		t.Errorf("at 1,500: %q", many)
	}

	// A link the admin knows by name, and one between lists HOPS keeps for itself.
	if text, detail := linkText("sessions", "users", 1500); text != "1,500 sign-ins belong to a user that no longer exists. Nothing was changed." || detail != "" {
		t.Errorf("sign-ins: %q %q", text, detail)
	}
	// Review 3.6c list r6, R6-5: what it does to the admin's things, and what to do.
	text, detail := linkText("edit_leases", "dashboards", 1)
	if text != "1 record HOPS keeps is linked to one that isn't there, so it may be missing from what HOPS shows. Nothing "+
		"was changed. If something you made is missing or wrong, restore a backup made before this check: on Settings › "+
		"Backups, click the circular-arrow button (Restore) on its row. Otherwise there is nothing to do." || !strings.Contains(detail, `"edit_leases"`) {
		t.Errorf("own list, 1: %q %q", text, detail)
	}
	t.Logf("FINDING a link between lists HOPS keeps for itself, 1: %s", text)
	if text, _ := linkText("edit_leases", "dashboards", 1500); text != "1,500 records HOPS keeps are linked to ones that "+
		"aren't there, so they may be missing from what HOPS shows. Nothing was changed. If something you made is missing "+
		"or wrong, restore a backup made before this check: on Settings › Backups, click the circular-arrow button "+
		"(Restore) on its row. Otherwise there is nothing to do." {
		t.Errorf("own list, 1,500: %q", text)
	} else {
		t.Logf("FINDING a link between lists HOPS keeps for itself, 1,500: %s", text)
	}

	// Old backups a clean-up couldn't delete, and the others it did.
	if w := rotationFailedReason([]string{"a", "b"}, 1); w != "2 old backups couldn't be deleted: a; b; the other one was deleted" {
		t.Errorf("one other: %q", w)
	}
	if w := rotationFailedReason(make([]string, 1500), 1500); !strings.HasPrefix(w, "1,500 old backups") || !strings.HasSuffix(w, "the other 1,500 were deleted") {
		t.Errorf("1,500: %q", w)
	}
}
