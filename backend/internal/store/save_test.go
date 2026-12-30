package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
)

var bg = context.Background()

// columnish is a database column's name with its underscores read as spaces ("open w", "wide h").
var columnish = regexp.MustCompile(`\b(open|wide) [wh]\b`)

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
	n, failAt  int
	changed    []string
	failedKind string // the kind of write that was failed (its first three words)
}

func (c *countingQ) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	c.n++
	if c.n == c.failAt {
		c.failedKind = strings.Join(strings.Fields(q)[:3], " ")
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
		Header:     Header{Left: "own", LeftText: "Hi", Title: "own", TitleText: "Mine"},
		Background: &Background{Kind: BackgroundSlideshow, Images: []string{"preset:network-grid.jpg", "preset:data-center.jpg"}, Interval: iptr(20)},
		Tabs: []*Tab{
			{ID: "t1", Name: "One", Look: Look{Icon: "mdi:home", Color: "#123"}, Items: []*Item{
				{ID: "a", Kind: KindLink, Name: "A", Placement: &Placement{X: 0, Y: 0}, Look: Look{Icon: "mdi:plex"},
					Link: &Link{URL: "https://a.example.com", StatusCheck: true, UpCodes: []CodeRange{{200, 299}}}},
				{ID: "b", Kind: KindLink, Name: "B", Placement: &Placement{X: 4, Y: 0}, Link: &Link{URL: "https://b.example.com"}},
				{ID: "f", Kind: KindFolder, Name: "F", Placement: &Placement{X: 8, Y: 0, W: 14, H: 14},
					Folder: &Folder{Open: true, ShowTitle: true, Background: &Background{Kind: BackgroundPicture, Picture: "preset:tech-lines.jpg"},
						Items: []*Item{
							{ID: "n", Kind: KindNote, Name: "N", Note: &Note{Shape: "pinned", Pin: "round", PinAt: "left", Droop: true}},
							{ID: "c", Kind: KindLink, Name: "C", Link: &Link{URL: "https://c.example.com"}},
						}}},
			}},
			{ID: "t2", Name: "Two", StopsStatusChecks: true, Items: []*Item{}},
		}}
}

// The round trip over every dashboard in configdoc's fixtures is the converter's test now
// (convert_test.go, TestConvertEveryFixture: every converted dashboard is saved and assembled again,
// identical); phase 2.1 replaced phase 1.3's test-only mapper with the converter.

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
	for _, want := range []string{`the note "N" in the folder "F" on the "One" tab`, "only a pinned note has a pin, and this note is a speech bubble; remove the pin"} {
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
	// And a database refusal is put in plain words, with the database's own words kept as the detail.
	rule, detail, ok := dbRule(err)
	if !ok || strings.Contains(rule, "constraint") || !strings.Contains(detail, "pinned note") {
		t.Fatalf("dbRule(%v) = %q, %q, %v", err, rule, detail, ok)
	}
	plainWords(t, rule)
}

// plainWords fails the test when a refusal's words carry what an admin shouldn't have to read: the
// design's decision numbers, table or column names, database words, ids or grid units (R4).
func plainWords(t *testing.T, s string) {
	t.Helper()
	for _, bad := range []string{"decision", "_", "constraint", "id \"", " id ", "×", "cells", "column", "grid", "rowid",
		"null", "NULL", "kind part", "placement", "max cols", "max rows",
		"icon backing", "icon choice", "from code", "to code", "item id", "builtin", "sha256", "picture id", "choice id",
		"dashboard id", "tab id", "folder id", "helper id", "table", "schema", "revision", "STRICT", "CHECK", "UNIQUE"} {
		if strings.Contains(s, bad) {
			t.Errorf("%q isn't plain words: it has %q", s, bad)
		}
	}
	if m := columnish.FindString(s); m != "" {
		t.Errorf("%q isn't plain words: it has %q", s, m)
	}
	for _, w := range strings.Fields(strings.ToLower(s)) {
		if strings.Trim(w, ".,;:()\"") == "row" {
			t.Errorf("%q isn't plain words: it says \"row\"", s)
		}
	}
}

// refusalCase is one rule: the edit that breaks it, and the plain words it must be refused with.
type refusalCase struct {
	name  string
	edit  func(d *Dashboard)
	where string
	rule  string
}

// runRefusals checks each case is refused with its words, and that every refusal's words are plain.
func runRefusals(t *testing.T, cases []refusalCase) {
	t.Helper()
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
				plainWords(t, p.Where+": "+p.Rule)
			}
			for _, p := range r.Problems {
				if strings.HasPrefix(p.Where, tc.where) && strings.Contains(p.Rule, tc.rule) {
					// The log's detail names the rule and the value (b5f part 10): never blank.
					if p.Detail == "" {
						t.Fatalf("the problem %q at %q has no detail for the log", p.Rule, p.Where)
					}
					return
				}
			}
			t.Fatalf("no problem at %q saying %q in %v", tc.where, tc.rule, r.Problems)
		})
	}
}

func script(id, name, action string) *Item {
	return &Item{ID: id, Kind: KindScript, Name: name, Placement: &Placement{X: 40, Y: 40},
		Script: &Script{Computer: "h", Action: action, WhenClicked: "run"}}
}

// Every rule the model checks, refused in plain words naming the thing.
func TestCheckRefusals(t *testing.T) {
	folder := func(d *Dashboard) *Folder { return d.Tabs[0].Items[2].Folder }
	note := func(d *Dashboard) *Note { return d.Tabs[0].Items[2].Folder.Items[0].Note }
	runRefusals(t, []refusalCase{
		{"size", func(d *Dashboard) { d.Tabs[0].Items[0].Size = "huge" }, `the tile "A"`, "its size isn't one HOPS knows"},
		{"colour", func(d *Dashboard) { d.Tabs[0].Look.Color = "red" }, `the "One" tab`, "its colour isn't a colour HOPS can use"},
		{"opacity", func(d *Dashboard) { d.Tabs[0].Items[0].Opacity = f64(2) }, `the tile "A"`, "its opacity must be from 0% to 100%"},
		{"check's wait", func(d *Dashboard) { d.Tabs[0].Items[0].Link.TimeoutSeconds = iptr(121) }, `the tile "A"`,
			"its check's wait must be from 1 second to 2 minutes"},
		{"transition time", func(d *Dashboard) { d.Background.TransitionDuration = f64(9) }, "the dashboard \"Home\"'s background",
			"its transition time must be from 0.5 seconds to 5 seconds"},
		{"rules while off", func(d *Dashboard) { d.Tabs[0].Items[1].Link.MustContain = "ok" }, `the tile "B"`, "status check is off"},
		{"must contain blank", func(d *Dashboard) { d.Tabs[0].Items[0].Link.MustContain = "   " }, `the tile "A"`, `"must contain" text can't be only spaces`},
		{"must contain long", func(d *Dashboard) { d.Tabs[0].Items[0].Link.MustContain = strings.Repeat("x", 201) }, `the tile "A"`, "at most 200 characters"},
		{"max tiles on a tab", func(d *Dashboard) { folder(d).MaxTiles = &MaxTiles{2, 2} }, `the folder "F"`, "most-per-page"},
		{"kind part", func(d *Dashboard) { d.Tabs[0].Items[0].Note = &Note{} }, `the tile "A"`, "carries a note's settings"},
		{"no place", func(d *Dashboard) { d.Tabs[0].Items[0].Placement = nil }, `the tile "A"`, "no place on it"},
		{"place in folder", func(d *Dashboard) { folder(d).Items[1].Placement = &Placement{} }, `the tile "C"`, "inside a folder"},
		{"twice", func(d *Dashboard) { d.Tabs[0].Items[1].ID = "a" }, `the tile "B"`, "the same as another tab, tile or folder"},
		{"tab and tile share", func(d *Dashboard) { d.Tabs[1].ID = "a" }, `the "Two" tab`, "the same as another tab, tile or folder"},
		{"icon", func(d *Dashboard) { d.Tabs[0].Items[0].Icon = "http://x.example.com/i.png" }, `the tile "A"`, "its icon isn't one HOPS has"},
		{"slideshow colour", func(d *Dashboard) { d.Background.Color = "#fff" }, "the dashboard \"Home\"'s background", "a slideshow has no colour"},
		{"slideshow with no pictures", func(d *Dashboard) { d.Background.Images = nil }, "the dashboard \"Home\"'s background", "a slideshow needs at least 1 background: add one, or choose another kind"},
		{"slideshow single picture", func(d *Dashboard) { d.Background.Picture = "preset:network-grid.jpg" }, "the dashboard \"Home\"'s background", "a slideshow has no single background; remove it"},
		{"colour fit", func(d *Dashboard) {
			d.Tabs[1].Background = &Background{Kind: BackgroundColour, Color: "#112233", Fit: "cover"}
		},
			`the "Two" tab's background`, "a colour background has no fit"},
		// 3.2 (CHANGELOG: "Use as folder colour" gone): a folder's colour is its Colour; the upgrade and every import
		// turn an old colour background into it, and the save refuses one, so no folder holds one.
		{"folder colour background", func(d *Dashboard) { folder(d).Background = &Background{Kind: BackgroundColour, Color: "#000"} },
			`the folder "F" on the "One" tab's background`, `a folder has no colour background: click the folder's pencil, set its colour under Colour, then click Background… and choose "No background of its own — show what's behind"`},
		{"picture with slides", func(d *Dashboard) {
			d.Tabs[1].Background = &Background{Kind: BackgroundPicture, Picture: "preset:network-grid.jpg", Images: []string{"preset:data-center.jpg"}}
		}, `the "Two" tab's background`, "an image background has no slideshow backgrounds; remove it"},
		{"picture time", func(d *Dashboard) {
			d.Tabs[1].Background = &Background{Kind: BackgroundPicture, Picture: "preset:network-grid.jpg", Interval: iptr(3)}
		}, `the "Two" tab's background`, "an image background has no time per background; remove it"},
		{"image with none chosen", func(d *Dashboard) {
			d.Tabs[1].Background = &Background{Kind: BackgroundPicture}
		}, `the "Two" tab's background`, "an image background needs a background chosen: choose one, or choose another kind"},
		{"colour with an image", func(d *Dashboard) {
			d.Tabs[1].Background = &Background{Kind: BackgroundColour, Color: "#112233", Picture: "preset:network-grid.jpg"}
		}, `the "Two" tab's background`, "a colour background has no image; remove it"},
		{"slideshow time zero", func(d *Dashboard) { d.Background.Interval = iptr(0) }, "the dashboard \"Home\"'s background", "its time per background must be at least 1 second"},
		{"title text", func(d *Dashboard) { d.Header.Title = "" }, `the dashboard "Home"`, "own title text"},
		{"own title, no text", func(d *Dashboard) { d.Header.TitleText = "" }, `the dashboard "Home"`,
			"its header's title is set to show its own text, but there is no text; type the title, or show the dashboard's name"},
		{"path", func(d *Dashboard) { d.Path = "home" }, `the dashboard "Home"`, "address must start with one /"},
		{"droop centre", func(d *Dashboard) { note(d).PinAt = "" }, `the note "N"`, "droops only"},
		{"pin on speech", func(d *Dashboard) { note(d).Shape = "speech" }, `the note "N"`, "only a pinned note has a pin"},
		{"tape", func(d *Dashboard) { n := note(d); *n = Note{Shape: "sticky", Tape: "top"} }, `the note "N"`, "only a taped note has tape"},
		{"tail", func(d *Dashboard) { n := note(d); *n = Note{Shape: "taped", Tail: "left"} }, `the note "N"`, "only a speech or thought bubble has a tail"},
		{"fold", func(d *Dashboard) { n := note(d); *n = Note{Tail: "", Fold: "left"} }, `the note "N"`, "only a sticky note has a fold"},
		{"tab position on rounded", func(d *Dashboard) { folder(d).TabPosition = "left" }, `the folder "F"`, "only a folder shape with a tab has a tab position, and this folder is Rounded"},
		{"tab position on rounded, chosen", func(d *Dashboard) { folder(d).Shape, folder(d).TabPosition = "rounded", "left" }, `the folder "F"`, "has a tab position"},
		{"one size while own", func(d *Dashboard) { folder(d).ItemSizing, folder(d).ContentSize = "own", "small" }, `the folder "F"`, "its tiles are each at their own size, so it has no one contents size"},
		{"icon hidden", func(d *Dashboard) {
			f := d.Tabs[0].Items[2]
			f.Icon, f.Folder.ShowTitle = "mdi:apps", false
		}, `the folder "F"`, "its icon isn't shown anywhere"},
		// With no icon drawn, no icon look (Task 5.A3c, owner 2026-12-20): the page's save drops it (DropHidden) and says so.
		{"icon look under No icon (tile)", func(d *Dashboard) {
			b := d.Tabs[0].Items[1]
			b.Icon, b.IconBgColor = "none", "#112233"
		}, `the tile "B"`, "it has no icon, so it can't keep an icon background or icon opacity; edit it and save it to remove them, or choose an icon"},
		{"icon look under No icon (tab)", func(d *Dashboard) {
			half := 0.5
			d.Tabs[1].Icon, d.Tabs[1].IconOpacity = "none", &half
		}, `the "Two" tab`, "it has no icon, so it can't keep an icon background or icon opacity"},
		{"icon look with no icon chosen (tab)", func(d *Dashboard) { d.Tabs[1].Icon, d.Tabs[1].IconBgColor = "", "#112233" },
			`the "Two" tab`, "it has no icon, so it can't keep an icon background or icon opacity"},
		{"icon look with no icon chosen (note)", func(d *Dashboard) { d.Tabs[0].Items[2].Folder.Items[0].IconBgColor = "#112233" },
			`the note "N"`, "it has no icon, so it can't keep an icon background or icon opacity"},
		{"script name", func(d *Dashboard) { d.Tabs[1].Items = []*Item{script("s", "S", "a/b")} }, `the remote script tile "S"`, "with no slash or backslash"},
		{"script name spaces", func(d *Dashboard) { d.Tabs[1].Items = []*Item{script("s", "S", "   ")} }, `the remote script tile "S"`, "not only spaces"},
		{"script no computer", func(d *Dashboard) {
			sc := script("s", "S", "x")
			sc.Script.Computer = ""
			d.Tabs[1].Items = []*Item{sc}
		}, `the remote script tile "S"`, "it needs a computer to run on"},
		{"script no click choice", func(d *Dashboard) {
			sc := script("s", "S", "x")
			sc.Script.WhenClicked = ""
			d.Tabs[1].Items = []*Item{sc}
		}, `the remote script tile "S"`, "it needs what clicking it does"},
		{"dashboard no name", func(d *Dashboard) { d.Name = " " }, "the dashboard", "it needs a name"},
		{"tile no address", func(d *Dashboard) { d.Tabs[0].Items[1].Link.URL = "" }, `the tile "B"`, "it needs an address"},
		{"colour background no colour", func(d *Dashboard) { d.Tabs[1].Background = &Background{Kind: BackgroundColour} },
			`the "Two" tab's background`, "a colour background needs its colour"},
		{"too many tabs", func(d *Dashboard) {
			for i := len(d.Tabs); i <= MaxTabs; i++ {
				d.Tabs = append(d.Tabs, &Tab{ID: fmt.Sprintf("tx%d", i), Name: "T", Items: []*Item{}})
			}
		}, `the dashboard "Home"`, "more than 200 tabs"},
		{"folders too deep", func(d *Dashboard) {
			f := d.Tabs[0].Items[2]
			for i := range MaxNestingDepth {
				in := &Item{ID: fmt.Sprintf("deep%d", i), Kind: KindFolder, Name: "D", Folder: &Folder{Items: []*Item{}}}
				f.Folder.Items = append(f.Folder.Items, in)
				f = in
			}
		}, `the dashboard "Home"`, "inside each other more than 12 deep"},
		{"checks on", func(d *Dashboard) { b := true; d.Settings.StatusChecksEnabled = &b }, `the dashboard "Home"`, "not turned on here"},
	})
	// The cases decision 4 allows are allowed.
	for name, edit := range map[string]func(d *Dashboard){
		"tab position on a tab shape": func(d *Dashboard) { folder(d).Shape, folder(d).TabPosition = "simple-tab", "left" },
		"icon shown closed": func(d *Dashboard) {
			f := d.Tabs[0].Items[2]
			f.Icon, f.Folder.ShowTitle, f.Folder.MinimisedIcon = "mdi:apps", false, "own"
		},
		"icon with the title":   func(d *Dashboard) { d.Tabs[0].Items[2].Icon = "mdi:apps" },
		"No icon, title hidden": func(d *Dashboard) { f := d.Tabs[0].Items[2]; f.Icon, f.Folder.ShowTitle = "none", false },
		"one size, own, empty": func(d *Dashboard) {
			f := d.Tabs[0].Items[2]
			f.Folder.Items, f.Folder.ItemSizing, f.Folder.ContentSize = []*Item{}, "own", "small"
		},
		"own sizing, no one size": func(d *Dashboard) { folder(d).ItemSizing = "own" },
	} {
		d := sample()
		edit(d)
		if err := CheckDashboard(d); err != nil {
			t.Errorf("%s: refused: %v", name, err)
		}
	}
	if err := CheckDashboard(sample()); err != nil {
		t.Fatalf("the sample itself is refused: %v", err)
	}
}

// FolderShapesWithTab is a part of FolderShapes, without Rounded (the browser's hasTab reads its copy).
func TestFolderShapesWithTab(t *testing.T) {
	for _, s := range FolderShapesWithTab {
		if !slices.Contains(FolderShapes, s) || s == "rounded" {
			t.Errorf("%q: not a folder shape with a tab", s)
		}
	}
	if len(FolderShapesWithTab) != len(FolderShapes)-1 {
		t.Errorf("%d shapes with a tab, want every shape but Rounded (%d)", len(FolderShapesWithTab), len(FolderShapes)-1)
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
	if got := keys("backgrounds"); got != "preset:data-center.jpg,preset:network-grid.jpg,preset:tech-lines.jpg" {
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
	d2.Background.Images = d2.Background.Images[:1] // preset:data-center.jpg: swept
	d2.Tabs[0].Items[1].Icon = "none"               // "No icon" is no row
	mustSave(t, db, d2, 1)
	if got := keys("icons"); got != "mdi:home,mdi:plex,mdi:server" {
		t.Fatalf("icons after the second save: %s", got)
	}
	if got := keys("backgrounds"); got != "preset:network-grid.jpg,preset:tech-lines.jpg" { // tech-lines: the folder's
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
		{"yours gone", func(d *Dashboard) { d.Tabs[0].Items[0].Icon = "yours:99" }, `the tile "A" on the "One" tab: its icon is no longer in Your icons; choose another (click the tile's pencil, then Edit icon)`},
		{"yours names a built-in row", func(d *Dashboard) { d.Tabs[0].Items[0].Icon = "yours:1" }, `the tile "A" on the "One" tab: its icon is no longer in Your icons`},
		{"background gone", func(d *Dashboard) { d.Background.Images = []string{"yours:5"} }, "no longer in Your backgrounds"},
		{"computer", func(d *Dashboard) {
			d.Tabs[1].Items = []*Item{{ID: "s", Kind: KindScript, Name: "S", Placement: &Placement{},
				Script: &Script{Computer: "nope", Action: "x", WhenClicked: "run"}}}
		}, `the remote script tile "S" on the "Two" tab: the computer it runs on isn't paired with HOPS`},
		{"path", func(d *Dashboard) { d.Path = "/home" }, `the address /home is already used by the dashboard "Home"`},
		{"id elsewhere", func(d *Dashboard) {}, "it is the same as a tab, tile or folder on another dashboard"},
		{"tab id is a tile elsewhere", func(d *Dashboard) { d.Tabs[0].ID = "b" }, `the "XT" tab: it is the same as a tab, tile or folder on another dashboard`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := &Dashboard{ID: "x", Name: "X", Path: "/x", Tabs: []*Tab{{ID: "xt", Name: "XT", Items: []*Item{}}}}
			if tc.name != "id elsewhere" && tc.name != "path" && tc.name != "tab id is a tile elsewhere" {
				d = sample()
				d.ID, d.Path = "x", "/x"
				d.Tabs[0].ID, d.Tabs[1].ID = "xt1", "xt2"
				d.Walk(func(_ *Tab, _ []*Item, it *Item) { it.ID = "x" + it.ID })
			} else if tc.name == "id elsewhere" {
				d.Tabs[0].Items = []*Item{{ID: "a", Kind: KindLink, Name: "Copy", Placement: &Placement{}, Link: &Link{URL: "https://x.example.com"}}}
			}
			tc.edit(d)
			_, err := SaveDashboard(bg, db, d, 0)
			var r *Refusal
			if !errors.As(err, &r) || !strings.Contains(r.Plain(), tc.want) {
				t.Fatalf("got %v, want a refusal saying %q", err, tc.want)
			}
			plainWords(t, r.Plain())
			if dump(t, db) != before {
				t.Fatal("a refused save changed the database")
			}
		})
	}
}

// editOne changes the sample with every kind of write but those edit2 covers: tabs swapped and one
// added, items moved, renamed, deleted, added and changed in kind, a folder deleted with an item moved
// out, backgrounds added, changed and removed, slides changed, up codes changed, thin rows added and
// swept.
func editOne(t *testing.T, d *Dashboard) *Dashboard {
	d2 := clone(t, d)
	d2.Tabs[0], d2.Tabs[1] = d2.Tabs[1], d2.Tabs[0]
	one := d2.Tabs[1]
	f := one.Items[2]
	c := f.Folder.Items[1]
	c.Placement = &Placement{X: 0, Y: 0}
	d2.Tabs[0].Items = append(d2.Tabs[0].Items, c)
	d2.Tabs[0].Background = &Background{Kind: BackgroundPicture, Picture: "preset:fiber-optics.jpg", Fit: "cover"}
	one.Items = []*Item{one.Items[1], one.Items[0],
		{ID: "new", Kind: KindFolder, Name: "New", Placement: &Placement{X: 20, Y: 0, W: 14, H: 14},
			Folder: &Folder{Open: true, ShowTitle: true, Items: []*Item{}}}}
	one.Items[0].Kind, one.Items[0].Link, one.Items[0].Note = KindNote, nil, &Note{}
	one.Items[1].Link.UpCodes = []CodeRange{{200, 204}, {301, 302}}
	one.Items[1].Icon = "mdi:server"
	one.Icon = "mdi:cog"
	d2.Background.Images = []string{"preset:data-center.jpg", "preset:blue-cables.jpg"}
	d2.Tabs = append(d2.Tabs, &Tab{ID: "t3", Name: "Three", Items: []*Item{}})
	return d2
}
