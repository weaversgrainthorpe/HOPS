package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// Task 114: Diagnostics gives one scan's addresses left out (answered, but
// not with a web page): ?scan=<id>, else the newest scan's. Each has its
// address, port and reason. The scan's page gets their count. A list that
// can't be read is said, never sent as "none".
func TestDiagnosticsListsLeftOut(t *testing.T) {
	c, r, db := newFileSitesClient(t)
	if _, err := r.discoveryStore.CreateScan("s1", "192.0.2.0/24", discovery.IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE scans SET created_at = '2020-01-01T00:00:00Z' WHERE id = 's1'`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.discoveryStore.CreateScan("s2", "192.0.2.0/24", discovery.IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	for _, l := range []*discovery.LeftOut{
		{ScanID: "s1", Host: "192.0.2.11", Port: 8000, URL: "http://192.0.2.11:8000", Reason: "Answered, but not with a web page (405 Method Not Allowed)"},
		{ScanID: "s2", Host: "192.0.2.12", Port: 9100, URL: "http://192.0.2.12:9100", Reason: "Answered with data, not a web page"},
		{ScanID: "s2", Host: "192.0.2.13", Port: 22, URL: "http://192.0.2.13:22", Reason: "The port is open, but it didn't answer as a web page"},
	} {
		if err := r.discoveryStore.InsertLeftOut(l); err != nil {
			t.Fatal(err)
		}
	}
	type diag struct {
		LeftOut      []discovery.LeftOut `json:"leftOut"`
		LeftOutScan  *discovery.Scan     `json:"leftOutScan"`
		LeftOutError string              `json:"leftOutError"`
	}
	get := func(path string) diag {
		t.Helper()
		w := c.do(http.MethodGet, path, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: status %d: %s", path, w.Code, w.Body.String())
		}
		var d diag
		if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	// The newest scan by default.
	d := get("/api/discovery/diagnostics")
	if d.LeftOutScan == nil || d.LeftOutScan.ID != "s2" || len(d.LeftOut) != 2 || d.LeftOutError != "" {
		t.Fatalf("default = %+v", d)
	}
	// The scan asked for.
	d = get("/api/discovery/diagnostics?scan=s1")
	if d.LeftOutScan.ID != "s1" || len(d.LeftOut) != 1 || d.LeftOut[0].Port != 8000 || !strings.Contains(d.LeftOut[0].Reason, "405 Method Not Allowed") {
		t.Fatalf("s1 = %+v", d)
	}
	// A scan that is gone is said.
	d = get("/api/discovery/diagnostics?scan=gone")
	if d.LeftOut != nil || !strings.HasPrefix(d.LeftOutError, "That scan is no longer there") {
		t.Fatalf("gone = %+v", d)
	}
	// The scan's own page has the count.
	w := c.do(http.MethodGet, "/api/discovery/scans/s2", nil)
	var sc map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &sc)
	if sc["leftOutCount"] != float64(2) {
		t.Fatalf("scan page = %s", w.Body.String())
	}

	// The list can't be read: said, with no empty list sent, and no count.
	if _, err := db.Exec(`DROP TABLE scan_left_out`); err != nil {
		t.Fatal(err)
	}
	w = c.do(http.MethodGet, "/api/discovery/diagnostics", nil)
	var raw map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &raw)
	if _, ok := raw["leftOut"]; ok || !strings.HasPrefix(raw["leftOutError"].(string), "Couldn't load the addresses that weren't listed") {
		t.Fatalf("unreadable list = %s", w.Body.String())
	}
	w = c.do(http.MethodGet, "/api/discovery/scans/s2", nil)
	sc = nil
	_ = json.Unmarshal(w.Body.Bytes(), &sc)
	if _, ok := sc["leftOutCount"]; ok || !strings.HasPrefix(sc["leftOutError"].(string), "Couldn't count the answers that weren't web pages") {
		t.Fatalf("unreadable count = %s", w.Body.String())
	}
}
