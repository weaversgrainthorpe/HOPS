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

// R16-4: Dashy asked for a sign-in only when it had somebody to sign in, or another way of signing in switched on, and didn't let
// guests see the page without one; and a folder is hidden from some people only when its setting names somebody or is on.
func TestDashySignInOnlyWhenItAskedForOne(t *testing.T) {
	const users = "users: [{user: sam, hash: abc}]"
	for auth, asked := range map[string]bool{
		"{" + users + "}":                           true,
		"[{user: sam, hash: abc}]":                  true, // Dashy's older form: the users themselves
		"{enableKeycloak: true}":                    true,
		"{" + users + ", enableGuestAccess: false}": true,
		"{users: []}":                               false,
		"{users: [], enableGuestAccess: false, enableKeycloak: false, enableHeaderAuth: false}": false,
		"{keycloak: {serverUrl: https://sso.example.lan}, enableKeycloak: false}":               false,
		"{" + users + ", enableGuestAccess: true}":                                              false,
	} {
		_, notes, err := ConvertFromDashy([]byte("appConfig:\n  auth: " + auth + "\nsections:\n  - name: Media\n    items:\n      - title: Plex\n        url: https://plex.example.lan\n"))
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(strings.Join(texts(notes), "\n"), "asked for a sign-in"); got != asked {
			t.Errorf("auth: %s: said a sign-in %v, want %v", auth, got, asked)
		}
		// A sign-in that guests didn't need is still something the import left out, and nothing to do about it.
		if strings.Contains(auth, "enableGuestAccess: true") {
			if n := a16Note(t, notes, "app settings"); n.Text != "Not brought in: Dashy's app settings (sign-in). Nothing to do." || !n.NothingToDo {
				t.Errorf("auth: %s: %+v", auth, n)
			}
		} else if strings.Contains(strings.Join(texts(notes), "\n"), "app settings") {
			t.Errorf("auth: %s: listed among the app settings too", auth)
		}
	}
	for hides, hidden := range map[string]bool{
		"hideForGuests: true":                   true,
		"showForKeycloakUsers: {roles: [boss]}": true,
		"hideForUsers: []":                      false,
		"showForUsers: []":                      false,
		"hideForGuests: false":                  false,
	} {
		_, notes, err := ConvertFromDashy([]byte("sections:\n  - name: Media\n    displayData: {" + hides + "}\n    items:\n      - title: Plex\n        url: https://plex.example.lan\n"))
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(strings.Join(texts(notes), "\n"), "from some people"); got != hidden {
			t.Errorf("%s: said hidden %v, want %v", hides, got, hidden)
		}
	}
}
