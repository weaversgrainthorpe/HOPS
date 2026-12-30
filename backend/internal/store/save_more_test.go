package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"sort"
	"strings"
	"testing"
)

// R3: a tile whose address or check rules change loses its stored status result in the same save
// (it shows "not checked yet" until its next check); a change of name keeps it.
func TestSaveClearsStatusWhenWhatIsCheckedChanges(t *testing.T) {
	for name, tc := range map[string]struct {
		edit func(l *Link, it *Item)
		kept bool
	}{
		"name only":    {func(_ *Link, it *Item) { it.Name = "A2" }, true},
		"look only":    {func(_ *Link, it *Item) { it.Color = "#fff" }, true},
		"address":      {func(l *Link, _ *Item) { l.URL = "https://new.example.com" }, false},
		"away address": {func(l *Link, _ *Item) { l.AwayURL = "https://away.example.com" }, false},
		"check off":    {func(l *Link, _ *Item) { l.StatusCheck, l.UpCodes = false, nil }, false},
		"up codes":     {func(l *Link, _ *Item) { l.UpCodes = []CodeRange{{200, 204}} }, false},
		"must contain": {func(l *Link, _ *Item) { l.MustContain = "ok" }, false},
		"timeout":      {func(l *Link, _ *Item) { l.TimeoutSeconds = iptr(5) }, false},
	} {
		t.Run(name, func(t *testing.T) {
			db := created(t)
			d := sample()
			mustSave(t, db, d, 0)
			if _, err := db.Exec(`INSERT INTO tile_status (item_id, checked_at, outcome) VALUES ('a', 1, 'ok')`); err != nil {
				t.Fatal(err)
			}
			d2 := clone(t, d)
			a := d2.Tabs[0].Items[0]
			tc.edit(a.Link, a)
			mustSave(t, db, d2, 1)
			var n int
			if err := db.QueryRow(`SELECT count(*) FROM tile_status WHERE item_id = 'a'`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if (n == 1) != tc.kept {
				t.Fatalf("status rows for a: %d, want kept %v", n, tc.kept)
			}
		})
	}
}

// breakingQ breaks a key inside the save, after its writes, so only foreign_key_check can find it: a
// tile pointed at a tab that isn't there.
type breakingQ struct{ querier }

func (b *breakingQ) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	r, err := b.querier.ExecContext(ctx, q, args...)
	if err == nil && strings.HasPrefix(q, "UPDATE dashboards") {
		if _, err := b.querier.ExecContext(ctx, `UPDATE items SET tab_id = 'ghost' WHERE id = 'a'`); err != nil {
			return nil, err
		}
	}
	return r, err
}

// foreign_key_check finds a broken key before the commit, and the save is refused in plain words, with
// nothing changed.
func TestForeignKeyCheckRefusesABrokenKey(t *testing.T) {
	db := created(t)
	d := sample()
	mustSave(t, db, d, 0)
	before := dump(t, db)
	_, err := save(bg, db, clone(t, d), 1, func(q querier) querier { return &breakingQ{q} })
	var r *Refusal
	if !errors.As(err, &r) || !strings.Contains(r.Plain(), "points at something that is no longer there") ||
		!strings.Contains(r.Detail(), "foreign_key_check: a items row") {
		t.Fatalf("got %v, want a refusal from foreign_key_check", err)
	}
	plainWords(t, r.Plain())
	if dump(t, db) != before {
		t.Fatal("the refused save changed the database")
	}
}

// A failure that isn't a refusal has plain words and the technical detail apart (R4), and keeps its
// cause for errors.Is.
func TestFailureWordsAndDetailApart(t *testing.T) {
	db := created(t)
	d := sample()
	mustSave(t, db, d, 0)
	_, _, err := saveCounting(t, db, clone(t, d), 1, 3)
	var f *Failure
	if !errors.As(err, &f) || !errors.Is(err, errForced) {
		t.Fatalf("got %v, want a Failure wrapping the forced failure", err)
	}
	if f.Plain() != saveFailed || strings.Contains(f.Plain(), "forced") || !strings.Contains(f.Detail(), "forced failure") {
		t.Fatalf("plain %q, detail %q", f.Plain(), f.Detail())
	}
	// Error() is the plain words only, like a Refusal's and a StaleError's: the cause's own text is
	// only in Detail().
	if err.Error() != saveFailed {
		t.Fatalf("Error() = %q, want only the plain words %q", err.Error(), saveFailed)
	}
}

// saveWrites is every kind of write a save makes: each must be failed by the forced-failure test below,
// so a new kind of write can't go untested. (The kinds are the statements' first three words.)
var saveWrites = []string{
	"PRAGMA defer_foreign_keys =",
	"INSERT INTO dashboards", "UPDATE dashboards SET",
	"INSERT INTO tabs", "UPDATE tabs SET", "DELETE FROM tabs",
	"INSERT INTO items", "UPDATE items SET", "DELETE FROM items",
	"INSERT INTO folders", "UPDATE folders SET", "DELETE FROM folders",
	"INSERT INTO link_tiles", "UPDATE link_tiles SET", "DELETE FROM link_tiles",
	"INSERT INTO note_tiles", "UPDATE note_tiles SET", "DELETE FROM note_tiles",
	"INSERT INTO script_tiles", "UPDATE script_tiles SET", "DELETE FROM script_tiles",
	"INSERT INTO link_tile_up_codes", "DELETE FROM link_tile_up_codes",
	"INSERT INTO background_choices", "UPDATE background_choices SET", "DELETE FROM background_choices",
	"INSERT INTO slideshow_pictures", "DELETE FROM slideshow_pictures",
	"INSERT INTO icons", "DELETE FROM icons", "INSERT INTO backgrounds", "DELETE FROM backgrounds",
	"DELETE FROM tile_status",
}

// kindsQ records the kind of every write it is asked to make.
type kindsQ struct {
	querier
	kinds map[string]bool
}

func (k *kindsQ) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	k.kinds[strings.Join(strings.Fields(q)[:3], " ")] = true
	return k.querier.ExecContext(ctx, q, args...)
}

// base2 is the sample with more to change: two remote script tiles, a second folder, a wide note, a tab of
// its own to delete.
func base2() *Dashboard {
	d := sample()
	one := d.Tabs[0]
	one.Items = append(one.Items,
		&Item{ID: "s1", Kind: KindScript, Name: "S1", Placement: &Placement{X: 30, Y: 0}, Script: &Script{Computer: "h1", Action: "a", WhenClicked: "run"}},
		&Item{ID: "s2", Kind: KindScript, Name: "S2", Placement: &Placement{X: 34, Y: 0}, Script: &Script{Computer: "h1", Action: "b", WhenClicked: "run"}},
		&Item{ID: "g", Kind: KindFolder, Name: "G", Placement: &Placement{X: 0, Y: 20, W: 30, H: 20},
			Folder: &Folder{Open: true, ShowTitle: true, Shape: "simple-tab", Items: []*Item{}}},
		&Item{ID: "w", Kind: KindNote, Name: "W", Placement: &Placement{X: 38, Y: 0, W: 8, H: 2}, Note: &Note{Shape: "taped", Tape: "top"}})
	d.Tabs[1].Items = []*Item{{ID: "z", Kind: KindLink, Name: "Z", Placement: &Placement{}, Link: &Link{URL: "https://z.example.com"}}}
	return d
}

// edit2 changes base2 so the save makes the writes edit 1 doesn't: a tab deleted; a folder's, a
// note's, a script's and a link's own values changed; folder → note, note → script and script → link;
// a background's values changed.
func edit2(t *testing.T, d *Dashboard) *Dashboard {
	d2 := clone(t, d)
	one := d2.Tabs[0]
	d2.Tabs = d2.Tabs[:1]
	var f, s1, s2, g, w *Item
	for _, it := range one.Items {
		switch it.ID {
		case "f":
			f = it
		case "s1":
			s1 = it
		case "s2":
			s2 = it
		case "g":
			g = it
		case "w":
			w = it
		}
	}
	n, c := f.Folder.Items[0], f.Folder.Items[1]
	f.Kind, f.Folder, f.Note = KindNote, nil, &Note{Shape: "sticky"} // folder → wide note (W 14 > 4)
	n.Kind, n.Note, n.Script = KindScript, nil, &Script{Computer: "h1", Action: "c", WhenClicked: "confirm"}
	g.Folder.Items = []*Item{n, c}
	g.Folder.Shape = "folder-flat"
	s1.Kind, s1.Script, s1.Link = KindLink, nil, &Link{URL: "https://s1.example.com"}
	s2.Script.ShowOutput = true
	w.Note.Tape = "corners"
	one.Items[0].Link.URL = "https://a2.example.com"
	d2.Background.Interval = iptr(45)
	return d2
}

// A forced failure at every write of three saves (edit 1, edit 2 and a new dashboard) leaves the
// database exactly as it was, and between them the failures hit every kind of write a save makes.
func TestForcedFailureCoversEveryKindOfWrite(t *testing.T) {
	type scenario struct {
		name  string
		setup func(t *testing.T, db *sql.DB) (*Dashboard, int64)
	}
	scenarios := []scenario{
		{"edit 1", func(t *testing.T, db *sql.DB) (*Dashboard, int64) {
			d := sample()
			mustSave(t, db, d, 0)
			return editOne(t, d), 1
		}},
		{"edit 2", func(t *testing.T, db *sql.DB) (*Dashboard, int64) {
			d := base2()
			mustSave(t, db, d, 0)
			return edit2(t, d), 1
		}},
		{"new dashboard", func(t *testing.T, db *sql.DB) (*Dashboard, int64) { return base2(), 0 }},
	}
	failed := map[string]bool{}
	for _, sc := range scenarios {
		fresh := func() (*sql.DB, *Dashboard, int64) {
			db := created(t)
			if _, err := db.Exec(`INSERT INTO helpers (id, name, secret_hash, added_at, paired_at) VALUES ('h1', 'A', x'00', 1, 1)`); err != nil {
				t.Fatal(err)
			}
			d, base := sc.setup(t, db)
			if _, err := db.Exec(`INSERT OR IGNORE INTO tile_status (item_id, checked_at, outcome) SELECT item_id, 1, 'ok' FROM link_tiles`); err != nil {
				t.Fatal(err)
			}
			return db, d, base
		}
		db, d, base := fresh()
		k := &kindsQ{kinds: map[string]bool{}}
		var c *countingQ
		if _, err := save(bg, db, d, base, func(q querier) querier { k.querier = q; c = &countingQ{querier: k, failAt: -1}; return c }); err != nil {
			t.Fatalf("%s: %v", sc.name, err)
		}
		writes := c.n
		for i := 1; i <= writes; i++ {
			db, d, base := fresh()
			before := dump(t, db)
			var c *countingQ
			_, err := save(bg, db, d, base, func(q querier) querier { c = &countingQ{querier: q, failAt: i}; return c })
			if !errors.Is(err, errForced) {
				t.Fatalf("%s, write %d of %d: got %v, want the forced failure", sc.name, i, writes, err)
			}
			if dump(t, db) != before {
				t.Fatalf("%s: write %d of %d failed and the database changed", sc.name, i, writes)
			}
			failed[c.failedKind] = true
		}
		t.Logf("%s: a failure forced at each of its %d writes left the database unchanged", sc.name, writes)
	}
	var missing, extra []string
	for _, k := range saveWrites {
		if !failed[k] {
			missing = append(missing, k)
		}
	}
	for k := range failed {
		if !slices.Contains(saveWrites, k) {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	if len(missing) > 0 || len(extra) > 0 {
		t.Fatalf("kinds of write never failed: %v; kinds failed but not in saveWrites (add them): %v", missing, extra)
	}
}

// The sweep's list of what points at a picture is read from the schema: every column whose key names
// icons(id) or backgrounds(id).
func TestSweepReferencesFromTheSchema(t *testing.T) {
	refs, err := pictureReferences()
	if err != nil {
		t.Fatal(err)
	}
	got := func(target string) string {
		var out []string
		for _, r := range refs[target] {
			out = append(out, r.table+"."+r.column)
		}
		sort.Strings(out)
		return strings.Join(out, ", ")
	}
	if g := got("icons"); g != "background_categories.icon_id, detectors.icon_id, discovery_categories.icon_id, icon_categories.icon_id, "+
		"items.icon_id, scan_results.edit_icon_id, scan_results.icon_id, tabs.icon_id" {
		t.Errorf("icons: %s", g)
	}
	if g := got("backgrounds"); g != "background_choices.picture_id, slideshow_pictures.picture_id" {
		t.Errorf("backgrounds: %s", g)
	}
}

// Up codes sent as an empty list are the same as none stored: the status result stays (R3 clears it
// only when what is checked changes).
func TestEmptyUpCodesAreNoChange(t *testing.T) {
	db := created(t)
	d := sample()
	mustSave(t, db, d, 0)
	if _, err := db.Exec(`INSERT INTO tile_status (item_id, checked_at, outcome) VALUES ('b', 1, 'ok')`); err != nil {
		t.Fatal(err)
	}
	d2 := clone(t, d)
	d2.Tabs[0].Items[1].Link.UpCodes = []CodeRange{} // stored: none
	if _, err := SaveDashboard(bg, db, d2, 1); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM tile_status WHERE item_id = 'b'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("b's status rows: %d (%v), want 1 (nothing checked changed)", n, err)
	}
}

// An id this dashboard frees in the same save may be used again in it: a tab "t2" deleted and a tile
// "t2" added in one save is allowed (it is on no other dashboard).
func TestIDFreedInTheSameSave(t *testing.T) {
	db := created(t)
	d := sample()
	mustSave(t, db, d, 0)
	d2 := clone(t, d)
	d2.Tabs = d2.Tabs[:1]
	d2.Tabs[0].Items = append(d2.Tabs[0].Items, &Item{ID: "t2", Kind: KindLink, Name: "Reused", Placement: &Placement{X: 40, Y: 40},
		Link: &Link{URL: "https://t2.example.com"}})
	mustSave(t, db, d2, 1)
}

// Database refusals in words: every branch (each column rule, each table rule, a repeated id, an
// address, a missing value, a broken key) gives plain words.
func TestDatabaseRefusalsArePlain(t *testing.T) {
	tables, err := Schema()
	if err != nil {
		t.Fatal(err)
	}
	var msgs []string
	for _, tb := range tables {
		if !slices.Contains(fkTables, tb.Name) {
			continue // the tables a save writes
		}
		for _, c := range tb.Cols {
			if c.Expr != "" {
				msgs = append(msgs, "CHECK constraint failed: "+c.CheckName(tb.Name)+" (275)")
			}
			if strings.Contains(c.Decl, "NOT NULL") {
				msgs = append(msgs, "NOT NULL constraint failed: "+tb.Name+"."+c.Name+" (1299)")
			}
		}
		for _, k := range tb.Checks {
			msgs = append(msgs, "CHECK constraint failed: "+k.Name(tb.Name)+" (275)")
		}
	}
	msgs = append(msgs, "UNIQUE constraint failed: items.id (1555)", "UNIQUE constraint failed: tabs.id (1555)",
		"UNIQUE constraint failed: dashboards.path (2067)", "UNIQUE constraint failed: items.tab_id, items.position (2067)",
		"FOREIGN KEY constraint failed (787)", "constraint failed (19)")
	for _, m := range msgs {
		rule := ruleFromMessage("constraint failed: " + m)
		plainWords(t, rule)
		if rule == "" || strings.HasPrefix(rule, "one of its values") {
			t.Errorf("%q: no words of its own (give its column words in words.go)", m)
		}
	}
	t.Logf("%d database refusals put into plain words", len(msgs))
}
