package main

import (
	"path/filepath"
	"testing"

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
