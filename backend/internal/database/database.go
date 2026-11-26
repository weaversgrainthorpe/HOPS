package database

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/helpers"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"

	_ "modernc.org/sqlite"
)

// Initialize creates and initializes the SQLite database
func Initialize(dbPath string) (*sql.DB, error) {
	// A path is opened as an escaped file: URI, so a ? or # in a folder name
	// is part of the path, not the start of a query or fragment.
	dsn := dbPath
	if dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file:") {
		uri, err := sqliteFileURI(dbPath, "")
		if err != nil {
			return nil, fmt.Errorf("failed to open database: %w", err)
		}
		dsn = uri
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	// Test connection with a timeout to fail fast if database is unreachable
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		db.Close() // #nosec G104 -- Close on an error path or after a read-only/bounded read; the primary error is already surfaced and nothing was written
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	// Enable foreign key enforcement (SQLite disables this by default)
	if _, err := db.Exec("PRAGMA foreign_keys=ON"); err != nil {
		return nil, fmt.Errorf("failed to enable foreign keys: %w", err)
	}

	// Enable WAL mode for better concurrency (allows concurrent reads during writes)
	// The pragma answers with the mode SQLite really uses: it can stay on
	// another one (a network share without shared memory), which is slower and
	// can lock readers out. Never fatal, but never silent: logged, and shown to
	// the admin as a notice.
	var mode string
	if err := db.QueryRow("PRAGMA journal_mode=WAL").Scan(&mode); err != nil {
		return nil, fmt.Errorf("failed to set WAL mode: %w", err)
	}
	if dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file:") {
		if w := journalModeWarning(mode, dbPath); w != "" {
			slog.Warn(w, "component", "database", "journal_mode", mode)
			SharedBackupManager(dbPath).RecordJournalMode(w)
		}
	}

	// Set busy timeout to wait up to 5 seconds if database is locked
	if _, err := db.Exec("PRAGMA busy_timeout=5000"); err != nil {
		return nil, fmt.Errorf("failed to set busy timeout: %w", err)
	}

	// Deleted rows are overwritten with zeros, never left readable in free
	// pages (Task 113: addresses from a file that turned out public). On from
	// the start, so no write made earlier leaves a copy behind when a row
	// moves. The pool has one connection (below), so this holds for every write.
	if _, err := db.Exec("PRAGMA secure_delete=ON"); err != nil {
		return nil, fmt.Errorf("failed to turn on secure delete: %w", err)
	}

	// Set synchronous mode to NORMAL for better performance with WAL
	if _, err := db.Exec("PRAGMA synchronous=NORMAL"); err != nil {
		return nil, fmt.Errorf("failed to set synchronous mode: %w", err)
	}

	// Set connection pool settings - SQLite works best with single writer
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	// Run migrations
	if err := runMigrations(db); err != nil {
		return nil, fmt.Errorf("failed to run migrations: %w", err)
	}

	// Import dashboard icons from the embedded filesystem
	iconsFS, err := fs.Sub(assets.DashboardIcons, "dashboard-icons")
	if err != nil {
		return nil, fmt.Errorf("failed to scope dashboard icons filesystem: %w", err)
	}
	notice, err := ImportDashboardIcons(db, iconsFS)
	if err != nil {
		return nil, fmt.Errorf("failed to import dashboard icons: %w", err)
	}
	// A re-sort that failed, or Other apps that can't be used, never stops HOPS: the admin is told.
	if notice != "" && dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file:") {
		SharedBackupManager(dbPath).RecordAppIcons(notice)
	}

	return db, nil
}

// RunMigrations is the exported entry point so test scaffolding can
// initialise a test database against the same schema production uses,
// instead of hand-rolling a partial CREATE TABLE list that drifts as
// new tables are added.
func RunMigrations(db *sql.DB) error { return runMigrations(db) }

// runMigrations executes database migrations
func runMigrations(db *sql.DB) error {
	// Pre-release 3.2 commits left armed_notices (id, armed_at) in some
	// databases. CREATE IF NOT EXISTS below would keep that shape, so every
	// notice save and read would fail. Its rows are ids of a retired notice:
	// drop it, and the CREATE below makes the (id, text, created_at) table.
	if err := dropOldArmedNotices(db); err != nil {
		return fmt.Errorf("failed to replace the old armed_notices table: %w", err)
	}
	// 3.2 development (Task 142): the remembered addresses from files
	// (file_sites, file_site_upload) are gone; each check looks only at the
	// file given. Dropped with their bytes overwritten.
	if err := dropFileSites(db); err != nil {
		return fmt.Errorf("failed to drop the remembered addresses from files: %w", err)
	}

	migrations := []string{
		// Users table for admin accounts
		`CREATE TABLE IF NOT EXISTS users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT UNIQUE NOT NULL,
			password_hash TEXT NOT NULL,
			must_change_password INTEGER NOT NULL DEFAULT 0,
			created_at DATETIME DEFAULT ` + hopstime.SQLNowDefault + `
		)`,

		// Sessions table for authentication
		`CREATE TABLE IF NOT EXISTS sessions (
			id TEXT PRIMARY KEY,
			user_id INTEGER NOT NULL,
			expires_at DATETIME NOT NULL,
			created_at DATETIME DEFAULT ` + hopstime.SQLNowDefault + `,
			token_hashed INTEGER NOT NULL DEFAULT 0,
			FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
		)`,

		// Config table for dashboard configurations
		`CREATE TABLE IF NOT EXISTS config (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			data TEXT NOT NULL,
			updated_at DATETIME DEFAULT ` + hopstime.SQLNowDefault + `
		)`,

		// Archive of config documents replaced by a schema migration.
		// notes holds what the migration changed (renamed ids, as JSON).
		`CREATE TABLE IF NOT EXISTS config_archive (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			schema INTEGER NOT NULL,
			data TEXT NOT NULL,
			archived_at DATETIME DEFAULT ` + hopstime.SQLNowDefault + `,
			notes TEXT
		)`,

		// Status cache for HTTP checks
		`CREATE TABLE IF NOT EXISTS status_cache (
			entry_id TEXT PRIMARY KEY,
			status TEXT NOT NULL,
			response_time INTEGER,
			last_checked DATETIME DEFAULT ` + hopstime.SQLNowDefault + `
		)`,

		// When each checked tile started failing (dead-link report). Kept in
		// the DB, not memory, so a restart doesn't silently reset the clock. A
		// row exists only while the tile's checks keep failing: the first
		// success deletes it. Times are UTC, marked with a Z (status.Checker).
		`CREATE TABLE IF NOT EXISTS status_failing (
			entry_id TEXT PRIMARY KEY,
			since TEXT NOT NULL,
			last_error TEXT NOT NULL DEFAULT '',
			last_checked TEXT NOT NULL
		)`,

		// When failure tracking began (one row), so the dead-link report can
		// say that older failures may be longer than shown.
		`CREATE TABLE IF NOT EXISTS status_history (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			started_at TEXT NOT NULL
		)`,
		`INSERT OR IGNORE INTO status_history (id, started_at) VALUES (1, ` + hopstime.SQLNow + `)`,

		// Icon categories table
		`CREATE TABLE IF NOT EXISTS icon_categories (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			icon TEXT NOT NULL,
			order_num INTEGER NOT NULL,
			is_preset BOOLEAN NOT NULL DEFAULT 0,
			created_at DATETIME DEFAULT ` + hopstime.SQLNowDefault + `
		)`,

		// Icons table
		`CREATE TABLE IF NOT EXISTS icons (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			icon TEXT NOT NULL,
			category_id TEXT NOT NULL,
			color TEXT,
			image_url TEXT,
			is_preset BOOLEAN NOT NULL DEFAULT 0,
			created_at DATETIME DEFAULT ` + hopstime.SQLNowDefault + `,
			FOREIGN KEY (category_id) REFERENCES icon_categories(id) ON DELETE CASCADE
		)`,

		// Application settings — single key/value table for all admin-configurable
		// runtime settings (port, log level, rate limits, timeouts, upload caps, etc.).
		// Values are stored as TEXT and parsed per-key by the settings package.
		// Defaults are seeded by the settings service on first start.
		`CREATE TABLE IF NOT EXISTS app_settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL,
			updated_at DATETIME DEFAULT ` + hopstime.SQLNowDefault + `
		)`,

		// Network discovery — admin-initiated LAN scans for homelab apps.
		// A scan produces a draft (rows in scan_results); the admin curates
		// the draft and promotes selections to real dashboard tiles. Drafts
		// persist between sessions; deleting a scan cascades to its results.
		`CREATE TABLE IF NOT EXISTS scans (
			id              TEXT PRIMARY KEY,
			created_at      DATETIME NOT NULL DEFAULT ` + hopstime.SQLNowDefault + `,
			created_by      INTEGER,
			cidr            TEXT NOT NULL,
			intensity       TEXT NOT NULL,
			state           TEXT NOT NULL,
			progress_total  INTEGER NOT NULL DEFAULT 0,
			progress_done   INTEGER NOT NULL DEFAULT 0,
			started_at      DATETIME,
			finished_at     DATETIME,
			error_message   TEXT NOT NULL DEFAULT '',
			label           TEXT NOT NULL DEFAULT '',
			internal_domain TEXT NOT NULL DEFAULT '',
			domain_links    TEXT NOT NULL DEFAULT '',
			FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL
		)`,

		`CREATE TABLE IF NOT EXISTS scan_results (
			id               TEXT PRIMARY KEY,
			scan_id          TEXT NOT NULL,
			host             TEXT NOT NULL,
			hostname         TEXT NOT NULL DEFAULT '',
			port             INTEGER NOT NULL,
			detector_id      TEXT NOT NULL,
			confidence       TEXT NOT NULL,
			category         TEXT NOT NULL DEFAULT 'other',
			suggested_name   TEXT NOT NULL,
			suggested_icon   TEXT NOT NULL DEFAULT '',
			suggested_url    TEXT NOT NULL,
			suggested_desc   TEXT NOT NULL DEFAULT '',
			raw_fingerprint  TEXT NOT NULL DEFAULT '{}',
			curate_state     TEXT NOT NULL DEFAULT 'pending',
			curate_overrides TEXT NOT NULL DEFAULT '{}',
			created_at       DATETIME NOT NULL DEFAULT ` + hopstime.SQLNowDefault + `,
			domain_check     TEXT NOT NULL DEFAULT '',
			FOREIGN KEY (scan_id) REFERENCES scans(id) ON DELETE CASCADE
		)`,

		// Results a scan replaced (the same service found again by its name
		// on the internal domain): the old row's name and address and its
		// replacement, so the page and a refusal can say what happened.
		`CREATE TABLE IF NOT EXISTS scan_replaced_results (
			old_id     TEXT PRIMARY KEY,
			scan_id    TEXT NOT NULL,
			name       TEXT NOT NULL DEFAULT '',
			url        TEXT NOT NULL DEFAULT '',
			by_id      TEXT NOT NULL DEFAULT '',
			by_name    TEXT NOT NULL DEFAULT '',
			by_url     TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL DEFAULT ` + hopstime.SQLNowDefault + `,
			FOREIGN KEY (scan_id) REFERENCES scans(id) ON DELETE CASCADE
		)`,

		// Phase 4: admin-defined detectors. Same matching grammar as the
		// bundled httpFingerprintDetector. Stored with JSON-encoded array
		// columns (ports / paths / signatures) because the admin never
		// edits this table directly — the GUI form translates between
		// structured fields and the JSON encoding.
		`CREATE TABLE IF NOT EXISTS user_detectors (
			id              TEXT PRIMARY KEY,
			name            TEXT NOT NULL,
			icon            TEXT NOT NULL DEFAULT '',
			category        TEXT NOT NULL DEFAULT 'other',
			description     TEXT NOT NULL DEFAULT '',
			ports           TEXT NOT NULL DEFAULT '[]',
			paths           TEXT NOT NULL DEFAULT '[]',
			url_path        TEXT NOT NULL DEFAULT '',
			body_contains   TEXT NOT NULL DEFAULT '[]',
			title_contains  TEXT NOT NULL DEFAULT '[]',
			header_keys     TEXT NOT NULL DEFAULT '[]',
			favicon_hashes  TEXT NOT NULL DEFAULT '[]',
			confidence      TEXT NOT NULL DEFAULT 'medium',
			enabled         INTEGER NOT NULL DEFAULT 1,
			created_at      DATETIME NOT NULL DEFAULT ` + hopstime.SQLNowDefault + `,
			updated_at      DATETIME NOT NULL DEFAULT ` + hopstime.SQLNowDefault + `,
			created_by      INTEGER,
			FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL
		)`,

		// One-time notices (e.g. upload-defaults-moved-v3) the user has
		// dismissed; a dismissed notice is never shown again.
		`CREATE TABLE IF NOT EXISTS dismissed_notices (
			id           TEXT PRIMARY KEY,
			dismissed_at DATETIME DEFAULT ` + hopstime.SQLNowDefault + `
		)`,

		// One-time notices that report something that happened once (tile
		// sizes normalised, folders made bigger on the move to 3.2): kept
		// here until the user dismisses them, so a restart before they are
		// seen never loses them.
		`CREATE TABLE IF NOT EXISTS armed_notices (
			id         TEXT PRIMARY KEY,
			text       TEXT NOT NULL,
			created_at DATETIME DEFAULT ` + hopstime.SQLNowDefault + `
		)`,

		// Server-side secrets generated once per install, never set by env
		// or by hand (e.g. csrf_hmac: the key that binds a CSRF token to its
		// session). Created on first use.
		`CREATE TABLE IF NOT EXISTS server_secrets (
			name       TEXT PRIMARY KEY,
			value      BLOB NOT NULL,
			created_at DATETIME DEFAULT ` + hopstime.SQLNowDefault + `
		)`,

		// One-time markers (signout.go): e.g. that the sign-in dialog must
		// say why everyone was signed out by the 3.2 upgrade.
		`CREATE TABLE IF NOT EXISTS once_markers (
			name       TEXT PRIMARY KEY,
			state      TEXT NOT NULL,
			updated_at DATETIME DEFAULT ` + hopstime.SQLNowDefault + `
		)`,

		// Indexes for faster lookups
		`CREATE INDEX IF NOT EXISTS idx_icons_category ON icons(category_id)`,
		`CREATE INDEX IF NOT EXISTS idx_icons_preset ON icons(is_preset)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_expires_at ON sessions(expires_at)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_user_id ON sessions(user_id)`,
		`CREATE INDEX IF NOT EXISTS idx_scans_created_at ON scans(created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_scans_state ON scans(state)`,
		`CREATE INDEX IF NOT EXISTS idx_scan_results_scan_id ON scan_results(scan_id)`,
		`CREATE INDEX IF NOT EXISTS idx_scan_replaced_results_scan_id ON scan_replaced_results(scan_id)`,
		`CREATE INDEX IF NOT EXISTS idx_user_detectors_enabled ON user_detectors(enabled)`,
	}

	for _, migration := range migrations {
		if _, err := db.Exec(migration); err != nil {
			return fmt.Errorf("migration failed: %w", err)
		}
	}

	// Additive column migrations for user_detectors that landed after
	// the initial schema. addColumnIfMissing is idempotent: a no-op on
	// fresh installs (CREATE TABLE could have declared the column,
	// but we keep the migration here so older installs upgrade).
	// favicon_hashes ("Favicon hashes", released in 3.0) is no longer read
	// or written since 3.2 (apps are no longer recognised by their icon);
	// the column stays so no released data is dropped.
	if err := addColumnIfMissing(db, "user_detectors", "favicon_hashes", "TEXT NOT NULL DEFAULT '[]'"); err != nil {
		return fmt.Errorf("failed to add user_detectors.favicon_hashes column: %w", err)
	}

	// 3.2: detector regexp patterns, certificate-name rules and the
	// built-in base hash. Forward-only and idempotent.
	for _, col := range []struct{ name, def string }{
		{"body_patterns", "TEXT NOT NULL DEFAULT '[]'"},
		{"title_patterns", "TEXT NOT NULL DEFAULT '[]'"},
		{"header_patterns", "TEXT NOT NULL DEFAULT '[]'"},
		{"cert_names", "TEXT NOT NULL DEFAULT '[]'"},
		{"cert_patterns", "TEXT NOT NULL DEFAULT '[]'"},
		{"base_hash", "TEXT NOT NULL DEFAULT ''"},
	} {
		if err := addColumnIfMissing(db, "user_detectors", col.name, col.def); err != nil {
			return fmt.Errorf("failed to add user_detectors.%s column: %w", col.name, err)
		}
	}

	// 3.2: your own discovery categories. CREATE IF NOT EXISTS, so a 3.1
	// database gains the table and a re-run changes nothing.
	for _, stmt := range []string{
		// Your own discovery categories (Settings › Discovery › Detectors);
		// the built-in ones stay in code. Additive: rows elsewhere keep
		// their category slugs untouched.
		`CREATE TABLE IF NOT EXISTS discovery_categories (
			slug       TEXT PRIMARY KEY,
			name       TEXT NOT NULL,
			icon       TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL DEFAULT ` + hopstime.SQLNowDefault + `
		)`,
		// 3.2 (Task 114): addresses a scan or a file check found answering
		// but didn't list, because the answer isn't a web page a person can
		// open (a 405, JSON, a port that doesn't speak HTTP), each with the
		// reason, so Settings › Discovery › Diagnostics shows them. Deleted
		// with the scan.
		`CREATE TABLE IF NOT EXISTS scan_left_out (
			id         TEXT PRIMARY KEY,
			scan_id    TEXT NOT NULL,
			host       TEXT NOT NULL,
			hostname   TEXT NOT NULL DEFAULT '',
			port       INTEGER NOT NULL,
			url        TEXT NOT NULL DEFAULT '',
			reason     TEXT NOT NULL,
			created_at DATETIME NOT NULL DEFAULT ` + hopstime.SQLNowDefault + `,
			FOREIGN KEY (scan_id) REFERENCES scans(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_scan_left_out_scan_id ON scan_left_out(scan_id)`,
		// 3.2 (Task 116): what each scan did with this computer's gateway
		// (usually the router): its address, the ports that answered, or why
		// it wasn't found, for Diagnostics. Deleted with the scan.
		`CREATE TABLE IF NOT EXISTS scan_gateway (
			scan_id  TEXT PRIMARY KEY,
			address  TEXT NOT NULL DEFAULT '',
			name     TEXT NOT NULL DEFAULT '',
			kind     TEXT NOT NULL DEFAULT '',
			state    TEXT NOT NULL,
			problem  TEXT NOT NULL DEFAULT '',
			in_range INTEGER NOT NULL DEFAULT 0,
			answered TEXT NOT NULL DEFAULT '[]',
			FOREIGN KEY (scan_id) REFERENCES scans(id) ON DELETE CASCADE
		)`,
		// 3.2 (Task 119): machines a scan ran out of time on, or whose ports
		// stopped answering, so the scan's warning names them and
		// Diagnostics says what HOPS couldn't finish. Deleted with the scan.
		`CREATE TABLE IF NOT EXISTS scan_slow_hosts (
			scan_id       TEXT NOT NULL,
			host          TEXT NOT NULL,
			hostname      TEXT NOT NULL DEFAULT '',
			out_of_time   INTEGER NOT NULL DEFAULT 0,
			before_ports  INTEGER NOT NULL DEFAULT 0,
			stopped_ports TEXT NOT NULL DEFAULT '[]',
			PRIMARY KEY (scan_id, host),
			FOREIGN KEY (scan_id) REFERENCES scans(id) ON DELETE CASCADE
		)`,
		// 3.2 (Task 126): what one "From your file" check said, so its results
		// page says it, also after a restart: the upload that started it (its
		// counts, '' on Check again) and the check's own counts ('' until it
		// ends). Counts only, never an address. Deleted with the scan.
		`CREATE TABLE IF NOT EXISTS scan_file_check (
			scan_id TEXT PRIMARY KEY,
			upload  TEXT NOT NULL DEFAULT '',
			summary TEXT NOT NULL DEFAULT '',
			FOREIGN KEY (scan_id) REFERENCES scans(id) ON DELETE CASCADE
		)`,
		// 3.2 (Task 142): every address of a "From your file" check that
		// didn't become a row, in its group with why (discovery/filesites.go
		// FileGroup*), so nothing is only counted. Public sites by host name
		// only. Deleted with the scan.
		`CREATE TABLE IF NOT EXISTS scan_file_entries (
			scan_id TEXT NOT NULL,
			grp     TEXT NOT NULL,
			seq     INTEGER NOT NULL,
			address TEXT NOT NULL,
			reason  TEXT NOT NULL DEFAULT '',
			PRIMARY KEY (scan_id, seq),
			FOREIGN KEY (scan_id) REFERENCES scans(id) ON DELETE CASCADE
		)`,
		// 3.2 (Task 161): every warning a scan or a check raised, so its
		// results page still says them after HOPS restarts (never a clean
		// page standing in for one that had problems). Deleted with the scan.
		`CREATE TABLE IF NOT EXISTS scan_warnings (
			scan_id TEXT NOT NULL,
			seq     INTEGER NOT NULL,
			message TEXT NOT NULL,
			-- kind: '' for most; 'names-missing' when names couldn't be
			-- looked up (the page's Your domain line says so, typed).
			kind    TEXT NOT NULL DEFAULT '',
			PRIMARY KEY (scan_id, seq),
			UNIQUE (scan_id, message),
			FOREIGN KEY (scan_id) REFERENCES scans(id) ON DELETE CASCADE
		)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("failed to create discovery tables: %w", err)
		}
	}
	// 3.2: computers paired with the HOPS helper (helpers) and their
	// one-time pairing codes (helper_codes; hashes only). The statements
	// live with the helpers package; CREATE IF NOT EXISTS.
	for _, stmt := range helpers.Schema {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("failed to create helper tables: %w", err)
		}
	}
	// helpers.paired_at (3.2, added during 3.2 development): when a code was
	// last used for the computer. Nullable: a row without it reads as paired
	// when it was added.
	if err := addColumnIfMissing(db, "helpers", "paired_at", "DATETIME"); err != nil {
		return fmt.Errorf("failed to add helpers.paired_at column: %w", err)
	}

	// Add must_change_password column to existing users tables (idempotent upgrade)
	if err := addColumnIfMissing(db, "users", "must_change_password", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return fmt.Errorf("failed to add must_change_password column: %w", err)
	}

	// Discovery feature additive columns. Each is a fresh-install no-op
	// (CREATE TABLE already declares it) and an upgrade-only ALTER for
	// existing databases.
	if err := addColumnIfMissing(db, "scan_results", "category", "TEXT NOT NULL DEFAULT 'other'"); err != nil {
		return fmt.Errorf("failed to add scan_results.category column: %w", err)
	}
	if err := addColumnIfMissing(db, "scans", "internal_domain", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return fmt.Errorf("failed to add scans.internal_domain column: %w", err)
	}
	// scans.domain_links (Task 138): the domain a network scan tried links
	// on ('' when Your domain was off), so its page can say "nothing to try".
	if err := addColumnIfMissing(db, "scans", "domain_links", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return fmt.Errorf("failed to add scans.domain_links column: %w", err)
	}
	// scans.keeps_warnings (Task 161): 1 for a scan whose warnings are saved
	// with it (scan_warnings); 0 for one made before 3.2, whose warnings were
	// held only until HOPS restarted; 2 for one where a warning couldn't be
	// saved. Its page says when they may be missing (0 or 2).
	if err := addColumnIfMissing(db, "scans", "keeps_warnings", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return fmt.Errorf("failed to add scans.keeps_warnings column: %w", err)
	}
	// scan_results.domain_check (Task 138): what a scan's check of the row's
	// link on Your domain found (JSON), '' when there was none.
	if err := addColumnIfMissing(db, "scan_results", "domain_check", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return fmt.Errorf("failed to add scan_results.domain_check column: %w", err)
	}

	// sessions.last_used_at (optional idle sign-out, auth.session_idle_hours).
	// Nullable: a row from before the column counts from its first use after it.
	if err := addColumnIfMissing(db, "sessions", "last_used_at", "DATETIME"); err != nil {
		return fmt.Errorf("failed to add sessions.last_used_at column: %w", err)
	}

	// 3.2: session tokens are stored hashed (auth.HashSessionToken); see
	// signout.go. Raw sign-ins from before are ended (everyone signs in
	// again once), and the server secrets are made afresh, once.
	if err := signOutRawSessions(db); err != nil {
		return err
	}

	// config_archive.notes (v3 migration renames). Nullable, no default.
	if err := addColumnIfMissing(db, "config_archive", "notes", "TEXT"); err != nil {
		return fmt.Errorf("failed to add config_archive.notes column: %w", err)
	}

	// status_cache.detail (3.2): why a check failed, or the note on an
	// accepted answer. Default '' so older rows read as "no reason recorded".
	if err := addColumnIfMissing(db, "status_cache", "detail", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return fmt.Errorf("failed to add status_cache.detail column: %w", err)
	}

	// Create default admin user if none exists
	var count int
	err := db.QueryRow("SELECT COUNT(*) FROM users").Scan(&count)
	if err != nil {
		return fmt.Errorf("failed to check users: %w", err)
	}

	if count == 0 {
		// Default password: "admin" - must be changed on first login
		// This is bcrypt hash of "admin"
		defaultHash := "$2a$10$trkEbQD4PIkE23o.7Gn4TOBCOYo48m70IlqFpJZH98JcIi1s6oeTG"
		_, err := db.Exec(
			"INSERT INTO users (username, password_hash, must_change_password) VALUES (?, ?, 1)",
			"admin", defaultHash,
		)
		if err != nil {
			return fmt.Errorf("failed to create default admin user: %w", err)
		}
	}

	// Seed the built-in icon categories and icons (every start: INSERT OR IGNORE, so an
	// upgrade gets new ones, such as Discovered, and the admin's changes are kept)
	if err := seedIconData(db); err != nil {
		return fmt.Errorf("failed to seed icon data: %w", err)
	}

	// Initialize empty config if none exists
	var configCount int
	err = db.QueryRow("SELECT COUNT(*) FROM config").Scan(&configCount)
	if err != nil {
		return fmt.Errorf("failed to check config: %w", err)
	}

	// A fresh data dir (no config row) is seeded with the native v3 Sample,
	// verified first, so a fresh install never runs the v2→v3 converter and
	// never archives an "original". An existing config row is never touched.
	// The seeding also records that the sample dashboards are there, so the
	// one-time add for upgrades (AddSampleOnce) never adds them again.
	if configCount == 0 {
		doc, err := SampleDoc()
		if err != nil {
			return fmt.Errorf("failed to create default config: %w", err)
		}
		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("failed to create default config: %w", err)
		}
		defer tx.Rollback() // #nosec G104 -- no-op after Commit; on an error path the primary error is returned
		if err := configdoc.Save(tx, doc); err != nil {
			return fmt.Errorf("failed to create default config: %w", err)
		}
		if err := markSampleAdded(tx); err != nil {
			return fmt.Errorf("failed to create default config: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("failed to create default config: %w", err)
		}
	}

	return nil
}

// ResetConfig resets the configuration to the default state: the shipped v3
// Sample, verified before it is written. Any failure is returned (the caller
// shows it) and nothing is written.
func ResetConfig(db *sql.DB) error {
	return resetConfigFrom(db, SampleConfig)
}

func resetConfigFrom(db *sql.DB, raw string) error {
	doc, err := parseSample(raw)
	if err != nil {
		return err
	}
	// The Sample's revisions are raised past the current data's highest, so an
	// editor still open somewhere can't save over the reset because its old
	// base revision equals a Sample one (configdoc/revisions.go). Unreadable
	// current data has no revision an editor could hold.
	if cur, lerr := configdoc.Load(db); lerr == nil {
		configdoc.RaiseRevisions(doc, configdoc.HighestRevision(cur))
	}
	// The reset writes the sample dashboards, so it also records that they are there (as a fresh
	// install does): the upgrade's one-time add (AddSampleOnce) then never adds a second pair.
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() // #nosec G104 -- no-op after Commit; on an error path the primary error is returned
	if err := configdoc.Save(tx, doc); err != nil {
		return err
	}
	if err := markSampleAdded(tx); err != nil {
		return fmt.Errorf("couldn't record that the sample is there: %w", err)
	}
	return tx.Commit()
}

// dropFileSites drops the tables of addresses remembered from files (3.2
// development, before Task 142). secure_delete is on from Initialize, so
// their rows are deleted first to overwrite their bytes; it changes nothing
// when they aren't there.
func dropFileSites(db *sql.DB) error {
	for _, table := range []string{"file_sites", "file_site_upload"} {
		exists, err := tableExists(db, table)
		if err != nil {
			return err
		}
		if !exists {
			continue
		}
		if _, err := db.Exec(`DELETE FROM ` + table); err != nil { // #nosec G202 -- a fixed list
			return err
		}
		if _, err := db.Exec(`DROP TABLE ` + table); err != nil { // #nosec G202 -- a fixed list
			return err
		}
	}
	return nil
}

// dropOldArmedNotices drops armed_notices when it exists without a text
// column (the pre-release shape); otherwise it changes nothing.
func dropOldArmedNotices(db *sql.DB) error {
	cols, err := tableColumns(db, "armed_notices")
	if err != nil {
		return err
	}
	if len(cols) == 0 || cols["text"] {
		return nil // absent (created below) or already the current shape
	}
	_, err = db.Exec(`DROP TABLE armed_notices`)
	return err
}

// tableColumns returns the column names of table (empty when it does not
// exist).
func tableColumns(db *sql.DB, table string) (map[string]bool, error) {
	rows, err := db.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols := map[string]bool{}
	for rows.Next() {
		var (
			cid       int
			name      string
			ctype     string
			notNull   int
			dfltValue sql.NullString
			pk        int
		)
		if err := rows.Scan(&cid, &name, &ctype, &notNull, &dfltValue, &pk); err != nil {
			return nil, err
		}
		cols[name] = true
	}
	return cols, rows.Err()
}

// addColumnIfMissing adds a column to a table only if it doesn't already exist.
// SQLite doesn't support "ALTER TABLE ... ADD COLUMN IF NOT EXISTS", so we
// check the table info first.
func addColumnIfMissing(db *sql.DB, table, column, definition string) error {
	cols, err := tableColumns(db, table)
	if err != nil {
		return err
	}
	if cols[column] {
		return nil // already exists
	}
	_, err = db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, column, definition))
	return err
}

// journalModeWarning says what is wrong when SQLite did not switch to WAL,
// or "" when it did. mode is what PRAGMA journal_mode=WAL answered.
func journalModeWarning(mode, dbPath string) string {
	if strings.EqualFold(mode, "wal") {
		return ""
	}
	if mode == "" {
		mode = "unknown"
	}
	return fmt.Sprintf("the database is using journal mode %q instead of WAL (data folder %s). This can happen when the data folder is on a network share. "+
		"HOPS still works, but it is slower and readers can be blocked while it saves; keep the data folder on a local disk", mode, filepath.Dir(dbPath))
}
