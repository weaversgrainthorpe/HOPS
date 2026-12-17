package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Review 3.6c list r12 (R12-2, R12-3, R12-8, R12-9) and the controller's addition: a place with no name is never named
// by its inner id; a picture only a left-out tile used is "nothing you imported uses it"; the lead counts only the lines
// that name one picture; one wording for "no dashboards"; the preview names the pictures the file says it lacks.
// Elsewhere since phase 3.9 b12o: R12-1's one walk (r14's TestEveryWalkOfPicturesFindsTheSamePlaces) and R12-4's
// upload of a no-kind picture's use (store TestAPictureOfNoKindIsToldTheUploadOfItsUse).

// Controller (R29 rule 2): a dashboard with no name is never named by its inner id: it is "Untitled", the upgrade
// list's word for a thing with no name. Phase 3.9 b12o: dashboardLabel (kept: the edit-lease refusal, Also affected,
// HOPS 2's Default view) still says "Untitled"; an import on the tables refuses a dashboard with no name before any
// picture line is made, in words that never name it (TestANamelessIndexEntryIsRefusedPlainly, this file's old
// refusal input included), so there is no picture line naming one.
func TestADashboardWithNoNameIsNeverNamedByItsID(t *testing.T) {
	d := configdoc.Obj{"id": "dash-inner-77", "path": "/x"}
	if got := dashboardLabel(d); got != "Untitled" {
		t.Errorf("dashboardLabel: %q", got)
	}
	if got := dashboardLabel(configdoc.Obj{"id": "dash-inner-77", "name": "  "}); got != "Untitled" {
		t.Errorf("dashboardLabel (blank name): %q", got)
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
	want := `From a HOPS 3.0 or 3.1 export: added 1 dashboard, "First". HOPS couldn't read the file's pictures, so none were added; what to do is listed below, under Check these. ` +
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
	const want = `1 picture the dashboards use isn't in the file: "router.png". If you bring in a dashboard that uses it, the import lists where it is used and what to do.`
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
	several := `2 pictures the dashboards use aren't in the file: "a.png" and "router.png". If you bring in a dashboard that uses one, the import lists where each is used and what to do.`
	builtIn := `1 built-in picture the dashboards use isn't in this version of HOPS: "gone-r13.svg". If you bring in a dashboard that uses it, the import lists where it is used and how to choose another.`
	if len(lines) != 5 || lines[2] != several || lines[3] != builtIn {
		t.Errorf("lines:\n got %q\nwant [2] %q\n     [3] %q", lines, several, builtIn)
	}
}
