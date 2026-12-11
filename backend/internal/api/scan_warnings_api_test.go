package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// Task 161 fix round (I3, I4): a scan's answer carries namesMissing (typed,
// from a saved warning's kind, never its words) and warningsNotKept (why its
// warnings may be missing), apart from the warnings themselves.
func TestScanAnswerWarningFlags(t *testing.T) {
	c, r, db := newFileSitesClient(t)
	st := r.discoveryStore
	if _, err := st.CreateScan("f1", "192.0.2.0/24", discovery.IntensityLight, "", 0); err != nil {
		t.Fatal(err)
	}
	if err := st.SetScanState("f1", discovery.StateComplete, ""); err != nil {
		t.Fatal(err)
	}
	get := func() map[string]interface{} {
		t.Helper()
		w := c.do(http.MethodGet, "/api/discovery/scans/f1", nil)
		var m map[string]interface{}
		if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	if m := get(); m["namesMissing"] != false || m["warningsNotKept"] != "" {
		t.Errorf("clean scan: %v %v", m["namesMissing"], m["warningsNotKept"])
	}
	if err := seedOldScanWarning(db, "f1", discovery.WarningKindNamesMissing, "Any words at all."); err != nil {
		t.Fatal(err)
	}
	if m := get(); m["namesMissing"] != true {
		t.Errorf("names missing not said: %v", m["namesMissing"])
	}
	if _, err := db.Exec(`UPDATE scans SET keeps_warnings = 0 WHERE id = 'f1'`); err != nil {
		t.Fatal(err)
	}
	m := get()
	if m["warningsNotKept"] != "older" {
		t.Errorf("older scan: %v", m["warningsNotKept"])
	}
	for _, w := range m["warnings"].([]interface{}) {
		if w != "Any words at all." {
			t.Errorf("the older-scan note is in the warnings: %q", w)
		}
	}
}
