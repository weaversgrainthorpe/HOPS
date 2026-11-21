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
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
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

// restartRouterWith is restartRouter with the start-up migration's outcome replaced by migration.
func restartRouterWith(t *testing.T, db *sql.DB, migration configdoc.MigrationResult) http.Handler {
	t.Helper()
	svc, err := settings.New(db)
	if err != nil {
		t.Fatal(err)
	}
	store := discovery.NewStore(db)
	cfg := &config.Config{DataDir: t.TempDir()}
	_, h := NewRouter(db, auth.NewService(db), cfg, svc, time.Now(), store, discovery.NewOrchestrator(store, svc), migration)
	return h
}

// A database from the pre-release commits b2cbe73/c4e8ef1 has armed_notices (id, armed_at). The real migrations
// replace it with the (id, text, created_at) table (its rows were ids of a retired notice), so the notices are
// saved, shown across restarts and dismissable — no "could not read its saved notices" banner (fix round 4).
func TestArmedNoticesOldSchemaReplaced(t *testing.T) {
	_, db := setupTestRouter(t)
	for _, s := range []string{
		`DROP TABLE armed_notices`,
		`CREATE TABLE armed_notices (id TEXT PRIMARY KEY, armed_at DATETIME)`,
		`INSERT INTO armed_notices (id, armed_at) VALUES ('retired-notice', CURRENT_TIMESTAMP)`,
	} {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	if err := database.RunMigrations(db); err != nil {
		t.Fatalf("migrations on the old schema: %v", err)
	}
	cols := map[string]bool{}
	rows, err := db.Query(`PRAGMA table_info(armed_notices)`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var (
			cid, notNull, pk int
			name, ctype      string
			dflt             sql.NullString
		)
		if err := rows.Scan(&cid, &name, &ctype, &notNull, &dflt, &pk); err != nil {
			t.Fatal(err)
		}
		cols[name] = true
	}
	rows.Close()
	if !cols["id"] || !cols["text"] || !cols["created_at"] || cols["armed_at"] {
		t.Fatalf("armed_notices columns after migrations: %v", cols)
	}
	if err := database.RunMigrations(db); err != nil { // a second run changes nothing
		t.Fatalf("re-run: %v", err)
	}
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
				!strings.Contains(text, "the details are in Settings › Logs") {
				t.Fatalf("the notice carries raw error text: %q", text)
			}
			return
		}
	}
	t.Fatal("the unsaved notice is not shown")
}
