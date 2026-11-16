package api

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Task 31: the server names copies to another dashboard by the editor's rule (copyName.ts).

func TestCopyName(t *testing.T) {
	set := func(names ...string) map[string]bool {
		m := map[string]bool{}
		for _, n := range names {
			m[n] = true
		}
		return m
	}
	cases := []struct {
		name   string
		taken  map[string]bool
		always bool
		want   string
	}{
		{"Router", set("NAS"), false, "Router"},
		{"Router", set("Router"), false, "Router (Copy)"},
		{"Router", set("Router", "Router (Copy)"), false, "Router (Copy 2)"},
		{"Router (Copy)", set("Router (Copy)"), false, "Router (Copy 2)"},
		{"Router (Copy)", set("Router", "Router (Copy)"), true, "Router (Copy 2)"},
		{"Router", set("Router"), true, "Router (Copy)"},
		{"Router", set(), true, "Router (Copy)"},
		{"", set(""), false, ""},
	}
	for _, c := range cases {
		if got := copyName(c.name, c.taken, c.always); got != c.want {
			t.Errorf("copyName(%q, %v, %v) = %q, want %q", c.name, c.taken, c.always, got, c.want)
		}
	}
}

func TestTransfer_CopyRenamesOnlyOnAClash(t *testing.T) {
	c, db := tabsSetup(t)
	tabOf := func() string {
		return v3Body(t, c, "d2")["tabs"].([]interface{})[0].(map[string]interface{})["id"].(string)
	}
	target := map[string]interface{}{"tabId": tabOf()}
	names := func() []string {
		var out []string
		configdoc.Walk(storedDoc(t, db), func(d, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
			if d["id"] == "d2" && n["kind"] == "folder" {
				out = append(out, n["name"].(string))
			}
			return true
		})
		return out
	}
	body := func(rev int) map[string]interface{} {
		return transferBody(map[string]interface{}{"sourceRevision": 2, "nodeIds": []string{"f-x"}, "target": target, "targetRevision": rev})
	}
	code, resp := c.do("POST", "/api/dashboards/transfer", body(1))
	if code != 200 {
		t.Fatalf("first copy: %d %v", code, resp)
	}
	ids, _ := resp["newIds"].([]interface{})
	if len(ids) != 1 {
		t.Fatalf("newIds: %v", resp["newIds"])
	}
	if got := names(); len(got) != 2 || got[1] != "Box" { // d2 already holds a folder "Group"
		t.Fatalf("no clash keeps the name: %v", got)
	}
	if code, resp = c.do("POST", "/api/dashboards/transfer", body(2)); code != 200 {
		t.Fatalf("second copy: %d %v", code, resp)
	}
	if got := names(); len(got) != 3 || got[2] != "Box (Copy)" {
		t.Fatalf("a clash adds (Copy): %v", got)
	}
}

func TestTransferTabs_CopyRenamesOnlyOnAClash(t *testing.T) {
	c, db := tabsSetup(t)
	if code, resp := c.do("POST", "/api/dashboards/transfer", tabBody(nil)); code != 200 {
		t.Fatalf("first: %d %v", code, resp)
	}
	code, resp := c.do("POST", "/api/dashboards/transfer", tabBody(map[string]interface{}{"targetRevision": 2}))
	if code != 200 {
		t.Fatalf("second: %d %v", code, resp)
	}
	if ids, _ := resp["newIds"].([]interface{}); len(ids) != 1 {
		t.Fatalf("newIds: %v", resp["newIds"])
	}
	var got []string
	for _, tb := range storedDashboards(storedDoc(t, db))["d2"]["tabs"].([]any) {
		got = append(got, tb.(configdoc.Obj)["name"].(string))
	}
	if len(got) != 3 || got[1] != "Extra" || got[2] != "Extra (Copy)" {
		t.Fatalf("tab names: %v", got)
	}
}

func TestTransfer_MoveNeverRenames(t *testing.T) {
	c, db := tabsSetup(t)
	if code, resp := c.do("POST", "/api/dashboards/transfer", tabBody(nil)); code != 200 {
		t.Fatalf("copy: %d %v", code, resp)
	}
	code, resp := c.do("POST", "/api/dashboards/transfer", tabBody(map[string]interface{}{"mode": "move", "targetRevision": 2}))
	if code != 200 {
		t.Fatalf("move: %d %v", code, resp)
	}
	if _, has := resp["newIds"]; has {
		t.Fatal("a move reports newIds")
	}
	if n := findTab(storedDashboards(storedDoc(t, db))["d2"], "t-extra")["name"]; n != "Extra" {
		t.Fatalf("moved tab renamed: %v", n)
	}
}

// The final review's I1: the namer reads the place's names once and adds each copy's name as it
// goes, so later copies in the same transfer still see earlier ones, and kinds stay apart.
func TestCopyNamer_SeesEarlierCopiesAndKeepsKindsApart(t *testing.T) {
	node := func(kind, name string) configdoc.Obj { return configdoc.Obj{"kind": kind, "name": name} }
	namer := newNodeCopyNamer([]any{node("tile", "Router"), node("folder", "Media")})
	a, b, f, m := node("tile", "Router"), node("tile", "Router"), node("folder", "Router"), node("tile", "Media")
	for _, n := range []configdoc.Obj{a, b, f, m} {
		namer.name(n)
	}
	for _, c := range []struct{ got, want string }{
		{a["name"].(string), "Router (Copy)"},
		{b["name"].(string), "Router (Copy 2)"},
		{f["name"].(string), "Router"}, // a folder doesn't clash with a tile
		{m["name"].(string), "Media"},  // nor a tile with a folder
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
	tabs := newTabCopyNamer([]any{configdoc.Obj{"name": "Main"}})
	t1, t2 := configdoc.Obj{"name": "Main"}, configdoc.Obj{"name": "Main"}
	tabs.name(t1)
	tabs.name(t2)
	if t1["name"] != "Main (Copy)" || t2["name"] != "Main (Copy 2)" {
		t.Errorf("tabs: got %q, %q", t1["name"], t2["name"])
	}
}
