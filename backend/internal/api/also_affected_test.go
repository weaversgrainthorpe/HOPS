package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// GET /api/also-affected: the other sign-ins (this one left out) with when each was last used, and
// the dashboards being edited, saying whether by this browser. Admin only.
func TestAlsoAffected(t *testing.T) {
	r, h, a, b, clk := leaseSetupTables(t)
	_ = r
	code, resp := a.do("GET", "/api/also-affected", nil)
	if code != 200 {
		t.Fatalf("%d %v", code, resp)
	}
	others, _ := resp["otherSignIns"].([]interface{})
	if len(others) != 1 {
		t.Fatalf("a sees b only: %v", resp)
	}
	if at, _ := others[0].(map[string]interface{})["lastActive"].(string); at == "" {
		t.Fatalf("no last active: %v", others)
	} else if _, err := time.Parse(time.RFC3339, at); err != nil {
		t.Fatalf("last active %q: %v", at, err)
	}
	if ed, _ := resp["editing"].([]interface{}); len(ed) != 0 {
		t.Fatalf("nothing is edited: %v", ed)
	}

	clk.add(time.Second)
	take(t, a, "d1", true)
	_, resp = a.do("GET", "/api/also-affected", nil)
	ed, _ := resp["editing"].([]interface{})
	if len(ed) != 1 {
		t.Fatalf("editing: %v", resp)
	}
	e := ed[0].(map[string]interface{})
	if e["dashboardId"] != "d1" || e["dashboardName"] != "First" || e["here"] != true {
		t.Fatalf("a's own edit: %v", e)
	}
	_, resp = b.do("GET", "/api/also-affected", nil)
	e = resp["editing"].([]interface{})[0].(map[string]interface{})
	if e["here"] != false {
		t.Fatalf("seen from b, the edit is in another browser: %v", e)
	}

	anon := httptest.NewRecorder()
	h.ServeHTTP(anon, httptest.NewRequest("GET", "/api/also-affected", nil))
	if anon.Code != http.StatusUnauthorized {
		t.Fatalf("signed out: %d", anon.Code)
	}
	if code, _ := a.do("POST", "/api/also-affected", nil); code != http.StatusMethodNotAllowed {
		t.Fatalf("POST: %d", code)
	}
}
