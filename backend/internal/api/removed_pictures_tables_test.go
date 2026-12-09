package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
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
