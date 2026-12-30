package store

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Names as the person typed them, in every message of the store: the upgrade's report, a refused save, Check database,
// an import's refusal and the lists' own (Task 9.02, A02-5). Each name was shown with code escapes ("Dad's \"Big\"
// 👨\u200d👩\u200d👧", "a\\b", "My\u00a0Lab").
func TestEveryMessageShowsANameAsItWasTyped(t *testing.T) {
	for _, name := range []string{`Dad's "Big" 👨‍👩‍👧`, `a\b`, "My\u00a0Lab"} {
		q := `"` + name + `"`
		tab := &Tab{ID: "t", Name: name}
		folder := &Item{ID: "f", Kind: KindFolder, Name: name, Folder: &Folder{Items: []*Item{
			{ID: "x", Kind: KindFolder, Name: name, Folder: &Folder{Open: true}}, {ID: "y", Kind: KindFolder, Name: name, Folder: &Folder{Open: true}}}}}
		tile := &Item{ID: "a", Kind: KindLink, Name: name, Link: &Link{URL: "https://e.example.com"}}
		dash := &Dashboard{ID: "d", Name: name, Path: "/d", Tabs: []*Tab{tab}}
		place := Place{Kind: KindLink, Dashboard: name, Tab: name, Folder: name, Name: name}
		open := &checker{}
		checkOneOpen(tab, nil, folder, open)
		overlap := &checker{}
		checkOverlaps(tab, []box{{it: tile, w: 4, h: 4}, {it: tile, w: 4, h: 4}}, overlap)
		problems := func(c *checker) string {
			var s []string
			for _, p := range c.problems {
				s = append(s, p.Where+": "+p.Rule)
			}
			return strings.Join(s, ". ")
		}
		for what, c := range map[string]struct {
			words string
			times int // how often the name is in it
		}{
			"the report's place":             {whereWords(place), 2},
			"the report's thing":             {thingWords(place), 2},
			"a place in a refusal":           {placeWords(place), 4},
			"a setting HOPS doesn't know":    {whatField(name), 1},
			"a dashboard a save refused":     {dashWhere(dash), 1},
			"a tab a save refused":           {tabWhere(tab), 1},
			"a tile a save refused":          {itemWhere(tab, folder, tile), 3},
			"two folders open":               {problems(open), 4},
			"two tiles overlapping":          {problems(overlap), 3},
			"a dashboard's address refused":  {addressRefused(dash, "/a b", "Why").Plain(), 1},
			"the upgrade's dashboard":        {rawDashWhere(configdoc.Obj{"name": name}), 1},
			"an unknown text colour":         {unknownTextColour(awkwardDoc(name)).Plain(), 3},
			"a category that is gone":        {entryCategoryGone(name), 1},
			"a computer in use":              {inUseWords(name, "uses"), 1},
			"a computer's hello":             {noProtocolWords(name), 2},
			"the same picture again":         {replaceSamePicture(iconList, name), 1},
			"another one's picture":          {replaceTakenPicture(iconList, name, name), 3},
			"an entry of the same name":      {sameNameWords(iconList, name, 1), 1},
			"entries of the same name":       {sameNameWords(iconList, name, 2), 1},
			"an icon already there":          {alreadyThere(iconList, name), 1},
			"a background already there":     {alreadyThere(backgroundList, name), 1},
			"a use":                          {Use{Dashboard: name, Place: "x"}.String(), 1},
			"an icon":                        {entryWords("icons", name), 1},
			"a background":                   {entryWords("backgrounds", name), 1},
			"a category":                     {categoryWords(IconCategories, name), 1},
			"a detector":                     {detectorWords(name), 1},
			"a scan's result":                {resultWords(name), 1},
			"a category's name already used": {categoryNameTaken(name), 1},
		} {
			if got := strings.Count(c.words, q); got != c.times {
				t.Errorf("%s: %s is in it %d times, want %d: %s", what, q, got, c.times, c.words)
			}
		}
	}
}

func awkwardDoc(name string) configdoc.Obj {
	return configdoc.Obj{"dashboards": []any{configdoc.Obj{"name": name, "tabs": []any{configdoc.Obj{"name": name,
		"root": configdoc.Obj{"children": []any{configdoc.Obj{"id": "a", "kind": "link", "name": name, "textColor": "#123456"}}}}}}}}
}

// Check database, a refused import and a dashboard that can't be shown name things the same way, read from the tables.
func TestStoredNamesAreShownAsTheyWereTyped(t *testing.T) {
	const name = `Dad's "Big" a\b`
	f := checkFixture(t)
	mustExec(t, f.db, `UPDATE dashboards SET name = ?1; UPDATE tabs SET name = ?1; UPDATE items SET name = ?1`, name)
	id := func(q string) (n int64) {
		if err := f.db.QueryRow(q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	uses, err := usesOf(bg, f.db, "icons", id(`SELECT icon_id FROM items WHERE id = 'a'`))
	if err != nil || len(uses) != 1 || !strings.Contains(uses[0].String(), `the tile "`+name+`" in the "`+name+`" tab on the dashboard "`+name+`"`) {
		t.Errorf("a use: %v, %v", uses, err)
	}
	mustExec(t, f.db, `PRAGMA foreign_keys = OFF`)
	mustExec(t, f.db, `DELETE FROM link_tiles WHERE item_id = 'c'`)
	if _, err := Assemble(bg, f.db, "d"); err == nil || !strings.Contains(err.Error(), `the dashboard "`+name+`": its tile "`+name+`" is stored`) {
		t.Errorf("a dashboard stored incomplete: %v", err)
	}
	mustExec(t, f.db, `PRAGMA ignore_check_constraints = ON`)
	mustExec(t, f.db, `UPDATE items SET tab_id = NULL, parent_folder_id = 'f', position = 99, x = NULL, y = NULL WHERE id = 'f'`)
	var all string
	for _, fd := range runCheck(f, false).Findings {
		all += fd.Text + "\n"
	}
	if !strings.Contains(all, `the folder "`+name+`" is stored inside itself`) {
		t.Errorf("a folder inside itself: %s", all)
	}
	if strings.Contains(all, `\"`) || strings.Contains(all, `\\`) {
		t.Errorf("a finding shows a name as code: %s", all)
	}
}

// Several entries of your lists named alike are still told at once when the name has a quote in it (the line's name is
// read back from the line).
func TestSeveralNamedAlikeWithAQuoteInTheName(t *testing.T) {
	c := Change{Kind: ChangeEntryFixed, Field: "user_detectors", Old: `Dad's "Big" box`, Reason: reasonIconUnknown}
	w := manyThingsWords(c, WordsFor(c), 2, true)
	if !strings.Contains(w, `each of your 2 detectors named "Dad's "Big" box" had an icon`) {
		t.Errorf("two detectors named alike: %s", w)
	}
}

// The refusals of an import's choices.
func TestImportChoiceRefusalsShowNamesAsTheyWereTyped(t *testing.T) {
	const name = `Dad's "Big" a\b`
	here := []IndexEntry{{ID: "d", Name: name, Path: "/d", Revision: 5}}
	two := []*Dashboard{{ID: "1", Name: name, Path: "/1"}, {ID: "2", Name: name, Path: "/2"}}
	for _, c := range []struct {
		here    []IndexEntry
		choices []ImportChoice
		want    string
	}{
		{here, []ImportChoice{{Do: ImportAdd}}, `a dashboard called "` + name + `" is already here`},
		{nil, []ImportChoice{{Do: ImportReplace}}, `no dashboard here is called "` + name + `" any more`},
		{here, []ImportChoice{{Do: ImportReplace, Target: "x"}}, `the dashboard called "` + name + `" here isn't`},
		{here, []ImportChoice{{Do: ImportReplace, Target: "d", Revision: 4}}, `the dashboard "` + name + `" was changed`},
		{here, []ImportChoice{{Do: "other"}}, `"other" isn't a choice HOPS knows for "` + name + `"`},
		{here, []ImportChoice{{Do: ImportReplace, Target: "d", Revision: 5}, {Do: ImportReplace, Target: "d", Revision: 5}},
			`"` + name + `" and "` + name + `" in the file would both replace "` + name + `"`},
	} {
		im := &importer{opts: ImportOptions{Choices: c.choices}}
		if _, err := im.plan(c.here, two[:len(c.choices)]); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("want %s, got %v", c.want, err)
		}
	}
}
