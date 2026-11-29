-- The tables a HOPS 3.2 development build (work-3.2b at 46f06811) makes, as SQLite keeps them: dumped from
-- sqlite_master after database.RunMigrations, helpers.Schema, settings.go's settings_once and
-- updatecheck.go's version_check. 3.2 was never released (decision 11: accepted, not promised). Never edited by hand.

CREATE TABLE users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT UNIQUE NOT NULL,
			password_hash TEXT NOT NULL,
			must_change_password INTEGER NOT NULL DEFAULT 0,
			created_at DATETIME DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
		);

CREATE TABLE sessions (
			id TEXT PRIMARY KEY,
			user_id INTEGER NOT NULL,
			expires_at DATETIME NOT NULL,
			created_at DATETIME DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
			token_hashed INTEGER NOT NULL DEFAULT 0, last_used_at DATETIME,
			FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
		);

CREATE TABLE config (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			data TEXT NOT NULL,
			updated_at DATETIME DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
		);

CREATE TABLE config_archive (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			schema INTEGER NOT NULL,
			data TEXT NOT NULL,
			archived_at DATETIME DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
			notes TEXT
		);

CREATE TABLE status_cache (
			entry_id TEXT PRIMARY KEY,
			status TEXT NOT NULL,
			response_time INTEGER,
			last_checked DATETIME DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
		, detail TEXT NOT NULL DEFAULT '');

CREATE TABLE status_failing (
			entry_id TEXT PRIMARY KEY,
			since TEXT NOT NULL,
			last_error TEXT NOT NULL DEFAULT '',
			last_checked TEXT NOT NULL
		);

CREATE TABLE status_history (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			started_at TEXT NOT NULL
		);

CREATE TABLE icon_categories (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			icon TEXT NOT NULL,
			order_num INTEGER NOT NULL,
			is_preset BOOLEAN NOT NULL DEFAULT 0,
			created_at DATETIME DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
		);

CREATE TABLE icons (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			icon TEXT NOT NULL,
			category_id TEXT NOT NULL,
			color TEXT,
			image_url TEXT,
			is_preset BOOLEAN NOT NULL DEFAULT 0,
			created_at DATETIME DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
			FOREIGN KEY (category_id) REFERENCES icon_categories(id) ON DELETE CASCADE
		);

CREATE TABLE app_settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL,
			updated_at DATETIME DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
		);

CREATE TABLE scans (
			id              TEXT PRIMARY KEY,
			created_at      DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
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
			domain_links    TEXT NOT NULL DEFAULT '', keeps_warnings INTEGER NOT NULL DEFAULT 0,
			FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL
		);

CREATE TABLE scan_results (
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
			created_at       DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
			domain_check     TEXT NOT NULL DEFAULT '',
			FOREIGN KEY (scan_id) REFERENCES scans(id) ON DELETE CASCADE
		);

CREATE TABLE scan_replaced_results (
			old_id     TEXT PRIMARY KEY,
			scan_id    TEXT NOT NULL,
			name       TEXT NOT NULL DEFAULT '',
			url        TEXT NOT NULL DEFAULT '',
			by_id      TEXT NOT NULL DEFAULT '',
			by_name    TEXT NOT NULL DEFAULT '',
			by_url     TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
			FOREIGN KEY (scan_id) REFERENCES scans(id) ON DELETE CASCADE
		);

CREATE TABLE user_detectors (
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
			created_at      DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
			updated_at      DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
			created_by      INTEGER, body_patterns TEXT NOT NULL DEFAULT '[]', title_patterns TEXT NOT NULL DEFAULT '[]', header_patterns TEXT NOT NULL DEFAULT '[]', cert_names TEXT NOT NULL DEFAULT '[]', cert_patterns TEXT NOT NULL DEFAULT '[]', base_hash TEXT NOT NULL DEFAULT '',
			FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL
		);

CREATE TABLE dismissed_notices (
			id           TEXT PRIMARY KEY,
			dismissed_at DATETIME DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
		);

CREATE TABLE armed_notices (
			id         TEXT PRIMARY KEY,
			text       TEXT NOT NULL,
			created_at DATETIME DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
		);

CREATE TABLE server_secrets (
			name       TEXT PRIMARY KEY,
			value      BLOB NOT NULL,
			created_at DATETIME DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
		);

CREATE TABLE once_markers (
			name       TEXT PRIMARY KEY,
			state      TEXT NOT NULL,
			updated_at DATETIME DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
		);

CREATE TABLE removed_pictures (
			id                 INTEGER PRIMARY KEY AUTOINCREMENT,
			at                 TEXT NOT NULL,
			event              TEXT NOT NULL,
			file               TEXT NOT NULL DEFAULT '',
			copied_icons       INTEGER NOT NULL DEFAULT 0,
			copied_backgrounds INTEGER NOT NULL DEFAULT 0,
			removed            INTEGER NOT NULL DEFAULT 0,
			rows               TEXT NOT NULL DEFAULT '[]',
			notes              TEXT NOT NULL DEFAULT '[]'
		);

CREATE TABLE last_run_version (
			id      INTEGER PRIMARY KEY CHECK (id = 1),
			version TEXT NOT NULL CHECK (version <> '')
		);

CREATE INDEX idx_icons_category ON icons(category_id);

CREATE INDEX idx_icons_preset ON icons(is_preset);

CREATE INDEX idx_sessions_expires_at ON sessions(expires_at);

CREATE INDEX idx_sessions_user_id ON sessions(user_id);

CREATE INDEX idx_scans_created_at ON scans(created_at);

CREATE INDEX idx_scans_state ON scans(state);

CREATE INDEX idx_scan_results_scan_id ON scan_results(scan_id);

CREATE INDEX idx_scan_replaced_results_scan_id ON scan_replaced_results(scan_id);

CREATE INDEX idx_user_detectors_enabled ON user_detectors(enabled);

CREATE TABLE discovery_categories (
			slug       TEXT PRIMARY KEY,
			name       TEXT NOT NULL,
			icon       TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
		);

CREATE TABLE scan_left_out (
			id         TEXT PRIMARY KEY,
			scan_id    TEXT NOT NULL,
			host       TEXT NOT NULL,
			hostname   TEXT NOT NULL DEFAULT '',
			port       INTEGER NOT NULL,
			url        TEXT NOT NULL DEFAULT '',
			reason     TEXT NOT NULL,
			created_at DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
			FOREIGN KEY (scan_id) REFERENCES scans(id) ON DELETE CASCADE
		);

CREATE INDEX idx_scan_left_out_scan_id ON scan_left_out(scan_id);

CREATE TABLE scan_gateway (
			scan_id  TEXT PRIMARY KEY,
			address  TEXT NOT NULL DEFAULT '',
			name     TEXT NOT NULL DEFAULT '',
			kind     TEXT NOT NULL DEFAULT '',
			state    TEXT NOT NULL,
			problem  TEXT NOT NULL DEFAULT '',
			in_range INTEGER NOT NULL DEFAULT 0,
			answered TEXT NOT NULL DEFAULT '[]',
			FOREIGN KEY (scan_id) REFERENCES scans(id) ON DELETE CASCADE
		);

CREATE TABLE scan_slow_hosts (
			scan_id       TEXT NOT NULL,
			host          TEXT NOT NULL,
			hostname      TEXT NOT NULL DEFAULT '',
			out_of_time   INTEGER NOT NULL DEFAULT 0,
			before_ports  INTEGER NOT NULL DEFAULT 0,
			stopped_ports TEXT NOT NULL DEFAULT '[]',
			PRIMARY KEY (scan_id, host),
			FOREIGN KEY (scan_id) REFERENCES scans(id) ON DELETE CASCADE
		);

CREATE TABLE scan_file_check (
			scan_id TEXT PRIMARY KEY,
			upload  TEXT NOT NULL DEFAULT '',
			summary TEXT NOT NULL DEFAULT '',
			FOREIGN KEY (scan_id) REFERENCES scans(id) ON DELETE CASCADE
		);

CREATE TABLE scan_file_entries (
			scan_id TEXT NOT NULL,
			grp     TEXT NOT NULL,
			seq     INTEGER NOT NULL,
			address TEXT NOT NULL,
			reason  TEXT NOT NULL DEFAULT '',
			PRIMARY KEY (scan_id, seq),
			FOREIGN KEY (scan_id) REFERENCES scans(id) ON DELETE CASCADE
		);

CREATE TABLE scan_warnings (
			scan_id TEXT NOT NULL,
			seq     INTEGER NOT NULL,
			message TEXT NOT NULL,
			-- kind: '' for most; 'names-missing' when names couldn't be
			-- looked up (the page's Your domain line says so, typed).
			kind    TEXT NOT NULL DEFAULT '',
			PRIMARY KEY (scan_id, seq),
			UNIQUE (scan_id, message),
			FOREIGN KEY (scan_id) REFERENCES scans(id) ON DELETE CASCADE
		);

CREATE TABLE helpers (
		id           TEXT PRIMARY KEY,
		name         TEXT NOT NULL,
		secret_hash  BLOB NOT NULL,
		account      TEXT NOT NULL DEFAULT '',
		os           TEXT NOT NULL DEFAULT '',
		arch         TEXT NOT NULL DEFAULT '',
		version      TEXT NOT NULL DEFAULT '',
		folder       TEXT NOT NULL DEFAULT '',
		link         INTEGER NOT NULL DEFAULT 0,
		last_seen    DATETIME,
		actions_json TEXT,
		actions_at   DATETIME,
		created_at   DATETIME NOT NULL,
		paired_at    DATETIME
	);

CREATE TABLE helper_codes (
		hash       BLOB PRIMARY KEY,
		expires_at DATETIME NOT NULL,
		used       INTEGER NOT NULL DEFAULT 0
	);

CREATE TABLE helper_move_keys (
		helper_id  TEXT PRIMARY KEY REFERENCES helpers(id) ON DELETE CASCADE,
		public_key BLOB NOT NULL
	);

CREATE TABLE settings_once (
		id         TEXT PRIMARY KEY,
		detail     TEXT NOT NULL DEFAULT '[]',
		applied_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

CREATE TABLE version_check (
	id         INTEGER PRIMARY KEY CHECK (id = 1),
	data       TEXT NOT NULL,
	updated_at DATETIME DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
