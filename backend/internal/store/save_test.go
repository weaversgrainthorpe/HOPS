package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"
)

var bg = context.Background()

// clone is a deep copy of d (through its JSON, which is the wire tree).
func clone(t testing.TB, d *Dashboard) *Dashboard {
	t.Helper()
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var out Dashboard
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return &out
}

// errForced is the failure a test forces on one write.
var errForced = errors.New("forced failure")

// countingQ counts the writes (Exec) a save makes, records those that changed rows, and can fail the
// n-th one.
type countingQ struct {
	querier
	n, failAt int
	changed   []string
}

func (c *countingQ) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	c.n++
	if c.n == c.failAt {
		return nil, errForced
	}
	r, err := c.querier.ExecContext(ctx, q, args...)
	if err == nil {
		if n, _ := r.RowsAffected(); n > 0 && !strings.HasPrefix(q, "PRAGMA") {
			c.changed = append(c.changed, fmt.Sprintf("%s ×%d", strings.Join(strings.Fields(q)[:3], " "), n))
		}
	}
	return r, err
}

// saveCounting saves d and returns what it wrote.
func saveCounting(t *testing.T, db *sql.DB, d *Dashboard, base int64, failAt int) (*Tree, *countingQ, error) {
	t.Helper()
	var c *countingQ
	tree, err := save(bg, db, d, base, func(q querier) querier { c = &countingQ{querier: q, failAt: failAt}; return c })
	return tree, c, err
}

// mustSave saves d and checks the stored tree is d, at the next revision.
func mustSave(t *testing.T, db *sql.DB, d *Dashboard, base int64) *Tree {
	t.Helper()
	tree, err := SaveDashboard(bg, db, d, base)
	if err != nil {
		t.Fatalf("SaveDashboard: %v", err)
	}
	want := clone(t, d)
	want.Revision, want.Position = base+1, tree.Dashboard.Position
	got, _ := json.Marshal(tree.Dashboard)
	w, _ := json.Marshal(want)
	if string(got) != string(w) {
		t.Fatalf("the saved dashboard isn't what was sent:\n got %s\nwant %s", got, w)
	}
	again, err := Assemble(bg, db, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(again)
	s, _ := json.Marshal(tree)
	if string(a) != string(s) {
		t.Fatalf("Assemble after the save differs from Save's answer:\n%s\n%s", a, s)
	}
	return tree
}

// dump is every row of every table, sorted, to compare a database before and after.
func dump(t *testing.T, db *sql.DB) string {
	t.Helper()
	tables, err := Schema()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, tb := range tables {
		rows, err := db.Query("SELECT * FROM " + tb.Name)
		if err != nil {
			t.Fatal(err)
		}
		cols, _ := rows.Columns()
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			out = append(out, fmt.Sprintf("%s %v", tb.Name, vals))
		}
		rows.Close()
	}
	sort.Strings(out)
	return strings.Join(out, "\n")
}

func f64(f float64) *float64 { return &f }
func iptr(i int) *int        { return &i }

// sample is a small dashboard using every part of the model.
func sample() *Dashboard {
	return &Dashboard{ID: "d", Name: "Home", Path: "/home", NewItemSize: "small",
		Header:     Header{LeftText: "Hi", Title: "own", TitleText: "Mine"},
		Background: &Background{Kind: BackgroundSlideshow, Images: []string{"preset:a.jpg", "preset:b.jpg"}, Interval: iptr(20)},
		Tabs: []*Tab{
			{ID: "t1", Name: "One", Look: Look{Icon: "mdi:home", Color: "#123"}, Items: []*Item{
				{ID: "a", Kind: KindLink, Name: "A", Placement: &Placement{X: 0, Y: 0}, Look: Look{Icon: "mdi:plex"},
					Link: &Link{URL: "https://a.example.com", StatusCheck: true, UpCodes: []CodeRange{{200, 299}}}},
				{ID: "b", Kind: KindLink, Name: "B", Placement: &Placement{X: 4, Y: 0}, Link: &Link{URL: "https://b.example.com"}},
				{ID: "f", Kind: KindFolder, Name: "F", Placement: &Placement{X: 8, Y: 0, W: 14, H: 14},
					Folder: &Folder{Open: true, ShowTitle: true, Background: &Background{Kind: BackgroundColour, Color: "#000"},
						Items: []*Item{
							{ID: "n", Kind: KindNote, Name: "N", Note: &Note{Shape: "pinned", Pin: "round", PinAt: "left", Droop: true}},
							{ID: "c", Kind: KindLink, Name: "C", Link: &Link{URL: "https://c.example.com"}},
						}}},
			}},
			{ID: "t2", Name: "Two", StopsStatusChecks: true, Items: []*Item{}},
		}}
}

// Round trip over every dashboard in configdoc's fixtures: into rows and back, identical.
func TestRoundTripEveryFixture(t *testing.T) {
	for _, name := range dashboardFixtures {
		t.Run(name, func(t *testing.T) {
			db := created(t)
			dashes, dropped := fixtureDashboards(t, db, name)
			if len(dashes) == 0 {
				t.Fatal("the fixture gave no dashboards")
			}
			items := 0
			for _, d := range dashes {
				mustSave(t, db, d, 0)
				d.Walk(func(*Tab, []*Item, *Item) { items++ })
			}
			t.Logf("%d dashboards, %d tiles and folders round-tripped; %d values the model doesn't hold, named: %v",
				len(dashes), items, len(dropped), dropped)
		})
	}
}

// A save that changes nothing changes only the dashboard's revision; one changed name, one row more.
func TestSaveChangesOnlyWhatChanged(t *testing.T) {
	db := created(t)
	d := sample()
	mustSave(t, db, d, 0)
	_, c, err := saveCounting(t, db, clone(t, d), 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(c.changed, "; "); got != "UPDATE dashboards SET ×1" {
		t.Fatalf("an unchanged save wrote: %s", got)
	}
	d2 := clone(t, d)
	d2.Tabs[0].Items[1].Name = "B2"
	_, c, err = saveCounting(t, db, d2, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(c.changed, "; "); got != "UPDATE dashboards SET ×1; UPDATE items SET ×1" {
		t.Fatalf("a one-name save wrote: %s", got)
	}
}

func TestSaveRevisionAndStaleBase(t *testing.T) {
	db := created(t)
	d := sample()
	mustSave(t, db, d, 0)
	mustSave(t, db, clone(t, d), 1)
	before := dump(t, db)
	_, err := SaveDashboard(bg, db, clone(t, d), 1)
	var stale *StaleError
	if !errors.As(err, &stale) || stale.Stored != 2 || stale.Base != 1 {
		t.Fatalf("got %v, want a StaleError (stored 2, base 1)", err)
	}
	if !strings.Contains(err.Error(), "another save came first") {
		t.Fatalf("the refusal doesn't say another save came first: %v", err)
	}
	if dump(t, db) != before {
		t.Fatal("a stale save changed the database")
	}
	// A new dashboard (base 0) whose id is taken is refused too.
	if _, err := SaveDashboard(bg, db, clone(t, d), 0); err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatalf("got %v, want a refusal: a dashboard with that id already exists", err)
	}
	if dump(t, db) != before {
		t.Fatal("a refused save changed the database")
	}
}

// Keeping a tile keeps its status row; dropping it deletes the row.
func TestSaveKeepsAndDropsTileStatus(t *testing.T) {
	db := created(t)
	d := sample()
	mustSave(t, db, d, 0)
	if _, err := db.Exec(`INSERT INTO tile_status (item_id, checked_at, outcome) VALUES ('a', 1, 'ok'), ('b', 1, 'ok')`); err != nil {
		t.Fatal(err)
	}
	d2 := clone(t, d)
	d2.Tabs[0].Items[0].Name = "A renamed"
	d2.Tabs[0].Items[0].Placement = &Placement{X: 0, Y: 30} // moved too
	d2.Tabs[0].Items = append(d2.Tabs[0].Items[:1], d2.Tabs[0].Items[2:]...)
	mustSave(t, db, d2, 1)
	var ids []string
	rows, err := db.Query(`SELECT item_id FROM tile_status ORDER BY item_id`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		_ = rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	if strings.Join(ids, ",") != "a" {
		t.Fatalf("status rows after the save: %v, want only a's (kept), not b's (dropped)", ids)
	}
}

// Two items swapping places, and two tabs swapping, save: positions move in two steps.
func TestSaveSwappedPositions(t *testing.T) {
	db := created(t)
	d := sample()
	mustSave(t, db, d, 0)
	d2 := clone(t, d)
	d2.Tabs[0], d2.Tabs[1] = d2.Tabs[1], d2.Tabs[0]
	items := d2.Tabs[1].Items
	items[0], items[1] = items[1], items[0]
	fi := items[2].Folder.Items
	fi[0], fi[1] = fi[1], fi[0]
	mustSave(t, db, d2, 1)
}

// An item moved out of a folder that is deleted in the same save survives (it is moved before the
// folder goes); a folder's items go with it.
func TestSaveMovesOutOfADeletedFolder(t *testing.T) {
	db := created(t)
	d := sample()
	mustSave(t, db, d, 0)
	d2 := clone(t, d)
	f := d2.Tabs[0].Items[2]
	c := f.Folder.Items[1]
	c.Placement = &Placement{X: 30, Y: 0}
	d2.Tabs[1].Items = append(d2.Tabs[1].Items, c) // c moves to tab two
	d2.Tabs[0].Items = d2.Tabs[0].Items[:2]        // the folder (and its note) go
	mustSave(t, db, d2, 1)
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM items`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("items left: %d (%v), want 3 (a, b, c)", n, err)
	}
}

// A tile that changes kind keeps its id; its old kind's row goes.
func TestSaveKindChange(t *testing.T) {
	db := created(t)
	d := sample()
	mustSave(t, db, d, 0)
	d2 := clone(t, d)
	b := d2.Tabs[0].Items[1]
	b.Kind, b.Link, b.Note = KindNote, nil, &Note{Shape: "sticky", Fold: "left"}
	mustSave(t, db, d2, 1)
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM link_tiles WHERE item_id = 'b'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("b's link row is still there (%d, %v)", n, err)
	}
}

// Decision 4: a note's pin on a speech bubble is refused by the model, in plain words naming the
// note and the rule, and by the database.
func TestDecision4RefusedByModelAndDatabase(t *testing.T) {
	db := created(t)
	d := sample()
	d.Tabs[0].Items[2].Folder.Items[0].Note.Shape = "speech"
	_, err := SaveDashboard(bg, db, d, 0)
	var r *Refusal
	if !errors.As(err, &r) {
		t.Fatalf("got %v, want a Refusal", err)
	}
	msg := err.Error()
	for _, want := range []string{`the note "N" on the "One" tab`, "a pin only belongs on a pinned note"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("the refusal %q doesn't say %q", msg, want)
		}
	}
	if strings.Contains(msg, "constraint") {
		t.Fatalf("the refusal shows database words: %q", msg)
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM dashboards`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("a refused save stored something (%d, %v)", count, err)
	}
	// The database refuses it too.
	mustSave(t, db, sample(), 0)
	_, err = db.Exec(`UPDATE note_tiles SET shape = 'speech' WHERE item_id = 'n'`)
	if err == nil || !strings.Contains(err.Error(), "a pin, its colour, metal and place, and a droop only on a pinned note") {
		t.Fatalf("the database took a pin on a speech bubble: %v", err)
	}
	// And a database refusal, put in words, names the rule without the database's words.
	words, ok := dbRule(err)
	if !ok || strings.Contains(words, "constraint") || !strings.Contains(words, "pinned note") {
		t.Fatalf("dbRule(%v) = %q, %v", err, words, ok)
	}
}

// Every rule the model checks, refused in words naming the thing.
func TestCheckRefusals(t *testing.T) {
	cases := []struct {
		name  string
		edit  func(d *Dashboard)
		where string
		rule  string
	}{
		{"size", func(d *Dashboard) { d.Tabs[0].Items[0].Size = "huge" }, `the tile "A"`, "its size must be one of"},
		{"colour", func(d *Dashboard) { d.Tabs[0].Look.Color = "red" }, `the "One" tab`, "its colour must be a colour"},
		{"opacity", func(d *Dashboard) { d.Tabs[0].Items[0].Opacity = f64(2) }, `the tile "A"`, "its opacity must be from 0 to 1"},
		{"rules while off", func(d *Dashboard) { d.Tabs[0].Items[1].Link.MustContain = "ok" }, `the tile "B"`, "status check is off"},
		{"max tiles on a tab", func(d *Dashboard) { d.Tabs[0].Items[2].Folder.MaxTiles = &MaxTiles{2, 2} }, `the folder "F"`, "most-per-page"},
		{"kind part", func(d *Dashboard) { d.Tabs[0].Items[0].Note = &Note{} }, `the tile "A"`, "carries a note's settings"},
		{"no placement", func(d *Dashboard) { d.Tabs[0].Items[0].Placement = nil }, `the tile "A"`, "no place"},
		{"placement in folder", func(d *Dashboard) { d.Tabs[0].Items[2].Folder.Items[1].Placement = &Placement{} }, `the tile "C"`, "inside a folder"},
		{"twice", func(d *Dashboard) { d.Tabs[0].Items[1].ID = "a" }, `the tile "B"`, "used twice"},
		{"icon", func(d *Dashboard) { d.Tabs[0].Items[0].Icon = "http://x.example.com/i.png" }, `the tile "A"`, "isn't a built-in icon"},
		{"background", func(d *Dashboard) { d.Background.Color = "#fff" }, "the dashboard \"Home\"'s background", "has no colour"},
		{"title text", func(d *Dashboard) { d.Header.Title = "" }, `the dashboard "Home"`, "own title text"},
		{"path", func(d *Dashboard) { d.Path = "home" }, `the dashboard "Home"`, "address must start with one /"},
		{"droop centre", func(d *Dashboard) { d.Tabs[0].Items[2].Folder.Items[0].Note.PinAt = "" }, `the note "N"`, "droops only"},
		{"script name", func(d *Dashboard) {
			d.Tabs[1].Items = []*Item{{ID: "s", Kind: KindScript, Name: "S", Placement: &Placement{},
				Script: &Script{Computer: "h", Action: "a/b", WhenClicked: "run"}}}
		}, `the script tile "S"`, "with no / or"},
		{"checks on", func(d *Dashboard) { b := true; d.Settings.StatusChecksEnabled = &b }, `the dashboard "Home"`, "never turned on here"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := sample()
			tc.edit(d)
			err := CheckDashboard(d)
			var r *Refusal
			if !errors.As(err, &r) {
				t.Fatalf("got %v, want a Refusal", err)
			}
			for _, p := range r.Problems {
				if strings.HasPrefix(p.Where, tc.where) && strings.Contains(p.Rule, tc.rule) {
					return
				}
			}
			t.Fatalf("no problem at %q saying %q in %v", tc.where, tc.rule, r.Problems)
		})
	}
	if err := CheckDashboard(sample()); err != nil {
		t.Fatalf("the sample itself is refused: %v", err)
	}
}

// Thin rows: a built-in's row is added when first used and swept when its last use goes, unless the
// admin changed it; a row used by another dashboard stays.
func TestThinRowsAddedAndSwept(t *testing.T) {
	db := created(t)
	d := sample()
	mustSave(t, db, d, 0)
	keys := func(table string) string {
		rows, err := db.Query(`SELECT builtin_key FROM ` + table + ` WHERE builtin_key IS NOT NULL ORDER BY builtin_key`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var k string
			_ = rows.Scan(&k)
			out = append(out, k)
		}
		return strings.Join(out, ",")
	}
	if got := keys("icons"); got != "mdi:home,mdi:plex" {
		t.Fatalf("icons after the first save: %s", got)
	}
	if got := keys("backgrounds"); got != "preset:a.jpg,preset:b.jpg" {
		t.Fatalf("backgrounds after the first save: %s", got)
	}
	other := &Dashboard{ID: "o", Name: "Other", Path: "/o", Tabs: []*Tab{{ID: "ot", Name: "T", Look: Look{Icon: "mdi:plex"}, Items: []*Item{}}}}
	mustSave(t, db, other, 0)
	if _, err := db.Exec(`UPDATE icons SET name = 'My home' WHERE builtin_key = 'mdi:home'`); err != nil {
		t.Fatal(err)
	}
	d2 := clone(t, d)
	d2.Tabs[0].Icon = ""                            // mdi:home: changed by the admin, so kept
	d2.Tabs[0].Items[0].Icon = "mdi:server"         // mdi:plex: still used by the other dashboard; mdi:server added
	d2.Background.Images = d2.Background.Images[:1] // preset:b.jpg: swept
	d2.Tabs[0].Items[1].Icon = "none"               // "No icon" is no row
	mustSave(t, db, d2, 1)
	if got := keys("icons"); got != "mdi:home,mdi:plex,mdi:server" {
		t.Fatalf("icons after the second save: %s", got)
	}
	if got := keys("backgrounds"); got != "preset:a.jpg" {
		t.Fatalf("backgrounds after the second save: %s", got)
	}
}

// Pointers that can't be kept are refused in words: an icon of yours that is gone, a computer that
// isn't paired, an address another dashboard has, an id another dashboard uses.
func TestSaveRefusesWhatTheRowsCantHold(t *testing.T) {
	db := created(t)
	mustSave(t, db, sample(), 0)
	before := dump(t, db)
	cases := []struct {
		name string
		edit func(d *Dashboard)
		want string
	}{
		{"yours gone", func(d *Dashboard) { d.Tabs[0].Items[0].Icon = "yours:99" }, `the tile "A" on the "One" tab: its icon is no longer in Your icons`},
		{"background gone", func(d *Dashboard) { d.Background.Images = []string{"yours:5"} }, "no longer in Your backgrounds"},
		{"computer", func(d *Dashboard) {
			d.Tabs[1].Items = []*Item{{ID: "s", Kind: KindScript, Name: "S", Placement: &Placement{},
				Script: &Script{Computer: "nope", Action: "x", WhenClicked: "run"}}}
		}, `the script tile "S" on the "Two" tab: the computer it runs on isn't paired with HOPS`},
		{"path", func(d *Dashboard) { d.Path = "/home" }, `the address /home is already used by the dashboard "Home"`},
		{"id elsewhere", func(d *Dashboard) {}, "is already used on another dashboard"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := &Dashboard{ID: "x", Name: "X", Path: "/x", Tabs: []*Tab{{ID: "xt", Name: "XT", Items: []*Item{}}}}
			if tc.name != "id elsewhere" && tc.name != "path" {
				d = sample()
				d.ID, d.Path = "x", "/x"
				d.Tabs[0].ID, d.Tabs[1].ID = "xt1", "xt2"
				d.Walk(func(_ *Tab, _ []*Item, it *Item) { it.ID = "x" + it.ID })
			} else if tc.name == "id elsewhere" {
				d.Tabs[0].Items = []*Item{{ID: "a", Kind: KindLink, Name: "Copy", Placement: &Placement{}, Link: &Link{URL: "https://x.example.com"}}}
			}
			tc.edit(d)
			_, err := SaveDashboard(bg, db, d, 0)
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "constraint") {
				t.Fatalf("got %v, want a refusal saying %q", err, tc.want)
			}
			if dump(t, db) != before {
				t.Fatal("a refused save changed the database")
			}
		})
	}
}

// A forced failure at every write step leaves the database exactly as it was (tenet 5).
func TestForcedFailureAtEveryWriteLeavesNothingChanged(t *testing.T) {
	db := created(t)
	d := sample()
	mustSave(t, db, d, 0)
	if _, err := db.Exec(`INSERT INTO tile_status (item_id, checked_at, outcome) VALUES ('a', 1, 'ok')`); err != nil {
		t.Fatal(err)
	}
	// The edit touches every kind of write: tabs swapped and one added, items moved, renamed, deleted,
	// added and changed in kind, a folder deleted with an item moved out, backgrounds added, changed
	// and removed, slides changed, up codes changed, thin rows added and swept.
	edit := func() *Dashboard {
		d2 := clone(t, d)
		d2.Tabs[0], d2.Tabs[1] = d2.Tabs[1], d2.Tabs[0]
		one := d2.Tabs[1]
		f := one.Items[2]
		c := f.Folder.Items[1]
		c.Placement = &Placement{X: 0, Y: 0}
		d2.Tabs[0].Items = append(d2.Tabs[0].Items, c)
		d2.Tabs[0].Background = &Background{Kind: BackgroundPicture, Picture: "preset:c.jpg", Fit: "cover"}
		one.Items = []*Item{one.Items[1], one.Items[0],
			{ID: "new", Kind: KindFolder, Name: "New", Placement: &Placement{X: 20, Y: 0, W: 14, H: 14},
				Folder: &Folder{Open: true, ShowTitle: true, Items: []*Item{}}}}
		one.Items[0].Kind, one.Items[0].Link, one.Items[0].Note = KindNote, nil, &Note{}
		one.Items[1].Link.UpCodes = []CodeRange{{200, 204}, {301, 302}}
		one.Items[1].Icon = "mdi:server"
		one.Icon = "mdi:cog"
		d2.Background.Images = []string{"preset:b.jpg", "preset:z.jpg"}
		d2.Tabs = append(d2.Tabs, &Tab{ID: "t3", Name: "Three", Items: []*Item{}})
		return d2
	}
	_, c, err := saveCounting(t, db, edit(), 1, -1)
	if err != nil {
		t.Fatal(err)
	}
	writes := c.n
	// Each forced failure starts from a fresh database holding the first save.
	for i := 1; i <= writes; i++ {
		db := created(t)
		mustSave(t, db, clone(t, d), 0)
		if _, err := db.Exec(`INSERT INTO tile_status (item_id, checked_at, outcome) VALUES ('a', 1, 'ok')`); err != nil {
			t.Fatal(err)
		}
		before := dump(t, db)
		_, _, err := saveCounting(t, db, edit(), 1, i)
		if !errors.Is(err, errForced) {
			t.Fatalf("write %d of %d: got %v, want the forced failure", i, writes, err)
		}
		if got := dump(t, db); got != before {
			t.Fatalf("write %d of %d failed and the database changed", i, writes)
		}
	}
	t.Logf("a failure forced at each of the save's %d writes left the database unchanged", writes)
}
