package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Phase 3.9 b12o: import_v2_choices on the tables. A HOPS 2 file of several dashboards, through the preview and the
// per-dashboard choices: Replace keeps the dashboard here's id, address and place with the file's name and content as
// folders, Keep both is beside it under a new name and address, Skip leaves the one here alone and Add brings the new one
// in; and the one-dashboard file's Replace, Keep both and a Skip that writes nothing.

// treeOf is the dashboard here called name, as the tables hold it.
func treeOf(t *testing.T, r *Router, name string) (store.IndexEntry, *store.Dashboard) {
	t.Helper()
	index, trees, err := store.ReadAll(t.Context(), r.storeDB)
	if err != nil {
		t.Fatal(err)
	}
	for i, e := range index {
		if e.Name == name {
			return e, trees[i].Dashboard
		}
	}
	t.Fatalf("no dashboard %q here: %v", name, indexNames(t, r))
	return store.IndexEntry{}, nil
}

// assertTablesFromV2 checks d holds v2Dash's content: one tab, each group a folder (Apps open, Tools closed, as each
// was), its entries tiles inside it, the ticked status check On and the other Off.
func assertTablesFromV2(t *testing.T, label string, d *store.Dashboard) {
	t.Helper()
	if len(d.Tabs) != 1 || len(d.Tabs[0].Items) != 2 {
		t.Fatalf("%s: tabs %d, want 1 tab of 2 folders", label, len(d.Tabs))
	}
	for i, w := range []struct {
		name, shape string
		open        bool
		tiles       []string
	}{{"Apps", configdoc.ShapeConverted, true, []string{"Checked", "Plain"}}, {"Tools", configdoc.ShapeCreated, false, []string{"Tool"}}} {
		f := d.Tabs[0].Items[i]
		if f.Kind != store.KindFolder || f.Folder == nil || f.Name != w.name || f.Folder.Open != w.open || f.Placement == nil ||
			f.Folder.Shape != w.shape {
			t.Fatalf("%s: item %d = %q, want the folder %q (%s, open %v), placed", label, i, f.Name, w.name, w.shape, w.open)
		}
		var names []string
		for _, it := range f.Folder.Items {
			if it.Kind != store.KindLink || it.Link == nil || it.Placement != nil {
				t.Errorf("%s: %q in %s is not a tile of the folder", label, it.Name, w.name)
				continue
			}
			names = append(names, it.Name)
			if want := it.Name == "Checked"; it.Link.StatusCheck != want {
				t.Errorf("%s: tile %q status check %v, want %v", label, it.Name, it.Link.StatusCheck, want)
			}
		}
		if fmt.Sprint(names) != fmt.Sprint(w.tiles) {
			t.Errorf("%s: folder %s tiles %v, want %v", label, w.name, names, w.tiles)
		}
	}
}

// idsOfTree is every id of d: the dashboard's, its tabs', folders' and tiles'.
func idsOfTree(d *store.Dashboard) map[string]bool {
	out := map[string]bool{d.ID: true}
	for _, tb := range d.Tabs {
		out[tb.ID] = true
	}
	d.Walk(func(_ *store.Tab, _ []*store.Item, it *store.Item) { out[it.ID] = true })
	return out
}

func TestImport_V2FileWithChoices(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json") // "Home" at /d1
	c := newClient(t, h)
	importWith(t, c, v2File(v2Dash("s", "Second", "/second"), v2Dash("th", "Third", "/third")))
	home, _ := treeOf(t, r, "Home")
	second, secondTree := treeOf(t, r, "Second")
	third, _ := treeOf(t, r, "Third")
	secondIDs := idsOfTree(secondTree)

	// Names clash case-blind.
	file := v2File(v2Dash("v2first", "home", "/v2-first"), v2Dash("v2second", "Second", "/second"),
		v2Dash("v2third", "Third", "/v2-third"), v2Dash("media", "Media", "/media"))
	resp, clashes := previewTables(t, c, file)
	want := []string{home.ID, second.ID, third.ID, ""}
	for i, cl := range clashes {
		id, _ := cl["id"].(string)
		if id != want[i] {
			t.Errorf("preview row %d clashes with %q, want %q", i, id, want[i])
		}
	}
	if len(clashes) != 4 || strings.Contains(fmt.Sprint(resp["notCarried"]), "doesn't know") {
		t.Fatalf("preview: %v", resp)
	}

	code, out := chooseTables(t, c, file, "replace", "keep", "skip", "add")
	if code != http.StatusOK {
		t.Fatalf("import: %d %v", code, out)
	}
	if names := indexNames(t, r); len(names) != 5 {
		t.Fatalf("dashboards %v, want 5 (Home replaced as home, Second, Second (2), Third, Media)", names)
	}
	// Replace: the id, address and place here; the file's name and content; its revision raised by one.
	rep, repTree := treeOf(t, r, "home")
	if rep.ID != home.ID || rep.Path != home.Path || rep.Position != home.Position || rep.Revision != home.Revision+1 {
		t.Errorf("Replace: %+v, want the id, address, place of %+v and its revision + 1", rep, home)
	}
	assertTablesFromV2(t, "Replace", repTree)
	// Keep both: beside it, nothing shared with the Second here, not at its address.
	kept, keptTree := treeOf(t, r, "Second (2)")
	for id := range idsOfTree(keptTree) {
		if secondIDs[id] || strings.HasPrefix(id, "v2second") {
			t.Errorf("Keep both kept the id %q (the Second here's or the file's)", id)
		}
	}
	if kept.Path == second.Path {
		t.Errorf("Keep both took the Second here's address %s", kept.Path)
	}
	assertTablesFromV2(t, "Keep both", keptTree)
	// Skip: the Third here as it was.
	if now, _ := treeOf(t, r, "Third"); now != third {
		t.Errorf("Skip changed the Third here: %+v, was %+v", now, third)
	}
	// Add: the file's address.
	added, addedTree := treeOf(t, r, "Media")
	if added.Path != "/media" {
		t.Errorf("Add: at %s, want /media", added.Path)
	}
	assertTablesFromV2(t, "Add", addedTree)

	msg, _ := out["message"].(string)
	t.Logf("IMPORT result (a HOPS 2 file, each choice): %s", msg)
	wantMsg := `From a HOPS 2 export: added 1 dashboard, "Media"; replaced 1 dashboard, "home"; kept both, the new one is ` +
		`"Second (2)" (at ` + kept.Path + `, because /second is already taken by your dashboard "Second"); skipped 1 dashboard, "Third"`
	if !strings.HasPrefix(msg, wantMsg) {
		t.Errorf("message:\n got %q\nwant prefix %q", msg, wantMsg)
	}
	if strings.Contains(msg, "internal names") || strings.Contains(msg, "doesn't know") {
		t.Errorf("message: %q", msg)
	}
}

func TestImport_SingleV2DashboardWithChoices(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json") // "Home" at /d1
	c := newClient(t, h)
	home, _ := treeOf(t, r, "Home")
	file := v2File(v2Dash("solo", "Home", "/solo"))

	if code, out := chooseTables(t, c, file, "replace"); code != http.StatusOK {
		t.Fatalf("replace: %d %v", code, out)
	}
	if names := indexNames(t, r); len(names) != 1 {
		t.Fatalf("Replace added a dashboard: %v", names)
	}
	rep, repTree := treeOf(t, r, "Home")
	if rep.ID != home.ID || rep.Path != home.Path {
		t.Errorf("Replace: id %s at %s, want %s at %s", rep.ID, rep.Path, home.ID, home.Path)
	}
	assertTablesFromV2(t, "Replace", repTree)

	code, out := chooseTables(t, c, file, "keep")
	if code != http.StatusOK {
		t.Fatalf("keep: %d %v", code, out)
	}
	kept, keptTree := treeOf(t, r, "Home (2)")
	assertTablesFromV2(t, "Keep both", keptTree)
	if names := indexNames(t, r); len(names) != 2 {
		t.Fatalf("after Keep both: %v", names)
	}
	msg, _ := out["message"].(string)
	t.Logf("IMPORT result (one HOPS 2 dashboard, Keep both): %s", msg)
	if want := `From a HOPS 2 export: kept both, the new one is "Home (2)" (at ` + kept.Path + `).`; !strings.HasPrefix(msg, want) {
		t.Errorf("message:\n got %q\nwant prefix %q", msg, want)
	}

	before := tablesDump(t, db)
	code, out = chooseTables(t, c, file, "skip")
	if code != http.StatusOK || out["imported"] != float64(0) {
		t.Fatalf("skip: %d %v", code, out)
	}
	if tablesDump(t, db) != before {
		t.Error("Skip changed what is stored")
	}
}
