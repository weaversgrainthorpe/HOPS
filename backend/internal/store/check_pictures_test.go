package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Clean reports whether the check found nothing.
func (c *PictureCheck) Clean() bool {
	return len(c.Missing) == 0 && len(c.WrongContent) == 0 && len(c.NoRow) == 0 && len(c.Temps) == 0 && len(c.UnknownKeys) == 0
}

// A picture file gone from disk is found, with where it is used (ruling "missing picture files").
func TestCheckFindsAMissingFile(t *testing.T) {
	db, p, icon, _ := usedSetup(t)
	ctx := context.Background()
	c, err := p.Check(ctx, db, false)
	if err != nil || !c.Clean() || c.CheckedRows != 2 || c.CheckedFiles != 2 {
		t.Fatalf("a sound folder: %+v, %v", c, err)
	}
	b := pngBytes("used icon")
	if err := os.Remove(filepath.Join(p.Dir(), fingerprint(b)+".png")); err != nil {
		t.Fatal(err)
	}
	c, err = p.Check(ctx, db, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Missing) != 1 || len(c.Missing[0].Entries) != 1 || c.Missing[0].Entries[0].ID != icon.ID ||
		len(c.Missing[0].Entries[0].Uses) != 4 {
		t.Fatalf("missing: %+v", c.Missing)
	}
	words := c.Missing[0].Plain(true)
	plainWords(t, words)
	for _, want := range []string{`the icon "Plex"`, "has gone from HOPS's data folder", `the tile "A" in the "One" tab`,
		// Review 3.6c list r7, R7-2: the place, and the button word that page shows.
		"Delete it on Settings › Icons (tiles then show HOPS's plain icon, and anything else has no icon), or add the same picture again there with Upload icons"} {
		if !strings.Contains(words, want) {
			t.Errorf("%q doesn't say %q", words, want)
		}
	}
}

// A full check reads every file: one whose bytes changed is found.
func TestFullCheckFindsAChangedFile(t *testing.T) {
	db, p, _, _ := usedSetup(t)
	ctx := context.Background()
	path := filepath.Join(p.Dir(), fingerprint(jpegBytes("used background"))+".jpg")
	if err := os.WriteFile(path, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, err := p.Check(ctx, db, false); err != nil || !c.Clean() {
		t.Fatalf("the quick check reads no file: %+v, %v", c, err)
	}
	c, err := p.Check(ctx, db, true)
	if err != nil || len(c.WrongContent) != 1 || c.WrongContent[0].Entries[0].Name != "Sea" {
		t.Fatalf("full: %+v, %v", c, err)
	}
	plainWords(t, c.WrongContent[0].Plain(false))
}

// A file with no row is found; so is a leftover temporary file; each is told apart from what HOPS didn't make (batch-2
// review C8: the admin's own files, which the upgrade leaves in the folder, are never HOPS's leftovers).
func TestCheckFindsFilesWithNoRow(t *testing.T) {
	db, p, _, _ := usedSetup(t)
	ctx := context.Background()
	for _, name := range []string{strings.Repeat("a", 64) + ".png", ".adding-123", "holiday.jpg", strings.Repeat("b", 64) + ".txt"} {
		if err := os.WriteFile(filepath.Join(p.Dir(), name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(p.Dir(), "old"), 0o700); err != nil {
		t.Fatal(err)
	}
	c, err := p.Check(ctx, db, false)
	if err != nil || len(c.NoRow) != 1 || len(c.Temps) != 1 || c.Temps[0] != ".adding-123" ||
		strings.Join(c.NotOurs, ",") != strings.Repeat("b", 64)+".txt,holiday.jpg,old" {
		t.Fatalf("no row: %+v, %v", c, err)
	}
	if c.Clean() {
		t.Fatal("a leftover picture and a temporary file: not clean")
	}
}

// A built-in key this HOPS doesn't have is found, with where it is used (design §2.4), in the icons,
// the backgrounds and the category lists.
func TestCheckFindsUnknownBuiltIns(t *testing.T) {
	db, p, _, _ := usedSetup(t)
	ctx := context.Background()
	// As data from a newer HOPS, or a release that removed them, would leave them.
	for _, q := range []string{
		`UPDATE icons SET builtin_key = 'mdi:removed-in-a-later-release' WHERE builtin_key = 'mdi:plex'`,
		`UPDATE backgrounds SET builtin_key = 'preset:removed.jpg' WHERE builtin_key = 'preset:data-center.jpg'`,
		`UPDATE icon_categories SET builtin_key = 'gone' WHERE builtin_key = 'uploads'`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	c, err := p.Check(ctx, db, false)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]UnknownBuiltIn{}
	for _, u := range c.UnknownKeys {
		got[u.Key] = u
		plainWords(t, u.Plain())
	}
	if len(got) != 3 || len(got["mdi:removed-in-a-later-release"].Uses) == 0 || len(got["preset:removed.jpg"].Uses) != 1 ||
		len(got["gone"].Uses) != 1 {
		t.Fatalf("unknown keys: %+v", c.UnknownKeys)
	}
	if !strings.Contains(got["gone"].Plain(), "1 icon") {
		t.Errorf("%q doesn't say what is in it", got["gone"].Plain())
	}
}

// "Couldn't check" is never "all clear": a pictures folder that can't be read is an error.
func TestCheckCouldntCheck(t *testing.T) {
	db := created(t)
	file := filepath.Join(t.TempDir(), "not-a-folder")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := NewPictures(file).Check(context.Background(), db, false)
	var f *Failure
	if !errors.As(err, &f) || c != nil {
		t.Fatalf("got %+v, %v; want a failure", c, err)
	}
	plainWords(t, f.Plain())
}

// Review 3.6c list r9, R9-9 (tenet 12): what a missing picture leaves is said in HOPS's one wording everywhere: an
// icon's "its plain icon", a background's "what's behind it".
func TestAMissingPictureSaysWhatShowsInTheOneWording(t *testing.T) {
	icon := PictureProblem{File: "a.png", Entries: []PictureEntryUses{{Table: "icons", Name: "Plex"}}}.Plain(true)
	bg := PictureProblem{File: "b.jpg", Entries: []PictureEntryUses{{Table: "backgrounds", Name: "Sky"}}}.Plain(true)
	if !strings.Contains(icon, "Delete it on Settings › Icons (tiles then show HOPS's plain icon, and anything else has no icon), or add") {
		t.Errorf("icon: %q", icon)
	}
	if !strings.Contains(bg, "Delete it on Settings › Backgrounds (HOPS then shows what's behind it), or add") {
		t.Errorf("background: %q", bg)
	}
	ui := UnknownBuiltIn{Table: "icons", Key: "mdi:gone"}.Plain()
	ub := UnknownBuiltIn{Table: "backgrounds", Key: "preset:gone.jpg"}.Plain()
	if !strings.Contains(ui, "HOPS shows its plain icon instead") || !strings.Contains(ub, "HOPS shows what's behind it instead") {
		t.Errorf("built-ins: %q / %q", ui, ub)
	}
	for _, w := range []string{icon, bg, ui, ub} {
		if strings.Contains(w, "generic icon") || strings.Contains(w, "what's behind)") || strings.Contains(w, "what's behind instead") {
			t.Errorf("not the one wording: %q", w)
		}
	}
}
