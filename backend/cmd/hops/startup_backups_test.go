package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// Task 172 review #3: the backup before an upgrade's conversion comes before
// the settings are read, so its clean-up must wait: a 3.1 install that kept
// more than the built-in 100 automatic backups loses none at the upgrade.
func TestStartup_NoCleanupBeforeTheSettingsAreRead(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "hops.db")
	db, err := database.Initialize(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	backups := filepath.Join(dir, "backups")
	if err := os.MkdirAll(backups, 0o700); err != nil {
		t.Fatal(err)
	}
	const n = 150 // more than the built-in 100, as a 3.1 "Never keep more than" 250 allowed
	for i := 0; i < n; i++ {
		p := filepath.Join(backups, fmt.Sprintf("hops-backup-2026-01-01_00-%02d-%02d_startup.db", i/60, i%60))
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		mt := time.Now().Add(-time.Hour).Add(time.Duration(i) * time.Second)
		os.Chtimes(p, mt, mt)
	}
	bm := openBackupManager(dbPath)
	if err := preMigrationBackupFunc(bm, db, upgradeBackup{}, "3.2.1")(database.PreLayoutUpgradeReason); err != nil {
		t.Fatal(err)
	}
	list, err := bm.ListBackups()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != n+1 {
		t.Fatalf("the backup before the conversion must delete nothing before the settings are read: %d backups, want %d", len(list), n+1)
	}
}
