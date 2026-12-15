package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Settings › Database › Removed pictures reads the new tables' lists (phase 3.6d): each picture with why and where it
// was used, named as it was then; Delete takes one list away; one already gone is said.
func TestRemovedPicturesAreReadFromTheNewTables(t *testing.T) {
	_, h, storeDB := tablesInstall(t, "v2_basic.v31.json")
	ctx := context.Background()
	tx, err := storeDB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.RecordRemoval(ctx, tx, store.Removal{At: 1_800_000_000_000, Event: "upgrade", CopiedIcons: 2,
		Pictures: []store.RemovedPicture{{Kind: "icon", Address: "https://pics.example.com/a.png", Reason: "unreached",
			Uses: []store.RemovedUse{{Dashboard: "Home", Place: `the tile "Router" on the "Main" tab`}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	session, csrf := loginTestUserWithCSRF(t, h)
	code, body, _ := getJSON(t, h, "/api/pictures/removed", session)
	recs, _ := body["records"].([]any)
	if code != http.StatusOK || len(recs) != 1 {
		t.Fatalf("%d %v", code, body)
	}
	rec := recs[0].(map[string]any)
	row := rec["rows"].([]any)[0].(map[string]any)
	use := row["uses"].([]any)[0].(map[string]any)
	if rec["event"] != "upgrade" || rec["at"] != hopstime.Stamp(time.UnixMilli(1_800_000_000_000)) || rec["removed"] != float64(1) ||
		rec["copiedIcons"] != float64(2) || row["address"] != "https://pics.example.com/a.png" || row["picture"] != "icon" ||
		row["why"] != store.RemovalWhy("unreached") || use["dashboard"] != "Home" || use["place"] != `the tile "Router" on the "Main" tab` {
		t.Fatalf("%v", rec)
	}
	path := fmt.Sprintf("/api/pictures/removed/%d", id)
	for i, want := range []int{http.StatusOK, http.StatusNotFound} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, authedRequest(http.MethodDelete, path, nil, session, csrf))
		if w.Code != want {
			t.Fatalf("delete %d: %d %s", i, w.Code, w.Body.String())
		}
	}
	if _, body, _ := getJSON(t, h, "/api/pictures/removed", session); len(body["records"].([]any)) != 0 {
		t.Fatalf("%v", body)
	}
}

// Removed pictures keeps Locate (owner, 2026-12-10, review 3.6d D6): a place still there is sent as today's place,
// with today's names and the ids Locate and Edit… need; one since deleted is sent as it was then, with nothing to
// locate; today's data that can't be read is the list's can't-load answer, never a list of places all gone.
func TestRemovedPicturesSayTodaysPlaceWhileItIsThere(t *testing.T) {
	_, h, storeDB := tablesInstall(t, "v2_basic.v31.json")
	ctx := context.Background()
	// The fixture's tile "A" (e1), in the folder "Full" (g1) on the tab "Main" (t1) of "Home" (d1), renamed since.
	const item, tab, dash = "e1", "t1", "d1"
	if _, err := storeDB.ExecContext(ctx, `UPDATE items SET name = 'Router' WHERE id = ?`, item); err != nil {
		t.Fatal(err)
	}
	tx, err := storeDB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordRemoval(ctx, tx, store.Removal{At: 1_800_000_000_000, Event: "upgrade",
		Pictures: []store.RemovedPicture{{Kind: "icon", Address: "https://pics.example.com/a.png", Reason: "unreached",
			Uses: []store.RemovedUse{
				{Dashboard: "Home", Place: `tab "Main" › folder "Full" › tile "A"`, ItemID: item},
				{Dashboard: "Home", Place: `tab "Main" › tile "Deleted"`, ItemID: "tile-deleted-since"},
			}}}}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	session, _ := loginTestUserWithCSRF(t, h)
	code, body, _ := getJSON(t, h, "/api/pictures/removed", session)
	if code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	uses := body["records"].([]any)[0].(map[string]any)["rows"].([]any)[0].(map[string]any)["uses"].([]any)
	live, gone := uses[0].(map[string]any), uses[1].(map[string]any)
	now, _ := live["now"].(map[string]any)
	if now == nil || now["kind"] != "tile" || now["id"] != item || now["name"] != "Router" || now["tabId"] != tab ||
		now["dashboardId"] != dash || now["dashboardPath"] != "/d1" || fmt.Sprint(now["folderIds"]) != "[g1]" || live["place"] != `tab "Main" › folder "Full" › tile "A"` {
		t.Fatalf("the tile still there isn't today's place: %v", live)
	}
	if _, has := gone["now"]; has || gone["place"] != `tab "Main" › tile "Deleted"` {
		t.Fatalf("the deleted tile isn't named as it was then: %v", gone)
	}

	if _, err := storeDB.ExecContext(ctx, `ALTER TABLE items RENAME TO items_gone`); err != nil {
		t.Fatal(err)
	}
	code, body, _ = getJSON(t, h, "/api/pictures/removed", session)
	if code != http.StatusInternalServerError || !strings.Contains(fmt.Sprint(body["error"]), "Couldn't read the lists of removed pictures") {
		t.Fatalf("today's places unreadable: %d %v", code, body)
	}
}

// Phase 3.12 b5c: Check database's Remove them is gone with the old code (the tables hold no picture from another
// site, so there was never anything for it to remove): its address is one no route claims, and nothing changes.
func TestRemoveThemForOutsidePicturesIsNoLongerOnHOPS(t *testing.T) {
	_, h, storeDB := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	before := countRows(t, storeDB, `SELECT count(*) FROM picture_removals`)
	code, body := send(t, h, http.MethodPost, "/api/pictures/outside/remove", map[string]any{"keys": []string{"k1"}}, session, csrf)
	if code != http.StatusNotFound {
		t.Fatalf("POST /api/pictures/outside/remove: %d %v, want 404 (no such route)", code, body)
	}
	if after := countRows(t, storeDB, `SELECT count(*) FROM picture_removals`); after != before {
		t.Fatalf("lists of removed pictures %d → %d", before, after)
	}
}
