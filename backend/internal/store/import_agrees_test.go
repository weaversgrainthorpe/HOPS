package store

import (
	"context"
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
