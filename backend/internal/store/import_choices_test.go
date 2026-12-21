package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// The admin's choices at import (phase 3.9 b5): Add, Replace, Keep both, Skip, from a preview that changes nothing,
// checked against the tables in the import's one transaction.

func previewOf(t *testing.T, f *exportFixture, b []byte) *ImportPreview {
	t.Helper()
	p, err := ImportFilePreview(context.Background(), f.db, b)
	if err != nil {
		t.Fatalf("ImportFilePreview: %v", err)
	}
	return p
}

// choose makes the choices from the preview's matches, one Do for each dashboard of the file.
func choose(p *ImportPreview, dos ...ImportDo) []ImportChoice {
	out := make([]ImportChoice, len(dos))
	for i, do := range dos {
		out[i].Do = do
		if m := p.Dashboards[i].Match; m != nil {
			out[i].Target, out[i].Revision = m.ID, m.Revision
		}
	}
	return out
}

func importWith(t *testing.T, f *exportFixture, b []byte, opts ImportOptions) *Imported {
	t.Helper()
	got, err := ImportFile(context.Background(), f.db, f.p, b, opts)
	if err != nil {
		t.Fatalf("ImportFile: %v", err)
	}
	return got
}

func refusedChoice(t *testing.T, f *exportFixture, b []byte, opts ImportOptions, says string) error {
	t.Helper()
	before := importSnapshot(t, f.db, f.p)
	revs := dashboardRevisions(t, f)
	got, err := ImportFile(context.Background(), f.db, f.p, b, opts)
	if got != nil || err == nil {
		t.Fatalf("imported %+v, want a refusal saying %q", got, says)
	}
	var pl interface{ Plain() string }
	if errors.As(err, &pl) {
		if !strings.Contains(pl.Plain(), says) {
			t.Fatalf("refused with %q, want %q", pl.Plain(), says)
		}
		plainWords(t, pl.Plain())
	} else if says != "" {
		t.Fatalf("refused with %v, want plain words with %q", err, says)
	}
	if after := importSnapshot(t, f.db, f.p); after != before {
		t.Fatalf("a refused import changed something:\nbefore %s\n after %s", before, after)
	}
	if after := dashboardRevisions(t, f); after != revs {
		t.Fatalf("a refused import changed a dashboard: %s, was %s", after, revs)
	}
	return err
}

// dashboardRevisions is every dashboard here, in order: id, name, address, revision.
func dashboardRevisions(t *testing.T, f *exportFixture) string {
	t.Helper()
	index, err := readIndex(context.Background(), f.db)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range index {
		out = append(out, fmt.Sprintf("%s %s %s %d", e.ID, e.Name, e.Path, e.Revision))
	}
	return strings.Join(out, "; ")
}

func names(index []IndexEntry) []string {
	var out []string
	for _, e := range index {
		out = append(out, e.Name)
	}
	return out
}

// The preview reads the file and says what each dashboard matches here (by name, any case), and where an Add puts
// one with no match; it changes nothing, and writes no picture.
func TestImportPreviewChangesNothing(t *testing.T) {
	f := newExportFixture(t)
	file := f.export(t, ExportScope{}).File
	file.Dashboards[0].Name = "  HOME " // matches Home here, any case, outer spaces not counting
	office := *file.Dashboards[1]
	office.Name, office.Path = "Office", "/media" // no match; its address is Media's
	file.Dashboards = append(file.Dashboards, &office)
	file.Dashboards[1].Name = "Films" // no match, at its own free address? /media is taken: moved
	b := fileBytes(t, file)

	before, revs := importSnapshot(t, f.db, f.p), dashboardRevisions(t, f)
	p := previewOf(t, f, b)
	if after := importSnapshot(t, f.db, f.p); after != before || dashboardRevisions(t, f) != revs {
		t.Fatalf("the preview changed something:\nbefore %s\n after %s", before, after)
	}
	if len(p.Dashboards) != 3 || p.Kind != "hops" {
		t.Fatalf("preview %+v, want three dashboards of a HOPS file", p)
	}
	home := p.Dashboards[0]
	if home.Match == nil || home.Match.ID != "d" || home.Match.Name != "Home" || home.Match.Path != "/home" ||
		home.Match.Revision < 1 || home.AddsAs != nil || home.Tabs != 2 {
		t.Fatalf("Home's row %+v (match %+v), want a match with Home here at its revision", home, home.Match)
	}
	films := p.Dashboards[1]
	if films.Match != nil || films.AddsAs == nil || *films.AddsAs != (ImportPlaced{Name: "Films (2)", Path: "/media-2", ImportTaken: ImportTaken{PathTaken: true, PathTakenBy: "Media"}}) {
		t.Fatalf("Films' row %+v (adds as %+v), want no match, added as Films (2) at /media-2 (Media has /media)", films, films.AddsAs)
	}
	office2 := p.Dashboards[2]
	if office2.Match != nil || office2.AddsAs == nil || office2.AddsAs.Path != "/media-3" {
		t.Fatalf("Office's row %+v (adds as %+v), want no match, at /media-3", office2, office2.AddsAs)
	}

	// Into a HOPS with no dashboards: no picture is written either.
	empty := &exportFixture{db: created(t), p: newPictures(t)}
	before = importSnapshot(t, empty.db, empty.p)
	p = previewOf(t, empty, b)
	if after := importSnapshot(t, empty.db, empty.p); after != before {
		t.Fatalf("the preview changed something:\nbefore %s\n after %s", before, after)
	}
	for _, r := range p.Dashboards {
		if r.Match != nil {
			t.Fatalf("%q matched %+v in an empty HOPS", r.Name, r.Match)
		}
	}
}

// Replace: the dashboard here takes the file's content and name, keeping its id, address and place; its revision goes
// up by one. Its old tabs and tiles are gone.
func TestImportReplaceKeepsIDAddressPlace(t *testing.T) {
	f := newExportFixture(t)
	file := f.export(t, ExportScope{}).File
	file.Dashboards[0].Name = "home"        // the file's name, in its own case, is taken
	file.Dashboards[0].Path = "/elsewhere"  // never the file's address
	file.Dashboards[0].Tabs[0].Name = "Uno" // the file's content
	file.Dashboards[0].Tabs = file.Dashboards[0].Tabs[:1]
	b := fileBytes(t, file)
	p := previewOf(t, f, b)
	rev := p.Dashboards[0].Match.Revision
	got := importWith(t, f, b, ImportOptions{Choices: choose(p, ImportReplace, ImportSkip)})

	if len(got.Dashboards) != 1 {
		t.Fatalf("result %+v, want one dashboard", got.Dashboards)
	}
	r := got.Dashboards[0]
	if r.ID != "d" || r.Path != "/home" || r.Name != "home" || r.Did != ImportReplace || r.Replaced != "Home" {
		t.Fatalf("result %+v, want d at /home named home, replacing Home", r)
	}
	if !slices.Equal(got.Skipped, []string{"Media"}) {
		t.Fatalf("skipped %v, want Media", got.Skipped)
	}
	index, err := readIndex(context.Background(), f.db)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names(index), []string{"home", "Media"}) || index[0].ID != "d" || index[0].Position != 0 ||
		index[0].Revision != rev+1 || index[0].Path != "/home" {
		t.Fatalf("dashboards %+v, want d first, at /home, revision %d", index, rev+1)
	}
	tree, err := Assemble(context.Background(), f.db, "d")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Dashboard.Tabs) != 1 || tree.Dashboard.Tabs[0].Name != "Uno" || tree.Dashboard.Tabs[0].ID == "t1" {
		t.Fatalf("tabs %+v, want the file's one tab Uno with a new id", tree.Dashboard.Tabs)
	}
	if n := count(t, f.db, `SELECT count(*) FROM tabs WHERE id IN ('t1', 't2')`); n != 0 {
		t.Fatalf("%d of the replaced dashboard's old tabs left", n)
	}
}

// Add puts a dashboard with no match after those here; Keep both puts a copy beside the matched one by the clash
// rule; Skip leaves one out. Every choice of a file in one go.
func TestImportMixedChoicesInOneGo(t *testing.T) {
	f := newExportFixture(t)
	file := f.export(t, ExportScope{}).File
	office := *file.Dashboards[1]
	office.Name, office.Path = "Office", "/office"
	extra := *file.Dashboards[1]
	extra.Name, extra.Path = "Spare", "/spare"
	file.Dashboards = append(file.Dashboards, &office, &extra)
	b := fileBytes(t, file)
	p := previewOf(t, f, b)
	got := importWith(t, f, b, ImportOptions{Choices: choose(p, ImportKeepBoth, ImportReplace, ImportAdd, ImportSkip)})

	var did []string
	for _, d := range got.Dashboards {
		did = append(did, string(d.Did)+" "+d.Name+" "+d.Path)
	}
	want := []string{"keep Home (2) /home-2", "replace Media /media", "add Office /office"}
	if !slices.Equal(did, want) {
		t.Fatalf("did %v, want %v", did, want)
	}
	if !slices.Equal(got.Skipped, []string{"Spare"}) {
		t.Fatalf("skipped %v, want Spare", got.Skipped)
	}
	index, err := readIndex(context.Background(), f.db)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Home", "Media", "Home (2)", "Office"}; !slices.Equal(names(index), want) {
		t.Fatalf("dashboards %v, want %v (new ones after, in the file's order)", names(index), want)
	}
	if index[2].ID == "d" || index[1].ID != "d2" || index[2].Revision != 1 {
		t.Fatalf("Keep both's copy %+v / Media %+v: want a fresh id at revision 1, Media keeping d2", index[2], index[1])
	}
	// Home here is as it was.
	if index[0].ID != "d" || index[0].Revision != p.Dashboards[0].Match.Revision {
		t.Fatalf("Home here %+v changed", index[0])
	}
}

// Skip for every dashboard brings nothing in: no dashboard and no picture.
func TestImportSkipEveryDashboard(t *testing.T) {
	f := newExportFixture(t)
	b := fileBytes(t, f.export(t, ExportScope{}).File)
	db, p := created(t), newPictures(t)
	g := &exportFixture{db: db, p: p}
	before := importSnapshot(t, db, p)
	pv := previewOf(t, g, b)
	got := importWith(t, g, b, ImportOptions{Choices: choose(pv, ImportSkip, ImportSkip)})
	if len(got.Dashboards) != 0 || !slices.Equal(got.Skipped, []string{"Home", "Media"}) || len(got.Icons.Added) != 0 {
		t.Fatalf("result %+v, want both skipped and nothing added", got)
	}
	if after := importSnapshot(t, db, p); after != before {
		t.Fatalf("skipping everything changed something:\nbefore %s\n after %s", before, after)
	}
	// A skipped dashboard's pictures stay out: Media's Films isn't added when only Home comes in.
	got = importWith(t, g, b, ImportOptions{Choices: choose(pv, ImportAdd, ImportSkip)})
	if slices.Contains(got.Icons.Added, "Films") || !slices.Contains(got.Icons.Added, "Plex") {
		t.Fatalf("icons added %v, want Plex but not Films (only the skipped Media uses it)", got.Icons.Added)
	}
}

// Replace is refused while the dashboard is being edited, and when it changed since the preview; a choice that no
// longer fits the dashboards here is refused too. Nothing is changed by any of them.
func TestImportReplaceRefusals(t *testing.T) {
	f := newExportFixture(t)
	b := fileBytes(t, f.export(t, ExportScope{}).File)
	p := previewOf(t, f, b)

	editing := errors.New("being edited")
	var asked []string
	err := refusedChoice(t, f, b, ImportOptions{Choices: choose(p, ImportReplace, ImportSkip), BeingEdited: func(id, name string) error {
		asked = append(asked, id+" "+name)
		return editing
	}}, "")
	if !errors.Is(err, editing) || !slices.Equal(asked, []string{"d Home"}) {
		t.Fatalf("refused with %v after asking %v, want the edit's refusal for d (Home)", err, asked)
	}

	// Add for a dashboard with a match; Replace or Keep both for one whose match is another dashboard now.
	// A clash with what is stored here is a conflict (Refused.Conflict, answered 409); a choice that doesn't fit the
	// file is not.
	conflict := func(err error, want bool) {
		t.Helper()
		var r *Refused
		if !errors.As(err, &r) || r.Conflict != want {
			t.Errorf("refused with %v (%T), want Conflict %v", err, err, want)
		}
	}
	conflict(refusedChoice(t, f, b, ImportOptions{Choices: choose(p, ImportAdd, ImportSkip)}, `a dashboard called "Home" is already here`), true)
	wrong := choose(p, ImportKeepBoth, ImportSkip)
	wrong[0].Target = "someone-else"
	conflict(refusedChoice(t, f, b, ImportOptions{Choices: wrong}, "isn't the one it was when the file was checked"), true)
	conflict(refusedChoice(t, f, b, ImportOptions{Choices: choose(p, ImportSkip)}, "don't match the file, which has 2 dashboards"), false)
	conflict(refusedChoice(t, f, b, ImportOptions{Choices: []ImportChoice{{Do: "merge"}, {Do: ImportSkip}}}, "isn't a choice HOPS knows"), false)

	// Home is saved after the preview: Replace is refused, with what to do.
	tree, err := Assemble(context.Background(), f.db, "d")
	if err != nil {
		t.Fatal(err)
	}
	tree.Dashboard.Tabs[0].Name = "Changed"
	mustSave(t, f.db, tree.Dashboard, tree.Dashboard.Revision)
	conflict(refusedChoice(t, f, b, ImportOptions{Choices: choose(p, ImportReplace, ImportSkip)},
		`the dashboard "Home" was changed since the file was checked, so it wasn't replaced. Click Cancel, then on Settings › Dashboards click Import`), true)
}

// A failure part-way (Home replaced, then the next dashboard refused) changes nothing: Home is as it was.
func TestImportChoicesFailurePartwayChangesNothing(t *testing.T) {
	f := newExportFixture(t)
	file := f.export(t, ExportScope{}).File
	file.Dashboards[0].Tabs[0].Name = "Uno"
	file.Dashboards[1].Name, file.Dashboards[1].Path = "Office", "/office"
	// The choices come from the preview of the file before the next dashboard is spoilt: the preview refuses a file
	// whose save would be refused (Task 5.A6), so a failure part-way is one only the import itself can meet.
	p := previewOf(t, f, fileBytes(t, file))
	file.Dashboards[1].Tabs[0].Items[0].Kind = "nonsense"
	b := fileBytes(t, file)
	if _, err := ImportFilePreview(context.Background(), f.db, b); err == nil {
		t.Fatal("the preview of the spoilt file wasn't refused")
	}
	refusedChoice(t, f, b, ImportOptions{Choices: choose(p, ImportReplace, ImportAdd)}, "")
	tree, err := Assemble(context.Background(), f.db, "d")
	if err != nil {
		t.Fatal(err)
	}
	if tree.Dashboard.Tabs[0].Name != "One" {
		t.Fatalf("Home's first tab is %q, want One as it was", tree.Dashboard.Tabs[0].Name)
	}
}

// Follow-up: a category the file uses that this HOPS doesn't have, or a category whose icon is a built-in this HOPS
// doesn't have, doesn't refuse the import: the entry comes in without that category, the category without its icon,
// and the result lists each.
func TestImportUnknownCategoryAndCategoryIcon(t *testing.T) {
	f := newExportFixture(t)
	file := f.export(t, ExportScope{}).File
	const unknownCat, unknownIcon = "zz-not-a-category", "mdi:not-a-real-icon-zz"
	for i := range file.Icons {
		if file.Icons[i].Name == "Films" {
			file.Icons[i].Category = unknownCat
		}
	}
	for i := range file.IconCategories {
		if file.IconCategories[i].Name == "Mine" {
			file.IconCategories[i].Icon = unknownIcon
		}
	}
	db, p := created(t), newPictures(t)
	got, err := ImportFile(context.Background(), db, p, fileBytes(t, file), ImportOptions{})
	if err != nil {
		t.Fatalf("ImportFile: %v", err)
	}
	if want := []ImportUnknownCategory{{List: "icons", Name: unknownCat, Key: unknownCat, Entries: 1}}; !slices.Equal(got.UnknownCategories, want) {
		t.Fatalf("unknown categories %+v, want %+v", got.UnknownCategories, want)
	}
	if want := []ImportCategoryNoIcon{{List: "icons", Name: "Mine", Icon: unknownIcon}}; !slices.Equal(got.CategoriesWithoutIcon, want) {
		t.Fatalf("categories without icon %+v, want %+v", got.CategoriesWithoutIcon, want)
	}
	var cat string
	if err := db.QueryRow(`SELECT c.builtin_key FROM icons i JOIN icon_categories c ON c.id = i.category_id WHERE i.name = 'Films'`).Scan(&cat); err != nil || cat != "uploads" {
		t.Fatalf("Films is in %q (%v), want Uploads", cat, err)
	}
	var icon *int64
	if err := db.QueryRow(`SELECT icon_id FROM icon_categories WHERE name = 'Mine'`).Scan(&icon); err != nil || icon != nil {
		t.Fatalf("Mine's icon is %v (%v), want none", icon, err)
	}
}

// An older file (HOPS 2's here) is previewed in its current form, never converted (nothing written), and its
// dashboards take the same choices.
func TestImportOldFileChoices(t *testing.T) {
	b := fixtureBytes(t, "configdoc/testdata/v2_basic.json")
	f := &exportFixture{db: created(t), p: newPictures(t)}
	first := importWith(t, f, b, ImportOptions{})
	before, revs := importSnapshot(t, f.db, f.p), dashboardRevisions(t, f)
	p := previewOf(t, f, b)
	if after := importSnapshot(t, f.db, f.p); after != before || dashboardRevisions(t, f) != revs {
		t.Fatalf("the preview of an older file changed something:\nbefore %s\n after %s", before, after)
	}
	if p.Kind != "hops2" || len(p.Dashboards) != len(first.Dashboards) {
		t.Fatalf("preview %+v, want HOPS 2's %d dashboards", p, len(first.Dashboards))
	}
	dos := []ImportDo{ImportReplace}
	for range p.Dashboards[1:] {
		dos = append(dos, ImportSkip)
	}
	for i, r := range p.Dashboards {
		if r.Match == nil || r.Match.ID != first.Dashboards[i].ID {
			t.Fatalf("row %d %+v, want the match with %+v", i, r, first.Dashboards[i])
		}
	}
	got := importWith(t, f, b, ImportOptions{Choices: choose(p, dos...)})
	if len(got.Dashboards) != 1 || got.Dashboards[0].Did != ImportReplace || got.Dashboards[0].ID != first.Dashboards[0].ID ||
		len(got.Skipped) != len(dos)-1 {
		t.Fatalf("result %+v skipped %v, want the first replaced, the rest skipped", got.Dashboards, got.Skipped)
	}
	if n := count(t, f.db, `SELECT count(*) FROM dashboards`); n != len(first.Dashboards) {
		t.Fatalf("%d dashboards, want %d (one replaced, none added)", n, len(first.Dashboards))
	}
}

// Phase 3.9 b7, b13f (5): Keep both never gives a name over a dashboard's limit (200 characters): the file's part of
// it loses letters from its end so the number fits, as Duplicate and Save as a new dashboard do (NameFitting): kept,
// never refused.
func TestImportKeepBothNameLimit(t *testing.T) {
	f := newExportFixture(t)
	file := f.export(t, ExportScope{}).File
	long := strings.Repeat("L", MaxDashboardNameRunes)
	file.Dashboards[0].Name = long
	file.Dashboards[0].Path = "/long"
	file.Dashboards = file.Dashboards[:1]
	b := fileBytes(t, file)
	importWith(t, f, b, ImportOptions{}) // now a dashboard here has the longest name
	p := previewOf(t, f, b)
	got := importWith(t, f, b, ImportOptions{Choices: choose(p, ImportKeepBoth)})
	want := strings.Repeat("L", MaxDashboardNameRunes-4) + " (2)"
	if len(got.Dashboards) != 1 || got.Dashboards[0].Did != ImportKeepBoth || got.Dashboards[0].Name != want ||
		got.Dashboards[0].Path != "/long-2" {
		t.Fatalf("kept both as %+v, want %q at /long-2", got.Dashboards, want)
	}
}

// Phase 3.9 b13f (5): Add's clash rule keeps a name within the limit as Keep both does: a dashboard of the file with
// the longest name whose address is taken is numbered, its own part shortened so the number fits, in the preview as
// in the import.
func TestImportAddClashNameFits(t *testing.T) {
	f := newExportFixture(t)
	file := f.export(t, ExportScope{}).File
	file.Dashboards = file.Dashboards[:1]
	importWith(t, f, fileBytes(t, file), ImportOptions{}) // a dashboard here at the file's address
	long := strings.Repeat("L", MaxDashboardNameRunes)
	path := file.Dashboards[0].Path
	file.Dashboards[0].Name = long
	b := fileBytes(t, file)
	p := previewOf(t, f, b)
	a := p.Dashboards[0].AddsAs
	if a == nil || !strings.HasPrefix(a.Path, path+"-") {
		t.Fatalf("the preview adds it as %+v, want it numbered", a)
	}
	ending := " (" + strings.TrimPrefix(a.Path, path+"-") + ")" // the number the address took, " (3)" with /home-2 here
	want := strings.Repeat("L", MaxDashboardNameRunes-len(ending)) + ending
	if a.Name != want {
		t.Fatalf("the preview adds it as %q, want %q at %s", a.Name, want, a.Path)
	}
	got := importWith(t, f, b, ImportOptions{})
	if len(got.Dashboards) != 1 || got.Dashboards[0].Did != ImportAdd || got.Dashboards[0].Name != want ||
		got.Dashboards[0].Path != a.Path {
		t.Fatalf("added as %+v, want %q at %s", got.Dashboards, want, a.Path)
	}
}
