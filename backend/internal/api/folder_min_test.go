package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// PUT and import refuse a folder box below its minimum (400), naming it, without its grid size.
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
	// It names the folder and its tab, and no grid size (owner 2026-12-07, Ruling R4: the grid's units are never shown).
	for _, part := range []string{`the folder "Group" on the "Tab" tab is too small for what's in it.`, "Fit to contents"} {
		if !strings.Contains(msg, part) {
			t.Errorf("message %q does not say %q", msg, part)
		}
	}
	for _, size := range []string{"48×6", "6×8", "×"} {
		if strings.Contains(msg, size) {
			t.Errorf("message %q shows a grid size (%q)", msg, size)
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
	// Beside the folder, where it grows (review 3.6c list r6, R6-1: what it pushes down is named).
	kids = append(kids, tileJSON("Router", 2, 0))
	root["children"] = kids
	code, resp := c.importFile(v3ExportOf(t, cfg))
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	msg, _ := resp["message"].(string)
	// Review 3.6c list r5, R5-4: said once as a count in the message, once as its line (the upgrade list's words), no
	// grid numbers.
	if !strings.Contains(msg, "1 folder was made bigger to fit what is in it; it is listed below, under You may want to look at") || strings.Contains(msg, `"Media"`) {
		t.Errorf("message does not count the folder made bigger once: %q", msg)
	}
	list, _ := resp["foldersEnlarged"].([]interface{})
	if len(list) != 1 {
		t.Fatalf("foldersEnlarged %v, want one entry", resp["foldersEnlarged"])
	}
	if l := fmt.Sprint(list[0]); !strings.HasSuffix(l, `: the folder "Media" was slightly too narrow for HOPS 3.2, so it is now a little `+
		`wider, and the tile "Router" moved down to make room. Nothing was lost. Nothing to do, but you may want to look at `+
		`its tab and tidy it.`) || !strings.HasPrefix(l, `Dashboard "First (Imported)", tab "Tab": `) {
		t.Errorf("the folder's line: %q", l)
	}
	t.Logf("IMPORT line (a folder made bigger that pushed a tile down, under the result): %s", list[0])
	if all, _ := json.Marshal(resp); strings.Contains(string(all), "×") {
		t.Errorf("grid numbers in the answer: %s", all)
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

// rect reads a stored placement's x, y, w, h (the old document's tests).
func rect(p any) (x, y, w, h float64, ok bool) {
	pm, isObj := p.(configdoc.Obj)
	if !isObj {
		return 0, 0, 0, 0, false
	}
	var o [4]bool
	x, o[0] = toFloat(pm["x"])
	y, o[1] = toFloat(pm["y"])
	w, o[2] = toFloat(pm["w"])
	h, o[3] = toFloat(pm["h"])
	return x, y, w, h, o[0] && o[1] && o[2] && o[3]
}
