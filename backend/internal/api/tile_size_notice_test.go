package api

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

// A v2 tile whose size HOPS does not recognise ("custom", a
// number, …) becomes Medium. It never blocks start-up or an import, and it is
// never silent: after an import the import's result lists each tile (controller 2026-12-14); the upgrade's list
// says it too (the store's tests).

// unknownSizeV2 is the v2_basic fixture with e1 "custom" and e4 numeric.
func unknownSizeV2(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("../configdoc/testdata/v2_basic.json")
	if err != nil {
		t.Fatal(err)
	}
	var v2 map[string]any
	if err := json.Unmarshal(b, &v2); err != nil {
		t.Fatal(err)
	}
	d := v2["dashboards"].([]any)[0].(map[string]any)
	d["path"] = "/home"
	tabs := d["tabs"].([]any)
	groups := tabs[0].(map[string]any)["groups"].([]any)
	groups[0].(map[string]any)["entries"].([]any)[0].(map[string]any)["size"] = "custom"
	groups[1].(map[string]any)["entries"].([]any)[0].(map[string]any)["size"] = 3
	out, _ := json.Marshal(v2)
	return out
}

// On the tables (phase 3.9 b12w; the old TestImport_UnknownTileSizeIsMediumWithNotice's notice half retired in b12x,
// controller 2026-12-14: no one-time notice after an import, its result lists each tile): a HOPS 2 tile whose
// size HOPS doesn't know comes in Medium, and the result lists it under You may want to look at with what it was and
// what to do (the lines' words: TestImportTileSizesAreListedUnderYouMayWantToLookAt).
func TestImportTables_UnknownTileSizeIsMedium(t *testing.T) {
	r, router, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	code, resp := c.importFile(unknownSizeV2(t))
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	lines := strings.Join(stringsOf(resp["changes"]), "\n")
	for _, want := range []string{`the tile "A" in the folder "Full" had a size HOPS doesn't know ("custom"), so it is now Medium`,
		`the tile "D" in the folder "Half1" had a size HOPS doesn't know (3), so it is now Medium`} {
		if !strings.Contains(lines, want) {
			t.Errorf("result lines %q do not hold %q", lines, want)
		}
	}
	ds := fileDashboards(exportAllOf(t, r))
	sizes := map[string]any{}
	var walk func(items []any)
	walk = func(items []any) {
		for _, x := range items {
			it, _ := x.(map[string]any)
			sizes[fmt.Sprint(it["name"])] = it["size"]
			if f, ok := it["folder"].(map[string]any); ok {
				sub, _ := f["items"].([]any)
				walk(sub)
			}
		}
	}
	for _, tb := range ds[len(ds)-1].(map[string]any)["tabs"].([]any) {
		items, _ := tb.(map[string]any)["items"].([]any)
		walk(items)
	}
	for _, name := range []string{"A", "D"} {
		if sizes[name] != "medium" {
			t.Errorf("imported tile %s has size %v, want medium", name, sizes[name])
		}
	}
}
