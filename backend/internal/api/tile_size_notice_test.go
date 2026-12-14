package api

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// A v2 tile whose size HOPS does not recognise ("custom", a
// number, …) becomes Medium. It never blocks start-up or an import, and it is
// never silent: a one-time notice lists the tiles until dismissed.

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

// sizeNotice returns the tile-size notice in GET /api/config, or nil.
func sizeNotice(t *testing.T, c *apiClient) map[string]interface{} {
	t.Helper()
	list, _ := getView(t, c)["notices"].([]interface{})
	for _, n := range list {
		m := n.(map[string]interface{})
		if strings.HasPrefix(m["id"].(string), "tile-sizes-medium") {
			return m
		}
	}
	return nil
}

func assertSizeNoticeText(t *testing.T, text string) {
	t.Helper()
	for _, want := range []string{`"A"`, `"D"`, `"custom"`, "Medium", `"Home"`, "doesn't know"} {
		if !strings.Contains(text, want) {
			t.Errorf("notice %q does not mention %s", text, want)
		}
	}
	// Review 3.6c list r5, R5-7: never a stored value the admin never saw ("(was 3)").
	if strings.Contains(text, "(was 3)") || strings.Contains(text, "does not recognise") {
		t.Errorf("notice %q", text)
	}
}

func TestStartup_UnknownTileSizeIsMediumWithNotice(t *testing.T) {
	router, db := setupTestRouterSeeded(t, string(unknownSizeV2(t)))
	c := newClient(t, router)
	doc := storedDoc(t, db)
	for _, id := range []string{"e1", "e4"} {
		if _, tile, ok := configdoc.FindTile(doc, id); !ok || tile["size"] != "medium" {
			t.Errorf("%s = %v, want size medium", id, tile)
		}
	}
	n := sizeNotice(t, c)
	if n == nil {
		t.Fatal("no tile-size notice after the migration")
	}
	assertSizeNoticeText(t, n["text"].(string))
	// Review 3.6c list r6, R6-8: counted, and the import result's click path, never "in the editor".
	// Review 3.6c list r7, R7-9: the import result's own words and order.
	if want := `2 tiles had a size HOPS doesn't know and are now Medium: "A" on dashboard "Home" (was "custom"); "D" on ` +
		`dashboard "Home". To change one: open its dashboard, click the pencil in the top bar, then the tile's pencil, ` +
		`and choose a size.`; n["text"] != want {
		t.Errorf("notice:\n got %q\nwant %q", n["text"], want)
	}
	t.Logf("NOTICE tile sizes HOPS doesn't know, several tiles: %s", n["text"])

	// One-time: dismissed, it is gone.
	if code, resp := c.do("POST", "/api/notices/"+n["id"].(string)+"/dismiss", nil); code != 200 {
		t.Fatalf("dismiss: %d %v", code, resp)
	}
	if again := sizeNotice(t, c); again != nil {
		t.Fatalf("notice still shown after dismissal: %v", again)
	}
}

func TestImport_UnknownTileSizeIsMediumWithNotice(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	code, resp := c.importFile(unknownSizeV2(t))
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	msg, _ := resp["message"].(string)
	// Counted in the message; each tile is its own line under You may want to look at (review 3.6c list r9, R9-1).
	if !strings.Contains(msg, "Medium") || !strings.Contains(strings.Join(stringsOf(resp["tilesResized"]), " "), `"custom"`) {
		t.Errorf("import message %q / lines %v do not report the normalised sizes", msg, resp["tilesResized"])
	}
	ds := dashList(storedDoc(t, db))
	imp := ds[len(ds)-1]
	assertCurrentDashboard(t, imp)
	for _, name := range []string{"A", "D"} {
		found := false
		configdoc.Walk(configdoc.Obj{"dashboards": []any{imp}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
			if n["name"] == name {
				found = n["size"] == "medium"
			}
			return true
		})
		if !found {
			t.Errorf("imported tile %s is not Medium", name)
		}
	}
	n := sizeNotice(t, c)
	if n == nil {
		t.Fatal("no tile-size notice after the import")
	}
	assertSizeNoticeText(t, n["text"].(string))
}

// On the tables (phase 3.9 b12w, the import half of TestImport_UnknownTileSizeIsMediumWithNotice): a HOPS 2 tile whose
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
