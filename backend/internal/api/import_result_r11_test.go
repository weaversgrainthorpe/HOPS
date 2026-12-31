package api

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// R10-2: a HOPS 2 setting that needs nothing ("Search hotkey") is under Nothing to do: the box stays green.
func TestImportV2SettingsThatNeedNothingAreUnderNothingToDo(t *testing.T) {
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	code, res := newClient(t, router).importFile(v2WithGlobals(nil, map[string]interface{}{"searchHotkey": "k"}))
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	if n := stringsOf(res["notCarried"]); len(n) != 0 {
		t.Errorf("notCarried (Check these): %q", n)
	}
	nothing := stringsOf(res["v2NothingToDo"])
	if len(nothing) != 1 || !strings.Contains(nothing[0], `"k" no longer does. Nothing to do.`) {
		t.Errorf("v2NothingToDo: %q", nothing)
	}
	// The HOPS on the tables holds "Home", so the file's comes in beside it; HOPS 2's leftovers are the upgrade's
	// Tidy-up line (decision b4), counted after HOPS 2's settings.
	const tidyUp = ` 1 part of the file couldn't come across as it was, and needs nothing from you; it is listed below, under Nothing to do.`
	want := `From a HOPS 2 export: added 2 dashboards, "Home (2)" (at /home-2, because you already have a dashboard called "Home"; its address has the same number), "Work". 1 of ` +
		`HOPS 2's settings in the file has no place in HOPS 3 and changes nothing you see; it is listed below, under Nothing to do.` + tidyUp
	if msg := res["message"].(string); msg != want {
		t.Errorf("message:\n got %q\nwant %q", msg, want)
	}

	// With the others: three under Check these, the hotkey under Nothing to do, each counted in its own place.
	_, router, _ = tablesInstall(t, "v2_basic.v31.json")
	_, res = newClient(t, router).importFile(customGlobals())
	if n, m := len(stringsOf(res["notCarried"])), len(stringsOf(res["v2NothingToDo"])); n != 3 || m != 1 {
		t.Errorf("notCarried %d, v2NothingToDo %d; want 3 and 1", n, m)
	}
	want = `From a HOPS 2 export: added 2 dashboards, "Home (2)" (at /home-2, because you already have a dashboard called "Home"; its address has the same number), "Work". 3 of ` +
		`HOPS 2's settings in the file have no place in HOPS 3, so they weren't imported; each is listed below, under Check ` +
		`these, with what to do instead. 1 of HOPS 2's settings in the file has no place in HOPS 3 and changes nothing you ` +
		`see; it is listed below, under Nothing to do.` + tidyUp
	if msg := res["message"].(string); msg != want {
		t.Errorf("message:\n got %q\nwant %q", msg, want)
	}
	// Two that need nothing: counted as several.
	if got := v2NothingWords(2); got != ". 2 of HOPS 2's settings in the file have no place in HOPS 3 and change nothing you see; each is listed below, under Nothing to do" {
		t.Errorf("v2NothingWords(2): %q", got)
	}
}

// R10-4: the summary says the groups in the box's order: Check these, You may want to look at, Nothing to do.
func TestImportSummaryFollowsTheBoxsOrder(t *testing.T) {
	var v2 map[string]any
	if err := json.Unmarshal(unknownSizeV2(t), &v2); err != nil {
		t.Fatal(err)
	}
	v2["theme"] = map[string]any{"mode": "light"}
	file, _ := json.Marshal(v2)
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	code, res := newClient(t, router).importFile(file)
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	msg := res["message"].(string)
	t.Logf("IMPORT result (all three groups): %s", msg)
	check, look, nothing := strings.Index(msg, "under Check these"), strings.Index(msg, "under You may want to look at"),
		strings.Index(msg, "under Nothing to do")
	if check < 0 || look < 0 || nothing < 0 || !(check < look && look < nothing) {
		t.Errorf("the groups are out of the box's order (%d, %d, %d): %q", check, look, nothing, msg)
	}
}

// R10-6: what came in with the dashboards is its own sentences after the lead; the pictures are said once.
func TestImportBroughtInIsItsOwnSentencesAndPicturesAreSaidOnce(t *testing.T) {
	homer, err := os.ReadFile("../converters/testdata/homer-upstream.yml")
	if err != nil {
		t.Fatal(err)
	}
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	_, res := newClient(t, h).importFile(homer)
	want := `From a Homer file: added 1 dashboard, "Demo dashboard". The import also brought in 7 Font Awesome icons (built into HOPS: ` +
		`they show with no internet). 2 parts of the file couldn't come across as they were; each is listed below, under Check these. ` +
		`1 part of the file couldn't come across as it was, and needs nothing from you; it is listed below, under Nothing to do.`
	if msg := res["message"].(string); msg != want {
		t.Errorf("message:\n got %q\nwant %q", msg, want)
	}

	// On the tables (b12m): an older file's pictures brought in through the door are counted in the lead. The old
	// copy also counted a picture nothing used (sky.png); the tables don't bring one in (b12b2), so it is used here as
	// the dashboard's background, and one nothing uses (unused.png) is said under Nothing to do instead.
	png := base64.StdEncoding.EncodeToString(pngBytes(t))
	pngOf := func(n int) string { return base64.StdEncoding.EncodeToString(distinctPNG(t, n)) }
	v2 := map[string]any{
		"dashboards": []any{map[string]any{
			"id": "imp", "name": "Imported", "path": "/imported",
			"background": map[string]any{"type": "image", "value": "/backgrounds/sky.png"},
			"tabs": []any{map[string]any{"id": "imptab", "name": "Main", "order": 0,
				"groups": []any{map[string]any{"id": "g1", "name": "G", "entries": []any{
					map[string]any{"id": "e1", "name": "Grafana", "url": "http://g.invalid", "iconUrl": "/icons/beefcafe.png"},
					map[string]any{"id": "e2", "name": "Loki", "url": "http://l.invalid", "iconUrl": "/icons/cafebeef.png"},
				}}}}},
		}},
		"assets": map[string]any{
			"/icons/beefcafe.png":  map[string]any{"contentType": "image/png", "data": png},
			"/icons/cafebeef.png":  map[string]any{"contentType": "image/png", "data": pngOf(5)},
			"/backgrounds/sky.png": map[string]any{"contentType": "image/png", "data": pngOf(6)},
			"/icons/unused.png":    map[string]any{"contentType": "image/png", "data": pngOf(7)},
		},
	}
	b, _ := json.Marshal(v2)
	_, pics, _ := tablesInstall(t, "v2_basic.v31.json")
	code, res := newClient(t, pics).importFile(b)
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	msg := res["message"].(string)
	t.Logf("IMPORT result (pictures from the file added): %s", msg)
	want = `From a HOPS 2 export: added 1 dashboard, "Imported". The import also added 3 pictures from the file: 2 icons, to Uploads in ` +
		`Settings › Icons, and 1 background, to Uploads in Settings › Backgrounds.`
	if !strings.HasPrefix(msg, want+" ") {
		t.Errorf("message:\n got %q\nwant it to start %q", msg, want)
	}
	if got := stringsOf(res["notCarriedNothingToDo"]); !contains(got, `The picture "unused.png" in the file wasn't brought in, because nothing you imported uses it. Nothing to do.`) {
		t.Errorf("the picture nothing uses: %q", got)
	}
	if got := picturesAddedWords(store.ImportedNames{Added: []string{"a", "b"}}, store.ImportedNames{}); got != "The import also added 2 pictures from the file: 2 icons, to Uploads in Settings › Icons" {
		t.Errorf("two icons: %q", got)
	}
	// Auto-match icons, said once in the lead (was iconTilesWords, the old import's; on the tables the sentence names
	// Auto-match icons, b7): one tile and several.
	for n, want := range map[int]string{
		1: "Auto-match icons gave 1 tile an icon that matches its name.",
		3: "Auto-match icons gave 3 tiles an icon that matches their names.",
	} {
		var entries []any
		for i, name := range []string{"Grafana", "Plex", "Jellyfin"}[:n] {
			entries = append(entries, map[string]any{"id": fmt.Sprintf("m%d", i), "name": name, "url": "http://m.invalid"})
		}
		file, _ := json.Marshal(map[string]any{"dashboards": []any{map[string]any{
			"id": "match", "name": fmt.Sprintf("Matched %d", n), "path": fmt.Sprintf("/matched-%d", n),
			"tabs": []any{map[string]any{"id": "mt", "name": "Main", "order": 0,
				"groups": []any{map[string]any{"id": "mg", "name": "G", "entries": entries}}}}}}})
		code, res := newClient(t, h).importFileWith(file, map[string]string{"autoMatchIcons": "true"})
		if code != 200 {
			t.Fatalf("import: %d %v", code, res)
		}
		t.Logf("IMPORT result (Auto-match icons, %d tiles): %s", n, res["message"])
		if !strings.Contains(res["message"].(string), want) {
			t.Errorf("%d tiles matched: %q, want it to say %q", n, res["message"], want)
		}
	}
}

// R10-7: each picture that couldn't be added is its own line, named by its file name, in plain words: why, what shows
// instead, and what to do. No address of HOPS's and no code's words.
//
// Phase 3.9 b12m: on the tables. A picture nothing imported uses isn't read there at all (b12b2; its own line,
// TestImportResultNamesWhereAPictureWasUsed), so each picture here is used, by a tile named after it, by the
// dashboard (a background) or by the tab (one the file lacks), and its line says where, as every used one does.
func TestImportPictureThatCouldntBeAddedIsAPlainLine(t *testing.T) {
	b64 := func(b []byte) map[string]interface{} {
		return map[string]interface{}{"data": base64.StdEncoding.EncodeToString(b)}
	}
	assets := map[string]interface{}{
		"/icons/notobj.png":        "a string",
		"/icons/nodata.png":        map[string]interface{}{},
		"/icons/broken.png":        map[string]interface{}{"data": "!!!not base64!!!"},
		"/weird/x.png":             b64(pngBytes(t)),
		"/backgrounds/../../e.png": b64(pngBytes(t)),
		"/icons/page.html":         b64([]byte("<html>")),
		"/icons/huge.png":          b64(append(pngBytes(t), make([]byte, 11<<20)...)),
	}
	file := tablesV3FileOf(t, func(cfg, tile map[string]interface{}) {
		dash := cfg["dashboards"].([]interface{})[0].(map[string]interface{})
		dash["background"] = map[string]interface{}{"type": "image", "value": "/backgrounds/../../e.png"}
		tab := dash["tabs"].([]interface{})[0].(map[string]interface{})
		tab["background"] = map[string]interface{}{"type": "image", "value": "/backgrounds/gone.jpg"}
		folder := rootOf(dash)["children"].([]interface{})[0].(map[string]interface{})
		content := folder["content"].(map[string]interface{})
		tile["iconUrl"] = "/icons/notobj.png"
		for i, ref := range []string{"/icons/nodata.png", "/icons/broken.png", "/weird/x.png", "/icons/page.html", "/icons/huge.png"} {
			t2 := map[string]interface{}{}
			for k, v := range tile {
				t2[k] = v
			}
			t2["id"], t2["name"], t2["iconUrl"] = fmt.Sprintf("pic%d", i), "T "+path.Base(ref), ref
			content["children"] = append(content["children"].([]interface{}), t2)
		}
		tile["name"] = "T notobj.png"
		cfg["assets"] = assets
		cfg["missingAssets"] = []interface{}{map[string]interface{}{"path": "/backgrounds/gone.jpg", "reason": "could not be read"}}
	})
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	code, res := newClient(t, router).importFile(file)
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	tileAt := func(name string) string {
		return `Dashboard "First", tab "Tab": the tile "T ` + name + `" in the folder "Group" now shows HOPS's plain icon. ` +
			iconUpload + "the tile's pencil, and click Edit icon."
	}
	want := map[string]string{
		`The background "gone.jpg" couldn't be added: it isn't in the file. Dashboard "First", tab "Tab" now shows what's behind it. ` +
			bgUpload + "the pencil next to the tab's name, and choose a background.": "",
		`The icon "notobj.png" couldn't be added: its copy in the file is damaged. ` + tileAt("notobj.png"):                                   "",
		`The icon "nodata.png" couldn't be added: its copy in the file is damaged. ` + tileAt("nodata.png"):                                   "",
		`The icon "broken.png" couldn't be added: its copy in the file is damaged. ` + tileAt("broken.png"):                                   "",
		`The icon "page.html" couldn't be added: it isn't a picture HOPS can read (PNG, JPEG, GIF, WebP, SVG or ICO). ` + tileAt("page.html"): "",
		`The icon "huge.png" couldn't be added: it is bigger than the 10 MB HOPS takes for an icon in an import. ` + tileAt("huge.png"):       "",
	}
	// The old copy refused a picture whose address in the file isn't one of HOPS's (x.png at /weird/, e.png at
	// /backgrounds/../../): it wrote each picture at that address in its data folder. The tables keep a picture by its
	// content, never at the file's address, so both come in as pictures of yours and are counted in the lead.
	msg := res["message"].(string)
	t.Logf("IMPORT result (pictures that couldn't be added): %s", msg)
	if !strings.Contains(msg, "The import also added 2 pictures from the file: 1 icon, to Uploads in Settings › Icons, and 1 background, "+
		"to Uploads in Settings › Backgrounds. 6 pictures from the file couldn't be added; each is listed below, under Check these.") {
		t.Errorf("message: %q", msg)
	}
	for _, l := range stringsOf(res["notCarried"]) {
		t.Logf("IMPORT line (a picture of the file that couldn't be added, under Check these): %s", l)
		if _, ok := want[l]; !ok {
			t.Errorf("unexpected line: %q", l)
		}
		delete(want, l)
		if strings.Contains(l, "/api/") || strings.Contains(l, "(entry") || strings.Contains(l, "/icons/") || strings.Contains(l, "/backgrounds/") {
			t.Errorf("a line holds an address or the code's words: %q", l)
		}
	}
	for l := range want {
		t.Errorf("missing line: %q", l)
	}

	// The file's pictures unreadable: import_result_r12_test.go (review 3.6c list r11, R11-4).
}

// Phase 3.9 b12n: the preview says, from the file, the pictures too big for HOPS to take in an import, as the import
// will list them (the old preview found it only as it imported; the tables' dry run knows it before). The limit is the
// picture's own kind's: an 11 MB background is under a background's and comes in, counted, and nothing says it.
func TestImportTablesTooBigPictureIsInThePreview(t *testing.T) {
	file := tablesV3FileOf(t, func(cfg, tile map[string]interface{}) {
		dash := cfg["dashboards"].([]interface{})[0].(map[string]interface{})
		dash["background"] = map[string]interface{}{"type": "image", "value": "/backgrounds/wide.png"}
		tile["iconUrl"] = "/icons/huge.png"
		cfg["assets"] = map[string]interface{}{
			"/icons/huge.png":       map[string]interface{}{"data": base64.StdEncoding.EncodeToString(append(pngBytes(t), make([]byte, 11<<20)...))},
			"/backgrounds/wide.png": map[string]interface{}{"data": base64.StdEncoding.EncodeToString(append(distinctPNG(t, 7), make([]byte, 11<<20)...))},
		}
	})
	want := `1 icon in the file is bigger than the 10 MB HOPS takes for an icon in an import: "huge.png". If you bring in a dashboard that uses it, the import lists where it is used and what to do.`
	if got := tablesPreviewOf(t, file); len(got) != 1 || got[0] != want {
		t.Errorf("preview:\n got %q\nwant [%q]", got, want)
	}
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	code, res := newClient(t, router).importFile(file)
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	msg := res["message"].(string)
	t.Logf("IMPORT result (a too-big icon, an 11 MB background): %s", msg)
	if !strings.Contains(msg, "The import also added 1 picture from the file: 1 background, to Uploads in Settings › Backgrounds.") {
		t.Errorf("the background isn't counted as brought in: %q", msg)
	}
	lines := stringsOf(res["notCarried"])
	if len(lines) != 1 || !strings.HasPrefix(lines[0], `The icon "huge.png" couldn't be added: it is bigger than the 10 MB HOPS takes for an icon in an import. `) {
		t.Errorf("Check these: %q", lines)
	}
}

// R10-8: a file with an empty list of dashboards is refused in HOPS's refusal pattern; no "skipped" field is sent.
func TestImportFileWithNoDashboardsSaysWhatToDo(t *testing.T) {
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	code, res := c.importFile([]byte(`{"dashboards": []}`))
	if code != 400 || res["error"] != "Not imported: HOPS found no dashboards in this file. Choose a HOPS export, or a Homer, Dashy or Heimdall file, and import that." {
		t.Errorf("%d %v", code, res)
	}
	_, res = c.importFile(v2File(v2Dash("solo", "Solo", "/solo")))
	if _, has := res["skipped"]; has {
		t.Errorf("the answer still sends skipped: %v", res["skipped"])
	}
}

// R10-7: a file whose list of the pictures it couldn't include is damaged (not a list, or entries with no path) says
// so once: import_result_r12_test.go's TestImportWholePictureLinesSayWhatToDo, on the tables (b12l).

// Phase 3.9 b12k: on the tables, HOPS 2's settings in an imported file are worded as an import's (the file holds the
// style sheet; the Default view names the dashboard as it is here now, or says it wasn't imported), never the
// upgrade's, under Check these or Nothing to do, and the preview lists them first and last, as the result does.
func TestImportTablesV2SettingsAreTheImportsOwnLines(t *testing.T) {
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	_, res := newClient(t, router).importFile(customGlobals())
	check := stringsOf(res["notCarried"])
	if len(check) != 3 || !strings.HasPrefix(check[0], `Settings: HOPS 2's "Theme" was "light".`) ||
		!strings.Contains(check[1], "Your style sheet is still in the file you imported.") ||
		!strings.Contains(check[2], `opened the dashboard "Work".`) {
		t.Errorf("notCarried (Check these): %q", check)
	}
	for _, l := range append(stringsOf(res["changes"]), stringsOf(res["changesNothingToDo"])...) {
		if strings.Contains(l, "HOPS 2's \"") || strings.Contains(l, "backup you restored") {
			t.Errorf("a HOPS 2 setting in the upgrade's words: %q", l)
		}
	}

	// Work skipped: the Default view says its dashboard wasn't imported, and needs nothing.
	_, router, _ = tablesInstall(t, "v2_basic.v31.json")
	_, res = newClient(t, router).importFileWith(customGlobals(),
		map[string]string{"choices": `["keep","skip"]`, "targets": `["d1",""]`})
	nothing := stringsOf(res["v2NothingToDo"])
	if !contains(nothing, `Settings: HOPS 2's "Default view" in the file you imported opened the dashboard "Work", which wasn't imported. Nothing to do.`) {
		t.Errorf("v2NothingToDo with Work skipped: %q", nothing)
	}

	// The preview: those that need something first, the hotkey last.
	lines := tablesPreviewOf(t, customGlobals())
	if len(lines) < 4 || !strings.HasPrefix(lines[0], `Settings: HOPS 2's "Theme"`) ||
		!strings.Contains(lines[2], `If you import "Work", to open it first`) ||
		!strings.HasPrefix(lines[len(lines)-1], `Settings: HOPS 2's "Search hotkey" was "k".`) {
		t.Errorf("preview: %q", lines)
	}
}
