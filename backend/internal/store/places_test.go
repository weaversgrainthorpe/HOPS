package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
)

func placeKinds(ps []UsePlace) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Kind+":"+p.ID)
	}
	slices.Sort(out)
	return out
}

// Where used, with the ids Locate and Edit… need: every column that points at an icon or background gives
// its places, a tile inside a folder names the folder, a slideshow is marked.
func TestUsageGivesPlacesWithIds(t *testing.T) {
	ctx := context.Background()
	db, _, icon, bg := usedSetup(t)
	u, err := Usage(ctx, db, "icons", "2026-12-03T10:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	ps := u.PlacesOf(icon.Ref)
	cat, _ := yourCategoryRef(t, db, "Mine")
	want := []string{"icon-category:" + cat, "tab:t1", "tile:a", "tile:c"}
	if got := placeKinds(ps); !slices.Equal(got, want) {
		t.Fatalf("icon places %v, want %v", got, want)
	}
	for _, p := range ps {
		switch p.Kind {
		case UseTile:
			if p.DashboardID != "d" || p.DashboardPath != "/home" || p.Dashboard != "Home" || p.TabID != "t1" || p.Tab != "One" {
				t.Fatalf("tile place %+v", p)
			}
			if p.ID == "c" && (!slices.Equal(p.FolderIDs, []string{"f"}) || !slices.Equal(p.Folders, []string{"F"}) || p.Name != "C") {
				t.Fatalf("a tile in a folder: %+v", p)
			}
		case UseIconCategory:
			if p.Name != "Mine" || p.DashboardID != "" {
				t.Fatalf("category place %+v", p)
			}
		}
	}
	if len(u.PlacesOf("mdi:plex")) != 1 || u.PlacesOf("mdi:plex")[0].ID != "b" {
		t.Fatalf("a built-in in use: %+v", u.PlacesOf("mdi:plex"))
	}
	if u.FetchedAt != "2026-12-03T10:00:00Z" {
		t.Fatalf("fetchedAt %q", u.FetchedAt)
	}
	b, err := Usage(ctx, db, "backgrounds", "")
	if err != nil {
		t.Fatal(err)
	}
	bps := b.PlacesOf(bg.Ref)
	if got := placeKinds(bps); !slices.Equal(got, []string{"dashboard:d", "tab:t2"}) {
		t.Fatalf("background places %v", got)
	}
	for _, p := range bps {
		if p.Slideshow != (p.Kind == UseDashboard) || p.DashboardID != "d" {
			t.Fatalf("background place %+v", p)
		}
	}
	if _, err := Usage(ctx, db, "tabs", ""); err == nil {
		t.Fatal("usage of tabs")
	}
}

// Every column that points at an icon or a background has a place query: a table added later can't be left
// out of where used quietly.
func TestEveryPictureColumnHasAPlaceQuery(t *testing.T) {
	for _, table := range []string{"icons", "backgrounds"} {
		refs, err := referencesTo(table + "(id)")
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range refs {
			if _, ok := placeQueries[r.table+"."+r.column]; !ok {
				t.Errorf("%s.%s points at %s and has no place query", r.table, r.column, table)
			}
		}
	}
}

func yourCategoryRef(t *testing.T, db *sql.DB, name string) (string, int64) {
	t.Helper()
	var id int64
	if err := db.QueryRow(`SELECT id FROM icon_categories WHERE name = ? AND builtin_key IS NULL`, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return YoursRef(id), id
}

// Edit…: rename one of yours; move any entry to any category (a built-in through its thin row, keeping its
// mark); a built-in given back HOPS's own name and category loses its thin row.
func TestEditEntry(t *testing.T) {
	ctx := context.Background()
	db, p, icon, _ := usedSetup(t)
	mine, _ := yourCategoryRef(t, db, "Mine")
	if err := EditEntry(ctx, db, "icons", icon.Ref, EntryEdit{Name: "  Plex server ", Category: mine}, 5); err != nil {
		t.Fatal(err)
	}
	l, _ := p.ListIcons(ctx, db, PictureListQuery{Source: SourceYours})
	if r := rowNamed(t, l, icon.Ref); r.Name != "Plex server" || r.Category != mine || r.AddedBy != AddedByUpload {
		t.Fatalf("renamed and moved: %+v", r)
	}
	if err := EditEntry(ctx, db, "icons", "mdi:account", EntryEdit{Name: "Person", Category: mine}, 5); err != nil {
		t.Fatal(err)
	}
	l, _ = p.ListIcons(ctx, db, PictureListQuery{Category: mine})
	if r := rowNamed(t, l, "mdi:account"); !r.BuiltIn || !r.Changed || r.Name != "Person" {
		t.Fatalf("a moved built-in: %+v", r)
	}
	if err := EditEntry(ctx, db, "icons", "mdi:account", EntryEdit{}, 6); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM icons WHERE builtin_key = 'mdi:account'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("a built-in given back HOPS's own keeps %d thin rows (%v)", n, err)
	}
	// A built-in in use keeps its thin row (it is used), back to HOPS's own.
	if err := EditEntry(ctx, db, "icons", "mdi:plex", EntryEdit{Category: mine}, 7); err != nil {
		t.Fatal(err)
	}
	if err := EditEntry(ctx, db, "icons", "mdi:plex", EntryEdit{}, 8); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM icons WHERE builtin_key = 'mdi:plex' AND category_id IS NULL AND name IS NULL`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("used built-in back to its own: %d rows (%v)", n, err)
	}
}

// Edit… refusals, each named and plain, nothing changed: a blank name for yours, a category that has gone
// (named as the admin saw it), an entry that has gone, a built-in HOPS doesn't have.
func TestEditEntryRefusals(t *testing.T) {
	ctx := context.Background()
	db, _, icon, bg := usedSetup(t)
	gone, err := AddCategory(ctx, db, IconCategories, "Short lived", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DeleteCategory(ctx, db, IconCategories, gone.Ref, ""); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		table, ref string
		edit       EntryEdit
		words      string
	}{
		"blank name":       {"icons", icon.Ref, EntryEdit{Name: "  ", Category: "uploads"}, "needs a name"},
		"category gone":    {"icons", icon.Ref, EntryEdit{Name: "X", Category: gone.Ref, CategoryName: "Short lived"}, `"Short lived"`},
		"built-in to gone": {"icons", "mdi:account", EntryEdit{Category: gone.Ref, CategoryName: "Short lived"}, `"Short lived"`},
		"no category":      {"icons", icon.Ref, EntryEdit{Name: "X"}, "choose a category"},
		"entry gone":       {"icons", "yours:999", EntryEdit{Name: "X", Category: "uploads"}, "isn't there any more"},
		"unknown built-in": {"icons", "mdi:zz-not-an-icon", EntryEdit{Category: "uploads"}, "isn't one HOPS has"},
		"background gone":  {"backgrounds", "yours:999", EntryEdit{Name: "X", Category: "uploaded"}, "background isn't there"},
		"icon category":    {"backgrounds", bg.Ref, EntryEdit{Name: "X", Category: "uploads"}, "isn't there any more"},
	} {
		err := EditEntry(ctx, db, c.table, c.ref, c.edit, 9)
		var refused *Refused
		if !errors.As(err, &refused) || !strings.Contains(refused.What, c.words) {
			t.Errorf("%s: %v, want a refusal saying %s", name, err, c.words)
			continue
		}
		plainWords(t, refused.What)
	}
	var name string
	if err := db.QueryRow(`SELECT name FROM icons WHERE id = ?`, icon.ID).Scan(&name); err != nil || name != "Plex" {
		t.Fatalf("a refused edit changed the name to %q (%v)", name, err)
	}
	var thin int
	if err := db.QueryRow(`SELECT count(*) FROM icons WHERE builtin_key IN ('mdi:account', 'mdi:zz-not-an-icon')`).Scan(&thin); err != nil || thin != 0 {
		t.Fatalf("a refused edit left %d thin rows (%v)", thin, err)
	}
}

// A folder's background place names the folders holding it, not the folder itself (UsePlace's rule, as a tile's
// place): the browser adds the folder's own name and id, so a folder was named twice ("Home › Media › Services ›
// Services", found by backgrounds-page.spec in a real browser) and its Locate opened it twice.
func TestAFolderBackgroundPlaceIsNotAmongItsOwnFolders(t *testing.T) {
	valid := func(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }
	l := &layoutNames{
		dash: map[string][2]string{"d": {"/home", "Home"}},
		tab:  map[string][2]string{"t": {"d", "Media"}},
		items: map[string]layoutItem{
			"outer": {kind: "folder", name: "Outer", tab: valid("t")},
			"svc":   {kind: "folder", name: "Services", parent: valid("outer"), parentIsFolder: true},
		},
	}
	p, ok := choicePlace(l, valid(""), valid(""), valid("svc"))
	if !ok || p.Kind != UseFolder || p.ID != "svc" || p.Name != "Services" || p.TabID != "t" {
		t.Fatalf("place %+v (%v)", p, ok)
	}
	if !slices.Equal(p.FolderIDs, []string{"outer"}) || !slices.Equal(p.Folders, []string{"Outer"}) {
		t.Fatalf("folders %v %v, want only the folder holding it", p.FolderIDs, p.Folders)
	}
}
