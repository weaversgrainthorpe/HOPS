package api

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// The transfer applies the editor's folder rules: a folder landing on a tab
// drops its openSize (a tab folder's open size is its placement); a folder
// landing in a folder is stored closed (only one can be open in a folder).

// putSubOpenSize gives d1's inner folder "Sub" (inside "Outer") an openSize.
func putSubOpenSize(t *testing.T, c *apiClient) {
	t.Helper()
	d := v3Body(t, c, "d1")
	kids := rootOf(d)["children"].([]interface{})
	outer := kids[len(kids)-1].(map[string]interface{})
	sub := outer["content"].(map[string]interface{})["children"].([]interface{})[0].(map[string]interface{})
	sub["openSize"] = map[string]interface{}{"rows": 3, "cols": 4}
	if code, r := v3Put(c, "d1", d, 2); code != 200 {
		t.Fatalf("%d %v", code, r)
	}
}

func TestTransfer_InnerFolderOntoTabDropsOpenSize(t *testing.T) {
	for _, mode := range []string{"move", "copy"} {
		t.Run(mode, func(t *testing.T) {
			router, db := setupTestRouter(t)
			c := newClient(t, router)
			seed(t, db)
			addD2(t, db)
			putFolderWithLargeSub(t, c)
			putSubOpenSize(t, c)
			code, resp := c.do("POST", "/api/dashboards/transfer", transferBody(map[string]interface{}{
				"mode": mode, "sourceRevision": 3, "nodeIds": []string{"sub"},
				"target": map[string]interface{}{"tabId": "d2-t1"}}))
			if code != 200 {
				t.Fatalf("%d %v", code, resp)
			}
			var sub configdoc.Obj
			for _, k := range rootOf(storedDashboards(storedDoc(t, db))["d2"])["children"].([]any) {
				if m := k.(configdoc.Obj); m["name"] == "Sub" {
					sub = m
				}
			}
			if sub == nil {
				t.Fatal("Sub not on d2's tab")
			}
			if _, has := sub["openSize"]; has {
				t.Errorf("Sub on a tab kept openSize %v", sub["openSize"])
			}
		})
	}
}

func TestTransfer_OpenFoldersIntoFolderAreClosed(t *testing.T) {
	for _, mode := range []string{"move", "copy"} {
		t.Run(mode, func(t *testing.T) {
			router, db := setupTestRouter(t)
			c := newClient(t, router)
			seed(t, db)
			addD2(t, db)
			putFolderWithLargeSub(t, c) // d1 now holds two open tab-level folders: g1 and outer
			code, resp := c.do("POST", "/api/dashboards/transfer", transferBody(map[string]interface{}{
				"mode": mode, "sourceRevision": 2, "nodeIds": []string{"g1", "outer"},
				"target": map[string]interface{}{"tabId": "d2-t1", "folderId": "d2-g1"}}))
			if code != 200 {
				t.Fatalf("%d %v", code, resp)
			}
			g := findNode(storedDashboards(storedDoc(t, db))["d2"], "d2-g1")[0]
			n := 0
			for _, k := range g["content"].(configdoc.Obj)["children"].([]any) {
				m := k.(configdoc.Obj)
				if m["kind"] != "folder" {
					continue
				}
				n++
				if m["display"] != "collapsed" {
					t.Errorf("folder %v in a folder has display %v, want collapsed", m["name"], m["display"])
				}
				if _, has := m["placement"]; has {
					t.Errorf("folder %v in a folder kept a placement", m["name"])
				}
			}
			if n != 2 {
				t.Fatalf("%d folders landed, want 2", n)
			}
		})
	}
}

// A transfer error about an item names it by its name, not its id.
func TestTransfer_ErrorsNameItemsByName(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addD2(t, db)
	putFolderWithLargeSub(t, c)
	code, resp := c.do("POST", "/api/dashboards/transfer", transferBody(map[string]interface{}{
		"sourceRevision": 2, "nodeIds": []string{"outer", "sub"}}))
	if code != 400 {
		t.Fatalf("code %d %v, want 400", code, resp)
	}
	msg, _ := resp["error"].(string)
	if !strings.Contains(msg, "Outer") || strings.Contains(msg, "outer") {
		t.Errorf("message %q should name the folder Outer, not its id", msg)
	}
}

func TestTabSpan_UnknownSizeNamesItemAndAllSizes(t *testing.T) {
	_, _, ae := tabSpan(configdoc.Obj{"id": "x-1", "name": "Router", "kind": "tile", "size": "huge"})
	if ae == nil {
		t.Fatal("no error for an unknown size")
	}
	for _, part := range []string{`"Router"`, "smallplus", "mediumplus", "large"} {
		if !strings.Contains(ae.Error(), part) {
			t.Errorf("message %q lacks %s", ae.Error(), part)
		}
	}
	if strings.Contains(ae.Error(), "x-1") {
		t.Errorf("message %q names the id", ae.Error())
	}
}
