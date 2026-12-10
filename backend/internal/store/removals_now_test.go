package store

import (
	"context"
	"database/sql"
	"strings"
	"testing"
)

// Settings › Database › Removed pictures keeps Locate (owner, 2026-12-10, review 3.6d D6): each place an upgrade
// recorded carries the ids of what it was, and the list reads it against today's data: a place still there is
// today's place (today's names, with the ids Locate and Edit… need); one since deleted is named as it was then.
func TestRemovedPictureUsesAreLocatedWhileTheirPlaceIsThere(t *testing.T) {
	o := newOldFolder(t)
	o.putJSON("backgrounds.json", map[string]any{"images": []any{
		map[string]any{"id": "gone", "name": "Gone", "url": "/backgrounds/gone.jpg", "category": "uploaded"},
	}})
	old := &OldConverted{
		YourIconPictures: []OldIconPicture{{Name: "Lost", Address: "/icons/lost.png", AddedBy: AddedByUpload}},
		PictureUses: []OldPictureUse{{Table: IconCategories, RowID: 7, Address: "/icons/lost.png"},
			{Table: IconCategories, RowID: 8, Address: "/icons/lost.png"}},
	}
	prepare := func(db *sql.DB) {
		mustExec(t, db, `INSERT INTO icon_categories (id, name, position) VALUES (7, 'Mine', 0), (8, 'Later gone', 1)`)
	}
	doc := bgDoc(t, "/backgrounds/gone.jpg", "/backgrounds/gone.jpg",
		link("a", "0", `"iconUrl": "/icons/lost.png"`)+", "+link("b", "4", `"iconUrl": "/icons/lost.png"`))
	run := mustConvertFolder(t, o.read(), old, nil, doc, prepare)
	ctx := context.Background()

	// The ids went in with the names.
	wantRows(t, run.db, `SELECT u.place || ' | ' || coalesce(u.dashboard_id, '') || ' ' || coalesce(u.tab_id, '') || ' ' ||
  coalesce(u.item_id, '') || ' ' || coalesce(u.row_table, '') || ' ' || coalesce(u.row_id, '')
FROM removed_picture_uses u JOIN removed_pictures p ON p.removal_id = u.removal_id AND p.position = u.position
ORDER BY p.kind, u.use_no`,
		`Your backgrounds › "Gone" |     `, `the dashboard › background | d    `, `tab "Main" › background |  t   `,
		`Your icons › "Lost" |     `, `the icon category "Mine" |    icon_categories 7`,
		`the icon category "Later gone" |    icon_categories 8`, `tab "Main" › tile "A" |   a  `, `tab "Main" › tile "B" |   b  `)

	// Since the upgrade: tile A renamed, tile B deleted, and category 8 deleted and its number given to another.
	mustExec(t, run.db, `UPDATE items SET name = 'Alpha' WHERE id = 'a'`)
	mustExec(t, run.db, `DELETE FROM items WHERE id = 'b'`)
	mustExec(t, run.db, `UPDATE icon_categories SET icon_choice = NULL, icon_id = NULL WHERE id = 8`)
	mustExec(t, run.db, `DELETE FROM icon_categories WHERE id = 8`)
	mustExec(t, run.db, `INSERT INTO icon_categories (id, name, position) VALUES (8, 'Someone else', 1)`)

	list, err := RemovalsNow(ctx, run.db)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("%d lists", len(list))
	}
	var got []string
	for _, p := range list[0].Pictures {
		for _, u := range p.Uses {
			if u.Now == nil {
				got = append(got, p.Kind+" as it was: "+u.Place)
				continue
			}
			n := u.Now
			got = append(got, p.Kind+" now: "+n.Kind+" "+n.ID+" "+strings.Join([]string{n.Name, n.Dashboard, n.DashboardPath, n.Tab, n.TabID}, "/"))
		}
	}
	want := []string{
		`background as it was: Your backgrounds › "Gone"`,
		`background now: dashboard d Home/Home//home//`,
		`background now: tab t Main/Home//home/Main/t`,
		`icon as it was: Your icons › "Lost"`,
		`icon now: icon-category yours:7 Mine////`,
		`icon as it was: the icon category "Later gone"`,
		`icon now: tile a Alpha/Home//home/Main/t`,
		`icon as it was: tab "Main" › tile "B"`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A list that can't be read against today's data is a failure, never a list with no places.
func TestRemovalsNowThatCantReadTodaysPlacesFails(t *testing.T) {
	db := created(t)
	ctx := context.Background()
	if _, err := RecordRemoval(ctx, db, Removal{At: 9, Event: "upgrade", Pictures: []RemovedPicture{
		{Kind: "icon", Address: "a.png", Reason: "missing", Uses: []RemovedUse{{Dashboard: "Home", Place: `tab "Main" › tile "A"`, ItemID: "a"}}}}}); err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, `PRAGMA foreign_keys = OFF; ALTER TABLE items RENAME TO items_gone`)
	if list, err := RemovalsNow(ctx, db); err == nil {
		t.Fatalf("read with no places: %+v", list)
	}
}

// The ids are read back as written, so a restore's carry (ListRemovals, then RecordRemoval) keeps them.
func TestRemovedUseIDsReadBackAsWritten(t *testing.T) {
	db := created(t)
	ctx := context.Background()
	uses := []RemovedUse{{Dashboard: "Home", Place: "the dashboard › background", DashboardID: "d1"},
		{Dashboard: "Home", Place: `tab "Main"`, TabID: "t1"}, {Dashboard: "Home", Place: `tab "Main" › tile "A"`, ItemID: "a"},
		{Place: `the detector "My box"`, RowTable: "detectors", RowID: 4}, {Place: `Your icons › "Lost"`}}
	if _, err := RecordRemoval(ctx, db, Removal{At: 9, Event: "restore", Pictures: []RemovedPicture{
		{Kind: "icon", Address: "a.png", Reason: "missing", Uses: uses}}}); err != nil {
		t.Fatal(err)
	}
	list, err := ListRemovals(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	got := list[0].Pictures[0].Uses
	for i := range uses {
		if got[i] != uses[i] {
			t.Errorf("use %d: got %+v, want %+v", i, got[i], uses[i])
		}
	}
}
