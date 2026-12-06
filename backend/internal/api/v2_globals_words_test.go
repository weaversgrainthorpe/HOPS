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
	router, _ := setupTestRouter(t)
	c := newClient(t, router)
	code, resp := c.importFile(customGlobals())
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	got := map[string]string{}
	for _, l := range notCarriedLines(resp) {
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
	for label, want := range map[string]string{
		`"Search hotkey"`: upgrade(configdoc.V2SearchHotkey, "k", nil),
		`"Default view"`:  upgrade(configdoc.V2DefaultView, "/work", "Work"),
	} {
		if got[label] != want {
			t.Errorf("%s:\ngot  %q\nwant %q", label, got[label], want)
		}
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
