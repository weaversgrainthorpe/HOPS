package main

import (
	"compress/gzip"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// Helpers for the start-up tests: data as an older HOPS left it, opened as start-up opens it. (The old code's own
// safety backup before an upgrade, which these first served, is gone: the store's upgrade takes it, upgradeAtStart;
// phase 3.12 b4a.)

// olderData is a data folder as an older HOPS left it: no record of the
// version that ran, and without a table this HOPS adds (so a backup taken
// after the migrations would show it). It returns hops.db's path.
func olderData(t *testing.T, config string) string {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "hops.db")
	db, err := database.Initialize(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"DROP TABLE last_run_version", "DROP TABLE removed_pictures"} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if config != "" {
		if _, err := db.Exec("UPDATE config SET data = ? WHERE id = 1", config); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	return dbPath
}

// openAsAtStart opens the data as main does before the migrations (Open), with
// the start's backup manager.
func openAsAtStart(t *testing.T, dbPath string) (*sql.DB, *database.BackupManager) {
	t.Helper()
	db, err := database.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	bm := database.NewBackupManager(dbPath)
	bm.SetCleanupWait(farFuture())
	return db, bm
}

// farFuture holds every clean-up, as main does until the settings are read.
func farFuture() time.Time { return time.Now().AddDate(100, 0, 0) }

func listed(t *testing.T, bm *database.BackupManager) []database.BackupInfo {
	t.Helper()
	list, err := bm.ListBackups()
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// backupHasTable says whether the (compressed) backup at path holds table.
func backupHasTable(t *testing.T, path, table string) bool {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	plain := filepath.Join(t.TempDir(), "plain.db")
	out, err := os.Create(plain)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, zr); err != nil {
		t.Fatal(err)
	}
	out.Close()
	bdb, err := sql.Open("sqlite", plain)
	if err != nil {
		t.Fatal(err)
	}
	defer bdb.Close()
	var n int
	if err := bdb.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?", table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 1
}
