package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
)

func refusedWith(t *testing.T, err error, says string) {
	t.Helper()
	var r *Refused
	if !errors.As(err, &r) {
		t.Fatalf("got %v; want a refusal saying %q", err, says)
	}
	if !strings.Contains(r.Plain(), says) {
		t.Fatalf("%q doesn't say %q", r.Plain(), says)
	}
	plainWords(t, r.Plain())
}

// The three category lists are one piece of code (decision 15): the same rules, list by list.
func TestCategoriesOneWayForThreeLists(t *testing.T) {
	ctx := context.Background()
	for _, list := range CategoryLists {
		t.Run(list, func(t *testing.T) {
			db := created(t)
			builtIn := BuiltInCategories(list)[0]
			a, err := AddCategory(ctx, db, list, "  Lab  ", "mdi:flask")
			if err != nil {
				t.Fatal(err)
			}
			b, err := AddCategory(ctx, db, list, "Other lab", "")
			if err != nil {
				t.Fatal(err)
			}
			if n := count(t, db, `SELECT count(*) FROM `+list+` WHERE name = 'Lab' AND position = 0 AND icon_choice = 'icon'`); n != 1 {
				t.Fatal("the first category of yours isn't first, trimmed, with its icon")
			}
			if n := count(t, db, `SELECT position FROM `+list+` WHERE id = ?`, b.ID); n != 1 {
				t.Fatalf("the second is at %d", n)
			}
			refusedWith(t, func() error { _, err := AddCategory(ctx, db, list, "lab", ""); return err }(), `already a category called "lab"`)
			refusedWith(t, func() error { _, err := AddCategory(ctx, db, list, strings.ToUpper(builtIn.Name), ""); return err }(), "already a category called")
			refusedWith(t, func() error { _, err := AddCategory(ctx, db, list, " ", ""); return err }(), "needs a name")
			refusedWith(t, func() error { _, err := AddCategory(ctx, db, list, "X", "mdi:no-such-icon-here"); return err }(), "isn't one HOPS has")
			refusedWith(t, RenameCategory(ctx, db, list, builtIn.Key, "Mine"), "can't be renamed")
			refusedWith(t, RenameCategory(ctx, db, list, b.Ref, "LAB"), "already a category called")
			refusedWith(t, RenameCategory(ctx, db, list, "yours:999", "Z"), "isn't there any more")
			if err := RenameCategory(ctx, db, list, b.Ref, "Lab two"); err != nil {
				t.Fatal(err)
			}
			if err := RenameCategory(ctx, db, list, a.Ref, "lab"); err != nil { // its own name in another case
				t.Fatal(err)
			}
			// Changing a category's icon lets an unused built-in icon's thin row go.
			if err := SetCategoryIcon(ctx, db, list, a.Ref, "none"); err != nil {
				t.Fatal(err)
			}
			if n := count(t, db, `SELECT count(*) FROM icons WHERE builtin_key = 'mdi:flask'`); n != 0 {
				t.Fatal("the unused thin icon row stayed")
			}
			_, err = DeleteCategory(ctx, db, list, builtIn.Key, "")
			refusedWith(t, err, "can't be renamed, changed or deleted")
			if _, err := DeleteCategory(ctx, db, list, b.Ref, ""); err != nil {
				t.Fatal(err)
			}
			if n := count(t, db, `SELECT count(*) FROM `+list); n != 1 {
				t.Fatalf("%d categories left; want 1", n)
			}
		})
	}
}

// Deleting a category with things in it: refused until the admin says where they go; then they move,
// in the same transaction, and an unused built-in category's thin row goes when its last use does.
func TestDeleteCategoryMovesItsUses(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	mine, err := AddCategory(ctx, db, IconCategories, "Mine", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"one", "two"} {
		if _, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes(s), Name: s, Category: mine.Ref}); err != nil {
			t.Fatal(err)
		}
	}
	before := dump(t, db)
	_, err = DeleteCategory(ctx, db, IconCategories, mine.Ref, "")
	refusedWith(t, err, "it has 2 icons. Choose where they go")
	// How many, so the page can ask where they go (Task 9.30, A30-1); no other refusal says it holds anything.
	if n := err.(*Refused).InCategory; n != 2 {
		t.Fatalf("the refusal says %d are in it; want 2", n)
	}
	_, err = DeleteCategory(ctx, db, IconCategories, mine.Ref, mine.Ref)
	refusedWith(t, err, "not the one you are deleting")
	if n := err.(*Refused).InCategory; n != 0 {
		t.Fatalf("moving to itself says %d are in it", n)
	}
	_, err = DeleteCategory(ctx, db, IconCategories, mine.Ref, "no-such-one")
	refusedWith(t, err, "isn't there any more")
	if dump(t, db) != before {
		t.Fatal("a refused delete changed the database")
	}
	moved, err := DeleteCategory(ctx, db, IconCategories, mine.Ref, "media")
	if err != nil || moved != 2 {
		t.Fatalf("moved %d, %v", moved, err)
	}
	if n := count(t, db, `SELECT count(*) FROM icons i JOIN icon_categories c ON c.id = i.category_id WHERE c.builtin_key = 'media'`); n != 2 {
		t.Fatalf("%d icons moved to Media", n)
	}
	// The last icon in Media goes: so does Media's thin row.
	var ids []int64
	rows, err := db.Query(`SELECT id FROM icons`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		_ = rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if _, err := p.DeleteIcon(ctx, db, id, false); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, db, `SELECT count(*) FROM icon_categories`); n != 0 {
		t.Fatalf("%d category rows left; want none (Media's thin row goes with its last use)", n)
	}
}

// The most categories of your own one list keeps (today's limit).
func TestCategoryLimit(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	for i := 0; i < MaxCategories; i++ {
		if _, err := db.Exec(`INSERT INTO background_categories (name, position) VALUES (?, ?)`, "c"+strings.Repeat("x", i), i); err != nil {
			t.Fatal(err)
		}
	}
	_, err := AddCategory(ctx, db, BackgroundCategories, "One more", "")
	refusedWith(t, err, "the most HOPS keeps")
}

// Review 1, finding 5: a category used by two kinds of thing names each kind's count.
func TestDeletingACategoryCountsEachKindOfUse(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	added, err := AddCategory(ctx, db, DiscoveryCategories, "Lab", "")
	if err != nil {
		t.Fatal(err)
	}
	ref := added.Ref
	d := fullDetector()
	d.Category = ref
	if _, err := SaveDetector(ctx, db, d, 1); err != nil {
		t.Fatal(err)
	}
	run := startNetwork(t, db)
	for _, h := range []string{"192.168.1.10", "192.168.1.11"} {
		if _, err := AddResult(ctx, db, run, NewResult{Host: h, Port: 80, URL: "http://" + h + "/", Detector: "core/plex",
			Confidence: "high", Name: "x", Category: ref}); err != nil {
			t.Fatal(err)
		}
	}
	_, err = DeleteCategory(ctx, db, DiscoveryCategories, ref, "")
	var r *Refused
	if !errors.As(err, &r) || !strings.Contains(r.Plain(), "it has 1 detector and 2 scan results") {
		t.Fatalf("got %v", err)
	}
	plainWords(t, r.Plain())
}

// An icon category whose own icon is an icon in that category: the one place where two tables point at each other
// (icons.category_id and icon_categories.icon_id, both ON DELETE RESTRICT). Both deletes work, each way round, and
// each refusal says what to do (schema batch #4).
func TestIconInItsOwnCategoryDeletesBothWays(t *testing.T) {
	ctx := context.Background()
	setup := func(t *testing.T) (*sql.DB, *Pictures, *CategoryAdded, *Added) {
		t.Helper()
		db, p := created(t), newPictures(t)
		cat, err := AddCategory(ctx, db, IconCategories, "Servers", "")
		if err != nil {
			t.Fatal(err)
		}
		icon, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("rack"), Name: "rack", Category: cat.Ref})
		if err != nil {
			t.Fatal(err)
		}
		if err := SetCategoryIcon(ctx, db, IconCategories, cat.Ref, icon.Ref); err != nil {
			t.Fatal(err)
		}
		if n := count(t, db, `SELECT count(*) FROM icon_categories c JOIN icons i ON i.id = c.icon_id AND i.category_id = c.id`); n != 1 {
			t.Fatalf("%d categories show an icon of their own; want 1", n)
		}
		return db, p, cat, icon
	}
	t.Run("delete the category", func(t *testing.T) {
		db, _, cat, icon := setup(t)
		before := dump(t, db)
		_, err := DeleteCategory(ctx, db, IconCategories, cat.Ref, "")
		refusedWith(t, err, "it has 1 icon. Choose where it goes")
		if dump(t, db) != before {
			t.Fatal("a refused delete changed the database")
		}
		moved, err := DeleteCategory(ctx, db, IconCategories, cat.Ref, "media")
		if err != nil || moved != 1 {
			t.Fatalf("moved %d, %v; want the icon moved and the category deleted", moved, err)
		}
		if n := count(t, db, `SELECT count(*) FROM icon_categories WHERE name = 'Servers'`); n != 0 {
			t.Fatal("the category is still there")
		}
		if n := count(t, db, `SELECT count(*) FROM icons i JOIN icon_categories c ON c.id = i.category_id
			WHERE i.id = ? AND c.builtin_key = 'media'`, icon.ID); n != 1 {
			t.Fatal("the icon isn't in Media")
		}
	})
	t.Run("delete the icon", func(t *testing.T) {
		db, p, cat, icon := setup(t)
		before := dump(t, db)
		_, err := p.DeleteIcon(ctx, db, icon.ID, false)
		refusedWith(t, err, `is used by the icon category "Servers". Choose another for each, or delete it and let HOPS clear those uses`)
		if dump(t, db) != before {
			t.Fatal("a refused delete changed the database")
		}
		if _, err := p.DeleteIcon(ctx, db, icon.ID, true); err != nil {
			t.Fatalf("deleting the icon and clearing its uses: %v", err)
		}
		if n := count(t, db, `SELECT count(*) FROM icons WHERE id = ?`, icon.ID); n != 0 {
			t.Fatal("the icon is still there")
		}
		if n := count(t, db, `SELECT count(*) FROM icon_categories WHERE id = ? AND icon_choice IS NULL AND icon_id IS NULL`,
			cat.ID); n != 1 {
			t.Fatal("the category didn't stay, with its icon cleared")
		}
	})
}

// Discovery's Add names and icons each folder from the Discovery categories (phase 3.7b b9): every built-in by its
// key, and yours by "yours:<id>", each with its icon ("" none chosen, "none" No icon). A read that fails is a
// failure, never fewer categories (which would file rows under Other).
func TestDiscoveryCategoryFoldersNameEveryCategory(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	refs := map[string]string{}
	for name, icon := range map[string]string{"Home lab": "mdi:flask", "Rack": "app:proxmox", "Plain": "", "Bare": "none"} {
		c, err := AddCategory(ctx, db, DiscoveryCategories, name, icon)
		if err != nil {
			t.Fatal(err)
		}
		refs[name] = c.Ref
	}
	got, err := DiscoveryCategoryFolders(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	for ref, want := range map[string]CategoryFolder{"other": {"Other", "mdi:application"}, "ai": {"AI", "mdi:robot"},
		refs["Home lab"]: {"Home lab", "mdi:flask"}, refs["Rack"]: {"Rack", "app:proxmox"}, refs["Plain"]: {"Plain", ""},
		refs["Bare"]: {"Bare", "none"}} {
		if got[ref] != want {
			t.Errorf("%s: %+v, want %+v", ref, got[ref], want)
		}
	}
	if len(got) != len(BuiltInCategories(DiscoveryCategories))+4 {
		t.Errorf("%d categories, want every built-in and 4 of yours", len(got))
	}
	mustExec(t, db, `ALTER TABLE discovery_categories RENAME TO dc_gone`)
	var f *Failure
	if got, err := DiscoveryCategoryFolders(ctx, db); !errors.As(err, &f) || got != nil ||
		!strings.Contains(f.Plain(), "couldn't read the Discovery categories") {
		t.Fatalf("an unreadable list: %v %v", got, err)
	}
}

// RenameCategory renames a category of yours.
func RenameCategory(ctx context.Context, db *sql.DB, list, ref, name string) error {
	return EditCategory(ctx, db, list, ref, &name, nil)
}

// SetCategoryIcon changes a category of yours' icon (as AddCategory's icon). A built-in icon it no
// longer points at loses its thin row if nothing else uses it.
func SetCategoryIcon(ctx context.Context, db *sql.DB, list, ref, icon string) error {
	return EditCategory(ctx, db, list, ref, nil, &icon)
}
