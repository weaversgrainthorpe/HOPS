package store

import (
	"errors"
	"strings"
	"testing"
)

// Phase 3.3: Move to, Copy to and their Undo write two dashboards' rows in ONE transaction (design §4.3).

// moveAway is a and b of two() with tile "a" and folder "f" (with what it holds) moved from a's first tab to the
// end of b's tab, below what is there.
func moveAway(t *testing.T, a, b *Dashboard) (*Dashboard, *Dashboard) {
	t.Helper()
	src, dst := clone(t, a), clone(t, b)
	items := src.Tabs[0].Items
	tile, folder := items[0], items[2]
	src.Tabs[0].Items = []*Item{items[1]}
	tile.Placement = &Placement{X: 0, Y: 4}
	folder.Placement = &Placement{X: 4, Y: 4, W: 14, H: 14}
	dst.Tabs[0].Items = append(dst.Tabs[0].Items, tile, folder)
	return src, dst
}

// A move stores both dashboards at their next revision, in one transaction: the moved tile keeps its id and
// its status result (the same address is checked), the folder keeps what it holds and its background, and the
// answer is both dashboards as stored.
func TestSaveDashboardsMovesBetweenTwo(t *testing.T) {
	db, a, b := two(t)
	// A whole result, its redirect's address too: the badge and Dead links name that address (Task 6.2, R3-3).
	if _, err := db.Exec(`INSERT INTO tile_status (item_id, checked_at, response_ms, outcome, http_code, failing_since_at, sent_to)
  VALUES ('a', 1, 20, 'timeout', NULL, 1, 'http://moved.example.lan')`); err != nil {
		t.Fatal(err)
	}
	src, dst := moveAway(t, a, b)
	trees, err := SaveDashboards(bg, db, MoveOrCopy, []Write{{Dashboard: src, Base: 1}, {Dashboard: dst, Base: 1}}, nil)
	if err != nil {
		t.Fatalf("SaveDashboards: %v", err)
	}
	if len(trees) != 2 || trees[0].Dashboard.ID != "d" || trees[1].Dashboard.ID != "o" ||
		trees[0].Dashboard.Revision != 2 || trees[1].Dashboard.Revision != 2 {
		t.Fatalf("the answer: %+v", trees)
	}
	for _, want := range []*Dashboard{src, dst} {
		got, err := Assemble(bg, db, want.ID)
		if err != nil {
			t.Fatal(err)
		}
		w := clone(t, want)
		w.Revision, w.Position = 2, got.Dashboard.Position
		if dumpJSON(t, got.Dashboard) != dumpJSON(t, w) {
			t.Fatalf("%s stored:\n%s\nwant\n%s", want.ID, dumpJSON(t, got.Dashboard), dumpJSON(t, w))
		}
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM tile_status WHERE item_id = 'a' AND checked_at = 1 AND response_ms = 20 AND
  outcome = 'timeout' AND http_code IS NULL AND failing_since_at = 1 AND sent_to = 'http://moved.example.lan'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("the moved tile's status result: %d rows (%v), want it kept", n, err)
	}
	// Moved back (an Undo): the giving dashboard first, the same rows again.
	back, err := SaveDashboards(bg, db, UndoMove, []Write{{Dashboard: clone(t, b), Base: 2}, {Dashboard: clone(t, a), Base: 2}}, nil)
	if err != nil {
		t.Fatalf("moving back: %v", err)
	}
	if back[0].Dashboard.Revision != 3 || back[1].Dashboard.Revision != 3 {
		t.Fatalf("revisions after moving back: %d, %d", back[0].Dashboard.Revision, back[1].Dashboard.Revision)
	}
	if err := db.QueryRow(`SELECT count(*) FROM tile_status WHERE item_id = 'a' AND sent_to = 'http://moved.example.lan'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("the status result after moving back: %d rows (%v)", n, err)
	}
}

// A whole tab moves too: the source loses it, the target gains it with everything on it.
func TestSaveDashboardsMovesATab(t *testing.T) {
	db, a, b := two(t)
	src, dst := clone(t, a), clone(t, b)
	dst.Tabs = append(dst.Tabs, src.Tabs[0])
	src.Tabs = src.Tabs[1:]
	if _, err := SaveDashboards(bg, db, MoveOrCopy, []Write{{Dashboard: src, Base: 1}, {Dashboard: dst, Base: 1}}, nil); err != nil {
		t.Fatalf("SaveDashboards: %v", err)
	}
	got, err := Assemble(bg, db, "o")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Dashboard.Tabs) != 2 || got.Dashboard.Tabs[1].ID != "t1" || len(got.Dashboard.Tabs[1].Items) != 3 {
		t.Fatalf("the target's tabs: %s", dumpJSON(t, got.Dashboard))
	}
}

// A failure part-way, after the first dashboard's rows were written, changes neither dashboard, and is said in
// the change's own words.
func TestSaveDashboardsFailingPartWayChangesNeither(t *testing.T) {
	db, a, b := two(t)
	src, dst := moveAway(t, a, b)
	breakOn(t, db, "AFTER INSERT ON items", "NEW.id = 'a'") // the target's write: after the source's
	before := dump(t, db)
	_, err := SaveDashboards(bg, db, MoveOrCopy, []Write{{Dashboard: src, Base: 1}, {Dashboard: dst, Base: 1}}, nil)
	var f *Failure
	if !errors.As(err, &f) {
		t.Fatalf("want a *Failure, got %v", err)
	}
	if f.Plain() != "couldn't move or copy between the dashboards, neither dashboard was changed. Try again; if it "+
		"keeps happening, restart HOPS from Settings › Global settings" {
		t.Fatalf("the words: %q", f.Plain())
	}
	plainWords(t, f.Plain())
	if dump(t, db) != before {
		t.Fatal("a move that failed part-way changed something")
	}
	_, err = SaveDashboards(bg, db, UndoMove, []Write{{Dashboard: src, Base: 1}, {Dashboard: dst, Base: 1}}, nil)
	if !errors.As(err, &f) || !strings.HasPrefix(f.Plain(), "couldn't undo the move, neither dashboard was changed. Try again") {
		t.Fatalf("an undo's failure: %v", err)
	}
	if dump(t, db) != before {
		t.Fatal("an undo that failed part-way changed something")
	}
}

// A stale revision on either dashboard (written, or only read, as a copy's source) is a *StaleError naming that
// dashboard; nothing is changed. A refusal is said as the change's, never as one dashboard's save.
func TestSaveDashboardsStaleAndRefused(t *testing.T) {
	db, a, b := two(t)
	src, dst := moveAway(t, a, b)
	before := dump(t, db)
	var stale *StaleError
	if _, err := SaveDashboards(bg, db, MoveOrCopy, []Write{{Dashboard: src, Base: 1}, {Dashboard: dst, Base: 7}}, nil); !errors.As(err, &stale) ||
		stale.ID != "o" || stale.Stored != 1 || stale.Base != 7 {
		t.Fatalf("a stale target: %v", err)
	}
	if _, err := SaveDashboards(bg, db, MoveOrCopy, []Write{{Dashboard: clone(t, b), Base: 1}}, []IDRevision{{ID: "d", Revision: 4}}); !errors.As(err, &stale) ||
		stale.ID != "d" || stale.Stored != 1 {
		t.Fatalf("a stale copy's source: %v", err)
	}
	if _, err := SaveDashboards(bg, db, MoveOrCopy, []Write{{Dashboard: clone(t, b), Base: 1}}, []IDRevision{{ID: "gone", Revision: 1}}); !errors.Is(err, ErrNoDashboard) {
		t.Fatalf("a copy's source that is gone: %v", err)
	}
	// The same tile on both (a move whose source still holds it): refused by the one id space, nothing written.
	_, dup := moveAway(t, a, b)
	var r *Refusal
	_, err := SaveDashboards(bg, db, MoveOrCopy, []Write{{Dashboard: clone(t, a), Base: 1}, {Dashboard: dup, Base: 1}}, nil)
	if !errors.As(err, &r) || !strings.HasPrefix(r.Plain(), "couldn't move or copy between the dashboards, neither dashboard was changed: ") {
		t.Fatalf("an id on both dashboards: %v", err)
	}
	plainWords(t, r.Plain())
	if dump(t, db) != before {
		t.Fatal("a refused change changed something")
	}
}

// A copied folder stored below its minimum stays so in the copy (kept by the copy's id), as Duplicate keeps it.
func TestSaveDashboardsKeepsACopiedSmallFolder(t *testing.T) {
	db, a, b := two(t)
	if _, err := db.Exec(`UPDATE folders SET open_w = 3, open_h = 3 WHERE item_id = 'f'`); err != nil {
		t.Fatal(err)
	}
	dst := clone(t, b)
	f := clone(t, a).Tabs[0].Items[2]
	f.ID, f.Folder.Items[0].ID, f.Folder.Items[1].ID = "f2", "n2", "c2"
	f.Placement = &Placement{X: 4, Y: 4, W: 3, H: 3}
	dst.Tabs[0].Items = append(dst.Tabs[0].Items, f)
	if _, err := SaveDashboards(bg, db, MoveOrCopy, []Write{{Dashboard: dst, Base: 1, CopyKept: map[string]KeptBox{"f2": KeptBoxOf(f)}}},
		[]IDRevision{{ID: "d", Revision: 1}}); err != nil {
		t.Fatalf("a copied small folder: %v", err)
	}
	var r *Refusal
	dst2 := clone(t, dst)
	dst2.Tabs[0].Items[1].ID = "f3"
	dst2.Tabs[0].Items[1].Folder.Items[0].ID, dst2.Tabs[0].Items[1].Folder.Items[1].ID = "n3", "c3"
	if _, err := SaveDashboards(bg, db, MoveOrCopy, []Write{{Dashboard: dst2, Base: 2}}, nil); !errors.As(err, &r) {
		t.Fatalf("a new small folder that isn't a kept copy: %v", err)
	}
}
