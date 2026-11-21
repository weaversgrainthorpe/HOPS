package discovery

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// fileStore opens a real on-disk database (WAL, as HOPS runs it), so the
// tests can read its files' bytes.
func fileStore(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "hops.db")
	db, err := database.Initialize(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return NewStore(db), path
}

// onDisk reports whether needle is anywhere in the database's files (the
// database itself and its write-ahead log).
func onDisk(t *testing.T, dbPath, needle string) []string {
	t.Helper()
	var in []string
	for _, p := range []string{dbPath, dbPath + "-wal"} {
		b, err := os.ReadFile(p)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			t.Fatal(err)
		}
		if bytes.Contains(b, []byte(needle)) {
			in = append(in, filepath.Base(p))
		}
	}
	return in
}

// F2: a public IP address written in a file is judged before anything is
// stored, and never stored: not in the table, the database's files or a
// backup.
func TestPublicAddressesNeverStored(t *testing.T) {
	store, path := fileStore(t)
	in := []FileAddress{
		{Scheme: "http", Host: "198.51.100.20", Path: "/mybank-bookmark"},
		{Host: "208.67.222.222"},
		{Scheme: "http", Host: "2001:db8:abcd::1"},
		{Scheme: "http", Host: "169.254.169.254"}, // never opened: not kept either
		{Scheme: "http", Host: "192.168.1.20", Port: 8080},
		{Scheme: "http", Host: "nas.lan"},
		{Scheme: "http", Host: "unknown.example.com"}, // a name: judged by the check's lookup
	}
	home, public := DropPublicAddresses(in)
	if public != 4 || len(home) != 3 {
		t.Fatalf("home %v, public %d; want 3 kept and 4 left out", home, public)
	}
	if _, _, err := store.SaveFileAddresses(in); err != nil { // the store skips them too
		t.Fatal(err)
	}
	sites, err := store.FileSites()
	if err != nil {
		t.Fatal(err)
	}
	if len(sites) != 3 {
		t.Fatalf("remembered %+v, want only the 3 home addresses and names", sites)
	}
	for _, needle := range []string{"198.51.100.20", "mybank-bookmark", "208.67.222.222", "2001:db8:abcd::1"} {
		if in := onDisk(t, path, needle); len(in) > 0 {
			t.Errorf("%q is in %v", needle, in)
		}
	}
	bm := database.NewBackupManager(path)
	backup, err := bm.CreateBackupWithDB(store.db, "test")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(backup)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte("198.51.100.20")) || bytes.Contains(b, []byte("mybank-bookmark")) {
		t.Error("a public address is in the backup")
	}
	if !bytes.Contains(b, []byte("192.168.1.20")) {
		t.Error("the home address is missing from the backup (the test reads the wrong file)")
	}
}

// F2: at start-up, public addresses an older version stored are deleted,
// with their bytes overwritten in the database and gone from its journal.
func TestDeletePublicFileSitesLeftByOlderVersion(t *testing.T) {
	store, path := fileStore(t)
	// As an older HOPS stored them: written straight into the table.
	for _, row := range []struct{ host, path, state string }{
		{"203.0.113.77", "/older-public-path", FileStatePending},
		{"public-name.example.com", "/judged-public", FileStatePublic},
		{"192.168.1.30", "", FileStateKept},
		{"still-pending.example.com", "", FileStatePending},
	} {
		if _, err := store.db.Exec(`INSERT INTO file_sites (scheme, host, port, path, state) VALUES ('http', ?, 0, ?, ?)`,
			row.host, row.path, row.state); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil { // the old rows in the database file
		t.Fatal(err)
	}
	if len(onDisk(t, path, "older-public-path")) == 0 {
		t.Fatal("setup: the old row isn't on disk")
	}
	n, err := store.DeletePublicFileSites()
	if err != nil || n != 2 {
		t.Fatalf("deleted %d, %v; want 2", n, err)
	}
	sites, _ := store.FileSites()
	if len(sites) != 2 {
		t.Errorf("left %+v, want the home address and the pending name", sites)
	}
	for _, needle := range []string{"203.0.113.77", "older-public-path", "public-name.example.com", "judged-public"} {
		if in := onDisk(t, path, needle); len(in) > 0 {
			t.Errorf("%q still readable in %v", needle, in)
		}
	}
	// A second start finds nothing more.
	if n, err := store.DeletePublicFileSites(); err != nil || n != 0 {
		t.Errorf("second run: %d, %v", n, err)
	}
}

// F2: a check's deletes of public names leave no copy on disk.
func TestSetFileStatesOverwritesPublic(t *testing.T) {
	store, path := fileStore(t)
	pub := FileAddress{Scheme: "http", Host: "public-bookmark.example.com", Path: "/secret-path"}
	failed := FileAddress{Scheme: "https", Host: "flaky.example.com", Port: 8443, Path: "/private-path"}
	if _, _, err := store.SaveFileAddresses([]FileAddress{pub, failed}); err != nil {
		t.Fatal(err)
	}
	if err := store.setFileStates(map[FileAddress]string{pub: FileStatePublic, failed: FileStateLookupFail}); err != nil {
		t.Fatal(err)
	}
	for _, needle := range []string{"public-bookmark", "secret-path", "private-path"} {
		if in := onDisk(t, path, needle); len(in) > 0 {
			t.Errorf("%q still readable in %v", needle, in)
		}
	}
	sites, _ := store.FileSites()
	if len(sites) != 1 || sites[0].address() != (FileAddress{Host: "flaky.example.com"}) || sites[0].State != FileStateLookupFail {
		t.Errorf("left %+v; want only the name, couldn't look it up", sites)
	}
}
