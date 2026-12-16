package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Phase 3.9 b12o: import_unknown_fields on the tables. A file's settings HOPS doesn't know are not kept (decision b4,
// the upgrade's rule; b8b: the preview lists them as settings it won't keep): the preview and the result name each,
// by its place, under Nothing to do; a skipped dashboard's are not listed; a clean export and the fixture holding every
// field HOPS has name none.

// unknownLines is every line of answer (a preview's or a result's) about a setting HOPS doesn't know.
func unknownLines(answer map[string]any) []string {
	var out []string
	for _, k := range []string{"notCarried", "changes", "changesNothingToDo", "notCarriedNothingToDo"} {
		for _, l := range stringsOf(answer[k]) {
			if strings.Contains(l, "HOPS doesn't know") {
				out = append(out, l)
			}
		}
	}
	return out
}

func TestImport_UnknownFieldsAreNamedNotKept(t *testing.T) {
	file := tablesV3FileOf(t, func(cfg, tile map[string]interface{}) {
		dashes := cfg["dashboards"].([]interface{})
		first := dashes[0].(map[string]interface{})
		b, _ := json.Marshal(first)
		var second map[string]interface{}
		_ = json.Unmarshal(b, &second)
		renameIDs(second, "-second")
		second["name"], second["path"], second["other"] = "Second", "/second", 1
		first["mood"] = "sunny"
		tab := first["tabs"].([]interface{})[0].(map[string]interface{})
		tab["tabNote"] = 1
		tile["foo"] = map[string]interface{}{"bar": true}
		cfg["dashboards"] = append(dashes, second)
	})
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	prev, _ := previewTables(t, c, file)
	before := unknownLines(prev)
	for _, l := range before {
		t.Logf("IMPORT preview line (a setting HOPS doesn't know): %s", l)
	}
	code, out := chooseTables(t, c, file, "add", "skip")
	if code != http.StatusOK {
		t.Fatalf("import: %d %v", code, out)
	}
	after := unknownLines(out)
	for _, l := range after {
		t.Logf("IMPORT line (a setting HOPS doesn't know): %s", l)
	}
	nothing := strings.Join(stringsOf(out["changesNothingToDo"]), "\n")
	if len(after) != 3 || len(before) != 4 {
		t.Fatalf("lines for the settings HOPS doesn't know: preview %q, result %q; want First's 3 (the skipped Second's not; the preview names all 4)", before, after)
	}
	for _, l := range after {
		if !strings.Contains(nothing, l) || !strings.Contains(l, "so it wasn't kept") || !strings.Contains(l, "Nothing to do") {
			t.Errorf("not a Nothing to do line saying it wasn't kept: %q", l)
		}
		if strings.Contains(l, "Second") {
			t.Errorf("the skipped dashboard's setting is listed: %q", l)
		}
	}
	for _, want := range []string{`Dashboard "First": the dashboard had`, `Dashboard "First", tab "Tab": the tab had`, `the tile "Example" in the folder "Group" had`} {
		if !strings.Contains(strings.Join(after, "\n"), want) {
			t.Errorf("no line names %q: %q", want, after)
		}
	}
	if msg, _ := out["message"].(string); strings.Contains(msg, "Check these") {
		t.Errorf("message puts them under Check these: %q", msg)
	}
	// A Keep both copy is named as it is here.
	code, out = chooseTables(t, c, file, "keep", "skip")
	if code != http.StatusOK {
		t.Fatalf("import (Keep both): %d %v", code, out)
	}
	after = unknownLines(out)
	t.Logf("IMPORT lines (Keep both): %q", after)
	if len(after) != 3 || !strings.HasPrefix(after[0], `Dashboard "First (2)"`) {
		t.Errorf("Keep both's lines: %q, want 3 naming \"First (2)\"", after)
	}
}

// A clean export of this HOPS, and an export of this HOPS of the fixture holding every field HOPS has at every level
// (Task 3.12 b9c: it is in this HOPS's layout, which no older file has, and its wide note can't be put in 3.1's), name
// no setting HOPS doesn't know, in the preview or the result.
func TestImport_CleanFilesNameNoUnknownFields(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	full := fileBytes(t, ownFileOf(t, map[string]interface{}(loadTestdata(t, "../configdoc/testdata/v3_full_fields.json"))))
	for name, file := range map[string][]byte{"an export of this HOPS": exportOf(t, r, "d1"), "every field HOPS has": full} {
		prev, clashes := previewTables(t, c, file)
		if l := unknownLines(prev); len(l) != 0 {
			t.Errorf("%s: preview names %q", name, l)
		}
		cs := make([]string, len(clashes))
		for i, cl := range clashes {
			cs[i] = "add"
			if cl != nil {
				cs[i] = "keep"
			}
		}
		code, out := chooseTables(t, c, file, cs...)
		if code != http.StatusOK {
			t.Fatalf("%s: import: %d %v", name, code, out)
		}
		if l := unknownLines(out); len(l) != 0 {
			t.Errorf("%s: result names %q", name, l)
		}
	}
}
