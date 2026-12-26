package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Task 187: `hops unpack-backup` puts a compressed backup's database beside it,
// never over a file, and says when the file is damaged.
func TestUnpackBackupCommand(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	makeResetDB(t, dir, true)
	db := openResetDB(t, dir, "")
	defer db.Close()
	s := store.NewBackupService(db, dir, store.NewPictures(filepath.Join(dir, "pictures")), nil)
	m, err := s.Make(ctx, store.BackupByYou, "")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(s.Dir(), m.Backup.FileName)
	if !strings.HasSuffix(p, ".db.gz") {
		t.Fatalf("test set-up: %s isn't a compressed backup", p)
	}
	var out, errOut bytes.Buffer
	if code := runUnpackBackup([]string{p}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	// Task 199 (B2): written under a name the backups list ignores, so it is
	// never shown as a second backup dated today (R3).
	plain := filepath.Join(filepath.Dir(p), "unpacked-"+strings.TrimSuffix(filepath.Base(p), ".gz"))
	if err := store.CheckBackupFile(ctx, plain); err != nil {
		t.Fatalf("the unpacked file isn't a HOPS database: %v", err)
	}
	if _, err := os.Lstat(strings.TrimSuffix(p, ".gz")); !os.IsNotExist(err) {
		t.Fatalf("it wrote a file the backups list shows: %v", err)
	}
	if list, err := s.List(ctx); err != nil || len(list.Backups) != 1 || len(list.FilesWithNoRow) != 0 {
		t.Fatalf("the backups list after unpacking: %+v (%v), want the one backup", list, err)
	}
	if !strings.Contains(out.String(), "reset-password") || !strings.Contains(out.String(), plain) {
		t.Errorf("it doesn't say where it is and to run reset-password: %s", out.String())
	}
	// Never over an existing file: refused in plain words, nothing changed.
	before, _ := os.ReadFile(plain)
	errOut.Reset()
	if code := runUnpackBackup([]string{p}, &out, &errOut); code == 0 {
		t.Fatal("it unpacked over the file already there")
	}
	if !strings.Contains(errOut.String(), "is already there, so nothing was changed") {
		t.Errorf("the refusal: %s", errOut.String())
	}
	if after, _ := os.ReadFile(plain); string(after) != string(before) {
		t.Fatal("the file already there was changed")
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

// Task 187: a backup holds no admin (store.Scrub), so the hand-restore steps (unpack it, put it in place as hops.db;
// DEPLOY.md › Database problems) end with `hops reset-password`, which must give a temporary password that signs in
// on that file and asks for a new one.
func TestResetPasswordWorksOnAnUnpackedBackup(t *testing.T) {
	ctx := context.Background()
	src := t.TempDir()
	makeResetDB(t, src, true)
	db := openResetDB(t, src, "")
	s := store.NewBackupService(db, src, store.NewPictures(filepath.Join(src, "pictures")), nil)
	m, err := s.Make(ctx, store.BackupByYou, "")
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(s.Dir(), m.Backup.FileName)
	var out, errOut bytes.Buffer
	if code := runUnpackBackup([]string{p}, &out, &errOut); code != 0 {
		t.Fatalf("unpack: exit %d: %s", code, errOut.String())
	}
	dir := t.TempDir()
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(p), "unpacked-"+strings.TrimSuffix(filepath.Base(p), ".gz")))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "hops.db"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	check := openResetDB(t, dir, "")
	defer check.Close()
	if _, err := store.ReadAdmin(ctx, check); !errors.Is(err, store.ErrNoAdmin) {
		t.Fatalf("the backup holds an admin (%v)", err)
	}
	out.Reset()
	errOut.Reset()
	if code := runResetPassword(dir, nil, &out, &errOut); code != 0 {
		t.Fatalf("reset-password: exit %d: %s", code, errOut.String())
	}
	res, err := newSignIns(check).LoginReplacing(temporaryPassword(t, out.String()), 24, "")
	if err != nil || !res.MustChangePassword {
		t.Fatalf("the temporary password: %+v %v", res, err)
	}
}
