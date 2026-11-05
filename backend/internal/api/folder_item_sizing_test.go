package api

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// A folder's itemSizing ("own": each item at its own size; "one": all at
// contentSize) and its 3 × 3 closed preview (minimisedIcon "contents9") save;
// any other itemSizing is refused by name with nothing stored; Discovery
// promote makes its folders "own" (a folder made in 3.2).

func TestPut_FolderItemSizingOwnOneSaved(t *testing.T) {
	for _, v := range []string{"own", "one"} {
		t.Run(v, func(t *testing.T) {
			router, db := setupTestRouter(t)
			c := newClient(t, router)
			seed(t, db)
			d := v3Body(t, c, "d1")
			f := firstFolder(d)
			f["itemSizing"] = v
			f["minimisedIcon"] = "contents9"
			if code, resp := v3Put(c, "d1", d, 1); code != 200 {
				t.Fatalf("save: %d %v", code, resp)
			}
			got := findNode(storedDash(t, db, "d1"), f["id"].(string))[0]
			if got["itemSizing"] != v || got["minimisedIcon"] != "contents9" {
				t.Errorf("stored itemSizing %v minimisedIcon %v, want %s and contents9", got["itemSizing"], got["minimisedIcon"], v)
			}
		})
	}
}

func TestPut_FolderItemSizingOtherValuesRefused(t *testing.T) {
	for _, bad := range []interface{}{"each", "", 2, "<b>"} {
		router, db := setupTestRouter(t)
		c := newClient(t, router)
		seed(t, db)
		d := v3Body(t, c, "d1")
		firstFolder(d)["itemSizing"] = bad
		before := storedRaw(db)
		code, resp := v3Put(c, "d1", d, 1)
		if code != 400 {
			t.Fatalf("itemSizing %#v: code %d %v, want 400", bad, code, resp)
		}
		if msg := apiErrorText(resp); !strings.Contains(msg, "itemSizing") {
			t.Errorf("itemSizing %#v: message %q does not name itemSizing", bad, msg)
		}
		if storedRaw(db) != before {
			t.Errorf("itemSizing %#v: a refused save changed the stored document", bad)
		}
	}
}

func TestPromote_CreatesOwnSizedFolder(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	scanID, rid := seedScan(t, db)
	if code, resp := c.do("POST", "/api/discovery/scans/"+scanID+"/promote", promoteBody(rid)); code != 200 {
		t.Fatalf("promote: %d %v", code, resp)
	}
	n := 0
	for _, k := range storedDash(t, db, "d1")["tabs"].([]any)[0].(configdoc.Obj)["root"].(configdoc.Obj)["children"].([]any) {
		f := k.(configdoc.Obj)
		if f["kind"] != "folder" || f["id"] == "g1" {
			continue
		}
		n++
		if f["itemSizing"] != "own" {
			t.Errorf("promoted folder %v itemSizing %v, want own", f["name"], f["itemSizing"])
		}
	}
	if n == 0 {
		t.Fatal("promote created no folder")
	}
}

// putSmallOwnFolder adds to d1's tab an own-size folder of Small tiles in a
// 4×6 box (the Small minimum), clear of everything, named name.
func putSmallOwnFolder(t *testing.T, c *apiClient, name string) {
	t.Helper()
	d := v3Body(t, c, "d1")
	root := rootOf(d)
	kids := root["children"].([]interface{})
	root["children"] = append(kids, map[string]interface{}{
		"id": "smallown", "kind": "folder", "name": name, "display": "expanded", "size": "medium",
		"contentSize": "small", "itemSizing": "own",
		"placement": map[string]interface{}{"x": 40, "y": 60, "w": 4, "h": 6},
		"content": map[string]interface{}{"children": []interface{}{map[string]interface{}{
			"id": "s1", "kind": "tile", "type": "link", "name": "S1", "url": "http://s1.invalid", "openMode": "newtab", "size": "small"}}},
	})
	if code, resp := v3Put(c, "d1", d, 1); code != 200 {
		t.Fatalf("put: %d %v", code, resp)
	}
}

// Promoting Medium tiles into an own-size folder of Small tiles raises its
// minimum; the promote grows its box (as a transfer does), never refused for it.
func TestPromote_IntoSmallOwnFolderGrowsItsBox(t *testing.T) {
	for _, how := range []string{"picked folder", "same-named category folder"} {
		t.Run(how, func(t *testing.T) {
			router, db := setupTestRouter(t)
			c := newClient(t, router)
			seed(t, db)
			putSmallOwnFolder(t, c, "Other") // the category the seeded result is in
			scanID, rid := seedScan(t, db)
			body := promoteBody(rid)
			if how == "picked folder" {
				body["target"].(map[string]interface{})["folderId"] = "smallown"
			}
			if code, resp := c.do("POST", "/api/discovery/scans/"+scanID+"/promote", body); code != 200 {
				t.Fatalf("promote: %d %v", code, resp)
			}
			f := findNode(storedDash(t, db, "d1"), "smallown")[0]
			if n := len(f["content"].(configdoc.Obj)["children"].([]any)); n != 2 {
				t.Fatalf("folder holds %d items, want 2 (the promoted tile went in)", n)
			}
			p := f["placement"].(configdoc.Obj)
			if p["w"] != 6.0 || p["h"] != 8.0 {
				t.Errorf("box %v×%v, want 6×8 (the Medium minimum)", p["w"], p["h"])
			}
		})
	}
}
