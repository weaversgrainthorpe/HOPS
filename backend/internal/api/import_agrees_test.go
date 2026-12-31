package api

import (
	"encoding/json"
	"slices"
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

// The preview of an export of this HOPS says what the import then leaves out (R04-1: it said that everything in the file
// comes across), and each line names it (R04-2: a later HOPS's built-in was named ""). Through the import's own route.
func TestImportPreviewListsWhatTheResultDoes(t *testing.T) {
	const (
		uses  = `. If you bring in a dashboard that uses it, the import lists where it is used and `
		uses2 = `. If you bring in a dashboard that uses one, the import lists where each is used and `
		look  = ` A tab or note that used it also lost any icon background or icon opacity it had: choose that again when you choose its icon.`
		later = `. To put it back: update this HOPS, then import the file again; or upload a picture on `
	)
	from, h, _ := tablesInstall(t, "v2_basic.v31.json")
	pics := from.pictureStore()
	beach, err := pics.AddBackground(t.Context(), from.storeDB, store.NewPicture{AddedBy: store.AddedByUpload, Bytes: distinctPNG(t, 1), Name: "Beach"})
	if err != nil {
		t.Fatal(err)
	}
	snow, err := pics.AddIcon(t.Context(), from.storeDB, store.NewPicture{AddedBy: store.AddedByUpload, Bytes: distinctPNG(t, 2), Name: "Snow"})
	if err != nil {
		t.Fatal(err)
	}
	session := newClient(t, h)
	// fileWith is the export of d1 with that background, and that icon on its first tab.
	fileWith := func(background, icon string) string {
		tree, err := store.Assemble(t.Context(), from.storeDB, "d1")
		if err != nil {
			t.Fatal(err)
		}
		half := 0.5
		tree.Dashboard.Background = &store.Background{Kind: store.BackgroundPicture, Picture: background}
		tree.Dashboard.Tabs[0].Icon, tree.Dashboard.Tabs[0].IconOpacity = icon, &half
		if _, err := store.SaveDashboard(t.Context(), from.storeDB, tree.Dashboard, tree.Dashboard.Revision); err != nil {
			t.Fatal(err)
		}
		return string(tablesExportWith(t, session, func(map[string]any) {}))
	}
	yours := fileWith(beach.Ref, snow.Ref)
	var bare map[string]any
	if err := json.Unmarshal([]byte(yours), &bare); err != nil {
		t.Fatal(err)
	}
	exportListsOf(t, bare)["pictures"] = map[string]any{}
	noPictures, _ := json.Marshal(bare)
	builtIns := fileWith("preset:network-grid.jpg", "mdi:plex")
	laterIcon := strings.ReplaceAll(builtIns, `"mdi:plex"`, `"mdi:later-one"`)
	laterBackground := strings.ReplaceAll(builtIns, `"preset:network-grid.jpg"`, `"preset:later.jpg"`)
	if laterIcon == builtIns || laterBackground == builtIns {
		t.Fatal("the file hasn't both built-ins")
	}

	for _, tc := range []struct {
		what, file      string
		preview, result []string
	}{
		{"whole", yours, nil, nil},
		{"whole, with built-ins", builtIns, nil, nil},
		{"its pictures missing", string(noPictures),
			[]string{`2 pictures the dashboards use aren't in the file: "Snow" and "Beach"` + uses2 + `what to do.`},
			[]string{`The background "Beach" wasn't in the file, so the 1 place that used it now has no background. To put it back: ` +
				`upload it again on Settings › Backgrounds, then choose it where it was used.`,
				`The icon "Snow" wasn't in the file, so the 1 place that used it now has no icon. To put it back: ` +
					`upload it again on Settings › Icons, then choose it where it was used.` + look}},
		{"a later HOPS's built-in icon", laterIcon,
			[]string{`1 built-in picture the dashboards use isn't in this version of HOPS: "later-one"` + uses + `how to choose another.`},
			[]string{`The built-in icon "later-one" isn't in this HOPS (the file was made by a newer HOPS), so the 1 place that used it ` +
				`now has no icon` + later + `Settings › Icons and choose it where it was used.` + look}},
		{"a later HOPS's built-in background", laterBackground,
			[]string{`1 built-in picture the dashboards use isn't in this version of HOPS: "later.jpg"` + uses + `how to choose another.`},
			[]string{`The built-in background "later.jpg" isn't in this HOPS (the file was made by a newer HOPS), so the 1 place that used it ` +
				`now has no background` + later + `Settings › Backgrounds and choose it where it was used.`}},
	} {
		t.Run(tc.what, func(t *testing.T) {
			_, other, _ := tablesInstall(t, "v2_basic.v31.json")
			c := newClient(t, other)
			code, prev := c.importFileWith([]byte(tc.file), map[string]string{"preview": "true"})
			if code != 200 {
				t.Fatalf("preview: %d %v", code, prev)
			}
			res := importWith(t, c, []byte(tc.file))
			if got := stringsOf(prev["notCarried"]); !slices.Equal(got, tc.preview) {
				t.Errorf("the preview leaves out %q, want %q", got, tc.preview)
			}
			if got := append(stringsOf(res["notCarried"]), stringsOf(res["notCarriedNothingToDo"])...); !slices.Equal(got, tc.result) {
				t.Errorf("the result left out %q, want %q", got, tc.result)
			}
			for what, answer := range map[string]map[string]any{"preview": prev, "result": res} {
				if b, _ := json.Marshal(answer); strings.Contains(string(b), `\"\"`) {
					t.Errorf("the %s names something \"\": %s", what, b)
				}
			}
		})
	}

	// Imported where the pictures already are, the file needn't carry them: nothing is left out, and neither says so.
	code, prev := session.importFileWith(noPictures, map[string]string{"preview": "true"})
	res := importWith(t, session, noPictures)
	if got := append(stringsOf(prev["notCarried"]), stringsOf(res["notCarried"])...); code != 200 || len(got) != 0 {
		t.Errorf("with the pictures here: %d, left out %q, want nothing", code, got)
	}
}

// An entry changed by hand so that nothing in it gives a name: its line has no empty quotes (R04-2).
func TestImportLinesOfAnEntryWithNoName(t *testing.T) {
	missing, unused := importMissingLines([]store.ImportMissing{{List: "icons", Uses: 1}, {List: "icons", Uses: 1, Key: "a/b"},
		{List: "backgrounds", Uses: 1, Refusal: "it is empty"}, {List: "backgrounds"}})
	got := slices.Concat(missing, unused, lackingPicturesLine([]string{""}), builtInLackingLine([]string{"", "later-one"}))
	want := []string{"The icon wasn't in the file, so ", "The built-in icon isn't in this HOPS ", "The background couldn't be added: it is empty.",
		"The background wasn't in the file, and nothing ", "1 picture the dashboards use isn't in the file. If you ",
		`2 built-in pictures the dashboards use aren't in this version of HOPS: "later-one". If you `}
	if len(got) != len(want) {
		t.Fatalf("lines %q, want %d", got, len(want))
	}
	for i, l := range got {
		if !strings.HasPrefix(l, want[i]) {
			t.Errorf("said %q, want it to start %q", l, want[i])
		}
	}
}
