package database

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// Tasks 113 and 142: a file check's names that may be public sites (addresses
// behind a proxy, public sites, names that couldn't be looked up, addresses
// not read) are never in a backup. The other groups (addresses on the home network) are.
func TestBackupHoldsNoPrivateFileNames(t *testing.T) {
	dbPath, db := initDB(t)
	if _, err := db.Exec(`INSERT INTO scans (id, cidr, intensity, state) VALUES ('fc', 'from-file', 'file', 'complete')`); err != nil {
		t.Fatal(err)
	}
	for i, row := range []struct{ grp, address string }{
		{"public", "mybank.example.com"},
		{"lookup", "https://flaky.example.net/accounts/123"},
		{"not-read", "late.example.org"},
		{"behind", "203.0.113.9:8443"},
		{"no-answer", "http://nas.lan:5000"},
	} {
		if _, err := db.Exec(`INSERT INTO scan_file_entries (scan_id, grp, seq, address) VALUES ('fc', ?, ?, ?)`, row.grp, i, row.address); err != nil {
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
	for _, s := range []string{"mybank.example.com", "flaky.example.net", "/accounts/123", "late.example.org", "203.0.113.9"} {
		if bytes.Contains(b, []byte(s)) {
			t.Errorf("the backup holds %q", s)
		}
	}
	if !bytes.Contains(b, []byte("nas.lan")) {
		t.Error("the backup lost the home address")
	}
	// The live check keeps them until it is deleted.
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM scan_file_entries`).Scan(&n); err != nil || n != 5 {
		t.Errorf("live entries = %d (%v), want 5", n, err)
	}
}

// Task 142: the remembered addresses from files (file_sites,
// file_site_upload) are dropped when a database from before it is opened.
func TestOldFileSitesTablesDropped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hops.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`CREATE TABLE file_sites (scheme TEXT, host TEXT, port INTEGER, path TEXT, state TEXT)`,
		`INSERT INTO file_sites VALUES ('https', 'mybank.example.com', 0, '', 'pending')`,
		`CREATE TABLE file_site_upload (id INTEGER PRIMARY KEY)`,
	} {
		if _, err := old.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()
	db, err := Initialize(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name IN ('file_sites', 'file_site_upload')`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d old tables left (%v)", n, err)
	}
}

// The backup scrub's list of private groups is discovery's.
func TestPrivateFileGroupsMatchDiscovery(t *testing.T) {
	want := "grp IN ('" + strings.Join(discovery.PrivateFileGroups(), "', '") + "')"
	if privateFileEntriesWhere != want {
		t.Errorf("scrub picks %s, discovery says %s", privateFileEntriesWhere, want)
	}
}
