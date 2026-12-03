package store

import (
	"context"
	"strings"
	"testing"
)

// M1 (R3.4 review): one name rule for every entry and category name: valid text, at most MaxNameLen characters,
// no control characters, the invisible formatting characters removed. Refused in plain words at the door, at
// Edit… and at Add/Edit category; a name HOPS makes from outside text (a page's title, a file's name) is tidied
// to meet it (TidyName).
func TestOneNameRule(t *testing.T) {
	ctx := context.Background()
	bad := []struct{ name, says string }{
		{"two\nlines", "line break"},
		{"tab\there", "line break"},
		{strings.Repeat("n", MaxNameLen+1), "too long"},
		{"bad \xff text", "isn't valid text"},
		{" ​‮ ", "needs a name"},
	}
	t.Run("the door", func(t *testing.T) {
		db := created(t)
		p := newPictures(t)
		for i, c := range bad {
			_, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("n" + c.name + string(rune('a'+i))), Name: c.name})
			refusedWith(t, err, c.says)
		}
		if n := count(t, db, `SELECT count(*) FROM icons WHERE picture_sha256 IS NOT NULL`); n != 0 {
			t.Fatalf("%d entries stored from refused names", n)
		}
		a, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("rlo"), Name: "‮nimda "})
		if err != nil {
			t.Fatal(err)
		}
		if a.Name != "nimda" {
			t.Fatalf("stored name %q; want the invisible characters removed", a.Name)
		}
		long := strings.Repeat("é", MaxNameLen)
		if _, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("long"), Name: long}); err != nil {
			t.Fatalf("a name of exactly %d characters: %v", MaxNameLen, err)
		}
	})
	t.Run("Edit…", func(t *testing.T) {
		db, _, icon, _ := usedSetup(t)
		mine, _ := yourCategoryRef(t, db, "Mine")
		for _, c := range bad {
			refusedWith(t, EditEntry(ctx, db, "icons", icon.Ref, EntryEdit{Name: c.name, Category: mine}, 5), c.says)
			if c.name != " ​‮ " { // a built-in's blank name gives it back HOPS's own
				refusedWith(t, EditEntry(ctx, db, "icons", "mdi:account", EntryEdit{Name: c.name, Category: mine}, 5), c.says)
			}
		}
		if err := EditEntry(ctx, db, "icons", icon.Ref, EntryEdit{Name: "​Plex", Category: mine}, 5); err != nil {
			t.Fatal(err)
		}
		if n := count(t, db, `SELECT count(*) FROM icons WHERE name = 'Plex'`); n != 1 {
			t.Fatal("the invisible character stayed in the edited name")
		}
	})
	t.Run("categories", func(t *testing.T) {
		for _, list := range CategoryLists {
			db := created(t)
			a, err := AddCategory(ctx, db, list, "Lab", "")
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range bad {
				refusedWith(t, func() error { _, err := AddCategory(ctx, db, list, c.name, ""); return err }(), c.says)
				refusedWith(t, RenameCategory(ctx, db, list, a.Ref, c.name), c.says)
			}
			if err := RenameCategory(ctx, db, list, a.Ref, "⁦Lab two⁩"); err != nil {
				t.Fatal(err)
			}
			if n := count(t, db, `SELECT count(*) FROM `+list+` WHERE name = 'Lab two'`); n != 1 {
				t.Fatalf("%s: the invisible characters stayed in the category's name", list)
			}
		}
	})
}

func TestTidyName(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"  Plex\n  Media\tServer ‮", "Plex Media Server"},
		{"​", "Found icon"},
		{"bad\xfftext", "bad�text"},
		{strings.Repeat("x", MaxNameLen+20), strings.Repeat("x", MaxNameLen)},
	} {
		got := TidyName(c.in, "Found icon")
		if got != c.want {
			t.Errorf("TidyName(%q) = %q; want %q", c.in, got, c.want)
		}
		if _, err := CleanName(got); err != nil {
			t.Errorf("TidyName(%q) = %q doesn't meet the rule: %v", c.in, got, err)
		}
	}
}
