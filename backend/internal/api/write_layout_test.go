package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"testing"
)

func sameAsStored(t *testing.T, what string, resp map[string]interface{}, c *apiClient) {
	t.Helper()
	view := getView(t, c)
	delete(view, "restartPortWaiting") // what an admin's read says about Restart HOPS (csp.go), not the layout
	delete(view, "notices")            // the admin's notices beside the dashboards (an admin's read), not the layout
	b1, _ := json.Marshal(resp["layout"])
	b2, _ := json.Marshal(view)
	var a, b interface{}
	_ = json.Unmarshal(b1, &a)
	_ = json.Unmarshal(b2, &b)
	if resp["layout"] == nil || !reflect.DeepEqual(a, b) {
		t.Fatalf("%s: response layout differs from stored layout\nresp: %s\nstored: %s", what, b1, b2)
	}
}

// On the tables (phase 3.9 b12y): every write's answer carries the dashboards as they are now, the same as a fresh read.
func TestWriteResponsesCarryFreshLayout(t *testing.T) {
	r, router, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	session, csrf := loginTestUserWithCSRF(t, router)

	// POST /api/dashboards
	code, resp := c.do("POST", "/api/dashboards", map[string]interface{}{"name": "Created", "path": "/created"})
	if code != 200 {
		t.Fatalf("create: %d %v", code, resp)
	}
	sameAsStored(t, "POST /api/dashboards", resp, c)
	created := resp["id"].(string)

	// PUT /api/dashboards/order
	code, resp = c.do("PUT", "/api/dashboards/order", map[string]interface{}{"order": []string{created, "d1"}})
	if code != 200 {
		t.Fatalf("order: %d %v", code, resp)
	}
	sameAsStored(t, "PUT /api/dashboards/order", resp, c)

	// PUT /api/dashboards/{id}
	d := wireOf(t, router, session, "d1")
	rev := d["revision"].(float64)
	d["name"] = "Renamed"
	code, resp = send(t, router, http.MethodPut, "/api/dashboards/d1", saveBody(d, rev), session, csrf)
	if code != 200 || resp["revision"] != rev+1 {
		t.Fatalf("put dashboard: %d %v", code, resp)
	}
	sameAsStored(t, "PUT /api/dashboards/{id}", resp, c)
	if layoutDashName(resp, "d1") != "Renamed" {
		t.Fatalf("response layout is stale: %v", layoutDashName(resp, "d1"))
	}

	// PUT the dashboard with a settings change
	d = wireOf(t, router, session, "d1")
	d["settings"] = map[string]any{"statusCheckIntervalMinutes": 7}
	code, resp = send(t, router, http.MethodPut, "/api/dashboards/d1", saveBody(d, rev+1), session, csrf)
	if code != 200 || resp["revision"] != rev+2 {
		t.Fatalf("settings: %d %v", code, resp)
	}
	sameAsStored(t, "PUT with settings", resp, c)

	// Import: its answer is the result list, not the dashboards (decided, phase 3.9 b12y: the Import dialog reads them
	// afresh after an import, onImportSuccess; ImportResult has no layout), so the next write's answer must hold what it
	// brought in.
	code, resp = c.importFile(fileBytes(t, exportAllOf(t, r)))
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	if lay, _ := resp["layout"].(map[string]interface{}); lay != nil {
		sameAsStored(t, "import", resp, c)
	}

	// DELETE
	code, resp = c.do("DELETE", fmt.Sprintf("/api/dashboards/d1?revision=%d", int(rev+2)), nil)
	if code != 200 {
		t.Fatalf("delete: %d %v", code, resp)
	}
	sameAsStored(t, "DELETE", resp, c)
	if layoutDashName(resp, "d1") != "" {
		t.Fatal("deleted dashboard still in response layout")
	}
	if layoutDashName(resp, created) != "Created" || layoutDashNamed(resp, "Renamed (2)") == "" || layoutDashNamed(resp, "Created (2)") == "" {
		t.Fatalf("the imported dashboards aren't in the next write's layout: %v", resp["layout"])
	}
}

func layoutDashName(resp map[string]interface{}, id string) string {
	lay, _ := resp["layout"].(map[string]interface{})
	ds, _ := lay["dashboards"].([]interface{})
	for _, d := range ds {
		m := d.(map[string]interface{})
		if m["id"] == id {
			n, _ := m["name"].(string)
			return n
		}
	}
	return ""
}

// layoutDashNamed is the id of the dashboard called name in resp's layout ("" when none).
func layoutDashNamed(resp map[string]interface{}, name string) string {
	lay, _ := resp["layout"].(map[string]interface{})
	ds, _ := lay["dashboards"].([]interface{})
	for _, d := range ds {
		if m := d.(map[string]interface{}); m["name"] == name {
			id, _ := m["id"].(string)
			return id
		}
	}
	return ""
}
