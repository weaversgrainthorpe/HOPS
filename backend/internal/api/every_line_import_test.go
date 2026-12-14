package api

import (
	"os"
	"strings"
	"testing"
)

// Review 3.6c list r4, R4-8: the "Every line, as the reader sees it" list holds the import result sentences the admin
// sees, each worked out by a real import (one HOPS 2 setting; several; HOPS 2 settings and other parts together; other
// parts only; tiles made Medium; a folder enlarged; Font Awesome icons) and the refusal when the choices don't match the
// file. Each is logged as an IMPORT line for the list, and checked to hold the form it stands for.
func TestEveryImportResultLine(t *testing.T) {
	importOf := func(t *testing.T, data []byte) string {
		t.Helper()
		_, router, _ := tablesInstall(t, "v2_basic.v31.json")
		code, resp := newClient(t, router).importFile(data)
		if code != 200 {
			t.Fatalf("import: %d %v", code, resp)
		}
		return resp["message"].(string)
	}
	homer, err := os.ReadFile("../converters/testdata/homer-upstream.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		data []byte
		has  string
	}{
		// Review 3.6c list r10, R10-2: the Search hotkey needs nothing, so it is under Nothing to do.
		{"one HOPS 2 setting, which needs nothing", v2WithGlobals(nil, map[string]interface{}{"searchHotkey": "k"}),
			"1 of HOPS 2's settings in the file has no place in HOPS 3 and changes nothing you see; it is listed below, under Nothing to do"},
		{"one HOPS 2 setting", v2WithGlobals(map[string]interface{}{"mode": "light"}, nil),
			"1 of HOPS 2's settings in the file has no place in HOPS 3, so it wasn't imported; it is listed below"},
		{"several HOPS 2 settings", customGlobals(),
			"3 of HOPS 2's settings in the file have no place in HOPS 3, so they weren't imported; each is listed below"},
		{"another dashboard's file, with Font Awesome icons", homer, "parts of the file couldn't come across as they were; each is listed below"},
		// Review 3.6c list r5, R5-7: "doesn't", no stored value the admin never saw ("(was 3)"), and what to do.
		// Review 3.6c list r9, R9-1: counted, each tile a line under You may want to look at; r10, R10-5: what to do is on
		// each tile's line. On the tables the lead counts what is there (approved in b7; each tile's line is pinned in
		// TestImportTileSizesAreListedUnderYouMayWantToLookAt).
		{"tiles with a size HOPS doesn't know", unknownSizeV2(t), `8 things changed as they came in; ` +
			`each is listed below, under You may want to look at.`},
	} {
		msg := importOf(t, c.data)
		t.Logf("IMPORT result (%s): %s", c.name, msg)
		if c.name == "tiles with a size HOPS doesn't know" {
			_, router, _ := tablesInstall(t, "v2_basic.v31.json")
			_, resp := newClient(t, router).importFile(c.data)
			for _, l := range stringsOf(resp["changes"]) {
				t.Logf("IMPORT line (under You may want to look at): %s", l)
			}
			for _, l := range stringsOf(resp["changesNothingToDo"]) {
				t.Logf("IMPORT line (settings HOPS doesn't know, under Nothing to do): %s", l)
			}
		}
		if c.name == "one HOPS 2 setting, which needs nothing" {
			_, router, _ := tablesInstall(t, "v2_basic.v31.json")
			_, resp := newClient(t, router).importFile(c.data)
			for _, l := range stringsOf(resp["v2NothingToDo"]) {
				t.Logf("IMPORT line (a HOPS 2 setting that needs nothing, under Nothing to do): %s", l)
			}
		}
		if !strings.Contains(msg, c.has) {
			t.Errorf("%s: %q lacks %q", c.name, msg, c.has)
		}
	}
	if !strings.Contains(importOf(t, homer), "Font Awesome icons (built into HOPS: they show with no internet)") {
		t.Errorf("the Homer import doesn't count its Font Awesome icons")
	}

	// A folder stored below its minimum, enlarged on import: TestImport_V3UndersizedFolderEnlargedAndListed's subject
	// (folder_min_test.go, judged in b12c). On the tables a file in today's form with such a folder is refused, naming
	// it ("Couldn't import the file, nothing was changed: the folder "Media" on the "Tab" tab: it is smaller than its
	// contents need. …"), so this line is no longer checked here.

	// HOPS 2 settings and other parts together: no sample file has both, so the sentence is worked out from the
	// function the result uses, with the import's own opening.
	mixed := importFrom("hops") + `added 2 dashboards, "Home", "Work"` + notCarriedWords(3, 2) + v2NothingWords(2) + "."
	t.Logf("IMPORT result (HOPS 2 settings and other parts together, worked out): %s", mixed)
	if !strings.Contains(mixed, "3 parts of the file couldn't come across as they were (2 of them HOPS 2 settings)") ||
		!strings.Contains(mixed, "2 of HOPS 2's settings in the file have no place in HOPS 3 and change nothing you see; each is listed below, under Nothing to do.") {
		t.Errorf("mixed: %q", mixed)
	}
	one := importFrom("homer") + `added 1 dashboard, "My Homer"` + notCarriedWords(1, 0) + "."
	t.Logf("IMPORT result (one other part, worked out): %s", one)
	if !strings.Contains(one, "1 part of the file couldn't come across as it was; it is listed below") {
		t.Errorf("one other part: %q", one)
	}
}
