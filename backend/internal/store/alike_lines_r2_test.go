package store

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Review review-3.6c-list-fixes.md M1 (brief, list fix round 2): lines that read the same are "each of the N tiles"
// ONLY when they are about different things (different ids). Two lines about ONE thing become one line about that
// thing that says the count in the reader's words; never "each of the 2 tiles" when there is one tile.

// upgradeWithDoc upgrades a 3.1.0 install whose document is the basic fixture as edit changed it.
func upgradeWithDoc(t *testing.T, edit func(doc configdoc.Obj)) *oldInst {
	t.Helper()
	testClock(t)
	doc := rawFixture(t, "configdoc/testdata/v2_basic.v31.json")
	edit(doc)
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	in := oldInstall(t, "v3.1.0", "")
	if _, err := in.db.Exec(`INSERT INTO config (id, data) VALUES (1, ?)`, string(raw)); err != nil {
		t.Fatal(err)
	}
	in.mustUpgrade()
	return in
}

// tileOf is the basic fixture's tile id on its first tab's first folder.
func tileOf(t *testing.T, doc configdoc.Obj, id string) configdoc.Obj {
	t.Helper()
	tab := doc["dashboards"].([]any)[0].(configdoc.Obj)["tabs"].([]any)[0].(configdoc.Obj)
	folder := tab["root"].(configdoc.Obj)["children"].([]any)[0].(configdoc.Obj)
	for _, k := range folder["content"].(configdoc.Obj)["children"].([]any) {
		if n := k.(configdoc.Obj); n["id"] == id {
			return n
		}
	}
	t.Fatalf("no tile %s", id)
	return nil
}

// noOtherUnknown takes out the basic fixture's own settings HOPS doesn't know, but those of its tiles, so the lines of
// the tiles in a test aren't grouped with them (Task 5.B1b, S1).
func noOtherUnknown(doc configdoc.Obj) {
	dash := doc["dashboards"].([]any)[0].(configdoc.Obj)
	delete(dash, "futureKey")
	delete(dash, "slug")
	tab := dash["tabs"].([]any)[0].(configdoc.Obj)
	delete(tab["root"].(configdoc.Obj)["children"].([]any)[0].(configdoc.Obj), "extra")
}

func lineWith(t *testing.T, in *oldInst, part string) NoticeItem {
	t.Helper()
	var found []NoticeItem
	for _, it := range listingLines(t, in.db) {
		if strings.Contains(it.Words, part) {
			found = append(found, it)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d lines with %q in %q", len(found), part, listing(t, in.db))
	}
	return found[0]
}

// One tile with two settings HOPS doesn't know: one line about that tile, saying 2 settings, never "each of the 2
// tiles".
func TestTwoLinesAboutOneTileAreOneLineAboutIt(t *testing.T) {
	in := upgradeWithDoc(t, func(doc configdoc.Obj) {
		noOtherUnknown(doc)
		tileOf(t, doc, "e3")["custom2"] = 8.0 // "C" already holds "custom"
	})
	const want = `Dashboard "Home", tab "Main": the tile "C" in the folder "Full" had 2 settings saved that HOPS doesn't ` +
		`know, which nothing showed, so they weren't kept. Nothing you see has changed. Nothing to do`
	l := lineWith(t, in, `the tile "C" in the folder "Full"`)
	if l.Words != want {
		t.Fatalf("got\n%s\nwant\n%s", l.Words, want)
	}
	if l.Detail != "" {
		t.Errorf("the line carries Details (each fact is in HOPS's log instead, fix round 22): %q", l.Detail)
	}
	for _, w := range listing(t, in.db) {
		if strings.Contains(w, "each of the") {
			t.Errorf("one tile read as several: %q", w)
		}
	}
}

// Two tiles named alike, each with one setting HOPS doesn't know: "each of the 2 tiles", as before; and when one of
// them has two, the two lines are one, saying how many settings and where (Task 5.B1b, S1).
func TestLinesAboutTwoTilesNamedAlike(t *testing.T) {
	in := upgradeWithDoc(t, func(doc configdoc.Obj) {
		noOtherUnknown(doc)
		delete(tileOf(t, doc, "e3"), "custom")
		for _, id := range []string{"e1", "e2"} {
			n := tileOf(t, doc, id)
			n["name"], n["custom"] = "Same", 1.0
		}
	})
	const want = `Dashboard "Home", tab "Main": each of the 2 tiles named "Same" in the folder "Full" had a setting saved ` +
		`that HOPS doesn't know, which nothing showed, so it wasn't kept. Nothing you see has changed. Nothing to do`
	if l := lineWith(t, in, `"Same"`); l.Words != want {
		t.Fatalf("got\n%s\nwant\n%s", l.Words, want)
	}

	in = upgradeWithDoc(t, func(doc configdoc.Obj) {
		noOtherUnknown(doc)
		delete(tileOf(t, doc, "e3"), "custom")
		for _, id := range []string{"e1", "e2"} {
			n := tileOf(t, doc, id)
			n["name"], n["custom"] = "Same", 1.0
		}
		tileOf(t, doc, "e1")["custom2"] = 2.0
	})
	const both = `Tidy-up: HOPS removed 3 saved settings it doesn't know, which nothing showed. Everything looks exactly as ` +
		`before. They were on: dashboard "Home", tab "Main", folder "Full": the tiles "Same" (2 of them). Nothing to do`
	if l := lineWith(t, in, `"Same"`); l.Words != both {
		t.Fatalf("got\n%s\nwant\n%s", l.Words, both)
	}
}

// M2: lines that repeat with no thing named (one per file) say how many in the line itself, from the real producer:
// two files that aren't pictures in the old icons folder.
func TestRepeatedFileLinesSayHowMany(t *testing.T) {
	testClock(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	in.put("icons/readme.txt", []byte("a note"))
	in.put("icons/list.txt", []byte("another note"))
	in.mustUpgrade()
	const want = "HOPS's data folder: 2 files that aren't pictures in HOPS's old icons folder weren't kept. Nothing you " +
		"see has changed. Nothing to do"
	l := lineWith(t, in, "that aren't pictures in HOPS's old icons folder")
	if l.Words != want {
		t.Fatalf("got\n%s\nwant\n%s", l.Words, want)
	}
	if l.Detail != "" {
		t.Errorf("the line carries Details (each file is in HOPS's log instead, fix round 22): %q", l.Detail)
	}
}

// M2: the last-resort form (a kind with no words for several) says the count before the line's step, never after
// "Nothing to do", and never "it" beside "each".
// (Review 3.6c list r2, N2: backups with no time now have words for several. A kind with none, made up here as two
// lines about several files in one folder, shows the mechanism.)
func TestTheLastResortCountComesBeforeTheStep(t *testing.T) {
	c := Change{Kind: ChangeFileNotCarried, Field: oldBackupsDir, Count: 5, Old: "a.txt"}
	items := alikeAsOne([]Change{c, {Kind: ChangeFileNotCarried, Field: oldBackupsDir, Count: 5, Old: "b.txt"}})
	if len(items) != 1 {
		t.Fatalf("%+v", items)
	}
	w := items[0].Words
	if strings.Contains(w, "Details") || !strings.Contains(w, "This happened 2 times. Nothing to do") {
		t.Fatalf("%q", w)
	}
}

// M4: through a real HOPS 2 upgrade, the Custom CSS line says where the style sheet still is: the upgrade's own
// safety backup, as Settings › Backups names it.
func TestTheStyleSheetLineSaysWhereItIs(t *testing.T) {
	testClock(t)
	doc := rawFixture(t, "configdoc/testdata/v2_basic.json")
	doc["theme"].(configdoc.Obj)["customCss"] = "body { color: red }"
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	in := oldInstall(t, "v2.2.1", "")
	if _, err := in.db.Exec(`INSERT INTO config (id, data) VALUES (1, ?)`, string(raw)); err != nil {
		t.Fatal(err)
	}
	in.mustUpgrade()
	l := lineWith(t, in, `"Custom CSS"`)
	if !strings.Contains(l.Words, `Your style sheet is still in the backup HOPS made before the upgrade, "Before the upgrade `+
		`to 3.2.0" on Settings › Backups.`) || strings.Contains(l.Words, "color: red") {
		t.Fatalf("%q", l.Words)
	}
}
