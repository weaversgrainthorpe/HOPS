package api

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

// Review 3.6c list r9, R9-1, R9-3, R9-4, R9-5: the import's result says each fact once, under the heading the dialog
// lists it under, leads with the one name for the kind of file (the preview's), quotes every dashboard name, and ends
// with one full stop.

// The kind of file: the preview and the result's lead use the same name (importKinds), for this HOPS's own export, a
// HOPS 3.0 or 3.1 one and a HOPS 2 one, each told from the others (wording round W3); the preview sends no second name
// for it.
func TestImportKindIsOneNameForThePreviewAndTheResult(t *testing.T) {
	r, router, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	own := exportOf(t, r, "d1")                           // this HOPS's own export of the dashboard "Home"
	v3 := v3ExportOf(t, v31CfgOf(t, "v2_basic.v31.json")) // a 3.1 export of the dashboard "Home" stored here
	v2 := v2File(v2Dash("solo", "Solo", "/solo"))
	for _, tc := range []struct {
		name, kind, lead string
		file             []byte
	}{
		{"HOPS 3.2.0", "A HOPS 3.2.0 export", "From a HOPS 3.2.0 export: ", own},
		{"HOPS 3", "A HOPS 3.0.0, 3.0.1 or 3.1.0 export", "From a HOPS 3.0.0, 3.0.1 or 3.1.0 export: ", v3},
		{"HOPS 2", "A HOPS 2 export", "From a HOPS 2 export: ", v2},
	} {
		code, prev := c.importFileWith(tc.file, map[string]string{"preview": "true"})
		if code != 200 {
			t.Fatalf("%s preview: %d %v", tc.name, code, prev)
		}
		if prev["kind"] != tc.kind {
			t.Errorf("%s: preview kind %v, want %q", tc.name, prev["kind"], tc.kind)
		}
		if _, has := prev["format"]; has {
			t.Errorf("%s: the preview sends a second name for the kind of file: %v", tc.name, prev["format"])
		}
		if from := importFrom(importKindOf(map[string]string{"HOPS 3.2.0": "hops", "HOPS 3": "hops-v3", "HOPS 2": "hops"}[tc.name], tc.file)); from != tc.lead {
			t.Errorf("%s: importFrom = %q", tc.name, from)
		}
		// With choices (the dialog's way) and without (its preview couldn't be made).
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
		code, res := c.importFileWith(tc.file, map[string]string{"choices": string(choices), "targets": string(tj)})
		if code != 200 {
			t.Fatalf("%s import: %d %v", tc.name, code, res)
		}
		msg := res["message"].(string)
		t.Logf("IMPORT result (%s, with the dialog's choices): %s", tc.name, msg)
		did := map[string]string{"HOPS 3.2.0": "kept both, the new one is \"", "HOPS 3": "kept both, the new one is \"", "HOPS 2": "added 1 dashboard, \"Solo\""}[tc.name]
		if !strings.HasPrefix(msg, tc.lead+did) || strings.Contains(msg, "format") {
			t.Errorf("%s: %q", tc.name, msg)
		}
		code, res = c.importFile(tc.file)
		if code != 200 {
			t.Fatalf("%s import, no choices: %d %v", tc.name, code, res)
		}
		msg = res["message"].(string)
		t.Logf("IMPORT result (%s, without choices): %s", tc.name, msg)
		if !strings.HasPrefix(msg, tc.lead+"added 1 dashboard, \"") {
			t.Errorf("%s, no choices: %q", tc.name, msg)
		}
	}
}

// Without choices, every name is in double quotes, and the message ends with one full stop. (On the tables a HOPS 2
// file's leftover settings are a line under Nothing to do, said after the names: decision b4, the upgrade's lines.)
func TestImportResultWithoutChoicesQuotesTheNamesAndEndsOnce(t *testing.T) {
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	code, res := c.importFile(v2File(v2Dash("a", "Alpha", "/alpha"), v2Dash("b", "Work", "/work")))
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	msg := res["message"].(string)
	if !strings.HasPrefix(msg, `From a HOPS 2 export: added 2 dashboards, "Alpha", "Work". `) || !strings.HasSuffix(msg, ".") ||
		strings.HasSuffix(msg, "..") || strings.Contains(msg, ". .") {
		t.Errorf("message: %q", msg)
	}
}

// Every import result the list holds ends with exactly one full stop.
func TestEveryImportResultEndsWithOneFullStop(t *testing.T) {
	homer, err := os.ReadFile("../converters/testdata/homer-upstream.yml")
	if err != nil {
		t.Fatal(err)
	}
	for name, file := range map[string][]byte{
		"one HOPS 2 setting": v2WithGlobals(nil, map[string]interface{}{"searchHotkey": "k"}), "several HOPS 2 settings": customGlobals(),
		"a Homer file": homer, "tiles with a size HOPS doesn't know": unknownSizeV2(t),
	} {
		_, router, _ := tablesInstall(t, "v2_basic.v31.json")
		code, res := newClient(t, router).importFile(file)
		if code != 200 {
			t.Fatalf("%s: %d %v", name, code, res)
		}
		msg := res["message"].(string)
		if !strings.HasSuffix(msg, ".") || strings.HasSuffix(msg, "..") || strings.Contains(msg, ". .") {
			t.Errorf("%s: %q", name, msg)
		}
		var lines []string
		for _, k := range []string{"notCarried", "notCarriedNothingToDo", "changes", "changesNothingToDo"} {
			lines = append(lines, stringsOf(res[k])...)
		}
		for _, l := range lines {
			if !strings.HasSuffix(l, ".") {
				t.Errorf("%s: a line under the result has no full stop: %q", name, l)
			}
		}
	}
}

// Tiles whose size HOPS doesn't know are changed, nothing lost: each is a line under You may want to look at, and the
// summary counts them and names that heading; each tile's line says what to do (review 3.6c list r10, R10-5:
// TestImportTileSizeLineReadsLikeItsNeighbours has the lines). On the tables (b7) the summary counts everything under
// that heading as "things changed as they came in"; the tiles' lines are among them.
func TestImportTileSizesAreListedUnderYouMayWantToLookAt(t *testing.T) {
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	code, res := newClient(t, router).importFile(unknownSizeV2(t))
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	msg := res["message"].(string)
	changes := stringsOf(res["changes"])
	want := fmt.Sprintf(". %d things changed as they came in; each is listed below, under You may want to look at.", len(changes))
	if !strings.Contains(msg, want) || strings.Contains(msg, `"A" on dashboard`) {
		t.Errorf("message:\n got %q\nwant it to hold %q", msg, want)
	}
	var sizes []string
	for _, l := range changes {
		if strings.Contains(l, "had a size HOPS doesn't know") {
			sizes = append(sizes, l)
			if !strings.Contains(l, "so it is now Medium. To change it: ") {
				t.Errorf("a tile's line doesn't say what to do: %q", l)
			}
		}
	}
	if len(sizes) != 2 {
		t.Errorf("tile size lines: %q", sizes)
	}
}

// One wording for a setting HOPS doesn't know, done and preview, one and several (the edit-mode notice's and the
// upgrade list's), and the summary's sentences for the Nothing to do and You may want to look at groups.
func TestImportGroupWordsForSettingsHOPSDoesntKnow(t *testing.T) {
	if got := listedBelow(1, groupNothingToDo); got != "it is listed below, under Nothing to do" {
		t.Errorf("listedBelow(1): %q", got)
	}
	if got := listedBelow(3, groupLookAt); got != "each is listed below, under You may want to look at" {
		t.Errorf("listedBelow(3): %q", got)
	}
}
