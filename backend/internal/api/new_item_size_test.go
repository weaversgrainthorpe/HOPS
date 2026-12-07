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

// A promote is never refused for room: when the added Large tiles raise the folder's minimum, the
// neighbour in the way is pushed directly below it (the editor's push-below rule), 200.
func TestPromote_LargeIntoBoxedInFolderPushesNeighbourBelow(t *testing.T) {
	for _, picked := range []bool{false, true} {
		name := "existing category folder"
		if picked {
			name = "picked folder"
		}
		t.Run(name, func(t *testing.T) {
			router, db := setupTestRouter(t)
			c := newClient(t, router)
			seed(t, db)
			d := v3Body(t, c, "d1")
			d["newItemSize"] = "large"
			mk := func(id, nm string, x, y, w, h int) map[string]interface{} {
				return map[string]interface{}{"id": id, "kind": "tile", "type": "link", "name": nm, "url": "https://" + id + ".example.lan/",
					"openMode": "newtab", "size": "medium", "order": 0, "placement": map[string]interface{}{"x": x, "y": y, "w": w, "h": h}}
			}
			folder := map[string]interface{}{
				"id": "boxf", "kind": "folder", "name": "Other", "display": "expanded", "size": "medium", "contentSize": "medium",
				"itemSizing": "own", "shape": "rounded", "showTitle": true,
				"placement": map[string]interface{}{"x": 0, "y": 0, "w": 12, "h": 8},
				"content":   map[string]interface{}{"children": []interface{}{}},
			}
			neighbour := mk("below1", "Below", 0, 8, 4, 4)
			d["tabs"].([]interface{})[0].(map[string]interface{})["root"] = map[string]interface{}{"columns": 48, "children": []interface{}{folder, neighbour}}
			if code, resp := c.do("PUT", "/api/dashboards/d1", map[string]interface{}{"schema": 3, "dashboard": d, "revision": 1, "layoutVersion": configdoc.LayoutVersion}); code != 200 {
				t.Fatalf("setup: %d %v", code, resp)
			}
			scanID, rid := seedScan(t, db)
			body := promoteBody(rid)
			if picked {
				body["target"].(map[string]interface{})["folderId"] = "boxf"
			}
			if code, resp := c.do("POST", "/api/discovery/scans/"+scanID+"/promote", body); code != 200 {
				t.Fatalf("promote must not be refused for room: %d %v", code, resp)
			}
			root := storedDash(t, db, "d1")["tabs"].([]interface{})[0].(map[string]interface{})["root"].(map[string]interface{})
			var fp, np map[string]interface{}
			for _, ch := range root["children"].([]interface{}) {
				n := ch.(map[string]interface{})
				switch n["id"] {
				case "boxf":
					fp = n["placement"].(map[string]interface{})
					tiles := n["content"].(map[string]interface{})["children"].([]interface{})
					if len(tiles) != 1 || tiles[0].(map[string]interface{})["size"] != "large" {
						t.Fatalf("folder tiles = %v", tiles)
					}
				case "below1":
					np = n["placement"].(map[string]interface{})
				}
			}
			if fp == nil || np == nil {
				t.Fatal("folder or neighbour missing")
			}
			if fp["h"].(float64) <= 8 {
				t.Fatalf("folder did not grow: %v", fp)
			}
			if np["y"].(float64) != fp["y"].(float64)+fp["h"].(float64) {
				t.Errorf("neighbour y = %v, want directly below the folder (%v)", np["y"], fp["y"].(float64)+fp["h"].(float64))
			}
		})
	}
}
