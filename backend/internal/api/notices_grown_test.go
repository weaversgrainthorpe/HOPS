package api

import (
	"database/sql"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// The folders the move to 3.2 made bigger are named in a one-time notice (fix round 2: never log-only).
func TestGrownFoldersNotice(t *testing.T) {
	doc := configdoc.Obj{"dashboards": []any{configdoc.Obj{"id": "d1", "name": "Home", "path": "/home"}}}
	items := grownNoteItems([]configdoc.FolderGrowth{{DashboardID: "d1", FolderID: "f", FolderName: "Media", OldW: 6, OldH: 8, NewW: 7, NewH: 9}}, doc)
	var s sizeNoteState
	s.prefix, s.lead = noticeFoldersGrownPrefix, grownLead
	if _, ok := s.notice(); ok {
		t.Fatal("a notice with nothing in it")
	}
	s.add(items...)
	n, ok := s.notice()
	// Review 3.6c list r5, R5-4: the upgrade list's words, no grid numbers, never the dashboard's id.
	if !ok || !strings.HasPrefix(n.ID, noticeFoldersGrownPrefix) || !strings.Contains(n.Text, `the folder "Media" on dashboard "Home", now a little bigger`) ||
		strings.Contains(n.Text, "×") {
		t.Fatalf("notice %+v", n)
	}
	unnamed := grownNoteItems([]configdoc.FolderGrowth{{DashboardID: "gone-id", FolderName: "Media", OldW: 6, OldH: 8, NewW: 7, NewH: 8}}, doc)
	if len(unnamed) != 1 || strings.Contains(unnamed[0], "gone-id") || !strings.Contains(unnamed[0], "now a little wider") {
		t.Fatalf("unnamed dashboard: %q", unnamed)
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

// restartRouterWith is restartRouter with the start-up migration's outcome replaced by migration.
func restartRouterWith(t *testing.T, db *sql.DB, migration configdoc.MigrationResult) http.Handler {
	t.Helper()
	svc := testLiveSettings(t, nil, nil)
	cfg := &config.Config{DataDir: t.TempDir()}
	r, h := NewRouter(db, auth.NewService(db), cfg, svc, time.Now(), testOrchestrator(t, svc), migration)
	r.importFetch = noOutsideFetch(t) // no test contacts anything outside this computer (import_fetch_guard_test.go)
	return h
}

// A start-up notice is saved, shown across restarts and dismissable: no
// "could not read its saved notices" banner (fix round 4).
func TestArmedNoticesKeptAcrossRestarts(t *testing.T) {
	_, db := setupTestRouter(t)
	// A start-up that arms a notice, then restarts.
	restartRouterWith(t, db, configdoc.MigrationResult{
		LayoutUpgraded: true,
		LayoutUpgrade: configdoc.LayoutUpgrade{FoldersGrown: []configdoc.FolderGrowth{
			{DashboardID: "d1", FolderID: "f", FolderName: "Media", OldW: 6, OldH: 8, NewW: 7, NewH: 9},
		}},
	})
	c := newClient(t, restartRouter(t, db))
	ns := noticesOf(t, getView(t, c))
	id := ""
	for _, n := range ns {
		if strings.Contains(n["text"].(string), "could not read") {
			t.Fatalf("unreadable-notices banner: %v", ns)
		}
		if strings.Contains(n["text"].(string), `"Media"`) {
			id = n["id"].(string)
		}
	}
	if id == "" {
		t.Fatalf("the saved notice is not shown after a restart: %v", ns)
	}
	if code, resp := c.do("POST", "/api/notices/"+id+"/dismiss", nil); code != 200 {
		t.Fatalf("dismiss: %d %v", code, resp)
	}
	for _, n := range noticesOf(t, getView(t, newClient(t, restartRouter(t, db)))) {
		if strings.Contains(n["text"].(string), `"Media"`) {
			t.Fatalf("dismissed notice back after a restart: %v", n)
		}
	}
}

// A saved notice that cannot be read is said, never skipped (fix round 4, Minor 7).
func TestArmedNoticesScanErrorSaid(t *testing.T) {
	_, db := setupTestRouter(t)
	for _, s := range []string{
		`DROP TABLE armed_notices`,
		`CREATE TABLE armed_notices (id TEXT PRIMARY KEY, text TEXT, created_at DATETIME DEFAULT CURRENT_TIMESTAMP)`,
		`INSERT INTO armed_notices (id, text) VALUES ('folders-made-bigger-1', NULL)`,
	} {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	ns := noticesOf(t, getView(t, newClient(t, restartRouter(t, db))))
	for _, n := range ns {
		if n["id"] == "armed-notices-unreadable" && strings.Contains(n["text"].(string), "couldn't read its saved notices") {
			return
		}
	}
	t.Fatalf("a saved notice that cannot be read is skipped silently: %v", ns)
}

// A notice that cannot be saved is still shown, and says it will not survive a restart (fix round 4, Minor 7).
func TestArmedNoticeWriteFailureSaid(t *testing.T) {
	_, db := setupTestRouter(t)
	if _, err := db.Exec(`DROP TABLE armed_notices`); err != nil {
		t.Fatal(err)
	}
	h := restartRouterWith(t, db, configdoc.MigrationResult{
		LayoutUpgraded: true,
		LayoutUpgrade: configdoc.LayoutUpgrade{FoldersGrown: []configdoc.FolderGrowth{
			{DashboardID: "d1", FolderID: "f", FolderName: "Media", OldW: 6, OldH: 8, NewW: 7, NewH: 9},
		}},
	})
	for _, n := range noticesOf(t, getView(t, newClient(t, h))) {
		text := n["text"].(string)
		if strings.Contains(text, `"Media"`) {
			if !strings.Contains(text, "could not be saved") || !strings.Contains(text, "after a restart") {
				t.Fatalf("the failed save is not said: %q", text)
			}
			// F7 (pentest 2026-11-21): plain words, never SQLite's own text.
			if strings.Contains(strings.ToLower(text), "sql") || strings.Contains(text, "no such table") ||
				!strings.Contains(text, "Settings › Logs has the technical reason, until HOPS next restarts") {
				t.Fatalf("the notice carries raw error text: %q", text)
			}
			return
		}
	}
	t.Fatal("the unsaved notice is not shown")
}

// grownNoticeText is the text of the start-up "folders made bigger" notice for a start-up that grew grown, on the
// seeded dashboard "First" (tab "Tab"), or "" when there is none.
func grownNoticeText(t *testing.T, grown []configdoc.FolderGrowth) string {
	t.Helper()
	_, db := setupTestRouter(t)
	seed(t, db)
	h := restartRouterWith(t, db, configdoc.MigrationResult{LayoutUpgraded: true,
		LayoutUpgrade: configdoc.LayoutUpgrade{FoldersGrown: grown}})
	for _, n := range noticesOf(t, getView(t, newClient(t, h))) {
		if strings.HasPrefix(n["id"].(string), noticeFoldersGrownPrefix) {
			return n["text"].(string)
		}
	}
	return ""
}

// Review 3.6c list r6, R6-1 and R6-2 (r7, R7-8: the upgrade list's order of words): the start-up notice is counted and concise, says there is nothing to do, and
// names what each folder pushed down, in the upgrade list's words; nothing is said moved when nothing was.
func TestGrownFoldersNoticeIsCountedAndNamesWhatMoved(t *testing.T) {
	one := grownNoticeText(t, []configdoc.FolderGrowth{{DashboardID: "d1", TabID: "t1", FolderID: "f", FolderName: "Media",
		OldW: 4, OldH: 8, NewW: 6, NewH: 8, Moved: []configdoc.MovedItem{{ID: "e9", Name: "Router", Kind: "link", X: 0, Y: 8}}}})
	if want := `1 folder was slightly too small for HOPS 3.2, so it is now a little bigger. Nothing was lost. Nothing to do, ` +
		`but you may want to look at its tab and tidy it: the folder "Media" on dashboard "First", tab "Tab", now a little ` +
		`wider, and the tile "Router" moved down to make room.`; one != want {
		t.Errorf("one folder:\n got %q\nwant %q", one, want)
	}
	t.Logf("NOTICE folders made bigger at start-up, one folder: %s", one)
	several := grownNoticeText(t, []configdoc.FolderGrowth{
		{DashboardID: "d1", TabID: "t1", FolderID: "f1", FolderName: "Media", OldW: 4, OldH: 8, NewW: 6, NewH: 8},
		{DashboardID: "d1", TabID: "t1", FolderID: "f2", FolderName: "Tools", OldW: 6, OldH: 6, NewW: 6, NewH: 8,
			Moved: []configdoc.MovedItem{{Name: "Router", Kind: "link"}, {Name: "Printers", Kind: "folder"}}},
		{DashboardID: "d1", TabID: "t1", FolderID: "f3", FolderName: "Games", OldW: 4, OldH: 6, NewW: 6, NewH: 8},
	})
	if want := `3 folders were slightly too small for HOPS 3.2, so they are now a little bigger. Nothing was lost. Nothing to ` +
		`do, but you may want to look at their tabs and tidy them: the folder "Media" on dashboard "First", tab "Tab", now ` +
		`a little wider; the folder "Tools" on dashboard "First", tab "Tab", now a little taller, and the tile "Router" ` +
		`and the folder "Printers" moved down to make room; the folder "Games" on dashboard "First", tab "Tab", now a ` +
		`little bigger.`; several != want {
		t.Errorf("several folders:\n got %q\nwant %q", several, want)
	}
	t.Logf("NOTICE folders made bigger at start-up, several folders: %s", several)
}

// Review 3.6c list r6, R6-8: one tile is counted at one.
func TestTileSizeNoticeForOneTile(t *testing.T) {
	_, db := setupTestRouter(t)
	seed(t, db)
	h := restartRouterWith(t, db, configdoc.MigrationResult{
		SizeChanges: []configdoc.SizeChange{{DashboardID: "d1", TileID: "e1", TileName: "Plex", OldSize: "huge"}}})
	for _, n := range noticesOf(t, getView(t, newClient(t, h))) {
		if strings.HasPrefix(n["id"].(string), noticeTileSizesPrefix) {
			// Review 3.6c list r7, R7-9: the import result's own words and order.
			if want := `1 tile had a size HOPS doesn't know and is now Medium: "Plex" on dashboard "First" (was "huge"). To ` +
				`change it: open its dashboard, click the pencil in the top bar, then the tile's pencil, and choose a size.`; n["text"] != want {
				t.Errorf("notice:\n got %q\nwant %q", n["text"], want)
			}
			t.Logf("NOTICE tile sizes HOPS doesn't know, one tile: %s", n["text"])
			return
		}
	}
	t.Fatal("no tile-size notice")
}
