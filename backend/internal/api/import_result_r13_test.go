package api

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Review 3.6c list r12 (R12-1 … R12-4, R12-8, R12-9) and the controller's addition: one walker says where dashboards
// hold pictures; a place with no name is never named by its inner id; a picture only a left-out tile used is "nothing
// you imported uses it"; the lead counts only the lines that name one picture; a picture whose address says no kind is
// told the upload of the kind it was used as; one wording for "no dashboards"; the preview names the pictures the file
// says it lacks.

// v3FileOf is a HOPS 3 export of the one dashboard seed stores ("First", a folder "Group" holding the tile "Example"),
// after change has altered its config; imported into a router with nothing stored, so nothing is renamed.
func v3FileOf(t *testing.T, change func(cfg map[string]interface{}, tile map[string]interface{})) []byte {
	t.Helper()
	router, db := setupTestRouter(t)
	seed(t, db)
	var env map[string]interface{}
	if err := json.Unmarshal(newClient(t, router).export(""), &env); err != nil {
		t.Fatal(err)
	}
	cfg := env["config"].(map[string]interface{})
	dash := cfg["dashboards"].([]interface{})[0].(map[string]interface{})
	folder := rootOf(dash)["children"].([]interface{})[0].(map[string]interface{})
	tile := folder["content"].(map[string]interface{})["children"].([]interface{})[0].(map[string]interface{})
	change(cfg, tile)
	return v3ExportOf(t, cfg)
}

// importInto imports file into a router with nothing stored; it fails the test unless the import answers 200.
func importInto(t *testing.T, file []byte, fields map[string]string) map[string]interface{} {
	t.Helper()
	_, router, _ := setupTestRouterInDir(t, t.TempDir())
	code, res := newClient(t, router).importFileWith(file, fields)
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	return res
}

// R12-1: the export's walk (collectLocalAssetRefs, also assetsOnlyFor's) and the import's picture lines (pictureUses)
// find the same pictures: every reference the one returns has at least one use, and every picture that has a use is a
// reference the other returns, for picturesDoc plus a note and a folder inside a folder.
func TestPictureReferencesAndTheirUsesAreOneWalk(t *testing.T) {
	doc := picturesDoc()
	tabs := doc[0]["tabs"].([]any)
	tabs = append(tabs, configdoc.Obj{"id": "more", "name": "More", "root": configdoc.Obj{"children": []any{
		configdoc.Obj{"id": "n1", "kind": "note", "name": "Read me", "iconUrl": "/icons/note.png",
			"background": configdoc.Obj{"type": "image", "value": "/backgrounds/note.jpg"}},
		configdoc.Obj{"id": "outer", "kind": "folder", "name": "Outer", "content": configdoc.Obj{"children": []any{
			configdoc.Obj{"id": "inner", "kind": "folder", "name": "Inner", "iconUrl": "/icons/inner.png",
				"background": configdoc.Obj{"type": "slideshow", "images": []any{"/backgrounds/s1.jpg", "/backgrounds/s2.jpg"}},
				"content": configdoc.Obj{"children": []any{
					configdoc.Obj{"id": "deep", "kind": "tile", "name": "Deep", "iconUrl": "/icons/deep.png"},
				}}},
		}}},
	}}})
	doc[0]["tabs"] = tabs
	list := make([]any, len(doc))
	for i, d := range doc {
		list[i] = d
	}
	refs := collectLocalAssetRefs(configdoc.Obj{"dashboards": list})
	sort.Strings(refs)
	// Every string of the document that is a picture address HOPS holds, found without either walker.
	var all []string
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case configdoc.Obj:
			for _, e := range x {
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		case string:
			if isLocalAssetRef(x) {
				all = append(all, x)
			}
		}
	}
	walk(list)
	var used []string
	seen := map[string]bool{}
	for _, p := range all {
		if !seen[p] && len(pictureUses(doc, p)) > 0 {
			used = append(used, p)
		}
		seen[p] = true
	}
	sort.Strings(used)
	for _, p := range []string{"/icons/note.png", "/backgrounds/note.jpg", "/icons/inner.png", "/backgrounds/s2.jpg", "/icons/deep.png"} {
		if len(pictureUses(doc, p)) == 0 {
			t.Errorf("no use found for %s", p)
		}
	}
	if strings.Join(refs, " ") != strings.Join(used, " ") {
		t.Errorf("the two walks differ:\n export %q\n import %q", refs, used)
	}
}

// Controller (R29 rule 2): a dashboard with no name is never named by its inner id: it is "Untitled", the upgrade
// list's word for a thing with no name, in a picture line and in a refusal alike.
func TestADashboardWithNoNameIsNeverNamedByItsID(t *testing.T) {
	d := configdoc.Obj{"id": "dash-inner-77", "path": "/x"}
	if got := dashboardLabel(d); got != "Untitled" {
		t.Errorf("dashboardLabel: %q", got)
	}
	if got := dashboardLabel(configdoc.Obj{"id": "dash-inner-77", "name": "  "}); got != "Untitled" {
		t.Errorf("dashboardLabel (blank name): %q", got)
	}
	d["tabs"] = []any{configdoc.Obj{"id": "t", "name": "Main", "root": configdoc.Obj{"children": []any{
		configdoc.Obj{"id": "a", "kind": "tile", "name": "Router", "iconUrl": "/icons/r.png"}}}}}
	line, used := assetFailLine("/icons/r.png", assetDamaged, pictureUses([]configdoc.Obj{d}, "/icons/r.png"))
	t.Logf("IMPORT line (a picture used on a dashboard with no name, under Check these): %s", line)
	want := `The icon "r.png" couldn't be added: its copy in the file is damaged. Dashboard "Untitled", tab "Main": the tile "Router" now shows HOPS's plain icon. ` +
		iconUpload + "the tile's pencil, and click Edit icon."
	if !used || line != want {
		t.Errorf("line:\n got %q\nwant %q", line, want)
	}
	// Through the import: a dashboard of the file saved only by its name, with no name either (its words: review r13,
	// R13-10, TestANamelessIndexEntryIsRefusedPlainly).
	router, _ := setupTestRouter(t)
	file, _ := json.Marshal(map[string]interface{}{"dashboards": []interface{}{map[string]interface{}{"id": "dash-inner-77", "partial": true}}})
	code, res := newClient(t, router).importFile(file)
	t.Logf("IMPORT refusal (a dashboard with no name, saved only in part): %v", res["error"])
	if msg, _ := res["error"].(string); code != 400 || strings.Contains(msg, "dash-inner-77") {
		t.Errorf("%d %q", code, msg)
	}
}

// R12-2: a picture whose only user is a tile the import left out (its address can't be opened) is one nothing you
// imported uses: under Nothing to do, in those words, and the tile has its own line. Phase 3.9 b12o: on the tables
// (the picture lines are made from what the import brings in, after the tiles it leaves out are gone).
func TestAPictureOnlyALeftOutTileUsedIsOneNothingYouImportedUses(t *testing.T) {
	file := tablesV3FileOf(t, func(cfg, tile map[string]interface{}) {
		folder := rootOf(cfg["dashboards"].([]interface{})[0].(map[string]interface{}))["children"].([]interface{})[0].(map[string]interface{})
		content := folder["content"].(map[string]interface{})
		odd := map[string]interface{}{}
		for k, v := range tile {
			odd[k] = v
		}
		odd["id"], odd["name"], odd["url"], odd["iconUrl"] = "odd1", "Odd", "javascript:alert(1)", "/icons/odd.png"
		if p, ok := odd["placement"].(map[string]interface{}); ok {
			moved := map[string]interface{}{}
			for k, v := range p {
				moved[k] = v
			}
			if y, ok := moved["y"].(float64); ok {
				moved["y"] = y + 10
			}
			odd["placement"] = moved
		}
		content["children"] = append(content["children"].([]interface{}), odd)
		cfg["assets"] = map[string]interface{}{"/icons/odd.png": map[string]interface{}{"contentType": "image/png", "data": "!!!not base64!!!"}}
	})
	res := tablesImportOf(t, file)
	check, nothing := stringsOf(res["notCarried"]), stringsOf(res["notCarriedNothingToDo"])
	for _, l := range check {
		t.Logf("IMPORT line (Check these): %s", l)
	}
	for _, l := range nothing {
		t.Logf("IMPORT line (Nothing to do): %s", l)
	}
	// The tables' one wording for a picture of the file nothing imported uses (review 3.6c list r11, R11-2).
	want := `The picture "odd.png" in the file wasn't brought in, because nothing you imported uses it. Nothing to do.`
	if !contains(nothing, want) || strings.Contains(strings.Join(check, "\n"), "odd.png") {
		t.Errorf("Check these %q\nNothing to do %q\nwant only %q under Nothing to do", check, nothing, want)
	}
	if !strings.Contains(strings.Join(check, "\n"), `"Odd": its address`) || strings.Contains(strings.Join(check, "\n"), `the tile "Odd" in`) {
		t.Errorf("the left-out tile has no line of its own, or is named as if it came in: %q", check)
	}
	msg := res["message"].(string)
	t.Logf("IMPORT result (a picture only a left-out tile used): %s", msg)
	if !strings.Contains(msg, "1 picture in the file wasn't brought in, because nothing you imported uses it; it is listed below, under Nothing to do.") ||
		strings.Contains(msg, "picture from the file couldn't be added") {
		t.Errorf("message: %q", msg)
	}
	// Two such pictures are counted together.
	file = tablesV3FileOf(t, func(cfg, tile map[string]interface{}) {
		content := rootOf(cfg["dashboards"].([]interface{})[0].(map[string]interface{}))["children"].([]interface{})[0].(map[string]interface{})["content"].(map[string]interface{})
		assets := map[string]interface{}{}
		for i, n := range []string{"odd", "odder"} {
			odd := map[string]interface{}{}
			for k, v := range tile {
				odd[k] = v
			}
			odd["id"], odd["name"], odd["url"], odd["iconUrl"] = n+"1", n, "javascript:alert(1)", "/icons/"+n+".png"
			if p, ok := odd["placement"].(map[string]interface{}); ok {
				moved := map[string]interface{}{}
				for k, v := range p {
					moved[k] = v
				}
				if y, ok := moved["y"].(float64); ok {
					moved["y"] = y + 10 + 10*float64(i)
				}
				odd["placement"] = moved
			}
			content["children"] = append(content["children"].([]interface{}), odd)
			assets["/icons/"+n+".png"] = map[string]interface{}{"contentType": "image/png", "data": "!!!not base64!!!"}
		}
		cfg["assets"] = assets
	})
	res = tablesImportOf(t, file)
	msg = res["message"].(string)
	t.Logf("IMPORT result (two pictures only left-out tiles used): %s", msg)
	if !strings.Contains(msg, "2 pictures in the file weren't brought in, because nothing you imported uses them; each is listed below, under Nothing to do.") {
		t.Errorf("message: %q", msg)
	}
}

// R12-3: the lead counts only the lines that each name one picture; a line about the file's pictures as a whole is said
// by itself. Phase 3.9 b12n: on the tables, through the import.
func TestImportLeadSaysTheWholeFilePictureLinesByThemselves(t *testing.T) {
	res := tablesImportOf(t, tablesV3FileOf(t, func(cfg, _ map[string]interface{}) { cfg["assets"] = "not a map" }))
	msg := res["message"].(string)
	t.Logf("IMPORT result (the file's pictures unreadable): %s", msg)
	// The last sentence is the file's HOPS 2 leftovers (tablesV3FileOf's dashboard came from HOPS 2): the upgrade's
	// Tidy-up line, counted with what needs nothing (decision b4).
	want := `From a HOPS 3 export: added 1 dashboard, "First". HOPS couldn't read the file's pictures, so none were added; what to do is listed below, under Check these. ` +
		`1 part of the file couldn't come across as it was, and needs nothing from you; it is listed below, under Nothing to do.`
	if msg != want {
		t.Errorf("message:\n got %q\nwant %q", msg, want)
	}
	res = tablesImportOf(t, tablesV3FileOf(t, func(cfg, tile map[string]interface{}) {
		cfg["missingAssets"] = "nope"
		tile["iconUrl"] = "/icons/odd.png"
		cfg["assets"] = map[string]interface{}{"/icons/odd.png": map[string]interface{}{"contentType": "image/png", "data": "!!!not base64!!!"}}
	}))
	msg = res["message"].(string)
	t.Logf("IMPORT result (the file's list damaged, and one picture a tile used damaged): %s", msg)
	for _, part := range []string{
		"The file's list of the pictures it couldn't include is damaged, so HOPS can't say which are missing; what to do is listed below, under Check these.",
		"1 picture from the file couldn't be added; it is listed below, under Check these.",
	} {
		if !strings.Contains(msg, part) {
			t.Errorf("message has no %q:\n%q", part, msg)
		}
	}
	if n := len(stringsOf(res["notCarried"])); n != 2 {
		t.Errorf("Check these: %d lines, want 2: %q", n, res["notCarried"])
	}
}

// R12-4: a picture whose address says no kind is told the upload of the kind it was used as; the bracket only when it
// was used as both.
func TestAPictureOfNoKindIsToldTheUploadOfItsUse(t *testing.T) {
	icon := store.PictureUse{Place: store.Place{Kind: store.KindLink, Name: "Jelly", Dashboard: "Home", Tab: "Media"}}
	bg := store.PictureUse{Place: store.Place{Kind: store.PlaceTab, Dashboard: "Home", Tab: "Media"}, Background: true}
	for _, c := range []struct {
		name string
		uses []store.PictureUse
		want string
	}{
		{"icon", []store.PictureUse{icon}, `The picture "x.png" couldn't be added: the file names it in a way HOPS can't use. Dashboard "Home", tab "Media": the tile "Jelly" now shows HOPS's plain icon. ` +
			"To use the picture, add it with Upload icons on Settings › Icons, then open the dashboard, click the pencil in the top bar, then the tile's pencil, and click Edit icon."},
		{"background", []store.PictureUse{bg}, `The picture "x.png" couldn't be added: the file names it in a way HOPS can't use. Dashboard "Home", tab "Media" now shows what's behind it. ` +
			"To use the picture, add it with Upload backgrounds on Settings › Backgrounds, then open the dashboard, click the pencil in the top bar, then the pencil next to the tab's name, and choose a background."},
		{"both", []store.PictureUse{icon, bg}, `The picture "x.png" couldn't be added: the file names it in a way HOPS can't use. Dashboard "Home", tab "Media": the tile "Jelly" now shows HOPS's plain icon. Dashboard "Home", tab "Media" now shows what's behind it. ` +
			"To use the picture, add it with Upload icons on Settings › Icons (or, for a background, Upload backgrounds on Settings › Backgrounds), then open the dashboard, click the pencil in the top bar, then the tile's pencil or the pencil next to the tab's name, and click Edit icon or choose a background."},
	} {
		name := c.name
		line, _ := assetFailLine("/weird/x.png", assetBadName, c.uses)
		t.Logf("IMPORT line (a picture of no kind, used as %s, under Check these): %s", name, line)
		if line != c.want {
			t.Errorf("%s:\n got %q\nwant %q", name, line, c.want)
		}
	}
}

// R12-8: a HOPS file whose dashboards aren't a list is refused in the one wording for a file with no dashboards. Phase
// 3.9 b12n: on the tables (the words b12k restored).
func TestADashboardsObjectIsRefusedLikeNoDashboards(t *testing.T) {
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	code, res := newClient(t, router).importFile([]byte(`{"dashboards": {"home": {"name": "Home"}}}`))
	const want = "Not imported: HOPS found no dashboards in this file. Choose a HOPS export, or a Homer, Dashy or Heimdall file, and import that."
	t.Logf("IMPORT refusal (a file whose dashboards aren't a list): %v", res["error"])
	if code != 400 || res["error"] != want {
		t.Errorf("%d:\n got %q\nwant %q", code, res["error"], want)
	}
}

// R12-9: the preview's "What it will leave out" names the pictures the file itself says it lacks, after the lines that
// need something and before those that need nothing. Phase 3.9 b12n: on the tables.
func TestImportPreviewNamesThePicturesTheFileLacks(t *testing.T) {
	dash := v2Dash("h", "Home", "/home")
	tab := dash["tabs"].([]interface{})[0].(map[string]interface{})
	group := tab["groups"].([]interface{})[0].(map[string]interface{})
	entries := group["entries"].([]interface{})
	entries[0].(map[string]interface{})["iconUrl"] = "/icons/router.png"
	group["entries"] = append(entries, map[string]interface{}{
		"id": "h-bad", "name": "Odd", "url": "javascript:alert(1)", "icon": "mdi:web", "size": "medium", "order": 3})
	var doc map[string]interface{}
	_ = json.Unmarshal(v2File(dash), &doc)
	doc["settings"] = map[string]interface{}{"searchHotkey": "k"}
	doc["theme"] = map[string]interface{}{"mode": "light"}
	doc["missingAssets"] = []interface{}{
		map[string]interface{}{"path": "/icons/router.png", "reason": "could not be read"},
		map[string]interface{}{"path": "/icons/nobody.png", "reason": "could not be read"}, // nothing uses it: not named
	}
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
	const want = `1 picture the dashboards use isn't in the file: "router.png". The import lists where it is used and what to do.`
	if len(lines) != 4 || !strings.Contains(lines[0], `"Theme"`) || !strings.Contains(lines[1], "with an address HOPS can't open") ||
		lines[2] != want || !strings.Contains(lines[3], `"Search hotkey"`) {
		t.Errorf("lines:\n got %q\nwant Theme, the tile, %q, Search hotkey", lines, want)
	}
	// Several, and a built-in one this HOPS lacks, each counted on its own line.
	doc["missingAssets"] = []interface{}{
		map[string]interface{}{"path": "/icons/router.png"}, map[string]interface{}{"path": "/icons/a.png"},
		map[string]interface{}{"path": "/backgrounds/c.jpg"},
	}
	doc["assets"] = map[string]interface{}{"/api/icons/dashboard/gone-r13.svg": map[string]interface{}{"data": "PHN2Zy8+"}}
	tab["background"] = map[string]interface{}{"type": "image", "value": "/backgrounds/c.jpg"}
	tab["iconUrl"] = "/icons/a.png"
	group["iconUrl"] = "/api/icons/dashboard/gone-r13.svg"
	doc["dashboards"] = []interface{}{dash}
	file, _ = json.Marshal(doc)
	code, prev = newClient(t, router).importFileWith(file, map[string]string{"preview": "true"})
	if code != 200 {
		t.Fatalf("preview: %d %v", code, prev)
	}
	lines = stringsOf(prev["notCarried"])
	for _, l := range lines {
		t.Logf("IMPORT preview line (What it will leave out): %s", l)
	}
	// "c.jpg" is the background of a tab set to use what's behind it: nothing imported shows it, so the import lists
	// it under Nothing to do, and the preview leaves it out (review 3.6c list r14, R14-4).
	several := `2 pictures the dashboards use aren't in the file: "a.png" and "router.png". The import lists where each is used and what to do.`
	builtIn := `1 built-in picture the dashboards use isn't in this version of HOPS: "gone-r13.svg". The import lists where it is used and how to choose another.`
	if len(lines) != 5 || lines[2] != several || lines[3] != builtIn {
		t.Errorf("lines:\n got %q\nwant [2] %q\n     [3] %q", lines, several, builtIn)
	}
}
