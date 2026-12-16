package main

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Helpers for the start-up tests: data as an older HOPS left it, opened as start-up opens it. (The old code's own
// safety backup before an upgrade, which these first served, is gone: the store's upgrade takes it, upgradeAtStart;
// phase 3.12 b4a.)

// olderData is a data folder as HOPS 3.1.0 left it after its first start (released310Data's tables and seeds, the
// admin it made, admin with the password "admin" to change at the first sign-in) holding the dashboards document
// config (v2_basic.v31.json when config is ""). It returns hops.db's path.
func olderData(t *testing.T, config string) string {
	t.Helper()
	if config == "" {
		config = fixtureDoc(t, "v2_basic.v31.json")
	}
	dir := released310(t, config)
	path := store.LiveDBPath(dir)
	db, err := sqlitefile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO users (username, password_hash, must_change_password) VALUES (?, ?, 1)`,
		auth.FreshAdminName, auth.FreshAdminHash); err != nil {
		t.Fatal(err)
	}
	return path
}
