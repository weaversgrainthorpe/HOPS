package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Remote script tiles (3.2): type "sshScript" with computer, action, showOutput, whenClicked,
// stopAfterMinutes and signedInOnly.

// scriptRig is a helper rig (a remote script tile runs on a paired computer: the rig pairs one) whose dashboard "home"
// has one link tile "A" (e1).
func scriptRig(t *testing.T) (g *helperRig, computer string) {
	t.Helper()
	g = newHelperRig(t)
	computer = g.newHelper().id
	g.putTiles(configdoc.Obj{"id": "e1", "name": "A", "url": "https://a.example.com"})
	return g, computer
}

// asScript makes tile e1 of wire dashboard d a remote script tile on computer, with set's changes (nil leaves a field
// out).
func asScript(d map[string]any, computer string, set map[string]any) map[string]any {
	tile := itemByID(d, "e1")
	delete(tile, "link")
	tile["kind"] = "script"
	sc := map[string]any{"computer": computer, "action": "x", "showOutput": false, "whenClicked": "run", "signedInOnly": true}
	for k, v := range set {
		if v == nil {
			delete(sc, k)
		} else {
			sc[k] = v
		}
	}
	tile["script"] = sc
	return tile
}

// On the tables: each refused value is a refusal in plain words naming the remote script tile and its tab, with nothing
// changed and the dashboard on the log's line (review 3.6c list r17, R17-2); a value of the wrong type is "couldn't
// read… reload" (b5f part 8 F5).
func TestSshScriptValidation(t *testing.T) {
	const (
		refused  = `Couldn't save the dashboard, nothing was changed: the remote script tile "A" on the "Main" tab: `
		badName  = refused + `its script's name must be 1 to 200 characters, not only spaces, with no slash or backslash.`
		notPair  = refused + `the computer it runs on isn't paired with HOPS any more; choose another under Computer (click the tile's pencil), or delete the tile; to run it on that computer again, pair the computer on Settings › HOPS helpers (click Add a computer), then choose it under Computer.`
		stopTime = refused + `its stop-after time must be from 1 minute to 7 days.`
		unread   = `Not saved: HOPS couldn't read what this page sent; reload the page and try again.`
		refLog   = "a dashboard change was refused"
		readLog  = "dashboard save: unreadable dashboard"
		leftLog  = "dashboard save: a required setting left out"
		nameRule = "detail=script_tiles.script_name: 1 to 200 characters, not only spaces, with no slash or backslash (given "
	)
	left := func(field string) string {
		return `Not saved: this page left out a setting HOPS needs ("` + field + `") on the remote script tile "A" on the "Main" tab; reload the page, then make your change again.`
	}
	cases := []struct {
		name         string
		set          map[string]interface{}
		want, logMsg string
		logHas       string
	}{
		{"missing computer", map[string]interface{}{"computer": nil}, left("computer"), leftLog, "field=computer"},
		{"empty computer", map[string]interface{}{"computer": ""}, refused + `it needs a computer to run on.`, refLog, `detail=script_tiles.helper_id: needed (given "")`},
		{"spaces computer", map[string]interface{}{"computer": "  "}, notPair, refLog, "detail=no helper"},
		{"computer too long", map[string]interface{}{"computer": strings.Repeat("h", 65)}, notPair, refLog, "detail=no helper " + strings.Repeat("h", 65)},
		{"computer not a string", map[string]interface{}{"computer": 7}, unread, readLog, "script.computer"},
		{"signedInOnly yes", map[string]interface{}{"signedInOnly": "yes"}, unread, readLog, "script.signedInOnly"},
		{"empty action", map[string]interface{}{"action": ""}, badName, refLog, nameRule + `"")`},
		{"missing action", map[string]interface{}{"action": nil}, left("action"), leftLog, "field=action"},
		{"action not a string", map[string]interface{}{"action": 3}, unread, readLog, "script.action"},
		{"only spaces", map[string]interface{}{"action": "   "}, badName, refLog, nameRule + "   )"},
		{"only whitespace", map[string]interface{}{"action": "\t\n"}, badName, refLog, nameRule + `"\t\n")`},
		{"slash", map[string]interface{}{"action": "a/b"}, badName, refLog, nameRule + "a/b)"},
		{"backslash", map[string]interface{}{"action": `a\b`}, badName, refLog, nameRule + `a\b)`},
		{"too long", map[string]interface{}{"action": strings.Repeat("é", 201)}, badName, refLog, nameRule + strings.Repeat("é", 57) + "…)"},
		{"whenClicked later", map[string]interface{}{"whenClicked": "later"}, refused + `its click choice isn't one HOPS knows; choose another.`, refLog, "given later"},
		{"stop 0", map[string]interface{}{"stopAfterMinutes": 0}, stopTime, refLog, "given 0"},
		{"stop 10081", map[string]interface{}{"stopAfterMinutes": 10081}, stopTime, refLog, "given 10081"},
		{"stop 1.5", map[string]interface{}{"stopAfterMinutes": 1.5}, unread, readLog, "script.stopAfterMinutes"},
		{"stop string", map[string]interface{}{"stopAfterMinutes": "5"}, unread, readLog, "script.stopAfterMinutes"},
		{"showOutput yes", map[string]interface{}{"showOutput": "yes"}, unread, readLog, "script.showOutput"},
		{"a computer not paired", map[string]interface{}{"computer": "h-test-1"}, notPair, refLog, "detail=no helper h-test-1"},
	}
	g, computer := scriptRig(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := tablesDump(t, g.db)
			d := wireOf(t, g.h, g.session, "home")
			asScript(d, computer, tc.set)
			logs := problemLog(t)
			code, resp := send(t, g.h, http.MethodPut, "/api/dashboards/home", saveBody(d, d["revision"]), g.session, g.csrf)
			refusedOnTables(t, tc.name, code, resp, logs, "home", tc.want, tc.logMsg, tc.logHas)
			assertNothingChanged(t, g.db, before, tc.name)
		})
	}
}

func TestSshScriptValidValuesSave(t *testing.T) {
	g, computer := scriptRig(t)
	for i, set := range []map[string]interface{}{
		{"action": "x"},
		{"action": strings.Repeat("é", 200), "stopAfterMinutes": 1, "whenClicked": "run", "showOutput": false, "signedInOnly": false},
		{"action": "backup nightly", "stopAfterMinutes": 10080, "whenClicked": "confirm", "showOutput": true, "signedInOnly": true},
	} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			d := wireOf(t, g.h, g.session, "home")
			asScript(d, computer, set)
			if code, resp := send(t, g.h, http.MethodPut, "/api/dashboards/home", saveBody(d, d["revision"]), g.session, g.csrf); code != 200 {
				t.Fatalf("%v: %d %v", set, code, resp)
			}
			sc := itemByID(wireOf(t, g.h, g.session, "home"), "e1")["script"].(map[string]any)
			for k, v := range set {
				if fmt.Sprint(sc[k]) != fmt.Sprint(v) {
					t.Errorf("%s saved as %v, want %v", k, sc[k], v)
				}
			}
		})
	}
}

// On the tables (phase 3.9 b12y): a remote script tile saved through the dashboard's save keeps every remote script
// field, and an export of it imported as a new dashboard (Keep both) keeps them too. Its YAML half is retired: the
// export is JSON only since 2026-12-13 (nothing offers a YAML export; tenet 12).
func TestSshScriptRoundTripJSON(t *testing.T) {
	g := newHelperRig(t) // a remote script tile runs on a paired computer: the rig pairs one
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
					t.Errorf("%s tile lost remote script fields: %+v", where, sc)
				}
			})
		}
		if found != 1 {
			t.Errorf("%s: %d remote script tiles on %q, want 1", where, found, dashboard)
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
	// The one rule (store.Checkable): a remote script tile is never probed, even with the check On; a link with an address
	// is.
	script := &store.Item{Kind: store.KindScript, Script: &store.Script{Action: "x"}, Link: &store.Link{URL: "https://example.com"}}
	if store.Checkable(script) {
		t.Error("a remote script tile must never be status-checked, even with a URL and the check on")
	}
	if !store.Checkable(&store.Item{Kind: store.KindLink, Link: &store.Link{URL: "https://example.com"}}) {
		t.Error("a link tile with a URL is still checkable")
	}
	// The checker itself (not only the rule) leaves a stored sshScript tile with a URL and the check On
	// out: see TestCheckAllEntries_ProbesOnlyOnTiles in internal/status (tile "ssh").
}

// A type change either way: leftovers are refused by name (never dropped quietly), and a clean tile saves.
// On the tables a tile's kind has its own part: a link or a note carrying a script part, or a script field beside it,
// is refused naming the tile, with nothing changed.
func TestSshScriptFieldsOnOtherTypes(t *testing.T) {
	g, computer := scriptRig(t)
	scriptPart := func() map[string]any {
		return map[string]any{"computer": computer, "action": "backup", "showOutput": false, "whenClicked": "confirm", "signedInOnly": true}
	}
	for _, tc := range []struct {
		name string
		edit func(tile map[string]any)
		want string
	}{
		{"a link with a script part", func(tile map[string]any) { tile["script"] = scriptPart() },
			`Couldn't save the dashboard, nothing was changed: the tile "A" on the "Main" tab: it is a tile but carries a remote script tile's settings; reload the page and make the change again.`},
		{"a note with a script part", func(tile map[string]any) {
			delete(tile, "link")
			tile["kind"], tile["note"], tile["script"] = "note", map[string]any{"noteDroop": false}, scriptPart()
		}, `Couldn't save the dashboard, nothing was changed: the note "A" on the "Main" tab: it is a note but carries a remote script tile's settings; reload the page and make the change again.`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := tablesDump(t, g.db)
			d := wireOf(t, g.h, g.session, "home")
			tc.edit(itemByID(d, "e1"))
			code, resp := send(t, g.h, http.MethodPut, "/api/dashboards/home", saveBody(d, d["revision"]), g.session, g.csrf)
			if code != 400 || resp["error"] != tc.want {
				t.Fatalf("%d %v, want 400 %q", code, resp, tc.want)
			}
			assertNothingChanged(t, g.db, before, tc.name)
		})
	}
	for _, kind := range []string{"link", "note"} {
		for _, field := range []struct {
			k string
			v interface{}
		}{{"computer", "h-test-1"}, {"action", "backup"}, {"showOutput", false}, {"whenClicked", "confirm"}, {"stopAfterMinutes", 30}, {"signedInOnly", true}} {
			t.Run(kind+"/"+field.k, func(t *testing.T) {
				before := tablesDump(t, g.db)
				d := wireOf(t, g.h, g.session, "home")
				tile := itemByID(d, "e1")
				what := "tile"
				if kind == "note" {
					delete(tile, "link")
					tile["kind"], tile["note"], what = "note", map[string]any{"noteDroop": false}, "note"
				}
				tile[field.k] = field.v
				code, resp := send(t, g.h, http.MethodPut, "/api/dashboards/home", saveBody(d, d["revision"]), g.session, g.csrf)
				want := fmt.Sprintf(`Not saved: this page sent a setting HOPS doesn't know (%q) on the %s "A" on the "Main" tab; reload the page, then make your change again.`, field.k, what)
				if code != 400 || resp["error"] != want {
					t.Fatalf("%d %v, want 400 %q", code, resp, want)
				}
				assertNothingChanged(t, g.db, before, kind+" with "+field.k)
			})
		}
	}
	t.Run("clean switch saves both ways", func(t *testing.T) {
		d := wireOf(t, g.h, g.session, "home")
		asScript(d, computer, map[string]any{"action": "backup"})
		if code, resp := send(t, g.h, http.MethodPut, "/api/dashboards/home", saveBody(d, d["revision"]), g.session, g.csrf); code != 200 {
			t.Fatalf("to a remote script tile: %d %v", code, resp)
		}
		d = wireOf(t, g.h, g.session, "home")
		tile := itemByID(d, "e1")
		delete(tile, "script")
		tile["kind"], tile["link"] = "link", map[string]any{"url": "https://example.com", "statusCheck": false}
		if code, resp := send(t, g.h, http.MethodPut, "/api/dashboards/home", saveBody(d, d["revision"]), g.session, g.csrf); code != 200 {
			t.Fatalf("back to a link: %d %v", code, resp)
		}
		if got := itemByID(wireOf(t, g.h, g.session, "home"), "e1"); got["kind"] != "link" || got["script"] != nil {
			t.Errorf("after the switch back: %v", got)
		}
	})
}

func TestUpgradeWritesNoSshScriptFields(t *testing.T) {
	// A plain 2.x entry gains none of the remote script fields and is not made a remote script tile.
	doc, err := migrateV2Doc(configdoc.Obj{"dashboards": []any{legacyDash("First")}})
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
			t.Errorf("upgrade made %v a remote script tile", n["id"])
		}
		return true
	})
	// A 2.x entry that carries one of the names (2.x has no such field) is never accepted quietly: the
	// result either fails the conversion or is refused by name when verified.
	v2 := legacyDash("First")
	v2["tabs"].([]interface{})[0].(map[string]interface{})["groups"].([]interface{})[0].(map[string]interface{})["entries"].([]interface{})[0].(map[string]interface{})["action"] = "backup"
	out, err := migrateV2Doc(configdoc.Obj{"dashboards": []any{v2}})
	if err != nil {
		t.Logf("conversion refused: %v", err)
		return
	}
	if err := configdoc.VerifyDashboard(out["dashboards"].([]any)[0].(configdoc.Obj)); err == nil {
		t.Error("a 2.x entry carrying action was converted and verified without a word")
	} else if !strings.Contains(err.Error(), "action is only for remote script tiles") {
		t.Errorf("unexpected refusal: %v", err)
	}
}
