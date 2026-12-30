package converters

import (
	"strings"
	"testing"
)

// The whole-code check, area 17 (Task 9.17), and what was left of area 16's rows.

// R16-2: how tiles open and the page's background are both in HOPS, so a Dashy file's settings for them end with where to
// set them, never "Nothing to do." A file whose tiles open in a new tab by default loses nothing: HOPS does the same.
func TestDashyOpeningAndBackgroundSayWhereToSetThem(t *testing.T) {
	const opens = "Tiles that followed Dashy's setting for how they open now open in a new tab. To change one: open the dashboard, click the " +
		"pencil in the top bar, then the tile's pencil, and use When clicked, open."
	const background = "To give the dashboard a background: open the dashboard, click the pencil in the top bar, then Dashboard in " +
		"the bar at the bottom, then Background, and choose a background."
	const sections = "sections:\n  - name: Media\n    items:\n      - title: Plex\n        url: https://plex.example.lan\n"
	for _, c := range []struct{ app, want string }{
		{"defaultOpeningMethod: sametab", "Not brought in: Dashy's app settings (how tiles open). " + opens},
		{"backgroundImg: https://pics.example.com/sky.jpg", "Not brought in: Dashy's app settings (background). " + background},
		{"defaultOpeningMethod: modal\n  backgroundImg: /sky.jpg", "Not brought in: Dashy's app settings (background, how tiles open). " + opens + " " + background},
		{"defaultOpeningMethod: newtab", "Not brought in: Dashy's app settings (how tiles open). Nothing to do."},
	} {
		_, notes, err := ConvertFromDashy([]byte("appConfig:\n  " + c.app + "\n" + sections))
		if err != nil {
			t.Fatal(err)
		}
		if n := a16Note(t, notes, "app settings"); n.Text != c.want || n.NothingToDo != strings.HasSuffix(c.want, "Nothing to do.") {
			t.Errorf("%s:\ngot  %q (nothing to do: %v)\nwant %q", c.app, n.Text, n.NothingToDo, c.want)
		}
	}
}
