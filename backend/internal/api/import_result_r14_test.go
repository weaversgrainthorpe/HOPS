package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Review 3.6c list r13 (R13-1, R13-2, R13-4, R13-6, R13-8 … R13-11): the preview says when the file's pictures can't be
// read or its list of missing pictures is damaged; a picture the dashboards use that the file neither carries nor lists
// is said, in the preview and the import; names in import lines are quoted, and a nameless thing is "Untitled"; the
// icon-set line names the real buttons; a picture held but not shown is under Nothing to do; one walk of where a
// dashboard holds a picture, tested against the other walks; a nameless index entry's refusal; the edit-lease refusal
// never names a dashboard by its id.

// previewOf is the preview's "What it will leave out" for file, imported into a router with nothing stored.
func previewOf(t *testing.T, file []byte) []string {
	t.Helper()
	router, _ := setupTestRouter(t)
	code, prev := newClient(t, router).importFileWith(file, map[string]string{"preview": "true"})
	if code != 200 {
		t.Fatalf("preview: %d %v", code, prev)
	}
	lines := stringsOf(prev["notCarried"])
	for _, l := range lines {
		t.Logf("IMPORT preview line (What it will leave out): %s", l)
	}
	return lines
}

// The preview's two whole-file lines, exact (review r13, R13-1's text).
const (
	wantPreviewAssetsUnreadable = "The pictures in the file can't be read, so the import will add none of them. To bring them in, " +
		"export the dashboards again from the HOPS that made the file, and import that file instead."
	wantPreviewListDamaged = "The file's list of the pictures it couldn't include is damaged, so HOPS can't say which are " +
		"missing. The import lists what to do."
)

// R13-1: the file's pictures unreadable, or its list of missing pictures damaged (not a list, or an entry with no
// path), is said by the preview, from the file alone, first among the picture lines. Phase 3.9 b12l: on the tables.
func TestImportPreviewSaysTheFilesPicturesCantBeRead(t *testing.T) {
	for _, c := range []struct {
		name   string
		change func(cfg, tile map[string]interface{})
		want   []string
	}{
		{"assets not an object", func(cfg, _ map[string]interface{}) { cfg["assets"] = "not a map" }, []string{wantPreviewAssetsUnreadable}},
		{"missingAssets not a list", func(cfg, _ map[string]interface{}) { cfg["missingAssets"] = "nope" }, []string{wantPreviewListDamaged}},
		{"an entry with no path", func(cfg, _ map[string]interface{}) {
			cfg["missingAssets"] = []interface{}{map[string]interface{}{"reason": "x"}}
		}, []string{wantPreviewListDamaged}},
		{"damaged list, before a picture the file lacks", func(cfg, tile map[string]interface{}) {
			tile["iconUrl"] = "/icons/lacking-r14.png"
			cfg["missingAssets"] = []interface{}{map[string]interface{}{"reason": "x"}, map[string]interface{}{"path": "/icons/lacking-r14.png"}}
		}, []string{wantPreviewListDamaged,
			`1 picture the dashboards use isn't in the file: "lacking-r14.png". The import lists where it is used and what to do.`}},
	} {
		got := tablesPreviewOf(t, tablesV3FileOf(t, c.change))
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

// R13-2: a picture the dashboards use that the file neither carries nor lists as missing, and this HOPS hasn't got, is
// said by the import (under Check these, where it is used and what to do) and by the preview: a built-in one this
// version doesn't include, and an uploaded one.
func TestAUsedPictureInNeitherListIsSaid(t *testing.T) {
	// Both halves on the tables (b12l: the uploaded one; b12m: the built-in one).
	builtIn := tablesV3FileOf(t, func(cfg, tile map[string]interface{}) {
		tile["iconUrl"] = "/api/icons/dashboard/not-shipped-r14.svg"
		delete(cfg, "assets")
	})
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	code, res := newClient(t, router).importFile(builtIn)
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	for _, l := range stringsOf(res["notCarried"]) {
		t.Logf("IMPORT line (a built-in icon in neither list, under Check these): %s", l)
	}
	want := `The built-in icon "not-shipped-r14.svg" isn't in this version of HOPS, so it couldn't be added. Dashboard "First", tab "Tab": the tile "Example" in the folder "Group" now shows HOPS's plain icon. To choose another: open the dashboard, click the pencil in the top bar, then the tile's pencil, and click Edit icon.`
	if got := stringsOf(res["notCarried"]); len(got) != 1 || got[0] != want {
		t.Errorf("built-in:\n got %q\nwant %q", got, want)
	}
	for _, l := range stringsOf(res["changes"]) {
		if strings.Contains(l, "not-shipped") || strings.Contains(l, "doesn't have") {
			t.Errorf("the built-in icon is also said in the upgrade's words: %q", l)
		}
	}
	msg := res["message"].(string)
	t.Logf("IMPORT result (a built-in icon in neither list): %s", msg)
	if !strings.Contains(msg, "1 picture from the file couldn't be added; it is listed below, under Check these.") {
		t.Errorf("built-in message: %q", msg)
	}
	if got := tablesPreviewOf(t, builtIn); len(got) != 1 || got[0] != `1 built-in picture the dashboards use isn't in this version of HOPS: "not-shipped-r14.svg". The import lists where it is used and how to choose another.` {
		t.Errorf("built-in preview: %q", got)
	}

	ghost := tablesV3FileOf(t, func(cfg, tile map[string]interface{}) {
		tile["iconUrl"] = "/icons/ghost.png"
		delete(cfg, "assets")
		delete(cfg, "missingAssets")
	})
	_, router, _ = tablesInstall(t, "v2_basic.v31.json")
	code, res = newClient(t, router).importFile(ghost)
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	for _, l := range stringsOf(res["notCarried"]) {
		t.Logf("IMPORT line (an uploaded icon in neither list, under Check these): %s", l)
	}
	want = `The icon "ghost.png" couldn't be added: it isn't in the file. Dashboard "First", tab "Tab": the tile "Example" in the folder "Group" now shows HOPS's plain icon. ` +
		iconUpload + "the tile's pencil, and click Edit icon."
	if got := stringsOf(res["notCarried"]); len(got) != 1 || got[0] != want {
		t.Errorf("uploaded:\n got %q\nwant %q", got, want)
	}
	if got := tablesPreviewOf(t, ghost); len(got) != 1 || got[0] != `1 picture the dashboards use isn't in the file: "ghost.png". The import lists where it is used and what to do.` {
		t.Errorf("uploaded preview: %q", got)
	}
}

// R13-4: a left-out tile's name is in double quotes, with its dashboard when the file has several; a nameless one is
// "Untitled".
func TestALeftOutTileIsNamedInQuotes(t *testing.T) {
	const why = `its address "javascript:alert(1)" isn't one HOPS can open (a web address, or one starting ssh://, ftp:// or mailto:)`
	const tail = ". To add one, make a tile in edit mode and give it an address HOPS can open."
	for _, c := range []struct {
		name       string
		tile       string
		dashboards int
		want       string
	}{
		{"one dashboard", "Odd", 1, `Not brought in: 1 tile with an address HOPS can't open: "Odd": ` + why + tail},
		{"two dashboards", "Odd", 2, `Not brought in: 1 tile with an address HOPS can't open: "Odd" (on "Home"): ` + why + tail},
		{"no name", "  ", 1, `Not brought in: 1 tile with an address HOPS can't open: "Untitled": ` + why + tail},
	} {
		got := addressLines([]addressLeftOut{{dashboard: "Home", tile: c.tile, why: why}}, nil, c.dashboards)
		t.Logf("IMPORT line (a left-out tile, %s): %s", c.name, strings.Join(got, " | "))
		if len(got) != 1 || got[0] != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
	// A nameless tile whose address lost a key is "Untitled" too.
	lines := secretLines(store.ImportSecrets{Dashboards: 1, Places: []store.SecretPlace{{Dashboard: "Home", Kind: "tile", Name: "", Address: []string{"a password"}}}})
	if len(lines) != 1 || !strings.Contains(lines[0], `tile "Untitled" (its address: a password)`) || strings.Contains(lines[0], "(no name)") {
		t.Errorf("cleanup: %q", lines)
	}
}

// R13-6 (the icon-set line names the real buttons) is retired here (phase 3.9 b12n): on the tables an older file's icon
// from a set HOPS doesn't include gets the upgrade's line (decision b4; its lines approved in b7), never the old
// import's importCleanup line: TestImportTablesIconNameFromAnotherSet (a tile: "the tile's pencil, and pick an icon")
// and store TestReaderLineBuiltInMissing's folder case ("the folder's pencil, and pick an icon") cover it.

// R13-8: a picture held only where it doesn't show (a tile with No icon on, a folder whose title is hidden, a background
// set to what's behind) is under Nothing to do; one held where it shows (a folder that shows its own icon) is under
// Check these.
//
// Phase 3.9 b12n: on the tables. A held picture that never shows isn't read at all: the conversion removes it as the
// upgrade does and says so in the upgrade's line, under Nothing to do (decision b4: an older file gives the upgrade's
// rows); nothing is under Check these, and the lead counts it with what needs nothing. Retired from the old test: "the
// export still carries every held picture" - the tables don't keep a picture that never shows (it is removed, said),
// so there is nothing for an export to carry; and the old import's own "couldn't be added ... Nothing you imported
// shows it" line (assetFailLine), replaced by the upgrade's line (b4).
func TestAPictureHeldButNotShownIsNothingToDo(t *testing.T) {
	damaged := map[string]interface{}{"contentType": "image/png", "data": "!!!not base64!!!"}
	file := tablesV3FileOf(t, func(cfg, tile map[string]interface{}) {
		tile["iconUrl"] = "/icons/hidden-r14.png"
		tile["noIcon"] = true
		cfg["assets"] = map[string]interface{}{"/icons/hidden-r14.png": damaged}
	})
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	code, res := newClient(t, router).importFile(file)
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	const tidy = "Tidy-up: 3 settings left over from HOPS 2, which HOPS 3 never used, were removed from your dashboards. Nothing you see has changed. Nothing to do."
	want := []string{`Dashboard "First", tab "Tab": the tile "Example" in the folder "Group" had its icon saved, though it never showed ` +
		`("No icon" was on), so it was removed. The tile looks exactly as before. Nothing to do.`, tidy}
	nothing := stringsOf(res["changesNothingToDo"])
	for _, l := range nothing {
		t.Logf("IMPORT line (a picture only a No icon tile holds, under Nothing to do): %s", l)
	}
	if strings.Join(nothing, "\n") != strings.Join(want, "\n") {
		t.Errorf("Nothing to do:\n got %q\nwant %q", nothing, want)
	}
	if got := append(stringsOf(res["notCarried"]), stringsOf(res["changes"])...); len(got) != 0 {
		t.Errorf("a picture that never shows is under Check these: %q", got)
	}
	msg := res["message"].(string)
	t.Logf("IMPORT result (a picture only a No icon tile holds): %s", msg)
	if msg != `From a HOPS 3 export: added 1 dashboard, "First". 2 parts of the file couldn't come across as they were, and need nothing from you; each is listed below, under Nothing to do.` {
		t.Errorf("message: %q", msg)
	}
	if got := tablesPreviewOf(t, file); len(got) != 0 {
		t.Errorf("the preview lists a picture that never shows: %q", got)
	}

	// Each hidden kind: a folder whose icon doesn't show (its title hidden), and a tab background set to what's behind;
	// the same folder showing its own icon when closed holds it where it shows, so it is under Check these.
	for _, own := range []bool{false, true} {
		file := tablesV3FileOf(t, func(cfg, tile map[string]interface{}) {
			dash := cfg["dashboards"].([]interface{})[0].(map[string]interface{})
			tab := dash["tabs"].([]interface{})[0].(map[string]interface{})
			tab["background"] = map[string]interface{}{"type": "image", "value": "/backgrounds/behind.jpg", "inherit": true}
			folder := rootOf(dash)["children"].([]interface{})[0].(map[string]interface{})
			folder["iconUrl"], folder["showTitle"] = "/icons/fold.png", false
			if own {
				folder["minimisedIcon"] = "own"
			}
			cfg["assets"] = map[string]interface{}{"/icons/fold.png": damaged, "/backgrounds/behind.jpg": damaged}
		})
		_, router, _ := tablesInstall(t, "v2_basic.v31.json")
		code, res := newClient(t, router).importFile(file)
		if code != 200 {
			t.Fatalf("import: %d %v", code, res)
		}
		const tab = `Dashboard "First", tab "Tab": the tab's background had `
		want := []string{
			tab + `its kind saved, though it never showed (it was set to "Use what's behind"), so it was removed. The tab looks exactly as before. Nothing to do.`,
			tab + `its image or colour saved, though it never showed (it was set to "Use what's behind"), so it was removed. The tab looks exactly as before. Nothing to do.`,
		}
		var check []string
		if own {
			check = []string{`The icon "fold.png" couldn't be added: its copy in the file is damaged. Dashboard "First", tab "Tab": the folder "Group" now shows HOPS's plain icon. ` +
				iconUpload + "the folder's pencil, and click Edit icon."}
		} else {
			want = append(want, `Dashboard "First", tab "Tab": the folder "Group" had its icon saved, though it never showed (its title is hidden, `+
				`and closed it shows what's inside), so it was removed. The folder looks exactly as before. Nothing to do.`)
		}
		want = append(want, tidy)
		nothing, failed := stringsOf(res["changesNothingToDo"]), stringsOf(res["notCarried"])
		for _, l := range append(nothing, failed...) {
			t.Logf("IMPORT line (a folder showing its own icon: %v): %s", own, l)
		}
		if strings.Join(nothing, "\n") != strings.Join(want, "\n") || strings.Join(failed, "\n") != strings.Join(check, "\n") {
			t.Errorf("own icon %v:\n nothing %q\n want %q\n check %q\n want %q", own, nothing, want, failed, check)
		}
	}
}

// R13-9: every field of a dashboard that can hold a picture is found, so no walk can drift apart silently.
//
// Phase 3.9 b12n: on the tables there is one walk an import takes: the conversion (store.ConvertAny), which brings in or
// lists each picture where it is used, and the export reads the pictures from the rows it saved. Ported: a 3.x file
// whose every picture field holds a picture of the file, each damaged, so each must come back by name in exactly one
// line (Check these, or Nothing to do for the script tile left out with its computer not paired here). Retired: the
// old document walks it compared (collectLocalAssetRefs, forEachPictureRef: the old export and import, gone with
// b12d); the Settings usage walks of the old document (iconUsageByURL, backgroundUsageWith) are the old Settings
// code's, judged with it.
func TestEveryWalkOfPicturesFindsTheSamePlaces(t *testing.T) {
	bg := func(p string) configdoc.Obj { return configdoc.Obj{"type": "image", "value": p} }
	at := func(x, y, w, h int) configdoc.Obj { return configdoc.Obj{"x": x, "y": y, "w": w, "h": h} }
	folder := func(id, name, icon string, background configdoc.Obj, children ...any) configdoc.Obj {
		return configdoc.Obj{"kind": "folder", "id": id, "name": name, "iconUrl": icon, "background": background,
			"display": "expanded", "size": "medium", "contentSize": "medium", "showTitle": true,
			"content": configdoc.Obj{"children": children}}
	}
	outer := folder("f1", "Outer", "/icons/outer.png", bg("/backgrounds/outer.jpg"),
		folder("f2", "Inner", "/icons/inner.png", configdoc.Obj{"type": "slideshow", "images": []any{"/backgrounds/s1.jpg", "/backgrounds/s2.jpg"}},
			configdoc.Obj{"kind": "tile", "id": "deep", "name": "Deep", "url": "https://d.example", "iconUrl": "/icons/deep.png", "size": "medium"}))
	outer["placement"] = at(0, 2, 12, 6)
	dash := configdoc.Obj{"id": "d", "name": "Home", "path": "/home", "order": 0, "background": bg("/backgrounds/dash.jpg"),
		"tabs": []any{configdoc.Obj{"id": "t", "name": "Main", "order": 0, "iconUrl": "/icons/tab.png", "background": bg("/backgrounds/tab.jpg"),
			"root": configdoc.Obj{"columns": 24, "children": []any{
				configdoc.Obj{"kind": "tile", "id": "a", "name": "Router", "url": "https://r.example", "iconUrl": "/icons/tile.png", "size": "medium", "placement": at(0, 0, 2, 2)},
				configdoc.Obj{"kind": "tile", "id": "n", "type": "note", "name": "Read me", "iconUrl": "/icons/note.png", "size": "medium", "placement": at(2, 0, 2, 2)},
				configdoc.Obj{"kind": "tile", "id": "s", "type": "sshScript", "name": "Reboot", "iconUrl": "/icons/script.png", "size": "medium", "placement": at(4, 0, 2, 2)},
				outer,
			}}}}}
	names := []string{"dash.jpg", "tab.png", "tab.jpg", "tile.png", "note.png", "script.png", "outer.png", "outer.jpg", "inner.png", "s1.jpg", "s2.jpg", "deep.png"}
	assets := map[string]interface{}{}
	var all []string
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case configdoc.Obj:
			for k, e := range x {
				if k != "path" {
					walk(e)
				}
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		case string:
			if strings.HasPrefix(x, "/icons/") || strings.HasPrefix(x, "/backgrounds/") {
				all = append(all, x)
				assets[x] = map[string]interface{}{"contentType": "image/png", "data": "!!!not base64!!!"}
			}
		}
	}
	walk(dash)
	if len(all) != len(names) {
		t.Fatalf("the fixture holds %d picture addresses, want %d: %q", len(all), len(names), all)
	}
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	code, res := newClient(t, h).importFile(picturesExport(t, []configdoc.Obj{dash}, assets, nil))
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	lines := append(stringsOf(res["notCarried"]), stringsOf(res["notCarriedNothingToDo"])...)
	for _, l := range lines {
		t.Logf("IMPORT line (every picture field): %s", l)
	}
	for _, n := range names {
		found := 0
		for _, l := range lines {
			if strings.Contains(l, `"`+n+`"`) {
				found++
			}
		}
		if found != 1 {
			t.Errorf("%q is named in %d lines, want 1", n, found)
		}
	}
}

// R13-10: an index entry with no name is refused without naming it "Untitled". On the tables a dashboard marked
// partial is brought in as the upgrade brings it (decision b4; TestImportTablesOldExportPutRightAsTheUpgradeDoes), so
// one with no name is refused as any nameless dashboard is, in one wording (b12k).
func TestANamelessIndexEntryIsRefusedPlainly(t *testing.T) {
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	for name, d := range map[string]map[string]interface{}{
		"saved only in part": {"id": "dash-inner-77", "partial": true},
		"blank name":         {"id": "dash-inner-78", "name": "  ", "path": "/blank", "tabs": []interface{}{}},
	} {
		file, _ := json.Marshal(map[string]interface{}{"dashboards": []interface{}{d}})
		code, res := newClient(t, router).importFile(file)
		const want = "Couldn't import the file, nothing was changed: a dashboard has no name. Choose another file, or " +
			"export the dashboards again from the HOPS they came from, then import that file. Settings › Logs has the " +
			"technical reason, until HOPS next restarts."
		t.Logf("IMPORT refusal (a dashboard with no name, %s): %v", name, res["error"])
		if code != 400 || res["error"] != want {
			t.Errorf("%s: %d:\n got %q\nwant %q", name, code, res["error"], want)
		}
	}
}

// R13-11: an edit-lease refusal for a dashboard HOPS has no stored copy of never names it by its id.
func TestEditLeaseRefusalNeverNamesADashboardByItsID(t *testing.T) {
	r := &Router{leases: newEditLeases()}
	now := time.Now()
	r.leases.m["dash-inner-9"] = &editLease{token: strings.Repeat("a", 32), since: now, lastSeen: now, lastActive: now, holder: "Chrome on Windows", session: "s1"}
	r.leases.revoked["tok"] = revokedLease{at: now, by: "Firefox on Linux", dashboardID: "dash-inner-8"}
	for _, c := range []struct {
		name, want string
		e          *apiError
	}{
		{"being edited", "This dashboard is being edited in another browser (Chrome on Windows, since " + leaseClock(now) + "). Save or discard there first.",
			r.editLeaseRefusal("dash-inner-9", nil, leaseWriter{token: "b", session: "s2"})},
		{"taken over", "Editing this dashboard was taken over in another browser (Firefox on Linux, at " + leaseClock(now) + "). Your changes here were not saved there.",
			r.editLeaseRefusal("dash-inner-8", nil, leaseWriter{token: "tok", session: "s2"})},
	} {
		if c.e == nil {
			t.Fatalf("%s: not refused", c.name)
		}
		shown := fmt.Sprint(c.e.body["error"], c.e.body["detail"], c.e.body["dashboardName"])
		t.Logf("EDIT refusal (%s, no stored copy): %v", c.name, c.e.body["error"])
		// Review r14, R14-5: a name HOPS doesn't know is "this dashboard", and none is sent (the browser names it).
		if strings.Contains(shown, "dash-inner") || c.e.body["error"] != c.want || c.e.body["detail"] != c.want || c.e.body["dashboardName"] != "" {
			t.Errorf("%s:\n got %q\nwant %q", c.name, shown, c.want)
		}
	}
}
