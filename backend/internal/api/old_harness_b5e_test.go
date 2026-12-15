package api

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// TEMPORARY (Task 3.12 b5f): the old test harness, kept only while the test files still on it move to the
// tables harness (setupTestRouterCfg) batch by batch. It builds a router on an old-schema memory database and
// never hands it the tables (no SetStore), so its tests reach the old single-document handlers, which HOPS itself
// never runs. This file is deleted in b5e part 2, with those handlers. Nothing new is written on it.

func setupOldHarnessForB5e(t *testing.T) (http.Handler, *sql.DB) {
	t.Helper()
	_, h, db := setupOldHarnessForB5eCfg(t, "", nil, nil, t.TempDir(), nil, nil)
	return h, db
}

func setupOldHarnessForB5eWithMigration(t *testing.T, override *configdoc.MigrationResult) (http.Handler, *sql.DB) {
	t.Helper()
	_, h, db := setupOldHarnessForB5eCfg(t, "", override, nil, t.TempDir(), nil, nil)
	return h, db
}

func setupOldHarnessForB5eSeeded(t *testing.T, storedConfig string) (http.Handler, *sql.DB) {
	t.Helper()
	_, h, db := setupOldHarnessForB5eCfg(t, storedConfig, nil, nil, t.TempDir(), nil, nil)
	return h, db
}

func setupOldHarnessForB5eWithSettingsRows(t *testing.T, storedConfig string, override *configdoc.MigrationResult, settingsRows map[string]string) (http.Handler, *sql.DB) {
	t.Helper()
	_, h, db := setupOldHarnessForB5eCfg(t, storedConfig, override, settingsRows, t.TempDir(), nil, nil)
	return h, db
}

func setupOldHarnessForB5eInDir(t *testing.T, dataDir string) (*Router, http.Handler, *sql.DB) {
	t.Helper()
	return setupOldHarnessForB5eCfg(t, "", nil, nil, dataDir, nil, nil)
}

func setupOldHarnessForB5eCore(t *testing.T, storedConfig string, override *configdoc.MigrationResult, settingsRows map[string]string, dataDir string) (*Router, http.Handler, *sql.DB) {
	t.Helper()
	return setupOldHarnessForB5eCfg(t, storedConfig, override, settingsRows, dataDir, nil, nil)
}

func setupOldHarnessForB5eCfg(t *testing.T, storedConfig string, override *configdoc.MigrationResult, settingsRows map[string]string, dataDir string, tweak func(*config.Config), storeDB *sql.DB) (*Router, http.Handler, *sql.DB) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	// Pin to a single connection. With an in-memory SQLite the
	// connection pool can hand a goroutine a fresh empty DB because
	// each new `:memory:` connection opens its own database. The
	// discovery orchestrator fires a background goroutine on Submit
	// that hits a different pooled connection — without this cap it
	// sees "no such table: scans" intermittently. Production uses a
	// file path so the pool is safe; tests are the only place this
	// matters.
	db.SetMaxOpenConns(1)

	// Enable foreign keys
	db.Exec("PRAGMA foreign_keys=ON")

	schema := []string{
		`CREATE TABLE users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT UNIQUE NOT NULL,
			password_hash TEXT NOT NULL,
			must_change_password INTEGER NOT NULL DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE sessions (
			id TEXT PRIMARY KEY,
			user_id INTEGER NOT NULL,
			expires_at DATETIME NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE config (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			data TEXT NOT NULL,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE icon_categories (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			icon TEXT NOT NULL,
			order_num INTEGER NOT NULL,
			is_preset BOOLEAN NOT NULL DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE icons (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			icon TEXT NOT NULL,
			category_id TEXT NOT NULL,
			color TEXT,
			image_url TEXT,
			is_preset BOOLEAN NOT NULL DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (category_id) REFERENCES icon_categories(id) ON DELETE CASCADE
		)`,
		// The built-in Uploads category, as database.seedIconData makes it.
		`INSERT INTO icon_categories (id, name, icon, order_num, is_preset) VALUES ('uploads', 'Uploads', 'mdi:cloud-upload-outline', -1, 1)`,
		`CREATE TABLE app_settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
	}
	for _, s := range schema {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}

	// Run the production migrations on top of the hand-rolled minimal
	// schema. CREATE TABLE IF NOT EXISTS is idempotent so this is
	// safe; the migrations add discovery tables (scans, scan_results,
	// user_detectors) that the hand-rolled list above doesn't cover.
	// Without this, smoke tests against discovery routes would 500
	// because the tables don't exist.
	// (Their seeded admin isn't used: signing in is the store's, testSignIns.)
	if err := database.RunMigrations(db); err != nil {
		t.Fatalf("database.RunMigrations: %v", err)
	}

	// Create default config
	db.Exec(`INSERT INTO config (id, data) VALUES (1, '{"dashboards":[],"theme":{"mode":"dark"}}')`)
	if storedConfig != "" {
		if _, err := db.Exec(`INSERT OR REPLACE INTO config (id, data) VALUES (1, ?)`, storedConfig); err != nil {
			t.Fatalf("seed stored config: %v", err)
		}
	}

	migration, err := configdoc.MigrateOnStartup(db)
	if err != nil {
		t.Fatalf("configdoc.MigrateOnStartup: %v", err)
	}
	if override != nil {
		migration = *override
	}

	cfg := &config.Config{
		DataDir: dataDir,
	}
	if tweak != nil {
		tweak(cfg)
	}

	settingsSvc := testLiveSettings(t, storeDB, settingsRows)

	authService := testSignIns(t, settingsSvc)
	discoveryOrch := discovery.NewOrchestrator(testScanSink(t, settingsSvc), settingsSvc)
	discoveryOrch.LookUpGatewayWith(discovery.NoGateway) // a test scan never contacts the real router
	r, router := NewRouter(db, authService, cfg, settingsSvc, time.Now(), discoveryOrch, migration)
	r.importFetch = noOutsideFetch(t) // no test contacts anything outside this computer (import_fetch_guard_test.go)

	return r, router, db
}

// restartOldRouterForB5e builds a fresh Router over the same database, as a process
// restart would (the startup migration is a no-op on a v3 document).
func restartOldRouterForB5e(t *testing.T, db *sql.DB) http.Handler {
	t.Helper()
	migration, err := configdoc.MigrateOnStartup(db)
	if err != nil {
		t.Fatal(err)
	}
	svc := testLiveSettings(t, nil, nil)
	cfg := &config.Config{DataDir: t.TempDir()}
	r, h := NewRouter(db, restartSignIns(t, svc), cfg, svc, time.Now(), testOrchestrator(t, svc), migration)
	r.importFetch = noOutsideFetch(t) // no test contacts anything outside this computer (import_fetch_guard_test.go)
	return h
}

// restartOldRouterInDirForB5e is restartOldRouterForB5e over the same data folder, also returning the *Router.
func restartOldRouterInDirForB5e(t *testing.T, db *sql.DB, dir string) (*Router, http.Handler) {
	t.Helper()
	migration, err := configdoc.MigrateOnStartup(db)
	if err != nil {
		t.Fatal(err)
	}
	svc := testLiveSettings(t, nil, nil)
	r, h := NewRouter(db, restartSignIns(t, svc), &config.Config{DataDir: dir}, svc, time.Now(), testOrchestrator(t, svc), migration)
	r.importFetch = noOutsideFetch(t) // no test contacts anything outside this computer (import_fetch_guard_test.go)
	return r, h
}

// The old harness's seeding and reading of the old single document (Task 3.12 b5f), for the tests still on it.

// seed replaces the stored dashboards with d1 (revision 1): legacyDash
// migrated to v3, written straight to the stored document.
func seedOldForB5e(t *testing.T, db *sql.DB) {
	t.Helper()
	doc, err := configdoc.MigrateV2(configdoc.Obj{"dashboards": []any{legacyDash("First")}})
	if err != nil {
		t.Fatal(err)
	}
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
}

// addD2 appends dashboard d2 (legacyDashWithID migrated to v3, revision 1)
// to the stored document.
func addD2OldForB5e(t *testing.T, db *sql.DB) {
	t.Helper()
	conv, err := configdoc.ConvertDashboardV2(legacyDashWithID("d2", "Second"))
	if err != nil {
		t.Fatal(err)
	}
	doc := storedDocOldForB5e(t, db)
	doc["dashboards"] = append(doc["dashboards"].([]any), conv)
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
}

func storedRawOldForB5e(db interface {
	QueryRow(string, ...any) *sql.Row
}) string {
	var s string
	db.QueryRow("SELECT data FROM config WHERE id = 1").Scan(&s)
	return s
}

// storedDash is dashboard id of the stored old document.
func storedDashOldForB5e(t *testing.T, db *sql.DB, id string) configdoc.Obj {
	t.Helper()
	doc, err := configdoc.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	d, ok := storedDashboards(doc)[id]
	if !ok {
		t.Fatalf("dashboard %s missing", id)
	}
	return d
}

// seedTwo stores two dashboards, d1 at /first (order 1) and d2 at /second
// (order 0), plus the showcase: d2 is first in display order.
func seedTwoOldForB5e(t *testing.T, db *sql.DB) {
	t.Helper()
	a, b := legacyDash("First"), legacyDash("Second")
	a["path"], a["order"] = "/first", 1
	b["id"], b["path"], b["order"] = "d2", "/second", 0
	b["tabs"].([]interface{})[0].(map[string]interface{})["id"] = "t2"
	b["tabs"].([]interface{})[0].(map[string]interface{})["groups"].([]interface{})[0].(map[string]interface{})["id"] = "g2"
	b["tabs"].([]interface{})[0].(map[string]interface{})["groups"].([]interface{})[0].(map[string]interface{})["entries"].([]interface{})[0].(map[string]interface{})["id"] = "e2"
	doc, err := configdoc.MigrateV2(configdoc.Obj{"dashboards": []any{a, b}})
	if err != nil {
		t.Fatal(err)
	}
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	addShowcaseOldForB5e(t, db)
}

// addDash stores one more dashboard (id, name) after the others.
func addDashOldForB5e(t *testing.T, db *sql.DB, id, name string) {
	t.Helper()
	conv, err := configdoc.ConvertDashboardV2(legacyDashWithID(id, name))
	if err != nil {
		t.Fatal(err)
	}
	doc := storedDocOldForB5e(t, db)
	doc["dashboards"] = append(doc["dashboards"].([]any), conv)
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
}

// addShowcase stores the Showcase dashboard s1 (a grid tab with a Large tile
// at its root and a folder holding a sub-folder) after the existing ones,
// directly in the stored document.
func addShowcaseOldForB5e(t *testing.T, db *sql.DB) {
	t.Helper()
	doc := storedDocOldForB5e(t, db)
	var s1 configdoc.Obj
	if err := json.Unmarshal([]byte(`{
		"id": "s1", "name": "Showcase", "path": "/showcase", "revision": 3,
		"settings": {"statusChecksEnabled": null, "statusCheckIntervalMinutes": null, "statusCheckTimeoutSeconds": null,
			"editIdleTimeoutMinutes": null, "animatedFolderBackgrounds": null},
		"tabs": [{"id": "s1-t1", "name": "Grid",
			"root": {"columns": 48, "children": [
				{"id": "s1-e1", "kind": "tile", "name": "Big", "url": "http://big", "size": "large", "placement": {"x": 6, "y": 10, "w": 8, "h": 8, "z": 2}},
				{"id": "s1-f1", "kind": "folder", "name": "Outer", "display": "expanded", "shape": "rounded", "showTitle": true,
				 "size": "medium", "contentSize": "medium",
				 "placement": {"x": 20, "y": 0, "w": 16, "h": 12},
				 "content": {"children": [
					{"id": "s1-f2", "kind": "folder", "name": "Inner", "size": "medium", "contentSize": "small",
					 "content": {"children": []}}]}}]}}]}`), &s1); err != nil {
		t.Fatal(err)
	}
	doc["dashboards"] = append(doc["dashboards"].([]any), s1)
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
}

func storedDocOldForB5e(t *testing.T, db *sql.DB) configdoc.Obj {
	t.Helper()
	doc, err := configdoc.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// The old harness's writes on the old wire (schema 3, layoutVersion, settings beside the dashboard), for the tests
// still on it (Task 3.12 b5f).

// v3Body returns the stored dashboard id as a plain JSON-decoded map (a deep
// copy), ready to edit and send as a v3 PUT.
func v3BodyOldForB5e(t *testing.T, c *apiClient, id string) map[string]interface{} {
	t.Helper()
	v := getView(t, c)
	for _, d := range v["dashboards"].([]interface{}) {
		if dm := d.(map[string]interface{}); dm["id"] == id {
			b, _ := json.Marshal(dm)
			var out map[string]interface{}
			_ = json.Unmarshal(b, &out)
			return out
		}
	}
	t.Fatalf("dashboard %s not in GET /api/config", id)
	return nil
}

func v3PutOldForB5e(c *apiClient, id string, d map[string]interface{}, rev interface{}) (int, map[string]interface{}) {
	return c.do("PUT", "/api/dashboards/"+id, map[string]interface{}{"schema": 3, "dashboard": d, "revision": rev, "layoutVersion": configdoc.LayoutVersion})
}

// putSettings saves a dashboard's own settings the way the editor's Save
// does: PUT /api/dashboards/{id} with the dashboard as it is and the setting
// changes beside it (an absent key is unchanged, null resets it to inherit).
func putSettingsOldForB5e(t *testing.T, c *apiClient, id string, overrides map[string]interface{}, rev interface{}) (int, map[string]interface{}) {
	t.Helper()
	return c.do("PUT", "/api/dashboards/"+id, map[string]interface{}{"schema": 3, "dashboard": v3BodyOldForB5e(t, c, id), "revision": rev,
		"layoutVersion": configdoc.LayoutVersion, "settings": overrides})
}

func currentRevOldForB5e(t *testing.T, c *apiClient, id string) int {
	t.Helper()
	n, _ := intRevision(v3BodyOldForB5e(t, c, id)["revision"])
	return n
}

// seededFolderAndTileOldForB5e is d1's first folder and the first tile in it, from a v3BodyOldForB5e copy (the old
// document's shape).
func seededFolderAndTileOldForB5e(d map[string]interface{}) (folder, tile map[string]interface{}) {
	kids := d["tabs"].([]interface{})[0].(map[string]interface{})["root"].(map[string]interface{})["children"].([]interface{})
	folder = kids[0].(map[string]interface{})
	tile = folder["content"].(map[string]interface{})["children"].([]interface{})[0].(map[string]interface{})
	return folder, tile
}
