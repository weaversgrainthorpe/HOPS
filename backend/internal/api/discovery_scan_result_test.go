package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// PATCH /api/discovery/scan/results/{id} (phase 3.7b step b8): a row of the latest scan ticked, ignored, filed in a
// category or given its Edit… changes, on the tables, beside the old route (its tests stay until b18). Made-up
// addresses only.

// resultPath is the route of result id.
func resultPath(id int64) string { return "/api/discovery/scan/results/" + strconv.FormatInt(id, 10) }

// latestRow is GET /api/discovery/scan's only row.
func latestRow(t *testing.T, c *apiClient) map[string]any {
	t.Helper()
	results, _ := latestScanOrNil(t, c)["results"].([]any)
	if len(results) != 1 {
		t.Fatalf("latest scan's results: %v", results)
	}
	row, _ := results[0].(map[string]any)
	return row
}

// Every part of a row at once: the answer is the row as GET reads it, with Edit…'s full link settings (its icon a
// pointer, how it opens, its away address, its status check with a wait up to 120 seconds, its codes).
func TestAResultIsTickedFiledAndEditedOnTheScanRoute(t *testing.T) {
	r, c, tables := latestScanRouter(t, nil)
	t.Cleanup(r.discoveryOrch.Stop)
	_, id := finishedInTables(t, tables)
	edits := map[string]any{"name": "Films", "url": "https://films.example.com/", "icon": "mdi:filmstrip",
		"openMode": "sametab", "awayUrl": "https://away.example.com/", "statusCheck": true, "checkTimeoutSeconds": 120,
		"checkMustContain": "Plex", "upCodes": []any{map[string]any{"from": 200, "to": 299}}, "colour": "#112233",
		"textColour": "light", "edited": true}
	code, resp := c.do(http.MethodPatch, resultPath(id), map[string]any{"choice": "ticked", "category": " media ", "edits": edits})
	row, _ := resp["result"].(map[string]any)
	if code != http.StatusOK || row == nil {
		t.Fatalf("patch: %d %v", code, resp)
	}
	e, _ := row["edits"].(map[string]any)
	if row["id"] != float64(id) || row["choice"] != "ticked" || row["category"] != "media" || e["name"] != "Films" ||
		e["icon"] != "mdi:filmstrip" || e["openMode"] != "sametab" || e["awayUrl"] != "https://away.example.com/" ||
		e["statusCheck"] != true || e["checkTimeoutSeconds"] != float64(120) || e["edited"] != true {
		t.Fatalf("answered %v", row)
	}
	if codes, _ := e["upCodes"].([]any); len(codes) != 1 {
		t.Fatalf("codes %v", e["upCodes"])
	}
	// The same row GET reads.
	got := latestRow(t, c)
	if got["choice"] != "ticked" || got["category"] != "media" || got["edits"].(map[string]any)["name"] != "Films" {
		t.Fatalf("read back %v", got)
	}
	// Untick alone: Edit…'s changes stay.
	if code, resp := c.do(http.MethodPatch, resultPath(id), map[string]any{"choice": "none"}); code != http.StatusOK ||
		resp["result"].(map[string]any)["edits"].(map[string]any)["name"] != "Films" {
		t.Fatalf("untick: %d %v", code, resp)
	}
	// Other methods are refused; GET is the scan's.
	if code, _ := c.do(http.MethodGet, resultPath(id), nil); code != http.StatusMethodNotAllowed {
		t.Fatalf("GET a result: %d", code)
	}
}

// Port of TestDiscoveryRow_ValidatesEachOverride onto the new route: Edit…'s changes are checked when saved, by the
// builder Add makes the tile with and every tile save's checks. Refused, nothing kept, the row named by its name
// and address, in plain words: never an id, a JSON key or a column; a refusal of the tile's own check ends with the
// open dialog's next step. R3.3 Q3: a saved Edit… icon can't point into the old icon library ("/icons/<file>").
func TestAResultsEditIsCheckedWhenSaved(t *testing.T) {
	on := true
	cases := []struct {
		name  string
		edits map[string]any
		want  string
		save  bool // the tile check refused it: ends with the dialog's "Change it and click Save."
	}{
		{"away address", map[string]any{"awayUrl": "javascript:alert(1)"}, "its away address must start with", true},
		{"address", map[string]any{"url": "data:text/html,x"}, "its address must start with", true},
		{"old icon library", map[string]any{"icon": "/icons/plex.png"}, "its icon isn't one HOPS has or one of yours", true},
		{"old icon library, other form", map[string]any{"icon": "/icons/user-12.svg", "name": "Films"}, "its icon isn't one HOPS has", true},
		{"text colour", map[string]any{"textColour": "purple"}, "text colour", true},
		{"size", map[string]any{"size": "huge"}, "size", true},
		{"open mode", map[string]any{"openMode": "elsewhere"}, "isn't one HOPS knows", true},
		{"description", map[string]any{"description": strings.Repeat("d", 5000)}, "its description is longer than 2,000 characters", true},
		{"check wait", map[string]any{"statusCheck": on, "checkTimeoutSeconds": 121}, "", true},
		{"check codes", map[string]any{"statusCheck": on, "upCodes": []any{map[string]any{"from": 99, "to": 200}}}, "status codes", true},
		{"check codes twice", map[string]any{"statusCheck": on, "upCodes": []any{map[string]any{"from": 200, "to": 200},
			map[string]any{"from": 200, "to": 299}}}, "the same code twice", true},
		// The store's own refusals after the tile's check: named the same way, its own next step.
		{"opacity", map[string]any{"opacity": 1.5}, "opacity", true},
		{"blank name", map[string]any{"name": "   "}, "it needs a name. Type one, then try again", false},
		{"page icon on a page with none", map[string]any{"icon": "page"}, "this page has no icon of its own. Choose another icon", false},
		{"an icon of yours not there", map[string]any{"icon": "yours:999"}, "the icon you chose isn't one HOPS has or one of yours", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, c, tables := latestScanRouter(t, nil)
			t.Cleanup(r.discoveryOrch.Stop)
			_, id := finishedInTables(t, tables)
			code, resp := c.do(http.MethodPatch, resultPath(id), map[string]any{"choice": "ticked", "edits": tc.edits})
			msg, _ := resp["error"].(string)
			if code != http.StatusBadRequest {
				t.Fatalf("%d %v, want 400", code, resp)
			}
			name := "Plex"
			if n, _ := tc.edits["name"].(string); strings.TrimSpace(n) != "" {
				name = n
			}
			address := "http://192.0.2.10/"
			if u, _ := tc.edits["url"].(string); u != "" {
				address = u
			}
			for _, w := range []string{tc.want, `The settings for "` + name + `" at ` + address + ` were refused: `} {
				if !strings.Contains(msg, w) {
					t.Errorf("%q does not say %q", msg, w)
				}
			}
			for _, bad := range []string{rowCheckDashboard, rowCheckTab, "awayUrl", "statusCheck", "textColour",
				"upCodes", "checkTimeoutSeconds", "edit_", "scan_results", "link_tiles", "tile-", "couldn't make the change"} {
				if strings.Contains(msg, bad) {
					t.Errorf("%q shows %q", msg, bad)
				}
			}
			if tc.save != strings.HasSuffix(msg, rowSaveHint) || strings.Contains(msg, rowAddHint) {
				t.Errorf("%q: ends with the dialog's Save hint %v, want %v (never the Add hint)", msg, !tc.save, tc.save)
			}
			// Nothing kept: not the edits, not the tick sent with them.
			row := latestRow(t, c)
			if row["choice"] != "none" || row["edits"].(map[string]any)["name"] != "" || row["edits"].(map[string]any)["icon"] != "" {
				t.Errorf("a refused change was kept: %v", row)
			}
		})
	}
}

// A request a page never sends is refused before anything is read: an unknown part, a part of the wrong type,
// nothing to change.
func TestAResultChangeHOPSCantReadIsRefused(t *testing.T) {
	r, c, tables := latestScanRouter(t, nil)
	t.Cleanup(r.discoveryOrch.Stop)
	_, id := finishedInTables(t, tables)
	for _, body := range []map[string]any{{"curateState": "selected"}, {"edits": map[string]any{"computer": "x"}},
		{"edits": map[string]any{"opacity": "high"}}, {"choice": 1}, {}} {
		if code, resp := c.do(http.MethodPatch, resultPath(id), body); code != http.StatusBadRequest || resp["code"] != devRefusalCode {
			t.Errorf("%v: %d %v, want a 400 for a page fault", body, code, resp)
		}
	}
	// A choice HOPS doesn't have, or a category that isn't there: refused in words, nothing kept.
	for _, body := range []map[string]any{{"choice": "maybe"}, {"category": "yours:999", "choice": "ticked"}} {
		code, resp := c.do(http.MethodPatch, resultPath(id), body)
		msg, _ := resp["error"].(string)
		if code != http.StatusBadRequest || !strings.HasPrefix(msg, "Couldn't make the change, nothing was changed: ") {
			t.Errorf("%v: %d %v", body, code, resp)
		}
	}
	if row := latestRow(t, c); row["choice"] != "none" || row["category"] != "" {
		t.Errorf("a refused change was kept: %v", row)
	}
}

// A row no longer in the latest scan (a new scan or Clear replaced it, or an address naming none) is refused with
// 404 in words, never a 200 that wrote nothing (port of TestRace_EditAfterReplacement).
func TestAResultNoLongerThereIsSaidAsGone(t *testing.T) {
	r, c, tables := latestScanRouter(t, nil)
	t.Cleanup(r.discoveryOrch.Stop)
	_, id := finishedInTables(t, tables)
	if code, resp := c.do(http.MethodDelete, "/api/discovery/scan", nil); code != http.StatusOK {
		t.Fatalf("clear: %d %v", code, resp)
	}
	_, newer := finishedInTables(t, tables)
	for _, p := range []string{resultPath(id), "/api/discovery/scan/results/abc", "/api/discovery/scan/results/0",
		"/api/discovery/scan/results/" + strconv.FormatInt(newer, 10) + "/x"} {
		code, resp := c.do(http.MethodPatch, p, map[string]any{"choice": "ticked", "edits": map[string]any{"name": "x"}})
		if code != http.StatusNotFound || resp["error"] != resultGoneText {
			t.Errorf("%s: %d %v, want 404 gone", p, code, resp)
		}
	}
	if row := latestRow(t, c); row["choice"] != "none" {
		t.Errorf("the newer scan's row changed: %v", row)
	}
}

// A row already a tile (a tile has the address HOPS found for it) is read-only: refused (409), named as its tile is
// (the name typed in Edit… before Add), at the address the tile has, saying what to do instead.
func TestAnAddedResultIsRefusedNamingItsTile(t *testing.T) {
	r, c, tables := latestScanRouter(t, nil)
	t.Cleanup(r.discoveryOrch.Stop)
	_, id := finishedInTables(t, tables)
	if code, resp := c.do(http.MethodPatch, resultPath(id), map[string]any{"edits": map[string]any{"name": "Films"}}); code != http.StatusOK {
		t.Fatalf("edit: %d %v", code, resp)
	}
	deleteFreshDashboards(t, tables.DB, "this test") // its Home is the only dashboard
	if _, err := tables.DB.Exec(`INSERT INTO dashboards (id, name, path, position, revision) VALUES ('d1', 'Home', '/home', 0, 1);
INSERT INTO tabs (id, dashboard_id, position, name) VALUES ('t1', 'd1', 0, 'Main');
INSERT INTO items (id, kind, tab_id, position, x, y, name) VALUES ('l1', 'link', 't1', 0, 0, 0, 'Films');
INSERT INTO link_tiles (item_id, url) VALUES ('l1', 'http://192.0.2.10/');`); err != nil {
		t.Fatal(err)
	}
	for _, body := range []map[string]any{{"choice": "ticked"}, {"edits": map[string]any{"name": "Twice"}}, {"category": "media"}} {
		code, resp := c.do(http.MethodPatch, resultPath(id), body)
		msg, _ := resp["error"].(string)
		if code != http.StatusConflict || !strings.HasPrefix(msg, `"Films" at http://192.0.2.10/ is already a tile on a dashboard`) ||
			!strings.Contains(msg, "nothing was changed") || !strings.Contains(msg, "edit the tile on its dashboard") {
			t.Errorf("%v: %d %v", body, code, resp)
		}
	}
	if row := latestRow(t, c); row["choice"] != "none" || row["added"] != true {
		t.Errorf("an Added row changed: %v", row)
	}
}

// A change the database can't keep is a failure in words (500), nothing changed, never the database's own words.
func TestAResultChangeThatCantBeSavedSaysSo(t *testing.T) {
	r, c, tables := latestScanRouter(t, nil)
	t.Cleanup(r.discoveryOrch.Stop)
	_, id := finishedInTables(t, tables)
	if _, err := tables.DB.Exec(`CREATE TRIGGER no_tick BEFORE UPDATE OF choice ON scan_results
BEGIN SELECT RAISE(ABORT, 'disk I/O error in scan_results'); END`); err != nil {
		t.Fatal(err)
	}
	code, resp := c.do(http.MethodPatch, resultPath(id), map[string]any{"choice": "ticked", "edits": map[string]any{"name": "Films"}})
	msg, _ := resp["error"].(string)
	if code != http.StatusInternalServerError || !strings.HasPrefix(msg, resultChangeFailedLead) || strings.Contains(msg, "scan_results") ||
		strings.Contains(msg, "RAISE") {
		t.Fatalf("%d %v", code, resp)
	}
	if _, err := tables.DB.ExecContext(context.Background(), `DROP TRIGGER no_tick`); err != nil {
		t.Fatal(err)
	}
	if row := latestRow(t, c); row["choice"] != "none" || row["edits"].(map[string]any)["name"] != "" {
		t.Errorf("a failed change was kept in part: %v", row)
	}
}

// resultTile is the tile Add makes from a row: Edit…'s changes over HOPS's, the icon pointer (Edit…'s, the row's,
// or the page's own picture when it found no other), the check's rules only while it is on. How it opens is stored as
// a tile stores it, with no translation ("newtab" stays "newtab", as on a tile set to In a new tab; Task 5.A3c, G).
func TestAResultsTileIsBuiltFromItsEdits(t *testing.T) {
	on, off := true, false
	half, mine := 0.5, "Mine"
	row := store.ShownResult{Host: "192.0.2.10", URL: "http://192.0.2.10/", Name: "Plex", Description: "Films",
		Icon: "app:plex", PageIconURL: "http://192.0.2.10/favicon.ico"}
	it, page, ae := resultTile(row, "large")
	if ae != nil || page || it.Name != "Plex" || it.Link.URL != "http://192.0.2.10/" || it.Description != "Films" ||
		it.Icon != "app:plex" || it.Size != "large" || it.Kind != store.KindLink || it.Link.StatusCheck {
		t.Fatalf("HOPS's own: %+v %+v page %v %v", it, it.Link, page, ae)
	}
	row.Edits = store.Edits{Name: "Films", URL: "https://films.example.com/", Description: &mine, Icon: "none",
		OpenMode: "newtab", AwayURL: "https://away.example.com/", StatusCheck: &on, CheckTimeoutSeconds: 120,
		CheckMustContain: "ok", UpCodes: []store.CodeRange{{From: 200, To: 299}}, Colour: "#112233", // automatic text: empty
		IconBacking: "#000000", Opacity: &half, Size: "small"}
	it, page, _ = resultTile(row, "large")
	l := it.Link
	if page || it.Name != "Films" || l.URL != "https://films.example.com/" || it.Description != "Mine" || it.Icon != "none" ||
		l.OpenMode != "newtab" || l.AwayURL != "https://away.example.com/" || !l.StatusCheck || l.TimeoutSeconds == nil ||
		*l.TimeoutSeconds != 120 || l.MustContain != "ok" || len(l.UpCodes) != 1 || it.Color != "#112233" || it.TextColor != "" ||
		it.IconBgColor != "" || it.IconOpacity != nil || it.Opacity != &half || it.Size != "small" {
		t.Fatalf("edited: %+v %+v page %v", it, l, page)
	}
	if p, err := rowTileProblems(it); p != "" || err != nil {
		t.Fatalf("a good tile refused: %q %v", p, err)
	}
	// No icon keeps no icon background or icon opacity (Task 5.A3c, C); with an icon, they are the tile's.
	row.Edits.Icon, row.Edits.IconOpacity = "mdi:filmstrip", &half
	if it, _, _ = resultTile(row, "large"); it.IconBgColor != "#000000" || it.IconOpacity != &half {
		t.Fatalf("with an icon: %q %v", it.IconBgColor, it.IconOpacity)
	}
	if p, err := rowTileProblems(it); p != "" || err != nil {
		t.Fatalf("a good tile with an icon refused: %q %v", p, err)
	}
	row.Edits.Icon, row.Edits.IconOpacity = "none", nil
	// The check off: its rules aren't the tile's (decision 4).
	row.Edits.StatusCheck = &off
	if it, _, _ = resultTile(row, "large"); it.Link.StatusCheck || it.Link.TimeoutSeconds != nil || it.Link.MustContain != "" ||
		len(it.Link.UpCodes) != 0 {
		t.Fatalf("check off: %+v", it.Link)
	}
	// The page's own picture: chosen in Edit…, or the row's suggestion when it found no other icon.
	row.Edits = store.Edits{Icon: store.PageIcon}
	if it, page, _ = resultTile(row, ""); !page || it.Icon != "" {
		t.Fatalf("Edit…'s page icon: %q page %v", it.Icon, page)
	}
	row.Edits, row.Icon = store.Edits{}, ""
	if it, page, _ = resultTile(row, ""); !page || it.Icon != "" {
		t.Fatalf("the page's icon as the suggestion: %q page %v", it.Icon, page)
	}
	row.PageIconURL = ""
	if it, page, _ = resultTile(row, ""); page || it.Icon != "" {
		t.Fatalf("no icon at all: %q page %v", it.Icon, page)
	}
	// No name anywhere: its address names it.
	row.Name = ""
	if it, _, _ = resultTile(row, ""); it.Name != "192.0.2.10" {
		t.Fatalf("no name: %q", it.Name)
	}
}
