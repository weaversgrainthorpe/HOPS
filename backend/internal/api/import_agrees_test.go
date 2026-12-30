package api

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The import's words name the true place, dashboard and tile (whole-code check, area 04).

// An icon that can't come in, on a tab or note with an icon background or icon opacity: its line says those went too
// (A04-1), whatever the reason, and only then.
func TestImportLostIconLineSaysItsLookWentToo(t *testing.T) {
	const went = " A tab or note that used it also lost any icon background or icon opacity it had: choose that again when you choose its icon."
	for what, m := range map[string]store.ImportMissing{
		"not in the file": {List: "icons", Name: "Plex", Uses: 1},
		"refused":         {List: "icons", Name: "Plex", Uses: 1, Refusal: "it isn't a picture HOPS can read"},
		"a newer HOPS's":  {List: "icons", Name: "Plex", Uses: 1, Key: "mdi:new"},
	} {
		without, _ := importMissingLines([]store.ImportMissing{m})
		m.LookLost = true
		with, _ := importMissingLines([]store.ImportMissing{m})
		if len(with) != 1 || len(without) != 1 || with[0] != without[0]+went || strings.Contains(without[0], "icon background") {
			t.Errorf("%s: %q, and with its look lost %q", what, without, with)
		}
	}
}

// The pictures an import added are said to be in Uploads only when every one of that kind is; else their categories are
// named (A04-3, R03-1).
func TestImportSaysWhereItsPicturesWent(t *testing.T) {
	in := func(to []string, names ...string) store.ImportedNames {
		return store.ImportedNames{Added: names, AddedTo: to}
	}
	for _, tc := range []struct {
		icons, backgrounds store.ImportedNames
		want               string
	}{
		{in(nil), in([]string{"Holidays"}, "Beach"), `The import also added 1 picture from the file: 1 background, to the ` +
			`category "Holidays" in Settings › Backgrounds`},
		{in([]string{"Uploads", "Mine"}, "Plex", "Films"), in(nil, "Sea"), `The import also added 3 pictures from the file: ` +
			`2 icons, to the categories "Uploads" and "Mine" in Settings › Icons, and 1 background, to Uploads in Settings › Backgrounds`},
		{in(nil), in(nil), ""},
	} {
		if got := picturesAddedWords(tc.icons, tc.backgrounds); got != tc.want {
			t.Errorf("said %q, want %q", got, tc.want)
		}
	}
	for _, tc := range []struct {
		icons, backgrounds []string
		want               string
	}{
		{nil, []string{"Holidays"}, `The import also added 1 new category: "Holidays" in Settings › Backgrounds`},
		{[]string{"Mine", "Lab"}, []string{"Holidays"}, `The import also added 3 new categories: "Mine" and "Lab" in Settings › Icons, ` +
			`and "Holidays" in Settings › Backgrounds`},
		{nil, nil, ""},
	} {
		if got := categoriesAddedWords(tc.icons, tc.backgrounds); got != tc.want {
			t.Errorf("said %q, want %q", got, tc.want)
		}
	}
}

// Through the import's own route: a background in a category of yours, "Holidays", goes to a HOPS without that category;
// the result says it is there, and that the category is new (R03-1: it said Uploads, and nothing of the category).
func TestImportResultNamesTheNewCategoryItsBackgroundWentTo(t *testing.T) {
	from, h, _ := tablesInstall(t, "v2_basic.v31.json")
	cat, err := store.AddCategory(t.Context(), from.storeDB, store.BackgroundCategories, "Holidays", "")
	if err != nil {
		t.Fatal(err)
	}
	pic, err := from.pictureStore().AddBackground(t.Context(), from.storeDB, store.NewPicture{AddedBy: store.AddedByUpload,
		Bytes: distinctPNG(t, 1), Name: "Beach", Category: cat.Ref})
	if err != nil {
		t.Fatal(err)
	}
	session := newClient(t, h)
	tree, err := store.Assemble(t.Context(), from.storeDB, "d1")
	if err != nil {
		t.Fatal(err)
	}
	tree.Dashboard.Background = &store.Background{Kind: store.BackgroundPicture, Picture: pic.Ref}
	if _, err := store.SaveDashboard(t.Context(), from.storeDB, tree.Dashboard, tree.Dashboard.Revision); err != nil {
		t.Fatal(err)
	}
	file := tablesExportWith(t, session, func(map[string]any) {})

	_, other, _ := tablesInstall(t, "v2_basic.v31.json")
	resp := importWith(t, newClient(t, other), file)
	const want = `The import also added 1 picture from the file: 1 background, to the category "Holidays" in Settings › Backgrounds. ` +
		`The import also added 1 new category: "Holidays" in Settings › Backgrounds.`
	if msg, _ := resp["message"].(string); !strings.Contains(msg, want) {
		t.Errorf("the result says %q, want %q", msg, want)
	}
}
