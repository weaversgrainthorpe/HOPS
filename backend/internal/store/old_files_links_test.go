package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Review 3.6e fixes G2 and G4: what in an old folder isn't a plain file. As the upgrade's clean-up does (removeTree), a
// link inside an old folder is a link to remove (its Delete removes only the link) and is never followed, hashed or
// marked; a pipe or a device is never opened. An old folder that is a link to a place HOPS can't reach is said as one,
// never offered as a file to delete, and Delete never says "Deleted" for a file it couldn't reach.

// G2 (a): a link inside an old folder is listed as a link, never hashed through to what it points to (outside the data
// folder) or marked "may be the only copy"; Delete removes only the link.
func TestALinkInAnOldFolderIsListedAsALinkAndNeverFollowed(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	elsewhere := filepath.Join(t.TempDir(), "mine.png")
	if err := os.WriteFile(elsewhere, pngBytes("not HOPS's"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(f.dir, "icons"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, filepath.Join(f.dir, "icons", "mine.png")); err != nil {
		t.Fatal(err)
	}
	list, err := f.s.OldFiles(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("%+v %v", list, err)
	}
	if o := list[0]; o.Path != "icons/mine.png" || !o.Link || o.OwnCopy != "" || o.Picture != "" || o.Bytes != 0 || o.Folder {
		t.Fatalf("the link: %+v", o)
	}
	if err := f.s.DeleteOldFile(ctx, "icons/mine.png"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(f.dir, "icons", "mine.png")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the link is still there: %v", err)
	}
	if _, err := os.Stat(elsewhere); err != nil {
		t.Fatalf("what it pointed to: %v", err)
	}
}

// G2 (b): a pipe in an old folder is never opened (opening one waits for ever, and with it the whole Settings › Backups
// page); it is listed, and Delete removes it as the clean-up would.
func TestAPipeInAnOldFolderNeverHangsTheList(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	if err := os.MkdirAll(filepath.Join(f.dir, "icons"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(f.dir, "icons", "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	type answer struct {
		list []OldFile
		err  error
	}
	done := make(chan answer, 1)
	go func() {
		l, err := f.s.OldFiles(ctx)
		done <- answer{l, err}
	}()
	var got answer
	select {
	case got = <-done:
	case <-time.After(10 * time.Second):
		// The list is stuck opening the pipe: open its other end so the test can end, then fail.
		if w, err := os.OpenFile(filepath.Join(f.dir, "icons", "pipe"), os.O_WRONLY, 0); err == nil {
			_ = w.Close()
		}
		<-done
		t.Fatal("the list opened the pipe and waited on it")
	}
	if got.err != nil || len(got.list) != 1 || got.list[0].Path != "icons/pipe" || got.list[0].OwnCopy != "" {
		t.Fatalf("%+v %v", got.list, got.err)
	}
	if err := f.s.DeleteOldFile(ctx, "icons/pipe"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(f.dir, "icons", "pipe")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the pipe is still there: %v", err)
	}
}

// G4: an old folder at the top of the data folder that is a link to a place HOPS can't reach now (a disk that isn't
// connected). The link is listed as that, never as a file to delete; Delete of a file listed before the disk went says
// it couldn't reach it (can't reach is never gone), and leaves it; the link itself is never deleted.
func TestAnOldFolderLinkedToAPlaceHOPSCantReach(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	disk := t.TempDir()
	putOld(t, disk, "icons/a.png", "a")
	if err := os.Symlink(filepath.Join(disk, "icons"), filepath.Join(f.dir, "icons")); err != nil {
		t.Fatal(err)
	}
	if err := f.s.DeleteOldFile(ctx, "icons"); !errors.Is(err, ErrNoLeftover) {
		t.Fatalf("Delete of the working link itself = %v, want refused", err)
	}
	list, err := f.s.OldFiles(ctx)
	if err != nil || len(list) != 1 || list[0].Path != "icons/a.png" {
		t.Fatalf("with the disk there: %+v %v", list, err)
	}
	away := disk + "-away" // the disk is unplugged
	if err := os.Rename(disk, away); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Rename(away, disk) })
	list, err = f.s.OldFiles(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("with the disk away: %+v %v", list, err)
	}
	if o := list[0]; o.Path != "icons" || o.Unreachable != FolderAway || o.Folder || o.Link {
		t.Fatalf("the link to a place HOPS can't reach: %+v", o)
	}
	if err := f.s.DeleteOldFile(ctx, "icons/a.png"); !errors.Is(err, ErrOldFolderUnreachable) {
		t.Fatalf("Delete of a file on the disk that is away = %v, want ErrOldFolderUnreachable", err)
	}
	if err := f.s.DeleteOldFile(ctx, "icons"); !errors.Is(err, ErrNoLeftover) {
		t.Fatalf("Delete of the link = %v, want refused", err)
	}
	if _, err := os.Lstat(filepath.Join(f.dir, "icons")); err != nil {
		t.Fatalf("the link: %v", err)
	}
	if err := os.Rename(away, disk); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(disk, "icons", "a.png")); err != nil {
		t.Fatalf("the file on the disk: %v", err)
	}
}
