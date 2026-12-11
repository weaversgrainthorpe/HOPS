package api

import (
	"fmt"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

func putNewItemSize(c *apiClient, d map[string]interface{}, v interface{}) (int, map[string]interface{}) {
	d["newItemSize"] = v
	return c.do("PUT", "/api/dashboards/d1", map[string]interface{}{"schema": 3, "dashboard": d, "revision": 1, "layoutVersion": configdoc.LayoutVersion})
}

// New item size (2026-11-08): a dashboard field, one of the known sizes; saves and survives export/import
// in JSON and YAML; anything else is refused by name.
func TestDashboard_NewItemSizeSavesAndRoundTrips(t *testing.T) {
	for _, q := range []string{"", "?format=yaml"} {
		t.Run("q"+q, func(t *testing.T) {
			router, db := setupTestRouter(t)
			c := newClient(t, router)
			seed(t, db)
			d := v3Body(t, c, "d1")
			code, resp := putNewItemSize(c, d, "large")
			if code != 200 {
				t.Fatalf("save: %d %v", code, resp)
			}
			if got := storedDoc(t, db)["dashboards"].([]interface{})[0].(map[string]interface{})["newItemSize"]; got != "large" {
				t.Fatalf("stored newItemSize = %v", got)
			}
			code, resp = c.importFile(c.export(q))
			if code != 200 {
				t.Fatalf("import: %d %v", code, resp)
			}
			for _, x := range storedDoc(t, db)["dashboards"].([]interface{}) {
				if x.(map[string]interface{})["newItemSize"] != "large" {
					t.Errorf("a dashboard lost newItemSize: %v", x)
				}
			}
		})
	}
}

func TestDashboard_NewItemSizeRefusedWhenNotAKnownSize(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	for _, bad := range []interface{}{"huge", "", 3, true} {
		d := v3Body(t, c, "d1")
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
