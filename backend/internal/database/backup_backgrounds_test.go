package database

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
)

// Task 187 (owner, 2026-11-27: "Yes, include them"): a backup carries the
// backgrounds list and its categories (backgrounds.json beside the database),
// and a restore puts it back. An older backup without it leaves the current
// list as it is, and says so.

const bgList = `{"categories":[{"id":"mine","name":"Mine","icon":""}],"images":[{"id":"lake","name":"Lake","url":"/backgrounds/lake.jpg","category":"mine","source":"uploaded"}]}`

func writeBackgrounds(t *testing.T, dbPath, data string) string {
	t.Helper()
	p := filepath.Join(filepath.Dir(dbPath), BackgroundsFile)
	if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBackupCarriesTheBackgroundsList(t *testing.T) {
	dbPath, db := initDB(t)
	writeBackgrounds(t, dbPath, bgList)
	bm := NewBackupManager(dbPath)
	p, err := bm.CreateBackupWithDB(db, "manual")
	if err != nil {
		t.Fatal(err)
	}
	bdb, err := openReadOnly(unpacked(t, p))
	if err != nil {
		t.Fatal(err)
	}
	defer bdb.Close()
	var present int
	var data string
	if err := bdb.QueryRow("SELECT present, data FROM "+backgroundsTable).Scan(&present, &data); err != nil {
		t.Fatalf("the backup has no backgrounds list: %v", err)
	}
	if present != 1 || data != bgList {
		t.Fatalf("present %d, data %q", present, data)
	}
}

// A backgrounds list that exists but can't be read is a failed backup, said.
func TestBackupFailsWhenTheBackgroundsListCantBeRead(t *testing.T) {
	dbPath, db := initDB(t)
	// There, but not a file HOPS can read (a folder in its place).
	if err := os.Mkdir(filepath.Join(filepath.Dir(dbPath), BackgroundsFile), 0o700); err != nil {
		t.Fatal(err)
	}
	bm := NewBackupManager(dbPath)
	if _, err := bm.CreateBackupWithDB(db, "manual"); err == nil || !strings.Contains(err.Error(), "backgrounds") {
		t.Fatalf("err = %v, want a failed backup naming the backgrounds list", err)
	}
	if list, _ := bm.ListBackups(); len(list) != 0 {
		t.Fatalf("a backup was kept: %+v", list)
	}
}

// restoreApplyBackgrounds stages the backup name, applies it, opens the restored
// database and puts its backgrounds list back, as a start after a restore does.
func restoreApplyBackgrounds(t *testing.T, bm *BackupManager, db *sql.DB, dbPath, name string) (*sql.DB, RestoredBackgrounds) {
	t.Helper()
	if err := bm.RestoreBackup(db, name, testRestoreHash); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err := ApplyPendingRestore(dbPath); err != nil {
		t.Fatal(err)
	}
	rdb, err := Initialize(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rdb.Close() })
	got, err := bm.ApplyRestoredBackgrounds(rdb)
	if err != nil {
		t.Fatalf("ApplyRestoredBackgrounds: %v", err)
	}
	return rdb, got
}

func TestRestorePutsTheBackgroundsListBack(t *testing.T) {
	dbPath, db := initDB(t)
	live := writeBackgrounds(t, dbPath, bgList)
	bm := NewBackupManager(dbPath)
	p, err := bm.CreateBackupWithDB(db, "manual")
	if err != nil {
		t.Fatal(err)
	}
	writeBackgrounds(t, dbPath, `{"categories":[],"images":[]}`) // changed since
	rdb, got := restoreApplyBackgrounds(t, bm, db, dbPath, filepath.Base(p))
	if got != BackgroundsRestored {
		t.Fatalf("outcome %v, want restored", got)
	}
	raw, _ := os.ReadFile(live)
	if string(raw) != bgList {
		t.Fatalf("the list wasn't put back: %s", raw)
	}
	if ok, _ := tableExists(rdb, backgroundsTable); ok {
		t.Error("the carried list stayed in the live database")
	}
	for _, p := range bm.Problems() {
		if p.Kind == dbcheck.ProblemRestoreBackgrounds {
			t.Errorf("a notice when the list was put back: %+v", p)
		}
	}
}

// R22: an older backup (no list in it) leaves the current list as it is, and
// a notice says so plainly.
func TestRestoringAnOlderBackupKeepsTheCurrentList(t *testing.T) {
	dbPath, db := initDB(t)
	bm := NewBackupManager(dbPath)
	name := BackupPrefix + "2026-01-01_00-00-00_manual" + BackupSuffix
	seedSignIns(t, db)
	writeOldBackup(t, bm, db, name) // made before Task 187: no list in it
	live := writeBackgrounds(t, dbPath, bgList)
	_, got := restoreApplyBackgrounds(t, bm, db, dbPath, name)
	if got != BackgroundsKept {
		t.Fatalf("outcome %v, want kept", got)
	}
	if raw, _ := os.ReadFile(live); string(raw) != bgList {
		t.Fatalf("the current list changed: %s", raw)
	}
	var said string
	for _, p := range bm.Problems() {
		if p.Kind == dbcheck.ProblemRestoreBackgrounds {
			said = p.Reason
		}
	}
	if !strings.Contains(said, "Settings › Backgrounds") || !strings.Contains(said, "stayed as it was") {
		t.Fatalf("notice %q", said)
	}
}

// A backup made with no backgrounds list (only the built-in ones) restores to
// the built-in ones: the list file goes.
func TestRestoreOfABackupWithNoListGoesBackToTheBuiltInOnes(t *testing.T) {
	dbPath, db := initDB(t)
	bm := NewBackupManager(dbPath)
	p, err := bm.CreateBackupWithDB(db, "manual")
	if err != nil {
		t.Fatal(err)
	}
	live := writeBackgrounds(t, dbPath, bgList)
	_, got := restoreApplyBackgrounds(t, bm, db, dbPath, filepath.Base(p))
	if got != BackgroundsRestored {
		t.Fatalf("outcome %v", got)
	}
	if _, err := os.Lstat(live); !os.IsNotExist(err) {
		t.Fatal("the list made after the backup is still there")
	}
}
