package api

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// A row can vanish from a scan while an Add or a row edit is working on it.
// Before Task 110 a scan with a home domain replaced a row found by address
// with the same service found by its name on the domain; such scans are still
// stored, with their record of what was replaced. replaceNow leaves the
// database as one of those replacements did (the new row in, the old row out,
// the replacement recorded), so an Add or edit of the old row is refused in
// words: results_gone, never a 200 that wrote nothing. The dev-build seam in
// discovery_race_dev_test.go makes it happen at a fixed point inside a request.

func seedReplaceable(t *testing.T, db *sql.DB, state string) (scanID, oldID string) {
	t.Helper()
	st := discovery.NewStore(db)
	scanID, oldID = "scan-race-1", "direct-1"
	if _, err := st.CreateScan(scanID, "192.0.2.0/24", "light", "t", 1); err != nil {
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
	st := discovery.NewStore(db)
	old, err := st.GetResult(scanID, oldID)
	if err != nil {
		t.Fatal(err)
	}
	fe := &discovery.Result{ID: "fe-1", ScanID: scanID, Host: "192.0.2.10", Hostname: "grafana.example.lan", Port: 443,
		DetectorID: "dns/forward", Confidence: "high", Category: discovery.CategoryOther, SuggestedName: "Grafana",
		SuggestedIcon: "grafana", SuggestedURL: "https://grafana.example.lan/",
		RawFingerprint: map[string]interface{}{"matchedCore": "core/grafana"}, CurateState: discovery.CuratePending}
	if err := st.InsertResult(fe); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM scan_results WHERE id = ? AND scan_id = ?`, oldID, scanID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO scan_replaced_results (old_id, scan_id, name, url, by_id, by_name, by_url) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		oldID, scanID, old.SuggestedName, old.SuggestedURL, fe.ID, fe.SuggestedName, fe.SuggestedURL); err != nil {
		t.Fatal(err)
	}
}

// A row edit (Done) on a row the scan replaced: refused with results_gone
// (404), in words, never a 200 that wrote nothing.
func TestRace_EditAfterReplacement(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	scanID, oldID := seedReplaceable(t, db, discovery.CuratePending)
	replaceNow(t, db, scanID, oldID)
	ov := map[string]any{"edited": true, "description": "Graphs"}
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
