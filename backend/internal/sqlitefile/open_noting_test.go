package sqlitefile

import (
	"path/filepath"
	"testing"
)

// OpenNoting says whether SQLite took WAL: a file on a local disk does.
func TestOpenNotingSaysWAL(t *testing.T) {
	db, wal, err := OpenNoting(filepath.Join(t.TempDir(), "hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if !wal {
		t.Fatal("a file on a local disk: not WAL")
	}
	var mode string
	if err := db.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal_mode = %q, %v", mode, err)
	}
}
