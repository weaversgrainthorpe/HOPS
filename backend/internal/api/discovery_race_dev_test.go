//go:build dev

package api

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// The scan's replacement made to land at a fixed point inside an Add or a
// row edit (the dev-build seams in discovery_testhook_dev.go): after the
// request has read its rows, before it writes. Run with `go test -tags dev
// -run Race` (the prerelease script and the release workflow do).

// An Add reads its ticked row; the scan replaces it before the Add writes.
// The Add is refused with results_gone, naming the row; no tile is made; the
// replacement keeps the tick and can be added once.
func TestRace_AddThenReplacement(t *testing.T) {
	_, router, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, router)
	seed(t, db)
	scanID, oldID := seedReplaceable(t, db, discovery.CurateSelected)
	promoteLoadedHook = func() { replaceNow(t, db, scanID, oldID) }
	defer func() { promoteLoadedHook = nil }()
	before := storedDash(t, db, "d1")["revision"]
	code, resp := c.do("POST", "/api/discovery/scans/"+scanID+"/promote", promoteBody(oldID))
	msg, _ := resp["error"].(string)
	if code != 409 || resp["code"] != "results_gone" || !strings.Contains(msg, `"Grafana" at http://192.0.2.40:3000/`) || strings.Contains(msg, oldID) {
		t.Fatalf("promote: %d %v", code, resp)
	}
	if after := storedDash(t, db, "d1")["revision"]; after != before {
		t.Fatalf("revision %v → %v: a tile was made", before, after)
	}
	promoteLoadedHook = nil
	rep, err := discovery.NewStore(db).GetResult(scanID, "fe-1")
	if err != nil || rep.CurateState != discovery.CurateSelected {
		t.Fatalf("replacement %v %v, want ticked", rep, err)
	}
	if code, resp := c.do("POST", "/api/discovery/scans/"+scanID+"/promote", promoteBody("fe-1")); code != 200 {
		t.Fatalf("add the replacement: %d %v", code, resp)
	}
	if code, resp := c.do("POST", "/api/discovery/scans/"+scanID+"/promote", promoteBody("fe-1")); code != 409 {
		t.Fatalf("second Add of the same service: %d %v, want refused", code, resp)
	}
}

// A row edit (Done, a tick or a category) reads its row; the scan replaces it
// before the edit writes. Refused with results_gone (404), in words, never a
// 200 that wrote nothing; the replacement is as the scan carried it.
func TestRace_EditThenReplacement(t *testing.T) {
	for _, body := range []map[string]any{
		{"curateState": "selected", "overrides": map[string]any{"edited": true, "description": "Graphs"}},
		{"category": "monitoring"},
	} {
		router, db := setupTestRouter(t)
		c := newClient(t, router)
		seed(t, db)
		scanID, oldID := seedReplaceable(t, db, discovery.CuratePending)
		patchLoadedHook = func() { replaceNow(t, db, scanID, oldID) }
		code, resp := c.do("PATCH", "/api/discovery/scans/"+scanID+"/results/"+oldID, body)
		patchLoadedHook = nil
		msg, _ := resp["error"].(string)
		if code != 404 || resp["code"] != "results_gone" || !strings.Contains(msg, `"Grafana" at http://192.0.2.40:3000/`) || strings.Contains(msg, oldID) {
			t.Fatalf("patch %v: %d %v", body, code, resp)
		}
		rep, err := discovery.NewStore(db).GetResult(scanID, "fe-1")
		if err != nil || rep.CurateState != discovery.CuratePending || rep.CurateOverrides["description"] != nil || rep.Category == "monitoring" {
			t.Fatalf("replacement %+v %v: the refused edit was written", rep, err)
		}
	}
}

// A row edit reads its row; another Add adds it before the edit writes. The
// edit is refused: "already added", naming the row (409), nothing written.
func TestRace_EditThenAdded(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	scanID, oldID := seedReplaceable(t, db, discovery.CurateSelected)
	patchLoadedHook = func() {
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		if err := discovery.NewStore(db).MarkResultsPromoted(tx, scanID, []string{oldID}); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	defer func() { patchLoadedHook = nil }()
	code, resp := c.do("PATCH", "/api/discovery/scans/"+scanID+"/results/"+oldID, map[string]any{"curateState": "pending", "overrides": map[string]any{"description": "late"}})
	msg, _ := resp["error"].(string)
	if code != 409 || !strings.Contains(msg, `"Grafana" at http://192.0.2.40:3000/ has already been added`) || strings.Contains(msg, oldID) {
		t.Fatalf("patch: %d %v", code, resp)
	}
	got, _ := discovery.NewStore(db).GetResult(scanID, oldID)
	if got.CurateState != discovery.CuratePromoted || got.CurateOverrides["description"] != nil {
		t.Fatalf("row %+v: the refused edit was written", got)
	}
}
