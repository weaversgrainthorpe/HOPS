package store

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// Task 9.01 (A01-1): a disk with no room to unpack a good backup is a failure of HOPS's own, never a damaged backup.
// Here the disk's refusal is the system's own limit on how big a file this program may write.

// unpacksTo is what the backups of these tests unpack to: more than noRoomAbove lets HOPS write.
const (
	unpacksTo   = 8 << 20
	noRoomAbove = 4 << 20
)

// withNoRoom runs fn while no file can grow past noRoomAbove.
func withNoRoom(t *testing.T, fn func()) {
	t.Helper()
	var was syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &was); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: noRoomAbove, Max: was.Max}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &was); err != nil {
			t.Fatal(err)
		}
	}()
	fn()
}

// bigBackup is f's one backup, its file sound gzip that unpacks to unpacksTo bytes.
func bigBackup(t *testing.T, f *backupFixture) Backup {
	t.Helper()
	b := f.make(t, backupByYou)
	if err := os.WriteFile(filepath.Join(f.s.Dir(), b.FileName), gzipped(t, make([]byte, unpacksTo)), 0o600); err != nil {
		t.Fatal(err)
	}
	return b
}

// gzipped is b compressed as a backup's file is.
func gzipped(t *testing.T, b []byte) []byte {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "plain"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := gzipTo(filepath.Join(dir, "plain"), filepath.Join(dir, "gz")); err != nil {
		t.Fatal(err)
	}
	return mustRead(t, dir, "gz")
}

func notMarked(t *testing.T, f *backupFixture, b Backup) {
	t.Helper()
	got, err := f.s.ByName(context.Background(), b.FileName)
	if err != nil || got.DamagedAt != 0 {
		t.Fatalf("a good backup is marked damaged (%q), %v", got.DamageDetail, err)
	}
}

func TestADiskWithNoRoomNeverMarksABackupDamaged(t *testing.T) {
	ctx := context.Background()
	f := newBackupFixture(t)
	b := bigBackup(t, f)
	t.Run("Check database", func(t *testing.T) {
		withNoRoom(t, func() {
			part := f.s.checkBackupFiles(ctx)
			if len(part.UncheckedBackups) != 1 || part.Problems != 0 {
				t.Errorf("%d damaged, not checked: %+v; want the backup said as one HOPS couldn't check", part.Problems, part.UncheckedBackups)
			}
		})
		notMarked(t, f, b)
	})
	t.Run("Download", func(t *testing.T) {
		withNoRoom(t, func() {
			_, _, _, err := f.s.BuildArchive(ctx, b.FileName)
			var fl *Failure
			if !errors.As(err, &fl) || !strings.HasPrefix(fl.What, "couldn't download the backup: HOPS couldn't make its download file.") {
				t.Errorf("BuildArchive = %v; want a failure to make the file", err)
			}
		})
		notMarked(t, f, b)
	})
	t.Run("Restore", func(t *testing.T) {
		withNoRoom(t, func() {
			_, err := f.s.StageRestore(ctx, b.FileName, "$2a$10$x")
			var fl *Failure
			if !errors.As(err, &fl) || !strings.HasPrefix(fl.What, restoreStageLead) {
				t.Errorf("StageRestore = %v; want a failure to get it ready", err)
			}
		})
		notMarked(t, f, b)
	})
	t.Run("hops unpack-backup", func(t *testing.T) {
		withNoRoom(t, func() {
			_, err := UnpackBackupFile(filepath.Join(f.s.Dir(), b.FileName), func(string) error { return nil }, nil)
			var ue *UnpackError
			var pe *fs.PathError
			if errors.As(err, &ue) || !errors.As(err, &pe) {
				t.Errorf("UnpackBackupFile = %v; want the failed write itself", err)
			}
		})
	})
}

func TestADiskWithNoRoomNeverCallsAnAddedFileDamaged(t *testing.T) {
	big := make([]byte, unpacksTo)
	copy(big, "SQLite format 3\x00")
	f := newBackupFixture(t)
	e := zipEntries(t, buildArchive(t, f, f.make(t, backupByYou).FileName))
	e[archiveDBName] = big
	setManifest(t, e, func(m *ArchiveManifest) {
		for i := range m.Files {
			if m.Files[i].Path == archiveDBName {
				m.Files[i].Size, m.Files[i].SHA256 = int64(len(big)), fingerprint(big)
			}
		}
	})
	for what, file := range map[string][]byte{"a .db.gz": gzipped(t, big), "a .zip": rezip(t, e)} {
		t.Run(what, func(t *testing.T) {
			withNoRoom(t, func() {
				_, err := f.s.AddFromFile(context.Background(), bytes.NewReader(file), testLimits)
				var fl *Failure
				if !errors.As(err, &fl) || fl.What != addFromFileFailed {
					t.Errorf("AddFromFile = %v; want the failure to store it", err)
				}
			})
		})
	}
}

func TestADiskWithNoRoomStopsTheUpgradeAndNeverListsABackupAsDamaged(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, oldBackupsDir), 0o700); err != nil {
		t.Fatal(err)
	}
	const name = "hops-backup-2026-01-03_03-04-05_startup.db.gz"
	gz := gzipped(t, make([]byte, unpacksTo))
	if err := os.WriteFile(filepath.Join(dir, oldBackupsDir, name), gz, 0o600); err != nil {
		t.Fatal(err)
	}
	b := &oldBackup{name: name, size: int64(len(gz))}
	withNoRoom(t, func() {
		err := prepareBackups(context.Background(), dir, &DataFolder{backups: []*oldBackup{b}}, 1)
		var fl *Failure
		if !errors.As(err, &fl) || fl.What != upgradeWriteFailed || b.damaged != "" {
			t.Errorf("prepareBackups = %v, damaged %q; want the upgrade stopped", err, b.damaged)
		}
	})
}
