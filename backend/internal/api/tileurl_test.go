package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

const badTileURL = "javascript:alert(document.domain)"

// wantURLRefused: refused, in plain words, with the address named in the log (HOPS's own check's problem: review 3.6c
// list r17, R17-2). logs holds this save's log only.
func wantURLRefused(t *testing.T, what string, code int, resp map[string]interface{}, logs *bytes.Buffer) {
	t.Helper()
	if code != 400 {
		t.Fatalf("%s: got %d %v, want 400", what, code, resp)
	}
	refusedByTheCheck(t, what, fmt.Sprint(resp["error"]), logs, "url is")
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
	logs := problemLog(t)
	code, resp := v3Put(c, "d1", d, 1)
	wantURLRefused(t, "save", code, resp, logs)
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
		if code != 400 || !strings.Contains(msg, "has no tile with an address HOPS can open, so there is nothing to import from it. 1 tile with an address HOPS can't open: \"Example\": its address") ||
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
	logs := problemLog(t)
	code, resp := v3Put(c, "d1", d, 2)
	wantURLRefused(t, "changed to another rdp: address", code, resp, logs)

	d = v3Body(t, c, "d1")
	setTileURL(d, "e1", badTileURL)
	logs.Reset()
	code, resp = v3Put(c, "d1", d, 2)
	wantURLRefused(t, "changed to javascript:", code, resp, logs)

	d = v3Body(t, c, "d1")
	n := tileJSON("fresh", 0, 9)
	n["url"] = "rdp://pc.lan"
	rootOf(d)["children"] = append(rootOf(d)["children"].([]interface{}), n)
	logs.Reset()
	code, resp = v3Put(c, "d1", d, 2)
	wantURLRefused(t, "new rdp: tile", code, resp, logs)
	if !strings.Contains(logs.String(), "fresh") {
		t.Errorf("the log should name the tile: %v", logs)
	}
}
