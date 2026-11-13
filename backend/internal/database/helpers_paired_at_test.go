package database

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// A database whose helpers table was made before paired_at (a 3.2
// development database) gains the column on open and keeps its rows; the
// old row reads it as NULL (the list then takes created_at). Opening again
// is harmless.
func TestOpen_AddsHelpersPairedAt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dev.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		`CREATE TABLE helpers (id TEXT PRIMARY KEY, name TEXT NOT NULL, secret_hash BLOB NOT NULL,
			account TEXT NOT NULL DEFAULT '', os TEXT NOT NULL DEFAULT '', arch TEXT NOT NULL DEFAULT '',
			version TEXT NOT NULL DEFAULT '', folder TEXT NOT NULL DEFAULT '', link INTEGER NOT NULL DEFAULT 0,
			last_seen DATETIME, actions_json TEXT, actions_at DATETIME, created_at DATETIME NOT NULL)`,
		`INSERT INTO helpers (id, name, secret_hash, created_at) VALUES ('h1', 'pgdev', x'00', '2026-11-01T10:00:00Z')`,
	} {
		if _, err := raw.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	raw.Close()

	for i := 0; i < 2; i++ {
		db, err := Initialize(path)
		if err != nil {
			t.Fatalf("open #%d: %v", i+1, err)
		}
		var p sql.NullString
		var name string
		if err := db.QueryRow(`SELECT name, paired_at FROM helpers WHERE id = 'h1'`).Scan(&name, &p); err != nil || name != "pgdev" || p.Valid {
			t.Fatalf("open #%d: name %q, paired_at %v, err %v", i+1, name, p, err)
		}
		db.Close()
	}
}
