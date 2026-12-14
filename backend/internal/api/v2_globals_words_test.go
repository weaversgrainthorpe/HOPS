package api

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Review review-3.6c-list-r2.md N4 (tenet 12): HOPS 2's settings, and the Theme settings button, have one wording.
// Importing a HOPS 2 file with all four settings changed lists them in the upgrade list's words (store), each with the
// same step; only where the style sheet still is, and what the import did with the look, are the import's own.
func TestImportedHOPS2SettingsReadAsTheUpgradeListSays(t *testing.T) {
	_, router, _ := tablesInstall(t, "v2_basic.v31.json") // on the tables (phase 3.9 b12w)
	c := newClient(t, router)
	code, resp := c.importFile(customGlobals())
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	got := map[string]string{}
	// Both groups: the ones under Check these, and those under Nothing to do (review 3.6c list r10, R10-2).
	for _, l := range append(notCarriedLines(resp), stringsOf(resp["v2NothingToDo"])...) {
		for _, label := range []string{`"Theme"`, `"Custom CSS"`, `"Search hotkey"`, `"Default view"`} {
			if strings.HasPrefix(l, "Settings: HOPS 2's "+label) {
				got[label] = l
			}
		}
	}
	upgrade := func(setting string, old, now any) string {
		return store.WordsFor(store.Change{Kind: store.ChangeV2Setting, Field: setting, Old: old, New: now}) + "."
	}
	// The same line as the upgrade's.
	if want := upgrade(configdoc.V2SearchHotkey, "k", nil); got[`"Search hotkey"`] != want {
		t.Errorf("Search hotkey:\ngot  %q\nwant %q", got[`"Search hotkey"`], want)
	}
	// The Default view is the file's (review 3.6c list r3, P4: TestAnImportsDefaultViewLineNamesTheDashboardAsItIsNow),
	// with the upgrade's click path.
	_, importPath, _ := strings.Cut(got[`"Default view"`], `"Work" first: `)
	_, upgradePath, _ := strings.Cut(upgrade(configdoc.V2DefaultView, "/work", "Work"), "To change which: ")
	if importPath == "" || importPath != upgradePath {
		t.Errorf("Default view: the click path differs from the upgrade's:\n%q\n%q", importPath, upgradePath)
	}
	// The same step as the upgrade's (Theme settings named one way), and the import's own facts.
	step := func(line string) string {
		_, s, _ := strings.Cut(line, " in this browser: ")
		return s
	}
	for _, f := range []struct {
		label, want, upgrade string
	}{
		{`"Theme"`, `Settings: HOPS 2's "Theme" was "light". HOPS 3 keeps the brightness in each browser instead, so the ` +
			`file's choice wasn't imported. To use light in this browser: click Theme settings (the sun, moon or ` +
			`half-and-half button in the top bar), choose Light under Brightness mode, and click Save; each browser keeps ` +
			`its own choice.`, upgrade(configdoc.V2ThemeMode, "light", nil)},
		{`"Custom CSS"`, `Settings: HOPS 2's "Custom CSS" (your own style sheet) can't be used by HOPS 3, so it wasn't ` +
			`imported, and the dashboards may look different from how HOPS 2 showed them. Your style sheet is still in ` +
			`the file you imported. To change the colours in this browser: click Theme settings (the sun, moon or ` +
			`half-and-half button in the top bar), choose a Theme preset, and click Save; each browser keeps its own ` +
			`choice.`, upgrade(configdoc.V2CustomCSS, nil, "3.2.0")},
	} {
		if got[f.label] != f.want {
			t.Errorf("%s:\ngot  %q\nwant %q", f.label, got[f.label], f.want)
		}
		if step(got[f.label]) == "" || step(got[f.label]) != step(f.upgrade) {
			t.Errorf("%s: the step differs from the upgrade's:\n%q\n%q", f.label, got[f.label], f.upgrade)
		}
	}
}

// Review 3.6c list r3, P4: an import's line for HOPS 2's "Default view" names the dashboard as it is in HOPS after
// the admin's choice: the copy's own name after Keep both, the file's name after Replace, and, when the dashboard
// wasn't imported (Skip), says so with nothing to do. The preview, before any choice, says what to do once it is
// imported. The words are the file's ("in the file … opened"), never "HOPS's address" (that is this HOPS).
func TestAnImportsDefaultViewLineNamesTheDashboardAsItIsNow(t *testing.T) {
	const opened = `Settings: HOPS 2's "Default view" in the file you imported opened the dashboard "Work"`
	const instead = ` HOPS 3 opens the top dashboard on Settings › Dashboards instead.`
	defaultView := func(t *testing.T, resp map[string]any) string {
		t.Helper()
		// Under Check these, or under Nothing to do when its dashboard wasn't imported (review 3.6c list r10, R10-2).
		all := append(notCarriedLines(resp), stringsOf(resp["v2NothingToDo"])...)
		for _, l := range all {
			if strings.HasPrefix(l, `Settings: HOPS 2's "Default view"`) {
				return l
			}
		}
		t.Fatalf("no Default view line: %q", all)
		return ""
	}
	_, router, _ := tablesInstall(t, "v3_full_fields.json") // on the tables (phase 3.9 b12u): no "Home" or "Work" here
	c := newClient(t, router)
	file := customGlobals() // the dashboards "Home" (/home) and "Work" (/work); Default view "/work"

	code, preview := c.importFileWith(file, map[string]string{"preview": "true"})
	if code != 200 {
		t.Fatalf("preview: %d %v", code, preview)
	}
	// Review 3.6c list r4, R4-11: the dashboard by its name, so "it" is said once.
	want := `Settings: HOPS 2's "Default view" in the file opened the dashboard "Work".` + instead + ` If you import "Work", ` +
		`to open it first: on Settings › Dashboards, click To the top on its row, then click Save.`
	if got := defaultView(t, preview); got != want {
		t.Errorf("preview:\ngot  %q\nwant %q", got, want)
	}
	t.Logf("IMPORT default-view (preview, before the choices): %s", want)

	for _, f := range []struct {
		name    string
		choices []string // Home, Work
		want    string
	}{
		{"Add (nothing of that name yet)", []string{"add", "add"}, opened + "." + instead + ` To open "Work" first: on ` +
			`Settings › Dashboards, click To the top on the row of "Work", then click Save.`},
		{"Keep both", []string{"skip", "keep"}, opened + `, imported as "Work (2)".` + instead + ` To open "Work (2)" ` +
			`first: on Settings › Dashboards, click To the top on the row of "Work (2)", then click Save.`},
		{"Replace", []string{"skip", "replace"}, opened + "." + instead + ` To open "Work" first: on Settings › ` +
			`Dashboards, click To the top on the row of "Work", then click Save.`},
		{"Skip", []string{"replace", "skip"}, opened + `, which wasn't imported. Nothing to do.`},
	} {
		code, resp := chooseTables(t, c, file, f.choices...)
		if code != 200 {
			t.Fatalf("%s: %d %v", f.name, code, resp)
		}
		if got := defaultView(t, resp); got != f.want {
			t.Errorf("%s:\ngot  %q\nwant %q", f.name, got, f.want)
		}
		t.Logf("IMPORT default-view (%s): %s", f.name, f.want)
	}
}
