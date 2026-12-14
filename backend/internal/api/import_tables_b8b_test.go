package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Phase 3.9 b8b: the gaps b8 found in the import on the tables. The preview counts what the file brings in (tabs,
// folders, tiles, notes, links, the tiles' icons), as the old import's preview counted it; the result says how many
// Font Awesome icons came in; and the preview lists the settings HOPS doesn't know that the import won't keep, in
// the result's words for them, worded for before the import.

// The tables' preview sends the old preview's counts, field for field, for each sample file of another app; the
// result says the Font Awesome icons it brought in.
func TestImportTablesPreviewCountsAsTheOldPreview(t *testing.T) {
	for _, file := range []string{"homer-upstream.yml", "dashy-sample.yml", "heimdall/heimdall-2.8.4-export.json"} {
		t.Run(file, func(t *testing.T) {
			data, err := os.ReadFile("../converters/testdata/" + file)
			if err != nil {
				t.Fatal(err)
			}
			oldRouter, _ := setupTestRouter(t)
			code, old := newClient(t, oldRouter).importFileWith(data, map[string]string{"preview": "true"})
			if code != http.StatusOK || old["counts"] == nil {
				t.Fatalf("the old preview: %d %v", code, old)
			}
			r, h, _ := tablesInstall(t, "v2_basic.v31.json")
			// A file's pictures at other websites are "can't reach": no test contacts anything outside this computer.
			r.importFetch = func(context.Context, string, io.Writer) error {
				return &store.FetchFailed{Reason: "unreached", Detail: "no network in tests"}
			}
			c := newClient(t, h)
			resp, _ := previewTables(t, c, data)
			if !reflect.DeepEqual(resp["counts"], old["counts"]) {
				t.Fatalf("the preview's counts %v, the old preview's %v", resp["counts"], old["counts"])
			}
			code, out := chooseTables(t, c, data, "add")
			if code != http.StatusOK {
				t.Fatalf("import: %d %v", code, out)
			}
			fa := int(old["counts"].(map[string]any)["fontAwesome"].(float64))
			msg := fmt.Sprint(out["message"])
			if want := broughtInWords(fa); want != "" && !strings.Contains(msg, want) {
				t.Fatalf("the result doesn't say %q: %s", want, msg)
			}
			if fa == 0 && strings.Contains(msg, "Font Awesome") {
				t.Fatalf("the result names Font Awesome icons the file hasn't: %s", msg)
			}
		})
	}
}

// A HOPS 2 file's settings HOPS doesn't know: the preview lists, in its one list of what it will leave out, each line
// the result then lists under Nothing to do, worded for before the import; nothing is written by the preview.
func TestImportTablesPreviewListsSettingsItWontKeep(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	file, _ := json.Marshal(map[string]any{"dashboards": []any{map[string]any{
		"id": "odd", "name": "Odd fields", "path": "/odd-fields", "mood": "sunny",
		"tabs": []any{map[string]any{"id": "odd-t", "name": "Main", "groups": []any{map[string]any{
			"id": "odd-g", "name": "Apps", "entries": []any{map[string]any{
				"id": "odd-e", "name": "Example", "url": "https://example.com", "custom": 7}}}}}}}}})
	before, backups := tablesDump(t, db), backupsMade(t, r)
	resp, _ := previewTables(t, c, file)
	if tablesDump(t, db) != before || backupsMade(t, r) != backups {
		t.Fatal("the preview wrote something")
	}
	code, out := chooseTables(t, c, file, "add")
	if code != http.StatusOK {
		t.Fatalf("import: %d %v", code, out)
	}
	var after []string
	for _, l := range out["changesNothingToDo"].([]any) {
		if s := l.(string); strings.Contains(s, "HOPS doesn't know") {
			after = append(after, s)
		}
	}
	if len(after) != 2 {
		t.Fatalf("the result's lines for the settings HOPS doesn't know: %v", out["changesNothingToDo"])
	}
	preview := fmt.Sprint(resp["notCarried"])
	for _, l := range after {
		want := strings.NewReplacer(" had ", " has ", "which nothing showed", "which nothing shows",
			"so it wasn't kept", "so it won't be kept", "so they weren't kept", "so they won't be kept",
			"Nothing you see has changed", "Nothing you see will change").Replace(l)
		if want == l || !strings.Contains(preview, want) {
			t.Errorf("the preview doesn't say %q (the result's %q): %v", want, l, resp["notCarried"])
		}
	}
}
