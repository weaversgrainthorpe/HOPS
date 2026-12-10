package api

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Review 3.6c list r19, R19-1 (R29 4, R5, tenet 12): the data-folder pointers say where About HOPS is the one way, the
// ⓘ in the top bar or in its ☰ menu (Help and About move into ☰ when the bar is short of room).
func TestDataFolderPointersSayWhereAboutIs(t *testing.T) {
	for _, c := range []struct{ what, got, want string }{
		{"check the data folder", checkDataFolder, "Check that HOPS can read and write its data folder (About HOPS, ⓘ in the top bar, shows where)."},
		{"where the data folder is shown", plainerr.DataFolderWhere, "(About HOPS, ⓘ in the top bar, shows where)"},
	} {
		if c.got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.what, c.got, c.want)
		}
	}
}
