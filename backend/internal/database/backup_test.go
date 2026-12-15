package database

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// setupBackupTest creates a temporary database file and a BackupManager for it.
func setupBackupTest(t *testing.T) (*BackupManager, string) {
	t.Helper()
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")

	// Create a real (initialized) database so VACUUM INTO works
	db, err := Initialize(dbPath)
	if err != nil {
		t.Fatalf("failed to init test database: %v", err)
	}
	db.Close()

	bm := NewBackupManager(dbPath)
	return bm, dbPath
}

// --- CreateBackup tests ---

func TestCreateBackup(t *testing.T) {
	bm, _ := setupBackupTest(t)

	path, err := bm.CreateBackup("manual")
	if err != nil {
		t.Fatalf("CreateBackup failed: %v", err)
	}

	// Verify file exists
	if _, err := os.Stat(path); err != nil {
		t.Errorf("backup file not created: %v", err)
	}

	// Verify name format
	name := filepath.Base(path)
	if !strings.HasPrefix(name, BackupPrefix) {
		t.Errorf("backup name missing prefix: %s", name)
	}
	if !strings.HasSuffix(name, CompressedSuffix) {
		t.Errorf("backup name missing suffix: %s", name)
	}
	if !strings.Contains(name, "manual") {
		t.Errorf("backup name missing reason: %s", name)
	}
}

func TestCreateBackupSanitizesReason(t *testing.T) {
	bm, _ := setupBackupTest(t)

	// Reason with spaces and slashes should be sanitized
	path, err := bm.CreateBackup("my reason/with slashes")
	if err != nil {
		t.Fatalf("CreateBackup failed: %v", err)
	}

	name := filepath.Base(path)
	if strings.Contains(name, " ") {
		t.Errorf("backup name contains space: %s", name)
	}
	if strings.Contains(name, "/") {
		t.Errorf("backup name contains slash: %s", name)
	}
}

func TestCreateBackupWithDB(t *testing.T) {
	bm, dbPath := setupBackupTest(t)

	db, err := Initialize(dbPath)
	if err != nil {
		t.Fatalf("Initialize failed: %v", err)
	}
	defer db.Close()

	path, err := bm.CreateBackupWithDB(db, "test")
	if err != nil {
		t.Fatalf("CreateBackupWithDB failed: %v", err)
	}

	if _, err := os.Stat(path); err != nil {
		t.Errorf("backup file not created: %v", err)
	}

	// Verify the backup is itself a valid SQLite database
	backupDB, err := Initialize(unpacked(t, path))
	if err != nil {
		t.Fatalf("backup file is not a valid SQLite database: %v", err)
	}
	defer backupDB.Close()

	var count int
	if err := backupDB.QueryRow("SELECT COUNT(*) FROM users").Scan(&count); err != nil {
		t.Errorf("backup missing users table: %v", err)
	}
}

// --- ListBackups tests ---

func TestListBackupsEmpty(t *testing.T) {
	bm, _ := setupBackupTest(t)

	backups, err := bm.ListBackups()
	if err != nil {
		t.Fatalf("ListBackups failed: %v", err)
	}
	if len(backups) != 0 {
		t.Errorf("expected 0 backups, got %d", len(backups))
	}
}

func TestListBackupsSortedNewestFirst(t *testing.T) {
	bm, _ := setupBackupTest(t)

	// Create three backups with explicit time gaps so mod times differ
	if _, err := bm.CreateBackup("first"); err != nil {
		t.Fatalf("CreateBackup failed: %v", err)
	}
	time.Sleep(1100 * time.Millisecond) // backup names use second-level timestamps
	if _, err := bm.CreateBackup("second"); err != nil {
		t.Fatalf("CreateBackup failed: %v", err)
	}
	time.Sleep(1100 * time.Millisecond)
	if _, err := bm.CreateBackup("third"); err != nil {
		t.Fatalf("CreateBackup failed: %v", err)
	}

	backups, err := bm.ListBackups()
	if err != nil {
		t.Fatalf("ListBackups failed: %v", err)
	}
	if len(backups) != 3 {
		t.Fatalf("expected 3 backups, got %d", len(backups))
	}

	// Newest first
	if !strings.Contains(backups[0].Name, "third") {
		t.Errorf("expected newest backup first, got %s", backups[0].Name)
	}
	if !strings.Contains(backups[2].Name, "first") {
		t.Errorf("expected oldest backup last, got %s", backups[2].Name)
	}
}

func TestListBackupsIgnoresNonBackupFiles(t *testing.T) {
	bm, _ := setupBackupTest(t)

	if _, err := bm.CreateBackup("test"); err != nil {
		t.Fatalf("CreateBackup failed: %v", err)
	}

	// Create a file that doesn't match the backup naming convention
	junkPath := filepath.Join(bm.backupDir, "not-a-backup.txt")
	if err := os.WriteFile(junkPath, []byte("junk"), 0644); err != nil {
		t.Fatalf("failed to write junk file: %v", err)
	}

	backups, err := bm.ListBackups()
	if err != nil {
		t.Fatalf("ListBackups failed: %v", err)
	}
	if len(backups) != 1 {
		t.Errorf("expected 1 backup (junk should be ignored), got %d", len(backups))
	}
}

// --- RestoreBackup tests ---

func TestRestoreBackup(t *testing.T) {
	bm, dbPath := setupBackupTest(t)

	// Create a backup
	backupPath, err := bm.CreateBackup("pre-modify")
	if err != nil {
		t.Fatalf("CreateBackup failed: %v", err)
	}
	backupName := filepath.Base(backupPath)

	// Modify the database
	db, err := Initialize(dbPath)
	if err != nil {
		t.Fatalf("Initialize failed: %v", err)
	}
	if _, err := db.Exec("UPDATE config SET data = '{\"modified\":true}'"); err != nil {
		t.Fatalf("failed to update config: %v", err)
	}
	db.Close()

	// Restore the backup (staged), then apply it as the next start does.
	if err := bm.RestoreBackup(nil, backupName, testRestoreHash); err != nil {
		t.Fatalf("RestoreBackup failed: %v", err)
	}
	if applied, err := ApplyPendingRestore(dbPath); err != nil || !applied {
		t.Fatalf("ApplyPendingRestore: %v %v", applied, err)
	}

	// Verify the modified data was reverted
	db, err = Initialize(dbPath)
	if err != nil {
		t.Fatalf("Initialize after restore failed: %v", err)
	}
	defer db.Close()

	var configData string
	if err := db.QueryRow("SELECT data FROM config WHERE id = 1").Scan(&configData); err != nil {
		t.Fatalf("failed to read config: %v", err)
	}
	if strings.Contains(configData, "modified") {
		t.Error("expected restore to revert config, but modified data remains")
	}
}

func TestRestoreBackupNonexistent(t *testing.T) {
	bm, _ := setupBackupTest(t)

	err := bm.RestoreBackup(nil, "hops-backup-2099-01-01_00-00-00_nonexistent.db", testRestoreHash)
	if err == nil {
		t.Error("expected RestoreBackup to fail for nonexistent backup")
	}
}

func TestRestoreBackupPathTraversal(t *testing.T) {
	bm, _ := setupBackupTest(t)

	// Try to restore with a path traversal attempt
	// The fix uses filepath.Base() so traversal segments are stripped,
	// resulting in a "not found" error instead of escaping the backup directory
	err := bm.RestoreBackup(nil, "../../../etc/passwd", testRestoreHash)
	if err == nil {
		t.Error("expected RestoreBackup to fail for path traversal attempt")
	}
	// The name is refused outright (never resolved outside the backups dir).
	if !errors.Is(err, ErrInvalidBackupName) {
		t.Errorf("expected an invalid-name error, got: %v", err)
	}
}

// --- DeleteBackup tests ---

func TestDeleteBackup(t *testing.T) {
	bm, _ := setupBackupTest(t)

	path, err := bm.CreateBackup("delete-me")
	if err != nil {
		t.Fatalf("CreateBackup failed: %v", err)
	}
	name := filepath.Base(path)

	if err := bm.DeleteBackup(name); err != nil {
		t.Fatalf("DeleteBackup failed: %v", err)
	}

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("expected backup file to be deleted")
	}
}

func TestDeleteBackupInvalidName(t *testing.T) {
	bm, _ := setupBackupTest(t)

	// Names not matching the backup format must be rejected
	if err := bm.DeleteBackup("not-a-backup.txt"); err == nil {
		t.Error("expected DeleteBackup to reject invalid name")
	}
}

func TestDeleteBackupPathTraversal(t *testing.T) {
	bm, _ := setupBackupTest(t)

	// Path traversal should be sanitized via filepath.Base
	// then rejected by the prefix/suffix validation
	err := bm.DeleteBackup("../../../etc/passwd")
	if err == nil {
		t.Error("expected DeleteBackup to reject path traversal attempt")
	}
}

func TestDeleteBackupNonexistent(t *testing.T) {
	bm, _ := setupBackupTest(t)

	err := bm.DeleteBackup("hops-backup-2099-01-01_00-00-00_nonexistent.db")
	if err == nil {
		t.Error("expected DeleteBackup to fail for nonexistent backup")
	}
}

// --- CleanupOldBackups tests ---

func TestCleanupOldBackupsBelowLimit(t *testing.T) {
	bm, _ := setupBackupTest(t)

	// Create fewer backups than the number (100 by default)
	for i := 0; i < 3; i++ {
		if _, err := bm.CreateBackup("test"); err != nil {
			t.Fatalf("CreateBackup failed: %v", err)
		}
		time.Sleep(1100 * time.Millisecond)
	}

	if err := bm.CleanupOldBackups(); err != nil {
		t.Fatalf("CleanupOldBackups failed: %v", err)
	}

	backups, _ := bm.ListBackups()
	if len(backups) != 3 {
		t.Errorf("expected 3 backups (below limit), got %d", len(backups))
	}
}

func TestCleanupOldBackupsRemovesExcess(t *testing.T) {
	bm, _ := setupBackupTest(t)

	// Three more than the number, by placing files with distinct mod times.
	// We avoid CreateBackup here to keep the test fast (no per-iteration sleep).
	bm.SetRetention(func() RetentionPolicy { return RetentionPolicy{Count: 10} })
	for i := 0; i < 10+3; i++ {
		name := filepath.Join(bm.backupDir, BackupPrefix+
			"2026-01-01_00-00-"+padZero(i)+"_startup"+BackupSuffix)
		if err := os.MkdirAll(bm.backupDir, 0755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(name, []byte("dummy"), 0644); err != nil {
			t.Fatalf("write: %v", err)
		}
		// Set distinct mod times so sorting is deterministic
		modTime := time.Now().Add(time.Duration(i) * time.Second)
		if err := os.Chtimes(name, modTime, modTime); err != nil {
			t.Fatalf("chtimes: %v", err)
		}
	}

	if err := bm.CleanupOldBackups(); err != nil {
		t.Fatalf("CleanupOldBackups failed: %v", err)
	}

	backups, _ := bm.ListBackups()
	if len(backups) != 10 {
		t.Errorf("expected 10 backups after cleanup, got %d", len(backups))
	}
}

func padZero(i int) string {
	if i < 10 {
		return "0" + string(rune('0'+i))
	}
	return string(rune('0'+i/10)) + string(rune('0'+i%10))
}

// --- copyFile test ---

func TestCopyFile(t *testing.T) {
	tmpDir := t.TempDir()
	src := filepath.Join(tmpDir, "source.txt")
	dst := filepath.Join(tmpDir, "dest.txt")

	content := []byte("hello world")
	if err := os.WriteFile(src, content, 0644); err != nil {
		t.Fatalf("failed to write source: %v", err)
	}

	if err := copyFile(src, dst); err != nil {
		t.Fatalf("copyFile failed: %v", err)
	}

	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("failed to read dest: %v", err)
	}
	if string(got) != string(content) {
		t.Errorf("expected %q, got %q", content, got)
	}
}

// The pre-v3-migration backup is the only whole-DB copy of the v2 data, so
// rotation must never delete it, however many newer backups pile up.
func TestCleanupOldBackupsKeepsPreV3MigrationBackup(t *testing.T) {
	bm, _ := setupBackupTest(t)
	if err := os.MkdirAll(bm.backupDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	pinned := filepath.Join(bm.backupDir, BackupPrefix+"2025-01-01_00-00-00_"+PreV3MigrationReason+BackupSuffix)
	if err := os.WriteFile(pinned, []byte("v2"), 0644); err != nil {
		t.Fatalf("write: %v", err)
	}
	old := time.Now().Add(-24 * time.Hour)
	if err := os.Chtimes(pinned, old, old); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	bm.SetRetention(func() RetentionPolicy { return RetentionPolicy{Count: 10} })
	for i := 0; i < 10+3; i++ {
		name := filepath.Join(bm.backupDir, BackupPrefix+"2026-01-01_00-00-"+padZero(i)+"_pre-config-update"+BackupSuffix)
		if err := os.WriteFile(name, []byte("dummy"), 0644); err != nil {
			t.Fatalf("write: %v", err)
		}
		modTime := time.Now().Add(time.Duration(i) * time.Second)
		if err := os.Chtimes(name, modTime, modTime); err != nil {
			t.Fatalf("chtimes: %v", err)
		}
	}
	if err := bm.CleanupOldBackups(); err != nil {
		t.Fatalf("CleanupOldBackups failed: %v", err)
	}
	if _, err := os.Stat(pinned); err != nil {
		t.Fatalf("pre-v3-migration backup was rotated away: %v", err)
	}
	backups, _ := bm.ListBackups()
	// The pinned one doesn't count towards the 10 (Task 187): 10 automatic + it.
	if len(backups) != 11 {
		t.Errorf("expected 10 rotated backups + the pinned one, got %d", len(backups))
	}
}

// Two backups within the same second (e.g. two quick tile saves) must both
// succeed: a name clash used to make the second VACUUM INTO fail, which the
// save then reported as "pre-update backup failed".
func TestCreateBackupWithDBSameSecondGetsDistinctNames(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	db, err := Initialize(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	seen := map[string]bool{}
	for i := 0; i < 3; i++ {
		p, err := bm.CreateBackupWithDB(db, "pre-config-update")
		if err != nil {
			t.Fatalf("backup %d: %v", i, err)
		}
		if seen[p] {
			t.Fatalf("backup %d reused path %s", i, p)
		}
		seen[p] = true
	}
}

// The copy taken before the 3.2 layout upgrade is HOPS's own: a manual
// backup can't take its name, and rotation never deletes it (it is the
// rollback path to 3.1).
func TestSanitizeManualReason_RefusesPre32Upgrade(t *testing.T) {
	if PreLayoutUpgradeReason != "pre-3.2-upgrade" {
		t.Fatalf("PreLayoutUpgradeReason = %q", PreLayoutUpgradeReason)
	}
	// Its look-alike too: a typed "." becomes "-", so "pre-3-2-upgrade" would
	// pass for the upgrade copy in the Backups list.
	for _, in := range []string{"pre-3.2-upgrade", "PRE-3.2-UPGRADE", " pre-3.2-upgrade ", "pre-3-2-upgrade"} {
		if got, err := SanitizeManualReason(in); err == nil {
			t.Errorf("%q: reserved reason accepted as %q", in, got)
		}
	}
	if !IsProtectedBackup(BackupPrefix + "2026-11-04_09-00-00_" + PreLayoutUpgradeReason + BackupSuffix) {
		t.Error("the pre-3.2-upgrade backup is not protected from rotation")
	}
}

func TestCreateBackupUnlessCurrent_SkipsWhenNewestCopyIsIdentical(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	db, err := Initialize(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT OR REPLACE INTO config (id, data) VALUES (1, '{"a":1}')`); err != nil {
		t.Fatal(err)
	}
	p1, existing, err := bm.CreateBackupUnlessCurrent(db, "pre-3.2-upgrade")
	if err != nil || existing {
		t.Fatalf("first: existing=%v err=%v", existing, err)
	}
	p2, existing, err := bm.CreateBackupUnlessCurrent(db, "pre-3.2-upgrade")
	if err != nil || !existing || p2 != p1 {
		t.Fatalf("second: existing=%v p1=%s p2=%s err=%v", existing, p1, p2, err)
	}
	// Changed data: a new copy is taken.
	if _, err := db.Exec(`UPDATE config SET data = '{"a":2}' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	p3, existing, err := bm.CreateBackupUnlessCurrent(db, "pre-3.2-upgrade")
	if err != nil || existing || p3 == p1 {
		t.Fatalf("third: existing=%v err=%v", existing, err)
	}
	// A different reason never matches another reason's copy.
	_, existing, err = bm.CreateBackupUnlessCurrent(db, "pre-v3-migration")
	if err != nil || existing {
		t.Fatalf("other reason: existing=%v err=%v", existing, err)
	}
	list, _ := bm.ListBackups()
	if len(list) != 3 {
		t.Fatalf("backups = %d, want 3", len(list))
	}
}

// A copy is reused only when it holds the same settings as well as the same
// dashboards: a settings change between attempts takes a new copy.
func TestCreateBackupUnlessCurrent_SettingsChangeTakesNewCopy(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	db, err := Initialize(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT OR REPLACE INTO config (id, data) VALUES (1, '{"a":1}')`); err != nil {
		t.Fatal(err)
	}
	p1, existing, err := bm.CreateBackupUnlessCurrent(db, "pre-3.2-upgrade")
	if err != nil || existing {
		t.Fatalf("first: existing=%v err=%v", existing, err)
	}
	if _, err := db.Exec(`INSERT OR REPLACE INTO app_settings (key, value) VALUES ('test.key', 'changed')`); err != nil {
		t.Fatal(err)
	}
	p2, existing, err := bm.CreateBackupUnlessCurrent(db, "pre-3.2-upgrade")
	if err != nil || existing || p2 == p1 {
		t.Fatalf("after a settings change: existing=%v p1=%s p2=%s err=%v, want a new copy", existing, p1, p2, err)
	}
}

// A copy that can't be read is never trusted: a new copy is taken and the
// read failure is logged at WARN.
func TestCreateBackupUnlessCurrent_UnreadableCopyTakesNewCopyAndWarns(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	db, err := Initialize(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT OR REPLACE INTO config (id, data) VALUES (1, '{"a":1}')`); err != nil {
		t.Fatal(err)
	}
	p1, _, err := bm.CreateBackupUnlessCurrent(db, "pre-3.2-upgrade")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p1, []byte("not a database, just some bytes that are long enough to look like a header"), 0o600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	p2, existing, err := bm.CreateBackupUnlessCurrent(db, "pre-3.2-upgrade")
	if err != nil || existing || p2 == p1 {
		t.Fatalf("unreadable copy: existing=%v p1=%s p2=%s err=%v, want a new copy", existing, p1, p2, err)
	}
	if !strings.Contains(buf.String(), "level=WARN") || !strings.Contains(buf.String(), filepath.Base(p1)) {
		t.Errorf("no WARN naming the unreadable copy; log:\n%s", buf.String())
	}
}

// Task 199: the safety backups before an upgrade ("pre-upgrade-to-3.2.1") are
// HOPS's own: a manual backup can't take a name that would pass for one, and
// they start pinned.
func TestSanitizeManualReason_RefusesUpgradeNames(t *testing.T) {
	for _, in := range []string{"pre-upgrade-to-3.2.1", "pre-upgrade-to-3-2-1", "Pre-Upgrade-To-anything"} {
		if got, err := SanitizeManualReason(in); err == nil {
			t.Errorf("%q: reserved reason accepted as %q", in, got)
		}
	}
	name := BackupPrefix + "2026-11-27_09-00-00Z_" + UpgradeReason("3.2.1") + CompressedSuffix
	if BackupReason(name) != "pre-upgrade-to-3.2.1" {
		t.Fatalf("its reason reads as %q", BackupReason(name))
	}
	if !IsProtectedBackup(name) {
		t.Error("the safety backup before an upgrade doesn't start pinned")
	}
}

// R3.6c: the preview's log said "until=2126-12-05", read as a real moment: a hold with no end is said in words.
func TestCleanupWaitLogSaysAHoldInWords(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	msg, args := cleanupWaitLog(now.AddDate(100, 0, 0), now)
	if got := fmt.Sprint(args...); strings.Contains(got, "2126") || !strings.Contains(got, "never (held)") ||
		!strings.Contains(msg, "never run while the new tables hold the backups") {
		t.Fatalf("%s %v", msg, args)
	}
	if _, args := cleanupWaitLog(now.Add(24*time.Hour), now); !strings.Contains(fmt.Sprint(args...), "2026-12-06T10:00:00Z") {
		t.Fatalf("a real wait: %v", args)
	}
}
