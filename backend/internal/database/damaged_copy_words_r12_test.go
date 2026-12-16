package database

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
)

// Review 3.6c list r11, R11-9 (R29 2/7): the damaged-copy notice says where the copy is listed in a sentence that
// reads, and ends on the click that deletes it, not "delete it there".
func TestDamagedCopyNoticeSaysWhereAndWhichButton(t *testing.T) {
	bm := NewBackupManager(filepath.Join(t.TempDir(), "hops.db"))
	bm.NoteDamagedCopyKept("restore", true)
	const want = "Before the restore, HOPS kept a copy of its damaged database in its data folder, in place of a safety " +
		"backup, which can't be made of a damaged database. It is listed on Settings › Backups as \"Damaged copy kept " +
		"from\" and the time at the end of this notice, with the down-arrow button (Download) and the bin button " +
		"(Delete). HOPS never deletes it by itself: once you no longer need it, click the bin button (Delete) on its row."
	found := false
	for _, p := range bm.Problems() {
		if p.Kind != dbcheck.ProblemDamagedCopyKept {
			continue
		}
		found = true
		t.Logf("NOTICE (a damaged copy kept, before a restore): %s", p.Reason)
		if !strings.HasPrefix(p.Reason, want) || strings.Contains(p.Reason, "delete it there") {
			t.Errorf("damaged copy kept:\n got %q\nwant it to start %q", p.Reason, want)
		}
	}
	if !found {
		t.Fatal("no damaged-copy notice")
	}
}
