package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// usedSetup is a dashboard that uses one icon of yours in four places (a tab, a tile, a tile inside a
// folder, a category of yours) and one background of yours as a picture and in a slideshow.
func usedSetup(t *testing.T) (*sql.DB, *Pictures, *Added, *Added) {
	t.Helper()
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	icon, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("used icon"), Name: "Plex"})
	if err != nil {
		t.Fatal(err)
	}
	bg, err := p.AddBackground(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: jpegBytes("used background"), Name: "Sea"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AddCategory(ctx, db, IconCategories, "Mine", icon.Ref); err != nil {
		t.Fatal(err)
	}
	d := sample()
	d.Tabs[0].Icon = icon.Ref
	d.Tabs[0].Items[0].Icon = icon.Ref
	d.Tabs[0].Items[2].Folder.Items[1].Icon = icon.Ref
	d.Tabs[0].Items[1].Icon = "mdi:plex" // a built-in still in use
	d.Background.Images = []string{"preset:network-grid.jpg", bg.Ref, "preset:data-center.jpg"}
	d.Tabs[1].Background = &Background{Kind: BackgroundPicture, Picture: bg.Ref}
	mustSave(t, db, d, 0)
	return db, p, icon, bg
}

func useStrings(uses []Use) []string {
	var out []string
	for _, u := range uses {
		out = append(out, u.String())
	}
	slices.Sort(out)
	return out
}

// "Where used" is one query over every column that points at the entry, read from the schema.
func TestWhereUsed(t *testing.T) {
	db, _, icon, bg := usedSetup(t)
	ctx := context.Background()
	uses, err := WhereUsed(ctx, db, "icons", icon.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		`the "One" tab on the dashboard "Home"`,
		`the icon category "Mine"`,
		`the tile "A" in the "One" tab on the dashboard "Home"`,
		`the tile "C" in the folder "F" in the "One" tab on the dashboard "Home"`, // round 29: the folder it is in
	}
	if got := useStrings(uses); !slices.Equal(got, want) {
		t.Fatalf("icon used:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	uses, err = WhereUsed(ctx, db, "backgrounds", bg.ID)
	if err != nil {
		t.Fatal(err)
	}
	want = []string{
		`the background of the "Two" tab on the dashboard "Home"`,
		`the slideshow on the dashboard "Home"`,
	}
	if got := useStrings(uses); !slices.Equal(got, want) {
		t.Fatalf("background used:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, u := range uses {
		plainWords(t, u.String())
	}
}

// Every column of the schema that points at an icon, a background or a category has its "where used"
// words and its way of being cleared, so a table added later can't be left out quietly.
func TestEveryReferenceHasWordsAndAClear(t *testing.T) {
	for _, target := range []string{"icons(id)", "backgrounds(id)"} {
		refs, err := referencesTo(target)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range refs {
			if _, ok := useQueries[r.table+"."+r.column]; !ok {
				t.Errorf("%s.%s points at %s but has no where-used words (useQueries)", r.table, r.column, target)
			}
			if _, ok := clearers[r.table+"."+r.column]; !ok {
				t.Errorf("%s.%s points at %s but has no way to be cleared (clearers)", r.table, r.column, target)
			}
		}
	}
	for _, list := range CategoryLists {
		refs, err := referencesTo(list + "(id)")
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range refs {
			if _, ok := usedByWords[r.table]; !ok {
				t.Errorf("%s.%s points at %s but has no word in usedByWords", r.table, r.column, list)
			}
		}
	}
}

// A used icon can't be deleted: refused (the database's RESTRICT, said in plain words naming where it
// is used), and nothing changes.
func TestDeleteUsedIconRefused(t *testing.T) {
	db, p, icon, _ := usedSetup(t)
	ctx := context.Background()
	before := dump(t, db)
	_, err := p.DeleteIcon(ctx, db, icon.ID, false)
	var r *Refused
	if !errors.As(err, &r) {
		t.Fatalf("got %v; want a refusal", err)
	}
	plainWords(t, r.Plain())
	for _, want := range []string{`the icon "Plex" is used`, `the tile "A" in the "One" tab on the dashboard "Home"`, `the icon category "Mine"`} {
		if !strings.Contains(r.Plain(), want) {
			t.Errorf("%q doesn't say %q", r.Plain(), want)
		}
	}
	if len(r.Uses) != 4 {
		t.Errorf("%d uses listed; want 4", len(r.Uses))
	}
	if dump(t, db) != before {
		t.Fatal("a refused delete changed the database")
	}
	// The database itself refuses it too (RESTRICT), whatever the code above does.
	if _, err := db.Exec(`DELETE FROM icons WHERE id = ?`, icon.ID); err == nil {
		t.Fatal("the database let a used icon go")
	}
}

// Deleting with "clear its uses": every use goes back to nothing chosen (the plain icon) or what's
// behind, each dashboard it was on gets a new revision, the entry goes, and so does its file (no
// backup needs it).
func TestDeleteClearsUses(t *testing.T) {
	db, p, icon, bg := usedSetup(t)
	ctx := context.Background()
	got, err := p.DeleteIcon(ctx, db, icon.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Cleared) != 4 || len(got.Swept.Removed) != 1 || len(got.Swept.NotRemoved) != 0 {
		t.Fatalf("delete = %+v", got)
	}
	tree, err := Assemble(ctx, db, "d")
	if err != nil {
		t.Fatal(err)
	}
	d := tree.Dashboard
	if d.Revision != 2 || d.Tabs[0].Icon != "" || d.Tabs[0].Items[0].Icon != "" || d.Tabs[0].Items[2].Folder.Items[1].Icon != "" {
		t.Fatalf("after the delete: revision %d, icons %q %q %q", d.Revision, d.Tabs[0].Icon, d.Tabs[0].Items[0].Icon,
			d.Tabs[0].Items[2].Folder.Items[1].Icon)
	}
	if n := count(t, db, `SELECT count(*) FROM icon_categories WHERE name = 'Mine' AND icon_choice IS NULL AND icon_id IS NULL`); n != 1 {
		t.Fatal("the category's icon wasn't cleared")
	}
	if n := count(t, db, `SELECT count(*) FROM icons WHERE picture_sha256 IS NOT NULL`); n != 0 {
		t.Fatal("the entry is still there")
	}
	// Its built-in Uploads category's thin row went with its last use.
	if n := count(t, db, `SELECT count(*) FROM icon_categories WHERE builtin_key = 'uploads'`); n != 0 {
		t.Fatal("the unused thin Uploads row stayed")
	}
	if files := pictureFiles(t, p.Dir()); len(files) != 1 { // the background's only
		t.Fatalf("files: %v", files)
	}

	got, err = p.DeleteBackground(ctx, db, bg.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	tree, err = Assemble(ctx, db, "d")
	if err != nil {
		t.Fatal(err)
	}
	d = tree.Dashboard
	if d.Revision != 3 || d.Tabs[1].Background != nil ||
		!slices.Equal(d.Background.Images, []string{"preset:network-grid.jpg", "preset:data-center.jpg"}) {
		t.Fatalf("after the background delete: revision %d, tab background %+v, slides %v", d.Revision, d.Tabs[1].Background, d.Background.Images)
	}
	if files := pictureFiles(t, p.Dir()); len(files) != 0 {
		t.Fatalf("files: %v", files)
	}
}

// A tab or note left with no icon keeps no icon background or icon opacity (NoIconDrawn), so deleting its icon takes
// them too; a tile or folder keeps them. Task 9.07: the database refused the delete, every time.
func TestDeleteClearsAnIconWithABackgroundAndOpacity(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	icon, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("backed"), Name: "Backed"})
	if err != nil {
		t.Fatal(err)
	}
	d := sample()
	half := 0.5
	look := func(l *Look) { l.Icon, l.IconBgColor, l.IconOpacity = icon.Ref, "#112233", &half }
	look(&d.Tabs[0].Look)
	d.Walk(func(_ *Tab, _ []*Item, it *Item) { look(&it.Look) })
	mustSave(t, db, d, 0)
	if _, err := p.DeleteIcon(ctx, db, icon.ID, true); err != nil {
		t.Fatalf("%v (%s)", err, detailOf(err))
	}
	if n := count(t, db, `SELECT count(*) FROM tabs WHERE icon_backing IS NOT NULL OR icon_opacity IS NOT NULL`); n != 0 {
		t.Errorf("%d tabs keep an icon background or icon opacity with no icon", n)
	}
	kinds := map[string]bool{}
	d.Walk(func(_ *Tab, _ []*Item, it *Item) { kinds[it.Kind] = true })
	for _, kind := range []string{KindNote, KindLink, KindFolder} {
		if !kinds[kind] {
			t.Fatalf("no %s to try", kind)
		}
		kept := count(t, db, `SELECT count(*) FROM items WHERE kind = ? AND icon_id IS NULL AND icon_backing IS NOT NULL AND icon_opacity IS NOT NULL`, kind)
		if all := count(t, db, `SELECT count(*) FROM items WHERE kind = ?`, kind); (kind == KindNote && kept != 0) || (kind != KindNote && kept != all) {
			t.Errorf("%s: %d of %d keep their icon background and icon opacity", kind, kept, all)
		}
	}
}

// A scan result has 2 columns for an icon, the found one and the one chosen in its Edit…: a result that names one icon in
// both is one place, in every count and list (Task 9.07).
func TestAScanResultIsOnePlaceForItsIcon(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	add := func(name string) int64 {
		a, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes(name), Name: name})
		if err != nil {
			t.Fatal(err)
		}
		return a.ID
	}
	found, chosen := add("Found"), add("Chosen")
	mustExec(t, db, `INSERT INTO detectors VALUES (1, 'core/plex', NULL, NULL, NULL, NULL, NULL, NULL, NULL, 1, 0, NULL, 1, 1)`)
	mustExec(t, db, `INSERT INTO scan_hosts (address) VALUES ('192.168.1.10')`)
	mustExec(t, db, `INSERT INTO scan_results (id, host, port, url, detector_id, confidence, name, icon_choice, icon_id, edit_icon_choice, edit_icon_id) VALUES
  (1, '192.168.1.10', 80, 'http://192.168.1.10', 1, 'high', 'Same', 'icon', ?1, 'icon', ?1),
  (2, '192.168.1.10', 81, 'http://192.168.1.10:81', 1, 'high', 'Changed', 'icon', ?1, 'icon', ?2),
  (3, '192.168.1.10', 82, 'http://192.168.1.10:82', 1, 'high', 'Only chosen', NULL, NULL, 'icon', ?2)`, found, chosen)
	counts, err := useCounts(ctx, db, "icons")
	if err != nil {
		t.Fatal(err)
	}
	places, err := placesOf(ctx, db, "icons")
	if err != nil {
		t.Fatal(err)
	}
	for id, name := range map[int64]string{found: "Found", chosen: "Chosen"} {
		uses, err := WhereUsed(ctx, db, "icons", id)
		if err != nil {
			t.Fatal(err)
		}
		if len(uses) != 2 || counts[id] != 2 || len(places[id]) != 2 {
			t.Errorf("%s: %d uses %q, %d counted, %d places; want the 2 results that use it", name, len(uses), useStrings(uses), counts[id], len(places[id]))
		}
	}
}

// A slideshow whose every picture is deleted goes too: the dashboard shows what's behind.
func TestDeleteEmptiesASlideshow(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	bg, err := p.AddBackground(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: jpegBytes("only"), Name: "Only"})
	if err != nil {
		t.Fatal(err)
	}
	d := sample()
	d.Background.Images = []string{bg.Ref}
	mustSave(t, db, d, 0)
	if _, err := p.DeleteBackground(ctx, db, bg.ID, true); err != nil {
		t.Fatal(err)
	}
	tree, err := Assemble(ctx, db, "d")
	if err != nil {
		t.Fatal(err)
	}
	if tree.Dashboard.Background != nil {
		t.Fatalf("an empty slideshow stayed: %+v", tree.Dashboard.Background)
	}
}

// A picture a backup still needs stays after its entry is deleted, until no backup needs it.
func TestBackupKeepsItsPicture(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	b := pngBytes("in a backup")
	icon, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "Kept"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO backup_picture_sets (id) VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO backups (id, file_name, made_at, reason, pinned, bytes, content_sha256, picture_set_id) VALUES (1, 'hops-backup-2026-11-28_10-00-00Z.db.gz', 1, 'by-you', 1, 10, '1111111111111111111111111111111111111111111111111111111111111111', 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO backup_set_pictures (set_id, picture_sha256) VALUES (1, ?)`, fingerprint(b)); err != nil {
		t.Fatal(err)
	}
	got, err := p.DeleteIcon(ctx, db, icon.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Swept.Removed) != 0 || len(pictureFiles(t, p.Dir())) != 1 ||
		count(t, db, `SELECT count(*) FROM picture_files`) != 1 {
		t.Fatalf("a picture a backup needs went: %+v, files %v", got.Swept, pictureFiles(t, p.Dir()))
	}
	// The backup goes (rotation, or the admin deletes it): the next sweep removes the picture.
	if _, err := db.Exec(`DELETE FROM backups WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	swept, err := p.Sweep(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(swept.Removed, []string{fingerprint(b) + ".png"}) || len(pictureFiles(t, p.Dir())) != 0 ||
		count(t, db, `SELECT count(*) FROM picture_files`) != 0 {
		t.Fatalf("after the backup went: %+v, files %v", swept, pictureFiles(t, p.Dir()))
	}
}

// The sweep never removes a file an add is still working on, and a file it can't delete is listed
// (never quietly left).
func TestSweepInFlightAndFailures(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	b := pngBytes("racing")
	sha := fingerprint(b)
	// A picture row nothing uses (left by a delete): the sweep's candidate.
	if _, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "R"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM icons`); err != nil {
		t.Fatal(err)
	}
	// An add of the same picture is under way (its transaction not ended yet).
	pd, err := p.ensureFile(sha, "image/png", b)
	if err != nil {
		t.Fatal(err)
	}
	swept, err := p.Sweep(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(swept.Removed) != 0 || len(pictureFiles(t, p.Dir())) != 1 {
		t.Fatalf("the sweep removed a file an add is working on: %+v", swept)
	}
	p.finish(ctx, db, []*pending{pd}, true)
	// A second picture whose file can't be deleted: listed with plain words.
	if _, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("stuck"), Name: "S"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM icons`); err != nil {
		t.Fatal(err)
	}
	p.ops.remove = func(path string) error { return errors.New("permission denied") }
	swept, err = p.Sweep(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(swept.NotRemoved) != 1 || !strings.Contains(swept.NotRemoved[0].Detail, "permission denied") {
		t.Fatalf("a file the sweep couldn't delete isn't listed: %+v", swept)
	}
	plainWords(t, swept.NotRemoved[0].Why)
	// It is then a file with no row, which Check database finds.
	check, err := p.Check(ctx, db, false)
	if err != nil {
		t.Fatal(err)
	}
	// Both leftovers: the stuck one, and the racing one (its add never wrote its row in this test).
	if len(check.NoRow) != 2 {
		t.Fatalf("the leftover files aren't found: %+v", check)
	}
	if _, err := os.Stat(filepath.Join(p.Dir(), swept.NotRemoved[0].File)); err != nil {
		t.Fatal(err)
	}
}

// WhereUsed is every place the icon or background (table "icons" or "backgrounds") with row id is used,
// in words.
func WhereUsed(ctx context.Context, db *sql.DB, table string, id int64) ([]Use, error) {
	if table != "icons" && table != "backgrounds" {
		return nil, fmt.Errorf("store: %q has no where-used", table)
	}
	uses, err := usesOf(ctx, db, table, id)
	if err != nil {
		return nil, failure(picturesCheckFailed, "where used", err)
	}
	out := make([]Use, len(uses))
	for i, u := range uses {
		out[i] = u.Use
	}
	return out, nil
}
