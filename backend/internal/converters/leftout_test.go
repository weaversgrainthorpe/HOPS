package converters

import (
	"strings"
	"testing"
)

// Each *-leftout fixture holds one of each thing its dashboard has that HOPS doesn't bring in; every
// one is listed in plain words, naming the tiles (or folders, or apps) that had it, so an import
// never drops anything silently.

// noteWith is the one note that contains prefix, failing when there isn't exactly one.
func noteWith(t *testing.T, notes []string, prefix string) string {
	t.Helper()
	var found []string
	for _, n := range notes {
		if strings.Contains(n, prefix) {
			found = append(found, n)
		}
	}
	if len(found) != 1 {
		t.Fatalf("want one note with %q, got %d:\n%s", prefix, len(found), strings.Join(notes, "\n"))
	}
	return found[0]
}

func TestHomerLeftOutIsListed(t *testing.T) {
	_, notes := convertFixture(t, "homer-leftout.yml", ConvertFromHomer)
	if n := noteWith(t, notes, "Not brought in: tags on 1 tile"); !strings.Contains(n, "Tagged") || !strings.Contains(n, "HOPS has no tags") {
		t.Errorf("tags: %s", n)
	}
	if n := noteWith(t, notes, "Not brought in: smart cards"); !strings.Contains(n, "on 1 tile: Smart.") {
		t.Errorf("smart cards: %s", n)
	}
	noteWith(t, notes, "Not brought in: search keywords on 1 tile: Keyworded.")
	noteWith(t, notes, "Not brought in: background colours on 1 tile: Keyworded.")
	noteWith(t, notes, `Not brought in: tile settings HOPS doesn't know: "endpoint" (Smart).`)
	noteWith(t, notes, "Not brought in: icons on 1 folder: Apps.")
	noteWith(t, notes, `Not brought in: folder settings HOPS doesn't know: "class" (Apps).`)
	noteWith(t, notes, "opened another way in Homer and now open in a new tab: Parent (_parent).")
	page := noteWith(t, notes, "Not brought in: Homer's ")
	for _, want := range []string{"theme and colours", "header links (Wiki)", "message", "footer", "subtitle", "logo", `the settings "connectivityCheck"`, "Theme settings"} {
		if !strings.Contains(page, want) {
			t.Errorf("page note lacks %q: %s", want, page)
		}
	}
	// Colours and the theme are said once.
	if strings.Count(page, "theme and colours") != 1 {
		t.Errorf("theme and colours said more than once: %s", page)
	}
}

func TestDashyLeftOutIsListed(t *testing.T) {
	_, notes := convertFixture(t, "dashy-leftout.yml", ConvertFromDashy)
	noteWith(t, notes, "Not brought in: tags on 1 tile: Tagged. HOPS has no tags.")
	// statusCheck: false is a check that was off: nothing lost.
	if n := noteWith(t, notes, "Not brought in: status checks on 1 tile: Checked."); !strings.Contains(n, "Status check") {
		t.Errorf("status checks: %s", n)
	}
	noteWith(t, notes, "Not brought in: colours on 1 tile: Coloured.")
	noteWith(t, notes, "Not brought in: grouped links (sub-items) on 1 tile: Grouped.")
	noteWith(t, notes, "Not brought in: keyboard shortcuts on 1 tile: Coloured.")
	noteWith(t, notes, `Not brought in: tile settings HOPS doesn't know: "provider" (Provided).`)
	noteWith(t, notes, "Not brought in: icons on 1 folder: Apps.")
	noteWith(t, notes, "Not brought in: display settings on 1 folder: Apps.")
	noteWith(t, notes, `Not brought in: folder settings HOPS doesn't know: "collapsedByDefault" (Apps).`)
	page := noteWith(t, notes, "Not brought in: Dashy's ")
	for _, want := range []string{"app settings (statusCheck, theme)", "page description", "header links (Docs)", "footer", "logo", `the settings "extraTop"`, "Theme settings"} {
		if !strings.Contains(page, want) {
			t.Errorf("page note lacks %q: %s", want, page)
		}
	}
}

func TestHeimdallLeftOutIsListed(t *testing.T) {
	_, notes := convertFixture(t, "heimdall-leftout.json", ConvertFromHeimdall)
	if n := noteWith(t, notes, "Not brought in: icons for 4 apps"); !strings.Contains(n, "Iconed, Enhanced, Unpinned, Odd colour") || !strings.Contains(n, "use Icon") {
		t.Errorf("icons: %s", n)
	}
	if n := noteWith(t, notes, "Not brought in: enhanced app settings"); !strings.HasSuffix(n, "on 1 app: Enhanced.") {
		t.Errorf("enhanced: %s", n)
	}
	if n := noteWith(t, notes, "Heimdall's pinning"); !strings.HasSuffix(n, "on 1 app: Unpinned.") {
		t.Errorf("pinning: %s", n)
	}
	noteWith(t, notes, "Not brought in: colours HOPS can't read on 1 app: Odd colour.")
	noteWith(t, notes, `Not brought in: app settings HOPS doesn't know: "weather" (Odd colour).`)
	// Heimdall's bookkeeping (ids, timestamps, order) is nothing lost; a value is never shown.
	all := strings.Join(notes, "\n")
	for _, never := range []string{"created_at", `"id"`, "user_id", "not-a-real-key", "sunny"} {
		if strings.Contains(all, never) {
			t.Errorf("notes name %q:\n%s", never, all)
		}
	}
}

// A file with nothing left out has no "Not brought in" notes (no false alarms).
func TestNothingLeftOutNoNotes(t *testing.T) {
	homer := "title: Home\nservices:\n  - name: Apps\n    items:\n      - name: A\n        url: https://a.example.lan\n        icon: mdi:home\n"
	dashy := "pageInfo:\n  title: Home\nsections:\n  - name: Apps\n    items:\n      - title: A\n        url: https://a.example.lan\n        icon: mdi-home\n"
	for name, c := range map[string]struct {
		data string
		conv func([]byte) ([]byte, []string, error)
	}{"homer": {homer, ConvertFromHomer}, "dashy": {dashy, ConvertFromDashy}} {
		_, notes, err := c.conv([]byte(c.data))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(notes) != 0 {
			t.Errorf("%s: notes %q", name, notes)
		}
	}
}
