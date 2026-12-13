package database

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

// A restored copy of old data with two user names, the first not named "admin": the new password goes on the
// admin the upgrade keeps (the first user, auth.TheAdmin), so it signs in after the conversion (tenet 12).
func TestStagedPasswordGoesOnTheAdminTheUpgradeKeeps(t *testing.T) {
	path := filepath.Join(t.TempDir(), "staged.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE users (id INTEGER PRIMARY KEY, username TEXT UNIQUE NOT NULL, password_hash TEXT NOT NULL,
must_change_password INTEGER NOT NULL DEFAULT 0); INSERT INTO users (id, username, password_hash) VALUES (1, 'keeper', ''), (2, 'admin', '')`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if err := setStagedPassword(path, "new-hash"); err != nil {
		t.Fatal(err)
	}
	db, err = sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var name string
	if err := db.QueryRow(`SELECT username FROM users WHERE password_hash = 'new-hash'`).Scan(&name); err != nil || name != "keeper" {
		t.Fatalf("the new password went on %q (%v), want the first user %q", name, err, "keeper")
	}
}
