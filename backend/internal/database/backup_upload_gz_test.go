package database

import (
	"bytes"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
)

// Task 187 review F5: Add a backup from a file takes a compressed backup HOPS
// made (".db.gz", from the backups folder of another HOPS): it is unpacked, at
// most to the upload limit, then checked and stored like a plain one.
func TestUploadTakesACompressedBackupHOPSMade(t *testing.T) {
	dbPath, db := initDB(t)
	bm := NewBackupManager(dbPath)
	made, err := bm.CreateBackupWithDB(db, "manual")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(made)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	res, err := bm.StoreUpload(f, UploadCaps{Total: 64 << 20})
	if err != nil {
		t.Fatalf("a .db.gz HOPS made was refused: %v", err)
	}
	if !strings.HasSuffix(res.Name, "_uploaded"+CompressedSuffix) || !res.Legacy {
		t.Fatalf("stored as %+v", res)
	}
	if err := checkBackupFile(mustUnpack(t, bm, res.Name)); err != nil {
		t.Fatalf("the stored upload isn't sound: %v", err)
	}
}

// One that unpacks to more than the limit is refused, saying so, and leaves nothing.
func TestUploadRefusesACompressedFileThatUnpacksPastTheLimit(t *testing.T) {
	dbPath, _ := initDB(t)
	bm := NewBackupManager(dbPath)
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write([]byte("SQLite format 3\x00"))
	zw.Write(make([]byte, 8<<20)) // 8 MB of zeros: a few KB packed
	zw.Close()
	_, err := bm.StoreUpload(bytes.NewReader(buf.Bytes()), UploadCaps{Total: 1 << 20})
	var ibe *InvalidBackupError
	if !errors.As(err, &ibe) || !strings.Contains(ibe.Reason, "unpacks to more than 1.0 MB") {
		t.Fatalf("err = %v; want a refusal saying it unpacks to more than the limit", err)
	}
	left, _ := filepath.Glob(filepath.Join(bm.backupDir, ".upload-*"))
	if len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
	if list, _ := bm.ListBackups(); len(list) != 0 {
		t.Fatalf("stored: %+v", list)
	}
}

// A compressed file that is damaged, or doesn't hold a database, is refused plainly.
func TestUploadRefusesADamagedOrForeignCompressedFile(t *testing.T) {
	dbPath, _ := initDB(t)
	bm := NewBackupManager(dbPath)
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write(bytes.Repeat([]byte("not a database "), 1000))
	zw.Close()
	for name, data := range map[string][]byte{"foreign": buf.Bytes(), "cut short": buf.Bytes()[:buf.Len()/2]} {
		_, err := bm.StoreUpload(bytes.NewReader(data), UploadCaps{Total: 1 << 20})
		var ibe *InvalidBackupError
		if !errors.As(err, &ibe) {
			t.Fatalf("%s: err = %v; want a refusal", name, err)
		}
	}
}

func mustUnpack(t *testing.T, bm *BackupManager, name string) string {
	t.Helper()
	plain, done, err := bm.openBackupPlain(filepath.Join(bm.backupDir, name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(done)
	return plain
}

// Review F19: what an interrupted compressed upload leaves (".upload-*.tmp.gz",
// ".upload-*.tmp.db") is swept at start like the plain one; one that can't be
// swept is said as a backup problem, never only logged.
func TestSweepTakesCompressedUploadLeftovers(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	os.MkdirAll(bm.backupDir, 0o755)
	stale := []string{filepath.Join(bm.backupDir, ".upload-1.tmp.gz"), filepath.Join(bm.backupDir, ".upload-1.tmp.db"), filepath.Join(bm.backupDir, ".upload-1.tmp.db.gz")}
	for _, f := range stale {
		os.WriteFile(f, []byte("x"), 0o600)
	}
	if err := SweepStaleTempFiles(dbPath); err != nil {
		t.Fatal(err)
	}
	for _, f := range stale {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Errorf("%s not swept", filepath.Base(f))
		}
	}
	bm.RecordTempFilesLeft(errors.New("x"))
	found := false
	for _, p := range bm.Problems() {
		if p.Kind == dbcheck.ProblemTempFilesLeft && strings.Contains(p.Reason, "temporary files") && !strings.Contains(p.Reason, bm.backupDir) {
			found = true
		}
	}
	if !found {
		t.Fatalf("not said: %+v", bm.Problems())
	}
}

// Review 2 (R2-2): a damaged backup HOPS couldn't mark says so (Marked false,
// with why), so the page never says "It is marked" when it isn't.
func TestDamagedBackupSaysWhetherItWasMarked(t *testing.T) {
	dbPath, db := initDB(t)
	bm := NewBackupManager(dbPath)
	p, err := bm.CreateBackupWithDB(db, "manual")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(p)
	os.WriteFile(p, raw[:len(raw)/2], 0o600)
	old := writePinMark
	writePinMark = func(string) error { return os.ErrPermission }
	t.Cleanup(func() { writePinMark = old })
	_, _, _, err = bm.BuildBackupArchive(filepath.Base(p))
	var de *DamagedBackupError
	if !errors.As(err, &de) || de.Marked || de.MarkErr == nil {
		t.Fatalf("err = %#v; want a damaged backup that couldn't be marked", err)
	}
	writePinMark = old
	err = bm.RestoreBackup(db, filepath.Base(p), "$2a$10$abcdefghijklmnopqrstuv")
	if !errors.As(err, &de) || !de.Marked {
		t.Fatalf("err = %#v; want a damaged backup, marked", err)
	}
}
