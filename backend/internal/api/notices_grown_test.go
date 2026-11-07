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

// The one-time notices of what a start-up migration did (folders made bigger, tile sizes made Medium) are
// saved until dismissed: a restart before the user sees them never loses them (fix round 3).
func TestMigrationNoticesSurviveRestart(t *testing.T) {
	override := configdoc.MigrationResult{
		LayoutUpgraded: true,
		LayoutUpgrade: configdoc.LayoutUpgrade{FoldersGrown: []configdoc.FolderGrowth{
			{DashboardID: "d1", FolderID: "f", FolderName: "Media", OldW: 6, OldH: 8, NewW: 7, NewH: 9},
		}},
		SizeChanges: []configdoc.SizeChange{{DashboardID: "d1", TileID: "t", TileName: "Plex", OldSize: "huge"}},
	}
	_, db := setupTestRouterWithMigration(t, &override)
	find := func(ns []map[string]interface{}, part string) string {
		for _, n := range ns {
			if strings.Contains(n["text"].(string), part) {
				return n["id"].(string)
			}
		}
		return ""
	}
	// A restart (no migration this time): both are still there.
	c := newClient(t, restartRouter(t, db))
	ns := noticesOf(t, getView(t, c))
	grownID, sizeID := find(ns, `"Media"`), find(ns, `"Plex"`)
	if grownID == "" || sizeID == "" {
		t.Fatalf("after a restart the notices are gone: %v", ns)
	}
	if code, resp := c.do("POST", "/api/notices/"+grownID+"/dismiss", nil); code != 200 {
		t.Fatalf("dismiss: %d %v", code, resp)
	}
	// Dismissed, it stays gone across a restart; the other stays.
	ns = noticesOf(t, getView(t, newClient(t, restartRouter(t, db))))
	if find(ns, `"Media"`) != "" || find(ns, `"Plex"`) == "" {
		t.Fatalf("after dismissing one and restarting: %v", ns)
	}
}
