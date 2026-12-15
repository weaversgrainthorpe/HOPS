package api

import (
	"bytes"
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
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	d := v3BodyOldForB5e(t, c, "d1")
	n := tileJSON("bad", 0, 9)
	n["url"] = badTileURL
	n["openMode"] = "iframe"
	rootOf(d)["children"] = append(rootOf(d)["children"].([]interface{}), n)
	logs := problemLog(t)
	code, resp := v3PutOldForB5e(c, "d1", d, 1)
	wantURLRefused(t, "save", code, resp, logs)
	if strings.Contains(storedRawOldForB5e(db), "javascript:") {
		t.Error("refused save was stored")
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
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	doc := storedDocOldForB5e(t, db)
	setTileURL(doc, "e1", "rdp://pc.lan")
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}

	d := v3BodyOldForB5e(t, c, "d1")
	d["name"] = "Renamed"
	if code, resp := v3PutOldForB5e(c, "d1", d, 1); code != 200 {
		t.Fatalf("save with the unchanged rdp: tile: got %d %v, want 200", code, resp)
	}
	if !strings.Contains(storedRawOldForB5e(db), "rdp://pc.lan") {
		t.Error("the stored rdp: address was not kept")
	}

	d = v3BodyOldForB5e(t, c, "d1")
	setTileURL(d, "e1", "rdp://other.lan")
	logs := problemLog(t)
	code, resp := v3PutOldForB5e(c, "d1", d, 2)
	wantURLRefused(t, "changed to another rdp: address", code, resp, logs)

	d = v3BodyOldForB5e(t, c, "d1")
	setTileURL(d, "e1", badTileURL)
	logs.Reset()
	code, resp = v3PutOldForB5e(c, "d1", d, 2)
	wantURLRefused(t, "changed to javascript:", code, resp, logs)

	d = v3BodyOldForB5e(t, c, "d1")
	n := tileJSON("fresh", 0, 9)
	n["url"] = "rdp://pc.lan"
	rootOf(d)["children"] = append(rootOf(d)["children"].([]interface{}), n)
	logs.Reset()
	code, resp = v3PutOldForB5e(c, "d1", d, 2)
	wantURLRefused(t, "new rdp: tile", code, resp, logs)
	if !strings.Contains(logs.String(), "fresh") {
		t.Errorf("the log should name the tile: %v", logs)
	}
}
