package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Phase 3.2: decision 4 at Save, and the dashboards' other writes (delete, reorder, duplicate), each one
// transaction, all or nothing.

// hiddenEverywhere is sample() holding every value decision 4 drops.
func hiddenEverywhere() *Dashboard {
	d := sample()
	d.Header = Header{LeftText: "Hi", TitleText: "Mine"} // the title shows the name: its own text is hidden
	d.Background.Color, d.Background.Picture = "#000", "preset:network-grid.jpg"
	d.Tabs[1].Background = &Background{Kind: BackgroundColour, Color: "#111", Fit: "cover", OverlayBlur: iptr(2),
		Images: []string{"preset:data-center.jpg"}, Interval: iptr(9), Transition: "fade"}
	f := d.Tabs[0].Items[2]
	f.Icon = "mdi:folder"
	f.Folder.ShowTitle, f.Folder.TabPosition, f.Folder.MaxTiles = false, "left", &MaxTiles{Cols: 2, Rows: 2}
	f.Folder.ItemSizing, f.Folder.ContentSize = "own", "small"
	n := f.Folder.Items[0].Note
	n.Shape, n.Tape, n.Fold = "speech", "corners", "left" // the pin and droop stay from "pinned"
	d.Tabs[0].Items[1].Link.TimeoutSeconds, d.Tabs[0].Items[1].Link.MustContain = iptr(5), "ok"
	return d
}

// Every value decision 4 drops is refused by CheckDashboard; DropHidden drops exactly those, says each, and the
// tree then saves.
func TestDropHiddenDropsWhatTheCheckRefuses(t *testing.T) {
	d := hiddenEverywhere()
	var r *Refusal
	if err := CheckDashboard(clone(t, d)); !errors.As(err, &r) {
		t.Fatalf("CheckDashboard took hidden values: %v", err)
	}
	refusedD4 := 0
	for _, p := range r.Problems {
		if strings.HasPrefix(p.Detail, "decision 4") {
			refusedD4++
		}
	}
	got := DropHidden(d)
	var said []string
	for _, x := range got {
		said = append(said, x.Plain())
		plainWords(t, x.Plain())
	}
	all := strings.Join(said, "\n")
	for _, want := range []string{
		`the dashboard "Home": its header's own title text (the header is set to show the dashboard's name)`,
		`the dashboard "Home"'s background: its colour (a slideshow has none)`,
		`the dashboard "Home"'s background: its single picture (a slideshow has none)`,
		`the "Two" tab's background: its slideshow pictures (a colour background has none)`,
		`the "Two" tab's background: its time per picture (a colour background has none)`,
		`the "Two" tab's background: its transition (a colour background has none)`,
		`the "Two" tab's background: its fit (a colour background has none)`,
		`the "Two" tab's background: its overlay (a colour background has none)`,
		`the folder "F" on the "One" tab: its tab position (only a folder shape with a tab has one)`,
		`the folder "F" on the "One" tab: its one size for its items (its items each keep their own size)`,
		`the folder "F" on the "One" tab: its icon (it isn't shown anywhere`,
		`the folder "F" on the "One" tab: its most per page (only a folder inside a folder has one)`,
		`the note "N" on the "One" tab: its pin (only a pinned note has one, and this note is a speech bubble)`,
		`the note "N" on the "One" tab: its tape (only a taped note has one, and this note is a speech bubble)`,
		`the note "N" on the "One" tab: its fold (only a sticky note has one, and this note is a speech bubble)`,
		`the tile "B" on the "One" tab: its status check settings (its status check is off)`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("DropHidden didn't say %q; it said:\n%s", want, all)
		}
	}
	if len(got) < refusedD4 {
		t.Fatalf("CheckDashboard refused %d hidden values, DropHidden dropped %d", refusedD4, len(got))
	}
	if err := CheckDashboard(clone(t, d)); err != nil {
		t.Fatalf("still refused after DropHidden: %v", err)
	}
	if again := DropHidden(d); len(again) != 0 {
		t.Fatalf("a second DropHidden dropped more: %v", again)
	}
	mustSave(t, created(t), d, 0)
	// A droop with the pin in the centre is the one hidden value of a pinned note.
	p := sample()
	p.Tabs[0].Items[2].Folder.Items[0].Note.PinAt = "centre"
	if got := DropHidden(p); len(got) != 1 || !strings.Contains(got[0].What, "droop") || p.Tabs[0].Items[2].Folder.Items[0].Note.Droop {
		t.Fatalf("centre pin's droop: %v", got)
	}
	// Nothing hidden: nothing dropped, nothing changed.
	s := sample()
	if got := DropHidden(s); len(got) != 0 || dumpJSON(t, s) != dumpJSON(t, sample()) {
		t.Fatalf("DropHidden changed a tree with nothing hidden: %v", got)
	}
}

func dumpJSON(t *testing.T, d *Dashboard) string {
	t.Helper()
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func two(t *testing.T) (*sql.DB, *Dashboard, *Dashboard) {
	t.Helper()
	db := created(t)
	a := sample()
	mustSave(t, db, a, 0)
	b := &Dashboard{ID: "o", Name: "Other", Path: "/o", Tabs: []*Tab{{ID: "ot", Name: "T", Look: Look{Icon: "mdi:server"},
		Items: []*Item{{ID: "oa", Kind: KindLink, Name: "OA", Placement: &Placement{}, Link: &Link{URL: "https://o.example.com"}}}}}}
	mustSave(t, db, b, 0)
	return db, a, b
}

// breakOn makes the database fail the write a trigger on table catches when cond holds (part-way through a
// change), by writing to a table that is gone. The failure is made in the test's database, not in HOPS.
func breakOn(t *testing.T, db *sql.DB, event, cond string) {
	t.Helper()
	for _, q := range []string{`CREATE TABLE boom (x INTEGER)`,
		`CREATE TRIGGER boom_now ` + event + ` WHEN ` + cond + ` BEGIN INSERT INTO boom VALUES (1); END`, `DROP TABLE boom`} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _, _ = db.Exec(`DROP TRIGGER IF EXISTS boom_now`) })
}

// Deleting: everything on it goes (tiles, folders, kind rows, backgrounds, status results, thin rows only it
// used); at a stale revision, or gone, nothing is deleted; a failure at any write changes nothing.
func TestDeleteDashboards(t *testing.T) {
	db, a, b := two(t)
	if _, err := db.Exec(`INSERT INTO tile_status (item_id, checked_at, outcome) VALUES ('a', 1, 'ok')`); err != nil {
		t.Fatal(err)
	}
	before := dump(t, db)
	var stale *StaleError
	if err := DeleteDashboards(bg, db, []IDRevision{{b.ID, 1}, {a.ID, 7}}); !errors.As(err, &stale) || stale.ID != a.ID || stale.Stored != 1 {
		t.Fatalf("stale: %v", err)
	}
	if err := DeleteDashboards(bg, db, []IDRevision{{b.ID, 1}, {"gone", 1}}); !errors.Is(err, ErrNoDashboard) {
		t.Fatalf("gone: %v", err)
	}
	if dump(t, db) != before {
		t.Fatal("a refused delete changed something")
	}
	// A failure part-way (on the second item's row) changes nothing.
	breakOn(t, db, "AFTER DELETE ON items", "(SELECT count(*) FROM items) < 5")
	if err := DeleteDashboards(bg, db, []IDRevision{{a.ID, 1}}); err == nil || dump(t, db) != before {
		t.Fatalf("a delete that failed part-way: %v (changed: %v)", err, dump(t, db) != before)
	}
	if _, err := db.Exec(`DROP TRIGGER boom_now`); err != nil {
		t.Fatal(err)
	}
	if err := DeleteDashboards(bg, db, []IDRevision{{a.ID, 1}}); err != nil {
		t.Fatal(err)
	}
	rows := dump(t, db)
	for _, gone := range []string{"items [a ", "items [f ", "items [n ", "note_tiles [n ", "tile_status [a ", "tabs [t1 ",
		"builtin_key", "background_choices"} {
		for _, line := range strings.Split(rows, "\n") {
			if strings.Contains(line, gone) && !strings.Contains(line, "mdi:server") {
				t.Fatalf("left after the delete: %s", line)
			}
		}
	}
	if !strings.Contains(rows, "mdi:server") || !strings.Contains(rows, "items [oa ") {
		t.Fatalf("the other dashboard lost something:\n%s", rows)
	}
}

// Reordering: every dashboard once, in one transaction; no revision changes; a wrong list changes nothing.
func TestReorderDashboards(t *testing.T) {
	db, a, b := two(t)
	before := dump(t, db)
	for _, bad := range [][]string{{a.ID}, {a.ID, a.ID}, {a.ID, "x"}, {a.ID, b.ID, "x"}} {
		var r *OrderRefusal
		if err := ReorderDashboards(bg, db, bad); !errors.As(err, &r) {
			t.Fatalf("%v: %v", bad, err)
		}
	}
	if dump(t, db) != before {
		t.Fatal("a refused reorder changed something")
	}
	// A failure part-way (placing the second dashboard) changes nothing.
	breakOn(t, db, "AFTER UPDATE OF position ON dashboards", "NEW.position = 1")
	if err := ReorderDashboards(bg, db, []string{b.ID, a.ID}); err == nil || dump(t, db) != before {
		t.Fatalf("a reorder that failed part-way: %v", err)
	}
	if _, err := db.Exec(`DROP TRIGGER boom_now`); err != nil {
		t.Fatal(err)
	}
	if err := ReorderDashboards(bg, db, []string{b.ID, a.ID}); err != nil {
		t.Fatal(err)
	}
	index, err := Index(bg, db)
	if err != nil {
		t.Fatal(err)
	}
	if index[0].ID != b.ID || index[1].ID != a.ID || index[0].Position != 0 || index[1].Position != 1 ||
		index[0].Revision != 1 || index[1].Revision != 1 {
		t.Fatalf("%+v", index)
	}
}

// renamed is makeCopy for the tests: every id gets "-copy", the name and address are given.
func renamed(name, path string) func(*Dashboard, []IndexEntry) error {
	return func(d *Dashboard, _ []IndexEntry) error {
		d.ID, d.Name, d.Path = d.ID+"-copy", name, path
		for _, t := range d.Tabs {
			t.ID += "-copy"
		}
		d.Walk(func(_ *Tab, _ []*Item, it *Item) { it.ID += "-copy" })
		return nil
	}
}

// Duplicating: the copy holds everything the source holds under its own ids, goes right after the source, and
// is one transaction; a source that is gone is said.
func TestDuplicateDashboard(t *testing.T) {
	db, a, b := two(t)
	tree, err := DuplicateDashboard(bg, db, a.ID, renamed("Home (Copy)", "/home-copy"))
	if err != nil {
		t.Fatal(err)
	}
	want := clone(t, a)
	_ = renamed("Home (Copy)", "/home-copy")(want, nil)
	want.Position, want.Revision = 1, 1
	if got, w := dumpJSON(t, tree.Dashboard), dumpJSON(t, want); got != w {
		t.Fatalf("the copy isn't the source:\n got %s\nwant %s", got, w)
	}
	index, _ := Index(bg, db)
	if len(index) != 3 || index[0].ID != a.ID || index[1].ID != tree.Dashboard.ID || index[2].ID != b.ID || index[2].Position != 2 {
		t.Fatalf("not right after the source: %+v", index)
	}
	if _, err := DuplicateDashboard(bg, db, "gone", renamed("X", "/x")); !errors.Is(err, ErrNoDashboard) {
		t.Fatalf("gone: %v", err)
	}
	// A failure part-way (placing the copy, after all its rows were written) changes nothing.
	before := dump(t, db)
	breakOn(t, db, "AFTER UPDATE OF position ON dashboards", "NEW.id = 'o-copy'")
	if _, err := DuplicateDashboard(bg, db, b.ID, renamed("Other (Copy)", "/o-copy")); err == nil || dump(t, db) != before {
		t.Fatalf("a duplicate that failed part-way: %v", err)
	}
}

// What a revision is (phase 3.2): how many times the dashboard was saved; the conversion is one more save. A page
// holding the revision from before the upgrade is then behind, so its save is a conflict, never stored over the
// converted dashboard. An old revision that isn't a whole number of at least 1 counts as none.
func TestConversionCountsAsASave(t *testing.T) {
	doc := rawFixture(t, "configdoc/testdata/v2_basic.v31.json")
	list, _ := doc["dashboards"].([]any)
	if len(list) == 0 {
		t.Fatal("the fixture has no dashboards")
	}
	for _, tc := range []struct {
		old  any
		want int64
	}{{float64(5), 6}, {float64(1), 2}, {nil, 1}, {float64(0), 1}, {"7", 1}, {2.5, 1}} {
		d0, _ := list[0].(configdoc.Obj)
		if tc.old == nil {
			delete(d0, "revision")
		} else {
			d0["revision"] = tc.old
		}
		db := created(t)
		got, err := convertInto(t, db, clone2(t, doc), nil)
		if err != nil {
			t.Fatalf("%v: %v", tc.old, err)
		}
		id, _ := d0["id"].(string)
		var rev int64
		if err := db.QueryRow(`SELECT revision FROM dashboards WHERE id = ?`, id).Scan(&rev); err != nil || rev != tc.want {
			t.Fatalf("old revision %v: stored %d (%v), want %d", tc.old, rev, err, tc.want)
		}
		_ = got
		if tc.want > 1 {
			tree, err := Assemble(bg, db, id)
			if err != nil {
				t.Fatal(err)
			}
			var stale *StaleError
			if _, err := SaveDashboard(bg, db, clone(t, tree.Dashboard), tc.want-1); !errors.As(err, &stale) {
				t.Fatalf("a save made from the revision before the upgrade wasn't refused: %v", err)
			}
			if _, err := SaveDashboard(bg, db, clone(t, tree.Dashboard), tc.want); err != nil {
				t.Fatalf("a save made from the converted revision: %v", err)
			}
		}
	}
}

// clone2 is a deep copy of an old document (through its JSON).
func clone2(t *testing.T, doc configdoc.Obj) configdoc.Obj {
	t.Helper()
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var out configdoc.Obj
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}
