package store

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"slices"
	"strings"
	"testing"
)

// The preview and the import agree, and the result is true (whole-code check, area 04): what the preview offers, the
// import takes.

// bothTake is the file b previewed and then imported into a new HOPS: neither may refuse it.
func bothTake(t *testing.T, b []byte) (*Imported, *Dashboard) {
	t.Helper()
	db, p := created(t), newPictures(t)
	if _, err := ImportFilePreview(context.Background(), db, b); err != nil {
		t.Fatalf("the preview refused the file: %v", err)
	}
	got := importFile(t, db, p, b)
	tree, err := Assemble(context.Background(), db, got.Dashboards[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	return got, tree.Dashboard
}

// A tab and a note whose icon can't come in (its picture isn't in the file) and that had an icon background or icon
// opacity: they come in with no icon and without those, and the icon's line says so; a tile keeps its own, as it shows
// the plain icon (A04-1: the preview offered Import and the save then refused the whole file).
func TestImportLostIconTakesItsLookAlong(t *testing.T) {
	half := 0.5
	f := newExportFixture(t)
	d := &Dashboard{ID: "looks", Name: "Looks", Path: "/looks", Tabs: []*Tab{{ID: "lt", Name: "Main",
		Look: Look{Icon: f.plex.Ref, IconBgColor: "#112233", IconOpacity: &half}, Items: []*Item{
			{ID: "ln", Kind: KindNote, Name: "N", Placement: &Placement{}, Look: Look{Icon: f.plex.Ref, IconOpacity: &half}, Note: &Note{}},
			{ID: "la", Kind: KindLink, Name: "A", Placement: &Placement{X: 8}, Look: Look{Icon: f.films.Ref, IconBgColor: "#112233"},
				Link: &Link{URL: "https://a.example.com"}},
		}}}}
	mustSave(t, f.db, d, 0)
	file := f.export(t, ExportScope{DashboardID: "looks"}).File
	delete(file.Pictures, fingerprint(pngBytes("icon Plex")))
	delete(file.Pictures, fingerprint(pngBytes("icon Films")))
	got, in := bothTake(t, fileBytes(t, file))
	tab := in.Tabs[0]
	for what, l := range map[string]Look{"the tab": tab.Look, "the note": tab.Items[0].Look} {
		if l.Icon != "" || l.IconBgColor != "" || l.IconOpacity != nil {
			t.Errorf("%s has %+v, want no icon, icon background or icon opacity", what, l)
		}
	}
	if l := tab.Items[1].Look; l.Icon != "" || l.IconBgColor != "#112233" {
		t.Errorf("the tile has %+v, want the plain icon on its icon background", l)
	}
	lost := map[string]bool{}
	for _, m := range got.Missing {
		lost[m.Name] = m.LookLost
	}
	if len(lost) != 2 || !lost["Plex"] || lost["Films"] {
		t.Errorf("missing %+v, want Plex with its look lost and Films without", got.Missing)
	}
}

// A file from a later HOPS with a built-in icon and a built-in background this one doesn't have: the preview offers
// it, and the import leaves those out and lists them (A04-2: the preview refused the whole file).
func TestImportPreviewTakesALaterHOPSsBuiltIns(t *testing.T) {
	half := 0.5
	f := newExportFixture(t)
	d := &Dashboard{ID: "later", Name: "Later", Path: "/later", Background: &Background{Kind: BackgroundPicture,
		Picture: "preset:network-grid.jpg"}, Tabs: []*Tab{{ID: "lt", Name: "Main", Look: Look{Icon: "mdi:plex", IconOpacity: &half},
		Items: []*Item{{ID: "la", Kind: KindLink, Name: "A", Placement: &Placement{}, Look: Look{Icon: "mdi:plex"},
			Link: &Link{URL: "https://a.example.com"}}}}}}
	mustSave(t, f.db, d, 0)
	b := strings.NewReplacer(`"mdi:plex"`, `"mdi:later"`, `"preset:network-grid.jpg"`, `"preset:later.jpg"`).
		Replace(string(fileBytes(t, f.export(t, ExportScope{DashboardID: "later"}).File)))
	got, in := bothTake(t, []byte(b))
	if in.Background != nil || in.Tabs[0].Icon != "" || in.Tabs[0].Items[0].Icon != "" {
		t.Errorf("came in with %+v, %q and %q, want no background and no icon chosen", in.Background, in.Tabs[0].Icon, in.Tabs[0].Items[0].Icon)
	}
	var keys []string
	for _, m := range got.Missing {
		keys = append(keys, m.Key)
	}
	if !slices.Equal(keys, []string{"preset:later.jpg", "mdi:later"}) {
		t.Errorf("listed %v, want both built-ins", keys)
	}
	// One the file doesn't list is no later HOPS's: the file is refused at the preview as at the import.
	gone := strings.Replace(b, `"ref":"mdi:later"`, `"ref":"mdi:other"`, 1)
	if gone == b {
		t.Fatal("the file has no entry for mdi:later")
	}
	if _, err := ImportFilePreview(context.Background(), created(t), []byte(gone)); err == nil {
		t.Error("the preview offered a file with a built-in icon neither HOPS nor the file has")
	}
}

// The result knows which categories the pictures it added went to (A04-3, R03-1: it always said Uploads).
func TestImportKnowsWhereItsPicturesWent(t *testing.T) {
	f := newExportFixture(t)
	got := importFile(t, created(t), newPictures(t), fileBytes(t, f.export(t, ExportScope{DashboardID: "d"}).File))
	if !slices.Equal(got.Icons.Added, []string{"Folder pic", "Plex"}) || !slices.Equal(got.Icons.AddedTo, []string{"Uploads", "Mine"}) {
		t.Errorf("icons %+v, want Folder pic in Uploads and Plex in Mine", got.Icons)
	}
	if !slices.Equal(got.Backgrounds.Added, []string{"Sea"}) || len(got.Backgrounds.AddedTo) != 0 {
		t.Errorf("backgrounds %+v, want Sea added in Uploads alone", got.Backgrounds)
	}
}

// The same file imported twice, with an icon as an upload no longer keeps it (a big PNG, as an upgrade keeps your old
// ones): the second import makes the very icon the first one added, so it added none, and says none (area 04, doubt 1).
func TestImportASecondTimeAddsNoPictureAgain(t *testing.T) {
	ctx := context.Background()
	from, fp := created(t), newPictures(t)
	var big bytes.Buffer
	if err := png.Encode(&big, image.NewGray(image.Rect(0, 0, 300, 300))); err != nil {
		t.Fatal(err)
	}
	a, err := fp.AddIcon(ctx, from, NewPicture{AddedBy: AddedByUpload, Bytes: big.Bytes(), Name: "Big"})
	if err != nil {
		t.Fatal(err)
	}
	mustSave(t, from, &Dashboard{ID: "d", Name: "Home", Path: "/home", Tabs: []*Tab{{ID: "t", Name: "Main", Look: Look{Icon: a.Ref},
		Items: []*Item{}}}}, 0)
	e, err := ExportFile(ctx, from, fp, ExportScope{}, exportAt)
	if err != nil {
		t.Fatal(err)
	}
	db, p, file := created(t), newPictures(t), fileBytes(t, e.File)
	if got := importFile(t, db, p, file).Icons; !slices.Equal(got.Added, []string{"Big"}) {
		t.Fatalf("the first import's icons %+v, want Big added", got)
	}
	if got := importFile(t, db, p, file).Icons; len(got.Added) != 0 || !slices.Equal(got.Reused, []string{"Big"}) {
		t.Errorf("the second import's icons %+v, want Big reused and none added", got)
	}
}

// Keep both brings a dashboard in as "Home (2)": the line for a password taken out of one of its addresses names it so,
// never your other dashboard (A04-4).
func TestImportSecretsNameTheDashboardAsItIsHereNow(t *testing.T) {
	db, p := created(t), newPictures(t)
	mustSave(t, db, &Dashboard{ID: "mine", Name: "Home", Path: "/home", Tabs: []*Tab{{ID: "t", Name: "Main", Items: []*Item{}}}}, 0)
	b := []byte(`{"dashboards": [
		{"id": "home", "name": "Home", "background": {"type": "image", "value": "https://cdn.example.com/b.png?token=S"},
		 "tabs": [{"id": "t1", "name": "T", "groups": [{"id": "g2", "name": "G", "entries": [{"id": "p", "name": "Plex", "url": "https://u:S@plex.example.com"}]}]}]},
		{"id": "lab", "name": "Lab", "tabs": [{"id": "t3", "name": "T", "groups": [{"id": "g4", "name": "G", "entries": [
			{"id": "n", "name": "NAS", "url": "https://u:S@nas.example.com"}]}]}]}]}`)
	f := &exportFixture{db: db, p: p}
	got := importWith(t, f, b, ImportOptions{Choices: choose(previewOf(t, f, b), ImportKeepBoth, ImportAdd)})
	var said []string
	for _, x := range got.Secrets.Places {
		said = append(said, x.Kind+" "+x.Name+" on "+x.Dashboard)
	}
	if want := []string{"dashboard Home (2) on Home (2)", "tile Plex on Home (2)", "tile NAS on Lab"}; !slices.Equal(said, want) {
		t.Errorf("said %q, want %q", said, want)
	}
}

// A file with an empty tab, or an empty tile on a tab or in a folder (changed by hand, or damaged), is refused as a
// damaged file at the preview and at the import, never a crash (A04-5).
func TestImportRefusesAnEmptyTabOrTile(t *testing.T) {
	f := newExportFixture(t)
	for what, empty := range map[string]func(d *Dashboard){
		"a tab":              func(d *Dashboard) { d.Tabs = append(d.Tabs, nil) },
		"a tile on a tab":    func(d *Dashboard) { d.Tabs[0].Items = append(d.Tabs[0].Items, nil) },
		"a tile in a folder": func(d *Dashboard) { d.Tabs[0].Items[2].Folder.Items = append(d.Tabs[0].Items[2].Folder.Items, nil) },
	} {
		t.Run(what, func(t *testing.T) {
			file := f.export(t, ExportScope{DashboardID: "d"}).File
			empty(file.Dashboards[0])
			b := fileBytes(t, file)
			db, p := created(t), newPictures(t)
			_, err := ImportFilePreview(context.Background(), db, b)
			var r *Refused
			if !errors.As(err, &r) || r.What != importDamaged {
				t.Errorf("the preview said %v, want that the file is damaged", err)
			}
			refusedImport(t, db, p, b, importDamaged)
		})
	}
}

// 2 dashboards here whose addresses differ only by a capital: a file's dashboard at /lab is moved because of the one at
// /lab, and that is the one named, as capitals count in an address (A04-6).
func TestImportNamesTheDashboardThatHasTheAddress(t *testing.T) {
	db, p := created(t), newPictures(t)
	for _, d := range [][2]string{{"Upper", "/Lab"}, {"Lower", "/lab"}} {
		mustSave(t, db, &Dashboard{ID: d[0], Name: d[0], Path: d[1], Tabs: []*Tab{{ID: "t" + d[0], Name: "Main", Items: []*Item{}}}}, 0)
	}
	f := &exportFixture{db: db, p: p}
	b := []byte(`{"dashboards": [{"id": "lab", "name": "New", "tabs": [{"id": "t1", "name": "T", "groups": []}]}]}`)
	at := previewOf(t, f, b).Dashboards[0].AddsAs
	if at == nil || !at.PathTaken || at.PathTakenBy != "Lower" {
		t.Errorf("adds as %+v, want its address taken by Lower", at)
	}
}

// A tile left out for its address, and an away address left out, have only the line that says so: never also the one
// asking for a password to be put back in that tile, or in that away address (A04-7).
func TestImportSecretsSayNothingOfWhatIsLeftOut(t *testing.T) {
	const camera, gone = "rtsp://admin:pw@camera.example.com/stream", "rtsp://admin:pw@away.example.com/stream"
	f := newExportFixture(t)
	own := f.export(t, ExportScope{DashboardID: "d2"}).File
	m := own.Dashboards[0].Tabs[0].Items[0]
	tile := func(id, url, away string) *Item {
		return &Item{ID: id, Kind: KindLink, Name: id, Placement: &Placement{X: 4 * len(own.Dashboards[0].Tabs[0].Items)}, Link: &Link{URL: url, AwayURL: away}}
	}
	m.Link = &Link{URL: "https://u:pw@m.example.com"}
	for _, it := range []*Item{tile("Camera", camera, ""), tile("Away", "https://a.example.com", gone)} {
		own.Dashboards[0].Tabs[0].Items = append(own.Dashboards[0].Tabs[0].Items, it)
	}
	for what, b := range map[string][]byte{
		"an export of this HOPS": fileBytes(t, own),
		"HOPS 2's": []byte(`{"dashboards": [{"id": "h", "name": "H", "tabs": [{"id": "t1", "name": "T", "groups": [{"id": "g2", "name": "G", "entries": [
			{"id": "m", "name": "M", "url": "https://u:pw@m.example.com"},
			{"id": "c", "name": "Camera", "url": "` + camera + `", "iconUrl": "https://cdn.example.com/c.png?token=S"},
			{"id": "a", "name": "Away", "url": "https://a.example.com", "awayUrl": "` + gone + `"}]}]}]}]}`),
	} {
		db, p := created(t), newPictures(t)
		pv, err := ImportFilePreview(context.Background(), db, b)
		if err != nil {
			t.Fatal(err)
		}
		got := importFile(t, db, p, b)
		for when, x := range map[string]struct {
			s ImportSecrets
			a ImportAddresses
		}{"the preview": {pv.Secrets, pv.Addresses}, "the result": {got.Secrets, got.Addresses}} {
			if len(x.a.Tiles) != 1 || x.a.Tiles[0].Tile != "Camera" || len(x.a.Away) != 1 || x.a.Away[0].Tile != "Away" {
				t.Errorf("%s, %s: left out %+v, want the tile Camera and the away address of Away", what, when, x.a)
			}
			if len(x.s.Places) != 1 || x.s.Places[0].Name != "M" {
				t.Errorf("%s, %s: passwords to put back %+v, want M's only", what, when, x.s.Places)
			}
		}
	}
}

// HOPS can't read its paired computers while it previews a file with a remote script tile: said in the import's words,
// never the start-up upgrade's (A04-8).
func TestImportPreviewFailureIsInTheImportsWords(t *testing.T) {
	from := created(t)
	mustExec(t, from, `INSERT INTO helpers (id, name, secret_hash, added_at, paired_at) VALUES ('c', 'Desk', x'00', 1, 1)`)
	mustSave(t, from, &Dashboard{ID: "d", Name: "Home", Path: "/home", Tabs: []*Tab{{ID: "t", Name: "Main", Items: []*Item{
		{ID: "s", Kind: KindScript, Name: "S", Placement: &Placement{}, Script: &Script{Computer: "c", Action: "x",
			WhenClicked: "run", ShowOutput: true, SignedInOnly: true}}}}}}, 0)
	e, err := ExportFile(context.Background(), from, newPictures(t), ExportScope{}, exportAt)
	if err != nil {
		t.Fatal(err)
	}
	db := created(t)
	mustExec(t, db, `ALTER TABLE helpers RENAME TO helpers_gone`)
	_, err = ImportFilePreview(context.Background(), db, fileBytes(t, e.File))
	var f *Failure
	if !errors.As(err, &f) || f.What != importFailed {
		t.Errorf("said %v, want %q", err, importFailed)
	}
}
