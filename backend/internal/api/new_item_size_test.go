package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

func putNewItemSize(c *apiClient, d map[string]interface{}, v interface{}) (int, map[string]interface{}) {
	d["newItemSize"] = v
	return c.do("PUT", "/api/dashboards/d1", map[string]interface{}{"schema": 3, "dashboard": d, "revision": 1, "layoutVersion": configdoc.LayoutVersion})
}

// New item size (2026-11-08): a dashboard field, one of the known sizes; saves and survives export/import; anything
// else is refused by name. On the tables (phase 3.9 b12u): the export imported as a second dashboard (Keep both), and
// both keep the size.
func TestDashboard_NewItemSizeSavesAndRoundTrips(t *testing.T) {
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	session, csrf := loginTestUserWithCSRF(t, router)
	d := wireOf(t, router, session, "d1")
	d["newItemSize"] = "large"
	code, resp := send(t, router, http.MethodPut, "/api/dashboards/d1", saveBody(d, d["revision"]), session, csrf)
	if code != 200 {
		t.Fatalf("save: %d %v", code, resp)
	}
	if got := wireOf(t, router, session, "d1")["newItemSize"]; got != "large" {
		t.Fatalf("stored newItemSize = %v", got)
	}
	code, resp = chooseTables(t, c, c.export("?scope=dashboards"), "keep")
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	got := exportedDashboards(t, c)
	if len(got) != 2 {
		t.Fatalf("want the dashboard and its imported copy, got %d", len(got))
	}
	for _, x := range got {
		if x["newItemSize"] != "large" {
			t.Errorf("a dashboard lost newItemSize: %v", x)
		}
	}
}

func TestDashboard_NewItemSizeRefusedWhenNotAKnownSize(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	for _, bad := range []interface{}{"huge", "", 3, true} {
		d := v3BodyOldForB5e(t, c, "d1")
		logs := problemLog(t)
		code, resp := putNewItemSize(c, d, bad)
		if code != 400 {
			t.Fatalf("%v: want 400, got %d %v", bad, code, resp)
		}
		// HOPS's own check: the refusal in plain words, the dashboard and the field in the log (review 3.6c list r17,
		// R17-2).
		refusedByTheCheck(t, fmt.Sprint(bad), fmt.Sprint(resp["error"]), logs, "newItemSize")
		if !strings.Contains(logs.String(), "d1") {
			t.Errorf("%v: the log must name the dashboard: %s", bad, logs)
		}
	}
}
