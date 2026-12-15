package api

import (
	"database/sql"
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
