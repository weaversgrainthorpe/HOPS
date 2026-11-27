package database

import (
	"path/filepath"
	"testing"
)

// Task 199: which HOPS last ran on the data is one value in the database
// (no side file): missing on data an older HOPS left, recorded, read back,
// and anything else in it is an error (never "not recorded").
func TestVersionRan(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "hops.db")
	db, err := Initialize(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if v, found, err := ReadVersionRan(db); err != nil || found || v != "" {
		t.Fatalf("new data: %q %v %v, want nothing recorded", v, found, err)
	}
	if err := RecordVersionRan(db, "3.2.1"); err != nil {
		t.Fatal(err)
	}
	if err := RecordVersionRan(db, "3.2.2-rc1"); err != nil {
		t.Fatal(err)
	}
	if v, found, err := ReadVersionRan(db); err != nil || !found || v != "3.2.2-rc1" {
		t.Fatalf("read back %q %v %v", v, found, err)
	}
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM last_run_version").Scan(&n); err != nil || n != 1 {
		t.Fatalf("rows %d (%v), want one", n, err)
	}
	// The database refuses an empty one.
	if err := RecordVersionRan(db, ""); err == nil {
		t.Fatal("an empty version was recorded")
	}

	// Data an older HOPS left: no table at all.
	if _, err := db.Exec("DROP TABLE last_run_version"); err != nil {
		t.Fatal(err)
	}
	if v, found, err := ReadVersionRan(db); err != nil || found || v != "" {
		t.Fatalf("no table: %q %v %v, want nothing recorded", v, found, err)
	}
	// A table HOPS can't read is an error, not "nothing recorded".
	if _, err := db.Exec("CREATE TABLE last_run_version (id INTEGER PRIMARY KEY, something TEXT)"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadVersionRan(db); err == nil {
		t.Fatal("an unreadable record read as fine")
	}
}

// Task 199: the database can be opened without changing anything (Open), so
// the safety backup before an upgrade holds the data exactly as the older
// HOPS left it; Migrate then brings it up to date (Initialize is both).
func TestOpenChangesNothingUntilMigrate(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "hops.db")
	db, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type = 'table'").Scan(&n); err != nil || n != 0 {
		t.Fatalf("Open made %d tables (%v)", n, err)
	}
	if has, err := HasData(db); err != nil || has {
		t.Fatalf("an empty file has data: %v %v", has, err)
	}
	if err := Migrate(db, dbPath); err != nil {
		t.Fatal(err)
	}
	if has, err := HasData(db); err != nil || !has {
		t.Fatalf("after Migrate: has data %v %v", has, err)
	}
}
