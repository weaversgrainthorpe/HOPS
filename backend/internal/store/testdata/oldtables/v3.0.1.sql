-- The tables HOPS 3.0.1 makes, copied word for word from `git show v3.0.1:backend/internal/database/database.go`
-- (runMigrations: each CREATE, then each addColumnIfMissing as the ALTER it runs on an older database)
-- and, where the release has it, backend/internal/settings/settings.go. Never edited by hand.
CREATE TABLE IF NOT EXISTS users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT UNIQUE NOT NULL,
			password_hash TEXT NOT NULL,
			must_change_password INTEGER NOT NULL DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);

CREATE TABLE IF NOT EXISTS sessions (
			id TEXT PRIMARY KEY,
			user_id INTEGER NOT NULL,
			expires_at DATETIME NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
		);

CREATE TABLE IF NOT EXISTS config (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			data TEXT NOT NULL,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);

CREATE TABLE IF NOT EXISTS config_archive (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			schema INTEGER NOT NULL,
			data TEXT NOT NULL,
			archived_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			notes TEXT
		);

CREATE TABLE IF NOT EXISTS status_cache (
			entry_id TEXT PRIMARY KEY,
			status TEXT NOT NULL,
			response_time INTEGER,
			last_checked DATETIME DEFAULT CURRENT_TIMESTAMP
		);

CREATE TABLE IF NOT EXISTS status_failing (
			entry_id TEXT PRIMARY KEY,
			since TEXT NOT NULL,
			last_error TEXT NOT NULL DEFAULT '',
			last_checked TEXT NOT NULL
		);

CREATE TABLE IF NOT EXISTS status_history (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			started_at TEXT NOT NULL
		);

CREATE TABLE IF NOT EXISTS icon_categories (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			icon TEXT NOT NULL,
			order_num INTEGER NOT NULL,
			is_preset BOOLEAN NOT NULL DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);

CREATE TABLE IF NOT EXISTS icons (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			icon TEXT NOT NULL,
			category_id TEXT NOT NULL,
			color TEXT,
			image_url TEXT,
			is_preset BOOLEAN NOT NULL DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (category_id) REFERENCES icon_categories(id) ON DELETE CASCADE
		);

CREATE TABLE IF NOT EXISTS app_settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);

CREATE TABLE IF NOT EXISTS scans (
			id              TEXT PRIMARY KEY,
			created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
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
			FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL
		);

CREATE TABLE IF NOT EXISTS scan_results (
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
			created_at       DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (scan_id) REFERENCES scans(id) ON DELETE CASCADE
		);

CREATE TABLE IF NOT EXISTS user_detectors (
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
			created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			created_by      INTEGER,
			FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL
		);

CREATE TABLE IF NOT EXISTS dismissed_notices (
			id           TEXT PRIMARY KEY,
			dismissed_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);

CREATE TABLE IF NOT EXISTS server_secrets (
			name       TEXT PRIMARY KEY,
			value      BLOB NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);

CREATE INDEX IF NOT EXISTS idx_icons_category ON icons(category_id);

CREATE INDEX IF NOT EXISTS idx_icons_preset ON icons(is_preset);

CREATE INDEX IF NOT EXISTS idx_sessions_expires_at ON sessions(expires_at);

CREATE INDEX IF NOT EXISTS idx_sessions_user_id ON sessions(user_id);

CREATE INDEX IF NOT EXISTS idx_scans_created_at ON scans(created_at);

CREATE INDEX IF NOT EXISTS idx_scans_state ON scans(state);

CREATE INDEX IF NOT EXISTS idx_scan_results_scan_id ON scan_results(scan_id);

CREATE INDEX IF NOT EXISTS idx_user_detectors_enabled ON user_detectors(enabled);

-- addColumnIfMissing
ALTER TABLE user_detectors ADD COLUMN favicon_hashes TEXT NOT NULL DEFAULT '[]';

-- addColumnIfMissing
ALTER TABLE users ADD COLUMN must_change_password INTEGER NOT NULL DEFAULT 0;

-- addColumnIfMissing
ALTER TABLE scan_results ADD COLUMN category TEXT NOT NULL DEFAULT 'other';

-- addColumnIfMissing
ALTER TABLE scans ADD COLUMN internal_domain TEXT NOT NULL DEFAULT '';

-- addColumnIfMissing
ALTER TABLE sessions ADD COLUMN last_used_at DATETIME;

-- addColumnIfMissing
ALTER TABLE config_archive ADD COLUMN notes TEXT;

-- backend/internal/settings/settings.go (moveOldDefaults)
CREATE TABLE IF NOT EXISTS settings_once (
		id         TEXT PRIMARY KEY,
		detail     TEXT NOT NULL DEFAULT '[]',
		applied_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
