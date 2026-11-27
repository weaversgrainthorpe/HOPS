package main

import (
	"bytes"
	"compress/gzip"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// Task 187: `hops unpack-backup` puts a compressed backup's database beside it,
// never over a file, and says when the file is damaged.
func TestUnpackBackupCommand(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "hops.db")
	db, err := database.Initialize(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	bm := database.NewBackupManager(dbPath)
	p, err := bm.CreateBackupWithDB(db, "manual")
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := runUnpackBackup([]string{p}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	plain := strings.TrimSuffix(p, ".gz")
	if err := database.ValidateHOPSDatabase(plain); err != nil {
		t.Fatalf("the unpacked file isn't a HOPS database: %v", err)
	}
	if !strings.Contains(out.String(), "reset-password") {
		t.Errorf("it doesn't say to run reset-password: %s", out.String())
	}
	// Never over an existing file.
	if code := runUnpackBackup([]string{p}, &out, &errOut); code == 0 {
		t.Fatal("it unpacked over the file already there")
	}
	// A damaged one is said, and leaves nothing.
	bad := filepath.Join(dir, "hops-backup-2026-01-01_00-00-00Z_startup.db.gz")
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write(bytes.Repeat([]byte("x"), 4096))
	zw.Close()
	if err := os.WriteFile(bad, buf.Bytes()[:buf.Len()/2], 0o600); err != nil {
		t.Fatal(err)
	}
	errOut.Reset()
	if code := runUnpackBackup([]string{bad}, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "damaged") {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	left, _ := filepath.Glob(filepath.Join(dir, "hops-backup-2026-01-01*"))
	if len(left) != 1 {
		t.Fatalf("left behind: %v", left)
	}
}

// Task 187: a backup holds no admin password, so the hand-restore steps
// (unpack it, put it in place as hops.db) end with `hops reset-password`,
// which must still give a working temporary password on that file.
func TestResetPasswordWorksOnAnUnpackedBackup(t *testing.T) {
	src := t.TempDir()
	dbPath := filepath.Join(src, "hops.db")
	db, err := database.Initialize(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	p, err := database.NewBackupManager(dbPath).CreateBackupWithDB(db, "manual")
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := runUnpackBackup([]string{p}, &out, &errOut); code != 0 {
		t.Fatalf("unpack: exit %d: %s", code, errOut.String())
	}
	dir := t.TempDir()
	raw, err := os.ReadFile(strings.TrimSuffix(p, ".gz"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "hops.db"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	check, err := sql.Open("sqlite", filepath.Join(dir, "hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer check.Close()
	var hash string
	if err := check.QueryRow("SELECT password_hash FROM users WHERE username = 'admin'").Scan(&hash); err != nil || hash != "" {
		t.Fatalf("the backup holds a password hash (%q, %v)", hash, err)
	}
	out.Reset()
	errOut.Reset()
	if code := runResetPassword(dir, nil, &out, &errOut); code != 0 {
		t.Fatalf("reset-password: exit %d: %s", code, errOut.String())
	}
	var must int
	if err := check.QueryRow("SELECT password_hash, must_change_password FROM users WHERE username = 'admin'").Scan(&hash, &must); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$2") || must != 1 {
		t.Fatalf("after reset-password: hash %q, must change %d", hash, must)
	}
}
