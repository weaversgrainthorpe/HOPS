package database

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
	"golang.org/x/crypto/bcrypt"
)

// Task 187 (owner, 2026-11-27): "the password is never stored in the backup
// file", and a restore takes a new password, given in the Restore dialog.

// testRestoreHash is the new admin password's hash every test restore gives
// (a real bcrypt hash of "restored-pass", cost 4 so tests stay quick).
var testRestoreHash = func() string {
	h, err := bcrypt.GenerateFromPassword([]byte("restored-pass"), bcrypt.MinCost)
	if err != nil {
		panic(err)
	}
	return string(h)
}()

// liveHash is the admin's password hash in the live database at db.
func liveHash(t *testing.T, db *sql.DB) string {
	t.Helper()
	var h string
	if err := db.QueryRow("SELECT password_hash FROM users ORDER BY id LIMIT 1").Scan(&h); err != nil {
		t.Fatal(err)
	}
	if h == "" {
		t.Fatal("test setup: the live database has no password hash")
	}
	return h
}

// assertNoPassword checks the database file at path holds no password hash
// (no users row with one, no must-change flag) and that the live hash's bytes
// are nowhere in the file.
func assertNoPassword(t *testing.T, path, hash string) {
	t.Helper()
	path = unpacked(t, path)
	db, err := openReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM users WHERE password_hash != '' OR must_change_password != 0").Scan(&n); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if n != 0 {
		t.Errorf("%d users rows still hold a password hash or the must-change flag", n)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(hash)) {
		t.Error("the password hash's bytes are in the file")
	}
}

func TestBackupHoldsNoPassword(t *testing.T) {
	dbPath, db := initDB(t)
	hash := liveHash(t, db)
	bm := NewBackupManager(dbPath)
	p, err := bm.CreateBackupWithDB(db, "manual")
	if err != nil {
		t.Fatal(err)
	}
	plain, done, err := bm.openBackupPlain(p)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	assertNoPassword(t, plain, hash)
	// The username stays: the restore sets the password on it.
	rdb, _ := openReadOnly(plain)
	defer rdb.Close()
	var u string
	if err := rdb.QueryRow("SELECT username FROM users LIMIT 1").Scan(&u); err != nil || u != "admin" {
		t.Errorf("username = %q, %v; want admin", u, err)
	}
}

func TestDownloadHoldsNoPassword(t *testing.T) {
	dbPath, db := initDB(t)
	hash := liveHash(t, db)
	bm := NewBackupManager(dbPath)
	name := BackupPrefix + "2026-01-01_00-00-00_manual" + BackupSuffix
	seedSignIns(t, db)
	writeOldBackup(t, bm, db, name) // made before Task 187: it holds the hash
	f, _, done, err := bm.BuildBackupArchive(name)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	fi, _ := f.Stat()
	zr, err := zip.NewReader(f, fi.Size())
	if err != nil {
		t.Fatal(err)
	}
	for _, zf := range zr.File {
		if zf.Name != "hops.db" {
			continue
		}
		rc, _ := zf.Open()
		out := filepath.Join(t.TempDir(), "hops.db")
		b, _ := io.ReadAll(rc)
		rc.Close()
		if err := os.WriteFile(out, b, 0o600); err != nil {
			t.Fatal(err)
		}
		assertNoPassword(t, out, hash)
		return
	}
	t.Fatal("no hops.db in the download")
}

func TestUploadOldBackupDropsPassword(t *testing.T) {
	dbPath, db := initDB(t)
	hash := liveHash(t, db)
	bm := NewBackupManager(dbPath)
	seedSignIns(t, db)
	src := writeOldBackup(t, bm, db, BackupPrefix+"2026-01-01_00-00-00_manual"+BackupSuffix)
	raw, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	res, err := bm.StoreUpload(bytes.NewReader(raw), UploadCaps{Total: 64 << 20})
	if err != nil {
		t.Fatalf("an old backup with a password is accepted: %v", err)
	}
	plain, done, err := bm.openBackupPlain(filepath.Join(bm.backupDir, res.Name))
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	assertNoPassword(t, plain, hash)
}

// Restoring any backup, an old one holding a hash included, never uses its
// hash: the stage holds the new one, and must-change is off.
func TestRestoreSetsTheNewPassword(t *testing.T) {
	dbPath, db := initDB(t)
	old := liveHash(t, db)
	bm := NewBackupManager(dbPath)
	name := BackupPrefix + "2026-01-01_00-00-00_manual" + BackupSuffix
	seedSignIns(t, db)
	writeOldBackup(t, bm, db, name)
	if err := bm.RestoreBackup(db, name, testRestoreHash); err != nil {
		t.Fatalf("RestoreBackup: %v", err)
	}
	sdb, err := openReadOnly(restoreswap.PendingRestorePath(dbPath))
	if err != nil {
		t.Fatal(err)
	}
	defer sdb.Close()
	var h string
	var must int
	if err := sdb.QueryRow("SELECT password_hash, must_change_password FROM users WHERE username = 'admin'").Scan(&h, &must); err != nil {
		t.Fatal(err)
	}
	if h != testRestoreHash || must != 0 {
		t.Errorf("staged hash is the new one: %v, must-change %d; want the new hash and 0", h == testRestoreHash, must)
	}
	var n int
	sdb.QueryRow("SELECT COUNT(*) FROM users WHERE password_hash = ?", old).Scan(&n)
	if n != 0 {
		t.Error("the backup's own hash is still in the stage")
	}
}

// A backup with no user row at all still gets the admin, with the new password.
func TestRestoreAddsTheAdminWhenTheBackupHasNone(t *testing.T) {
	dbPath, db := initDB(t)
	bm := NewBackupManager(dbPath)
	name := BackupPrefix + "2026-01-01_00-00-00_manual" + BackupSuffix
	seedSignIns(t, db)
	p := writeOldBackup(t, bm, db, name)
	odb, err := sql.Open("sqlite", p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := odb.Exec("DELETE FROM users"); err != nil {
		t.Fatal(err)
	}
	odb.Close()
	if err := bm.RestoreBackup(db, name, testRestoreHash); err != nil {
		t.Fatalf("RestoreBackup: %v", err)
	}
	sdb, _ := openReadOnly(restoreswap.PendingRestorePath(dbPath))
	defer sdb.Close()
	var u, h string
	if err := sdb.QueryRow("SELECT username, password_hash FROM users").Scan(&u, &h); err != nil {
		t.Fatal(err)
	}
	if u != "admin" || h != testRestoreHash {
		t.Errorf("got %q with the new hash %v; want admin with it", u, h == testRestoreHash)
	}
}

// Without a valid new password nothing is restored and nothing is staged.
func TestRestoreRefusedWithoutANewPassword(t *testing.T) {
	dbPath, db := initDB(t)
	bm := NewBackupManager(dbPath)
	p, err := bm.CreateBackupWithDB(db, "manual")
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"", "plain-text-not-a-hash"} {
		err := bm.RestoreBackup(db, filepath.Base(p), h)
		if err == nil || !strings.Contains(err.Error(), "password") {
			t.Errorf("hash %q: err = %v, want a refusal naming the password", h, err)
		}
		if _, serr := os.Lstat(restoreswap.PendingRestorePath(dbPath)); serr == nil {
			t.Fatalf("hash %q: a restore was staged", h)
		}
	}
}
