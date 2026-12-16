package database

import (
	"errors"

	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
)

func TestOpenBackupForDownloadRefusesSymlink(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	if err := os.MkdirAll(bm.backupDir, 0o755); err != nil {
		t.Fatal(err)
	}
	name := BackupPrefix + "2026-01-01_00-00-00_manual" + BackupSuffix
	if err := os.Symlink(dbPath, filepath.Join(bm.backupDir, name)); err != nil {
		t.Fatal(err)
	}
	if f, _, done, err := bm.BuildBackupArchive(name); err == nil {
		f.Close()
		done()
		t.Fatal("a symlinked backup was downloaded")
	}
	if err := bm.RestoreBackup(nil, name, testRestoreHash); err == nil {
		t.Fatal("a symlinked backup was restored")
	}
}

func TestStoreUpload_StoresAndRefuses(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	f, err := os.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r, err := bm.StoreUpload(f, UploadCaps{Total: 1 << 40, PerImage: 1 << 30})
	name := r.Name
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	if !strings.HasSuffix(name, "_uploaded"+CompressedSuffix) || ValidateBackupName(name) != nil {
		t.Fatalf("bad name %q", name)
	}
	// Not restored: the live DB file is untouched and nothing is pending.
	if _, err := os.Stat(restoreswap.PendingRestorePath(dbPath)); !os.IsNotExist(err) {
		t.Fatal("an upload staged a restore")
	}
	// An invalid upload leaves nothing behind (no temp file, no backup).
	before, _ := os.ReadDir(bm.backupDir)
	if _, err := bm.StoreUpload(strings.NewReader("garbage garbage garbage garbage"), UploadCaps{Total: 1 << 40, PerImage: 1 << 30}); err == nil {
		t.Fatal("garbage stored")
	}
	after, _ := os.ReadDir(bm.backupDir)
	if len(after) != len(before) {
		t.Fatalf("invalid upload left files behind: %d -> %d", len(before), len(after))
	}
}

// The upload's final name is taken exclusively: an existing file is never replaced.
func TestPlaceExclusiveNeverReplaces(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")
	os.WriteFile(src, []byte("new"), 0o644)
	os.WriteFile(dst, []byte("old"), 0o644)
	if err := placeExclusive(src, dst); err == nil {
		t.Fatal("replaced an existing file")
	}
	if b, _ := os.ReadFile(dst); string(b) != "old" {
		t.Fatal("existing file changed")
	}
	os.Remove(dst)
	if err := placeExclusive(src, dst); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatal("source left behind")
	}
	if b, _ := os.ReadFile(dst); string(b) != "new" {
		t.Fatal("not placed")
	}
}

// Without hard links, placing falls back to an exclusive copy.
func TestPlaceExclusiveWithoutHardLinks(t *testing.T) {
	linkFile = func(string, string) error {
		return &os.LinkError{Op: "link", Err: errors.New("operation not supported")}
	}
	t.Cleanup(func() { linkFile = os.Link })
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	os.WriteFile(src, []byte("new"), 0o644)
	os.WriteFile(dst, []byte("old"), 0o644)
	if err := placeExclusive(src, dst); err == nil {
		t.Fatal("replaced an existing file")
	}
	if b, _ := os.ReadFile(dst); string(b) != "old" {
		t.Fatal("existing file changed")
	}
	os.Remove(dst)
	if err := placeExclusive(src, dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "new" {
		t.Fatal("not placed")
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatal("source left behind")
	}
}
