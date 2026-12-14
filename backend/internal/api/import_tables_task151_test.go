package api

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

// Task 151 on the tables (phase 3.9 b12r; were task151_test.go's tests on the old copy): one tile whose address HOPS
// can't open never refuses the whole file. It is left out and listed, in the preview and in the result, by name and
// address; its neighbours come in.
//
// Retired with the old copy's import (phase 3.9 b12r): TestImportAwayAddressReasons' blank and not-text away
// addresses (no released HOPS writes either: its own check refused both, owner 2026-12-08 "no impossible cases"; on
// the tables a blank away address is no away address, so nothing is left out); TestIconMatchSkipsNotes (the one
// matcher's rule that a note keeps its icon is checked on the tables by store's TestImportMatchIcons, "note Plex"
// keeps mdi:application, icon_match_test.go; phase 3.9 b12q).

// A Dashy file with one clipboard item whose url is plain text is imported, that item left out and listed in the
// preview and the result (was TestImportDashyClipboardItemLeftOut).
func TestImportTablesDashyClipboardItemLeftOut(t *testing.T) {
	data, err := os.ReadFile("../converters/testdata/dashy-bad-address.yml")
	if err != nil {
		t.Fatal(err)
	}
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	const line = `Not brought in: 6 tiles with an address HOPS can't open: "Copy SSH command": its address "ssh admin@198.51.100.5"`
	code, resp := c.importFileWith(data, map[string]string{"preview": "true"})
	if code != 200 || !strings.Contains(fmt.Sprint(resp["notCarried"]), line) {
		t.Fatalf("preview: %d %v", code, resp)
	}
	code, resp = c.importFile(data)
	if code != 200 || !strings.Contains(fmt.Sprint(resp["notCarried"]), line) {
		t.Fatalf("import: %d %v", code, resp)
	}
	if dump := tablesDump(t, db); strings.Contains(dump, "ssh admin@") || !strings.Contains(dump, "https://en.wikipedia.org") {
		t.Error("the left-out item was stored, or the rest wasn't")
	}
}

// A HOPS 2 file: the one tile HOPS can't open is left out; its neighbours come in, a tile with no address too (was
// TestImportHOPS2BadTileAmongGood).
func TestImportTablesHOPS2BadTileAmongGood(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	d := legacyDashWithID("d9", "Legacy")
	d["path"] = "/legacy"
	g := d["tabs"].([]interface{})[0].(map[string]interface{})["groups"].([]interface{})[0].(map[string]interface{})
	g["entries"] = append(g["entries"].([]interface{}),
		map[string]interface{}{"id": "d9-e2", "name": "Remote desktop", "url": "rdp://pc.example.lan", "order": 1},
		map[string]interface{}{"id": "d9-e3", "name": "After", "url": "https://after.example.com", "order": 2},
		map[string]interface{}{"id": "d9-e4", "name": "No address", "order": 3},
	)
	b, _ := json.Marshal(map[string]interface{}{"dashboards": []interface{}{d}})
	code, resp := c.importFile(b)
	if code != 200 {
		t.Fatalf("got %d %v", code, resp)
	}
	if notes := fmt.Sprint(resp["notCarried"]); !strings.Contains(notes, `Not brought in: 1 tile with an address HOPS can't open: "Remote desktop": its address "rdp://pc.example.lan"`) {
		t.Errorf("notes %s", notes)
	}
	dump := tablesDump(t, db)
	if strings.Contains(dump, "rdp://") || !strings.Contains(dump, "https://after.example.com") || !strings.Contains(dump, "No address") {
		t.Error("wrong tiles stored")
	}
}

// A bad tile in a folder inside a folder of a 3.x export is left out; its neighbours there, and the rest of the
// dashboard, stay where they were (was TestImportV3BadTileInNestedFolder).
func TestImportTablesV3BadTileInNestedFolder(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	file := tablesV3FileOf(t, func(cfg map[string]interface{}, tile map[string]interface{}) {
		folder := rootOf(dashOf(cfg))["children"].([]interface{})[0].(map[string]interface{})
		content := folder["content"].(map[string]interface{})
		content["children"] = append(content["children"].([]interface{}), map[string]interface{}{
			"kind": "folder", "id": "f-in", "name": "Inner", "display": "collapsed", "size": "medium", "contentSize": "medium",
			"content": map[string]interface{}{"children": []interface{}{
				map[string]interface{}{"kind": "tile", "id": "in-a", "name": "Inner A", "url": "https://inner-a.example.lan", "size": "medium"},
				map[string]interface{}{"kind": "tile", "id": "in-bad", "name": "Inner bad", "url": "ssh admin@198.51.100.7", "size": "medium"},
				map[string]interface{}{"kind": "tile", "id": "in-b", "name": "Inner B", "url": "https://inner-b.example.lan", "size": "medium"},
			}},
		})
	})
	resp := importWith(t, c, file)
	if !strings.Contains(fmt.Sprint(resp["notCarried"]), `Not brought in: 1 tile with an address HOPS can't open: "Inner bad": its address "ssh admin@198.51.100.7"`) {
		t.Fatalf("got %v", resp)
	}
	var got []string
	for _, d := range exportedDashboards(t, c) {
		if names := linkTileDepths(d); strings.Contains(strings.Join(names, ","), "Inner A") {
			got = names
		}
	}
	if s := strings.Join(got, ","); s != "1:Example,2:Inner A,2:Inner B" {
		t.Errorf("tiles %s", s)
	}
}

// An away address HOPS can't use is taken off its tile with its own words in a HOPS 2 file; the tile comes in with its
// main address (was TestImportAwayAddressReasons "v2 bad").
func TestImportTablesHOPS2AwayAddressReason(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	d := legacyDashWithID("d9", "Legacy")
	d["path"] = "/legacy"
	e := d["tabs"].([]interface{})[0].(map[string]interface{})["groups"].([]interface{})[0].(map[string]interface{})["entries"].([]interface{})[0].(map[string]interface{})
	e["awayUrl"] = "javascript:alert(1)"
	b, _ := json.Marshal(map[string]interface{}{"dashboards": []interface{}{d}})
	code, resp := c.importFile(b)
	if code != 200 || !strings.Contains(fmt.Sprint(resp["notCarried"]), `Not brought in: the away address of 1 tile, because HOPS can't open it (each tile is brought in with its main address): "Example": its away address "javascript:alert(1)"`) {
		t.Fatalf("got %d %v", code, resp)
	}
	if strings.Contains(tablesDump(t, db), "javascript:") {
		t.Error("the refused away address was stored")
	}
}
