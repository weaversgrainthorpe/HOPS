package database

import (
	"errors"

	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
)

// Task 187: new backups are stored compressed; old ".db" ones still work.

// unpacked is the backup at path as a plain database a test can open: itself,
// or (compressed) an unpacked copy in the test's own folder.
func unpacked(t *testing.T, path string) string {
	t.Helper()
	if !isCompressedBackup(path) {
		return path
	}
	out := filepath.Join(t.TempDir(), strings.TrimSuffix(filepath.Base(path), ".gz"))
	if err := gunzipFile(path, out); err != nil {
		t.Fatalf("unpack %s: %v", path, err)
	}
	return out
}

// editBackup changes a (compressed) backup in place: unpacked, edited by fn,
// and stored compressed again.
func editBackup(t *testing.T, path string, fn func(plain string)) {
	t.Helper()
	if !isCompressedBackup(path) {
		fn(path)
		return
	}
	plain := unpacked(t, path)
	fn(plain)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := gzipFile(plain, path); err != nil {
		t.Fatal(err)
	}
}

func TestNewBackupsAreCompressed(t *testing.T) {
	dbPath, db := initDB(t)
	bm := NewBackupManager(dbPath)
	p, err := bm.CreateBackupWithDB(db, "manual")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(p, CompressedSuffix) {
		t.Fatalf("a new backup is stored compressed: %s", p)
	}
	plain, done, err := bm.openBackupPlain(p)
	if err != nil {
		t.Fatal(err)
	}
	pfi, _ := os.Stat(plain)
	gfi, _ := os.Stat(p)
	if err := ValidateHOPSDatabase(plain); err != nil {
		t.Fatalf("the unpacked backup is a HOPS database: %v", err)
	}
	done()
	if gfi.Size()*2 > pfi.Size() {
		t.Errorf("compressed %d bytes, unpacked %d: want well under half", gfi.Size(), pfi.Size())
	}
	if _, err := os.Lstat(plain); !os.IsNotExist(err) {
		t.Error("the unpacked copy outlived done()")
	}
	// Listed, with the stored size, its kind and its default pin.
	for _, b := range listed(t, bm) {
		if b.Name == filepath.Base(p) {
			if b.Size != gfi.Size() || b.Kind != "manual" || !b.Pinned {
				t.Errorf("listed as %+v; want the stored size %d, kind manual, pinned", b, gfi.Size())
			}
			return
		}
	}
	t.Fatal("the compressed backup isn't listed")
}

// Compressed and old plain backups are both restored.
func TestRestoreCompressedAndPlainBackups(t *testing.T) {
	dbPath, db := initDB(t)
	bm := NewBackupManager(dbPath)
	gz, err := bm.CreateBackupWithDB(db, "manual")
	if err != nil {
		t.Fatal(err)
	}
	plainName := BackupPrefix + "2026-01-01_00-00-00_manual" + BackupSuffix
	seedSignIns(t, db)
	writeOldBackup(t, bm, db, plainName)
	for _, name := range []string{filepath.Base(gz), plainName} {
		if err := bm.RestoreBackup(db, name, testRestoreHash); err != nil {
			t.Fatalf("restore %s: %v", name, err)
		}
		if err := ValidateHOPSDatabase(restoreswap.PendingRestorePath(dbPath)); err != nil {
			t.Fatalf("%s: the stage is a HOPS database: %v", name, err)
		}
		if err := bm.DiscardPendingRestore(); err != nil {
			t.Fatal(err)
		}
	}
}

// A compressed backup that can't be unpacked is never restored, and nothing
// (no stage, no unpacked copy) is left.
func TestDamagedCompressedBackupIsNotRestored(t *testing.T) {
	dbPath, db := initDB(t)
	bm := NewBackupManager(dbPath)
	p, err := bm.CreateBackupWithDB(db, "manual")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(p)
	if err := os.WriteFile(p, raw[:len(raw)/2], 0o600); err != nil { // cut short
		t.Fatal(err)
	}
	err = bm.RestoreBackup(db, filepath.Base(p), testRestoreHash)
	if err == nil || !strings.Contains(err.Error(), "unpacked") {
		t.Fatalf("err = %v, want a refusal saying it couldn't be unpacked", err)
	}
	if _, err := os.Lstat(restoreswap.PendingRestorePath(dbPath)); err == nil {
		t.Fatal("a damaged backup was staged")
	}
	if _, err := os.Lstat(restoreswap.PendingRestorePath(dbPath) + ".tmp"); err == nil {
		t.Fatal("the half-unpacked stage was left")
	}
	left, _ := filepath.Glob(filepath.Join(bm.backupDir, scrubTempPrefix+"*"))
	if len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}
}

// A backup that can't be compressed is not made, and the failure is said.
func TestCompressionFailureMakesNoBackup(t *testing.T) {
	dbPath, db := initDB(t)
	bm := NewBackupManager(dbPath)
	old := gzipFile
	gzipFile = func(string, string) error { return errors.New("disk said no") }
	t.Cleanup(func() { gzipFile = old })
	if _, err := bm.CreateBackupWithDB(db, "manual"); err == nil {
		t.Fatal("a backup that couldn't be compressed was reported as made")
	}
	if list, _ := bm.ListBackups(); len(list) != 0 {
		t.Fatalf("a backup was left: %+v", list)
	}
	left, _ := filepath.Glob(filepath.Join(bm.backupDir, scrubTempPrefix+"*"))
	if len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}
	found := false
	for _, p := range bm.Problems() {
		if p.Kind == dbcheck.ProblemBackupFailed {
			found = true
		}
	}
	if !found {
		t.Fatal("the failed backup isn't said")
	}
}

// An uploaded backup is stored compressed too.
func TestUploadIsStoredCompressed(t *testing.T) {
	dbPath, db := initDB(t)
	bm := NewBackupManager(dbPath)
	seedSignIns(t, db)
	src := writeOldBackup(t, bm, db, BackupPrefix+"2026-01-01_00-00-00_manual"+BackupSuffix)
	f, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	res, err := bm.StoreUpload(f, UploadCaps{Total: 64 << 20})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(res.Name, CompressedSuffix) {
		t.Fatalf("stored as %s, want compressed", res.Name)
	}
}

func TestBackupNamesWithAndWithoutCompression(t *testing.T) {
	for _, n := range []string{"hops-backup-2026-01-01_00-00-00Z_manual.db", "hops-backup-2026-01-01_00-00-00Z_manual.db.gz"} {
		if err := ValidateBackupName(n); err != nil {
			t.Errorf("%s: %v", n, err)
		}
		if BackupReason(n) != "manual" {
			t.Errorf("%s: reason %q", n, BackupReason(n))
		}
		if ArchiveName(n) != "hops-backup-2026-01-01_00-00-00Z_manual.zip" {
			t.Errorf("%s: archive %q", n, ArchiveName(n))
		}
	}
	if ValidateBackupName("hops-backup-x.gz") == nil {
		t.Error("a .gz that isn't a .db.gz was accepted")
	}
}
