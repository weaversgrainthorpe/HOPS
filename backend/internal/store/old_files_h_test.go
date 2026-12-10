package store

import (
	"errors"
	"io/fs"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Review 3.6e-g H6 (tenet 12): the leftovers' and the backups' download failures say HOPS's one data-folder sentence,
// never "Check that HOPS may change / may read its data folder"; a setting's fault says the one fault sentence.
func TestTheLeftoversSayTheOneDataFolderSentence(t *testing.T) {
	const check = "Check that HOPS can use its data folder (About HOPS, ⓘ in the top bar, shows where)"
	if plainerr.DataFolderCheckSentence != check {
		t.Fatalf("the data-folder sentence is %q", plainerr.DataFolderCheckSentence)
	}
	for name, c := range map[string]struct{ got, want string }{
		// Review 3.6e-h J4: Delete's failures say why, the file still there, and the row's button, never "try again".
		"a leftover's delete, refused": {actDelete.failed(deleteRefused(fs.ErrPermission), false), "couldn't delete the file: HOPS wasn't allowed to delete it, so the file is still there. " + check + ", then click the bin button (Delete) on its row again"},
		"a leftover's delete, other":   {actDelete.failed(deleteRefused(errors.New("x")), false), "couldn't delete the file: HOPS couldn't delete it, so the file is still there. " + check + ", then click the bin button (Delete) on its row again"},
		"a linked folder's file":       {actDelete.failed("HOPS couldn't read it", true), "couldn't delete the file: HOPS couldn't read it, so the file is still there. Check that HOPS can use the folder that folder links to, then click the bin button (Delete) on its row again"},
		// The coordinator's follow-up to review 3.6e-h: the row's button, never "try again".
		"archiveFailed":         {archiveFailed, "couldn't download the backup: HOPS couldn't make its download file. " + check + ", then click the down-arrow button (Download) on its row again"},
		"archiveFileUnreadable": {archiveFileUnreadable, "couldn't download the backup: HOPS isn't allowed to read its file. " + check + ", then click the down-arrow button (Download) on its row again"},
		"settingFault": {settingFault, "couldn't save the setting, nothing was changed. This is a fault in HOPS, not something you did. " +
			"If it keeps happening, reinstall this release"},
	} {
		if c.got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", name, c.got, c.want)
		}
	}
}
