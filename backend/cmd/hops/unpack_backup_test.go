package main

import (
	"bytes"
	"compress/gzip"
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
