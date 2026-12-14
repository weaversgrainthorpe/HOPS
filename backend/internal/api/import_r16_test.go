package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Review 3.6c list r15.

// R15-1 (R29 5–7; controller 2026-12-06: "An import whose only notes need nothing from the admin shows as a success
// with its notes, not the amber box"): a converter note that needs nothing travels as such from where it is worded, is
// listed under Nothing to do and counted there; an import whose notes all need nothing has nothing under Check these.
func TestImportWhoseConverterNotesAllNeedNothingIsASuccess(t *testing.T) {
	file := []byte(`pageInfo: {title: Lab}
sections:
  - name: Docs
    items:
      - {title: Docs, url: "https://docs.example", icon: "far fa-book"}
`)
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	line := `1 icon is shown in Font Awesome's solid style, because its regular style isn't in Font Awesome Free: "Docs". Nothing to do.`

	code, pre := c.importFileWith(file, map[string]string{"preview": "true"})
	if code != 200 {
		t.Fatalf("preview: %d %v", code, pre)
	}
	if got := stringsOf(pre["notCarried"]); len(got) != 1 || got[0] != line {
		t.Errorf("preview notCarried = %q, want [%q]", got, line)
	}

	code, res := c.importFile(file)
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	t.Logf("IMPORT result (a Dashy file whose only note needs nothing): %s", res["message"])
	if got := stringsOf(res["notCarried"]); len(got) != 0 {
		t.Errorf("notCarried (Check these) = %q, want none", got)
	}
	if got := stringsOf(res["notCarriedNothingToDo"]); len(got) != 1 || got[0] != line {
		t.Errorf("notCarriedNothingToDo = %q, want [%q]", got, line)
	}
	msg, _ := res["message"].(string)
	if !strings.Contains(msg, ". 1 part of the file couldn't come across as it was, and needs nothing from you; it is listed below, under Nothing to do.") ||
		strings.Contains(msg, "Check these") {
		t.Errorf("message: %q", msg)
	}
}

// R15-6 (R29 2, R7): the file's settings HOPS doesn't know are named in the reader's words: the place in the list's
// words (dashboard, tab, folder, tile, each name in quotes), never a › chain or a dotted key; the preview and the result
// alike. Since phase 3.9 (b4: an older file gives the same rows as an in-place upgrade; b8b: the preview lists the
// settings it won't keep) they aren't kept, and the lines are the upgrade's, approved in b8b; a setting's own key is
// left to the log (R29: no keys in a message).
func TestImportNamesUnknownSettingsInTheReadersWords(t *testing.T) {
	var v2 map[string]any
	if err := json.Unmarshal(unknownSizeV2(t), &v2); err != nil {
		t.Fatal(err)
	}
	d := v2["dashboards"].([]any)[0].(map[string]any)
	d["futureKey"] = map[string]any{"a": []any{1, 2}}
	d["slug"] = "home"
	full := d["tabs"].([]any)[0].(map[string]any)["groups"].([]any)[0].(map[string]any)
	full["extra"] = "keep"
	full["entries"].([]any)[2].(map[string]any)["custom"] = 7
	file, _ := json.Marshal(v2)
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)

	// The result names the dashboard as it is called here: "Home" is taken, so the file's comes in as "Home (2)" (phase
	// 3.9 b12o, importer.nameAsHere); the preview speaks of the file's.
	result := []string{
		`Dashboard "Home (2)", tab "Main": the tile "C" in the folder "Full" had a setting saved that HOPS doesn't know, which nothing showed, so it wasn't kept. Nothing you see has changed. Nothing to do.`,
		`Dashboard "Home (2)", tab "Main": the folder "Full" had a setting saved that HOPS doesn't know, which nothing showed, so it wasn't kept. Nothing you see has changed. Nothing to do.`,
		`Dashboard "Home (2)": the dashboard had 2 settings saved that HOPS doesn't know, which nothing showed, so they weren't kept. Nothing you see has changed. Nothing to do.`,
	}
	preview := []string{
		`Dashboard "Home", tab "Main": the tile "C" in the folder "Full" has a setting saved that HOPS doesn't know, which nothing shows, so it won't be kept. Nothing you see will change. Nothing to do.`,
		`Dashboard "Home", tab "Main": the folder "Full" has a setting saved that HOPS doesn't know, which nothing shows, so it won't be kept. Nothing you see will change. Nothing to do.`,
		`Dashboard "Home": the dashboard has 2 settings saved that HOPS doesn't know, which nothing shows, so they won't be kept. Nothing you see will change. Nothing to do.`,
	}
	code, pre := c.importFileWith(file, map[string]string{"preview": "true"})
	if code != 200 {
		t.Fatalf("preview: %d %v", code, pre)
	}
	got := stringsOf(pre["notCarried"])
	t.Logf("IMPORT lines (settings HOPS doesn't know, preview): %q", got)
	if strings.Join(got, "\n") != strings.Join(preview, "\n") {
		t.Errorf("preview:\n got %q\nwant %q", got, preview)
	}
	code, res := c.importFile(file)
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	var lines []string
	for _, l := range stringsOf(res["changesNothingToDo"]) {
		if strings.Contains(l, "HOPS doesn't know") {
			lines = append(lines, l)
		}
	}
	if strings.Join(lines, "\n") != strings.Join(result, "\n") {
		t.Errorf("result:\n got %q\nwant %q", lines, result)
	}
	for _, l := range append(got, lines...) {
		for _, bad := range []string{"›", "futureKey", "slug", "extra", "custom", "groups.", "entries"} {
			if strings.Contains(l, bad) {
				t.Errorf("%q names %q", l, bad)
			}
		}
	}
}

// R15-6: one nested key, in the words of the place and of what holds it (as Settings › Database names it for a stored
// dashboard; the import no longer keeps such a setting: TestImportNamesUnknownSettingsInTheReadersWords).
func TestUnknownNestedSettingIsNamedInTheReadersWords(t *testing.T) {
	d := configdoc.Obj{"id": "d", "name": "Home", "tabs": []any{configdoc.Obj{
		"id": "t", "name": "Main", "root": configdoc.Obj{"children": []any{configdoc.Obj{
			"kind": "tile", "id": "c", "name": "C", "statusCheck": configdoc.Obj{"enabled": true, "foo": 1},
		}}},
	}}}
	fs := configdoc.UnknownFields(d)
	want := `"foo" (tab "Main", tile "C", its status check)`
	if len(fs) != 1 || fs[0].Where != want {
		t.Fatalf("got %+v, want %s", fs, want)
	}
}

// R15-4 (R6, R4, tenet 12): a file over the import's size limit is refused in plain words, counted in the one number
// style.
func TestImportTooBigSaysSettingsAndValues(t *testing.T) {
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	values := "[" + strings.Repeat("1,", 250_000) + "1]"
	code, res := newClient(t, router).importFile([]byte(values))
	want := "Not imported: the file is more than HOPS can import: it holds more than 250,000 settings and values. Nothing was imported. " + r17TooBigNext
	t.Logf("IMPORT refusal (too big): %v", res["error"])
	if code != 400 || res["error"] != want {
		t.Errorf("got %d %v\nwant %q", code, res["error"], want)
	}
}
