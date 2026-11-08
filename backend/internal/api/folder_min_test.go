package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// putFolderWithLargeSub saves into d1 a tab-level folder "Outer" holding a
// Small folder "Sub" whose contents are Large, so Outer's box is at its
// minimum: Large's 10×12 plus one inner chrome cell each way for Sub open
// (ruling E), and Sub's title bar across (11 cells, batch D2): 13×13.
func putFolderWithLargeSub(t *testing.T, c *apiClient) {
	t.Helper()
	d := v3Body(t, c, "d1")
	rootOf(d)["children"] = append(rootOf(d)["children"].([]interface{}), map[string]interface{}{
		"id": "outer", "kind": "folder", "name": "Outer", "display": "expanded",
		"size": "medium", "contentSize": "medium",
		"placement": map[string]interface{}{"x": 0, "y": 18, "w": 13, "h": 13},
		"content": map[string]interface{}{"children": []interface{}{map[string]interface{}{
			"id": "sub", "kind": "folder", "name": "Sub", "size": "small", "contentSize": "large",
			"content": map[string]interface{}{"children": []interface{}{inFolder(tileJSON("inner1", 0, 0))}}}}}})
	if code, r := v3Put(c, "d1", d, 1); code != 200 {
		t.Fatalf("%d %v", code, r)
	}
}

// A folder that comes out of a folder onto another dashboard's tab gets a box
// at least its minimum: Small with Large contents is
// 10×12, not size×3 by size×2 (6×4).
func TestTransfer_FolderOutOfFolderGetsMinimumBox(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addD2(t, db)
	putFolderWithLargeSub(t, c)
	code, resp := c.do("POST", "/api/dashboards/transfer", transferBody(map[string]interface{}{
		"sourceRevision": 2, "nodeIds": []string{"sub"}, "target": map[string]interface{}{"tabId": "d2-t1"}}))
	if code != 200 {
		t.Fatalf("%d %v", code, resp)
	}
	d2 := storedDashboards(storedDoc(t, db))["d2"]
	var sub configdoc.Obj
	for _, k := range d2["tabs"].([]any)[0].(configdoc.Obj)["root"].(configdoc.Obj)["children"].([]any) {
		if m := k.(configdoc.Obj); m["name"] == "Sub" {
			sub = m
		}
	}
	if sub == nil {
		t.Fatal("Sub not on d2's tab")
	}
	if _, _, w, h, _ := rect(sub["placement"]); w != 10 || h != 12 {
		t.Errorf("Sub's box %v, want 10×12 (its minimum for Large contents)", sub["placement"])
	}
}

// Into a folder on another dashboard: the receiving tab-level box grows to its
// new minimum when there is room, in the same write.
func TestTransfer_IntoFolderGrowsReceivingBox(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addD2(t, db)
	putFolderWithLargeSub(t, c)
	code, resp := c.do("POST", "/api/dashboards/transfer", transferBody(map[string]interface{}{
		"sourceRevision": 2, "nodeIds": []string{"sub"},
		"target": map[string]interface{}{"tabId": "d2-t1", "folderId": "d2-g1"}}))
	if code != 200 {
		t.Fatalf("%d %v", code, resp)
	}
	g := findNode(storedDashboards(storedDoc(t, db))["d2"], "d2-g1")[0]
	if _, _, w, h, _ := rect(g["placement"]); w < 13 || h < 13 {
		t.Errorf("receiving box %v, want at least 13×13 (Sub open inside it: ruling E, its bar: batch D2)", g["placement"])
	}
}

// Never refused for room: a transfer into a boxed-in folder grows it and pushes the neighbour in the
// way directly below it (the editor's push-below rule); 200.
func TestTransfer_IntoBoxedInFolderPushesNeighbourBelow(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addD2(t, db)
	putFolderWithLargeSub(t, c)
	// A tile right under d2's group blocks its growth downwards.
	d2 := v3Body(t, c, "d2")
	_, _, _, gh, _ := rect(configdoc.Obj(rootOf(d2)["children"].([]interface{})[0].(map[string]interface{})["placement"].(map[string]interface{})))
	blocker := tileJSON("blocker", 0, 0)
	blocker["placement"].(map[string]interface{})["y"] = int(gh)
	rootOf(d2)["children"] = append(rootOf(d2)["children"].([]interface{}), blocker)
	if code, r := v3Put(c, "d2", d2, 1); code != 200 {
		t.Fatalf("%d %v", code, r)
	}
	code, resp := c.do("POST", "/api/dashboards/transfer", transferBody(map[string]interface{}{
		"sourceRevision": 2, "targetRevision": 2, "nodeIds": []string{"sub"},
		"target": map[string]interface{}{"tabId": "d2-t1", "folderId": "d2-g1"}}))
	if code != 200 {
		t.Fatalf("a transfer is never refused for room: %d %v", code, resp)
	}
	dash := storedDashboards(storedDoc(t, db))["d2"]
	g := findNode(dash, "d2-g1")[0]
	_, gy, _, newH, _ := rect(g["placement"])
	if newH <= gh {
		t.Fatalf("the folder did not grow: %v", g["placement"])
	}
	_, by, _, _, _ := rect(findNode(dash, "blocker")[0]["placement"])
	if by != gy+newH {
		t.Errorf("neighbour y = %v, want directly below the folder (%v)", by, gy+newH)
	}
}

// PUT and import refuse a folder box below its minimum (400), naming it.
func TestPut_UndersizedFolderBoxRefused(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	d := v3Body(t, c, "d1")
	g := rootOf(d)["children"].([]interface{})[0].(map[string]interface{})
	g["placement"] = map[string]interface{}{"x": 0, "y": 0, "w": 48, "h": 6}
	code, resp := v3Put(c, "d1", d, 1)
	if code != 400 {
		t.Fatalf("code %d %v, want 400", code, resp)
	}
	msg, _ := resp["error"].(string)
	for _, part := range []string{"48×6", "6×8"} {
		if !strings.Contains(msg, part) {
			t.Errorf("message %q does not name %q", msg, part)
		}
	}
}

// A HOPS export whose folder box is below its minimum (hand-made, or stored
// before the minimum) is enlarged on import, its neighbour pushed aside, and
// the import result lists it — never imported squashed, never silent.
func TestImport_V3UndersizedFolderEnlargedAndListed(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	var env map[string]interface{}
	if err := json.Unmarshal(c.export(""), &env); err != nil {
		t.Fatal(err)
	}
	cfg := env["config"].(map[string]interface{})
	d := cfg["dashboards"].([]interface{})[0].(map[string]interface{})
	root := d["tabs"].([]interface{})[0].(map[string]interface{})["root"].(map[string]interface{})
	var kids []interface{}
	for _, k := range root["children"].([]interface{}) {
		if k.(map[string]interface{})["kind"] == "folder" {
			g := k.(map[string]interface{})
			g["name"] = "Media"
			g["contentSize"] = "medium"
			g["placement"] = map[string]interface{}{"x": 0, "y": 0, "w": 4, "h": 8}
			kids = append(kids, g)
			break
		}
	}
	if len(kids) == 0 {
		t.Fatal("seed has no tab-level folder")
	}
	kids = append(kids, tileJSON("neighbour", 0, 4))
	root["children"] = kids
	code, resp := c.importFile(v3ExportOf(t, cfg))
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	msg, _ := resp["message"].(string)
	if !strings.Contains(msg, `Folder "Media" was smaller than it can be drawn (4×8); it was enlarged to 6×8`) {
		t.Errorf("message does not say the folder was enlarged: %q", msg)
	}
	list, _ := resp["foldersEnlarged"].([]interface{})
	if len(list) != 1 {
		t.Fatalf("foldersEnlarged %v, want one entry", resp["foldersEnlarged"])
	}
	ds := dashList(storedDoc(t, db))
	imp := ds[len(ds)-1]
	kidsOut := imp["tabs"].([]any)[0].(configdoc.Obj)["root"].(configdoc.Obj)["children"].([]any)
	var gx, gy, gw, gh, nx, ny, nw, nh float64
	for _, k := range kidsOut {
		m := k.(configdoc.Obj)
		x, y, w, h, _ := rect(m["placement"])
		if m["kind"] == "folder" {
			gx, gy, gw, gh = x, y, w, h
		} else {
			nx, ny, nw, nh = x, y, w, h
		}
	}
	if gw != 6 || gh != 8 {
		t.Errorf("folder box %v×%v, want 6×8", gw, gh)
	}
	if nx < gx+gw && gx < nx+nw && ny < gy+gh && gy < ny+nh {
		t.Errorf("neighbour (%v,%v %v×%v) still overlaps the enlarged folder", nx, ny, nw, nh)
	}
}

// A v2 import converts every group to at least its minimum box, so nothing
// needs enlarging; the result still carries the (empty) list.
func TestImport_V2GroupsAreNeverUndersized(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	v2 := []byte(`{"dashboards":[{"id":"x","name":"X","path":"/x","order":0,"tabs":[{"id":"t","name":"T","order":0,
	  "groups":[{"id":"g","name":"Media","order":0,"width":"third","entries":[{"id":"e","name":"A","url":"https://a","order":0}]}]}]}]}`)
	code, resp := c.importFile(v2)
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	if l, ok := resp["foldersEnlarged"].([]interface{}); !ok || len(l) != 0 {
		t.Errorf("foldersEnlarged %v, want an empty list", resp["foldersEnlarged"])
	}
	ds := dashList(storedDoc(t, db))
	g := ds[len(ds)-1]["tabs"].([]any)[0].(configdoc.Obj)["root"].(configdoc.Obj)["children"].([]any)[0].(configdoc.Obj)
	mw, mh := configdoc.FolderMinCellsOf(g)
	if _, _, w, h, _ := rect(g["placement"]); w < float64(mw) || h < float64(mh) {
		t.Errorf("converted box %v×%v below its minimum %d×%d", w, h, mw, mh)
	}
}

// Never refused for room, with a cascade: the receiving folder grows over one neighbour, which is pushed
// directly below it, and that neighbour then lands on a second one, which is pushed directly below the
// first (the editor's push-below rule, through configdoc.GrowFolderHolding). Order kept, nothing overlaps.
func TestTransfer_IntoBoxedInFolderCascadesThePush(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addD2(t, db)
	putFolderWithLargeSub(t, c)
	d2 := v3Body(t, c, "d2")
	_, _, _, gh, _ := rect(configdoc.Obj(rootOf(d2)["children"].([]interface{})[0].(map[string]interface{})["placement"].(map[string]interface{})))
	first, second := tileJSON("first", 0, 0), tileJSON("second", 0, 0)
	first["placement"].(map[string]interface{})["y"] = int(gh)
	second["placement"].(map[string]interface{})["y"] = int(gh) + 2
	rootOf(d2)["children"] = append(rootOf(d2)["children"].([]interface{}), first, second)
	if code, r := v3Put(c, "d2", d2, 1); code != 200 {
		t.Fatalf("%d %v", code, r)
	}
	code, resp := c.do("POST", "/api/dashboards/transfer", transferBody(map[string]interface{}{
		"sourceRevision": 2, "targetRevision": 2, "nodeIds": []string{"sub"},
		"target": map[string]interface{}{"tabId": "d2-t1", "folderId": "d2-g1"}}))
	if code != 200 {
		t.Fatalf("a transfer is never refused for room: %d %v", code, resp)
	}
	dash := storedDashboards(storedDoc(t, db))["d2"]
	_, gy, _, newH, _ := rect(findNode(dash, "d2-g1")[0]["placement"])
	if newH < gh+4 {
		t.Fatalf("the folder grew to %v rows, want past both neighbours (%v + 4) so the push cascades", newH, gh)
	}
	_, fy, _, fh, _ := rect(findNode(dash, "first")[0]["placement"])
	_, sy, _, _, _ := rect(findNode(dash, "second")[0]["placement"])
	if fy != gy+newH {
		t.Errorf("first neighbour y = %v, want directly below the folder (%v)", fy, gy+newH)
	}
	if sy != fy+fh {
		t.Errorf("second neighbour y = %v, want directly below the first (%v): the push cascades", sy, fy+fh)
	}
	if err := configdoc.VerifyDashboard(dash); err != nil {
		t.Errorf("stored dashboard does not verify: %v", err)
	}
}

// After the growth, the verifier still has the last word: a neighbour whose placement is not whole cells
// (only possible in a hand-made store) is skipped by the push, which cannot place it. The transfer is
// refused with a visible 400 naming the item and why, and nothing is written to either dashboard.
func TestTransfer_GrowthLeavingAnOverlapIsRefusedByTheVerifier(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addD2(t, db)
	putFolderWithLargeSub(t, c)
	doc := storedDoc(t, db)
	d2 := storedDashboards(doc)["d2"]
	root := d2["tabs"].([]any)[0].(configdoc.Obj)["root"].(configdoc.Obj)
	_, _, _, gh, _ := rect(findNode(d2, "d2-g1")[0]["placement"])
	root["children"] = append(root["children"].([]any), configdoc.Obj{"id": "odd", "kind": "tile", "name": "odd",
		"url": "http://x", "size": "small", "placement": configdoc.Obj{"x": 0.0, "y": gh + 0.5, "w": 2.0, "h": 2.0}})
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	before := storedRaw(db)
	code, resp := c.do("POST", "/api/dashboards/transfer", transferBody(map[string]interface{}{
		"sourceRevision": 2, "nodeIds": []string{"sub"},
		"target": map[string]interface{}{"tabId": "d2-t1", "folderId": "d2-g1"}}))
	if code != 400 {
		t.Fatalf("code %d %v, want 400 from the verifier", code, resp)
	}
	msg, _ := resp["error"].(string)
	for _, part := range []string{"Invalid dashboard", `"odd"`, "whole number"} {
		if !strings.Contains(msg, part) {
			t.Errorf("message %q does not name %q", msg, part)
		}
	}
	if storedRaw(db) != before {
		t.Error("a refused transfer changed the stored document")
	}
}
