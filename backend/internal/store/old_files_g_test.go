package store

import (
	"context"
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
