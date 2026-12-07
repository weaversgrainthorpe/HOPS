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
	router, _ := setupTestRouter(t)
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

// R15-6 (R29 2, R7): the file's settings HOPS doesn't know are named as the converters name them: the name in quotes,
// the place in brackets in the list's words, never a › chain or a dotted key; the preview row and the result alike.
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
	router, _ := setupTestRouter(t)
	c := newClient(t, router)

	places := `"futureKey" (the dashboard); "slug" (the dashboard); "extra" (tab "Main", folder "Full"); "custom" (tab "Main", folder "Full", tile "C")`
	rows := previewRows(t, c, file)
	wantRow := `4 settings HOPS doesn't know will be kept as they are, though nothing will use them: ` + places
	t.Logf("IMPORT line (settings HOPS doesn't know, preview row): %s", rows[0]["unknownFields"])
	if rows[0]["unknownFields"] != wantRow {
		t.Errorf("preview row:\n got %v\nwant %s", rows[0]["unknownFields"], wantRow)
	}
	code, res := c.importFile(file)
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	want := `Dashboard "Home": 4 settings HOPS doesn't know were kept as they were, though nothing uses them: ` + places +
		`. Nothing you see has changed. Nothing to do.`
	if got := stringsOf(res["unknownFields"]); len(got) != 1 || got[0] != want {
		t.Errorf("result:\n got %q\nwant [%q]", got, want)
	}
}

// R15-6: one nested key, in the words of the place and of what holds it.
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
	if got := unknownFieldsText(fs, true); got != `1 setting HOPS doesn't know was kept as it was, though nothing uses it: `+want+`. Nothing you see has changed. Nothing to do.` {
		t.Errorf("line: %q", got)
	}
}

// R15-6: Discovery's check of a row's tile still names a setting HOPS doesn't recognise by the tile dialog's words.
func TestDiscoveryRowCheckNamesAnUnknownSetting(t *testing.T) {
	tile := func(extra configdoc.Obj) configdoc.Obj {
		t := configdoc.Obj{"kind": "tile", "type": "link", "url": "http://a.example.lan", "size": "medium"}
		for k, v := range extra {
			t[k] = v
		}
		return t
	}
	if got, want := rowTileProblem(tile(configdoc.Obj{"zzz": 1})), "HOPS doesn't recognise the setting zzz"; got != want {
		t.Errorf("a tile key:\n got %q\nwant %q", got, want)
	}
	if got, want := rowTileProblem(tile(configdoc.Obj{"statusCheck": configdoc.Obj{"enabled": false, "zzz": 1}})),
		"HOPS doesn't recognise the setting Status check › zzz"; got != want {
		t.Errorf("a status check key:\n got %q\nwant %q", got, want)
	}
}

// R15-4 (R6, R4, tenet 12): a file over the import's size limit is refused in plain words, counted in the one number
// style.
func TestImportTooBigSaysSettingsAndValues(t *testing.T) {
	router, _ := setupTestRouter(t)
	values := "[" + strings.Repeat("1,", 250_000) + "1]"
	code, res := newClient(t, router).importFile([]byte(values))
	want := "Not imported: the file is more than HOPS can import: it holds more than 250,000 settings and values. Nothing was imported. " + r17TooBigNext
	t.Logf("IMPORT refusal (too big): %v", res["error"])
	if code != 400 || res["error"] != want {
		t.Errorf("got %d %v\nwant %q", code, res["error"], want)
	}
}
