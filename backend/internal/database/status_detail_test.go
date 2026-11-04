package database

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// A 3.1-shaped database (status_cache without detail) gains the column on
// open, keeps its rows, and opening again is harmless.
func TestOpen_AddsStatusCacheDetail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		`CREATE TABLE status_cache (entry_id TEXT PRIMARY KEY, status TEXT NOT NULL, response_time INTEGER, last_checked DATETIME DEFAULT CURRENT_TIMESTAMP)`,
		`INSERT INTO status_cache (entry_id, status) VALUES ('old', 'down')`,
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
		var d string
		if err := db.QueryRow(`SELECT detail FROM status_cache WHERE entry_id='old'`).Scan(&d); err != nil || d != "" {
			t.Fatalf("open #%d: old row detail = %q, err %v", i+1, d, err)
		}
		if _, err := db.Exec(`INSERT OR REPLACE INTO status_cache (entry_id, status, detail) VALUES ('n', 'down', 'HTTP 500')`); err != nil {
			t.Fatalf("open #%d: insert: %v", i+1, err)
		}
		if err := db.QueryRow(`SELECT detail FROM status_cache WHERE entry_id='n'`).Scan(&d); err != nil || d != "HTTP 500" {
			t.Fatalf("open #%d: detail = %q, err %v", i+1, d, err)
		}
		db.Close()
	}
}
