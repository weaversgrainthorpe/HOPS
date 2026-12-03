package store

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func refsOf(rows []PictureRow) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Entry.Ref
	}
	return out
}

func rowNamed(t *testing.T, l *PictureList, ref string) PictureRow {
	t.Helper()
	for _, r := range l.Rows {
		if r.Entry.Ref == ref {
			return r
		}
	}
	t.Fatalf("%s not in %v", ref, refsOf(l.Rows))
	return PictureRow{}
}

// The one list (owner 2026-11-29): built-ins and yours mixed in one list, each marked built-in or with its origin
// tag, with the Source list's counts; Yours narrows to yours, a set to its own.
func TestListIconsIsOneMixedList(t *testing.T) {
	ctx := context.Background()
	db, p, icon, _ := usedSetup(t)
	both, err := p.ListIcons(ctx, db, PictureListQuery{Size: MaxListPage})
	if err != nil {
		t.Fatal(err)
	}
	iconCatalogue.once.Do(loadIconCatalogue)
	if both.All != len(iconCatalogue.entries)+1 || both.Total != both.All || len(both.Rows) != MaxListPage {
		t.Fatalf("all %d total %d rows %d; catalogue %d", both.All, both.Total, len(both.Rows), len(iconCatalogue.entries))
	}
	want := map[string]int{SourceBoth: both.All, SourceYours: 1, SourceBuiltIn: both.All - 1}
	for _, s := range both.Sources {
		if n, ok := want[s.Key]; ok && s.Count != n {
			t.Errorf("source %q counts %d, want %d", s.Key, s.Count, n)
		}
	}
	if keys := len(both.Sources); keys != 3+4 { // Both, Yours, All built-in, then app, mdi, simple-icons, font-awesome
		t.Errorf("%d sources: %+v", keys, both.Sources)
	}
	yours, err := p.ListIcons(ctx, db, PictureListQuery{Source: SourceYours})
	if err != nil {
		t.Fatal(err)
	}
	r := rowNamed(t, yours, icon.Ref)
	if r.BuiltIn || r.AddedBy != AddedByUpload || r.Source != SourceYours || r.Category != "uploads" || r.CategoryName != "Uploads" ||
		r.Uses != 4 || !strings.HasPrefix(r.Entry.Address, "/pictures/") || r.Entry.Name != "Plex" || r.Missing || r.Bytes == 0 {
		t.Fatalf("yours row %+v", r)
	}
	mdi, err := p.ListIcons(ctx, db, PictureListQuery{Source: "mdi", Search: "account-alert"})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range mdi.Rows {
		if !r.BuiltIn || r.Source != "mdi" || len(r.SetCategories) == 0 {
			t.Fatalf("mdi row %+v", r)
		}
	}
	if len(mdi.SetCategories) < 5 || mdi.SetCategories[len(mdi.SetCategories)-1].Name != OtherSetCategory {
		t.Fatalf("mdi's own categories: %+v", mdi.SetCategories)
	}
	simple, err := p.ListIcons(ctx, db, PictureListQuery{Source: "simple-icons", Size: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(simple.SetCategories) != 0 || len(simple.Rows) != 1 || simple.Rows[0].SetCategories[0] != OtherSetCategory {
		t.Fatalf("Simple Icons: %+v", simple)
	}
}

// The search, the category, the set category and Sort by apply to the whole mixed list; the page is cut after.
func TestListIconsFiltersSortsAndPages(t *testing.T) {
	ctx := context.Background()
	db, p, icon, _ := usedSetup(t)
	used, err := p.ListIcons(ctx, db, PictureListQuery{Sort: SortMostUsed, Size: 2})
	if err != nil {
		t.Fatal(err)
	}
	if used.Rows[0].Entry.Ref != icon.Ref {
		t.Fatalf("most used first: %v", refsOf(used.Rows))
	}
	unused, err := p.ListIcons(ctx, db, PictureListQuery{Sort: SortUnusedFirst, Source: SourceYours})
	if err != nil || unused.Rows[0].Entry.Ref != icon.Ref {
		t.Fatalf("one of yours, used: %v %v", unused, err)
	}
	found, err := p.ListIcons(ctx, db, PictureListQuery{Search: "PLEX"})
	if err != nil {
		t.Fatal(err)
	}
	mine := false
	for _, r := range found.Rows {
		if !strings.Contains(strings.ToLower(r.Name), "plex") && !strings.Contains(strings.ToLower(r.CategoryName), "plex") {
			t.Fatalf("%+v doesn't match plex", r)
		}
		mine = mine || r.Entry.Ref == icon.Ref
	}
	if !mine || found.Total < 2 {
		t.Fatalf("search plex: %d rows, yours in it %v", found.Total, mine)
	}
	inCat, err := p.ListIcons(ctx, db, PictureListQuery{Category: "uploads"})
	if err != nil || inCat.Total != 1 || inCat.Rows[0].Entry.Ref != icon.Ref {
		t.Fatalf("category uploads: %+v %v", inCat, err)
	}
	media, err := p.ListIcons(ctx, db, PictureListQuery{Category: "media", Size: MaxListPage})
	if err != nil || media.Total == 0 {
		t.Fatal(media, err)
	}
	for _, r := range media.Rows {
		if r.Category != "media" || !r.BuiltIn {
			t.Fatalf("media row %+v", r)
		}
	}
	var mediaCount int
	for _, c := range media.Categories {
		if c.Ref == "media" {
			mediaCount = c.Count
		}
	}
	if mediaCount != media.Total {
		t.Fatalf("the Category list counts %d in Media, the list has %d", mediaCount, media.Total)
	}
	cat := media.Categories[0].Ref
	if !media.Categories[0].BuiltIn || cat == "" {
		t.Fatalf("built-in categories first: %+v", media.Categories[0])
	}
	mdi, _ := p.ListIcons(ctx, db, PictureListQuery{Source: "mdi"})
	set := mdi.SetCategories[0]
	narrowed, err := p.ListIcons(ctx, db, PictureListQuery{Source: "mdi", SetCategory: set.Name, Size: MaxListPage})
	if err != nil || narrowed.Total != set.Count || narrowed.Total == 0 {
		t.Fatalf("set category %q counted %d, listed %d (%v)", set.Name, set.Count, narrowed.Total, err)
	}
	page1, _ := p.ListIcons(ctx, db, PictureListQuery{Size: 10})
	page2, _ := p.ListIcons(ctx, db, PictureListQuery{Size: 10, Page: 2})
	if len(page2.Rows) != 10 || page2.Rows[0].Entry.Ref == page1.Rows[0].Entry.Ref || page1.Rows[9].Name > page2.Rows[0].Name && !strings.EqualFold(page1.Rows[9].Name, page2.Rows[0].Name) {
		t.Fatalf("pages: %v then %v", refsOf(page1.Rows), refsOf(page2.Rows))
	}
	for _, bad := range []PictureListQuery{{Source: "nope"}, {Sort: "random"}} {
		var refused *Refused
		if _, err := p.ListIcons(ctx, db, bad); !errors.As(err, &refused) {
			t.Fatalf("%+v: %v, want a refusal", bad, err)
		}
	}
}

// A picture of yours whose file has gone is shown as missing (never hidden); a built-in in use that this HOPS
// doesn't have is shown as unknown (never dropped); a built-in you moved to another category is marked changed.
func TestListIconsShowsMissingUnknownAndChanged(t *testing.T) {
	ctx := context.Background()
	db, p, icon, _ := usedSetup(t)
	var sha, media string
	if err := db.QueryRow(`SELECT f.sha256, f.media_type FROM icons i JOIN picture_files f ON f.sha256 = i.picture_sha256 WHERE i.id = ?`, icon.ID).Scan(&sha, &media); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p.path(sha, media)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO icons (builtin_key, name, added_at) VALUES ('mdi:zz-gone-from-hops', 'Old one', 1)`); err != nil {
		t.Fatal(err)
	}
	cat, err := AddCategory(ctx, db, IconCategories, "Moved here", "")
	if err != nil {
		t.Fatal(err)
	}
	var catID int64
	if err := db.QueryRow(`SELECT id FROM icon_categories WHERE name = 'Moved here'`).Scan(&catID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO icons (builtin_key, category_id, added_at) VALUES ('mdi:account', ?, 1)`, catID); err != nil {
		t.Fatal(err)
	}
	all, _ := p.ListIcons(ctx, db, PictureListQuery{Source: SourceYours})
	if r := rowNamed(t, all, icon.Ref); !r.Missing {
		t.Fatalf("missing file not said: %+v", r)
	}
	gone, _ := p.ListIcons(ctx, db, PictureListQuery{Search: "old one"})
	if len(gone.Rows) != 1 || !gone.Rows[0].Unknown || !gone.Rows[0].BuiltIn || gone.Rows[0].Entry.Ref != "mdi:zz-gone-from-hops" {
		t.Fatalf("unknown built-in: %+v", gone.Rows)
	}
	moved, _ := p.ListIcons(ctx, db, PictureListQuery{Category: cat.Ref})
	if len(moved.Rows) != 1 || moved.Rows[0].Entry.Ref != "mdi:account" || !moved.Rows[0].Changed || moved.Rows[0].CategoryName != "Moved here" {
		t.Fatalf("a moved built-in: %+v", moved.Rows)
	}

}

// Backgrounds: HOPS's presets and yours in one list; one built-in set, so no set Sources of their own.
func TestListBackgroundsIsOneMixedList(t *testing.T) {
	ctx := context.Background()
	db, p, _, bg := usedSetup(t)
	l, err := p.ListBackgrounds(ctx, db, PictureListQuery{Size: MaxListPage})
	if err != nil {
		t.Fatal(err)
	}
	if l.All != len(BuiltInBackgroundKeys())+1 || len(l.Sources) != 3 {
		t.Fatalf("all %d, sources %+v", l.All, l.Sources)
	}
	r := rowNamed(t, l, bg.Ref)
	if r.BuiltIn || r.Uses != 2 || r.CategoryName == "" || r.AddedBy != AddedByUpload {
		t.Fatalf("yours: %+v", r)
	}
	grid := rowNamed(t, l, "preset:network-grid.jpg")
	if !grid.BuiltIn || grid.Uses != 1 || grid.Entry.Address != "/presets/network-grid.jpg" || grid.Entry.Name != "" || grid.Source != PresetSource {
		t.Fatalf("preset: %+v", grid)
	}
	if _, err := p.ListBackgrounds(ctx, db, PictureListQuery{Source: "mdi"}); err == nil {
		t.Fatal("a background list narrowed to an icon set")
	}
}

// Pi Zero (brief §3): the answer is one page, never the whole catalogue. Measured and said in the test's log.
func TestListAnswerSize(t *testing.T) {
	ctx := context.Background()
	db, p, _, _ := usedSetup(t)
	for _, size := range []int{50, MaxListPage} {
		start := time.Now()
		l, err := p.ListIcons(ctx, db, PictureListQuery{Size: size})
		took := time.Since(start)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(l)
		t.Logf("icons, %d rows of %d: %d bytes of JSON, %v on this machine", len(l.Rows), l.Total, len(b), took)
		if len(b) > 64<<10 {
			t.Fatalf("a page of %d rows is %d bytes", size, len(b))
		}
	}
}

// The Category list carries each category's own icon as a draft entry (Manage categories draws it): a built-in's
// from HOPS, yours as you chose it.
func TestListCategoriesCarryTheirIcons(t *testing.T) {
	ctx := context.Background()
	db, p, icon, _ := usedSetup(t)
	l, err := p.ListIcons(ctx, db, PictureListQuery{Size: 1})
	if err != nil {
		t.Fatal(err)
	}
	var mine, media *ListCategory
	for i, c := range l.Categories {
		switch {
		case c.Name == "Mine":
			mine = &l.Categories[i]
		case c.Ref == "media":
			media = &l.Categories[i]
		}
	}
	if mine == nil || mine.BuiltIn || mine.Icon.Ref != icon.Ref || !strings.HasPrefix(mine.Icon.Address, "/pictures/") || mine.Icon.Name != "Plex" {
		t.Fatalf("your category: %+v", mine)
	}
	if media == nil || !media.BuiltIn || media.Icon.Ref == "" {
		t.Fatalf("a built-in category: %+v", media)
	}
}

// The search matches where an entry is used too (controller ruling 2, 2026-12-03: typing a tile's, tab's, folder's
// or dashboard's name finds the icon it uses), as the old list's did.
func TestListSearchMatchesWhereUsed(t *testing.T) {
	ctx := context.Background()
	db, p, icon, _ := usedSetup(t)
	for _, q := range []string{"one", "HOME", "/home"} { // the tab, the dashboard, its path
		l, err := p.ListIcons(ctx, db, PictureListQuery{Source: SourceYours, Search: q})
		if err != nil {
			t.Fatal(err)
		}
		if got := refsOf(l.Rows); !slices.Contains(got, icon.Ref) {
			t.Fatalf("search %q: %v, want %s (used on tab One of Home)", q, got, icon.Ref)
		}
	}
	l, err := p.ListIcons(ctx, db, PictureListQuery{Source: SourceYours, Search: "nowhere at all"})
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Rows) != 0 {
		t.Fatalf("a search matching nothing found %v", refsOf(l.Rows))
	}
}

// A built-in is found by its set name too (the icon editor says "type an icon's name, for example mdi:server"), as
// the old browser search matched the display name and the set name alike; one of yours is not found by its pointer.
func TestListSearchMatchesABuiltInsSetName(t *testing.T) {
	ctx := context.Background()
	db, p, icon, _ := usedSetup(t)
	got, err := p.ListIcons(ctx, db, PictureListQuery{Search: "mdi:server-m", Size: MaxListPage})
	if err != nil {
		t.Fatal(err)
	}
	if got.Total == 0 {
		t.Fatal(`"mdi:server-m" found nothing`)
	}
	for _, r := range got.Rows {
		if !strings.HasPrefix(r.Entry.Ref, "mdi:server-m") {
			t.Fatalf(`"mdi:server-m" found %s`, r.Entry.Ref)
		}
	}
	exact, err := p.ListIcons(ctx, db, PictureListQuery{Search: "MDI:SERVER", Size: MaxListPage})
	if err != nil {
		t.Fatal(err)
	}
	rowNamed(t, exact, "mdi:server")
	mine, err := p.ListIcons(ctx, db, PictureListQuery{Search: icon.Ref, Size: MaxListPage})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range mine.Rows {
		if r.Entry.Ref == icon.Ref {
			t.Fatalf("one of yours was found by its pointer %s", icon.Ref)
		}
	}
}
