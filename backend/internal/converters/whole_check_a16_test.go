package converters

import (
	"strings"
	"testing"
)

// The whole-code check of the importers (Task 9.16): what an import says of a file is safe and true.

const a16AdminOnly = "HOPS shows this dashboard to anyone who can open HOPS. To keep it to yourself: on Settings › Dashboards, click " +
	"the pencil on its row, then Settings in the Edit dashboard dialog, tick Admin only, and click Save."

// a16Note is the one note that contains part, as it is (its words and whether it needs anything).
func a16Note(t *testing.T, notes []Note, part string) Note {
	t.Helper()
	want := noteWith(t, notes, part)
	for _, n := range notes {
		if n.Text == want {
			return n
		}
	}
	t.Fatalf("no note %q", want)
	return Note{}
}

// A16-1: a Dashy dashboard people had to sign in to see, or with folders hidden from some of them, comes in open to
// anyone who can open HOPS. That is a note of its own that asks for something, never "Nothing to do."
func TestDashySignInAndHiddenFoldersAreSaid(t *testing.T) {
	const sections = "sections:\n  - name: Media\n    items:\n      - title: Plex\n        url: https://plex.example.lan\n" +
		"  - name: Servers\n    displayData:\n      hideForGuests: true\n    items:\n      - title: Router\n        url: https://router.example.lan\n" +
		"  - name: Lab\n    displayData:\n      showForUsers: [sam]\n      cols: 2\n    items:\n      - title: Test\n        url: https://test.example.lan\n"
	const open = "sections:\n  - name: Media\n    displayData:\n      hideForGuests: false\n    items:\n      - title: Plex\n        url: https://plex.example.lan\n"
	const auth = "appConfig:\n  auth:\n    users:\n      - user: sam\n        hash: SECRET-HASH\n"
	for _, c := range []struct{ name, file, want string }{
		{"a sign-in", auth + open, "Dashy asked for a sign-in before it showed this dashboard. " + a16AdminOnly},
		{"a sign-in and hidden folders", auth + sections, `Dashy asked for a sign-in before it showed this dashboard, and hid 2 folders from some people: "Servers", "Lab". ` + a16AdminOnly},
		{"hidden folders only", sections, `Dashy hid 2 folders from some people: "Servers", "Lab". ` + a16AdminOnly},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, notes, err := ConvertFromDashy([]byte(c.file))
			if err != nil {
				t.Fatal(err)
			}
			n := a16Note(t, notes, "Admin only")
			if n.Text != c.want || n.NothingToDo {
				t.Errorf("got %q (nothing to do: %v)\nwant %q", n.Text, n.NothingToDo, c.want)
			}
			neverShown(t, notes, "SECRET-HASH", "sign-in)", "hideFor", "showFor")
			// A hidden folder isn't also listed as a matter of looks; one with a look of its own still is.
			if all := strings.Join(texts(notes), "\n"); strings.Contains(all, "display settings on") != strings.Contains(c.file, "cols") ||
				strings.Contains(all, `display settings on 1 folder: "Servers"`) {
				t.Errorf("display settings:\n%s", all)
			}
		})
	}
	// No sign-in and nothing hidden: nothing is said.
	_, notes, err := ConvertFromDashy([]byte("appConfig:\n  auth: {}\n" + open))
	if err != nil || len(notes) != 0 {
		t.Errorf("a dashboard open to everyone: %q, %v", texts(notes), err)
	}
}
