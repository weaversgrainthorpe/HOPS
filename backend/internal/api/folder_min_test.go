package api

import (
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

// TestImport_V3UndersizedFolderEnlargedAndListed (the old copy's import) is ported to the tables as
// TestImportTablesV3UndersizedFolderEnlargedAndListed and TestImportTablesCurrentFileUndersizedFolderEnlargedAndListed
// (folder_min_tables_test.go, phase 3.9 b12q).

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
