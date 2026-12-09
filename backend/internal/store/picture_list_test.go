package store

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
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
	entries := len(iconCatalogueRead().entries)
	if both.All != entries+1 || both.Total != both.All || len(both.Rows) != MaxListPage {
		t.Fatalf("all %d total %d rows %d; catalogue %d", both.All, both.Total, len(both.Rows), entries)
	}
	want := map[string]int{SourceBoth: both.All, SourceYours: 1, SourceBuiltIn: both.All - 1}
	for _, s := range both.Sources {
		if n, ok := want[s.Key]; ok && s.Count != n {
			t.Errorf("source %q counts %d, want %d", s.Key, s.Count, n)
		}
	}
	if keys := len(both.Sources); keys != 3+5 { // All, Yours, All built-in, then app, mdi, simple-icons, font-awesome, iconoir
		t.Errorf("%d sources: %+v", keys, both.Sources)
	}
	if s := both.Sources[len(both.Sources)-1]; s.Key != "iconoir" || s.Label != "Iconoir" || s.Count != 1671 {
		t.Errorf("last source %+v, want Iconoir's 1,671 icons", s)
	}
	// The first choice is "All" (the page says "All icons" or "All backgrounds"), never "Both" (owner 2026-12-04).
	if s := both.Sources[0]; s.Key != SourceBoth || s.Label != "All" {
		t.Errorf("first source %+v, want key %q label \"All\"", s, SourceBoth)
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
	// Iconoir is listed by its package's own categories (Task R3.6c-IC), and its own "Other" is the one "Other".
	iconoir, err := p.ListIcons(ctx, db, PictureListQuery{Source: "iconoir", Search: "internet"})
	if err != nil {
		t.Fatal(err)
	}
	r = rowNamed(t, iconoir, "iconoir:internet")
	if !r.BuiltIn || r.Source != "iconoir" || len(r.SetCategories) == 0 || r.SetCategories[0] != "Communication" {
		t.Fatalf("iconoir row %+v", r)
	}
	seen := map[string]bool{}
	for _, c := range iconoir.SetCategories {
		if seen[c.Name] {
			t.Fatalf("Iconoir's set category %q listed twice: %+v", c.Name, iconoir.SetCategories)
		}
		seen[c.Name] = true
	}
	if len(iconoir.SetCategories) < 40 || !seen["Communication"] || !seen[OtherSetCategory] {
		t.Fatalf("Iconoir's own categories: %+v", iconoir.SetCategories)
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

// A built-in background says its file size and pixel size, from the embedded file (R3.4 fifth-builder ruling: as
// before the one list, when the browser asked for each): every preset, the same as the file HOPS serves.
func TestListBackgroundsSayABuiltInsSizes(t *testing.T) {
	ctx := context.Background()
	db, p, _, _ := usedSetup(t)
	l, err := p.ListBackgrounds(ctx, db, PictureListQuery{Source: PresetSource, Size: MaxListPage})
	if err != nil {
		t.Fatal(err)
	}
	if l.Problem != "" || len(l.Rows) != len(BuiltInBackgroundKeys()) {
		t.Fatalf("problem %q, %d rows", l.Problem, len(l.Rows))
	}
	for _, r := range l.Rows {
		stored, ok := assets.PresetFile(path.Base(r.Entry.Address))
		if !ok {
			t.Fatalf("%s: no stored file for %s", r.Entry.Ref, r.Entry.Address)
		}
		fi, err := fs.Stat(assets.Presets, stored)
		if err != nil {
			t.Fatal(err)
		}
		if r.Bytes != fi.Size() || r.Width < 640 || r.Height < 360 {
			t.Errorf("%s: %d bytes (file %d), %d×%d", r.Entry.Ref, r.Bytes, fi.Size(), r.Width, r.Height)
		}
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

// An entry just added or changed is never left unseen (controller ruling 2026-12-03): the list can be asked for the
// page that holds a given entry under the current filters (At); when the filters hide it, the answer says so and
// names the category it is in; an entry HOPS doesn't have is said as not found, never as a page.
func TestListAtGivesThePageThatHoldsAnEntry(t *testing.T) {
	ctx := context.Background()
	db, p, icon, bg := usedSetup(t)
	all, err := p.ListIcons(ctx, db, PictureListQuery{Size: MaxListPage})
	if err != nil {
		t.Fatal(err)
	}
	if all.At != nil {
		t.Fatalf("an answer not asked for At carries one: %+v", all.At)
	}
	// A built-in far down the name order: its page, not page 1.
	far, err := p.ListIcons(ctx, db, PictureListQuery{Size: 10, Page: 1, At: "mdi:server"})
	if err != nil {
		t.Fatal(err)
	}
	if far.At == nil || !far.At.Found || far.At.Hidden || far.Page < 2 {
		t.Fatalf("mdi:server: page %d, at %+v", far.Page, far.At)
	}
	rowNamed(t, far, "mdi:server")
	// One of yours, under a search that matches it: the page holding it, page asked for ignored.
	mine, err := p.ListIcons(ctx, db, PictureListQuery{Search: "plex", Size: 1, Page: 99, At: icon.Ref})
	if err != nil {
		t.Fatal(err)
	}
	if mine.At == nil || !mine.At.Found || mine.At.Hidden || len(mine.Rows) != 1 || mine.Rows[0].Entry.Ref != icon.Ref {
		t.Fatalf("yours under a search: page %d rows %v at %+v", mine.Page, refsOf(mine.Rows), mine.At)
	}
	// The filters hide it: said, with the category it is in; the page asked for is answered as usual.
	for _, q := range []PictureListQuery{{Category: "media", At: icon.Ref}, {Source: "mdi", At: icon.Ref}, {Search: "zzz-none", At: icon.Ref}} {
		hid, err := p.ListIcons(ctx, db, q)
		if err != nil {
			t.Fatal(err)
		}
		if hid.At == nil || !hid.At.Found || !hid.At.Hidden || hid.At.Category != "uploads" || hid.At.CategoryName != "Uploads" || hid.Page != 1 {
			t.Fatalf("%+v: page %d at %+v", q, hid.Page, hid.At)
		}
	}
	// One HOPS doesn't have (deleted since): not found, never a page.
	gone, err := p.ListIcons(ctx, db, PictureListQuery{At: "yours:99999"})
	if err != nil {
		t.Fatal(err)
	}
	if gone.At == nil || gone.At.Found || gone.At.Hidden {
		t.Fatalf("an entry HOPS doesn't have: %+v", gone.At)
	}
	// Backgrounds alike.
	b, err := p.ListBackgrounds(ctx, db, PictureListQuery{Size: 1, At: bg.Ref})
	if err != nil {
		t.Fatal(err)
	}
	if b.At == nil || !b.At.Found || b.At.Hidden || len(b.Rows) != 1 || b.Rows[0].Entry.Ref != bg.Ref {
		t.Fatalf("a background: page %d rows %v at %+v", b.Page, refsOf(b.Rows), b.At)
	}
}

// The icon editor's type-ahead (Sort best, asked only there): the exact name or set name first, then names and set
// names that start with what was typed (the closest first), then the rest. Settings › Icons' Sort by is unchanged.
func TestListSortBestPutsTheExactNameFirst(t *testing.T) {
	ctx := context.Background()
	db, p, _, _ := usedSetup(t)
	for typed, want := range map[string]string{"mdi:ser": "mdi:server", "mdi:server-m": "mdi:server-minus", "MDI:SERVER": "mdi:server"} {
		got, err := p.ListIcons(ctx, db, PictureListQuery{Search: typed, Sort: SortBest, Size: 8})
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Rows) == 0 || got.Rows[0].Entry.Ref != want {
			t.Fatalf("%q: %v, want %s first", typed, refsOf(got.Rows), want)
		}
	}
	// A name typed whole comes before a longer name that contains it, and before one that only contains it.
	got, err := p.ListIcons(ctx, db, PictureListQuery{Search: "plex", Sort: SortBest, Size: MaxListPage})
	if err != nil {
		t.Fatal(err)
	}
	rank := func(r PictureRow) int {
		n := strings.ToLower(r.Name)
		switch {
		case n == "plex" || strings.EqualFold(r.Entry.Ref, "plex"):
			return 0
		case strings.HasPrefix(n, "plex") || r.BuiltIn && strings.Contains(strings.ToLower(r.Entry.Ref), ":plex"):
			return 1
		}
		return 2
	}
	if len(got.Rows) < 3 || rank(got.Rows[0]) != 0 {
		t.Fatalf(`"plex": %v`, refsOf(got.Rows))
	}
	last := 0
	for _, r := range got.Rows {
		if k := rank(r); k == 0 && last > 0 {
			t.Fatalf(`"plex": %s (exact) after a weaker match: %v`, r.Entry.Ref, refsOf(got.Rows))
		} else {
			last = max(last, k)
		}
	}
	// Settings › Icons' Name order is unchanged: "Serial Port" still comes before "Server".
	byName, err := p.ListIcons(ctx, db, PictureListQuery{Search: "mdi:ser", Size: MaxListPage})
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < len(byName.Rows); i++ {
		if strings.ToLower(byName.Rows[i-1].Name) > strings.ToLower(byName.Rows[i].Name) {
			t.Fatalf("Sort by Name changed: %v", refsOf(byName.Rows))
		}
	}
}
