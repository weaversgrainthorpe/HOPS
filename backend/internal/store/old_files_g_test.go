package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Review 3.6e fixes (G1–G9): the old files' list and its sister messages on Settings › Backups.

// G8: the leftover pictures' can't-load message says HOPS's one data-folder sentence (tenet 12), as the old files'
// does, never "may read its data folder".
func TestLeftoverPicturesThatCantBeLookedForSayTheOneDataFolderSentence(t *testing.T) {
	f := newBackupFixture(t)
	pics := filepath.Join(f.dir, "pictures")
	if err := os.RemoveAll(pics); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pics, []byte("not a folder"), 0o600); err != nil { // can't be looked in, even as root
		t.Fatal(err)
	}
	list, err := f.s.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := "couldn't look in the pictures folder for files nothing uses. Check that HOPS can use its data folder " +
		"(About HOPS, the ⓘ in the top bar, or in its ☰ menu, shows where it is), then click Retry"
	if list.PictureFilesError != want {
		t.Fatalf("words:\n got %q\nwant %q", list.PictureFilesError, want)
	}
}

// G6: an empty old folder that now has something in it is refused with its own true words: never "already gone, or
// HOPS uses it now".
func TestAnEmptyOldFolderThatNowHasFilesIsLeftAndSaidSo(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	if err := os.MkdirAll(filepath.Join(f.dir, "attic", "backgrounds"), 0o755); err != nil {
		t.Fatal(err)
	}
	list, err := f.s.OldFiles(ctx)
	if err != nil || len(list) != 1 || !list[0].Folder {
		t.Fatalf("the empty folder: %+v %v", list, err)
	}
	putOld(t, f.dir, "attic/backgrounds/new.png", "n") // the admin put a file in it after the list was read
	err = f.s.DeleteOldFile(ctx, "attic/backgrounds")
	if !errors.Is(err, ErrOldFolderNotEmpty) || errors.Is(err, ErrNoLeftover) {
		t.Fatalf("= %v, want ErrOldFolderNotEmpty", err)
	}
	if _, err := os.Lstat(filepath.Join(f.dir, "attic", "backgrounds", "new.png")); err != nil {
		t.Fatalf("its file: %v", err)
	}
}
