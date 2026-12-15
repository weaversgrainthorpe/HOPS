package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// PUT and import refuse a folder box below its minimum (400), naming it, without its grid size.
func TestPut_UndersizedFolderBoxRefused(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	d := v3BodyOldForB5e(t, c, "d1")
	g := rootOf(d)["children"].([]interface{})[0].(map[string]interface{})
	g["placement"] = map[string]interface{}{"x": 0, "y": 0, "w": 48, "h": 6}
	code, resp := v3PutOldForB5e(c, "d1", d, 1)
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

// TestImport_V3UndersizedFolderEnlargedAndListed (the old copy's import) is ported to the tables as
// TestImportTablesV3UndersizedFolderEnlargedAndListed and TestImportTablesCurrentFileUndersizedFolderEnlargedAndListed
// (folder_min_tables_test.go, phase 3.9 b12q).

// A v2 import converts every group to at least its minimum box, so nothing
// needs enlarging; the result still carries the (empty) list.
// On the tables (phase 3.9 b12w): a HOPS 2 group of a third's width comes in no smaller than its least size, and the
// result says no folder was made bigger.
func TestImport_V2GroupsAreNeverUndersized(t *testing.T) {
	r, router, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	v2 := []byte(`{"dashboards":[{"id":"x","name":"X","path":"/x","order":0,"tabs":[{"id":"t","name":"T","order":0,
	  "groups":[{"id":"g","name":"Media","order":0,"width":"third","entries":[{"id":"e","name":"A","url":"https://a","order":0}]}]}]}]}`)
	code, resp := c.importFile(v2)
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	for _, l := range stringsOf(resp["changes"]) {
		if strings.Contains(l, "too narrow") || strings.Contains(l, "too short") || strings.Contains(l, "too small") {
			t.Errorf("a folder was made bigger: %q", l)
		}
	}
	var out map[string]any
	if err := json.Unmarshal(exportOf(t, r, idOf(t, r, "X")), &out); err != nil {
		t.Fatal(err)
	}
	d := out["content"].(map[string]any)["dashboards"].([]any)[0].(map[string]any)
	g := d["tabs"].([]any)[0].(map[string]any)["items"].([]any)[0].(map[string]any)
	f := g["folder"].(map[string]any)
	if g["kind"] != "folder" || f["contentSize"] != "medium" || len(f["items"].([]any)) != 1 {
		t.Fatalf("not the one Medium folder with one tile: %v", g)
	}
	mw, mh := configdoc.FolderMinCellsOf(configdoc.Obj{"contentSize": "medium",
		"content": configdoc.Obj{"children": []any{configdoc.Obj{"kind": "tile"}}}})
	p := g["placement"].(map[string]any)
	if w, h := num(p["w"]), num(p["h"]); w < float64(mw) || h < float64(mh) {
		t.Errorf("converted folder %v×%v below its minimum %d×%d", w, h, mw, mh)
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
