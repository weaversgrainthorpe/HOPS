package store

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Phase 3.9 b13a: the preview's rows are the dashboards the import brings in (the dry run's conversion), and each
// choice goes with the dashboard from its place in the file, never by its place in the conversion's order (which a
// 3.0 or 3.1 file sorts by each dashboard's order field, and 3.1's reorder changed only that field).

// docOf is a testdata file of the store's as a document, to change before it is imported.
func docOf(t *testing.T, name string) configdoc.Obj {
	t.Helper()
	var doc configdoc.Obj
	if err := json.Unmarshal(fixtureBytes(t, "store/testdata/"+name), &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func docBytes(t *testing.T, doc configdoc.Obj) []byte {
	t.Helper()
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// docDash is the document's i-th dashboard.
func docDash(doc configdoc.Obj, i int) map[string]any {
	return doc["dashboards"].([]any)[i].(map[string]any)
}

// hasTab: the dashboard id here has a tab called name.
func hasTab(t *testing.T, f *exportFixture, id, name string) bool {
	t.Helper()
	return count(t, f.db, `SELECT count(*) FROM tabs WHERE dashboard_id = ? AND name = ?`, id, name) > 0
}

// A 3.1 file whose list is [Alpha (order 1), Beta (order 0)]: Replace and Replace replace each its own dashboard,
// never refused as "isn't the one it was".
func TestImportReorderedOldFileReplacesTheRightDashboards(t *testing.T) {
	b := fixtureBytes(t, "store/testdata/import_reordered_31.json")
	f := &exportFixture{db: created(t), p: newPictures(t)}
	importWith(t, f, b, ImportOptions{})
	p := previewOf(t, f, b)
	if len(p.Dashboards) != 2 || p.Dashboards[0].Name != "Alpha" || p.Dashboards[1].Name != "Beta" {
		t.Fatalf("rows %+v, want Alpha then Beta, the file's order", p.Dashboards)
	}
	for _, r := range p.Dashboards {
		if r.Match == nil || r.Match.Name != r.Name {
			t.Fatalf("row %+v, want the match with %q here", r, r.Name)
		}
	}
	got := importWith(t, f, b, ImportOptions{Choices: choose(p, ImportReplace, ImportReplace)})
	if len(got.Dashboards) != 2 {
		t.Fatalf("result %+v, want 2 replaced", got.Dashboards)
	}
	for _, d := range got.Dashboards {
		var want string
		for _, r := range p.Dashboards {
			if r.Name == d.Usual {
				want = r.Match.ID
			}
		}
		if d.Did != ImportReplace || d.ID != want || d.Replaced != d.Usual {
			t.Errorf("%+v, want %q replaced into its own dashboard %s", d, d.Usual, want)
		}
	}
	// One replaced, the other skipped: the one replaced is the one chosen.
	p = previewOf(t, f, b)
	got = importWith(t, f, b, ImportOptions{Choices: choose(p, ImportReplace, ImportSkip)})
	if len(got.Dashboards) != 1 || got.Dashboards[0].Replaced != "Alpha" || len(got.Skipped) != 1 || got.Skipped[0] != "Beta" {
		t.Fatalf("result %+v skipped %v, want Alpha replaced, Beta skipped", got.Dashboards, got.Skipped)
	}
}

// Two dashboards of one name in a reordered 3.1 file: Replace goes to the one chosen for it, Keep both to the other.
func TestImportReorderedSameNameDashboardsKeepTheirChoices(t *testing.T) {
	doc := docOf(t, "import_reordered_31.json")
	docDash(doc, 0)["name"], docDash(doc, 1)["name"] = "Home", "Home"
	docDash(doc, 0)["tabs"].([]any)[0].(map[string]any)["name"] = "From the first"  // order 1
	docDash(doc, 1)["tabs"].([]any)[0].(map[string]any)["name"] = "From the second" // order 0
	b := docBytes(t, doc)
	f := &exportFixture{db: created(t), p: newPictures(t)}
	first := importWith(t, f, b, ImportOptions{})
	p := previewOf(t, f, b)
	if p.Dashboards[0].Match == nil || p.Dashboards[1].Match == nil || p.Dashboards[0].Match.ID != p.Dashboards[1].Match.ID {
		t.Fatalf("rows %+v, want both matching the first Home here", p.Dashboards)
	}
	target := p.Dashboards[0].Match.ID
	got := importWith(t, f, b, ImportOptions{Choices: choose(p, ImportReplace, ImportKeepBoth)})
	if !hasTab(t, f, target, "From the first") || hasTab(t, f, target, "From the second") {
		t.Fatalf("the Home replaced has the wrong dashboard's tabs (result %+v; first import %+v)", got.Dashboards, first.Dashboards)
	}
	for _, d := range got.Dashboards {
		if d.Did == ImportKeepBoth && (!hasTab(t, f, d.ID, "From the second") || hasTab(t, f, d.ID, "From the first")) {
			t.Fatalf("the copy kept beside it, %+v, isn't the file's second Home", d)
		}
	}
}

// HOPS 2's dashboards have no address of their own: the preview shows the one the import gives each (/<its id>),
// and no rename when those are free.
func TestImportPreviewOfHOPS2ShowsTheAddressTheImportGives(t *testing.T) {
	b := fixtureBytes(t, "store/testdata/import_hops2_two.json")
	f := &exportFixture{db: created(t), p: newPictures(t)}
	p := previewOf(t, f, b)
	if len(p.Dashboards) != 2 {
		t.Fatalf("rows %+v", p.Dashboards)
	}
	for i, want := range []string{"/ad1", "/bd1"} {
		if r := p.Dashboards[i]; r.Path != want || r.AddsAs != nil {
			t.Errorf("row %d %+v (adds as %+v), want at %s, kept as it is", i, r, r.AddsAs, want)
		}
	}
	got := importWith(t, f, b, ImportOptions{Choices: choose(p, ImportAdd, ImportAdd)})
	for _, d := range got.Dashboards {
		if d.Path != d.UsualPath || d.Name != d.Usual || (d.Path != "/ad1" && d.Path != "/bd1") {
			t.Errorf("imported %+v, want at its own /<id>", d)
		}
	}
}

// A HOPS 2 dashboard whose /<id> is taken here: the preview promises exactly the name and address the import gives,
// and why (the address, by the dashboard here), never the name, which was free.
func TestImportPreviewOfHOPS2PromisesTheImportsRename(t *testing.T) {
	f := &exportFixture{db: created(t), p: newPictures(t)}
	importWith(t, f, fixtureBytes(t, "store/testdata/import_hops2_two.json"), ImportOptions{})
	doc := docOf(t, "import_hops2_two.json")
	docDash(doc, 0)["name"], docDash(doc, 1)["name"] = "Gamma", "Delta"
	b := docBytes(t, doc)
	p := previewOf(t, f, b)
	want := map[string]ImportPlaced{
		"Gamma": {Name: "Gamma (2)", Path: "/ad1-2", ImportTaken: ImportTaken{PathTaken: true, PathTakenBy: "Alpha"}},
		"Delta": {Name: "Delta (2)", Path: "/bd1-2", ImportTaken: ImportTaken{PathTaken: true, PathTakenBy: "Beta"}},
	}
	for _, r := range p.Dashboards {
		if r.AddsAs == nil || *r.AddsAs != want[r.Name] {
			t.Errorf("row %+v adds as %+v, want %+v", r, r.AddsAs, want[r.Name])
		}
	}
	got := importWith(t, f, b, ImportOptions{Choices: choose(p, ImportAdd, ImportAdd)})
	for _, d := range got.Dashboards {
		w := want[d.Usual]
		if d.Name != w.Name || d.Path != w.Path || d.ImportTaken != w.ImportTaken {
			t.Errorf("imported %+v, the preview promised %+v", d, w)
		}
	}
}

// Two dashboards of one name in a reordered file, into a HOPS with none: the preview's promise for each is the
// import's, and the reason is the name another dashboard in the file has (its address was free).
func TestImportPreviewPromisesInFileClashes(t *testing.T) {
	doc := docOf(t, "import_reordered_31.json")
	docDash(doc, 0)["name"], docDash(doc, 1)["name"] = "Home", "Home"
	b := docBytes(t, doc)
	f := &exportFixture{db: created(t), p: newPictures(t)}
	p := previewOf(t, f, b)
	if p.Dashboards[0].AddsAs != nil {
		t.Fatalf("first row %+v, want kept as it is (the file's first)", p.Dashboards[0].AddsAs)
	}
	wantRow := ImportPlaced{Name: "Home (2)", Path: "/beta-2", ImportTaken: ImportTaken{NameTaken: true, NameInFile: true}}
	if a := p.Dashboards[1].AddsAs; a == nil || *a != wantRow {
		t.Fatalf("second row adds as %+v, want %+v", a, wantRow)
	}
	got := importWith(t, f, b, ImportOptions{Choices: choose(p, ImportAdd, ImportAdd)})
	for _, d := range got.Dashboards {
		switch d.UsualPath {
		case "/alpha":
			if d.Name != "Home" || d.Path != "/alpha" {
				t.Errorf("the file's first: %+v, want Home at /alpha", d)
			}
		case "/beta":
			if d.Name != wantRow.Name || d.Path != wantRow.Path || d.ImportTaken != wantRow.ImportTaken {
				t.Errorf("the file's second: %+v, the preview promised %+v", d, wantRow)
			}
		default:
			t.Errorf("unexpected %+v", d)
		}
	}
}

// A choice made for another dashboard than the one at its place is refused, nothing changed.
func TestImportChoiceForAnotherDashboardIsRefused(t *testing.T) {
	b := fixtureBytes(t, "store/testdata/import_reordered_31.json")
	f := &exportFixture{db: created(t), p: newPictures(t)}
	importWith(t, f, b, ImportOptions{})
	p := previewOf(t, f, b)
	cs := choose(p, ImportReplace, ImportReplace)
	cs[0].Name, cs[1].Name = "Beta", "Alpha"
	refusedChoice(t, f, b, ImportOptions{Choices: cs}, "the choices don't match the file's dashboards")
	cs[0].Name, cs[1].Name = "alpha ", "BETA"
	importWith(t, f, b, ImportOptions{Choices: cs}) // any case, outer spaces not counting
}

// The Auto-match count leaves out the tiles the import leaves out (a javascript: address), as the import does.
func TestImportPreviewAutoMatchCountLeavesOutWhatTheImportDoes(t *testing.T) {
	doc := docOf(t, "import_reordered_31.json")
	tiles := docDash(doc, 0)["tabs"].([]any)[0].(map[string]any)["root"].(map[string]any)["children"].([]any)[0].(map[string]any)["content"].(map[string]any)["children"].([]any)
	tiles[0].(map[string]any)["name"], tiles[0].(map[string]any)["url"] = "Plex", "javascript:alert(1)"
	tiles[1].(map[string]any)["name"] = "Plex" // http://b, kept
	b := docBytes(t, doc)
	f := &exportFixture{db: created(t), p: newPictures(t)}
	p := previewOf(t, f, b)
	if len(p.Addresses.Tiles) != 1 {
		t.Fatalf("left out %+v, want the javascript: tile", p.Addresses)
	}
	counted := 0
	for _, r := range p.Dashboards {
		counted += r.IconsMatched
	}
	got := importWith(t, f, b, ImportOptions{MatchIcons: true})
	if counted != got.IconsMatched || got.IconsMatched == 0 {
		t.Fatalf("the preview counted %d tiles for Auto-match icons, the import gave %d an icon", counted, got.IconsMatched)
	}
}

// A picture the file carries damaged, and one kept inside an address that can't be read, are named in the preview
// (the import removes both).
func TestImportPreviewNamesDamagedPictures(t *testing.T) {
	doc := docOf(t, "import_reordered_31.json")
	tiles := docDash(doc, 0)["tabs"].([]any)[0].(map[string]any)["root"].(map[string]any)["children"].([]any)[0].(map[string]any)["content"].(map[string]any)["children"].([]any)
	tiles[0].(map[string]any)["iconUrl"] = "/icons/bad.png"
	tiles[1].(map[string]any)["iconUrl"] = "data:image/png;base64,!!!!"
	b := envelope(t, doc)
	var env map[string]any
	if err := json.Unmarshal(b, &env); err != nil {
		t.Fatal(err)
	}
	env["config"].(map[string]any)["assets"] = map[string]any{"/icons/bad.png": map[string]any{"contentType": "image/png", "data": "!!!"}}
	b, _ = json.Marshal(env)
	p, err := ImportFilePreview(context.Background(), created(t), b, true)
	if err != nil {
		t.Fatal(err)
	}
	lines := DamagedPreviewLines(p.Damaged)
	want := `1 picture in the file can't be added: "bad.png". The reason: its copy in the file is damaged. ` +
		`If you bring in a dashboard that uses it, the import lists where it is used and what to do.`
	if len(lines) != 1 || lines[0] != want {
		t.Errorf("damaged lines %q, want %q", lines, want)
	}
	data := ImportPreviewLines(p.DataPictures)
	if len(data) != 1 || !strings.Contains(data[0], `the tile "B"`) || !strings.Contains(data[0], "kept inside the file that can't be read") ||
		!strings.Contains(data[0], "If you bring in its dashboard, the import removes it") {
		t.Errorf("picture inside an address: %q", data)
	}
	for _, l := range append(lines, data...) {
		plainWords(t, l)
	}
}
