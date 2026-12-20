package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// updateExport rewrites the pinned export file (testdata/export_small.json) from the code: run with
// -update-export only when the file's shape is meant to change, and read the difference before keeping it.
var updateExport = flag.Bool("update-export", false, "rewrite testdata/export_small.json")

// exportAt is the moment the tests export at: not UTC, so the file must turn it into UTC with a Z.
var exportAt = time.Date(2026, 12, 13, 15, 4, 5, 0, time.FixedZone("UTC+5", 5*3600))

// exportFixture is two dashboards and the icons, backgrounds and categories around them:
//   - "Home" (d) uses the built-in mdi:home (renamed "House" and moved to the category "Mine"), mdi:plex, the icon
//     of yours "Plex" (in "Mine"), the background preset network-grid.jpg and the background of yours "Sea";
//   - "Mine" (an icon category of yours) has the icon of yours "Folder pic" (in Uploads), used by no dashboard;
//   - "Media" (d2) uses the icon of yours "Films";
//   - "Unused" (an icon of yours), "Spare" (an icon category of yours) and "Hills" (a background of yours) are
//     used by nothing.
type exportFixture struct {
	db                     *sql.DB
	p                      *Pictures
	plex, folderPic, films *Added
	unused, sea, hills     *Added
	mine, spare            *CategoryAdded
}

func newExportFixture(t *testing.T) *exportFixture {
	t.Helper()
	ctx := context.Background()
	f := &exportFixture{db: created(t), p: newPictures(t)}
	icon := func(name, category string) *Added {
		a, err := f.p.AddIcon(ctx, f.db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("icon " + name), Name: name, Category: category})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	background := func(name string) *Added {
		a, err := f.p.AddBackground(ctx, f.db, NewPicture{AddedBy: AddedByUpload, Bytes: jpegBytes("background " + name), Name: name})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	category := func(name, icon string) *CategoryAdded {
		c, err := AddCategory(ctx, f.db, IconCategories, name, icon)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	f.folderPic = icon("Folder pic", "")
	f.mine = category("Mine", f.folderPic.Ref)
	f.spare = category("Spare", "mdi:star")
	f.plex = icon("Plex", f.mine.Ref)
	f.films = icon("Films", "")
	f.unused = icon("Unused", "")
	f.sea = background("Sea")
	f.hills = background("Hills")

	d := sample()
	d.Tabs[0].Items[0].Icon = f.plex.Ref
	d.Tabs[0].Items[1].Icon = "mdi:plex"
	d.Background.Images = []string{"preset:network-grid.jpg", f.sea.Ref}
	mustSave(t, f.db, d, 0)
	if err := EditEntry(ctx, f.db, "icons", "mdi:home", EntryEdit{Name: "House", Category: f.mine.Ref}, 1); err != nil {
		t.Fatal(err)
	}
	d2 := &Dashboard{ID: "d2", Name: "Media", Path: "/media", Tabs: []*Tab{{ID: "t3", Name: "Films", Items: []*Item{
		{ID: "m", Kind: KindLink, Name: "M", Placement: &Placement{X: 0, Y: 0}, Look: Look{Icon: f.films.Ref},
			Link: &Link{URL: "https://m.example.com"}},
	}}}}
	mustSave(t, f.db, d2, 0)
	return f
}

func (f *exportFixture) export(t *testing.T, scope ExportScope) *Exported {
	t.Helper()
	got, err := ExportFile(context.Background(), f.db, f.p, scope, exportAt)
	if err != nil {
		t.Fatalf("ExportFile: %v", err)
	}
	return got
}

func entryRefs(es []ExportEntry) []string {
	out := []string{}
	for _, e := range es {
		out = append(out, e.Ref)
	}
	return out
}

func categoryRefs(cs []ExportCategory) []string {
	out := []string{}
	for _, c := range cs {
		out = append(out, c.Ref)
	}
	return out
}

func dashboardIDs(ds []*Dashboard) []string {
	out := []string{}
	for _, d := range ds {
		out = append(out, d.ID)
	}
	return out
}

func entryNamed(t *testing.T, es []ExportEntry, ref string) ExportEntry {
	t.Helper()
	for _, e := range es {
		if e.Ref == ref {
			return e
		}
	}
	t.Fatalf("no entry %q in %v", ref, entryRefs(es))
	return ExportEntry{}
}

// One dashboard: the file's exact JSON is pinned (testdata/export_small.json), so the import (step b3) is built
// against this very file and a change to the shape shows up here.
func TestExportOneDashboardPinned(t *testing.T) {
	f := newExportFixture(t)
	got := f.export(t, ExportScope{DashboardID: "d"})
	if len(got.Missing) != 0 {
		t.Fatalf("missing pictures in a whole data folder: %+v", got.Missing)
	}
	b, err := json.MarshalIndent(got.File, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, '\n')
	path := filepath.Join("testdata", "export_small.json")
	if *updateExport {
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the pinned file (run once with -update-export to write it): %v", err)
	}
	if !bytes.Equal(b, want) {
		t.Fatalf("the export of one dashboard isn't the pinned file %s:\n got %s", path, b)
	}
	// The top level is the file's markers and its content, no others (HOPS 2.2.1 takes any JSON with a top-level
	// "dashboards" as its own); the content is exactly the design's lists (§4.4).
	keysOf := func(raw []byte) []string {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		var keys []string
		for k := range m {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		return keys
	}
	if keys, want := keysOf(b), []string{"content", "exportedAt", "format", "version"}; !slices.Equal(keys, want) {
		t.Fatalf("top-level keys %v, want %v", keys, want)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(b, &top); err != nil {
		t.Fatal(err)
	}
	wantKeys := []string{"backgroundCategories", "backgrounds", "dashboards", "iconCategories", "icons", "pictures"}
	if keys := keysOf(top["content"]); !slices.Equal(keys, wantKeys) {
		t.Fatalf("content keys %v, want %v", keys, wantKeys)
	}
	if got.File.Format != "hops" || got.File.Version != ExportVersion || ExportVersion != 1 {
		t.Fatalf("format %q version %d", got.File.Format, got.File.Version)
	}
	if ids := dashboardIDs(got.File.Dashboards); !slices.Equal(ids, []string{"d"}) {
		t.Fatalf("dashboards %v, want only d", ids)
	}
}

// Every dashboard, in their order, with the entries any of them uses.
func TestExportAllDashboards(t *testing.T) {
	f := newExportFixture(t)
	got := f.export(t, ExportScope{})
	if ids := dashboardIDs(got.File.Dashboards); !slices.Equal(ids, []string{"d", "d2"}) {
		t.Fatalf("dashboards %v, want d, d2", ids)
	}
	refs := entryRefs(got.File.Icons)
	if !slices.Contains(refs, f.films.Ref) || !slices.Contains(refs, f.plex.Ref) {
		t.Fatalf("icons %v: want both dashboards' icons of yours", refs)
	}
	one := f.export(t, ExportScope{DashboardID: "d"})
	if slices.Contains(entryRefs(one.File.Icons), f.films.Ref) {
		t.Fatal("the export of Home carries Media's icon Films")
	}
	// Each dashboard is its whole tree, as a read gives it.
	tree, err := Assemble(context.Background(), f.db, "d2")
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(tree.Dashboard)
	e, _ := json.Marshal(got.File.Dashboards[1])
	if string(a) != string(e) {
		t.Fatalf("the exported Media isn't its tree:\n got %s\nwant %s", e, a)
	}
}

// Only the entries the exported dashboards use go in, with the categories those entries (and those categories'
// icons) are in; nothing else of the lists.
func TestExportOnlyUsedEntriesAndCategories(t *testing.T) {
	f := newExportFixture(t)
	got := f.export(t, ExportScope{DashboardID: "d"})
	wantIcons := []string{"mdi:home", "mdi:plex", f.folderPic.Ref, f.plex.Ref}
	slices.Sort(wantIcons)
	if refs := entryRefs(got.File.Icons); !slices.Equal(refs, wantIcons) {
		t.Fatalf("icons %v, want %v (Folder pic is Mine's icon; Unused and Films aren't used)", refs, wantIcons)
	}
	if refs := entryRefs(got.File.Backgrounds); !slices.Equal(refs, []string{"preset:network-grid.jpg", "preset:tech-lines.jpg", f.sea.Ref}) {
		t.Fatalf("backgrounds %v, want the 2 presets (the slideshow's and the folder's) and Sea (not Hills)", refs)
	}
	if refs := categoryRefs(got.File.IconCategories); !slices.Equal(refs, []string{"uploads", f.mine.Ref}) {
		t.Fatalf("icon categories %v, want Uploads (Folder pic's) and Mine (not Spare)", refs)
	}
	if refs := categoryRefs(got.File.BackgroundCategories); !slices.Equal(refs, []string{"uploaded"}) {
		t.Fatalf("background categories %v, want Uploads (Sea's)", refs)
	}
	plex := entryNamed(t, got.File.Icons, f.plex.Ref)
	if plex.Name != "Plex" || plex.Category != f.mine.Ref {
		t.Fatalf("Plex = %+v, want its name and its category Mine", plex)
	}
	home := entryNamed(t, got.File.Icons, "mdi:home")
	if home.Name != "House" || home.Category != f.mine.Ref {
		t.Fatalf("mdi:home = %+v, want the name and category the admin gave it", home)
	}
	for _, c := range got.File.IconCategories {
		if c.Ref == f.mine.Ref && (c.Name != "Mine" || c.Icon != f.folderPic.Ref) {
			t.Fatalf("Mine = %+v, want its name and its icon", c)
		}
	}
	for _, d := range got.File.Dashboards {
		d.Walk(func(_ *Tab, _ []*Item, it *Item) {
			if it.Icon != "" && it.Icon != "none" && !slices.Contains(wantIcons, it.Icon) {
				t.Errorf("the tile %q points at %q, which the file doesn't carry", it.Name, it.Icon)
			}
		})
	}
}

// A built-in is written by its key only: no picture, no bytes (decision 17).
func TestExportBuiltInsByKeyOnly(t *testing.T) {
	f := newExportFixture(t)
	got := f.export(t, ExportScope{DashboardID: "d"})
	for _, list := range [][]ExportEntry{got.File.Icons, got.File.Backgrounds} {
		for _, e := range list {
			if _, mine := ParseYours(e.Ref); mine {
				continue
			}
			if e.Picture != "" || e.MediaType != "" {
				t.Fatalf("the built-in %q carries a picture: %+v", e.Ref, e)
			}
		}
	}
	if len(got.File.Pictures) != 3 {
		t.Fatalf("%d pictures in the file, want 3 (Plex, Folder pic, Sea): %v", len(got.File.Pictures), pictureKeys(got.File.Pictures))
	}
}

func pictureKeys(m map[string]ExportPicture) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// Each picture of yours is in the file once, by its fingerprint, as its bytes in base64.
func TestExportUploadedBytesBySHA(t *testing.T) {
	f := newExportFixture(t)
	got := f.export(t, ExportScope{DashboardID: "d"})
	for ref, b := range map[string][]byte{f.plex.Ref: pngBytes("icon Plex"), f.folderPic.Ref: pngBytes("icon Folder pic")} {
		e := entryNamed(t, got.File.Icons, ref)
		if e.Picture != fingerprint(b) || e.MediaType != "image/png" {
			t.Fatalf("%s = %+v, want picture %s, image/png", ref, e, fingerprint(b))
		}
		raw, err := base64.StdEncoding.DecodeString(base64Of(t, got.File.Pictures[e.Picture]))
		if err != nil || !bytes.Equal(raw, b) {
			t.Fatalf("%s's bytes in the file aren't its picture (%v)", ref, err)
		}
	}
	sea := entryNamed(t, got.File.Backgrounds, f.sea.Ref)
	raw, _ := base64.StdEncoding.DecodeString(base64Of(t, got.File.Pictures[sea.Picture]))
	if sea.MediaType != "image/jpeg" || !bytes.Equal(raw, jpegBytes("background Sea")) {
		t.Fatalf("Sea = %+v, its bytes aren't its picture", sea)
	}
}

// A picture whose file is gone, or holds other bytes, is never dropped quietly: its entry stays, its bytes aren't
// in the file, and it is in the Missing list with why.
func TestExportMissingPicturesListed(t *testing.T) {
	f := newExportFixture(t)
	plexSHA, seaSHA := fingerprint(pngBytes("icon Plex")), fingerprint(jpegBytes("background Sea"))
	if err := os.Remove(f.p.path(plexSHA, "image/png")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.p.path(seaSHA, "image/jpeg"), jpegBytes("something else"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := f.export(t, ExportScope{DashboardID: "d"})
	want := []MissingPicture{
		{List: "backgrounds", Ref: f.sea.Ref, Name: "Sea", Picture: seaSHA, Reason: MissingChanged},
		{List: "icons", Ref: f.plex.Ref, Name: "Plex", Picture: plexSHA, Reason: MissingGone},
	}
	if !slices.Equal(got.Missing, want) {
		t.Fatalf("missing = %+v\nwant %+v", got.Missing, want)
	}
	if _, has := got.File.Pictures[plexSHA]; has {
		t.Fatal("the file carries bytes for Plex, whose file is gone")
	}
	if _, has := got.File.Pictures[seaSHA]; has {
		t.Fatal("the file carries the wrong bytes for Sea")
	}
	if entryNamed(t, got.File.Icons, f.plex.Ref).Picture != plexSHA {
		t.Fatal("Plex's entry lost its picture's fingerprint")
	}
	if _, has := got.File.Pictures[fingerprint(pngBytes("icon Folder pic"))]; !has {
		t.Fatal("a sound picture went missing with the others")
	}
	for _, m := range got.Missing {
		plainWords(t, m.Reason)
	}
}

// exportedAt is UTC, marked with a Z (tenet 13), whatever zone the moment came in.
func TestExportedAtUTCZ(t *testing.T) {
	f := newExportFixture(t)
	got := f.export(t, ExportScope{})
	if got.File.ExportedAt != "2026-12-13T10:04:05Z" {
		t.Fatalf("exportedAt %q, want 2026-12-13T10:04:05Z", got.File.ExportedAt)
	}
}

// A dashboard that isn't there gives a clear error, not an empty file.
func TestExportUnknownDashboard(t *testing.T) {
	f := newExportFixture(t)
	got, err := ExportFile(context.Background(), f.db, f.p, ExportScope{DashboardID: "nope"}, exportAt)
	if got != nil || !errors.Is(err, ErrNoDashboard) {
		t.Fatalf("got %v, %v; want ErrNoDashboard", got, err)
	}
	var fl *Failure
	if !errors.As(err, &fl) || !strings.Contains(fl.Plain(), "couldn't export the dashboard") {
		t.Fatalf("the error doesn't say plainly what couldn't be done: %v", err)
	}
	plainWords(t, fl.Plain())
}

// base64Of is the text the file holds for p.
func base64Of(t *testing.T, p ExportPicture) string {
	t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s
}
