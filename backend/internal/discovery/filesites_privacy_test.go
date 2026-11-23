package discovery

import (
	"bytes"
	"fmt"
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

// Task 142: deleting a file check deletes its groups, public host names
// among them, with their bytes overwritten (secure_delete is on from
// Initialize) and the journal emptied, so no copy stays readable on disk.
func TestDeleteFileCheckLeavesNoNames(t *testing.T) {
	store, path := fileStore(t)
	var on int
	if err := store.db.QueryRow(`PRAGMA secure_delete`).Scan(&on); err != nil || on != 1 {
		t.Fatalf("secure_delete = %d (%v), want on from Initialize", on, err)
	}
	id := NewID()
	if _, err := store.CreateScan(id, FileScanCIDR, IntensityFile, "From your file", 0); err != nil {
		t.Fatal(err)
	}
	var entries []fileGroupEntry
	for i := range 2000 {
		entries = append(entries, fileGroupEntry{group: FileGroupPublic, FileEntry: FileEntry{Address: fmt.Sprintf("pub%04d.example.com", i)}})
	}
	if err := store.saveFileEntries(id, entries); err != nil {
		t.Fatal(err)
	}
	if in := onDisk(t, path, "pub0001.example.com"); len(in) == 0 {
		t.Fatal("test set-up: the names never reached the disk")
	}
	if err := store.DeleteScan(id); err != nil {
		t.Fatal(err)
	}
	if in := onDisk(t, path, "example.com"); len(in) > 0 {
		t.Errorf("a deleted public name is still readable in %v", in)
	}
	var n int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM scan_file_entries`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d entries left (err %v)", n, err)
	}
}
