package store

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A copy of a damaged database kept aside is listed with the time its name carries (UTC); one an older release
// named in its computer's clock (no Z) with its file's saved date.
func TestDamagedCopiesAreListedWithTheTimeTheyWereKept(t *testing.T) {
	dir := t.TempDir()
	saved := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	for _, n := range []string{"hops.db.damaged-2026-12-01_02-03-04Z", "hops.db.damaged-2026-12-01_02-03-04Z-2", "hops.db.damaged-2026-11-25_05-00-00", "hops.db.damaged-junk"} {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, saved, saved); err != nil {
			t.Fatal(err)
		}
	}
	s := NewBackupService(nil, dir, nil, nil)
	got, err := s.DamagedCopies()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]time.Time{
		"hops.db.damaged-2026-12-01_02-03-04Z":   time.Date(2026, 12, 1, 2, 3, 4, 0, time.UTC),
		"hops.db.damaged-2026-12-01_02-03-04Z-2": time.Date(2026, 12, 1, 2, 3, 4, 0, time.UTC),
		"hops.db.damaged-2026-11-25_05-00-00":    saved,
	}
	if len(got) != len(want) {
		t.Fatalf("listed: %+v", got)
	}
	for _, c := range got {
		if !c.KeptAt.Equal(want[c.Name]) {
			t.Fatalf("%s: kept at %v, want %v", c.Name, c.KeptAt, want[c.Name])
		}
	}
}

const testDamagedCopy = "hops.db.damaged-2026-12-01_02-03-04Z"

// Task 9.02 (A02-3): only the damage is told as the damage. A cleaned copy HOPS couldn't make for any other reason is
// HOPS's own failure, so the page never offers the copy with its sign-ins and secret keys for it.
func TestADamagedCopysDownloadThatCouldntBeMadeIsntTheDamage(t *testing.T) {
	var damage *DamageStopsScrub
	kept := func(t *testing.T) (*BackupService, string) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, testDamagedCopy), []byte("not a database"), 0o600); err != nil {
			t.Fatal(err)
		}
		return NewBackupService(nil, dir, nil, nil), dir
	}
	s, _ := kept(t)
	if _, _, err := s.ScrubbedDamagedCopy(t.Context(), testDamagedCopy); !errors.As(err, &damage) {
		t.Errorf("junk: %v, want the damage", err)
	}
	s, dir := kept(t)
	if err := os.RemoveAll(s.Dir()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "backups"), nil, 0o600); err != nil { // no folder to make the copy in
		t.Fatal(err)
	}
	_, _, err := s.ScrubbedDamagedCopy(t.Context(), testDamagedCopy)
	var fl *Failure
	if errors.As(err, &damage) || !errors.As(err, &fl) || fl.What != downloadNotMade {
		t.Errorf("a backups folder it can't use: %v, want %q", err, downloadNotMade)
	}
	for _, c := range []struct {
		why    error
		damage bool
		words  string
	}{
		{errors.New("database disk image is malformed (11)"), true, ""},
		{errors.New("database or disk is full (13)"), false, "Check the disk HOPS keeps its data on has room, then click the down-arrow button (Download) on its row again"},
		{&fs.PathError{Op: "write", Path: "copy.db", Err: syscall.EDQUOT}, false, "Check the disk HOPS keeps its data on has room"},
		{context.Canceled, false, "HOPS couldn't make its download file"},
	} {
		err := scrubStopped(failure(scrubFailed, "compacting the copy", c.why))
		if errors.As(err, &damage) != c.damage || (!c.damage && (!errors.As(err, &fl) || !strings.Contains(fl.What, c.words))) {
			t.Errorf("%v: %v, want the damage: %v %q", c.why, err, c.damage, c.words)
		}
	}
}

// A data folder HOPS can't look in isn't a copy that has gone.
func TestADamagedCopyItCantLookForIsntGone(t *testing.T) {
	dir := t.TempDir()
	gone := NewBackupService(nil, dir, nil, nil)
	if _, err := gone.DamagedCopyFiles(testDamagedCopy); !errors.Is(err, ErrNoDamagedCopy) {
		t.Errorf("not there: %v", err)
	}
	notAFolder := filepath.Join(dir, "data")
	if err := os.WriteFile(notAFolder, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := NewBackupService(nil, notAFolder, nil, nil)
	_, err := s.DamagedCopyFiles(testDamagedCopy)
	var fl *Failure
	if errors.Is(err, ErrNoDamagedCopy) || !errors.As(err, &fl) || fl.What != damagedCopyNotLookedAt {
		t.Errorf("DamagedCopyFiles = %v, want %q", err, damagedCopyNotLookedAt)
	}
	if err := s.DeleteDamagedCopy(testDamagedCopy); err == nil || errors.Is(err, ErrNoDamagedCopy) {
		t.Errorf("DeleteDamagedCopy = %v, want that it couldn't look", err)
	}
}
