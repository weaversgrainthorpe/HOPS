package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// Task 114: Diagnostics gives each address a scan left out (answered, but
// not with a web page), with its address, port and reason. A list that
// can't be read is said, never sent as "none".
func TestDiagnosticsListsLeftOut(t *testing.T) {
	c, r, db := newFileSitesClient(t)
	if _, err := r.discoveryStore.CreateScan("s1", "192.0.2.0/24", discovery.IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	if err := r.discoveryStore.InsertLeftOut(&discovery.LeftOut{ScanID: "s1", Host: "192.0.2.11", Port: 8000,
		URL: "http://192.0.2.11:8000", Reason: "Answered, but not with a web page (405 Method Not Allowed)"}); err != nil {
		t.Fatal(err)
	}
	w := c.do(http.MethodGet, "/api/discovery/diagnostics", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	var out struct {
		LeftOut      []discovery.LeftOut `json:"leftOut"`
		LeftOutError string              `json:"leftOutError"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.LeftOut) != 1 || out.LeftOut[0].Host != "192.0.2.11" || out.LeftOut[0].Port != 8000 ||
		!strings.Contains(out.LeftOut[0].Reason, "405 Method Not Allowed") || out.LeftOutError != "" {
		t.Fatalf("diagnostics = %s", w.Body.String())
	}

	// The list can't be read: said, with no empty list sent.
	if _, err := db.Exec(`DROP TABLE scan_left_out`); err != nil {
		t.Fatal(err)
	}
	w = c.do(http.MethodGet, "/api/discovery/diagnostics", nil)
	var raw map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &raw)
	if _, ok := raw["leftOut"]; ok || !strings.HasPrefix(raw["leftOutError"].(string), "Couldn't load the addresses that weren't listed") {
		t.Fatalf("unreadable list = %s", w.Body.String())
	}
}
