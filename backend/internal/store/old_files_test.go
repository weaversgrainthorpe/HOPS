package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Phase 3.6e (review 3.6c list L2; 3.6c dispatch item 10): Settings › Backups lists, under OldFilesHeading, each old
// file the upgrade's lines point at (a file of the old data folder HOPS couldn't delete or left where it was, a
// temporary copy it couldn't remove), by its name and the folder it is in, with Delete. Written before old_files.go.

// putOld writes rel (forward slashes) in dir with body.
func putOld(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func oldPaths(list []OldFile) []string {
	var out []string
	for _, f := range list {
		out = append(out, f.Path)
	}
	return out
}

// Every kind of old file a line of the upgrade's report can name is listed with its folder and size; HOPS's own
// files, the admin's own files and the pictures folder are not.
func TestTheOldFilesTheUpgradeLeftAreListed(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	sha := strings.Repeat("cd", 32)
	for rel, body := range map[string]string{
		"icons/router.png":                        "1",
		"backgrounds/sea.jpg":                     "22",
		"attic/icons/" + sha:                      "333",
		"attic/index.json":                        "{}",
		"backgrounds.json":                        "{}",
		"backups/.notices.json":                   "{}",
		"backups/.images/b1/icons/x.png":          "x",
		"backups/hops-backup-2024.db.images.json": "{}",
		".outside-copy-123":                       "tmp",
		"notes.txt":                               "the admin's own",
		"pictures/" + sha + ".png":                "not an old file",
	} {
		putOld(t, f.dir, rel, body)
	}
	if err := os.MkdirAll(filepath.Join(f.dir, "attic", "backgrounds"), 0o755); err != nil { // an empty old folder
		t.Fatal(err)
	}
	list, err := f.s.OldFiles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{".outside-copy-123", "attic/backgrounds", "attic/icons/" + sha, "attic/index.json", "backgrounds.json",
		"backgrounds/sea.jpg", "backups/.images/b1/icons/x.png", "backups/.notices.json", "backups/hops-backup-2024.db.images.json",
		"icons/router.png"}
	if got := oldPaths(list); !slices.Equal(got, want) {
		t.Fatalf("listed:\n got %q\nwant %q", got, want)
	}
	for _, o := range list {
		switch o.Path {
		case "attic/backgrounds":
			if !o.Folder || o.Name != "backgrounds" || o.In != "attic" {
				t.Errorf("the empty folder: %+v", o)
			}
		case "backgrounds/sea.jpg":
			if o.Folder || o.Name != "sea.jpg" || o.In != "backgrounds" || o.Bytes != 2 {
				t.Errorf("a file: %+v", o)
			}
		case ".outside-copy-123":
			if o.In != "" || o.Name != ".outside-copy-123" {
				t.Errorf("a file at the top of the data folder: %+v", o)
			}
		}
	}
}

// Delete removes one listed file (and the old folders it leaves empty); anything that isn't a listed old file is
// refused, and one already gone is done, never an error.
func TestAnOldFileIsDeletedAndNothingElseCanBe(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	putOld(t, f.dir, "icons/sub/router.png", "1")
	putOld(t, f.dir, "notes.txt", "mine")
	if err := f.s.DeleteOldFile(ctx, "icons/sub/router.png"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(f.dir, "icons")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the old folder it left empty is still there: %v", err)
	}
	if list, err := f.s.OldFiles(ctx); err != nil || len(list) != 0 {
		t.Fatalf("after Delete: %+v, %v", list, err)
	}
	// Review 3.6e F7: one already gone is done, never an error (the page just drops its row).
	if err := f.s.DeleteOldFile(ctx, "icons/sub/router.png"); err != nil {
		t.Fatalf("deleting it again = %v, want done", err)
	}
	f.s.SetHooks(BackupHooks{Remove: func(string) error { return &os.PathError{Op: "remove", Path: "x", Err: syscall.ENOENT} }})
	putOld(t, f.dir, "backgrounds.json", "{}")
	if err := f.s.DeleteOldFile(ctx, "backgrounds.json"); err != nil {
		t.Fatalf("gone between the look and the delete = %v, want done", err)
	}
	f.s.SetHooks(BackupHooks{})
	b := f.make(t, backupByYou)
	for _, rel := range []string{"notes.txt", "hops.db", "../outside.txt", "/etc/passwd", "icons/../hops.db", "pictures/" + f.sha + ".png",
		"backups/" + b.FileName, "backups", "", "."} {
		if err := f.s.DeleteOldFile(ctx, rel); !errors.Is(err, ErrNoLeftover) {
			t.Errorf("DeleteOldFile(%q) = %v", rel, err)
		}
	}
	for _, keep := range []string{"notes.txt", "hops.db", "backups/" + b.FileName, "pictures/" + f.sha + ".png"} {
		if _, err := os.Lstat(filepath.Join(f.dir, filepath.FromSlash(keep))); err != nil {
			t.Errorf("%s: %v", keep, err)
		}
	}
	// A folder that isn't empty is never deleted whole: its files are listed one by one.
	putOld(t, f.dir, "attic/icons/a", "a")
	if err := f.s.DeleteOldFile(ctx, "attic/icons"); !errors.Is(err, ErrOldFolderNotEmpty) { // review 3.6e fixes G6
		t.Fatalf("a folder with files in it = %v", err)
	}
}

// A file HOPS can't delete is said in plain words, with what to do, and stays listed.
func TestAnOldFileThatCantBeDeletedIsSaid(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	putOld(t, f.dir, "backgrounds.json", "{}")
	f.s.SetHooks(BackupHooks{Remove: func(string) error { return &os.PathError{Op: "remove", Path: "x", Err: syscall.EACCES} }})
	err := f.s.DeleteOldFile(ctx, "backgrounds.json")
	if err == nil || errors.Is(err, ErrNoLeftover) {
		t.Fatalf("= %v", err)
	}
	if w := plainOf(err); !strings.Contains(w, "couldn't delete the file: HOPS wasn't allowed to delete it, so the file is still there. "+plainerr.DataFolderCheckSentence) {
		t.Fatalf("words: %q", w)
	}
	if LeftoverWhy(err) != "HOPS isn't allowed to change its data folder" {
		t.Fatalf("why: %q", LeftoverWhy(err))
	}
	if list, _ := f.s.OldFiles(ctx); len(list) != 1 {
		t.Fatalf("no longer listed: %+v", list)
	}
}

// A folder HOPS can't look in is "couldn't check", never an empty list.
func TestOldFilesThatCantBeReadAreNeverNone(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Log("running as root: permissions can't be tested")
		return
	}
	f := newBackupFixture(t)
	putOld(t, f.dir, "icons/a/router.png", "1")
	locked := filepath.Join(f.dir, "icons", "a")
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	list, err := f.s.OldFiles(context.Background())
	if err == nil {
		t.Fatalf("no error: %+v", list)
	}
	if w := plainOf(err); w != "HOPS couldn't look in its data folder for the old files it no longer uses. Check that HOPS can "+
		"use its data folder (About HOPS, ⓘ in the top bar, shows where), then click Retry" {
		t.Fatalf("words: %q", w)
	}
}

// While the old code still reads the old data folder's files (a dev build's batch-3 switch, until phase 3.12), they
// are never offered for Delete; HOPS's temporary copies still are.
func TestOldFilesTheOldCodeStillReadsAreNotListed(t *testing.T) {
	f := newBackupFixture(t)
	putOld(t, f.dir, "icons/router.png", "1")
	putOld(t, f.dir, ".outside-copy-9", "t")
	oldFilesInUseForTest = func() bool { return true }
	t.Cleanup(func() { oldFilesInUseForTest = nil })
	list, err := f.s.OldFiles(context.Background())
	if err != nil || !slices.Equal(oldPaths(list), []string{".outside-copy-9"}) {
		t.Fatalf("%+v %v", list, err)
	}
	if err := f.s.DeleteOldFile(context.Background(), "icons/router.png"); !errors.Is(err, ErrNoLeftover) {
		t.Fatalf("Delete of a file the old code reads = %v", err)
	}
}

// Review 3.6e F3: an old picture file the upgrade kept because HOPS's own copy is missing or damaged, or because the
// file changed or couldn't be read, may be the only copy of a picture the admin uploaded. The list says so on that
// row (checking the bytes itself); a file whose picture HOPS holds a sound copy of, and a file that isn't a picture, are
// only disk space (review 3.6e fixes G1: what the report says of them is TestOnlyAPictureTheUpgradeKeptIsMarked…).
func TestAnOldPictureThatMayBeTheOnlyCopyIsSaid(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	putOld(t, f.dir, "icons/router.png", string(pngBytes("router"))) // HOPS's own copy is sound
	putOld(t, f.dir, "icons/mine.png", string(pngBytes("mine")))     // HOPS keeps no such picture
	putOld(t, f.dir, "backgrounds/sea.jpg", "sea")                   // not a picture (review 3.6e fixes G1): only disk space
	putOld(t, f.dir, "backgrounds/lake.jpg", string(jpegBytes("lake")))
	putOld(t, f.dir, "attic/icons/x", string(pngBytes("x")))
	putOld(t, f.dir, "attic/index.json", "{}")
	putOld(t, f.dir, "backgrounds.json", "{}")
	putOld(t, f.dir, "backups/.images/b1/icons/y.png", string(pngBytes("router")))
	byPath := func() map[string]OldFile {
		list, err := f.s.OldFiles(ctx)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]OldFile{}
		for _, o := range list {
			m[o.Path] = o
		}
		return m
	}
	m := byPath()
	for path, want := range map[string][2]string{
		"icons/router.png":               {"", ""},
		"icons/mine.png":                 {"icon", OwnCopyNone},
		"backgrounds/sea.jpg":            {"", ""},
		"backgrounds/lake.jpg":           {"background", OwnCopyNone},
		"attic/icons/x":                  {"picture", OwnCopyNone},
		"attic/index.json":               {"", ""},
		"backgrounds.json":               {"", ""},
		"backups/.images/b1/icons/y.png": {"", ""},
	} {
		if got := [2]string{m[path].Picture, m[path].OwnCopy}; got != want {
			t.Errorf("%s: picture, ownCopy = %q, want %q", path, got, want)
		}
	}
	// HOPS's own copy damaged: the old file is now the only sound copy.
	if err := os.WriteFile(filepath.Join(f.dir, "pictures", f.sha+".png"), []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := byPath()["icons/router.png"].OwnCopy; got != OwnCopyNone {
		t.Errorf("with HOPS's own copy damaged: ownCopy = %q, want %q", got, OwnCopyNone)
	}
	// HOPS's own copy missing.
	if err := os.Remove(filepath.Join(f.dir, "pictures", f.sha+".png")); err != nil {
		t.Fatal(err)
	}
	if got := byPath()["icons/router.png"].OwnCopy; got != OwnCopyNone {
		t.Errorf("with HOPS's own copy missing: ownCopy = %q, want %q", got, OwnCopyNone)
	}
	// An old file HOPS can't read: it can't tell, so it may be the only copy.
	if os.Geteuid() != 0 {
		locked := filepath.Join(f.dir, "icons", "mine.png")
		if err := os.Chmod(locked, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(locked, 0o600) })
		// Written since the last look (a new modification time), so it is read again (review 3.6e fixes G3).
		later := time.Now().Add(time.Minute)
		if err := os.Chtimes(locked, later, later); err != nil {
			t.Fatal(err)
		}
		if got := byPath()["icons/mine.png"].OwnCopy; got != OwnCopyUnread {
			t.Errorf("unreadable: ownCopy = %q, want %q", got, OwnCopyUnread)
		}
	}
}

// Review 3.6e F11: the backups folder (or another old folder) may be a link to another disk. Its old files are listed,
// and Delete works through the link, never a row whose Delete fails blaming the disk; Delete still reaches nothing
// outside the folder the link names: a leaf link is removed as a link, its target untouched, and the linked folder
// itself (the link) stays.
func TestOldFilesInAFolderThatIsALinkCanBeDeleted(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	disk := t.TempDir() // another disk
	putOld(t, disk, "backups/.notices.json", "{}")
	putOld(t, disk, "backups/hops-backup-2024.db.images.json", "{}")
	putOld(t, disk, "icons/a.png", "a")
	putOld(t, disk, "icons/sub/b.png", "b")
	putOld(t, disk, "elsewhere.txt", "not HOPS's")
	for _, d := range []string{"backups", "icons"} {
		if err := os.Symlink(filepath.Join(disk, d), filepath.Join(f.dir, d)); err != nil {
			t.Fatal(err)
		}
	}
	putOld(t, f.dir, "attic/keep.txt", "k")
	if err := os.Symlink(filepath.Join(disk, "elsewhere.txt"), filepath.Join(f.dir, "attic", "link")); err != nil {
		t.Fatal(err)
	}
	list, err := f.s.OldFiles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"attic/keep.txt", "attic/link", "backups/.notices.json", "backups/hops-backup-2024.db.images.json",
		"icons/a.png", "icons/sub/b.png"}
	if got := oldPaths(list); !slices.Equal(got, want) {
		t.Fatalf("listed:\n got %q\nwant %q", got, want)
	}
	for _, rel := range want {
		if err := f.s.DeleteOldFile(ctx, rel); err != nil {
			t.Errorf("Delete %s: %v (%s)", rel, err, plainOf(err))
		}
	}
	if list, err := f.s.OldFiles(ctx); err != nil || len(list) != 0 {
		t.Fatalf("after Delete: %q %v", oldPaths(list), err)
	}
	for _, gone := range []string{"backups/.notices.json", "backups/hops-backup-2024.db.images.json", "icons/a.png", "icons/sub"} {
		if _, err := os.Lstat(filepath.Join(disk, filepath.FromSlash(gone))); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s on the other disk: %v", gone, err)
		}
	}
	// The links to the other disk stay (HOPS's backups folder, and the old folder's own link), and so do the folders
	// they name and the leaf link's target.
	for _, stays := range []string{filepath.Join(f.dir, "backups"), filepath.Join(f.dir, "icons"), filepath.Join(disk, "backups"),
		filepath.Join(disk, "icons"), filepath.Join(disk, "elsewhere.txt")} {
		if _, err := os.Lstat(stays); err != nil {
			t.Errorf("%s: %v", stays, err)
		}
	}
}
