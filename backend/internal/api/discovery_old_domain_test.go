package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// Scans no longer guess names under a home domain (Task 110), but a scan
// run before that with a domain still opens: its header still says the
// domain, and its dns/forward rows still list, can be ticked and added.
func TestOldDomainScan_ListsAndAdds(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	st := discovery.NewStore(db)
	const scanID, rid = "scan-old-domain", "fe-old-1"
	if _, err := st.CreateScan(scanID, "192.0.2.0/24", "light", "Old", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE scans SET internal_domain = 'example.lan' WHERE id = ?`, scanID); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertResult(&discovery.Result{
		ID: rid, ScanID: scanID, Host: "192.0.2.10", Hostname: "grafana.example.lan", Port: 443,
		DetectorID: "dns/forward", Confidence: "high", Category: discovery.CategoryOther, SuggestedName: "Grafana",
		SuggestedIcon: "grafana", SuggestedURL: "https://grafana.example.lan/",
		RawFingerprint: map[string]interface{}{"source": "dns_forward", "matchedCore": "core/grafana"}, CurateState: discovery.CuratePending,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetScanState(scanID, discovery.StateComplete, ""); err != nil {
		t.Fatal(err)
	}

	code, resp := c.do("GET", "/api/discovery/scans/"+scanID, nil)
	if code != 200 {
		t.Fatalf("get: %d %v", code, resp)
	}
	if sc := resp["scan"].(map[string]any); sc["internalDomain"] != "example.lan" {
		t.Errorf("header internalDomain = %v, want example.lan", sc["internalDomain"])
	}
	rows, _ := resp["results"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["detectorId"] != "dns/forward" {
		b, _ := json.Marshal(rows)
		t.Fatalf("results = %s, want the one dns/forward row", b)
	}

	if code, resp := c.do("PATCH", "/api/discovery/scans/"+scanID+"/results/"+rid, map[string]any{"curateState": "selected"}); code != 200 {
		t.Fatalf("tick: %d %v", code, resp)
	}
	if code, resp := c.do("POST", "/api/discovery/scans/"+scanID+"/promote", promoteBody(rid)); code != 200 {
		t.Fatalf("add: %d %v", code, resp)
	}
	b, _ := json.Marshal(storedDash(t, db, "d1"))
	if !strings.Contains(string(b), "https://grafana.example.lan/") {
		t.Fatalf("no tile for the old row: %s", b)
	}
	if res, err := st.GetResult(scanID, rid); err != nil || res.CurateState != discovery.CuratePromoted {
		t.Fatalf("row %v %v, want added", res, err)
	}
}
