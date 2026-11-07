package api

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// The folders the move to 3.2 made bigger are named in a one-time notice (fix round 2: never log-only).
func TestGrownFoldersNotice(t *testing.T) {
	doc := configdoc.Obj{"dashboards": []any{configdoc.Obj{"id": "d1", "name": "Home", "path": "/home"}}}
	items := grownNoteItems([]configdoc.FolderGrowth{{DashboardID: "d1", FolderID: "f", FolderName: "Media", OldW: 6, OldH: 8, NewW: 7, NewH: 9}}, doc)
	var s sizeNoteState
	s.prefix, s.lead = noticeFoldersGrownPrefix, "Some folders were made bigger: "
	if _, ok := s.notice(); ok {
		t.Fatal("a notice with nothing in it")
	}
	s.add(items...)
	n, ok := s.notice()
	if !ok || !strings.HasPrefix(n.ID, noticeFoldersGrownPrefix) || !strings.Contains(n.Text, `"Media" in dashboard "Home" (6×8 to 7×9)`) {
		t.Fatalf("notice %+v", n)
	}
	s.clearIf(n.ID)
	if _, ok := s.notice(); ok {
		t.Fatal("dismissed, it should be gone")
	}
}
