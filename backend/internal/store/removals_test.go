package store

import (
	"context"
	"errors"
	"testing"
)

// The removed-pictures lists (design §2.13; Task 195, reworked): rows, no cap, the count worked out.

func TestARemovalIsListedWithEveryPictureAndUse(t *testing.T) {
	db := created(t)
	ctx := context.Background()
	id, err := RecordRemoval(ctx, db, Removal{At: 9, Event: "import", FileName: "hops-export.json", CopiedIcons: 2,
		Pictures: []RemovedPicture{
			{Kind: "icon", Address: "https://example.com/a.png", Reason: "unreached", Detail: "dial tcp",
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
