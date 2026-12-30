package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Task 4.1, items 6 and 7: Check database's backups part also finds what Settings › Backups lists for the admin to
// delete: a backup file that isn't in the list, a copy of the database HOPS set aside, and the old files an upgrade
// left. Each is counted (the page says where it is listed, with Delete); none makes HOPS's database "problems", as a
// damaged backup doesn't. Each is made the way it really happens: a file copied in by hand (or a crash between file and
// list), a restore while the database was damaged, an upgrade that couldn't delete an old file.
func TestCheckDatabaseBackupsPartCountsWhatSettingsBackupsListsToDelete(t *testing.T) {
	f := checkFixture(t)
	f.make(t, "by-you")
	writeIn(t, f.s.Dir(), "hops-backup-2026-10-01_09-00-00Z_manual.db")
	writeIn(t, f.dir, liveDBName+".damaged-2026-10-01_09-00-00Z")
	if err := os.MkdirAll(filepath.Join(f.dir, oldIconsDir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.dir, oldIconsDir, "nas.png"), pngBytes("a picture only the old folder has"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeIn(t, f.dir, oldBackgroundsList)
	for _, full := range []bool{false, true} {
		res := runCheck(f, full)
		if res.Outcome != dbcheck.CheckOK || res.Count != 0 {
			t.Fatalf("full=%v: outcome %q, findings %+v: the database itself is sound", full, res.Outcome, res.Findings)
		}
		p := partOf(t, res, dbcheck.PartBackups)
		if p.State != dbcheck.PartProblems || p.Problems != 0 || p.Files == nil {
			t.Fatalf("full=%v: backups part %+v", full, p)
		}
		if got := *p.Files; got.NoFile != 0 || got.NotListed != 1 || got.SetAside != 1 || got.OldFiles != 2 || got.OnlyCopies != 1 ||
			len(got.Unchecked) != 0 {
			t.Fatalf("full=%v: files %+v: want 1 not in the list, 1 set aside, 2 old files (1 maybe the only copy)", full, got)
		}
	}
}

// A healthy HOPS: the part says it looked, and found none of them.
func TestCheckDatabaseBackupsPartOnAHealthyHOPSFindsNoFilesToDelete(t *testing.T) {
	f := checkFixture(t)
	f.make(t, "by-you")
	p := partOf(t, runCheck(f, false), dbcheck.PartBackups)
	if p.State != dbcheck.PartOK || p.Files == nil || *p.Files != (dbcheck.BackupFolderFiles{}) {
		t.Fatalf("backups part %+v files %+v", p, p.Files)
	}
}

// Task 9.01 (A01-1): a backup there was no room to unpack is said so, on Windows too (whose own words differ), and for
// a used-up quota; any other error while unpacking may be of the reading or the writing, and is said so (its review,
// finding 2).
func TestABackupWithNoRoomToUnpackItSaysSo(t *testing.T) {
	const noRoom = "there wasn't room on the disk to unpack it"
	for _, c := range []struct {
		why  error
		want string
	}{
		{syscall.ENOSPC, noRoom},
		{errors.New("There is not enough space on the disk."), noRoom},
		{errors.New("disk quota exceeded"), noRoom},
		{errors.New("input/output error"), "HOPS couldn't read or unpack its file (" + plainerr.LogsHaveReason + ")"},
	} {
		err := unpackFailed(&fs.PathError{Op: "write", Path: "backup.db", Err: c.why})
		if got := backupCheckWhy(err); got != c.want {
			t.Errorf("%v: %q", c.why, got)
		}
	}
}
