package api

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Review 3.6c list r11 (R11-1, R11-2, R11-3, R11-4, R11-7, R11-8, R11-12): a picture of the file that couldn't be added
// says where it was used, in the upgrade list's place words, with the clicks for that place (a built-in one is never
// told to be uploaded; one nothing used needs nothing); the lines about the file's pictures as a whole say what to do;
// the preview's "What it will leave out" is ordered by need; the no-dashboards refusal opens like its sisters; what
// came in has a subject; and a dialog import's lead is counted like the one without choices.

// picturesDoc is one dashboard as a 3.0/3.1 export holds it (a valid 3.x document: schemaVersion 3, layoutVersion 2,
// each tab's root of 24 columns with its items placed on that grid, a folder's own items in its content; the shape of
// configdoc/testdata/v3_showcase_export.json): its background, two tabs, tiles and a folder, each using a picture of the
// file. Phase 3.9 b12n: it is imported on the tables (it was an old-copy document with no placements).
func picturesDoc() []configdoc.Obj {
	tile := func(id, name, icon string, x, y int) configdoc.Obj {
		return configdoc.Obj{"kind": "tile", "id": id, "name": name, "url": "http://" + id + ".invalid", "iconUrl": icon,
			"size": "medium", "placement": configdoc.Obj{"x": x, "y": y, "w": 2, "h": 2}}
	}
	inFolder := func(id, name, icon string) configdoc.Obj {
		return configdoc.Obj{"kind": "tile", "id": id, "name": name, "url": "http://" + id + ".invalid", "iconUrl": icon, "size": "medium"}
	}
	return []configdoc.Obj{{
		"id": "home", "name": "Home", "path": "/home", "order": 0,
		"background": configdoc.Obj{"type": "image", "value": "/backgrounds/dash.jpg"},
		"tabs": []any{
			configdoc.Obj{"id": "main", "name": "Main", "order": 0,
				"background": configdoc.Obj{"type": "image", "value": "/backgrounds/garage.jpg"},
				"root": configdoc.Obj{"columns": 24, "children": []any{
					tile("t1", "Router", "/icons/broken.png", 0, 0),
					tile("t2", "NAS", "/icons/shared.png", 2, 0),
					tile("t3", "Pi", "/icons/shared.png", 4, 0),
					configdoc.Obj{"kind": "folder", "id": "f1", "name": "Tools", "iconUrl": "/icons/fold.png",
						"display": "expanded", "size": "medium", "contentSize": "medium", "showTitle": true,
						"placement":  configdoc.Obj{"x": 0, "y": 2, "w": 12, "h": 6},
						"background": configdoc.Obj{"type": "slideshow", "images": []any{"/backgrounds/a.jpg", "/backgrounds/b.jpg"}},
						"content":    configdoc.Obj{"children": []any{inFolder("t4", "Plex", "/api/icons/dashboard/no-such-icon-r12.svg")}}},
				}}},
			configdoc.Obj{"id": "media", "name": "Media", "order": 1, "iconUrl": "/icons/tabicon.png",
				"background": configdoc.Obj{"type": "image", "value": "/presets/gone-r12.jpg"},
				"root":       configdoc.Obj{"columns": 24, "children": []any{tile("t5", "Jelly", "/weird/x.png", 0, 0)}}},
		},
	}}
}

// picturesExport is a 3.x export of dashboards (picturesDoc's shape) carrying assets and listing missing.
func picturesExport(t *testing.T, dashboards []configdoc.Obj, assets map[string]interface{}, missing []interface{}) []byte {
	t.Helper()
	ds := make([]interface{}, len(dashboards))
	for i, d := range dashboards {
		ds[i] = d
	}
	cfg := map[string]interface{}{"schemaVersion": 3, "layoutVersion": 2, "dashboards": ds, "assets": assets}
	if missing != nil {
		cfg["missingAssets"] = missing
	}
	return v3ExportOf(t, cfg)
}

const (
	iconUpload = "To use the picture, add it with Upload icons on Settings › Icons, then open the dashboard, click the " +
		"pencil in the top bar, then "
	bgUpload = "To use the picture, add it with Upload backgrounds on Settings › Backgrounds, then open the dashboard, " +
		"click the pencil in the top bar, then "
)

// R11-1, R11-2: one exact line per place kind; the several form; a built-in picture with no upload; a picture nothing
// used, under Nothing to do.
func TestImportPictureLinesSayWhereTheyWereUsed(t *testing.T) {
	b64 := func(b []byte) map[string]interface{} {
		return map[string]interface{}{"data": base64.StdEncoding.EncodeToString(b)}
	}
	damaged := map[string]interface{}{"data": "!!!not base64!!!"}
	var db *sql.DB
	importOn := func(file []byte) map[string]interface{} {
		t.Helper()
		var h http.Handler
		_, h, db = tablesInstall(t, "v3_full_fields.json")
		code, res := newClient(t, h).importFile(file)
		if code != 200 {
			t.Fatalf("import: %d %v", code, res)
		}
		return res
	}
	res := importOn(picturesExport(t, picturesDoc(), map[string]interface{}{
		"/icons/broken.png":                         damaged,
		"/backgrounds/dash.jpg":                     damaged,
		"/icons/fold.png":                           damaged,
		"/backgrounds/a.jpg":                        damaged,
		"/api/icons/dashboard/no-such-icon-r12.svg": b64([]byte("<svg/>")),
		"/presets/gone-r12.jpg":                     b64(pngBytes(t)),
		"/icons/tabicon.png":                        damaged,
		"/weird/x.png":                              damaged,
		"/icons/lonely.png":                         damaged,
		"/api/icons/dashboard/nowhere-r12.svg":      b64([]byte("<svg/>")),
	}, []interface{}{
		map[string]interface{}{"path": "/icons/shared.png", "reason": "could not be read"},
		map[string]interface{}{"path": "/backgrounds/garage.jpg", "reason": "could not be read"},
	}))
	failed, unused := stringsOf(res["notCarried"]), stringsOf(res["notCarriedNothingToDo"])
	wantFailed := []string{
		`The icon "shared.png" couldn't be added: it isn't in the file. Dashboard "Home", tab "Main": the tiles "NAS" and "Pi" now show HOPS's plain icon. ` +
			"To use the picture, add it with Upload icons on Settings › Icons, then open the dashboard, click the pencil in the top bar, then each tile's pencil, and click Edit icon.",
		`The background "garage.jpg" couldn't be added: it isn't in the file. Dashboard "Home", tab "Main" now shows what's behind it. ` +
			bgUpload + "the pencil next to the tab's name, and choose a background.",
		`The background "a.jpg" couldn't be added: its copy in the file is damaged. Dashboard "Home", tab "Main": the slideshow of the folder "Tools" goes on without it. ` +
			bgUpload + "the folder's pencil, and choose a background.",
		`The built-in icon "no-such-icon-r12.svg" isn't in this version of HOPS, so it couldn't be added. Dashboard "Home", tab "Main": the tile "Plex" in the folder "Tools" now shows HOPS's plain icon. ` +
			"To choose another: open the dashboard, click the pencil in the top bar, then the tile's pencil, and click Edit icon.",
		`The background "dash.jpg" couldn't be added: its copy in the file is damaged. Dashboard "Home" now shows what's behind it. ` +
			bgUpload + "Dashboard in the bar at the bottom, and choose a background.",
		`The icon "broken.png" couldn't be added: its copy in the file is damaged. Dashboard "Home", tab "Main": the tile "Router" now shows HOPS's plain icon. ` +
			iconUpload + "the tile's pencil, and click Edit icon.",
		`The icon "fold.png" couldn't be added: its copy in the file is damaged. Dashboard "Home", tab "Main": the folder "Tools" now has no icon. ` +
			iconUpload + "the folder's pencil, and click Choose an icon.",
		`The icon "tabicon.png" couldn't be added: its copy in the file is damaged. Dashboard "Home", tab "Media": the tab now has no icon. ` +
			iconUpload + "the pencil next to the tab's name, and click Choose an icon.",
		`The built-in background "gone-r12.jpg" isn't in this version of HOPS, so it couldn't be added. Dashboard "Home", tab "Media" now shows what's behind it. ` +
			"To choose another: open the dashboard, click the pencil in the top bar, then the pencil next to the tab's name, and choose a background.",
		`The picture "x.png" couldn't be added: its copy in the file is damaged. Dashboard "Home", tab "Media": the tile "Jelly" now shows HOPS's plain icon. ` +
			"To use the picture, add it with Upload icons on Settings › Icons, then open the dashboard, " +
			"click the pencil in the top bar, then the tile's pencil, and click Edit icon.",
		// The slideshow's other picture is in neither the file's pictures nor its list (review 3.6c list r13, R13-2).
		`The background "b.jpg" couldn't be added: it isn't in the file. Dashboard "Home", tab "Main": the slideshow of the folder "Tools" goes on without it. ` +
			bgUpload + "the folder's pencil, and choose a background.",
	}
	// A picture nothing imported uses isn't brought in, so it is never read (b12b2): its line says so, whatever its copy
	// (TestImportResultNamesWhereAPictureWasUsed). The old copy's lines ("couldn't be added ... nothing you see is
	// missing") are retired with that decision.
	wantUnused := []string{
		`The picture "lonely.png" in the file wasn't brought in, because nothing you imported uses it. Nothing to do.`,
		`The picture "nowhere-r12.svg" in the file wasn't brought in, because nothing you imported uses it. Nothing to do.`,
	}
	same := func(what string, got, want []string) {
		t.Helper()
		g, w := map[string]bool{}, map[string]bool{}
		for _, l := range got {
			g[l] = true
		}
		for _, l := range want {
			w[l] = true
			if !g[l] {
				t.Errorf("%s: missing line:\n%q", what, l)
			}
		}
		for _, l := range got {
			if !w[l] {
				t.Errorf("%s: unexpected line:\n%q", what, l)
			}
		}
	}
	for _, l := range failed {
		t.Logf("IMPORT line (a picture of the file that couldn't be added, where it was used, under Check these): %s", l)
	}
	for _, l := range unused {
		t.Logf("IMPORT line (a picture of the file that couldn't be added and nothing used, under Nothing to do): %s", l)
	}
	same("Check these", failed, wantFailed)
	same("Nothing to do", unused, wantUnused)
	// Task 6.1, R5-2: what the lines say is what is stored: the folder and the tab that lost their icon have none chosen,
	// which the page draws as no icon.
	for q, name := range map[string]string{
		`SELECT count(*) FROM items WHERE kind = 'folder' AND name = ? AND icon_choice IS NULL AND icon_id IS NULL`: "Tools",
		`SELECT count(*) FROM tabs WHERE name = ? AND icon_choice IS NULL AND icon_id IS NULL`:                      "Media",
	} {
		var n int
		if err := db.QueryRow(q, name).Scan(&n); err != nil || n != 1 {
			t.Errorf("%q has an icon stored, or isn't there (%d, %v): %s", name, n, err, q)
		}
	}

	// The "HOPS couldn't save it in its data folder" case is retired here (phase 3.9 b12m): on the tables a picture
	// HOPS can't write fails the whole import, nothing changed, said in the import's words
	// (TestImportTablesPictureHOPSCantSaveChangesNothing).
	// Only broken.png's line here: every other picture of picturesDoc is in neither of the file's lists (R13-2's lines).
	brokenOnly := func(lines []string) (out []string) {
		for _, l := range lines {
			if strings.HasPrefix(l, `The icon "broken.png"`) {
				out = append(out, l)
			}
		}
		return out
	}
	// Used on two dashboards, by a tile and a folder: each dashboard opened, each place's pencil named.
	two := picturesDoc()
	two = append(two, configdoc.Obj{"id": "work", "name": "Work", "path": "/work", "order": 1, "tabs": []any{configdoc.Obj{"id": "w1", "name": "Desk", "order": 0,
		"root": configdoc.Obj{"columns": 24, "children": []any{configdoc.Obj{"kind": "folder", "id": "f9", "name": "Cams", "iconUrl": "/icons/broken.png",
			"display": "expanded", "size": "medium", "contentSize": "medium", "showTitle": true,
			"placement": configdoc.Obj{"x": 0, "y": 0, "w": 12, "h": 6}, "content": configdoc.Obj{"children": []any{}}}}}}}})
	res = importOn(picturesExport(t, two, map[string]interface{}{"/icons/broken.png": damaged}, nil))
	failed = brokenOnly(stringsOf(res["notCarried"]))
	want := `The icon "broken.png" couldn't be added: its copy in the file is damaged. Dashboard "Home", tab "Main": the tile "Router" now shows HOPS's plain icon. ` +
		`Dashboard "Work", tab "Desk": the folder "Cams" now has no icon. To use the picture, add it with Upload icons on Settings › Icons, then open ` +
		"each dashboard, click the pencil in the top bar, then the tile's pencil or the folder's pencil, and click Edit icon or Choose an icon."
	for _, l := range failed {
		t.Logf("IMPORT line (a picture used on two dashboards, under Check these): %s", l)
	}
	if len(failed) != 1 || failed[0] != want {
		t.Errorf("two dashboards:\n got %q\nwant %q", failed, want)
	}
}

// R11-2 through the import itself: the line names the dashboard as stored, and a picture nothing used is counted under
// Nothing to do, never Check these.
//
// Phase 3.9 b12l: on the tables, an older file's picture that couldn't be added keeps the import's own words (its name,
// why, where it was used), never the upgrade's "HOPS couldn't find among its files"; the answer's Check these and
// Nothing to do are notCarried and notCarriedNothingToDo.
func TestImportResultNamesWhereAPictureWasUsed(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	v2 := map[string]any{
		"dashboards": []any{map[string]any{
			"id": "imp", "name": "Imported", "path": "/imported",
			"tabs": []any{map[string]any{"id": "imptab", "name": "Main", "order": 0,
				"groups": []any{map[string]any{"id": "g1", "name": "G", "entries": []any{
					map[string]any{"id": "e1", "name": "Grafana", "url": "http://g.invalid", "iconUrl": "/icons/beefcafe.png"},
				}}}}},
		}},
		"assets": map[string]any{
			"/icons/beefcafe.png": map[string]any{"contentType": "image/png", "data": "!!!not base64!!!"},
			"/icons/lonely.png":   map[string]any{"contentType": "image/png", "data": "!!!not base64!!!"},
		},
	}
	b, _ := json.Marshal(v2)
	code, res := newClient(t, h).importFile(b)
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	failed, unused := stringsOf(res["notCarried"]), stringsOf(res["notCarriedNothingToDo"])
	for _, l := range append(stringsOf(res["changes"]), stringsOf(res["changesNothingToDo"])...) {
		if strings.Contains(l, "beefcafe") || strings.Contains(l, "Grafana") || strings.Contains(l, "among its files") {
			t.Errorf("the picture is also said in the upgrade's words: %q", l)
		}
	}
	for _, l := range failed {
		t.Logf("IMPORT line (a picture of the file that couldn't be added, from the import, under Check these): %s", l)
	}
	want := `The icon "beefcafe.png" couldn't be added: its copy in the file is damaged. Dashboard "Imported", tab "Main": the tile "Grafana" in the folder "G" now shows HOPS's plain icon. ` +
		iconUpload + "the tile's pencil, and click Edit icon."
	if len(failed) != 1 || failed[0] != want {
		t.Errorf("Check these:\n got %q\nwant %q", failed, want)
	}
	// A picture nothing imported uses isn't brought in at all, so its copy is never read (b12b2): the line says why.
	if len(unused) != 1 || unused[0] != `The picture "lonely.png" in the file wasn't brought in, because nothing you imported uses it. Nothing to do.` {
		t.Errorf("Nothing to do: %q", unused)
	}
	msg := res["message"].(string)
	t.Logf("IMPORT result (a picture used and one nothing used, neither added): %s", msg)
	// The pictures are counted by themselves. No Tidy-up part: the file's order keys are HOPS 2's, but a conversion uses
	// them (the tiles' places), so they aren't HOPS 2's leftovers (Task 5.B1b, W1).
	wantMsg := `From a HOPS 2 export: added 1 dashboard, "Imported". 1 picture from the file couldn't be added; it is listed below, ` +
		`under Check these. 1 picture in the file wasn't brought in, because nothing you imported uses it; it is listed below, under Nothing to do.`
	if msg != wantMsg {
		t.Errorf("message:\n got %q\nwant %q", msg, wantMsg)
	}
	// Two nothing uses: counted as several (was picturesUnusedWords(2, false), the old import's).
	v2["assets"].(map[string]any)["/icons/lonely2.png"] = map[string]any{"contentType": "image/png", "data": "!!!not base64!!!"}
	v2["dashboards"].([]any)[0].(map[string]any)["path"] = "/imported-two"
	v2["dashboards"].([]any)[0].(map[string]any)["name"] = "Imported two"
	b, _ = json.Marshal(v2)
	if code, res = newClient(t, h).importFile(b); code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	const two = "2 pictures in the file weren't brought in, because nothing you imported uses them; each is listed below, under Nothing to do."
	if msg := res["message"].(string); !strings.HasSuffix(msg, two) {
		t.Errorf("two unused pictures:\n got %q\nwant it to end %q", msg, two)
	}
}

// R11-4: the lines about the file's pictures as a whole say the effect and what to do. Phase 3.9 b12l: on the tables,
// through the import itself: a file whose pictures can't be read, or whose list of the pictures it couldn't include is
// damaged, still brings its dashboards in (it was refused as damaged), and says so once, under Check these, with its
// own sentence in the lead.
func TestImportWholePictureLinesSayWhatToDo(t *testing.T) {
	const unreadable = "The pictures in the file couldn't be read, so none were added. Where the file used them, tiles show HOPS's " +
		"plain icon, folders and tabs have no icon, and backgrounds show what's behind them. To use them, export the dashboards " +
		"again from the HOPS that made the file, and import that file."
	const listDamaged = "The file's list of the pictures it couldn't include is damaged, so HOPS can't say which they are. Where they " +
		"were used, tiles show HOPS's plain icon, folders and tabs have no icon, and backgrounds show what's behind them. " +
		"To find them, open each imported dashboard and look for those; to use one, add it with Upload icons on Settings › Icons or Upload " +
		"backgrounds on Settings › Backgrounds."
	for _, c := range []struct {
		name, want, lead string
		change           func(cfg, tile map[string]interface{})
	}{
		{"the file's pictures unreadable", unreadable, "HOPS couldn't read the file's pictures, so none were added; what to do is listed below, under Check these.",
			func(cfg, tile map[string]interface{}) {
				tile["iconUrl"] = "/icons/x-r12.png"
				cfg["assets"] = "not a map"
			}},
		{"the list of missing pictures not a list", listDamaged, "The file's list of the pictures it couldn't include is damaged, so HOPS can't say which are missing; what to do is listed below, under Check these.",
			func(cfg, _ map[string]interface{}) { cfg["missingAssets"] = "nope" }},
		{"two entries with no path", listDamaged, "The file's list of the pictures it couldn't include is damaged, so HOPS can't say which are missing; what to do is listed below, under Check these.",
			func(cfg, _ map[string]interface{}) {
				cfg["missingAssets"] = []interface{}{map[string]interface{}{}, map[string]interface{}{"reason": "x"}}
			}},
	} {
		_, router, _ := tablesInstall(t, "v2_basic.v31.json")
		code, res := newClient(t, router).importFile(tablesV3FileOf(t, c.change))
		if code != 200 {
			t.Fatalf("%s: import: %d %v", c.name, code, res)
		}
		failed := stringsOf(res["notCarried"])
		for _, l := range failed {
			t.Logf("IMPORT line (%s, under Check these): %s", c.name, l)
		}
		if len(failed) != 1 || failed[0] != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, failed, c.want)
		}
		msg := res["message"].(string)
		t.Logf("IMPORT result (%s): %s", c.name, msg)
		if !strings.Contains(msg, `added 1 dashboard, "First". `+c.lead) {
			t.Errorf("%s: lead %q", c.name, msg)
		}
	}
}

// R11-3: the preview's "What it will leave out" is one list ordered by need, as the result is: HOPS 2's settings that
// need something, then the other lines, then HOPS 2's settings that need nothing.
func TestImportPreviewLeavesOutInOrderOfNeed(t *testing.T) {
	dash := v2Dash("h", "Home", "/home")
	tab := dash["tabs"].([]interface{})[0].(map[string]interface{})
	group := tab["groups"].([]interface{})[0].(map[string]interface{})
	group["entries"] = append(group["entries"].([]interface{}), map[string]interface{}{
		"id": "h-bad", "name": "Odd", "url": "javascript:alert(1)", "icon": "mdi:web", "size": "medium", "order": 3})
	var doc map[string]interface{}
	_ = json.Unmarshal(v2File(dash), &doc)
	doc["settings"] = map[string]interface{}{"searchHotkey": "k"}
	doc["theme"] = map[string]interface{}{"mode": "light"}
	file, _ := json.Marshal(doc)
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	code, prev := newClient(t, router).importFileWith(file, map[string]string{"preview": "true"})
	if code != 200 {
		t.Fatalf("preview: %d %v", code, prev)
	}
	lines := stringsOf(prev["notCarried"])
	for _, l := range lines {
		t.Logf("IMPORT preview line (What it will leave out): %s", l)
	}
	at := func(part string) int {
		for i, l := range lines {
			if strings.Contains(l, part) {
				return i
			}
		}
		t.Errorf("no line with %q", part)
		return -1
	}
	theme, tile, hotkey := at(`"Theme"`), at("with an address HOPS can't open"), at(`"Search hotkey"`)
	if len(lines) != 3 || !(theme < tile && tile < hotkey) {
		t.Errorf("order: Theme %d, tile %d, Search hotkey %d; want 0, 1, 2", theme, tile, hotkey)
	}
}

// R11-7: the no-dashboards refusal opens "Not imported: …", like its sisters.
func TestImportNoDashboardsRefusalOpensLikeItsSisters(t *testing.T) {
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	code, res := newClient(t, router).importFile([]byte(`{"dashboards": []}`))
	const want = "Not imported: HOPS found no dashboards in this file. Choose a HOPS export, or a Homer, Dashy or Heimdall file, and import that."
	t.Logf("IMPORT refusal (a file with no dashboards): %v", res["error"])
	if code != 400 || res["error"] != want {
		t.Errorf("%d:\n got %q\nwant %q", code, res["error"], want)
	}
}

// R11-8: what came in with the dashboards is said with a subject.
func TestImportAlsoBroughtInHasASubject(t *testing.T) {
	if got := broughtInWords(7); got != "The import also brought in 7 Font Awesome icons (built into HOPS: they show with no internet)" {
		t.Errorf("broughtInWords(7): %q", got)
	}
	if got := picturesAddedWords(store.ImportedNames{Added: []string{"a", "b"}}, store.ImportedNames{Added: []string{"c"}}); got != "The import also added 3 pictures from the file: 2 icons, to Uploads in Settings › Icons, "+
		"and 1 background, to Uploads in Settings › Backgrounds" {
		t.Errorf("picturesAddedWords(2, 1): %q", got)
	}
}

// R11-12: a dialog import's lead counts each part, as the lead without choices does.
func TestImportDialogLeadIsCounted(t *testing.T) {
	s := newImportSummary()
	s.add("Home", "")
	s.add("Work", "")
	s.Replaced = append(s.Replaced, "Garage")
	s.keep("First", "First (2)", " (at /d1-1, because /d1 is already taken)")
	s.Skipped = append(s.Skipped, "Old")
	want := `Added 2 dashboards, "Home", "Work"; replaced 1 dashboard, "Garage"; kept both, the new one is "First (2)" (at /d1-1, ` +
		`because /d1 is already taken); skipped 1 dashboard, "Old"`
	if got := s.line(); got != want {
		t.Errorf("line:\n got %q\nwant %q", got, want)
	}
}

// TestImportPictureLinesSayWhereTheyWereUsed's "HOPS couldn't save it in its data folder" case, on the tables (phase
// 3.9 b12m): the pictures come in through the door in the import's one transaction, so a picture HOPS can't write into
// its data folder fails the whole import: nothing is changed, and the answer says so in the import's own words, never
// a raw error (as TestImportTablesBrokenIconsChangeNothing for HOPS's own icons). There is no per-picture line to say:
// nothing was imported.
func TestImportTablesPictureHOPSCantSaveChangesNothing(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	file := tablesV3FileOf(t, func(cfg, tile map[string]interface{}) {
		tile["iconUrl"] = "/icons/broken.png"
		cfg["assets"] = map[string]interface{}{"/icons/broken.png": map[string]interface{}{
			"contentType": "image/png", "data": base64.StdEncoding.EncodeToString(distinctPNG(t, 9))}}
	})
	dir := r.pictureStore().Dir()
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := tablesDump(t, db)
	code, resp := newClient(t, h).importFile(file)
	all, _ := json.Marshal(resp)
	t.Logf("IMPORT answer (a picture HOPS can't save in its data folder): %d %s", code, all)
	if code < 400 || resp["success"] == true {
		t.Errorf("the import went ahead: %d %s", code, all)
	}
	// The one data-folder sentence (controller, b12n; tenet 12), never "restart HOPS": restarting doesn't make the
	// data folder writable. Only this cause: any other failure keeps its words (TestImportTablesBrokenIconsChangeNothing).
	want := "Couldn't import the file, nothing was changed: HOPS couldn't save a picture from the file in its data folder. " +
		plainerr.DataFolderCheckSentence + ", then try again."
	if resp["error"] != want {
		t.Errorf("the answer:\n got %q\nwant %q", resp["error"], want)
	}
	if strings.Contains(string(all), "restart HOPS") {
		t.Errorf("the answer sends the admin to restart HOPS: %s", all)
	}
	for _, raw := range []string{"not a directory", "open ", "mkdir", "sql:", dir} {
		if strings.Contains(string(all), raw) {
			t.Errorf("the answer holds %q: %s", raw, all)
		}
	}
	if after := tablesDump(t, db); after != before {
		t.Error("the failed import changed the dashboards")
	}
}
