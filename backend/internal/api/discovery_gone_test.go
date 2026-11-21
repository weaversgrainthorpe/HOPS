package api

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// An old-scan case: a ticked result that a scan from before Task 110 replaced
// (its home-domain guess took the row's place; scans no longer do this) is
// refused in one message that names it by its name and address, never by
// id, and nothing is added.
func TestDiscoveryAdd_GoneResultNamedNotByID(t *testing.T) {
	_, router, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, router)
	seed(t, db)
	scanID, rid := seedIconScan(t, db, "proxmox")
	const goneID = "f35cb13cff411f6b"
	// As a scan from before Task 110 with a home domain recorded it.
	if _, err := db.Exec(`INSERT INTO scan_replaced_results (old_id, scan_id, name, url, by_id, by_name, by_url)
		VALUES (?, ?, 'Grafana', 'http://192.0.2.40:3000/', 'new-1', 'Grafana', 'https://grafana.example.lan/')`, goneID, scanID); err != nil {
		t.Fatal(err)
	}
	body := promoteBody(rid)
	body["resultIds"] = []string{rid, goneID, "another-gone"}
	before := storedDash(t, db, "d1")["revision"]
	code, resp := c.do("POST", "/api/discovery/scans/"+scanID+"/promote", body)
	msg, _ := resp["error"].(string)
	if code != 409 || resp["code"] != "results_gone" {
		t.Fatalf("promote: %d %v, want 409 results_gone", code, resp)
	}
	for _, want := range []string{"2 of the results are no longer there", `"Grafana" at http://192.0.2.40:3000/ (now "Grafana" at https://grafana.example.lan/)`, "and 1 more was removed", "Nothing was added."} {
		if !strings.Contains(msg, want) {
			t.Errorf("message %q lacks %q", msg, want)
		}
	}
	if strings.Contains(msg, goneID) || strings.Contains(msg, "another-gone") {
		t.Errorf("message shows a raw id: %q", msg)
	}
	if storedDash(t, db, "d1")["revision"] != before {
		t.Error("something was written")
	}
	if res, _ := discovery.NewStore(db).GetResult(scanID, rid); res.CurateState == discovery.CuratePromoted {
		t.Error("the remaining row was marked added")
	}

	// A row edit on it: the same words, a 404.
	code, resp = c.do("PATCH", "/api/discovery/scans/"+scanID+"/results/"+goneID, map[string]any{"curateState": "selected"})
	msg, _ = resp["error"].(string)
	if code != 404 || resp["code"] != "results_gone" || !strings.Contains(msg, `1 of the results is no longer there: the scan replaced "Grafana" at http://192.0.2.40:3000/`) || strings.Contains(msg, goneID) {
		t.Fatalf("patch: %d %q", code, msg)
	}

	// The results list says which rows were replaced, and by what.
	code, resp = c.do("GET", "/api/discovery/scans/"+scanID, nil)
	rep, _ := resp["replaced"].(map[string]any)[goneID].(map[string]any)
	if code != 200 || rep["byId"] != "new-1" {
		t.Fatalf("get: %d replaced = %v", code, resp["replaced"])
	}
}
