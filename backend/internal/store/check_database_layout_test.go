package store

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
)

// Task 4.1, item 2: the layout rules the tables can't hold, found by Check database with the save's own rules, each
// finding placed at its tile or folder (dashboard › tab › folders, by their names) and saying what it does to the
// dashboard and what to do. Each problem is made the way it can really happen: an outside edit of the database.

// nestedFixture is checkFixture with a second dashboard, "Lab", whose "Rack" tab holds the folder "Outer", which holds
// the folder "Inner", which holds the tile "Pi".
func nestedFixture(t *testing.T) *backupFixture {
	t.Helper()
	f := checkFixture(t)
	d := &Dashboard{ID: "lab", Name: "Lab", Path: "/lab", NewItemSize: "small",
		Tabs: []*Tab{{ID: "rack", Name: "Rack", Items: []*Item{
			{ID: "outer", Kind: KindFolder, Name: "Outer", Placement: &Placement{X: 0, Y: 0, W: 20, H: 20},
				Folder: &Folder{Open: true, ShowTitle: true, Items: []*Item{
					{ID: "inner", Kind: KindFolder, Name: "Inner", Folder: &Folder{ShowTitle: true, Items: []*Item{
						{ID: "pi", Kind: KindLink, Name: "Pi", Link: &Link{URL: "https://pi.example.com"}},
					}}},
				}}},
		}}}}
	if _, err := SaveDashboard(bg, f.db, d, 0); err != nil {
		t.Fatalf("SaveDashboard: %v", err)
	}
	return f
}

// findingNamed is the one finding placed at the thing named name (fails the test when there isn't exactly one).
func findingNamed(t *testing.T, res dbcheck.CheckResult, name string) (dbcheck.CheckFinding, UsePlace) {
	t.Helper()
	var got []dbcheck.CheckFinding
	for _, fd := range res.Findings {
		if p, ok := fd.Place.(UsePlace); ok && p.Name == name {
			got = append(got, fd)
		}
	}
	if len(got) != 1 {
		t.Fatalf("%d findings placed at %q, want 1; all: %+v", len(got), name, res.Findings)
	}
	return got[0], got[0].Place.(UsePlace)
}

func wantWords(t *testing.T, text string, want ...string) {
	t.Helper()
	// "on its row": a backup's row in the list on Settings › Backups, the page's own word (brokenLinkText's too), not
	// a database's row, which plainWords refuses.
	plainWords(t, strings.ReplaceAll(text, " on its row", ""))
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("%q doesn't say %q", text, w)
		}
	}
	if strings.Contains(text, "reload the page") {
		t.Errorf("%q tells the reader to reload the page: an editor's words, not Check database's", text)
	}
}

// restoreWords is the what-to-do of a problem only a restore puts right.
var restoreWords = "restore a backup made before this check: on Settings › Backups, click " + dbcheck.RestoreButton + " on its row"

func TestCheckDatabasePlacesAnOverlapAtItsTileAndSaysSaveIsRefused(t *testing.T) {
	f := checkFixture(t)
	mustExec(t, f.db, `UPDATE items SET x = 8 WHERE id = 'a'`) // Router onto the folder Media
	res := runCheck(f, false)
	fd, p := findingNamed(t, res, "Router")
	if p.Kind != UseTile || p.Dashboard != "Home" || p.Tab != "One" || len(p.Folders) != 0 || fd.Kind != dbcheck.FindingData {
		t.Fatalf("place %+v kind %q: want the Router tile on Home › One", p, fd.Kind)
	}
	wantWords(t, fd.Text, `The tile "Router" on the "One" tab: it overlaps the folder "Media"; move one of them.`,
		"Until it is put right, HOPS can't save a change to this dashboard.")
}

func TestCheckDatabaseSaysATabLevelFolderWithNoOpenBoxNeedsARestore(t *testing.T) {
	f := checkFixture(t)
	mustExec(t, f.db, `UPDATE folders SET open_w = NULL, open_h = NULL WHERE item_id = 'f'`)
	res := runCheck(f, false)
	fd, p := findingNamed(t, res, "Media")
	if p.Kind != UseFolder || p.Dashboard != "Home" || p.Tab != "One" {
		t.Fatalf("place %+v: want the Media folder on Home › One", p)
	}
	wantWords(t, fd.Text, `The folder "Media" on the "One" tab: a folder on a tab needs its open size.`,
		"Until it is put right, HOPS can't save a change to this dashboard.", "To put it right, "+restoreWords+".")
}

func TestCheckDatabaseFindsATabLevelItemPastTheEdge(t *testing.T) {
	f := checkFixture(t)
	mustExec(t, f.db, `UPDATE folders SET open_w = 45 WHERE item_id = 'f'`) // at x 8: past the 48 columns
	res := runCheck(f, false)
	fd, _ := findingNamed(t, res, "Media")
	wantWords(t, fd.Text, "it sticks out past the edge of the tab; move it in, or make it smaller.",
		"Until it is put right, HOPS can't save a change to this dashboard.")
}

func TestCheckDatabaseFindsTwoOpenFoldersInsideOneFolder(t *testing.T) {
	f := nestedFixture(t)
	mustExec(t, f.db, `UPDATE folders SET open = 1 WHERE item_id = 'inner'`)
	mustExec(t, f.db, `INSERT INTO items (id, kind, parent_folder_id, position, name) VALUES ('second', 'folder', 'outer', 1, 'Second')`)
	mustExec(t, f.db, `INSERT INTO folders (item_id, open, show_title) VALUES ('second', 1, 1)`)
	res := runCheck(f, false)
	fd, p := findingNamed(t, res, "Outer")
	if p.Kind != UseFolder || p.Dashboard != "Lab" || p.Tab != "Rack" {
		t.Fatalf("place %+v: want the Outer folder on Lab › Rack", p)
	}
	wantWords(t, fd.Text, `more than one folder is open inside it ("Inner" and "Second"); only one can be open, so close one.`)
}

// A box stored on an item inside a folder (a folder's open box, a note's width) is one HOPS doesn't use: found, said
// as doing nothing, and gone at the next save of the dashboard.
func TestCheckDatabaseFindsABoxStoredOnAnItemInsideAFolderAndTheNextSaveRemovesIt(t *testing.T) {
	f := nestedFixture(t)
	mustExec(t, f.db, `UPDATE folders SET open_w = 4, open_h = 4 WHERE item_id = 'inner'`)
	mustExec(t, f.db, `UPDATE note_tiles SET wide_w = 6, wide_h = 2 WHERE item_id = 'n'`)
	res := runCheck(f, false)
	if res.Outcome != dbcheck.CheckProblems || res.Count != 2 {
		t.Fatalf("outcome %q, %d findings %+v: want 2 problems", res.Outcome, res.Count, res.Findings)
	}
	fd, p := findingNamed(t, res, "Inner")
	if p.Kind != UseFolder || p.Dashboard != "Lab" || p.Tab != "Rack" || strings.Join(p.Folders, "/") != "Outer" {
		t.Fatalf("place %+v: want the Inner folder in Outer on Lab › Rack", p)
	}
	wantWords(t, fd.Text, "This folder is inside another folder, but HOPS has an open size stored for it, which only a "+
		"folder on a tab has.", "HOPS doesn't use it, so nothing you see is affected", "The next save of this dashboard removes it.",
		"Nothing to do.")
	fd, p = findingNamed(t, res, "N")
	if p.Kind != UseTile || p.Dashboard != "Home" || strings.Join(p.Folders, "/") != "Media" {
		t.Fatalf("place %+v: want the note N in Media on Home › One", p)
	}
	wantWords(t, fd.Text, "This note is inside a folder, but HOPS has a width of its own stored for it, which only a note on "+
		"a tab has.", "The next save of this dashboard removes it.")

	for _, id := range []string{"lab", "d"} {
		tree, err := Assemble(bg, f.db, id)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := SaveDashboard(bg, f.db, tree.Dashboard, tree.Dashboard.Revision); err != nil {
			t.Fatalf("saving %s unchanged: %v", id, err)
		}
	}
	if res := runCheck(f, false); res.Outcome != dbcheck.CheckOK {
		t.Fatalf("after a save: outcome %q, findings %+v; want no problems", res.Outcome, res.Findings)
	}
}

// Every item whose kind row is missing is listed with its place, and the rest of the dashboard is still checked.
func TestCheckDatabaseListsEveryItemStoredIncompleteAndChecksTheRest(t *testing.T) {
	f := checkFixture(t)
	mustExec(t, f.db, `DELETE FROM link_tiles WHERE item_id = 'c'`)
	mustExec(t, f.db, `DELETE FROM note_tiles WHERE item_id = 'n'`)
	mustExec(t, f.db, `UPDATE link_tiles SET url = NULL WHERE item_id = 'a'`)
	res := runCheck(f, false)
	if res.Outcome != dbcheck.CheckProblems || len(res.Unchecked) != 0 || res.Count != 3 {
		t.Fatalf("outcome %q, unchecked %v, %d findings %+v: want 3 problems", res.Outcome, res.Unchecked, res.Count, res.Findings)
	}
	for _, name := range []string{"Films", "N"} {
		fd, p := findingNamed(t, res, name)
		if p.Dashboard != "Home" || p.Tab != "One" || strings.Join(p.Folders, "/") != "Media" {
			t.Fatalf("place %+v: want %s in Media on Home › One", p, name)
		}
		wantWords(t, fd.Text, "is stored incomplete, so HOPS can't show the dashboard \"Home\" or save a change to it.",
			"To put it right, "+restoreWords+".")
	}
	fd, _ := findingNamed(t, res, "Router")
	wantWords(t, fd.Text, "has no address")
}

// A folder inside itself (directly, or through another folder) names the folders in the loop; the check ends. The
// layout refuses a folder that is its own parent (layout review #1), so only a database written with its rules off
// can hold one: planted so here.
func TestCheckDatabaseNamesTheFoldersOfALoop(t *testing.T) {
	f := nestedFixture(t)
	mustExec(t, f.db, `PRAGMA foreign_keys = OFF`)
	mustExec(t, f.db, `UPDATE items SET tab_id = NULL, x = NULL, y = NULL, parent_folder_id = 'inner', position = 9 WHERE id = 'outer'`)
	mustExec(t, f.db, `PRAGMA ignore_check_constraints = ON`)
	mustExec(t, f.db, `UPDATE items SET tab_id = NULL, x = NULL, y = NULL, parent_folder_id = 'f', position = 99 WHERE id = 'f'`)
	mustExec(t, f.db, `PRAGMA ignore_check_constraints = OFF`)
	mustExec(t, f.db, `PRAGMA foreign_keys = ON`)
	res := runCheck(f, false)
	var loop string
	for _, fd := range res.Findings {
		if strings.Contains(fd.Text, "on no dashboard") {
			if loop != "" {
				t.Fatalf("two loop findings: %+v", res.Findings)
			}
			loop = fd.Text
		}
	}
	wantWords(t, loop, "6 tiles and folders HOPS keeps are on no dashboard", `the folder "Media" is stored inside itself`,
		`the folders "Inner" and "Outer" are stored inside each other`, "HOPS can't show them", restoreWords)
}

// A healthy HOPS: no layout finding on either dashboard.
func TestCheckDatabaseOnSoundNestedFoldersFindsNothing(t *testing.T) {
	f := nestedFixture(t)
	if res := runCheck(f, true); res.Outcome != dbcheck.CheckOK || res.Count != 0 {
		t.Fatalf("outcome %q, findings %+v", res.Outcome, res.Findings)
	}
}
