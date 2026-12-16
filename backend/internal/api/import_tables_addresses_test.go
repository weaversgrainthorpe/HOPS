package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// Phase 3.9 b12j (R17): an import never stores an address a save would refuse. Every file kind's tile addresses, away
// addresses and picture addresses get the save's own checks; what fails is left out and listed, in the result and in
// the preview, never stored.

// exportListsOf is the part of an export of this HOPS (decoded) that holds its lists (dashboards, icons, ...).
func exportListsOf(t *testing.T, file map[string]any) map[string]any {
	t.Helper()
	if c, ok := file["content"].(map[string]any); ok {
		return c
	}
	t.Fatalf("the export has no content: %v", file)
	return nil
}

// linkTilesOf is every link tile of a dashboard in an export of this HOPS (decoded), in order, at any depth.
func linkTilesOf(d map[string]any) []map[string]any {
	var out []map[string]any
	var walk func(items []any)
	walk = func(items []any) {
		for _, x := range items {
			it, _ := x.(map[string]any)
			if it == nil {
				continue
			}
			if _, ok := it["link"].(map[string]any); ok {
				out = append(out, it)
			}
			if f, ok := it["folder"].(map[string]any); ok {
				items, _ := f["items"].([]any)
				walk(items)
			}
		}
	}
	tabs, _ := d["tabs"].([]any)
	for _, t := range tabs {
		items, _ := t.(map[string]any)["items"].([]any)
		walk(items)
	}
	return out
}

// tablesExportWith is the export of every dashboard of a tables HOPS, changed by change (its first dashboard).
func tablesExportWith(t *testing.T, c *apiClient, change func(d map[string]any)) []byte {
	t.Helper()
	var file map[string]any
	if err := json.Unmarshal(c.export("?scope=dashboards"), &file); err != nil {
		t.Fatal(err)
	}
	change(exportListsOf(t, file)["dashboards"].([]any)[0].(map[string]any))
	b, _ := json.Marshal(file)
	return b
}

// An imported export carries a tile's away address through; a bad one is left out of its tile, listed, and never
// stored (Task 151), the tile kept with its main address (was TestImport_AwayURL, on the old copy).
func TestImportTablesAwayAddress(t *testing.T) {
	withAway := func(t *testing.T, c *apiClient, away string) []byte {
		return tablesExportWith(t, c, func(d map[string]any) {
			tiles := linkTilesOf(d)
			if len(tiles) == 0 {
				t.Fatal("no link tile in the export")
			}
			tiles[0]["link"].(map[string]any)["awayUrl"] = away
		})
	}
	t.Run("valid", func(t *testing.T) {
		_, h, db := tablesInstall(t, "v2_basic.v31.json")
		c := newClient(t, h)
		resp := importWith(t, c, withAway(t, c, "https://nas.tailnet.example"))
		if !strings.Contains(tablesDump(t, db), `"awayUrl":"https://nas.tailnet.example"`) {
			t.Errorf("the away address wasn't kept: %v", resp)
		}
	})
	t.Run("bad", func(t *testing.T) {
		_, h, db := tablesInstall(t, "v2_basic.v31.json")
		c := newClient(t, h)
		file := withAway(t, c, "javascript:alert(1)")
		var main string
		var f map[string]any
		_ = json.Unmarshal(file, &f)
		main = linkTilesOf(exportListsOf(t, f)["dashboards"].([]any)[0].(map[string]any))[0]["link"].(map[string]any)["url"].(string)
		before := strings.Count(tablesDump(t, db), `"url":"`+main+`"`)
		code, prev := c.importFileWith(file, map[string]string{"preview": "true"})
		want := "Not brought in: the away address of 1 tile, because HOPS can't open it"
		if code != 200 || !strings.Contains(fmt.Sprint(prev["notCarried"]), want) {
			t.Errorf("preview: %d %v", code, prev["notCarried"])
		}
		resp := importWith(t, c, file)
		if !strings.Contains(fmt.Sprint(resp["notCarried"]), want) {
			t.Errorf("result: %v", resp["notCarried"])
		}
		dump := tablesDump(t, db)
		if strings.Contains(dump, "javascript:") {
			t.Error("the refused away address was stored")
		}
		if n := strings.Count(dump, `"url":"`+main+`"`); n != before+1 {
			t.Errorf("the tile wasn't brought in with its main address (%d copies, %d before)", n, before)
		}
	})
}

// A tile's address, away address and picture addresses a save refuses (javascript:, data:) are left out, listed in
// the preview and the result, and never stored, for each kind of file: an export of this HOPS, a 3.x export, and HOPS
// 2's dashboards (an export of this HOPS has no picture addresses: TestImportTablesUnlistedPicturePointer).
func TestImportTablesUnsafeAddresses(t *testing.T) {
	const js, data = "javascript:alert(1)", "data:text/html,<script>alert(1)</script>"
	files := map[string]func(t *testing.T, c *apiClient) []byte{
		"export of this HOPS": func(t *testing.T, c *apiClient) []byte {
			return tablesExportWith(t, c, func(d map[string]any) {
				tiles := linkTilesOf(d)
				if len(tiles) < 3 {
					t.Fatalf("the export has %d link tiles, want 3", len(tiles))
				}
				tiles[0]["link"].(map[string]any)["url"] = js
				tiles[1]["link"].(map[string]any)["awayUrl"] = data
			})
		},
		"3.x export": func(t *testing.T, c *apiClient) []byte {
			cfg := v31CfgOf(t, "v2_basic.v31.json") // 3.1's (Task 3.12 b9c)
			var tiles []map[string]any
			for _, k := range firstRoot(cfg)["children"].([]any) {
				if n := k.(map[string]any); n["kind"] == "tile" {
					tiles = append(tiles, n)
				}
			}
			for _, k := range firstRoot(cfg)["children"].([]any) {
				if n := k.(map[string]any); n["kind"] == "folder" {
					for _, x := range n["content"].(map[string]any)["children"].([]any) {
						tiles = append(tiles, x.(map[string]any))
					}
				}
			}
			if len(tiles) < 3 {
				t.Fatalf("the fixture has %d tiles, want 3", len(tiles))
			}
			tiles[0]["url"] = js
			tiles[1]["awayUrl"] = data
			tiles[2]["iconUrl"] = js
			dashOf(cfg)["background"] = map[string]any{"type": "image", "value": data}
			return v3ExportOf(t, cfg)
		},
		"HOPS 2": func(t *testing.T, c *apiClient) []byte {
			return []byte(`{"dashboards":[{"id":"d9","name":"Unsafe","slug":"unsafe","perTabBackgrounds":true,"tabs":[{"id":"t9","name":"Main",
				"background":{"type":"image","value":"` + data + `"},
				"groups":[{"id":"g9","name":"Group","entries":[
				{"id":"e91","name":"Script","url":"` + js + `"},
				{"id":"e92","name":"Away","url":"https://away.example","awayUrl":"` + strings.ReplaceAll(data, `"`, `\"`) + `"},
				{"id":"e93","name":"Picture","url":"https://picture.example","iconUrl":"` + js + `"},
				{"id":"e94","name":"Fine","url":"https://fine.example"}]}]}]}]}`)
		},
	}
	for kind, make := range files {
		t.Run(kind, func(t *testing.T) {
			_, h, db := tablesInstall(t, "v2_basic.v31.json")
			c := newClient(t, h)
			file := make(t, c)
			code, prev := c.importFileWith(file, map[string]string{"preview": "true"})
			if code != 200 {
				t.Fatalf("preview: %d %v", code, prev)
			}
			resp := importWith(t, c, file)
			dump := tablesDump(t, db)
			for _, bad := range []string{"javascript:", "data:text"} {
				if strings.Contains(dump, bad) {
					t.Errorf("%s was stored", bad)
				}
			}
			for _, want := range []string{
				"Not brought in: 1 tile with an address HOPS can't open",
				"Not brought in: the away address of 1 tile, because HOPS can't open it",
			} {
				if !strings.Contains(fmt.Sprint(prev["notCarried"]), want) {
					t.Errorf("the preview doesn't say %q: %v", want, prev["notCarried"])
				}
				if !strings.Contains(fmt.Sprint(resp["notCarried"]), want) {
					t.Errorf("the result doesn't say %q: %v", want, resp["notCarried"])
				}
			}
			// An older file's picture addresses go through the door, as an upload does: the icon and the background
			// that aren't pictures are removed, and each is listed (one inside an address as the upgrade says it; one the
			// file carries in the import's own words, b12l).
			changes, check := fmt.Sprint(resp["changes"]), fmt.Sprint(resp["notCarried"])
			if kind != "export of this HOPS" && strings.Count(changes, "so it was removed")+strings.Count(check, "couldn't be added: ") < 2 {
				t.Errorf("the icon and the background that aren't pictures aren't both listed: %s\n%s", changes, check)
			}
		})
	}
}

// An export of this HOPS points at its pictures by a built-in's key or by its own lists, never by an address: a picture
// pointer that isn't in the file's lists (javascript:, data:) is a file HOPS didn't write, so the import is refused as
// damaged, in the import's words, and nothing is stored (as a picture of yours missing from the lists is).
func TestImportTablesUnlistedPicturePointer(t *testing.T) {
	for name, change := range map[string]func(d map[string]any){
		"tile icon": func(d map[string]any) { linkTilesOf(d)[0]["icon"] = "javascript:alert(1)" },
		"dashboard background": func(d map[string]any) {
			d["background"] = map[string]any{"kind": "picture", "picture": "data:text/html,x"}
		},
		"slideshow picture": func(d map[string]any) {
			d["background"] = map[string]any{"kind": "slideshow", "images": []any{"javascript:alert(1)"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, h, db := tablesInstall(t, "v2_basic.v31.json")
			c := newClient(t, h)
			file := tablesExportWith(t, c, change)
			before := tablesDump(t, db)
			code, resp := c.importFile(file)
			if code != 400 || !strings.Contains(fmt.Sprint(resp["error"]), "the file is damaged, nothing was changed") {
				t.Errorf("got %d %v", code, resp)
			}
			if tablesDump(t, db) != before {
				t.Error("the refused import changed the dashboards")
			}
		})
	}
}
