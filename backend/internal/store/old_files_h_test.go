package store

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Review 3.6e-g H6 (tenet 12): the leftovers' and the backups' download failures say HOPS's one data-folder sentence,
// never "Check that HOPS may change / may read its data folder"; a setting's fault says the one fault sentence.
func TestTheLeftoversSayTheOneDataFolderSentence(t *testing.T) {
	const check = "Check that HOPS can use its data folder (About HOPS, the ⓘ in the top bar, or in its ☰ menu, shows where it is)"
	if plainerr.DataFolderCheckSentence != check {
		t.Fatalf("the data-folder sentence is %q", plainerr.DataFolderCheckSentence)
	}
	for name, c := range map[string]struct{ got, want string }{
		"leftoverDeleteFailed":  {leftoverDeleteFailed, "couldn't delete the file. " + check + ", then try again"},
		"archiveFileUnreadable": {archiveFileUnreadable, "HOPS isn't allowed to read this backup's file, so nothing was downloaded. " + check + ", then try again"},
		"settingFault": {settingFault, "couldn't save the setting, nothing was changed. This is a fault in HOPS, not something you did. " +
			"If it keeps happening, reinstall this release"},
	} {
		if c.got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", name, c.got, c.want)
		}
	}
}
