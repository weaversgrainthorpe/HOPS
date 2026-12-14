package api

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// The Import dialog's preview is a dry run (Task 144): the same reading and conversion as the import,
// nothing written (no config change, no backup), and its counts are the import's.
func TestImportPreviewIsADryRunWithTheImportsCounts(t *testing.T) {
	for _, tc := range []struct {
		file, kind string
		links      int
	}{
		{"homer-upstream.yml", "A Homer file", 2},
		{"dashy-sample.yml", "A Dashy file", 2},
		{"heimdall/heimdall-2.8.4-export.json", "A Heimdall export", 0},
		{"heimdall/heimdall-2.4.15-app.sqlite", "A Heimdall database (app.sqlite)", 0},
	} {
		t.Run(tc.file, func(t *testing.T) {
			data, err := os.ReadFile("../converters/testdata/" + tc.file)
			if err != nil {
				t.Fatal(err)
			}
			router, db := setupTestRouter(t)
			c := newClient(t, router)
			before, backups := storedRaw(db), backupCount(t, c)
			code, prev := c.importFileWith(data, map[string]string{"preview": "true"})
			if code != 200 {
				t.Fatalf("preview: %d %v", code, prev)
			}
			if storedRaw(db) != before || backupCount(t, c) != backups {
				t.Fatal("the preview wrote something")
			}
			if prev["kind"] != tc.kind {
				t.Errorf("kind %v, want %q", prev["kind"], tc.kind)
			}
			pc := prev["counts"].(map[string]any)
			if pc["links"] != float64(tc.links) || pc["tiles"].(float64) == 0 {
				t.Errorf("preview counts %v", pc)
			}
			if notes, _ := prev["notCarried"].([]any); len(notes) == 0 {
				t.Error("the preview lists nothing left out")
			}
			// The real import, with the same file.
			code, res := c.importFileWith(data, map[string]string{"choices": `["add"]`, "targets": `[""]`})
			if code != 200 {
				t.Fatalf("import: %d %v", code, res)
			}
			if !reflect.DeepEqual(pc, res["counts"]) {
				t.Errorf("preview counts %v != import counts %v", pc, res["counts"])
			}
			// The import also lists the pictures at other sites it couldn't copy in and removed (Task 195:
			// here every outside name "doesn't exist"); the preview fetches nothing, so it can't.
			// The preview's one list ends with the notes that need nothing, which the result keeps under Nothing to do
			// (review 3.6c list r15, R15-1).
			both := append(append([]any{}, withoutCopyLines(res["notCarried"]).([]any)...), res["notCarriedNothingToDo"].([]any)...)
			if !reflect.DeepEqual(prev["notCarried"], both) {
				t.Errorf("preview notes != import notes")
			}
			// And what was stored has those counts (icons counted before matching by name, which is
			// off here).
			ds := dashList(storedDoc(t, db))
			var stored configdoc.Obj = ds[len(ds)-1]
			var want importCounts
			pj, _ := json.Marshal(pc)
			if err := json.Unmarshal(pj, &want); err != nil {
				t.Fatal(err)
			}
			// A tile whose outside icon was removed (Task 195) now has HOPS's plain icon: counted
			// there instead, never lost.
			removed := len(withoutCopyLines(res["notCarried"]).([]any)) != len(res["notCarried"].([]any))
			got := countImport([]configdoc.Obj{stored})
			if removed {
				moved := want.OtherIcons - got.OtherIcons
				want.OtherIcons -= moved
				want.Generic += moved
			}
			if got != want {
				t.Errorf("stored counts %+v != preview counts %+v (removed icons counted as generic)", got, want)
			}
		})
	}
}

// withoutCopyLines leaves out an import result's lines about pictures it couldn't copy into HOPS.
func withoutCopyLines(v any) any {
	l, ok := v.([]any)
	if !ok {
		return v
	}
	out := []any{}
	for _, x := range l {
		s, _ := x.(string)
		if (strings.HasPrefix(s, "The icon of ") || strings.HasPrefix(s, "The background of ") || strings.HasPrefix(s, "And ")) && strings.Contains(s, "removed") {
			continue
		}
		out = append(out, x)
	}
	return out
}
