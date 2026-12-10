package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

// G1: "may be the only copy" goes only on a file whose bytes are a picture HOPS takes (the upgrade's own test,
// pictureKind), that HOPS has no sound copy of, and that no line of the upgrade's report called "not kept": a file
// that isn't a picture, a picture nothing used and an older version no backup needed are only disk space, as their
// lines say. The list and the report agree, line for line.
func TestOnlyAPictureTheUpgradeKeptIsMarkedMaybeTheOnlyCopy(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	unusedPic, oldVersion, onlyCopy := pngBytes("unused"), pngBytes("older version"), pngBytes("only copy")
	files := map[string][]byte{
		"icons/Thumbs.db":                        []byte("\xd0\xcf\x11\xe0 not a picture"),
		"icons/.DS_Store":                        []byte("\x00\x00\x00\x01Bud1"),
		"backgrounds/notes.txt":                  []byte("a stray note"),
		"icons/unused.png":                       unusedPic,
		"backgrounds/unused.jpg":                 jpegBytes("unused background"),
		"attic/icons/" + fingerprint(oldVersion): oldVersion,
		"icons/mine.png":                         onlyCopy,
		"icons/empty.png":                        {},
	}
	for rel, b := range files {
		putOld(t, f.dir, rel, string(b))
	}
	// The report, as the upgrade wrote it: the files it chose not to keep that it couldn't delete, and the one it kept
	// because HOPS's own copy is missing.
	lines := []Change{
		{Kind: ChangeFileNotKept, Field: oldIconsDir, Old: "Thumbs.db", Reason: reasonNotAPicture},
		{Kind: ChangeOldFileNotRemoved, Old: "icons/Thumbs.db", Cause: "permission denied"},
		{Kind: ChangeFileNotKept, Field: oldIconsDir, Old: "unused.png", Reason: reasonNothingUsed},
		{Kind: ChangeOldFileNotRemoved, Old: "icons/unused.png", Cause: "permission denied"},
		{Kind: ChangeFileNotKept, Field: oldBackgroundsDir, Old: "unused.jpg", Reason: reasonNothingUsed},
		{Kind: ChangeOldVersionsDropped, Count: 1},
		{Kind: ChangeOldFileNotRemoved, Old: "attic/icons/" + fingerprint(oldVersion), Cause: "permission denied"},
		{Kind: ChangeCopyUnchecked, Old: "icons/mine.png", New: "pictures/" + fingerprint(onlyCopy), Reason: reasonCopyMissing},
	}
	if _, err := raiseListing(ctx, f.db, upgradeNoticeKind, "3.2.0", f.now, lines); err != nil {
		t.Fatal(err)
	}
	marks := func() map[string]string {
		list, err := f.s.OldFiles(ctx)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]string{}
		for _, o := range list {
			m[o.Path] = o.Picture + "/" + o.OwnCopy
		}
		return m
	}
	m := marks()
	want := map[string]string{
		"icons/Thumbs.db": "/", "icons/.DS_Store": "/", "backgrounds/notes.txt": "/", "icons/empty.png": "/",
		"icons/unused.png": "/", "backgrounds/unused.jpg": "/", "attic/icons/" + fingerprint(oldVersion): "/",
		"icons/mine.png": "icon/" + OwnCopyNone,
	}
	for rel, w := range want {
		if m[rel] != w {
			t.Errorf("%s: picture/ownCopy = %q, want %q", rel, m[rel], w)
		}
	}
	// Line for line: a row marked "may be the only copy" is one whose line says how to get it back; every plain row's
	// line (where it has one) says HOPS never uses it, or that it wasn't kept and there is nothing to do.
	for _, c := range lines {
		rel := textOf(c.Old)
		if c.Kind == ChangeFileNotKept {
			rel = c.Field + "/" + rel
		}
		if c.Kind == ChangeOldVersionsDropped {
			continue
		}
		words := WordsFor(c)
		marked := m[rel] != "/"
		if says := strings.Contains(words, "To get it back"); marked != says {
			t.Errorf("%s: marked %v, but its line says: %q", rel, marked, words)
		}
	}
	// With no report to go by (dismissed), a picture HOPS has no copy of is marked, never the other way round; a file
	// that isn't a picture still isn't.
	if _, err := f.db.ExecContext(ctx, `DELETE FROM notices WHERE kind = ?`, upgradeNoticeKind); err != nil {
		t.Fatal(err)
	}
	m = marks()
	for rel, w := range map[string]string{"icons/unused.png": "icon/" + OwnCopyNone, "icons/Thumbs.db": "/",
		"backgrounds/unused.jpg": "background/" + OwnCopyNone, "icons/mine.png": "icon/" + OwnCopyNone} {
		if m[rel] != w {
			t.Errorf("with the report dismissed, %s: %q, want %q", rel, m[rel], w)
		}
	}
}

// G3: each old file's verdict is remembered by its path, size and modification time, so opening the page again (or a
// window coming back into focus, or the list read again after each Delete) doesn't read every old picture again. A file
// that changes is read again.
func TestAnOldFilesVerdictIsRememberedUntilTheFileChanges(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	pic := pngBytes("mine, and the only copy")
	putOld(t, f.dir, "icons/mine.png", string(pic))
	p := filepath.Join(f.dir, "icons", "mine.png")
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	marked := func() string {
		list, err := f.s.OldFiles(ctx)
		if err != nil || len(list) != 1 {
			t.Fatalf("%+v %v", list, err)
		}
		return list[0].OwnCopy
	}
	if got := marked(); got != OwnCopyNone {
		t.Fatalf("first look: %q", got)
	}
	// The same size and modification time, other bytes (not a picture): the remembered verdict stands, so the file
	// wasn't read again.
	other := []byte(strings.Repeat("x", len(pic)))
	if err := os.WriteFile(p, other, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if got := marked(); got != OwnCopyNone {
		t.Fatalf("read again although nothing about it changed: %q", got)
	}
	// Its modification time changes: it is read again.
	later := info.ModTime().Add(2 * time.Second)
	if err := os.Chtimes(p, later, later); err != nil {
		t.Fatal(err)
	}
	if got := marked(); got != "" {
		t.Fatalf("a changed file wasn't read again: %q", got)
	}
}
