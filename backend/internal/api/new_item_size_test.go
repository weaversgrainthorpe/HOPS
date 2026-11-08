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
		code, resp := putNewItemSize(c, d, bad)
		if code != 400 {
			t.Fatalf("%v: want 400, got %d %v", bad, code, resp)
		}
		if msg := strings.ToLower(fmt.Sprint(resp)); !strings.Contains(msg, "newitemsize") || !strings.Contains(msg, "d1") {
			t.Errorf("%v: refusal must name the dashboard and field: %v", bad, resp)
		}
	}
}

// Discovery "add as tile" is a new item too: the new category folder is closed at the target dashboard's
// New item size and its tiles are made at it (contentSize stays Medium, itemSizing own); missing = Medium.
func TestPromote_UsesTheDashboardsNewItemSize(t *testing.T) {
	for _, want := range []string{"", "large", "small"} {
		t.Run("size="+want, func(t *testing.T) {
			router, db := setupTestRouter(t)
			c := newClient(t, router)
			seed(t, db)
			if want != "" {
				if code, resp := putNewItemSize(c, v3Body(t, c, "d1"), want); code != 200 {
					t.Fatalf("set size: %d %v", code, resp)
				}
			} else {
				want = "medium"
			}
			scanID, rid := seedScan(t, db)
			if code, resp := c.do("POST", "/api/discovery/scans/"+scanID+"/promote", promoteBody(rid)); code != 200 {
				t.Fatalf("promote: %d %v", code, resp)
			}
			root := storedDash(t, db, "d1")["tabs"].([]interface{})[0].(map[string]interface{})["root"].(map[string]interface{})
			for _, ch := range root["children"].([]interface{}) {
				f := ch.(map[string]interface{})
				if f["kind"] != "folder" || f["name"] != "Other" {
					continue
				}
				if f["size"] != want || f["contentSize"] != "medium" || f["itemSizing"] != "own" {
					t.Errorf("folder size/contentSize/itemSizing = %v/%v/%v, want %s/medium/own", f["size"], f["contentSize"], f["itemSizing"], want)
				}
				tile := f["content"].(map[string]interface{})["children"].([]interface{})[0].(map[string]interface{})
				if tile["size"] != want {
					t.Errorf("tile size = %v, want %s", tile["size"], want)
				}
				return
			}
			t.Fatal("no Other folder")
		})
	}
}
