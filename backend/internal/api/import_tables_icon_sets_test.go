package api

import (
	"fmt"
	"strings"
	"testing"
)

// An imported 3.x file's tile icon from an icon set HOPS doesn't include is left out and listed (the tile shows the plain
// icon), never stored; an
// Iconoir icon is built in, so it comes in (Task 166, Task R3.6c-IC; was the import half of TestIconNameFromAnotherSet).
func TestImportTablesIconNameFromAnotherSet(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	file := tablesV3FileOf(t, func(_, tile map[string]any) {
		tile["icon"] = "logos:docker"
		delete(tile, "iconUrl")
	})
	code, resp := c.importFile(file)
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	// The upgrade's line for it (decision b4: an older file gives the upgrade's rows; its lines approved in b7), under
	// You may want to look at, with what to do.
	const want = `Dashboard "First", tab "Tab": the tile "Example" in the folder "Group" used an icon that your older HOPS fetched from the internet, which HOPS never does now, so it shows its plain icon. To choose another: open the dashboard, click the pencil in the top bar, then the tile's pencil, and pick an icon.`
	if got := stringsOf(resp["changes"]); len(got) != 1 || got[0] != want {
		t.Errorf("the result doesn't list the icon:\n got %q\nwant [%q]", got, want)
	}
	if strings.Contains(tablesDump(t, db), "logos:docker") {
		t.Error("an icon from another set was stored")
	}
	file = tablesV3FileOf(t, func(_, tile map[string]any) {
		tile["icon"] = "iconoir:internet"
		delete(tile, "iconUrl")
	})
	if code, resp := c.importFile(file); code != 200 || strings.Contains(fmt.Sprint(resp["notCarried"]), "iconoir:internet") {
		t.Fatalf("import with an Iconoir icon: %d %v", code, resp)
	}
	if !strings.Contains(tablesDump(t, db), "iconoir:internet") {
		t.Error("the Iconoir icon wasn't stored")
	}
}
