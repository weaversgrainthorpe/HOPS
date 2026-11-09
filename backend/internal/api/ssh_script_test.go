package api

import (
	"fmt"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// SSH script tiles (3.2): type "sshScript" with action, showOutput, whenClicked and stopAfterMinutes.

func sshTile(d map[string]interface{}) map[string]interface{} {
	_, tile := seededFolderAndTile(d)
	return tile
}

func putTile(c *apiClient, d map[string]interface{}) (int, map[string]interface{}) {
	return c.do("PUT", "/api/dashboards/d1", map[string]interface{}{"schema": 3, "dashboard": d, "revision": 1, "layoutVersion": configdoc.LayoutVersion})
}

func TestSshScriptValidation(t *testing.T) {
	cases := []struct {
		name   string
		set    map[string]interface{}
		wantIn string
	}{
		{"empty action", map[string]interface{}{"action": ""}, "action"},
		{"missing action", map[string]interface{}{}, "action"},
		{"action not a string", map[string]interface{}{"action": 3}, "action"},
		{"slash", map[string]interface{}{"action": "a/b"}, "action"},
		{"backslash", map[string]interface{}{"action": `a\b`}, "action"},
		{"too long", map[string]interface{}{"action": strings.Repeat("é", 201)}, "action"},
		{"whenClicked later", map[string]interface{}{"action": "x", "whenClicked": "later"}, `whenClicked is "later", want "run" or "confirm" (or absent)`},
		{"stop 0", map[string]interface{}{"action": "x", "stopAfterMinutes": 0}, "stopAfterMinutes"},
		{"stop 10081", map[string]interface{}{"action": "x", "stopAfterMinutes": 10081}, "stopAfterMinutes"},
		{"stop 1.5", map[string]interface{}{"action": "x", "stopAfterMinutes": 1.5}, "stopAfterMinutes"},
		{"stop string", map[string]interface{}{"action": "x", "stopAfterMinutes": "5"}, "stopAfterMinutes"},
		{"showOutput yes", map[string]interface{}{"action": "x", "showOutput": "yes"}, "showOutput"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			router, db := setupTestRouter(t)
			c := newClient(t, router)
			seed(t, db)
			d := v3Body(t, c, "d1")
			tile := sshTile(d)
			tile["type"] = "sshScript"
			for k, v := range tc.set {
				tile[k] = v
			}
			code, resp := putTile(c, d)
			if code != 400 {
				t.Fatalf("want 400, got %d %v", code, resp)
			}
			msg := fmt.Sprint(resp)
			id, _ := tile["id"].(string)
			for _, want := range []string{`dashboard "d1"`, fmt.Sprintf("tile %q", id), tc.wantIn} {
				if !strings.Contains(msg, want) {
					t.Errorf("message lacks %q: %s", want, msg)
				}
			}
		})
	}
}

func TestSshScriptValidValuesSave(t *testing.T) {
	for i, set := range []map[string]interface{}{
		{"action": "x"},
		{"action": strings.Repeat("é", 200), "stopAfterMinutes": 1, "whenClicked": "run", "showOutput": false},
		{"action": "backup nightly", "stopAfterMinutes": 10080, "whenClicked": "confirm", "showOutput": true},
	} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			router, db := setupTestRouter(t)
			c := newClient(t, router)
			seed(t, db)
			d := v3Body(t, c, "d1")
			tile := sshTile(d)
			tile["type"] = "sshScript"
			for k, v := range set {
				tile[k] = v
			}
			if code, resp := putTile(c, d); code != 200 {
				t.Fatalf("%v: %d %v", set, code, resp)
			}
		})
	}
}

func TestSshScriptRoundTripJSONAndYAML(t *testing.T) {
	for _, q := range []string{"", "?format=yaml"} {
		t.Run("q"+q, func(t *testing.T) {
			router, db := setupTestRouter(t)
			c := newClient(t, router)
			seed(t, db)
			d := v3Body(t, c, "d1")
			tile := sshTile(d)
			tile["type"], tile["url"] = "sshScript", ""
			tile["action"], tile["showOutput"], tile["whenClicked"], tile["stopAfterMinutes"] = "backup", false, "confirm", 90
			code, resp := putTile(c, d)
			if code != 200 {
				t.Fatalf("save: %d %v", code, resp)
			}
			check := func(where string, n configdoc.Obj) {
				if n["type"] != "sshScript" || n["action"] != "backup" || n["showOutput"] != false || n["whenClicked"] != "confirm" {
					t.Errorf("%s tile lost SSH script fields: %v", where, n)
				}
				if f, ok := n["stopAfterMinutes"].(float64); !ok || f != 90 {
					if i, ok := n["stopAfterMinutes"].(int); !ok || i != 90 {
						t.Errorf("%s tile stopAfterMinutes = %v (%T)", where, n["stopAfterMinutes"], n["stopAfterMinutes"])
					}
				}
			}
			check("stored", textNode(storedDoc(t, db), 0, "tile"))
			code, resp = c.importFile(c.export(q))
			if code != 200 {
				t.Fatalf("import: %d %v", code, resp)
			}
			check("imported", textNode(storedDoc(t, db), 1, "tile"))
		})
	}
}

func TestSshScriptNotStatusChecked(t *testing.T) {
	on := configdoc.Obj{"kind": "tile", "type": "sshScript", "url": "https://example.com", "action": "x", "statusCheck": configdoc.Obj{"enabled": true}}
	if configdoc.IsCheckableTile(on) {
		t.Error("an SSH script tile must never be status-checked, even with a URL and the check on")
	}
	if !configdoc.IsCheckableTile(configdoc.Obj{"kind": "tile", "type": "link", "url": "https://example.com"}) {
		t.Error("a link tile with a URL is still checkable")
	}
}

func TestUpgradeWritesNoSshScriptFields(t *testing.T) {
	doc, err := configdoc.MigrateV2(configdoc.Obj{"dashboards": []any{legacyDash("First")}})
	if err != nil {
		t.Fatal(err)
	}
	// MigrateV2 is the 2.x to 3 conversion; it already yields the current layout, so UpgradeLayout
	// (layout 2 to 3) has nothing to do on it.
	for _, d := range []configdoc.Obj{doc} {
		configdoc.Walk(d, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
			for _, k := range []string{"action", "showOutput", "whenClicked", "stopAfterMinutes"} {
				if _, has := n[k]; has {
					t.Errorf("upgrade wrote %q on %v", k, n["id"])
				}
			}
			if n["type"] == "sshScript" {
				t.Errorf("upgrade made %v an SSH script tile", n["id"])
			}
			return true
		})
	}
}
