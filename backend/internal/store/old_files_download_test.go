package store

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// Review 3.6e fixes G7 and G9: a file in HOPS's data folder can't be chosen from the admin's own computer, so an old
// picture that may be the only copy is downloaded first (the down-arrow button (Download) on its row), then added on
// Settings › Icons or › Backgrounds. The words are written once (KeepOldPicture, the browser's KEEP_OLD_PICTURE) and the
// report's lines say the same.

func TestTheWordsForKeepingAnOldPictureAreWrittenOnce(t *testing.T) {
	want := map[string]string{
		"icon": "first download it (the down-arrow button (Download) on its row), then on Settings › Icons click Upload " +
			"icons and choose the downloaded file",
		"background": "first download it (the down-arrow button (Download) on its row), then on Settings › Backgrounds " +
			"click Upload backgrounds and choose the downloaded file",
	} // a picture only an older backup used has none: review 3.6e-g H4
	for k, w := range want {
		if KeepOldPicture[k] != w {
			t.Errorf("%s:\n got %q\nwant %q", k, KeepOldPicture[k], w)
		}
	}
	if len(KeepOldPicture) != len(want) {
		t.Errorf("kinds: %v", KeepOldPicture)
	}
	for _, c := range []struct {
		c    Change
		want string
	}{
		{Change{Kind: ChangeCopyUnchecked, Old: "icons/a.png", Reason: reasonCopyMissing}, "HOPS's data folder: HOPS's own " +
			"copy of a file in HOPS's old icons folder is missing, so HOPS kept the old file where it was. Anything using " +
			"that icon shows its plain icon. To get it back: on Settings › Backups, under \"Old files HOPS no longer uses\", " +
			KeepOldPicture["icon"]},
		{Change{Kind: ChangeCopyUnchecked, Old: "backgrounds/b.jpg", Reason: reasonCopyDamaged}, "HOPS's data folder: " +
			"HOPS's own copy of a file in HOPS's old backgrounds folder is damaged, so HOPS kept the old file where it was. " +
			"Anything using that background shows what's behind it. To get it back: on Settings › Backups, under \"Old " +
			"files HOPS no longer uses\", " + KeepOldPicture["background"]},
		{Change{Kind: ChangeCopyUnchecked, Old: "icons/c.png", Reason: reasonAppearedSince}, "HOPS's data folder: a file " +
			"in HOPS's old icons folder appeared after HOPS read the folder for the upgrade, so HOPS left it where it was " +
			"and doesn't use it. To use it, if it is a picture: on Settings › Backups, under \"Old files HOPS no longer " +
			"uses\", " + KeepOldPicture["icon"] + ". " + RenameOldPicture["icon"] + ". If you don't want it back, to delete it: Settings › Backups lists it under \"Old files " +
			"HOPS no longer uses\", with the bin button (Delete)"},
	} {
		if got := WordsFor(c.c); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.c.Old, got, c.want)
		}
	}
}

// Download gives only a listed old picture file, read through the same os.Root as Delete: nothing outside the data
// folder, nothing that isn't an old picture file, no link, no folder.
func TestOnlyAListedOldPictureCanBeDownloaded(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	pic := pngBytes("mine")
	putOld(t, f.dir, "icons/mine.png", string(pic))
	putOld(t, f.dir, "icons/sub/x.png", "x")
	putOld(t, f.dir, "backgrounds.json", "{}")
	putOld(t, f.dir, "notes.txt", "the admin's own")
	// Review 3.6e-h J2: a picture only an older backup used is never downloaded, real picture or not (owner, 2026-12-10, H4).
	putOld(t, f.dir, "attic/icons/old.png", string(pngBytes("an older backup's")))
	putOld(t, f.dir, "backups/.images/b1/icons/old.png", string(pngBytes("an added backup's")))
	outside := filepath.Join(t.TempDir(), "secret.png")
	if err := os.WriteFile(outside, pngBytes("not HOPS's"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(f.dir, "icons", "link.png")); err != nil {
		t.Fatal(err)
	}
	file, kind, ext, _, err := f.s.OpenOldPicture(ctx, "icons/mine.png")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(file)
	_ = file.Close()
	if string(got) != string(pic) || kind != "icon" || ext != "png" {
		t.Fatalf("got %q %q %q", got, kind, ext)
	}
	for _, rel := range []string{"icons/link.png", "icons/sub", "icons", "backgrounds.json", "notes.txt", "hops.db",
		"../x", "icons/../hops.db", "/etc/passwd", "pictures/" + f.sha + ".png", "icons/sub/x.png", "icons/gone.png", "",
		"attic/icons/old.png", "backups/.images/b1/icons/old.png"} {
		file, _, _, _, err := f.s.OpenOldPicture(ctx, rel)
		if file != nil {
			_ = file.Close()
		}
		if !errors.Is(err, ErrNoLeftover) {
			t.Errorf("OpenOldPicture(%q) = %v, want ErrNoLeftover", rel, err)
		}
	}
	oldFilesInUseForTest = func() bool { return true }
	t.Cleanup(func() { oldFilesInUseForTest = nil })
	if _, _, _, _, err := f.s.OpenOldPicture(ctx, "icons/mine.png"); !errors.Is(err, ErrNoLeftover) {
		t.Errorf("a file the old code still reads = %v", err)
	}
}
