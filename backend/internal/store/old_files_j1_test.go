package store

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// Owner, 2026-12-10 (review 3.6e-h J1, "a"): every released HOPS saved an uploaded icon or background under 32 random hex
// characters, its name ("Router") only in the database. So an old icon or background that may be the only copy carries
// its picture's name, from HOPS's own list (the icon or background the upgrade brought it in as, found by the file's
// fingerprint), and its download is named after it; where HOPS has none, the file keeps its code name and the page says
// to rename it after uploading it.
func TestAnOldPictureCarriesItsPicturesNameWhereHOPSKnowsIt(t *testing.T) {
	f := newBackupFixture(t) // the icon "Router", f.sha
	ctx := context.Background()
	add := func(bg bool, name string, b []byte) string {
		t.Helper()
		var err error
		if bg {
			_, err = f.p.AddBackground(ctx, f.db, NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: name})
		} else {
			_, err = f.p.AddIcon(ctx, f.db, NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: name})
		}
		if err != nil {
			t.Fatal(err)
		}
		return fingerprint(b)
	}
	// The upgrade kept each old file where it was because HOPS's own copy is missing: what a released HOPS left, named
	// by a code.
	lost := func(sha, ext string) {
		t.Helper()
		if err := os.Remove(filepath.Join(f.dir, "pictures", sha+"."+ext)); err != nil {
			t.Fatal(err)
		}
	}
	const code = "3fa9c0e1d2b34f5a6b7c8d9e0f1a2b3c"
	putOld(t, f.dir, "icons/"+code+".png", string(pngBytes("router")))
	lost(f.sha, "png")
	lake := jpegBytes("lake")
	lost(add(true, "Rack 2: Router/Switch*", lake), "jpg")
	putOld(t, f.dir, "backgrounds/"+code+".jpg", string(lake))
	// Two of your icons named the same: each row names its own, and both download as "Twin.png" (the browser numbers
	// the second, "Twin (1).png", as it does any file of the same name).
	for i, b := range [][]byte{pngBytes("twin a"), pngBytes("twin b")} {
		lost(add(false, "Twin", b), "png")
		putOld(t, f.dir, "icons/twin"+string(rune('a'+i))+".png", string(b))
	}
	// A name with nothing a file name can hold: as if HOPS didn't know it.
	stars := pngBytes("stars")
	lost(add(false, "***", stars), "png")
	putOld(t, f.dir, "icons/stars.png", string(stars))
	putOld(t, f.dir, "icons/mine.png", string(pngBytes("mine"))) // HOPS keeps no such picture: no name
	sound := pngBytes("sound")
	add(false, "Sound", sound)
	putOld(t, f.dir, "icons/sound.png", string(sound)) // HOPS's own copy is sound: not marked, no name

	list, err := f.s.OldFiles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][2]string{}
	for _, o := range list {
		got[o.Path] = [2]string{o.OwnCopy, o.PictureName}
	}
	for path, want := range map[string][2]string{
		"icons/" + code + ".png":       {OwnCopyNone, "Router"},
		"backgrounds/" + code + ".jpg": {OwnCopyNone, "Rack 2: Router/Switch*"},
		"icons/twina.png":              {OwnCopyNone, "Twin"},
		"icons/twinb.png":              {OwnCopyNone, "Twin"},
		"icons/stars.png":              {OwnCopyNone, ""},
		"icons/mine.png":               {OwnCopyNone, ""},
		"icons/sound.png":              {"", ""},
	} {
		if got[path] != want {
			t.Errorf("%s: ownCopy, pictureName = %q, want %q", path, got[path], want)
		}
	}

	// Its Download says the same name, found again from the file's own bytes.
	for path, want := range map[string]string{
		"icons/" + code + ".png":       "Router",
		"backgrounds/" + code + ".jpg": "Rack 2: Router/Switch*",
		"icons/twinb.png":              "Twin",
		"icons/stars.png":              "",
		"icons/mine.png":               "",
	} {
		file, _, _, name, err := f.s.OpenOldPicture(ctx, path)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		body, _ := io.ReadAll(file) // served whole, from its first byte, after the name was looked for
		_ = file.Close()
		on, _ := os.ReadFile(filepath.Join(f.dir, filepath.FromSlash(path)))
		if name != want || string(body) != string(on) {
			t.Errorf("%s: name %q (want %q), %d bytes of %d", path, name, want, len(body), len(on))
		}
	}
}

// Where HOPS doesn't know an old icon's or background's name, its Delete question says to rename it after uploading it,
// in words written once (the browser's RENAME_OLD_PICTURE).
func TestTheWordsForRenamingAnOldPictureAreWrittenOnce(t *testing.T) {
	want := map[string]string{
		"icon": "HOPS doesn't know this icon's name, so Upload icons names it after this file: rename it with its Edit… " +
			"on Settings › Icons",
		"background": "HOPS doesn't know this background's name, so Upload backgrounds names it after this file: rename " +
			"it with its Edit… on Settings › Backgrounds",
	}
	for k, w := range want {
		if RenameOldPicture[k] != w {
			t.Errorf("%s:\n got %q\nwant %q", k, RenameOldPicture[k], w)
		}
	}
	if len(RenameOldPicture) != len(want) {
		t.Errorf("kinds: %v", RenameOldPicture)
	}
}
