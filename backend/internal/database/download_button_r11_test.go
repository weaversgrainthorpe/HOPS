package database

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
)

// Review 3.6c list r10, R10-3 (R5; owner O2 applied to its sibling): the Download beside Restore and Delete on a
// backup's row shows only its icon (a down arrow onto a line; "Download" is its tooltip), so every instruction names it
// the way the others are named, by its look with its name in brackets, from one constant.
func TestDownloadInstructionsNameTheDownArrowButton(t *testing.T) {
	if dbcheck.DownloadButton != "the down-arrow button (Download)" {
		t.Fatalf("DownloadButton = %q", dbcheck.DownloadButton)
	}
	bm := NewBackupManager(filepath.Join(t.TempDir(), "hops.db"))
	bm.NoteDamagedCopyKept("restore", true)
	found := false
	for _, p := range bm.Problems() {
		if p.Kind != dbcheck.ProblemDamagedCopyKept {
			continue
		}
		found = true
		if !strings.Contains(p.Reason, "with "+dbcheck.DownloadButton+" and "+dbcheck.DeleteButton+".") || strings.Contains(p.Reason, "with Download") {
			t.Errorf("damaged copy kept: %q", p.Reason)
		}
	}
	if !found {
		t.Fatal("no damaged-copy notice")
	}
}
