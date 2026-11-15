package api

import (
	"database/sql"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// Task 24 (#8): a Discovery row edited with the tile dialog. The row's
// overrides are the tile dialog's fields; Add creates the tile with them,
// checked by the checks a normal tile save runs.

// seedIconScan is seedScan with a detector icon on the result.
func seedIconScan(t *testing.T, db *sql.DB, icon string) (string, string) {
	t.Helper()
	st := discovery.NewStore(db)
	scanID, rid := "scan-icon-01", "result-icon-01"
	if _, err := st.CreateScan(scanID, "192.0.2.0/24", "light", "t", "", 1); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertResult(&discovery.Result{
		ID: rid, ScanID: scanID, Host: "192.0.2.30", Port: 8006, DetectorID: "core/proxmox",
		Confidence: "high", Category: discovery.CategoryOther, SuggestedName: "Proxmox",
		SuggestedIcon: icon, SuggestedURL: "https://192.0.2.30:8006/", CurateState: discovery.CuratePending,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetScanState(scanID, discovery.StateComplete, ""); err != nil {
		t.Fatal(err)
	}
	return scanID, rid
}

// promotedTile is the one tile promote put in the Other folder of d1's first tab.
func promotedTile(t *testing.T, db *sql.DB) configdoc.Obj {
	t.Helper()
	root := storedDash(t, db, "d1")["tabs"].([]any)[0].(configdoc.Obj)["root"].(configdoc.Obj)
	for _, ch := range root["children"].([]any) {
		f := ch.(configdoc.Obj)
		if f["kind"] == "folder" && f["name"] == "Other" {
			tiles := f["content"].(configdoc.Obj)["children"].([]any)
			return tiles[len(tiles)-1].(configdoc.Obj)
		}
	}
	t.Fatal("no Other folder")
	return nil
}

func TestDiscoveryRowIcon_IsTheTilesIcon(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	scanID, rid := seedIconScan(t, db, "proxmox")

	code, resp := c.do("GET", "/api/discovery/scans/"+scanID, nil)
	if code != 200 {
		t.Fatalf("get scan: %d %v", code, resp)
	}
	row := resp["results"].([]any)[0].(map[string]any)
	if row["tileIconUrl"] != "/api/icons/dashboard/proxmox.svg" || row["tileIcon"] != nil {
		t.Fatalf("row icon = %v / %v", row["tileIcon"], row["tileIconUrl"])
	}
	if code, resp := c.do("POST", "/api/discovery/scans/"+scanID+"/promote", promoteBody(rid)); code != 200 {
		t.Fatalf("promote: %d %v", code, resp)
	}
	tile := promotedTile(t, db)
	if tile["iconUrl"] != row["tileIconUrl"] || tile["icon"] != nil {
		t.Fatalf("tile icon %v / %v, row showed %v", tile["icon"], tile["iconUrl"], row["tileIconUrl"])
	}
}
