package configdoc

import (
	"strings"
	"testing"
)

func TestFolderMinimisedIcon_Contents9Accepted(t *testing.T) {
	for _, nested := range []bool{false, true} {
		if err := VerifyDashboard(minimisedIconDash("contents9", nested)); err != nil {
			t.Errorf("nested=%v minimisedIcon contents9 refused: %v", nested, err)
		}
	}
	err := VerifyDashboard(minimisedIconDash("contents16", false))
	if err == nil || !strings.Contains(err.Error(), `"contents", "contents9" or "own"`) {
		t.Errorf("contents16: %v, want a refusal naming the three values", err)
	}
}
