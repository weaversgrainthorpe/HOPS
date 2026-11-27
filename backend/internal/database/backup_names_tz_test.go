package database

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

// Tenet 13 (Task 170): a new backup's name carries UTC with a Z; a name from before 3.2 (no Z, the
// server's own clock) is still read the same way, and its age still comes from the file. Run with
// TZ=Australia/Sydney: the name must still be UTC.
func TestBackupNamesCarryUTCAndOldNamesStillRead(t *testing.T) {
	dbPath, db := initDB(t)
	bm := NewBackupManager(dbPath)
	before := time.Now().UTC().Truncate(time.Second)
	path, err := bm.CreateBackupWithDB(db, "manual")
	if err != nil {
		t.Fatalf("CreateBackupWithDB: %v", err)
	}
	name := filepath.Base(path)
	m := regexp.MustCompile(`^hops-backup-(\d{4}-\d{2}-\d{2}_\d{2}-\d{2}-\d{2}Z)_manual\.db\.gz$`).FindStringSubmatch(name)
	if m == nil {
		t.Fatalf("new backup name %q: want hops-backup-<UTC>Z_manual.db.gz", name)
	}
	at, err := time.Parse("2006-01-02_15-04-05Z", m[1])
	if err != nil || at.Before(before) || at.After(time.Now().UTC().Add(time.Second)) {
		t.Fatalf("the name's time %v isn't now in UTC (%v)", at, before)
	}

	// An old name (3.1: no Z) next to it: listed, its reason read, its age from the file.
	old := filepath.Join(filepath.Dir(path), "hops-backup-2026-11-24_15-20-57_startup.db")
	if err := os.WriteFile(old, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	mtime := time.Date(2026, 11, 24, 4, 20, 57, 0, time.UTC)
	if err := os.Chtimes(old, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	list, err := bm.ListBackups()
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, b := range list {
		if b.Name == filepath.Base(old) {
			found = true
			if !b.CreatedAt.Equal(mtime) || b.Pinned {
				t.Fatalf("old backup: created %v protected %v, want %v and an automatic (startup) one", b.CreatedAt, b.Pinned, mtime)
			}
		}
	}
	if !found {
		t.Fatal("an old-named backup isn't listed")
	}
	for name, want := range map[string]string{
		"hops-backup-2026-11-24_15-20-57_startup.db":    "startup",
		"hops-backup-2026-11-25_04-20-57Z_startup.db":   "startup",
		"hops-backup-2026-11-25_04-20-57Z-2_manual.db":  "manual",
		"hops-backup-2026-11-25_04-20-57-3_uploaded.db": "uploaded",
	} {
		if got := BackupReason(name); got != want {
			t.Errorf("BackupReason(%q) = %q, want %q", name, got, want)
		}
	}
}
