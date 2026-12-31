package store

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// The removed-pictures lists (design §2.13; Task 195, reworked): rows, no cap, the count worked out.

func TestARemovalIsListedWithEveryPictureAndUse(t *testing.T) {
	db := created(t)
	ctx := context.Background()
	id, err := RecordRemoval(ctx, db, Removal{At: 9, Event: "import", FileName: "hops-export.json", CopiedIcons: 2,
		Pictures: []RemovedPicture{
			{Kind: "icon", Address: "https://example.com/a.png", Reason: "unreached",
				Uses: []RemovedUse{{Dashboard: "Home", Place: `tab "Home" › tile "Plex"`}, {Dashboard: "Home", Place: `tab "Media"`}}},
			{Kind: "background", Address: "b.jpg", Reason: "missing"},
		}})
	if err != nil {
		t.Fatal(err)
	}
	list, err := ListRemovals(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != id || list[0].FileName != "hops-export.json" || list[0].CopiedIcons != 2 {
		t.Fatalf("%+v", list)
	}
	r := list[0]
	if len(r.Pictures) != 2 || r.Pictures[0].Address != "https://example.com/a.png" || len(r.Pictures[0].Uses) != 2 ||
		r.Pictures[0].Uses[1].Place != `tab "Media"` || r.Pictures[1].Reason != "missing" || len(r.Pictures[1].Uses) != 0 {
		t.Fatalf("%+v", r)
	}
	if err := DeleteRemoval(ctx, db, id); err != nil {
		t.Fatal(err)
	}
	for _, tbl := range []string{"picture_removals", "removed_pictures", "removed_picture_uses"} {
		if n := count(t, db, `SELECT count(*) FROM `+tbl); n != 0 {
			t.Fatalf("%s: %d left", tbl, n)
		}
	}
	if err := DeleteRemoval(ctx, db, id); !errors.Is(err, ErrNoRemoval) {
		t.Fatalf("deleted twice: %v", err)
	}
}

func TestAPassThatRemovedNothingWritesNoRow(t *testing.T) {
	db := created(t)
	id, err := RecordRemoval(context.Background(), db, Removal{At: 9, Event: "upgrade", CopiedIcons: 5})
	if err != nil || id != 0 {
		t.Fatalf("%d %v", id, err)
	}
	if n := count(t, db, `SELECT count(*) FROM picture_removals`); n != 0 {
		t.Fatalf("%d rows", n)
	}
}

func TestARemovalThatBreaksARuleWritesNothing(t *testing.T) {
	db := created(t)
	_, err := RecordRemoval(context.Background(), db, Removal{At: 9, Event: "upgrade",
		Pictures: []RemovedPicture{{Kind: "icon", Address: "a", Reason: "missing"}, {Kind: "icon", Address: "b", Reason: "lost"}}})
	if err == nil {
		t.Fatal("a reason outside the list was stored")
	}
	if n := count(t, db, `SELECT count(*) FROM picture_removals`); n != 0 {
		t.Fatalf("%d rows: half a removal", n)
	}
}

func TestRemovalsKeepEveryPictureInOrderAndEachUseOnItsPicture(t *testing.T) {
	db := created(t)
	ctx := context.Background()
	if _, err := RecordRemoval(ctx, db, Removal{At: 5, Event: "upgrade", Pictures: []RemovedPicture{
		{Kind: "icon", Address: "a.png", Reason: "missing",
			Uses: []RemovedUse{{Dashboard: "One", Place: "first use of a"}}},
		{Kind: "background", Address: "b.jpg", Reason: "too-big",
			Uses: []RemovedUse{{Dashboard: "Two", Place: "first use of b"}, {Dashboard: "Two", Place: "second use of b"}}},
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := RecordRemoval(ctx, db, Removal{At: 9, Event: "restore", Pictures: []RemovedPicture{
		{Kind: "icon", Address: "c.png", Reason: "refused"}}}); err != nil {
		t.Fatal(err)
	}
	list, err := ListRemovals(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].At != 9 || list[1].At != 5 {
		t.Fatalf("not newest first: %+v", list)
	}
	p := list[1].Pictures
	if len(p) != 2 || p[0].Address != "a.png" || p[0].Reason != "missing" || p[1].Address != "b.jpg" || p[1].Reason != "too-big" {
		t.Fatalf("pictures %+v", p)
	}
	if len(p[0].Uses) != 1 || p[0].Uses[0].Place != "first use of a" ||
		len(p[1].Uses) != 2 || p[1].Uses[0].Place != "first use of b" || p[1].Uses[1].Place != "second use of b" {
		t.Fatalf("uses %+v", p)
	}
}

func TestAUseWithNoPictureIsAnErrorNotDropped(t *testing.T) {
	db := created(t)
	ctx := context.Background()
	mustExec(t, db, `PRAGMA foreign_keys = OFF;
INSERT INTO picture_removals (id, happened_at, event, copied_icons, copied_backgrounds) VALUES (1, 5, 'upgrade', 0, 0);
INSERT INTO removed_pictures (removal_id, position, kind, address, reason) VALUES (1, 0, 'icon', 'a', 'missing');
INSERT INTO removed_picture_uses (removal_id, position, use_no, dashboard, place) VALUES (1, 3, 0, 'One', 'lost');`)
	if list, err := ListRemovals(ctx, db); err == nil {
		t.Fatalf("a use with no picture was dropped quietly: %+v", list)
	}
}

// Task 9.06 (A39-2): a picture of this HOPS's own whose file was gone was never at another site, so why it was removed
// never says HOPS couldn't copy it; nor do the words name HOPS's files, as a website that answered "not there" has the
// same reason.
func TestAMissingPictureFileIsntSaidAsOneHOPSCouldntCopy(t *testing.T) {
	const want = "no picture was found there"
	if got := RemovalWhy(removalMissing); got != want {
		t.Errorf("%q", got)
	}
	if got := removalWhyOf(removalMissing, some{2}); got != want {
		t.Errorf("several: %q", got)
	}
	tile := Change{Kind: ChangeOutsideRemoved, Place: tilePlace, Field: "icon", Reason: removalMissing, ShowsNow: reasonGenericIcon}
	if w := pageLine(tile); !strings.Contains(w, "HOPS couldn't copy it ("+want+"), so it was removed") {
		t.Errorf("a website's: %q", w)
	}
}
