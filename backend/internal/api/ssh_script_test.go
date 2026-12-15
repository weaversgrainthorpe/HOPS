package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// SSH script tiles (3.2): type "sshScript" with computer, action, showOutput, whenClicked,
// stopAfterMinutes and signedInOnly.

func sshTile(d map[string]interface{}) map[string]interface{} {
	_, tile := seededFolderAndTileOldForB5e(d)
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
		{"missing computer", map[string]interface{}{"computer": nil, "action": "x"}, "computer is null, want the computer's id (1 to 64 characters)"},
		{"empty computer", map[string]interface{}{"computer": "", "action": "x"}, `computer is "", want the computer's id (1 to 64 characters)`},
		{"spaces computer", map[string]interface{}{"computer": "  ", "action": "x"}, `computer is "  ", want the computer's id (1 to 64 characters)`},
		{"computer too long", map[string]interface{}{"computer": strings.Repeat("h", 65), "action": "x"}, "want the computer's id (1 to 64 characters)"},
		{"computer not a string", map[string]interface{}{"computer": 7, "action": "x"}, "computer is 7, want the computer's id (1 to 64 characters)"},
		{"signedInOnly yes", map[string]interface{}{"action": "x", "signedInOnly": "yes"}, `signedInOnly is "yes", want true or false (or absent)`},
		{"empty action", map[string]interface{}{"action": ""}, "action is 0 characters, want 1 to 200"},
		{"missing action", map[string]interface{}{}, "action is null, want a script name of 1 to 200 characters"},
		{"action not a string", map[string]interface{}{"action": 3}, "action is 3, want a script name of 1 to 200 characters"},
		{"only spaces", map[string]interface{}{"action": "   "}, `action is "   ", want a script name, not only spaces`},
		{"only whitespace", map[string]interface{}{"action": "\t\n"}, "want a script name, not only spaces"},
		{"slash", map[string]interface{}{"action": "a/b"}, "want a script name with no slash or backslash"},
		{"backslash", map[string]interface{}{"action": `a\b`}, "want a script name with no slash or backslash"},
		{"too long", map[string]interface{}{"action": strings.Repeat("é", 201)}, "action is 201 characters, want 1 to 200"},
		{"whenClicked later", map[string]interface{}{"action": "x", "whenClicked": "later"}, `whenClicked is "later", want "run" or "confirm" (or absent)`},
		{"stop 0", map[string]interface{}{"action": "x", "stopAfterMinutes": 0}, "stopAfterMinutes is 0, want a whole number from 1 to 10080"},
		{"stop 10081", map[string]interface{}{"action": "x", "stopAfterMinutes": 10081}, "stopAfterMinutes is 10081, want a whole number from 1 to 10080"},
		{"stop 1.5", map[string]interface{}{"action": "x", "stopAfterMinutes": 1.5}, "stopAfterMinutes is 1.5, want a whole number from 1 to 10080"},
		{"stop string", map[string]interface{}{"action": "x", "stopAfterMinutes": "5"}, `stopAfterMinutes is "5", want a whole number from 1 to 10080`},
		{"showOutput yes", map[string]interface{}{"action": "x", "showOutput": "yes"}, `showOutput is "yes", want true or false (or absent)`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			router, db := setupOldHarnessForB5e(t)
			c := newClient(t, router)
			seedOldForB5e(t, db)
			d := v3BodyOldForB5e(t, c, "d1")
			tile := sshTile(d)
			tile["type"] = "sshScript"
			tile["computer"] = "h-test-1"
			for k, v := range tc.set {
				if v == nil {
					delete(tile, k)
				} else {
					tile[k] = v
				}
			}
			logs := problemLog(t)
			code, resp := putTile(c, d)
			if code != 400 {
				t.Fatalf("want 400, got %d %v", code, resp)
			}
			// HOPS's own check: the refusal in plain words, the dashboard, tile and problem in the log (review 3.6c list
			// r17, R17-2).
			id, _ := tile["id"].(string)
			for _, want := range []string{`dashboard "d1"`, fmt.Sprintf("tile %q", id), tc.wantIn} {
				refusedByTheCheck(t, tc.wantIn, fmt.Sprint(resp["error"]), logs, want)
			}
		})
	}
}

func TestSshScriptValidValuesSave(t *testing.T) {
	for i, set := range []map[string]interface{}{
		{"computer": "h", "action": "x"},
		{"computer": strings.Repeat("h", 64), "action": strings.Repeat("é", 200), "stopAfterMinutes": 1, "whenClicked": "run", "showOutput": false, "signedInOnly": false},
		{"computer": "h-test-1", "action": "backup nightly", "stopAfterMinutes": 10080, "whenClicked": "confirm", "showOutput": true, "signedInOnly": true},
	} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			router, db := setupOldHarnessForB5e(t)
			c := newClient(t, router)
			seedOldForB5e(t, db)
			d := v3BodyOldForB5e(t, c, "d1")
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

// On the tables (phase 3.9 b12y): a script tile saved through the dashboard's save keeps every SSH script field, and
// an export of it imported as a new dashboard (Keep both) keeps them too. Its YAML half is retired: the export is JSON
// only since 2026-12-13 (nothing offers a YAML export; tenet 12).
func TestSshScriptRoundTripJSON(t *testing.T) {
	g := newHelperRig(t) // a script tile runs on a paired computer: the rig pairs one
	computer := g.newHelper().id
	g.putTiles(configdoc.Obj{"id": "e1", "name": "A", "url": "https://a.example.com"})
	r, h, storeDB, session, csrf := g.rt, g.h, g.sdb, g.session, g.csrf
	d := wireOf(t, h, session, "home")
	tile := itemByID(d, "e1")
	delete(tile, "link")
	tile["kind"] = "script"
	tile["script"] = map[string]any{"computer": computer, "action": "backup", "showOutput": false, "whenClicked": "confirm",
		"stopAfterMinutes": 90, "signedInOnly": true}
	if code, body := send(t, h, http.MethodPut, "/api/dashboards/home", saveBody(d, d["revision"]), session, csrf); code != http.StatusOK {
		t.Fatalf("save: %d %v", code, body)
	}
	check := func(where, dashboard string) {
		t.Helper()
		_, trees, err := store.ReadAll(t.Context(), storeDB)
		if err != nil {
			t.Fatal(err)
		}
		found := 0
		for _, tr := range trees {
			if tr.Dashboard.Name != dashboard {
				continue
			}
			tr.Dashboard.Walk(func(_ *store.Tab, _ []*store.Item, it *store.Item) {
				if it.Kind != store.KindScript {
					return
				}
				found++
				sc := it.Script
				if sc == nil || sc.Computer != computer || sc.Action != "backup" || sc.ShowOutput || sc.WhenClicked != "confirm" ||
					!sc.SignedInOnly || sc.StopAfterMinutes == nil || *sc.StopAfterMinutes != 90 {
					t.Errorf("%s tile lost SSH script fields: %+v", where, sc)
				}
			})
		}
		if found != 1 {
			t.Errorf("%s: %d script tiles on %q, want 1", where, found, dashboard)
		}
	}
	check("stored", "Home")
	code, resp := chooseTables(t, newClient(t, h), fileBytes(t, exportAllOf(t, r)), "keep")
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	check("imported", "Home (2)")
}

func TestSshScriptNotStatusChecked(t *testing.T) {
	on := configdoc.Obj{"kind": "tile", "type": "sshScript", "url": "https://example.com", "action": "x", "statusCheck": configdoc.Obj{"enabled": true}}
	if configdoc.IsCheckableTile(on) {
		t.Error("an SSH script tile must never be status-checked, even with a URL and the check on")
	}
	if !configdoc.IsCheckableTile(configdoc.Obj{"kind": "tile", "type": "link", "url": "https://example.com"}) {
		t.Error("a link tile with a URL is still checkable")
	}
	// The checker itself (not only the helper) leaves a stored sshScript tile with a URL and the check On
	// out: see TestCheckAllEntries_ProbesOnlyOnTiles in internal/status (tile "ssh").
}

// A type change either way: leftovers are refused by name (never dropped quietly), and a clean tile saves.
func TestSshScriptFieldsOnOtherTypes(t *testing.T) {
	for _, typ := range []string{"link", "note", ""} {
		for _, field := range []struct {
			k string
			v interface{}
		}{{"computer", "h-test-1"}, {"action", "backup"}, {"showOutput", false}, {"whenClicked", "confirm"}, {"stopAfterMinutes", 30}, {"signedInOnly", true}} {
			t.Run(typ+"/"+field.k, func(t *testing.T) {
				router, db := setupOldHarnessForB5e(t)
				c := newClient(t, router)
				seedOldForB5e(t, db)
				d := v3BodyOldForB5e(t, c, "d1")
				tile := sshTile(d)
				if typ == "" {
					delete(tile, "type")
				} else {
					tile["type"] = typ
				}
				tile[field.k] = field.v
				logs := problemLog(t)
				code, resp := putTile(c, d)
				if code != 400 {
					t.Fatalf("want 400, got %d %v", code, resp)
				}
				want := fmt.Sprintf(`dashboard "d1": tile %q: %s is only for SSH script tiles (this tile is `, tile["id"], field.k)
				refusedByTheCheck(t, field.k, fmt.Sprint(resp["error"]), logs, want)
			})
		}
	}
	t.Run("clean switch saves both ways", func(t *testing.T) {
		router, db := setupOldHarnessForB5e(t)
		c := newClient(t, router)
		seedOldForB5e(t, db)
		d := v3BodyOldForB5e(t, c, "d1")
		tile := sshTile(d)
		tile["type"], tile["url"], tile["action"], tile["computer"], tile["signedInOnly"] = "sshScript", "", "backup", "h-test-1", true
		delete(tile, "openMode")
		code, resp := putTile(c, d)
		if code != 200 {
			t.Fatalf("to sshScript: %d %v", code, resp)
		}
		d = v3BodyOldForB5e(t, c, "d1")
		tile = sshTile(d)
		tile["type"], tile["url"] = "link", "https://example.com"
		for _, k := range []string{"computer", "action", "showOutput", "whenClicked", "stopAfterMinutes", "signedInOnly"} {
			delete(tile, k)
		}
		code, resp = c.do("PUT", "/api/dashboards/d1", map[string]interface{}{"schema": 3, "dashboard": d, "revision": d["revision"], "layoutVersion": configdoc.LayoutVersion})
		if code != 200 {
			t.Fatalf("back to link: %d %v", code, resp)
		}
	})
}

func TestUpgradeWritesNoSshScriptFields(t *testing.T) {
	// A plain 2.x entry gains none of the SSH script fields and is not made an SSH script tile.
	doc, err := configdoc.MigrateV2(configdoc.Obj{"dashboards": []any{legacyDash("First")}})
	if err != nil {
		t.Fatal(err)
	}
	configdoc.Walk(doc, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		for _, k := range []string{"computer", "action", "showOutput", "whenClicked", "stopAfterMinutes", "signedInOnly"} {
			if _, has := n[k]; has {
				t.Errorf("upgrade wrote %q on %v", k, n["id"])
			}
		}
		if n["type"] == "sshScript" {
			t.Errorf("upgrade made %v an SSH script tile", n["id"])
		}
		return true
	})
	// A 2.x entry that carries one of the names (2.x has no such field) is never accepted quietly: the
	// result either fails the conversion or is refused by name when verified.
	v2 := legacyDash("First")
	v2["tabs"].([]interface{})[0].(map[string]interface{})["groups"].([]interface{})[0].(map[string]interface{})["entries"].([]interface{})[0].(map[string]interface{})["action"] = "backup"
	out, err := configdoc.MigrateV2(configdoc.Obj{"dashboards": []any{v2}})
	if err != nil {
		t.Logf("conversion refused: %v", err)
		return
	}
	if err := configdoc.VerifyImportedDashboard(out["dashboards"].([]any)[0].(configdoc.Obj)); err == nil {
		t.Error("a 2.x entry carrying action was converted and verified without a word")
	} else if !strings.Contains(err.Error(), "action is only for SSH script tiles") {
		t.Errorf("unexpected refusal: %v", err)
	}
}
