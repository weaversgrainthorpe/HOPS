package store

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Review 3.6c list r10, R10-2: the store says which HOPS 2 settings need nothing from the reader, from the same
// branch that words them, never by matching the words: an import files those under Nothing to do.
func TestV2SettingNeedsNothingIsSaidByTheStore(t *testing.T) {
	imported := V2SettingsFrom{Imported: true, DefaultView: &ImportedDashboard{Name: "Work"}}
	skipped := V2SettingsFrom{Imported: true, DefaultView: &ImportedDashboard{}}
	for _, c := range []struct {
		name string
		g    configdoc.V2Global
		from V2SettingsFrom
		want bool
	}{
		{"search hotkey", configdoc.V2Global{Setting: configdoc.V2SearchHotkey, Value: "k"}, imported, true},
		{"default view, not one of the file's dashboards", configdoc.V2Global{Setting: configdoc.V2DefaultView, Value: "/gone"}, imported, true},
		{"default view, its dashboard skipped", configdoc.V2Global{Setting: configdoc.V2DefaultView, Value: "/work", Dashboard: "Work"}, skipped, true},
		{"a setting HOPS 3 doesn't have", configdoc.V2Global{Setting: "somethingElse", Value: "x"}, imported, true},
		{"default view, its dashboard imported", configdoc.V2Global{Setting: configdoc.V2DefaultView, Value: "/work", Dashboard: "Work"}, imported, false},
		{"default view, the preview", configdoc.V2Global{Setting: configdoc.V2DefaultView, Value: "/work", Dashboard: "Work"}, V2SettingsFrom{Imported: true}, false},
		{"theme mode", configdoc.V2Global{Setting: configdoc.V2ThemeMode, Value: "light"}, imported, false},
		{"custom CSS", configdoc.V2Global{Setting: configdoc.V2CustomCSS, Value: "body{}"}, imported, false},
	} {
		if got := V2SettingNeedsNothing(c.g, c.from); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
		// The words agree with the flag: the lines that need nothing say so, the others don't.
		if words := V2SettingWords(c.g, c.from); strings.HasSuffix(words, nothingToDo) != c.want {
			t.Errorf("%s: the words don't agree with the flag: %q", c.name, words)
		}
	}
}
