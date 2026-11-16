package api

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Task 18: whole tabs moved or copied to the end of another dashboard's tab
// strip through the transfer endpoint, and the undo of such a move.

// tabsSetup seeds d1 (tab t1 holding e1) and d2 (tab d2-t1), then gives d1 a
// second tab "Extra" (t-extra, holding a folder with a tile), so a move can
// leave d1 a tab.
func tabsSetup(t *testing.T) (*apiClient, *sql.DB) {
	t.Helper()
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addD2(t, db)
	d := v3Body(t, c, "d1")
	tabs := d["tabs"].([]interface{})
	tabs = append(tabs, map[string]interface{}{
		"id": "t-extra", "name": "Extra",
		"root": map[string]interface{}{"columns": configdoc.RootColumns, "children": []interface{}{
			map[string]interface{}{"kind": "folder", "id": "f-x", "name": "Box", "display": "collapsed", "size": "medium", "contentSize": "medium",
				"placement": map[string]interface{}{"x": 0, "y": 0, "w": 12, "h": 8},
				"content": map[string]interface{}{"children": []interface{}{
					map[string]interface{}{"kind": "tile", "id": "e-x", "name": "Inner", "url": "https://inner.example.lan", "size": "medium"},
				}}},
		}},
	})
	d["tabs"] = tabs
	if code, resp := v3Put(c, "d1", d, d["revision"]); code != 200 {
		t.Fatalf("seed second tab: %d %v", code, resp)
	}
	return c, db
}

func tabBody(m map[string]interface{}) map[string]interface{} {
	b := map[string]interface{}{"mode": "copy", "sourceId": "d1", "sourceRevision": 2,
		"tabIds": []string{"t-extra"}, "targetId": "d2", "targetRevision": 1,
		"layoutVersion": configdoc.LayoutVersion}
	for k, v := range m {
		if v == nil {
			delete(b, k)
		} else {
			b[k] = v
		}
	}
	return b
}

func tabIDsOf(d configdoc.Obj) []string {
	var out []string
	tabs, _ := d["tabs"].([]any)
	for _, t := range tabs {
		id, _ := t.(configdoc.Obj)["id"].(string)
		out = append(out, id)
	}
	return out
}

// every id on a tab (the tab's own and its items', any depth).
func idsOnTab(tab configdoc.Obj) []string {
	out := []string{tab["id"].(string)}
	var walk func(c configdoc.Obj)
	walk = func(c configdoc.Obj) {
		kids, _ := c["children"].([]any)
		for _, k := range kids {
			km := k.(configdoc.Obj)
			out = append(out, km["id"].(string))
			if content, ok := km["content"].(configdoc.Obj); ok {
				walk(content)
			}
		}
	}
	walk(tab["root"].(configdoc.Obj))
	return out
}

func TestTransferTabs_CopyGivesFreshIDsAtTheEnd(t *testing.T) {
	c, db := tabsSetup(t)
	code, resp := c.do("POST", "/api/dashboards/transfer", tabBody(nil))
	if code != 200 || resp["sourceRevision"] != float64(2) || resp["targetRevision"] != float64(2) || resp["layout"] == nil {
		t.Fatalf("copy: %d %.300v", code, resp)
	}
	all := storedDashboards(storedDoc(t, db))
	if got := tabIDsOf(all["d1"]); strings.Join(got, ",") != "t1,t-extra" {
		t.Fatalf("source tabs changed: %v", got)
	}
	got := tabIDsOf(all["d2"])
	if len(got) != 2 || got[0] != "d2-t1" {
		t.Fatalf("target tabs: %v", got)
	}
	copyTab := findTab(all["d2"], got[1])
	if copyTab["name"] != "Extra" {
		t.Fatalf("copy keeps its name: %v", copyTab["name"])
	}
	ids := idsOnTab(copyTab)
	if len(ids) != 3 {
		t.Fatalf("copy holds %v", ids)
	}
	for _, id := range ids {
		if id == "t-extra" || id == "f-x" || id == "e-x" {
			t.Fatalf("copy kept an old id: %v", ids)
		}
	}
	if !strings.HasPrefix(ids[0], "tab-") || !strings.HasPrefix(ids[1], "folder-") || !strings.HasPrefix(ids[2], "tile-") {
		t.Fatalf("fresh ids: %v", ids)
	}
}

func TestTransferTabs_MoveKeepsIDsAndBumpsBoth(t *testing.T) {
	c, db := tabsSetup(t)
	code, resp := c.do("POST", "/api/dashboards/transfer", tabBody(map[string]interface{}{"mode": "move"}))
	if code != 200 || resp["sourceRevision"] != float64(3) || resp["targetRevision"] != float64(2) {
		t.Fatalf("move: %d %.300v", code, resp)
	}
	all := storedDashboards(storedDoc(t, db))
	if got := strings.Join(tabIDsOf(all["d1"]), ","); got != "t1" {
		t.Fatalf("source tabs: %v", got)
	}
	if got := strings.Join(tabIDsOf(all["d2"]), ","); got != "d2-t1,t-extra" {
		t.Fatalf("target tabs: %v", got)
	}
	if got := strings.Join(idsOnTab(findTab(all["d2"], "t-extra")), ","); got != "t-extra,f-x,e-x" {
		t.Fatalf("moved tab ids: %v", got)
	}
}

func TestTransferTabs_Refusals(t *testing.T) {
	cases := []struct {
		name string
		body map[string]interface{}
		code int
		want string
	}{
		{"every tab moved off", map[string]interface{}{"mode": "move", "tabIds": []string{"t1", "t-extra"}}, 400, "a dashboard needs at least one tab"},
		{"unknown tab", map[string]interface{}{"tabIds": []string{"nope"}}, 400, "Tab not found in the source dashboard: nope"},
		{"listed twice", map[string]interface{}{"tabIds": []string{"t1", "t1"}}, 400, "listed once each"},
		{"with nodeIds too", map[string]interface{}{"nodeIds": []string{"e1"}}, 400, "not both"},
		{"with a target tab", map[string]interface{}{"target": map[string]interface{}{"tabId": "d2-t1"}}, 400, "target must be empty for tabs"},
		{"same dashboard", map[string]interface{}{"targetId": "d1", "targetRevision": 2}, 400, "same dashboard"},
		{"stale source revision", map[string]interface{}{"sourceRevision": 1}, 409, ""},
		{"stale target revision", map[string]interface{}{"targetRevision": 7}, 409, ""},
		{"missing target", map[string]interface{}{"targetId": "d9"}, 404, "copying to is no longer on HOPS"},
		{"no layout version", map[string]interface{}{"layoutVersion": nil}, 0, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, db := tabsSetup(t)
			before := storedRaw(db)
			code, resp := c.do("POST", "/api/dashboards/transfer", tabBody(tc.body))
			if tc.code != 0 && code != tc.code || tc.code == 0 && code == 200 {
				t.Fatalf("want %d, got %d %v", tc.code, code, resp)
			}
			if tc.want != "" && !strings.Contains(resp["error"].(string), tc.want) {
				t.Fatalf("words: %v", resp["error"])
			}
			if storedRaw(db) != before {
				t.Fatal("a refused transfer changed the stored document")
			}
		})
	}
}

func TestTransferTabs_TooManyTabsOnTheTarget(t *testing.T) {
	c, db := tabsSetup(t)
	d := v3Body(t, c, "d2")
	tabs := d["tabs"].([]interface{})
	for i := len(tabs); i < configdoc.MaxTabs; i++ {
		tabs = append(tabs, map[string]interface{}{"id": "t-fill-" + strings.Repeat("x", 1) + itoa(i), "name": "Fill",
			"root": map[string]interface{}{"columns": configdoc.RootColumns, "children": []interface{}{}}})
	}
	d["tabs"] = tabs
	if code, resp := v3Put(c, "d2", d, d["revision"]); code != 200 {
		t.Fatalf("fill d2: %d %.300v", code, resp)
	}
	before := storedRaw(db)
	code, resp := c.do("POST", "/api/dashboards/transfer", tabBody(map[string]interface{}{"targetRevision": 2}))
	if code != 400 || !strings.Contains(resp["error"].(string), "tabs") {
		t.Fatalf("want 400 naming the tab limit, got %d %v", code, resp)
	}
	if storedRaw(db) != before {
		t.Fatal("a refused transfer changed the stored document")
	}
}

func itoa(i int) string {
	const digits = "0123456789"
	if i < 10 {
		return digits[i : i+1]
	}
	return itoa(i/10) + digits[i%10:i%10+1]
}

func TestUndoTransferTabs_RestoresBothExactly(t *testing.T) {
	c, db := tabsSetup(t)
	before := storedDashboards(storedDoc(t, db))
	src, dst := v3Body(t, c, "d1"), v3Body(t, c, "d2")
	code, resp := c.do("POST", "/api/dashboards/transfer", tabBody(map[string]interface{}{"mode": "move"}))
	if code != 200 {
		t.Fatalf("move: %d %v", code, resp)
	}
	body := undoBody(src, dst, resp["sourceRevision"], resp["targetRevision"])
	// Without kind "tabs" the items' rule refuses it: the tab strips differ.
	if code, r := c.do("POST", "/api/dashboards/transfer/undo", body); code != 400 || !strings.Contains(r["error"].(string), "the tabs") {
		t.Fatalf("items' undo of a tab move: %d %v", code, r)
	}
	body["kind"] = "tabs"
	code, resp = c.do("POST", "/api/dashboards/transfer/undo", body)
	if code != 200 {
		t.Fatalf("undo: %d %.300v", code, resp)
	}
	after := storedDashboards(storedDoc(t, db))
	for _, id := range []string{"d1", "d2"} {
		if withoutRevision(t, after[id]) != withoutRevision(t, before[id]) {
			t.Errorf("%s not restored:\n got %s\nwant %s", id, withoutRevision(t, after[id]), withoutRevision(t, before[id]))
		}
	}
}

func TestUndoTransferTabs_RefusesChangesBeyondWholeTabs(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(src map[string]interface{})
		want   string
	}{
		{"a kept tab renamed", func(src map[string]interface{}) {
			src["tabs"].([]interface{})[0].(map[string]interface{})["name"] = "Renamed"
		}, `the tab "Tab"`},
		{"the dashboard renamed", func(src map[string]interface{}) { src["name"] = "Other" }, `the field "name"`},
		{"bad kind", nil, `kind must be "tabs"`},
		{"a tab added to the source that the target doesn't give up", func(src map[string]interface{}) {
			src["tabs"] = append(src["tabs"].([]interface{}), map[string]interface{}{"id": "t-planted", "name": "Planted",
				"root": map[string]interface{}{"columns": configdoc.RootColumns, "children": []interface{}{}}})
		}, "are not the tabs it would take from"},
		{"a tab taken from the source", func(src map[string]interface{}) {
			src["tabs"] = src["tabs"].([]interface{})[1:] // drops t1, keeps t-extra
		}, "are not the tabs it would take from"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, db := tabsSetup(t)
			src, dst := v3Body(t, c, "d1"), v3Body(t, c, "d2")
			code, resp := c.do("POST", "/api/dashboards/transfer", tabBody(map[string]interface{}{"mode": "move"}))
			if code != 200 {
				t.Fatalf("move: %d %v", code, resp)
			}
			body := undoBody(src, dst, resp["sourceRevision"], resp["targetRevision"])
			body["kind"] = "tabs"
			if tc.change != nil {
				tc.change(src)
			} else {
				body["kind"] = "everything"
			}
			before := storedRaw(db)
			code, r := c.do("POST", "/api/dashboards/transfer/undo", body)
			if code != 400 || !strings.Contains(r["error"].(string), tc.want) {
				t.Fatalf("want 400 %q, got %d %v", tc.want, code, r)
			}
			if storedRaw(db) != before {
				t.Fatal("a refused undo changed the stored document")
			}
		})
	}
}
