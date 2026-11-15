package api

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// The scan's last step replaces a row found by address with the same service
// found by its name on the domain (Store.ReplaceResults, one transaction). An
// Add or a row edit racing it lands wholly before or wholly after, never in
// between: no second tile, no edit lost with a 200. Deterministic: the
// replacement is run at a fixed point (the promote hook) or in a fixed order.

func seedReplaceable(t *testing.T, db *sql.DB, state string) (scanID, oldID string) {
	t.Helper()
	st := discovery.NewStore(db)
	scanID, oldID = "scan-race-1", "direct-1"
	if _, err := st.CreateScan(scanID, "192.0.2.0/24", "light", "t", "example.lan", 1); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertResult(&discovery.Result{
		ID: oldID, ScanID: scanID, Host: "192.0.2.40", Port: 3000, DetectorID: "core/grafana",
		Confidence: "high", Category: discovery.CategoryOther, SuggestedName: "Grafana", SuggestedIcon: "grafana",
		SuggestedURL: "http://192.0.2.40:3000/", CurateState: state,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetScanState(scanID, discovery.StateComplete, ""); err != nil {
		t.Fatal(err)
	}
	return
}

func replaceNow(t *testing.T, db *sql.DB, scanID, oldID string) {
	t.Helper()
	fe := &discovery.Result{ID: "fe-1", ScanID: scanID, Host: "192.0.2.10", Hostname: "grafana.example.lan", Port: 443,
		DetectorID: "dns/forward", Confidence: "high", Category: discovery.CategoryOther, SuggestedName: "Grafana",
		SuggestedIcon: "grafana", SuggestedURL: "https://grafana.example.lan/",
		RawFingerprint: map[string]interface{}{"matchedCore": "core/grafana"}, CurateState: discovery.CuratePending}
	if _, err := discovery.NewStore(db).ReplaceResults(scanID, fe, []string{oldID}); err != nil {
		t.Fatal(err)
	}
}

// An Add reads its ticked row; the scan replaces it before the Add writes.
// The Add is refused with results_gone, naming the row; no tile is made; the
// replacement keeps the tick and can be added once.
func TestRace_AddThenReplacement(t *testing.T) {
	r, router, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, router)
	seed(t, db)
	scanID, oldID := seedReplaceable(t, db, discovery.CurateSelected)
	r.testHookPromoteLoaded = func() { replaceNow(t, db, scanID, oldID) }
	before := storedDash(t, db, "d1")["revision"]
	code, resp := c.do("POST", "/api/discovery/scans/"+scanID+"/promote", promoteBody(oldID))
	msg, _ := resp["error"].(string)
	if code != 409 || resp["code"] != "results_gone" || !strings.Contains(msg, `"Grafana" at http://192.0.2.40:3000/`) || strings.Contains(msg, oldID) {
		t.Fatalf("promote: %d %v", code, resp)
	}
	if after := storedDash(t, db, "d1")["revision"]; after != before {
		t.Fatalf("revision %v → %v: a tile was made", before, after)
	}
	r.testHookPromoteLoaded = nil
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

// The other order: the Add commits first, then the scan replaces the row.
// The replacement is marked added: the service can't become a second tile.
func TestRace_ReplacementAfterAdd(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	scanID, oldID := seedReplaceable(t, db, discovery.CurateSelected)
	if code, resp := c.do("POST", "/api/discovery/scans/"+scanID+"/promote", promoteBody(oldID)); code != 200 {
		t.Fatalf("promote: %d %v", code, resp)
	}
	replaceNow(t, db, scanID, oldID)
	if code, resp := c.do("POST", "/api/discovery/scans/"+scanID+"/promote", promoteBody("fe-1")); code != 409 || !strings.Contains(resp["error"].(string), "already been added") {
		t.Fatalf("Add of the replacement: %d %v, want already added", code, resp)
	}
}

// A row edit (Done) after the replacement: refused with results_gone (404),
// never a 200 that wrote nothing. Before the replacement: carried over.
func TestRace_EditAndReplacement(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	scanID, oldID := seedReplaceable(t, db, discovery.CuratePending)
	// Edit first: the replacement carries it.
	ov := map[string]any{"edited": true, "description": "Graphs"}
	if code, resp := c.do("PATCH", "/api/discovery/scans/"+scanID+"/results/"+oldID, map[string]any{"curateState": "selected", "overrides": ov}); code != 200 {
		t.Fatalf("patch: %d %v", code, resp)
	}
	replaceNow(t, db, scanID, oldID)
	rep, _ := discovery.NewStore(db).GetResult(scanID, "fe-1")
	if rep.CurateState != discovery.CurateSelected || rep.CurateOverrides["description"] != "Graphs" {
		t.Fatalf("replacement %v %v, want the edit carried", rep.CurateState, rep.CurateOverrides)
	}
	// Edit after: refused, in words.
	code, resp := c.do("PATCH", "/api/discovery/scans/"+scanID+"/results/"+oldID, map[string]any{"curateState": "selected", "overrides": ov})
	if code != 404 || resp["code"] != "results_gone" || strings.Contains(resp["error"].(string), oldID) {
		t.Fatalf("patch after: %d %v", code, resp)
	}
}

// The store itself: a write to a row the scan replaced, or one already
// added, affects nothing and says so (never a quiet success).
func TestStore_WritesToGoneRowsSayGone(t *testing.T) {
	_, db := setupTestRouter(t)
	scanID, oldID := seedReplaceable(t, db, discovery.CuratePending)
	st := discovery.NewStore(db)
	replaceNow(t, db, scanID, oldID)
	if err := st.UpdateResultCurate(scanID, oldID, discovery.CurateSelected, nil); err != discovery.ErrResultGone {
		t.Fatalf("UpdateResultCurate: %v, want ErrResultGone", err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback() //nolint:errcheck
	if err := st.MarkResultsPromoted(tx, scanID, []string{"fe-1", oldID}); err != discovery.ErrResultGone {
		t.Fatalf("MarkResultsPromoted: %v, want ErrResultGone", err)
	}
}
