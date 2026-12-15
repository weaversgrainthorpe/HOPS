package api

import (
	"encoding/json"
	"strings"
	"testing"
)

// HOPS 2's global theme mode, custom CSS, search shortcut and default
// dashboard have no HOPS 3 equivalent. A value other than the 2.x default is
// never dropped silently: an import lists it with the things not carried over (the upgrade's list says it too:
// the store's tests).

func v2WithGlobals(theme, settings map[string]interface{}) []byte {
	var doc map[string]interface{}
	_ = json.Unmarshal(v2File(v2Dash("h", "Home", "/home"), v2Dash("w", "Work", "/work")), &doc)
	if theme != nil {
		doc["theme"] = theme
	}
	if settings != nil {
		doc["settings"] = settings
	}
	b, _ := json.Marshal(doc)
	return b
}

func customGlobals() []byte {
	return v2WithGlobals(
		map[string]interface{}{"mode": "light", "customCss": "body { color: red; }"},
		map[string]interface{}{"searchHotkey": "k", "defaultView": "/work"},
	)
}

func defaultGlobals() []byte {
	return v2WithGlobals(
		map[string]interface{}{"mode": "dark"},
		map[string]interface{}{"searchHotkey": "/", "defaultView": "/"},
	)
}

func assertMentions(t *testing.T, what, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("%s %q does not mention %q", what, text, want)
		}
	}
}

func notCarriedLines(resp map[string]interface{}) []string {
	l, _ := resp["notCarried"].([]interface{})
	out := make([]string, 0, len(l))
	for _, s := range l {
		out = append(out, s.(string))
	}
	return out
}

func TestImport_V2GlobalsNotCarried(t *testing.T) {
	_, router, _ := tablesInstall(t, "v2_basic.v31.json") // on the tables (phase 3.9 b12w)
	c := newClient(t, router)

	code, preview := c.importFileWith(customGlobals(), map[string]string{"preview": "true"})
	if code != 200 {
		t.Fatalf("preview: %d %v", code, preview)
	}
	if got := notCarriedLines(preview); len(got) != 4 {
		t.Errorf("preview notCarried = %q, want the 4 HOPS 2 settings", got)
	}

	code, resp := c.importFile(customGlobals())
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	// Three under Check these; the Search hotkey needs nothing, so it is under Nothing to do (review 3.6c list r10,
	// R10-2).
	lines := notCarriedLines(resp)
	if len(lines) != 3 || len(stringsOf(resp["v2NothingToDo"])) != 1 {
		t.Fatalf("notCarried = %q, v2NothingToDo = %q, want 3 and 1 of the HOPS 2 settings", lines, resp["v2NothingToDo"])
	}
	all := strings.Join(append(lines, stringsOf(resp["v2NothingToDo"])...), "\n")
	assertMentions(t, "notCarried", all,
		`HOPS 2's "Theme" was "light"`, "Theme settings (the sun, moon or half-and-half button in the top bar)",
		`HOPS 2's "Custom CSS"`, "file you imported",
		`HOPS 2's "Search hotkey" was "k"`, "with the / key",
		`the dashboard "Work"`, "Settings › Dashboards")
	// Counted plain words from the reader's side, naming what didn't come across (review 3.6c list r3, P12).
	assertMentions(t, "message", resp["message"].(string), "3 of HOPS 2's settings in the file have no place in HOPS 3, "+
		"so they weren't imported; each is listed below, under Check these, with what to do instead",
		"1 of HOPS 2's settings in the file has no place in HOPS 3 and changes nothing you see; it is listed below, under Nothing to do")
	if m := resp["message"].(string); strings.Contains(m, "(s)") || strings.Contains(m, "internal names") {
		t.Errorf("message: %q", m)
	}
}

func TestImport_V2GlobalsAtDefaultsNotListed(t *testing.T) {
	_, router, _ := tablesInstall(t, "v2_basic.v31.json") // on the tables (phase 3.9 b12w)
	c := newClient(t, router)
	code, resp := c.importFile(defaultGlobals())
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	if got := notCarriedLines(resp); len(got) != 0 {
		t.Errorf("notCarried = %q for default settings, want none", got)
	}
}
