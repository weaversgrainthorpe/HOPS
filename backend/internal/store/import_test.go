package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

// The import of an export file (phase 3.9 b3): its dashboards are added as new dashboards, its pictures come in
// through the door, and its "yours:<id>" pointers (local to the file) point at the rows the import made or reused.

func fileBytes(t *testing.T, e *Export) []byte {
	t.Helper()
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func importFile(t *testing.T, db *sql.DB, p *Pictures, b []byte) *Imported {
	t.Helper()
	got, err := ImportFile(context.Background(), db, p, b, ImportOptions{})
	if err != nil {
		t.Fatalf("ImportFile: %v", err)
	}
	return got
}

// canonical is an export by content, not ids: each picture of yours named by its fingerprint, each category of
// yours by its name, every dashboard, tab and item id and revision left out. Two stores holding the same
// dashboards, entries and categories give the same canonical file.
func canonical(t *testing.T, e *Export) string {
	t.Helper()
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	var c Export
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	icons, bgs, iconCats, bgCats := map[string]string{}, map[string]string{}, map[string]string{}, map[string]string{}
	for _, l := range []struct {
		es  []ExportEntry
		m   map[string]string
		tag string
	}{{c.Icons, icons, "icon"}, {c.Backgrounds, bgs, "background"}} {
		for _, x := range l.es {
			if _, mine := ParseYours(x.Ref); mine {
				l.m[x.Ref] = l.tag + "@" + x.Picture
			} else {
				l.m[x.Ref] = x.Ref
			}
		}
	}
	for _, l := range []struct {
		cs []ExportCategory
		m  map[string]string
	}{{c.IconCategories, iconCats}, {c.BackgroundCategories, bgCats}} {
		for _, x := range l.cs {
			if _, mine := ParseYours(x.Ref); mine {
				l.m[x.Ref] = "category@" + x.Name
			} else {
				l.m[x.Ref] = x.Ref
			}
		}
	}
	or := func(m map[string]string, ref string) string {
		if v, ok := m[ref]; ok {
			return v
		}
		return ref
	}
	for i := range c.Icons {
		c.Icons[i].Ref, c.Icons[i].Category = or(icons, c.Icons[i].Ref), or(iconCats, c.Icons[i].Category)
	}
	for i := range c.Backgrounds {
		c.Backgrounds[i].Ref, c.Backgrounds[i].Category = or(bgs, c.Backgrounds[i].Ref), or(bgCats, c.Backgrounds[i].Category)
	}
	for i := range c.IconCategories {
		c.IconCategories[i].Ref, c.IconCategories[i].Icon = or(iconCats, c.IconCategories[i].Ref), or(icons, c.IconCategories[i].Icon)
	}
	for i := range c.BackgroundCategories {
		c.BackgroundCategories[i].Ref = or(bgCats, c.BackgroundCategories[i].Ref)
	}
	sortEntries(c.Icons)
	sortEntries(c.Backgrounds)
	slices.SortFunc(c.IconCategories, func(a, b ExportCategory) int { return strings.Compare(a.Ref, b.Ref) })
	bg := func(b *Background) {
		if b == nil {
			return
		}
		b.Picture = or(bgs, b.Picture)
		for i := range b.Images {
			b.Images[i] = or(bgs, b.Images[i])
		}
	}
	for _, d := range c.Dashboards {
		d.ID, d.Revision = "", 0
		bg(d.Background)
		for _, tab := range d.Tabs {
			tab.ID, tab.Icon = "", or(icons, tab.Icon)
			bg(tab.Background)
		}
		d.Walk(func(_ *Tab, _ []*Item, it *Item) {
			it.ID, it.Icon = "", or(icons, it.Icon)
			if it.Folder != nil {
				bg(it.Folder.Background)
			}
		})
	}
	out, err := json.MarshalIndent(c, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// Export → import into a fresh HOPS gives the same dashboards, tabs, folders and tiles, and the same entries (names,
// categories, pictures), by content; the ids are new.
func TestImportRoundTrip(t *testing.T) {
	f := newExportFixture(t)
	orig := f.export(t, ExportScope{})
	db, p := created(t), newPictures(t)
	got := importFile(t, db, p, fileBytes(t, orig.File))

	again, err := ExportFile(context.Background(), db, p, ExportScope{}, exportAt)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Missing) != 0 {
		t.Fatalf("pictures missing after the import: %+v", again.Missing)
	}
	if a, b := canonical(t, orig.File), canonical(t, again.File); a != b {
		t.Fatalf("the imported HOPS doesn't hold what was exported:\n got %s\nwant %s", b, a)
	}
	for i, d := range again.File.Dashboards {
		if d.ID == orig.File.Dashboards[i].ID {
			t.Fatalf("the dashboard %q kept the file's id %q", d.Name, d.ID)
		}
		if d.Revision != 1 {
			t.Fatalf("the new dashboard %q is at revision %d, want 1", d.Name, d.Revision)
		}
	}
	var names []string
	for _, d := range got.Dashboards {
		names = append(names, d.Name)
		if d.Name != d.Usual {
			t.Fatalf("%q renamed in an empty HOPS (usual %q)", d.Name, d.Usual)
		}
	}
	if !slices.Equal(names, []string{"Home", "Media"}) {
		t.Fatalf("the result names %v, want Home and Media", names)
	}
	home := got.Dashboards[0]
	if home.Tabs != 2 || home.Folders != 1 || home.Tiles != 4 {
		t.Fatalf("Home's counts %+v, want 2 tabs, 1 folder, 4 tiles (A, B, N, C)", home)
	}
	if !slices.Equal(got.Icons.Added, []string{"Folder pic", "Films", "Plex"}) && !slices.Equal(sorted(got.Icons.Added), []string{"Films", "Folder pic", "Plex"}) {
		t.Fatalf("icons added %v, want Films, Folder pic, Plex", got.Icons.Added)
	}
	if !slices.Equal(got.Backgrounds.Added, []string{"Sea"}) || !slices.Equal(got.IconCategories.Added, []string{"Mine"}) {
		t.Fatalf("backgrounds added %v, categories added %v", got.Backgrounds.Added, got.IconCategories.Added)
	}
	if len(got.Missing) != 0 || len(got.KeptHere) != 0 {
		t.Fatalf("missing %+v, kept %+v: want none", got.Missing, got.KeptHere)
	}
}

// A dashboard whose only chosen picture is a background, in a category of yours whose icon is one you uploaded, and
// where no tab, folder or tile has an icon: the category's icon is in the file too, so the file can be imported
// (whole-code check, A03-2: it was named but never written, and the import refused the file as damaged).
func TestImportRoundTripOfABackgroundCategorysIconAlone(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	icon, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("snowflake"), Name: "Snowflake"})
	if err != nil {
		t.Fatal(err)
	}
	cat, err := AddCategory(ctx, db, BackgroundCategories, "Holidays", icon.Ref)
	if err != nil {
		t.Fatal(err)
	}
	pic, err := p.AddBackground(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: jpegBytes("beach"), Name: "Beach", Category: cat.Ref})
	if err != nil {
		t.Fatal(err)
	}
	mustSave(t, db, &Dashboard{ID: "d", Name: "Home", Path: "/home", Background: &Background{Kind: BackgroundPicture, Picture: pic.Ref},
		Tabs: []*Tab{{ID: "t", Name: "Main", Items: []*Item{}}}}, 0)
	out, err := ExportFile(ctx, db, p, ExportScope{}, exportAt)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Missing) != 0 {
		t.Fatalf("missing from the file: %+v", out.Missing)
	}

	db2, p2 := created(t), newPictures(t)
	got := importFile(t, db2, p2, fileBytes(t, out.File))
	if !slices.Equal(got.BackgroundCategories.Added, []string{"Holidays"}) || !slices.Equal(got.Icons.Added, []string{"Snowflake"}) {
		t.Fatalf("categories added %v, icons added %v, want Holidays with its icon Snowflake", got.BackgroundCategories.Added, got.Icons.Added)
	}
	var name, sha string
	if err := db2.QueryRow(`SELECT ic.name, ic.picture_sha256 FROM background_categories c JOIN icons ic ON ic.id = c.icon_id
WHERE c.name = 'Holidays'`).Scan(&name, &sha); err != nil || name != "Snowflake" || sha != entryNamed(t, out.File.Icons, icon.Ref).Picture {
		t.Fatalf("Holidays has the icon %q (%s, %v), want Snowflake with its own picture", name, sha, err)
	}
}

func sorted(s []string) []string {
	out := slices.Clone(s)
	slices.Sort(out)
	return out
}

// Importing the same file twice into the HOPS it came from adds two copies, each by the Sample's clash rule
// ("Home (2)" at /home-2, then "Home (3)" at /home-3), after the dashboards there, and reuses the pictures already
// there (the same picture is the same entry, with its own name and category).
func TestImportTwiceClashRule(t *testing.T) {
	f := newExportFixture(t)
	file := fileBytes(t, f.export(t, ExportScope{}).File)
	icons, cats := count(t, f.db, `SELECT count(*) FROM icons`), count(t, f.db, `SELECT count(*) FROM icon_categories`)
	for round, want := range [][2]string{{"Home (2)", "/home-2"}, {"Home (3)", "/home-3"}} {
		got := importFile(t, f.db, f.p, file)
		d := got.Dashboards[0]
		if d.Name != want[0] || d.Path != want[1] || d.Usual != "Home" {
			t.Fatalf("round %d: %+v, want %s at %s (usual Home)", round, d, want[0], want[1])
		}
		if !slices.Equal(sorted(got.Icons.Reused), []string{"Films", "Folder pic", "Plex"}) || len(got.Icons.Added) != 0 {
			t.Fatalf("round %d: icons reused %v added %v", round, got.Icons.Reused, got.Icons.Added)
		}
		// Every icon is one already here, keeping its own category, so no category is needed, added or used; and
		// mdi:home here is as the file has it (House in Mine), so nothing is said about it.
		if len(got.IconCategories.Reused) != 0 || len(got.IconCategories.Added) != 0 || len(got.KeptHere) != 0 {
			t.Fatalf("round %d: categories reused %v added %v, kept %v: want none", round, got.IconCategories.Reused,
				got.IconCategories.Added, got.KeptHere)
		}
	}
	if n := count(t, f.db, `SELECT count(*) FROM icons`); n != icons {
		t.Fatalf("%d icon entries after two imports, want %d (all reused)", n, icons)
	}
	if n := count(t, f.db, `SELECT count(*) FROM icon_categories`); n != cats {
		t.Fatalf("%d icon categories after two imports, want %d", n, cats)
	}
	index, err := readIndex(context.Background(), f.db)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, e := range index {
		order = append(order, e.Name)
	}
	want := []string{"Home", "Media", "Home (2)", "Media (2)", "Home (3)", "Media (3)"}
	if !slices.Equal(order, want) {
		t.Fatalf("dashboards in order %v, want %v", order, want)
	}
	// The copies point at the very entries the original uses.
	tree, err := Assemble(context.Background(), f.db, index[2].ID)
	if err != nil {
		t.Fatal(err)
	}
	if tree.Dashboard.Tabs[0].Items[0].Icon != f.plex.Ref || tree.Dashboard.Background.Images[1] != f.sea.Ref {
		t.Fatalf("the copy points at %q and %q, want Plex %q and Sea %q", tree.Dashboard.Tabs[0].Items[0].Icon,
			tree.Dashboard.Background.Images[1], f.plex.Ref, f.sea.Ref)
	}
}

// importSnapshot is what a failed import must leave as it was: every row that matters, and the pictures folder.
func importSnapshot(t *testing.T, db *sql.DB, p *Pictures) string {
	t.Helper()
	var parts []string
	for _, table := range []string{"dashboards", "tabs", "items", "icons", "backgrounds", "icon_categories", "background_categories", "picture_files"} {
		parts = append(parts, table+"="+strings.Repeat("x", count(t, db, `SELECT count(*) FROM `+table)))
	}
	parts = append(parts, strings.Join(pictureFiles(t, p.Dir()), ","))
	return strings.Join(parts, ";")
}

func refusedImport(t *testing.T, db *sql.DB, p *Pictures, b []byte, says string) {
	t.Helper()
	before := importSnapshot(t, db, p)
	got, err := ImportFile(context.Background(), db, p, b, ImportOptions{})
	if got != nil || err == nil {
		t.Fatalf("imported %+v, want a refusal saying %q", got, says)
	}
	var pl interface{ Plain() string }
	if !errors.As(err, &pl) || !strings.Contains(pl.Plain(), says) {
		t.Fatalf("refused with %v, want plain words with %q", err, says)
	}
	plainWords(t, pl.Plain())
	if after := importSnapshot(t, db, p); after != before {
		t.Fatalf("a refused import changed something:\nbefore %s\n after %s", before, after)
	}
}

// A file that isn't a HOPS file HOPS can import is refused in plain words, and nothing is changed.
func TestImportRefusesOtherFiles(t *testing.T) {
	f := newExportFixture(t)
	file := f.export(t, ExportScope{}).File
	with := func(edit func(m map[string]any)) []byte {
		var m map[string]any
		if err := json.Unmarshal(fileBytes(t, file), &m); err != nil {
			t.Fatal(err)
		}
		edit(m)
		b, _ := json.Marshal(m)
		return b
	}
	db, p := created(t), newPictures(t)
	refusedImport(t, db, p, []byte("not json"), "HOPS can't read this kind of file")
	refusedImport(t, db, p, []byte(`{"dashboards": []}`), "HOPS found no dashboards in this file")
	refusedImport(t, db, p, with(func(m map[string]any) { m["format"] = "homer" }), "HOPS can't read this kind of file")
	refusedImport(t, db, p, with(func(m map[string]any) { m["version"] = 2 }), "newer HOPS")
	refusedImport(t, db, p, with(func(m map[string]any) { delete(m, "version") }), "HOPS can't read this kind of file")
	content := func(m map[string]any) map[string]any { return m["content"].(map[string]any) }
	refusedImport(t, db, p, with(func(m map[string]any) { content(m)["dashboards"] = []any{} }), "HOPS found no dashboards in this file")
	// The lists at the top, outside the content (no released HOPS wrote that): nothing to import.
	refusedImport(t, db, p, with(func(m map[string]any) {
		for k, v := range content(m) {
			m[k] = v
		}
		delete(m, "content")
	}), "HOPS found no dashboards in this file")
	// A tile pointing at an icon of yours the file doesn't list: the file is damaged.
	refusedImport(t, db, p, with(func(m map[string]any) { content(m)["icons"] = []any{} }), "damaged")
}

// A picture whose bytes aren't its fingerprint is refused: the file is damaged, nothing is changed.
func TestImportRefusesWrongFingerprint(t *testing.T) {
	f := newExportFixture(t)
	file := f.export(t, ExportScope{}).File
	plex := fingerprint(pngBytes("icon Plex"))
	right := file.Pictures[plex]
	file.Pictures[plex] = ExportPicture{bytes: pngBytes("something else")}
	db, p := created(t), newPictures(t)
	refusedImport(t, db, p, fileBytes(t, file), "damaged")
	file.Pictures[plex] = right
	rightBytes, err := right.load() // an export's picture is its file, read as the file is written
	if err != nil {
		t.Fatal(err)
	}
	enc := []byte(base64.StdEncoding.EncodeToString(rightBytes))
	refusedImport(t, db, p, bytes.Replace(fileBytes(t, file), enc, []byte("%%% not base64"), 1), "damaged")
}

// A failure part-way (the second dashboard refused, after the pictures, the categories and the first dashboard
// were written) changes nothing: one transaction, and the door removes the files it wrote.
func TestImportFailurePartwayChangesNothing(t *testing.T) {
	f := newExportFixture(t)
	file := f.export(t, ExportScope{}).File
	file.Dashboards[1].Tabs[0].Items[0].Kind = "nonsense"
	db, p := created(t), newPictures(t)
	refusedImport(t, db, p, fileBytes(t, file), "")
	if n := len(pictureFiles(t, p.Dir())); n != 0 {
		t.Fatalf("%d picture files left after a refused import", n)
	}
	// And in a HOPS that has things already, they are as they were.
	refusedImport(t, f.db, f.p, fileBytes(t, file), "")
}

// Built-ins come by key, never by picture; a built-in's name and category from the file are given to it when this
// HOPS has it as HOPS's own, and when the admin changed it here, theirs is kept and the result says so.
func TestImportBuiltInsByKey(t *testing.T) {
	f := newExportFixture(t)
	file := fileBytes(t, f.export(t, ExportScope{DashboardID: "d"}).File)

	db, p := created(t), newPictures(t)
	got := importFile(t, db, p, file)
	tree, err := Assemble(context.Background(), db, got.Dashboards[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if icon := tree.Dashboard.Tabs[0].Items[1].Icon; icon != "mdi:plex" {
		t.Fatalf("B's icon is %q, want the built-in mdi:plex", icon)
	}
	if bg := tree.Dashboard.Background.Images[0]; bg != "preset:network-grid.jpg" {
		t.Fatalf("the slideshow's first picture is %q, want the preset", bg)
	}
	if n := count(t, db, `SELECT count(*) FROM picture_files`); n != 3 {
		t.Fatalf("%d picture files, want 3 (only the pictures of yours)", n)
	}
	var name string
	if err := db.QueryRow(`SELECT i.name FROM icons i JOIN icon_categories c ON c.id = i.category_id WHERE i.builtin_key = 'mdi:home' AND c.name = 'Mine'`).Scan(&name); err != nil || name != "House" {
		t.Fatalf("mdi:home here is %q (%v), want House in Mine as in the file", name, err)
	}

	// A HOPS where the admin named mdi:home "Casa": it stays "Casa", and the result says so.
	db2, p2 := created(t), newPictures(t)
	if err := EditEntry(context.Background(), db2, "icons", "mdi:home", EntryEdit{Name: "Casa"}, 1); err != nil {
		t.Fatal(err)
	}
	got = importFile(t, db2, p2, file)
	if err := db2.QueryRow(`SELECT name FROM icons WHERE builtin_key = 'mdi:home'`).Scan(&name); err != nil || name != "Casa" {
		t.Fatalf("mdi:home is %q (%v), want the admin's Casa kept", name, err)
	}
	if want := []ImportKept{{List: "icons", Ref: "mdi:home", Name: "Casa"}}; !slices.Equal(got.KeptHere, want) {
		t.Fatalf("kept %+v, want %+v", got.KeptHere, want)
	}
}

// An entry whose picture's bytes aren't in the file (the export listed it as missing) is never imported quietly:
// what used it shows the plain icon or loses that picture, and the result names it with how many places used it.
func TestImportPictureNotInFileIsListed(t *testing.T) {
	f := newExportFixture(t)
	file := f.export(t, ExportScope{DashboardID: "d"}).File
	delete(file.Pictures, fingerprint(pngBytes("icon Plex")))
	delete(file.Pictures, fingerprint(jpegBytes("background Sea")))
	db, p := created(t), newPictures(t)
	got := importFile(t, db, p, fileBytes(t, file))
	want := []ImportMissing{{List: "backgrounds", Name: "Sea", Uses: 1}, {List: "icons", Name: "Plex", Uses: 1, Tiles: 1}}
	if !slices.Equal(got.Missing, want) {
		t.Fatalf("missing %+v, want %+v", got.Missing, want)
	}
	tree, err := Assemble(context.Background(), db, got.Dashboards[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if icon := tree.Dashboard.Tabs[0].Items[0].Icon; icon != "" {
		t.Fatalf("A's icon is %q, want the plain icon (its picture wasn't in the file)", icon)
	}
	if imgs := tree.Dashboard.Background.Images; !slices.Equal(imgs, []string{"preset:network-grid.jpg"}) {
		t.Fatalf("the slideshow is %v, want only the preset", imgs)
	}
	if slices.Contains(got.Icons.Added, "Plex") {
		t.Fatal("Plex is listed as added, with no picture")
	}
}

// A category of yours in the file is the one here with the same name (any case), which keeps its own icon; a new
// entry goes into it.
func TestImportCategoryBySameName(t *testing.T) {
	f := newExportFixture(t)
	file := fileBytes(t, f.export(t, ExportScope{DashboardID: "d"}).File)
	db, p := created(t), newPictures(t)
	if _, err := AddCategory(context.Background(), db, IconCategories, "mine", "mdi:star"); err != nil {
		t.Fatal(err)
	}
	got := importFile(t, db, p, file)
	if !slices.Equal(got.IconCategories.Reused, []string{"mine"}) || len(got.IconCategories.Added) != 0 {
		t.Fatalf("categories reused %v added %v, want the one here (mine) used", got.IconCategories.Reused, got.IconCategories.Added)
	}
	var cat, icon string
	if err := db.QueryRow(`SELECT c.name, ic.builtin_key FROM icons i JOIN icon_categories c ON c.id = i.category_id
JOIN icons ic ON ic.id = c.icon_id WHERE i.name = 'Plex'`).Scan(&cat, &icon); err != nil || cat != "mine" || icon != "mdi:star" {
		t.Fatalf("Plex is in %q with icon %q (%v), want mine, keeping its own icon mdi:star", cat, icon, err)
	}
	if n := count(t, db, `SELECT count(*) FROM icon_categories WHERE builtin_key IS NULL`); n != 1 {
		t.Fatalf("%d categories of yours, want 1", n)
	}
}

// Phase 3.9 b13b (3): a built-in's name from the file gets a save's checks: a name a save would refuse (too long,
// control characters) makes the file damaged, and nothing is changed. A name with spaces round it is kept as a save
// keeps it. A colour the file gives a built-in icon isn't kept, whatever it is (HOPS no longer has one: Task 5.A3c,
// owner 2026-12-20), and is counted once for the result's one line.
func TestImportChecksABuiltInsName(t *testing.T) {
	f := newExportFixture(t)
	file := f.export(t, ExportScope{DashboardID: "d"}).File
	home := -1
	for i, e := range file.Icons {
		if e.Ref == "mdi:home" {
			home = i
		}
	}
	if home < 0 {
		t.Fatal("the fixture's file has no mdi:home")
	}
	db, p := created(t), newPictures(t)
	for _, bad := range []string{strings.Repeat("n", MaxNameLen+1), "Ho\u0007me"} {
		e := file.Icons[home]
		e.Name = bad
		changed := *file
		changed.Icons = slices.Clone(file.Icons)
		changed.Icons[home] = e
		refusedImport(t, db, p, fileBytes(t, &changed), "damaged")
	}
	e := file.Icons[home]
	e.Name, e.Colour = "  House  ", "red"
	file.Icons[home] = e
	out := importFile(t, db, p, fileBytes(t, file))
	if out.IconColours != 1 {
		t.Fatalf("%d icon colours said, want 1", out.IconColours)
	}
	var name string
	if err := db.QueryRow(`SELECT name FROM icons WHERE builtin_key = 'mdi:home'`).Scan(&name); err != nil || name != "House" {
		t.Fatalf("mdi:home is %q (%v), want House", name, err)
	}
}
