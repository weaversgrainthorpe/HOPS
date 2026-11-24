package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

const badTileURL = "javascript:alert(document.domain)"

func wantURLRefused(t *testing.T, what string, code int, resp map[string]interface{}) {
	t.Helper()
	if code != 400 || !strings.Contains(fmt.Sprint(resp["error"]), "url is") {
		t.Fatalf("%s: got %d %v, want 400 naming the url", what, code, resp)
	}
}

// A tile url outside the allow-list is refused on save.
func TestTileURL_RefusedOnSave(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	d := v3Body(t, c, "d1")
	n := tileJSON("bad", 0, 9)
	n["url"] = badTileURL
	n["openMode"] = "iframe"
	rootOf(d)["children"] = append(rootOf(d)["children"].([]interface{}), n)
	code, resp := v3Put(c, "d1", d, 1)
	wantURLRefused(t, "save", code, resp)
	if strings.Contains(storedRaw(db), "javascript:") {
		t.Error("refused save was stored")
	}
}

// ...and on import, in both the v3 and the v2 format, that one tile is left out on its own and listed
// (Task 151): the rest of the file comes in, and the address is never stored.
// When that was the dashboard's only tile, nothing is left to import from it: it is refused plainly,
// as a converted file in that state is (fix round 1, M5).
func TestTileURL_LeftOutOnImport(t *testing.T) {
	check := func(t *testing.T, what string, code int, resp map[string]interface{}) {
		t.Helper()
		msg := fmt.Sprint(resp["error"])
		if code != 400 || !strings.Contains(msg, "has no tile with an address HOPS can open, so there is nothing to import from it. 1 tile with an address HOPS can't open: Example: its address") ||
			strings.Contains(msg, "configdoc") || strings.Contains(msg, "-e1") {
			t.Fatalf("%s: got %d %v, want 400 saying no tile is left", what, code, resp)
		}
	}
	t.Run("v3", func(t *testing.T) {
		router, db := setupTestRouter(t)
		c := newClient(t, router)
		seed(t, db)
		var env map[string]interface{}
		if err := json.Unmarshal(c.export(""), &env); err != nil {
			t.Fatal(err)
		}
		configdoc.Walk(env["config"].(map[string]interface{}), func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
			if n["kind"] == "tile" {
				n["url"] = badTileURL
			}
			return true
		})
		b, _ := json.Marshal(env)
		code, resp := c.importFile(b)
		check(t, "v3 import", code, resp)
		if strings.Contains(storedRaw(db), "javascript:") {
			t.Error("the refused address was stored")
		}
	})
	t.Run("v2", func(t *testing.T) {
		router, db := setupTestRouter(t)
		c := newClient(t, router)
		seed(t, db)
		d := legacyDashWithID("d9", "Legacy")
		d["path"] = "/legacy"
		e := d["tabs"].([]interface{})[0].(map[string]interface{})["groups"].([]interface{})[0].(map[string]interface{})["entries"].([]interface{})[0].(map[string]interface{})
		e["url"] = badTileURL
		b, _ := json.Marshal(map[string]interface{}{"dashboards": []interface{}{d}})
		code, resp := c.importFile(b)
		check(t, "v2 import", code, resp)
		if strings.Contains(storedRaw(db), "javascript:") {
			t.Error("the refused address was stored")
		}
	})
}

// ...and on transfer: a legacy stored tile with a bad url cannot be copied
// onto another dashboard, and it is still served (not silently dropped).
func TestTileURL_RefusedOnTransfer(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addD2(t, db)
	doc := storedDoc(t, db)
	configdoc.Walk(doc, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if n["id"] == "e1" {
			n["url"] = badTileURL
		}
		return true
	})
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	tabID := v3Body(t, c, "d2")["tabs"].([]interface{})[0].(map[string]interface{})["id"].(string)
	code, resp := c.do("POST", "/api/dashboards/transfer", transferBody(map[string]interface{}{"target": map[string]interface{}{"tabId": tabID}}))
	wantURLRefused(t, "transfer", code, resp)
	b, _ := json.Marshal(getView(t, c))
	if !strings.Contains(string(b), "javascript:alert") {
		t.Error("stored unsafe tile was dropped from GET /api/config; it must be shown (as unsafe), not hidden")
	}
}

// setTileURL sets the url of tile id wherever it is in d (a document or one dashboard).
func setTileURL(d configdoc.Obj, id, u string) {
	if _, isDoc := d["dashboards"]; !isDoc {
		d = configdoc.Obj{"dashboards": []any{d}}
	}
	configdoc.Walk(d, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if n["id"] == id {
			n["url"] = u
		}
		return true
	})
}

// A v2 tile whose address v3 refuses (rdp:) does not make its dashboard
// unsaveable: unchanged it is kept; a changed or new refused address, and any
// javascript: one, is still refused.
func TestTileURL_StoredLegacyURLKeptOnSave(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	doc := storedDoc(t, db)
	setTileURL(doc, "e1", "rdp://pc.lan")
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}

	d := v3Body(t, c, "d1")
	d["name"] = "Renamed"
	if code, resp := v3Put(c, "d1", d, 1); code != 200 {
		t.Fatalf("save with the unchanged rdp: tile: got %d %v, want 200", code, resp)
	}
	if !strings.Contains(storedRaw(db), "rdp://pc.lan") {
		t.Error("the stored rdp: address was not kept")
	}

	d = v3Body(t, c, "d1")
	setTileURL(d, "e1", "rdp://other.lan")
	code, resp := v3Put(c, "d1", d, 2)
	wantURLRefused(t, "changed to another rdp: address", code, resp)

	d = v3Body(t, c, "d1")
	setTileURL(d, "e1", badTileURL)
	code, resp = v3Put(c, "d1", d, 2)
	wantURLRefused(t, "changed to javascript:", code, resp)

	d = v3Body(t, c, "d1")
	n := tileJSON("fresh", 0, 9)
	n["url"] = "rdp://pc.lan"
	rootOf(d)["children"] = append(rootOf(d)["children"].([]interface{}), n)
	code, resp = v3Put(c, "d1", d, 2)
	wantURLRefused(t, "new rdp: tile", code, resp)
	if !strings.Contains(fmt.Sprint(resp["error"]), "fresh") {
		t.Errorf("refusal should name the tile: %v", resp["error"])
	}
}

// Moving a stored legacy tile keeps it (same tile); copying it makes a new
// tile, whose address is checked as new.
func TestTileURL_StoredLegacyURLOnTransfer(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addD2(t, db)
	doc := storedDoc(t, db)
	setTileURL(doc, "e1", "vnc://pc.lan")
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	tabID := v3Body(t, c, "d2")["tabs"].([]interface{})[0].(map[string]interface{})["id"].(string)
	target := map[string]interface{}{"tabId": tabID}
	code, resp := c.do("POST", "/api/dashboards/transfer", transferBody(map[string]interface{}{"target": target}))
	wantURLRefused(t, "copy", code, resp)
	code, resp = c.do("POST", "/api/dashboards/transfer", transferBody(map[string]interface{}{"mode": "move", "target": target}))
	if code != 200 {
		t.Fatalf("move of the unchanged vnc: tile: got %d %v, want 200", code, resp)
	}
}
