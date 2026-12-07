package api

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// Review 3.6c list r10 (R10-1, R10-2, R10-4, R10-5, R10-6, R10-7, R10-8): the import's result names each dashboard
// once, with its new address in brackets when its own was taken; HOPS 2 settings that need nothing are under Nothing
// to do; the summary follows the box's order; a tile line reads like its neighbours; what came in with the dashboards
// is its own sentences, the pictures said once; a picture that couldn't be added is a plain line of its own; and the
// refusal for a file with no dashboards says what to do.

// importWith imports file with every dashboard added (or kept beside one of the same name), as the dialog does.
func importWith(t *testing.T, c *apiClient, file []byte) map[string]interface{} {
	t.Helper()
	code, prev := c.importFileWith(file, map[string]string{"preview": "true"})
	if code != 200 {
		t.Fatalf("preview: %d %v", code, prev)
	}
	n := len(prev["dashboards"].([]any))
	picks, targets := make([]string, n), make([]string, n)
	for i, r := range prev["dashboards"].([]any) {
		picks[i] = "add"
		if cl, _ := r.(map[string]any)["clash"].(map[string]any); cl != nil {
			picks[i], targets[i] = "keep", cl["id"].(string)
		}
	}
	choices, _ := json.Marshal(picks)
	tj, _ := json.Marshal(targets)
	code, res := c.importFileWith(file, map[string]string{"choices": string(choices), "targets": string(tj)})
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	return res
}

// R10-1: the address goes in brackets right after the dashboard's one quoted name, by its name as stored; nothing
// "moved", and there is no separate sentence naming it again.
func TestImportNewAddressIsInBracketsAfterTheOneName(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	v3 := c.export("?scope=dashboards")
	check := func(name, got, want string) {
		t.Helper()
		t.Logf("IMPORT result (%s): %s", name, got)
		if got != want {
			t.Errorf("%s:\n got %q\nwant %q", name, got, want)
		}
	}
	res := importWith(t, c, v3)
	check("HOPS 3, with the dialog's choices", res["message"].(string),
		`From a HOPS 3 export: kept both, the new one is "First (2)" (at /d1-1, because /d1 is already taken).`)
	if _, has := res["renamed"]; has {
		t.Errorf("the answer still sends renamed: %v", res["renamed"])
	}
	_, res = c.importFile(v3)
	check("HOPS 3, without choices", res["message"].(string),
		`From a HOPS 3 export: added 1 dashboard, "First (Imported)" (at /d1-2, because /d1 is already taken).`)

	solo := v2File(v2Dash("solo", "Solo", "/solo"))
	check("HOPS 2, with the dialog's choices", importWith(t, c, solo)["message"].(string), `From a HOPS 2 export: added "Solo".`)
	_, res = c.importFile(solo)
	check("HOPS 2, without choices", res["message"].(string),
		`From a HOPS 2 export: added 1 dashboard, "Solo (Imported)" (at /solo-1, because /solo is already taken).`)
	check("HOPS 2, with the dialog's choices, its address taken",
		importWith(t, c, v2File(v2Dash("solo2", "Solo two", "/solo")))["message"].(string),
		`From a HOPS 2 export: added "Solo two" (at /solo-2, because /solo is already taken).`)

	router2, _ := setupTestRouter(t)
	c2 := newClient(t, router2)
	c2.importFile(v2File(v2Dash("h1", "Home", "/home")))
	_, res = c2.importFile(v2File(v2Dash("h2", "Home", "/home"), v2Dash("w", "Work", "/work")))
	check("HOPS 2, two dashboards, one address taken", res["message"].(string),
		`From a HOPS 2 export: added 2 dashboards, "Home (Imported)" (at /home-1, because /home is already taken), "Work".`)
	_, res = c2.importFile(v2File(v2Dash("s", "Settings", "/settings")))
	check("HOPS 2, a HOPS page's address", res["message"].(string),
		`From a HOPS 2 export: added 1 dashboard, "Settings" (at /settings-2, because /settings is a HOPS page).`)
}

// R10-2: a HOPS 2 setting that needs nothing ("Search hotkey") is under Nothing to do: the box stays green.
func TestImportV2SettingsThatNeedNothingAreUnderNothingToDo(t *testing.T) {
	router, _ := setupTestRouter(t)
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
	want := `From a HOPS 2 export: added 2 dashboards, "Home", "Work". 1 of HOPS 2's settings in the file has no place in ` +
		`HOPS 3 and changes nothing you see; it is listed below, under Nothing to do.`
	if msg := res["message"].(string); msg != want {
		t.Errorf("message:\n got %q\nwant %q", msg, want)
	}

	// With the others: three under Check these, the hotkey under Nothing to do, each counted in its own place.
	router, _ = setupTestRouter(t)
	_, res = newClient(t, router).importFile(customGlobals())
	if n, m := len(stringsOf(res["notCarried"])), len(stringsOf(res["v2NothingToDo"])); n != 3 || m != 1 {
		t.Errorf("notCarried %d, v2NothingToDo %d; want 3 and 1", n, m)
	}
	want = `From a HOPS 2 export: added 2 dashboards, "Home", "Work". 3 of HOPS 2's settings in the file have no place in ` +
		`HOPS 3, so they weren't imported; each is listed below, under Check these, with what to do instead. 1 of HOPS 2's ` +
		`settings in the file has no place in HOPS 3 and changes nothing you see; it is listed below, under Nothing to do.`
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
	router, _ := setupTestRouter(t)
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

// R10-5: a tile whose size HOPS doesn't know reads like the folder line beside it and the upgrade list's line for the
// same fact; the summary counts the tiles and points at the heading, without its own "To change".
func TestImportTileSizeLineReadsLikeItsNeighbours(t *testing.T) {
	router, _ := setupTestRouter(t)
	code, res := newClient(t, router).importFile(unknownSizeV2(t))
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	const change = ", so it is now Medium. To change it: open the dashboard, click the pencil in the top bar, then the tile's pencil, and choose a size."
	want := []string{
		`Dashboard "Home", tab "Main": the tile "A" in the folder "Full" had a size HOPS doesn't know ("custom")` + change,
		`Dashboard "Home", tab "Main": the tile "D" in the folder "Half1" had a size HOPS doesn't know` + change,
	}
	if got := stringsOf(res["tilesResized"]); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("tilesResized:\n got %q\nwant %q", got, want)
	}
	msg := res["message"].(string)
	if !strings.Contains(msg, ". 2 tiles had a size HOPS doesn't know and are now Medium; each is listed below, under You may want to look at.") ||
		strings.Contains(msg, "To change one") {
		t.Errorf("message: %q", msg)
	}
	if got := tileSizesNoted(1); got != "1 tile had a size HOPS doesn't know and is now Medium; it is listed below, under You may want to look at" {
		t.Errorf("tileSizesNoted(1): %q", got)
	}
}

// R10-6: what came in with the dashboards is its own sentences after the lead; the pictures are said once.
func TestImportBroughtInIsItsOwnSentencesAndPicturesAreSaidOnce(t *testing.T) {
	homer, err := os.ReadFile("../converters/testdata/homer-upstream.yml")
	if err != nil {
		t.Fatal(err)
	}
	router, _ := setupTestRouter(t)
	_, res := newClient(t, router).importFile(homer)
	want := `From a Homer file: added 1 dashboard, "Demo dashboard". It brought in 7 Font Awesome icons (built into HOPS: ` +
		`they show with no internet). 3 parts of the file couldn't come across as they were; each is listed below, under Check these.`
	if msg := res["message"].(string); msg != want {
		t.Errorf("message:\n got %q\nwant %q", msg, want)
	}

	dir := t.TempDir()
	_, h, _ := setupTestRouterInDir(t, dir)
	png := base64.StdEncoding.EncodeToString(pngBytes(t))
	v2 := map[string]any{
		"dashboards": []any{map[string]any{
			"id": "imp", "name": "Imported", "path": "/imported",
			"tabs": []any{map[string]any{"id": "imptab", "name": "Main", "order": 0,
				"groups": []any{map[string]any{"id": "g1", "name": "G", "entries": []any{
					map[string]any{"id": "e1", "name": "Grafana", "url": "http://g.invalid", "iconUrl": "/icons/beefcafe.png"},
					map[string]any{"id": "e2", "name": "Loki", "url": "http://l.invalid", "iconUrl": "/icons/cafebeef.png"},
				}}}}},
		}},
		"assets": map[string]any{
			"/icons/beefcafe.png":  map[string]any{"contentType": "image/png", "data": png},
			"/icons/cafebeef.png":  map[string]any{"contentType": "image/png", "data": png},
			"/backgrounds/sky.png": map[string]any{"contentType": "image/png", "data": png},
		},
	}
	b, _ := json.Marshal(v2)
	code, res := newClient(t, h).importFile(b)
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	msg := res["message"].(string)
	t.Logf("IMPORT result (pictures from the file added): %s", msg)
	want = `From a HOPS 2 export: added 1 dashboard, "Imported". It added 3 pictures from the file: 2 icons, to Uploads in ` +
		`Settings › Icons, and 1 background, to Uploads in Settings › Backgrounds.`
	if msg != want {
		t.Errorf("message:\n got %q\nwant %q", msg, want)
	}
	if got := picturesAddedWords(2, 0); got != "It added 2 pictures from the file: 2 icons, to Uploads in Settings › Icons" {
		t.Errorf("two icons: %q", got)
	}
	if got := iconTilesWords(1); got != "1 tile now uses one of HOPS's built-in icons" {
		t.Errorf("one tile: %q", got)
	}
	if got := iconTilesWords(3); got != "3 tiles now use one of HOPS's built-in icons" {
		t.Errorf("three tiles: %q", got)
	}
}

// R10-7: each picture that couldn't be added is its own line, named by its file name, in plain words: why, what shows
// instead, and what to do. No address of HOPS's and no code's words.
func TestImportPictureThatCouldntBeAddedIsAPlainLine(t *testing.T) {
	dir := t.TempDir()
	r, _, _ := setupTestRouterInDir(t, dir)
	b64 := func(b []byte) map[string]interface{} {
		return map[string]interface{}{"data": base64.StdEncoding.EncodeToString(b)}
	}
	const iconEnd = ". Where it was used, HOPS shows its plain icon. To use it, add it with Upload icons on Settings › Icons, " +
		"then choose it for the tile: open its dashboard, click the pencil in the top bar, then the tile's pencil, and click Edit icon."
	const bgEnd = ". Where it was used, HOPS shows what's behind it. To use it, add it with Upload backgrounds on Settings › " +
		"Backgrounds, then choose it again where it was used: open its dashboard and click the pencil in the top bar."
	_, failed := r.restoreAssetsTracked(map[string]interface{}{
		"assets": map[string]interface{}{
			"/icons/notobj.png":        "a string",
			"/icons/nodata.png":        map[string]interface{}{},
			"/icons/broken.png":        map[string]interface{}{"data": "!!!not base64!!!"},
			"/weird/x.png":             b64(pngBytes(t)),
			"/backgrounds/../../e.png": b64(pngBytes(t)),
			"/icons/page.html":         b64([]byte("<html>")),
			"/icons/huge.png":          b64(append(pngBytes(t), make([]byte, 11<<20)...)),
		},
		"missingAssets": []interface{}{map[string]interface{}{"path": "/backgrounds/gone.jpg", "reason": "could not be read"}},
	}, nil)
	want := map[string]string{
		`The background "gone.jpg" couldn't be added: it isn't in the file` + bgEnd:                                        "",
		`The icon "notobj.png" couldn't be added: its copy in the file is damaged` + iconEnd:                               "",
		`The icon "nodata.png" couldn't be added: its copy in the file is damaged` + iconEnd:                               "",
		`The icon "broken.png" couldn't be added: its copy in the file is damaged` + iconEnd:                               "",
		`The background "e.png" couldn't be added: the file names it in a way HOPS can't use` + bgEnd:                      "",
		`The icon "page.html" couldn't be added: it isn't a kind of picture HOPS takes` + iconEnd:                          "",
		`The icon "huge.png" couldn't be added: it is bigger than the 10 MB HOPS takes for an icon in an import` + iconEnd: "",
		`The picture "x.png" couldn't be added: the file names it in a way HOPS can't use. Where it was used, HOPS shows ` +
			`its plain icon, or for a background what's behind it. To use it, add it on Settings › Icons or Settings › ` +
			`Backgrounds, then choose it again where it was used: open its dashboard and click the pencil in the top bar.`: "",
	}
	for _, l := range failed {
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

	_, failed = r.restoreAssetsTracked(map[string]interface{}{"assets": "not a map"}, nil)
	for _, l := range failed {
		t.Logf("IMPORT line (the file's pictures unreadable, under Check these): %s", l)
	}
	if len(failed) != 1 || failed[0] != "The pictures in the file couldn't be read, so none were added." {
		t.Errorf("unreadable assets: %q", failed)
	}
}

// R10-8: a file with an empty list of dashboards is refused in HOPS's refusal pattern; no "skipped" field is sent.
func TestImportFileWithNoDashboardsSaysWhatToDo(t *testing.T) {
	router, _ := setupTestRouter(t)
	c := newClient(t, router)
	code, res := c.importFile([]byte(`{"dashboards": []}`))
	if code != 400 || res["error"] != "HOPS found no dashboards in this file. Choose a HOPS export, or a Homer, Dashy or Heimdall file. Nothing was imported." {
		t.Errorf("%d %v", code, res)
	}
	_, res = c.importFile(v2File(v2Dash("solo", "Solo", "/solo")))
	if _, has := res["skipped"]; has {
		t.Errorf("the answer still sends skipped: %v", res["skipped"])
	}
}

// R10-7: a file whose list of the pictures it couldn't include is damaged says so once, in plain words, whether the
// list itself or one of its entries is damaged.
func TestImportDamagedMissingPicturesListIsOnePlainLine(t *testing.T) {
	r, _, _ := setupTestRouterInDir(t, t.TempDir())
	const want = "The file's list of the pictures it couldn't include is damaged, so HOPS can't say which they are. " +
		"Where they were used, HOPS shows its plain icon, or for a background what's behind it."
	for name, cfg := range map[string]map[string]interface{}{
		"not a list":               {"missingAssets": "nope"},
		"two entries with no path": {"missingAssets": []interface{}{map[string]interface{}{}, map[string]interface{}{"reason": "x"}}},
	} {
		got := r.missingFromExport(cfg)
		for _, l := range got {
			t.Logf("IMPORT line (the file's list of missing pictures damaged, %s, under Check these): %s", name, l)
		}
		if len(got) != 1 || got[0] != want {
			t.Errorf("%s: %q", name, got)
		}
	}
}
