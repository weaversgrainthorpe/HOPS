package database

import (
	"bytes"
	"os"
	"testing"
)

// Task 113, fix rounds 1 and 2 (F2): an address from a file that HOPS hasn't
// checked and kept (pending, never looked up, lookup failed, no address) may
// be a public site, so no backup holds it. Only kept ones are backed up.
func TestBackupHoldsNoUncheckedFileNames(t *testing.T) {
	dbPath, db := initDB(t)
	for _, row := range []struct{ host, path, state string }{
		{"mybank.example.com", "/accounts/123", "pending"},
		{"bookmarked.example.org", "/never-looked-up", "not-looked-up"},
		{"nas.lan", "", "kept"},
		{"flaky.example.net", "", "lookup-failed"},
		{"empty.example.net", "", "no-address"},
	} {
		if _, err := db.Exec(`INSERT INTO file_sites (scheme, host, port, path, state) VALUES ('https', ?, 0, ?, ?)`, row.host, row.path, row.state); err != nil {
			t.Fatal(err)
		}
	}
	bm := NewBackupManager(dbPath)
	path, err := bm.CreateBackupWithDB(db, "manual")
	if err != nil {
		t.Fatalf("CreateBackupWithDB: %v", err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"mybank.example.com", "/accounts/123", "bookmarked.example.org", "never-looked-up", "flaky.example.net", "empty.example.net"} {
		if bytes.Contains(b, []byte(s)) {
			t.Errorf("the backup holds the unchecked %q", s)
		}
	}
	for _, s := range []string{"nas.lan"} {
		if !bytes.Contains(b, []byte(s)) {
			t.Errorf("the backup lost the checked %q", s)
		}
	}
	// The live list keeps them, marked not checked yet, until a check sorts them.
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM file_sites WHERE state <> 'kept'`).Scan(&n); err != nil || n != 4 {
		t.Errorf("live unchecked rows = %d (%v), want 4", n, err)
	}
}
