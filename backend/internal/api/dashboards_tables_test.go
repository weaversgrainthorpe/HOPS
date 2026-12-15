package api

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The data rework, phase 3.2a: dashboards saved to the new tables, each change one transaction.

// wireOf is dashboard id as a signed-in read sends it (the §4.1 tree), to edit and send back.
func wireOf(t *testing.T, h http.Handler, session, id string) map[string]any {
	t.Helper()
	code, body, _ := getJSON(t, h, "/api/config/dashboard/"+id, session)
	if code != http.StatusOK {
		t.Fatalf("read %s: %d %v", id, code, body)
	}
	d, ok := body["dashboard"].(map[string]any)
	if !ok {
		t.Fatalf("read %s: no dashboard in the answer: %v", id, body)
	}
	return d
}

// send makes one request with the admin's session and CSRF token, and reads the JSON answer.
func send(t *testing.T, h http.Handler, method, path string, body any, session, csrf string, header ...string) (int, map[string]any) {
	t.Helper()
	var r *bytes.Reader
	if s, ok := body.(string); ok {
		r = bytes.NewReader([]byte(s))
	} else {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req := authedRequest(method, path, r, session, csrf)
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func saveBody(d map[string]any, revision any) map[string]any {
	return map[string]any{"format": store.ReadFormat, "dashboard": d, "revision": revision}
}

// v3Body is dashboard id as c's signed-in read sends it (wireOf), ready to edit and send back with v3Put.
func v3Body(t *testing.T, c *apiClient, id string) map[string]any {
	t.Helper()
	return wireOf(t, c.h, c.token, id)
}

// v3Put saves dashboard d as c (its lease token and browser too) the way the editor's Save does: the tree read, at
// this HOPS's wire form, made from stored revision rev (saveBody).
func v3Put(c *apiClient, id string, d map[string]any, rev any) (int, map[string]any) {
	return c.do("PUT", "/api/dashboards/"+id, saveBody(d, rev))
}

// putSettings saves a dashboard's own settings the way the editor's Save does: the dashboard as it is, with the
// changes made in its settings (an absent key is unchanged, null makes it follow the global setting again).
func putSettings(t *testing.T, c *apiClient, id string, overrides map[string]any, rev any) (int, map[string]any) {
	t.Helper()
	d := v3Body(t, c, id)
	s, _ := d["settings"].(map[string]any) // absent when every setting follows the global one
	if s == nil {
		s = map[string]any{}
	}
	for k, v := range overrides {
		s[k] = v
	}
	d["settings"] = s
	return v3Put(c, id, d, rev)
}

// currentRev is dashboard id's stored revision, as c's read sends it.
func currentRev(t *testing.T, c *apiClient, id string) int {
	t.Helper()
	n, ok := intRevision(v3Body(t, c, id)["revision"])
	if !ok {
		t.Fatalf("dashboard %s: no revision in the read", id)
	}
	return n
}

// tablesTrees is every dashboard as the store holds it, in order (store.ReadAll): the tables' reader in place of the
// old document's storedDoc. A single dashboard as a read sends it is wireOf (in place of storedDash).
func tablesTrees(t *testing.T, db *sql.DB) []*store.Tree {
	t.Helper()
	_, trees, err := store.ReadAll(t.Context(), db)
	if err != nil {
		t.Fatalf("read the dashboards: %v", err)
	}
	return trees
}

// assertNothingChanged fails when the dashboards the store holds now differ from before (a tablesDump taken
// before the refused write): the tables' "nothing changed" check.
func assertNothingChanged(t *testing.T, db *sql.DB, before, what string) {
	t.Helper()
	if after := tablesDump(t, db); after != before {
		t.Fatalf("%s changed the dashboards:\nbefore %s\nafter  %s", what, before, after)
	}
}

// itemByID finds an item of the wire tree by id.
func itemByID(d map[string]any, id string) map[string]any {
	var found map[string]any
	var walk func(items []any)
	walk = func(items []any) {
		for _, x := range items {
			it, _ := x.(map[string]any)
			if it["id"] == id {
				found = it
			}
			if f, ok := it["folder"].(map[string]any); ok {
				ff, _ := f["items"].([]any)
				walk(ff)
			}
		}
	}
	tabs, _ := d["tabs"].([]any)
	for _, t := range tabs {
		tm, _ := t.(map[string]any)
		items, _ := tm["items"].([]any)
		walk(items)
	}
	return found
}

// tablesDump is every dashboard as the store holds it, to compare before and after.
func tablesDump(t *testing.T, db *sql.DB) string {
	t.Helper()
	b, err := json.Marshal(tablesTrees(t, db))
	if err != nil {
		t.Fatalf("write out the dashboards: %v", err)
	}
	if len(b) == 0 {
		t.Fatal("the dashboards wrote out as nothing")
	}
	return string(b)
}

// Save: the tree read is the tree sent back; a change is stored at the next revision, in the wire form, with
// the dashboards as they are now (`layout`); the old code's copy is never written.
func TestTablesSave(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	d := wireOf(t, h, session, "d1")
	rev := d["revision"]
	tile := itemByID(d, "e1")
	tile["name"], tile["color"] = "Renamed", "#336699"
	d["settings"] = map[string]any{"statusCheckIntervalMinutes": 7}
	code, body := send(t, h, http.MethodPut, "/api/dashboards/d1", saveBody(d, rev), session, csrf)
	if code != http.StatusOK {
		t.Fatalf("save: %d %v", code, body)
	}
	if body["revision"].(float64) != rev.(float64)+1 {
		t.Fatalf("revision %v after %v", body["revision"], rev)
	}
	layout, _ := body["layout"].(map[string]any)
	if layout["format"] != float64(store.ReadFormat) || len(wireDashboards(layout)) != 1 {
		t.Fatalf("layout: %v", layout)
	}
	// The dashboards as they are now travel once, in `layout`: no second copy of the saved one.
	if _, twice := body["dashboard"]; twice {
		t.Fatal("the save answer sends the dashboard a second time")
	}
	tree, err := store.Assemble(t.Context(), db, "d1")
	if err != nil {
		t.Fatal(err)
	}
	var got *store.Item
	tree.Dashboard.Walk(func(_ *store.Tab, _ []*store.Item, it *store.Item) {
		if it.ID == "e1" {
			got = it
		}
	})
	if got == nil || got.Name != "Renamed" || got.Color != "#336699" {
		t.Fatalf("stored: %+v", got)
	}
	if s := tree.Dashboard.Settings.StatusCheckIntervalMinutes; s == nil || *s != 7 {
		t.Fatalf("the dashboard's own setting wasn't saved with it: %v", s)
	}
	code, settings, _ := getJSON(t, h, "/api/dashboards/d1/settings", session)
	ov, _ := settings["overrides"].(map[string]any)
	eff, _ := settings["effective"].(map[string]any)
	if code != http.StatusOK || ov["statusCheckIntervalMinutes"] != float64(7) || eff["statusCheckIntervalMinutes"] != float64(7) ||
		settings["revision"] != body["revision"] {
		t.Fatalf("settings: %d %v", code, settings)
	}
	noOldCopy(t, r.db)
	// Sending back what was stored changes nothing but the revision.
	again := wireOf(t, h, session, "d1")
	if code, body := send(t, h, http.MethodPut, "/api/dashboards/d1", saveBody(again, again["revision"]), session, csrf); code != http.StatusOK {
		t.Fatalf("save again: %d %v", code, body)
	}
}

// What a revision is: a page holding the revision from before the upgrade is behind (the conversion counted
// as a save), so its save is a conflict in plain words, never stored over the converted dashboard; and a
// stale save after another save is the same conflict. Nothing changes.
func TestTablesStaleSaveIsAConflict(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	d := wireOf(t, h, session, "d1")
	if d["revision"] != float64(2) {
		t.Fatalf("the fixture's revision 1 is now %v, want 2 (the conversion counts as a save)", d["revision"])
	}
	before := tablesDump(t, db)
	itemByID(d, "e1")["name"] = "Overwritten"
	code, body := send(t, h, http.MethodPut, "/api/dashboards/d1", saveBody(d, 1), session, csrf)
	if code != http.StatusConflict || body["error"] != "conflict" || body["currentRevision"] != float64(2) ||
		!strings.Contains(body["detail"].(string), "changed by someone else since you loaded it") {
		t.Fatalf("a save from before the upgrade: %d %v", code, body)
	}
	if tablesDump(t, db) != before {
		t.Fatal("a stale save changed something")
	}
	if code, body := send(t, h, http.MethodPut, "/api/dashboards/d1", saveBody(d, 2), session, csrf); code != http.StatusOK {
		t.Fatalf("save: %d %v", code, body)
	}
	if code, body := send(t, h, http.MethodPut, "/api/dashboards/d1", saveBody(d, 2), session, csrf); code != http.StatusConflict || body["error"] != "conflict" {
		t.Fatalf("a second save from the same revision: %d %v", code, body)
	}
}

// A save that fails part-way changes nothing and says so: a write the database fails half-way through the save
// (after the tile's own row, on its link row) leaves every row as it was.
func TestTablesSaveFailingPartWayChangesNothing(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	for _, s := range []string{`CREATE TABLE boom (x INTEGER)`,
		`CREATE TRIGGER boom_on_link AFTER INSERT ON link_tiles WHEN NEW.url = 'https://boom.example.com'
  BEGIN INSERT INTO boom VALUES (1); END`, `DROP TABLE boom`} {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	d := wireOf(t, h, session, "d1")
	before := tablesDump(t, db)
	itemByID(d, "e1")["name"] = "Changed first"
	tabs := d["tabs"].([]any)
	tab := tabs[1].(map[string]any)
	tab["items"] = append(tab["items"].([]any), map[string]any{"id": "new-tile", "kind": "link", "name": "Boom",
		"placement": map[string]any{"x": 40, "y": 40}, "link": map[string]any{"url": "https://boom.example.com", "statusCheck": false}})
	code, body := send(t, h, http.MethodPut, "/api/dashboards/d1", saveBody(d, d["revision"]), session, csrf)
	if code != http.StatusInternalServerError || body["error"] != "Couldn't save the dashboard, nothing was changed. Try again; if it keeps happening, restart HOPS from Settings › Global settings." {
		t.Fatalf("%d %v", code, body)
	}
	if tablesDump(t, db) != before {
		t.Fatal("a save that failed part-way changed something")
	}
}

// A save the checks refuse says which part and why, and writes nothing; so does a picture that isn't there, a
// field HOPS doesn't know, the signed-out view, an address another dashboard has, and a page from before HOPS
// was updated (today's shape).
func TestTablesSaveRefusals(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	other := map[string]any{"name": "Other", "path": "/other"}
	if code, body := send(t, h, http.MethodPost, "/api/dashboards", other, session, csrf); code != http.StatusOK {
		t.Fatalf("create: %d %v", code, body)
	}
	before := tablesDump(t, db)
	cases := []struct {
		name   string
		change func(d map[string]any) any
		code   int
		words  string
	}{
		{"a size HOPS doesn't have", func(d map[string]any) any { itemByID(d, "e1")["size"] = "huge"; return nil }, http.StatusBadRequest,
			`Couldn't save the dashboard, nothing was changed: the tile "A" on the "Main" tab: its size isn't one HOPS knows; choose another.`},
		{"an icon of yours that isn't there", func(d map[string]any) any { itemByID(d, "e1")["icon"] = "yours:999999"; return nil },
			http.StatusBadRequest, `the tile "A" on the "Main" tab: its icon is no longer in Your icons; choose another`},
		{"a background picture that isn't there", func(d map[string]any) any {
			d["background"] = map[string]any{"kind": "picture", "picture": "yours:999999"}
			return nil
		}, http.StatusBadRequest, `its background is no longer in Your backgrounds; choose another`},
		{"a built-in icon HOPS doesn't have", func(d map[string]any) any { itemByID(d, "e1")["icon"] = "mdi:no-such-icon-at-all"; return nil },
			http.StatusBadRequest, `its icon isn't one HOPS has or one of yours; choose another`},
		{"a javascript: address", func(d map[string]any) any {
			itemByID(d, "e1")["link"].(map[string]any)["url"] = "javascript:alert(document.cookie)"
			return nil
		}, http.StatusBadRequest, `the tile "A" on the "Main" tab: its address must start with http://, https://, ftp://, ftps://, ssh:// or mailto:, or be a computer's name or address; javascript: and data: addresses are refused`},
		{"a javascript: away address", func(d map[string]any) any {
			itemByID(d, "e1")["link"].(map[string]any)["awayUrl"] = "javascript:alert(1)"
			return nil
		}, http.StatusBadRequest, `the tile "A" on the "Main" tab: its away address must start with http://`},
		{"a folder that doesn't say whether its title shows", func(d map[string]any) any {
			delete(itemByID(d, "g2")["folder"].(map[string]any), "showTitle")
			return nil
		}, http.StatusBadRequest, `Not saved: this page left out a setting HOPS needs ("showTitle") on the folder "Half1" on the "Main" tab; reload the page, then make your change again.`},
		{"a folder that doesn't say whether it's open", func(d map[string]any) any {
			delete(itemByID(d, "g2")["folder"].(map[string]any), "open")
			return nil
		}, http.StatusBadRequest, `Not saved: this page left out a setting HOPS needs ("open") on the folder "Half1" on the "Main" tab; reload the page, then make your change again.`},
		{"a tile on a tab without its across place", func(d map[string]any) any {
			delete(itemByID(d, "g2")["placement"].(map[string]any), "x")
			return nil
		}, http.StatusBadRequest, `Not saved: this page left out a setting HOPS needs ("x") on the folder "Half1" on the "Main" tab; reload the page, then make your change again.`},
		{"a tile on a tab without its down place", func(d map[string]any) any {
			delete(itemByID(d, "g2")["placement"].(map[string]any), "y")
			return nil
		}, http.StatusBadRequest, `Not saved: this page left out a setting HOPS needs ("y") on the folder "Half1" on the "Main" tab; reload the page, then make your change again.`},
		{"a tile without its name", func(d map[string]any) any {
			delete(itemByID(d, "e1"), "name")
			return nil
		}, http.StatusBadRequest, `Not saved: this page left out a setting HOPS needs ("name") on the tile "Untitled" on the "Main" tab; reload the page, then make your change again.`},
		{"a tab without its name", func(d map[string]any) any {
			delete(d["tabs"].([]any)[1].(map[string]any), "name")
			return nil
		}, http.StatusBadRequest, `Not saved: this page left out a setting HOPS needs ("name") on the "Untitled" tab; reload the page, then make your change again.`},
		{"a script tile that leaves out showOutput", func(d map[string]any) any {
			e := itemByID(d, "e1")
			e["kind"] = "script"
			delete(e, "link")
			sc := map[string]any{"computer": "nas", "action": "backup", "showOutput": true, "whenClicked": "run", "signedInOnly": true}
			delete(sc, "showOutput")
			e["script"] = sc
			return nil
		}, http.StatusBadRequest, `Not saved: this page left out a setting HOPS needs ("showOutput") on the script tile "A" on the "Main" tab; reload the page, then make your change again.`},
		{"a script tile that leaves out whenClicked", func(d map[string]any) any {
			e := itemByID(d, "e1")
			e["kind"] = "script"
			delete(e, "link")
			sc := map[string]any{"computer": "nas", "action": "backup", "showOutput": true, "whenClicked": "run", "signedInOnly": true}
			delete(sc, "whenClicked")
			e["script"] = sc
			return nil
		}, http.StatusBadRequest, `Not saved: this page left out a setting HOPS needs ("whenClicked") on the script tile "A" on the "Main" tab; reload the page, then make your change again.`},
		{"a script tile that leaves out signedInOnly", func(d map[string]any) any {
			e := itemByID(d, "e1")
			e["kind"] = "script"
			delete(e, "link")
			sc := map[string]any{"computer": "nas", "action": "backup", "showOutput": true, "whenClicked": "run", "signedInOnly": true}
			delete(sc, "signedInOnly")
			e["script"] = sc
			return nil
		}, http.StatusBadRequest, `Not saved: this page left out a setting HOPS needs ("signedInOnly") on the script tile "A" on the "Main" tab; reload the page, then make your change again.`},
		// The read always sends these (the required-field principle, 2026-12-01): left out, a save is refused by
		// name, never read as empty or false (review step 17, finding 2: a tab or folder emptied, a dashboard
		// shown to visitors).
		{"a dashboard that leaves out its tabs", func(d map[string]any) any { delete(d, "tabs"); return nil }, http.StatusBadRequest,
			`Not saved: this page left out a setting HOPS needs ("tabs") on the dashboard; reload the page, then make your change again.`},
		{"a dashboard that leaves out adminOnly", func(d map[string]any) any { delete(d, "adminOnly"); return nil }, http.StatusBadRequest,
			`Not saved: this page left out a setting HOPS needs ("adminOnly") on the dashboard; reload the page, then make your change again.`},
		{"a tab that leaves out its items", func(d map[string]any) any {
			delete(d["tabs"].([]any)[0].(map[string]any), "items")
			return nil
		}, http.StatusBadRequest, `Not saved: this page left out a setting HOPS needs ("items") on the "Main" tab; reload the page, then make your change again.`},
		{"a tab that leaves out stopsStatusChecks", func(d map[string]any) any {
			delete(d["tabs"].([]any)[0].(map[string]any), "stopsStatusChecks")
			return nil
		}, http.StatusBadRequest, `Not saved: this page left out a setting HOPS needs ("stopsStatusChecks") on the "Main" tab; reload the page, then make your change again.`},
		{"a folder that leaves out its items", func(d map[string]any) any {
			delete(itemByID(d, "g2")["folder"].(map[string]any), "items")
			return nil
		}, http.StatusBadRequest, `Not saved: this page left out a setting HOPS needs ("items") on the folder "Half1" on the "Main" tab; reload the page, then make your change again.`},
		{"a folder that leaves out stopsStatusChecks", func(d map[string]any) any {
			delete(itemByID(d, "g2")["folder"].(map[string]any), "stopsStatusChecks")
			return nil
		}, http.StatusBadRequest, `Not saved: this page left out a setting HOPS needs ("stopsStatusChecks") on the folder "Half1" on the "Main" tab; reload the page, then make your change again.`},
		{"a link tile that leaves out statusCheck", func(d map[string]any) any {
			delete(itemByID(d, "e1")["link"].(map[string]any), "statusCheck")
			return nil
		}, http.StatusBadRequest, `Not saved: this page left out a setting HOPS needs ("statusCheck") on the tile "A" on the "Main" tab; reload the page, then make your change again.`},
		{"a tile that leaves out its id", func(d map[string]any) any { delete(itemByID(d, "e1"), "id"); return nil }, http.StatusBadRequest,
			`Not saved: this page left out a setting HOPS needs ("id") on the tile "A" on the "Main" tab; reload the page, then make your change again.`},
		{"a note tile that leaves out noteDroop", func(d map[string]any) any {
			e := itemByID(d, "e1")
			e["kind"] = "note"
			delete(e, "link")
			e["note"] = map[string]any{}
			return nil
		}, http.StatusBadRequest, `Not saved: this page left out a setting HOPS needs ("noteDroop") on the note "A" on the "Main" tab; reload the page, then make your change again.`},
		{"a folder below its minimum", func(d map[string]any) any {
			itemByID(d, "g2")["placement"] = map[string]any{"x": 0, "y": 8, "w": 24, "h": 3}
			return nil
		}, http.StatusBadRequest, `Couldn't save the dashboard, nothing was changed: the folder "Half1" on the "Main" tab: it is smaller than its contents need; make it bigger (in edit mode, drag its handles, or right-click it and choose Make this folder big enough), then save again.`},
		{"a field HOPS doesn't know", func(d map[string]any) any { itemByID(d, "e1")["order"] = 3; return nil }, http.StatusBadRequest,
			`Not saved: this page sent a setting HOPS doesn't know ("order") on the tile "A" on the "Main" tab; reload the page, then make your change again.`},
		{"a field HOPS doesn't know, inside a tile's link", func(d map[string]any) any {
			itemByID(d, "e1")["link"].(map[string]any)["showStatus"] = false
			return nil
		}, http.StatusBadRequest, `Not saved: this page sent a setting HOPS doesn't know ("showStatus") on the tile "A" on the "Main" tab; reload the page, then make your change again.`},
		{"a field HOPS doesn't know, on a tab", func(d map[string]any) any { d["tabs"].([]any)[0].(map[string]any)["order"] = 0; return nil },
			http.StatusBadRequest, `Not saved: this page sent a setting HOPS doesn't know ("order") on the "Main" tab; reload the page`},
		{"a field HOPS doesn't know, on the dashboard", func(d map[string]any) any { d["slug"] = "home"; return nil },
			http.StatusBadRequest, `Not saved: this page sent a setting HOPS doesn't know ("slug") on the dashboard; reload the page`},
		{"the signed-out view", func(d map[string]any) any { d["signedOutView"] = true; return nil }, http.StatusBadRequest, signedOutViewWriteText},
		// Phase 3.9 b13c: the save to the tables bounds the names as the old save did (characters, not bytes).
		{"a dashboard name over the limit", func(d map[string]any) any { d["name"] = strings.Repeat("é", MaxDashboardNameRunes+1); return nil },
			http.StatusBadRequest, `Dashboard "` + strings.Repeat("é", 57) + "…" + `": its name is longer than 200 characters, the most HOPS allows; shorten it to 200 characters or fewer (in edit mode on that dashboard, click Dashboard in the bar at the bottom), then try again.`},
		{"a tab name over the limit", func(d map[string]any) any {
			d["tabs"].([]any)[0].(map[string]any)["name"] = strings.Repeat("é", MaxDashboardNameRunes+1)
			return nil
		}, http.StatusBadRequest, `Dashboard "Home", tab "` + strings.Repeat("é", 57) + "…" + `": its name is longer than 200 characters, the most HOPS allows; shorten it to 200 characters or fewer (in edit mode on that dashboard, click the pencil next to the tab's name), then try again.`},
		{"another dashboard's address", func(d map[string]any) any { d["path"] = "/other"; return nil }, http.StatusConflict, "path_taken"},
		{"today's shape", func(d map[string]any) any {
			return map[string]any{"schema": 3, "dashboard": d, "revision": d["revision"], "layoutVersion": 3}
		}, http.StatusConflict, "HOPS was updated since this page was loaded, so this change was not saved; reload the page"},
	}
	for _, c := range cases {
		d := wireOf(t, h, session, "d1")
		body := c.change(d)
		if body == nil {
			body = saveBody(d, d["revision"])
		}
		code, answer := send(t, h, http.MethodPut, "/api/dashboards/d1", body, session, csrf)
		text := fmt_(answer["error"]) + " " + fmt_(answer["detail"])
		if code != c.code || !strings.Contains(text, c.words) {
			t.Errorf("%s: %d %s", c.name, code, text)
		}
		for _, said := range []string{fmt_(answer["error"]), fmt_(answer["detail"])} {
			if strings.Contains(strings.TrimSpace(said), ". ") { // review #9: what and where, in one sentence
				t.Errorf("%s: more than one sentence: %s", c.name, said)
			}
		}
		if strings.Contains(text, "constraint") || strings.Contains(text, "items.") {
			t.Errorf("%s: database words in the answer: %s", c.name, text)
		}
		if tablesDump(t, db) != before {
			t.Fatalf("%s: a refused save changed something", c.name)
		}
	}
}

// Decision 4 at Save: what another choice hides is dropped and said back; the rest is saved.
func TestTablesSaveDropsHiddenValues(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	d := wireOf(t, h, session, "d1")
	tile := itemByID(d, "e2")
	link := tile["link"].(map[string]any)
	link["statusCheck"], link["mustContain"] = false, "ok"
	d["header"] = map[string]any{"title": "none", "titleText": "Hidden title"}
	code, body := send(t, h, http.MethodPut, "/api/dashboards/d1", saveBody(d, d["revision"]), session, csrf)
	if code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	dropped, _ := body["dropped"].([]any)
	warning, _ := body["warning"].(string)
	if len(dropped) != 2 || !strings.Contains(warning, `the tile "B" on the "Main" tab: its status check settings (its status check is off)`) ||
		!strings.Contains(warning, `the dashboard "Home": its header's own title text (the header is set to show no title)`) ||
		!strings.HasPrefix(warning, "Saved. HOPS left out settings that other choices hide") {
		t.Fatalf("%v / %q", dropped, warning)
	}
	tree, _ := store.Assemble(t.Context(), db, "d1")
	if tree.Dashboard.Header.TitleText != "" || tree.Dashboard.Header.Title != "none" {
		t.Fatalf("header: %+v", tree.Dashboard.Header)
	}
}

// Decision 4 for a note (phase 3.2b step 8): the editor keeps a note's pin whatever its shape and sends it; saved as a
// Speech bubble, the server drops the pin and its answer says so once, in the one wording; the rest is saved.
func TestTablesSaveDropsSpeechBubblePin(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	d := wireOf(t, h, session, "d1")
	tab := d["tabs"].([]any)[0].(map[string]any)
	tab["items"] = append(tab["items"].([]any), map[string]any{
		"id": "speech-1", "kind": "note", "name": "Shopping", "placement": map[string]any{"x": 0, "y": 400},
		"note": map[string]any{"shape": "speech", "pin": "round", "pinColor": "#3b82f6", "noteDroop": false},
	})
	code, body := send(t, h, http.MethodPut, "/api/dashboards/d1", saveBody(d, d["revision"]), session, csrf)
	if code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	dropped, _ := body["dropped"].([]any)
	warning, _ := body["warning"].(string)
	if len(dropped) != 1 || strings.Count(warning, "its pin") != 1 ||
		!strings.Contains(warning, `the note "Shopping" on the "`+tab["name"].(string)+`" tab: its pin (only a pinned note has one, and this note is a speech bubble)`) ||
		!strings.HasPrefix(warning, "Saved. HOPS left out settings that other choices hide") {
		t.Fatalf("%v / %q", dropped, warning)
	}
	tree, _ := store.Assemble(t.Context(), db, "d1")
	for _, it := range tree.Dashboard.Tabs[0].Items {
		if it.ID == "speech-1" {
			if it.Note == nil || it.Note.Shape != "speech" || it.Note.Pin != "" || it.Note.PinColor != "" {
				t.Fatalf("note: %+v", it.Note)
			}
			return
		}
	}
	t.Fatal("the note wasn't saved")
}

// Two browsers: while one edits (its lease), another's save is refused saying who is editing; the editor's own
// save, carrying its lease, goes ahead (as today).
func TestTablesSaveLease(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	code, lease := send(t, h, http.MethodPost, "/api/dashboards/d1/edit-lease", map[string]any{"token": ""}, session, csrf)
	token, _ := lease["token"].(string)
	if code != http.StatusOK || token == "" {
		t.Fatalf("lease: %d %v", code, lease)
	}
	d := wireOf(t, h, session, "d1")
	other, otherCSRF := loginTestUserWithCSRF(t, h) // another browser: another sign-in
	code, body := send(t, h, http.MethodPut, "/api/dashboards/d1", saveBody(d, d["revision"]), other, otherCSRF)
	if code != http.StatusConflict || body["editLease"] != true || !strings.Contains(body["error"].(string), `"Home" is being edited in another browser`) {
		t.Fatalf("another browser's save: %d %v", code, body)
	}
	// Nor can it delete the dashboard, alone or with others (review 1 of 3.2a, finding 10).
	before := tablesDump(t, db)
	rev := fmt.Sprint(d["revision"])
	code, body = send(t, h, http.MethodDelete, "/api/dashboards/d1?revision="+rev, nil, other, otherCSRF)
	if code != http.StatusConflict || body["editLease"] != true || !strings.Contains(body["error"].(string), `"Home" is being edited in another browser`) {
		t.Fatalf("another browser's delete: %d %v", code, body)
	}
	several := map[string]any{"dashboards": []any{map[string]any{"id": "d1", "revision": d["revision"]}}}
	code, body = send(t, h, http.MethodPost, "/api/dashboards/delete", several, other, otherCSRF)
	if code != http.StatusConflict || body["editLease"] != true {
		t.Fatalf("another browser's delete of several: %d %v", code, body)
	}
	if tablesDump(t, db) != before {
		t.Fatal("another browser's delete changed something")
	}
	if code, body := send(t, h, http.MethodPut, "/api/dashboards/d1", saveBody(d, d["revision"]), session, csrf, editLeaseHeader, token); code != http.StatusOK {
		t.Fatalf("the editor's own save: %d %v", code, body)
	}
	// A dashboard that isn't there: the lease is refused as before.
	if code, _ := send(t, h, http.MethodPost, "/api/dashboards/gone/edit-lease", map[string]any{"token": ""}, session, csrf); code != http.StatusNotFound {
		t.Fatalf("lease on a missing dashboard: %d", code)
	}
}

// A visitor can't save, and is told nothing more than before (the sign-in answer).
func TestTablesVisitorsCantSave(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session := loginTestUser(t, h)
	d := wireOf(t, h, session, "d1")
	before := tablesDump(t, db)
	b, _ := json.Marshal(saveBody(d, d["revision"]))
	for _, p := range []string{"/api/dashboards/d1", "/api/dashboards", "/api/dashboards/order", "/api/dashboards/d1/duplicate"} {
		for _, m := range []string{http.MethodPut, http.MethodPost, http.MethodDelete} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(m, p, bytes.NewReader(b)))
			if w.Code != http.StatusUnauthorized && w.Code != http.StatusForbidden {
				t.Fatalf("visitor %s %s: %d %s", m, p, w.Code, w.Body.String())
			}
			if strings.Contains(w.Body.String(), "Home") || strings.Contains(w.Body.String(), "revision") {
				t.Fatalf("visitor %s %s was told about the dashboard: %s", m, p, w.Body.String())
			}
		}
	}
	if tablesDump(t, db) != before {
		t.Fatal("a visitor changed something")
	}
}

// Create, duplicate, reorder, delete one and delete several: each in the tables, with the dashboards as they
// are now; the old code's copy is never written.
func TestTablesCreateDuplicateReorderDelete(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	code, body := send(t, h, http.MethodPost, "/api/dashboards", map[string]any{"name": "Media", "path": "media"}, session, csrf)
	if code != http.StatusOK || body["revision"] != float64(1) {
		t.Fatalf("create: %d %v", code, body)
	}
	media, _ := body["id"].(string)
	if layout, _ := body["layout"].(map[string]any); len(wireDashboards(layout)) != 2 {
		t.Fatalf("create's layout: %v", body["layout"])
	}
	if code, body := send(t, h, http.MethodPost, "/api/dashboards", map[string]any{"name": "Again", "path": "/media"}, session, csrf); code != http.StatusConflict || body["error"] != "path_taken" {
		t.Fatalf("a taken address: %d %v", code, body)
	}
	code, body = send(t, h, http.MethodPost, "/api/dashboards/d1/duplicate", nil, session, csrf)
	if code != http.StatusOK || body["name"] != "Home (Copy)" || body["path"] != "/home-copy" {
		t.Fatalf("duplicate: %d %v", code, body)
	}
	cp, _ := body["id"].(string)
	index, _ := store.Index(t.Context(), db)
	if len(index) != 3 || index[0].ID != "d1" || index[1].ID != cp || index[2].ID != media {
		t.Fatalf("the copy isn't right after the original: %+v", index)
	}
	copied, _ := store.Assemble(t.Context(), db, cp)
	orig, _ := store.Assemble(t.Context(), db, "d1")
	if n, m := countItems(copied.Dashboard), countItems(orig.Dashboard); n != m || n == 0 {
		t.Fatalf("the copy has %d tiles and folders, the original %d", n, m)
	}
	if code, body := send(t, h, http.MethodPut, "/api/dashboards/order", map[string]any{"order": []string{media, "d1"}}, session, csrf); code != http.StatusBadRequest ||
		!strings.HasPrefix(body["error"].(string), "Couldn't move the dashboards, nothing was changed") {
		t.Fatalf("an order missing one: %d %v", code, body)
	}
	if code, body := send(t, h, http.MethodPut, "/api/dashboards/order", map[string]any{"order": []string{media, cp, "d1"}}, session, csrf); code != http.StatusOK {
		t.Fatalf("order: %d %v", code, body)
	}
	index, _ = store.Index(t.Context(), db)
	if index[0].ID != media || index[2].ID != "d1" || index[2].Revision != 2 {
		t.Fatalf("after the order: %+v", index)
	}
	if code, body := send(t, h, http.MethodDelete, "/api/dashboards/"+cp+"?revision=7", nil, session, csrf); code != http.StatusConflict || body["error"] != "conflict" {
		t.Fatalf("a stale delete: %d %v", code, body)
	}
	if code, body := send(t, h, http.MethodDelete, "/api/dashboards/"+cp+"?revision=1", nil, session, csrf); code != http.StatusOK {
		t.Fatalf("delete: %d %v", code, body)
	}
	several := map[string]any{"dashboards": []any{map[string]any{"id": media, "revision": 1}, map[string]any{"id": "gone", "revision": 1}}}
	if code, body := send(t, h, http.MethodPost, "/api/dashboards/delete", several, session, csrf); code != http.StatusNotFound ||
		!strings.HasPrefix(body["error"].(string), "Nothing was deleted") {
		t.Fatalf("delete several, one gone: %d %v", code, body)
	}
	several = map[string]any{"dashboards": []any{map[string]any{"id": media, "revision": 1}, map[string]any{"id": "d1", "revision": 2}}}
	if code, body := send(t, h, http.MethodPost, "/api/dashboards/delete", several, session, csrf); code != http.StatusOK || body["deleted"] != float64(2) {
		t.Fatalf("delete several: %d %v", code, body)
	}
	if index, _ = store.Index(t.Context(), db); len(index) != 0 {
		t.Fatalf("left: %+v", index)
	}
	noOldCopy(t, r.db)
}

func countItems(d *store.Dashboard) int {
	n := 0
	d.Walk(func(*store.Tab, []*store.Item, *store.Item) { n++ })
	return n
}

// While the tables hold the dashboards, the old code never writes them, whatever route it is reached by: Move
// to (phase 3.3) and removing unrecognised fields each meet one refusal, and nothing changes (an import and a factory
// reset work on the tables since phase 3.9: import_tables_test.go, reset_tables_test.go).
func TestTablesOldCodeNeverWritesDashboards(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	before := tablesDump(t, db)
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/dashboards/transfer", `{"mode":"copy","sourceId":"d1","targetId":"d1"}`},
		{http.MethodPost, "/api/dashboards/transfer/undo", `{}`},
		{http.MethodPost, "/api/dashboards/d1/unknown-fields/remove", `{"revision":2}`},
	} {
		code, body := send(t, h, c.method, c.path, c.body, session, csrf)
		if code == http.StatusOK {
			t.Errorf("%s %s went ahead: %v", c.method, c.path, body)
		}
	}
	noOldCopy(t, r.db)
	if tablesDump(t, db) != before {
		t.Fatal("the old code changed the dashboards")
	}
	// The one write path of the old document refuses by itself.
	w := httptest.NewRecorder()
	if !r.oldDocWriteRefused(w) || w.Code != http.StatusConflict {
		t.Fatalf("oldDocWriteRefused: %d", w.Code)
	}
	if body := w.Body.String(); !strings.Contains(body, oldDocWriteText) || strings.Contains(body, "look") {
		t.Fatalf("oldDocWriteRefused's words: %s", body)
	}
	// The tables hold no unrecognised fields: the answer is none, never the old copy's list.
	if code, body, _ := getJSON(t, h, "/api/dashboards/d1/unknown-fields", session); code != http.StatusOK || len(body["fields"].([]any)) != 0 {
		t.Fatalf("unknown fields: %d %v", code, body)
	}
}

func fmt_(v any) string {
	s, _ := v.(string)
	return s
}

// R17: once saves write the tables, who may see a dashboard is the tables' answer. A dashboard made Admin only by
// a new save (or deleted by one) answers a viewer's status and run questions exactly as a made-up id does.
func TestTablesViewerVisibilityFollowsTheSave(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	if _, err := r.storeDB.Exec(`INSERT INTO tile_status (item_id, checked_at, response_ms, outcome, http_code) VALUES ('e1', 1793527200000, 12, 'ok', 200)`); err != nil {
		t.Fatal(err)
	}
	viewer := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	if w := viewer("/api/status/e1"); !strings.Contains(w.Body.String(), `"up"`) {
		t.Fatalf("before: a viewer should see the visible dashboard's status: %s", w.Body.String())
	}
	d := wireOf(t, h, session, "d1")
	d["adminOnly"] = true
	if code, body := send(t, h, http.MethodPut, "/api/dashboards/d1", saveBody(d, d["revision"]), session, csrf); code != http.StatusOK {
		t.Fatalf("save: %d %v", code, body)
	}
	for _, c := range [][2]string{
		{"/api/status/e1", "/api/status/made-up-tile"},
		{"/api/status?id=e1", "/api/status?id=made-up-tile"},
		{"/api/runs?dashboardId=d1", "/api/runs?dashboardId=made-up-dash"},
		{"/api/runs/computers?dashboardId=d1", "/api/runs/computers?dashboardId=made-up-dash"},
		{"/api/runs/tile?dashboardId=d1&tileId=e1", "/api/runs/tile?dashboardId=made-up-dash&tileId=e1"},
	} {
		hidden, madeUp := viewer(c[0]), viewer(c[1])
		got := strings.ReplaceAll(hidden.Body.String(), "e1", "made-up-tile")
		got = strings.ReplaceAll(got, "d1", "made-up-dash")
		if hidden.Code != madeUp.Code || got != strings.ReplaceAll(madeUp.Body.String(), "e1", "made-up-tile") {
			t.Errorf("%s: %d %s, a made-up id gets %d %s", c[0], hidden.Code, hidden.Body, madeUp.Code, madeUp.Body)
		}
	}
	// The admin still sees it.
	if code, body, _ := getJSON(t, h, "/api/status/e1", session); code != http.StatusOK || body["status"] != "up" {
		t.Fatalf("admin: %d %v", code, body)
	}
	// Deleted by a new save: unknown to a viewer too, though the old copy still has it.
	d = wireOf(t, h, session, "d1")
	d["adminOnly"] = false
	if code, body := send(t, h, http.MethodPut, "/api/dashboards/d1", saveBody(d, d["revision"]), session, csrf); code != http.StatusOK {
		t.Fatalf("save: %d %v", code, body)
	}
	if code, body := send(t, h, http.MethodDelete, "/api/dashboards/d1?revision="+fmtNum(d["revision"].(float64)+1), nil, session, csrf); code != http.StatusOK {
		t.Fatalf("delete: %d %v", code, body)
	}
	if hidden, madeUp := viewer("/api/status/e1"), viewer("/api/status/made-up-tile"); hidden.Code != madeUp.Code ||
		strings.ReplaceAll(hidden.Body.String(), "e1", "made-up-tile") != madeUp.Body.String() {
		t.Fatalf("deleted: %d %s vs %d %s", hidden.Code, hidden.Body, madeUp.Code, madeUp.Body)
	}
}

func fmtNum(f float64) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%f", f), "0"), ".")
}

// The dashboard's own settings, as the editor's status-check hints and the Blocked status checks report read them
// (GET /api/dashboards/{id}/settings, statusCheckBase.ts), come from the tables: after a Save that turns its
// status checks off they say off; after a Save that clears it they follow the global setting again; and a
// dashboard made after the upgrade (never in the old copy) answers too (review of 3.2b piece 1, #1).
func TestTablesSettingsGateFollowsTheSave(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	gate := func(id string) (any, any, any) {
		t.Helper()
		code, s, _ := getJSON(t, h, "/api/dashboards/"+id+"/settings", session)
		if code != http.StatusOK {
			t.Fatalf("settings of %s: %d %v", id, code, s)
		}
		ov, _ := s["overrides"].(map[string]any)
		eff, _ := s["effective"].(map[string]any)
		return ov["statusChecksEnabled"], eff["statusChecksEnabled"], s["revision"]
	}
	save := func(id string, settings map[string]any) any {
		t.Helper()
		d := wireOf(t, h, session, id)
		if settings == nil {
			delete(d, "settings")
		} else {
			d["settings"] = settings
		}
		code, body := send(t, h, http.MethodPut, "/api/dashboards/"+id, saveBody(d, d["revision"]), session, csrf)
		if code != http.StatusOK {
			t.Fatalf("save %s: %d %v", id, code, body)
		}
		return body["revision"]
	}
	rev := save("d1", map[string]any{"statusChecksEnabled": false})
	if own, eff, got := gate("d1"); own != false || eff != false || got != rev {
		t.Fatalf("after turning checks off: own %v, effective %v, revision %v (saved %v)", own, eff, got, rev)
	}
	rev = save("d1", nil)
	if own, eff, got := gate("d1"); own != nil || eff != true || got != rev {
		t.Fatalf("after clearing: own %v, effective %v, revision %v (saved %v)", own, eff, got, rev)
	}
	code, made := send(t, h, http.MethodPost, "/api/dashboards", map[string]any{"name": "New", "path": "/new"}, session, csrf)
	if code != http.StatusOK {
		t.Fatalf("create: %d %v", code, made)
	}
	id, _ := made["id"].(string)
	if own, eff, _ := gate(id); own != nil || eff != true {
		t.Fatalf("a dashboard made after the upgrade: own %v, effective %v", own, eff)
	}
	rev = save(id, map[string]any{"statusChecksEnabled": false})
	if own, eff, got := gate(id); own != false || eff != false || got != rev {
		t.Fatalf("a new dashboard turned off: own %v, effective %v, revision %v", own, eff, got)
	}
	noOldCopy(t, r.db)
}

// Phase 3.12 b4c: the tables hold only what HOPS knows, so "remove unrecognised settings" has nothing to remove: on
// the tables POST /api/dashboards/{id}/unknown-fields/remove is refused in plain words, and it reaches neither the
// old code's document nor the tables (both unchanged), in every build.
func TestUnknownFieldsRemoveOnTheTablesIsRefusedAndChangesNothing(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	before := tablesDump(t, db)
	code, body := send(t, h, http.MethodPost, "/api/dashboards/d1/unknown-fields/remove", `{"revision":2}`, session, csrf)
	if code != http.StatusConflict || errText(body) != unknownFieldsNoneOnTables {
		t.Fatalf("remove unrecognised settings on the tables: %d %v", code, body)
	}
	noOldCopy(t, r.db)
	if tablesDump(t, db) != before {
		t.Fatal("the refused removal changed something")
	}
}

// noOldCopy fails the test when the store database holds the old code's copy: its single document (config) or
// its notices (armed_notices, dismissed_notices). HOPS keeps everything in the tables, and no start makes or opens
// the old copy (phase 3.12 b4b).
func noOldCopy(t *testing.T, db *sql.DB) {
	t.Helper()
	if n := countRows(t, db, `SELECT count(*) FROM sqlite_master WHERE name IN ('config', 'armed_notices', 'dismissed_notices')`); n != 0 {
		t.Fatalf("hops.db holds %d of the old code's tables", n)
	}
}
