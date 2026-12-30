package converters

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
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

// a16Refusal is the refusal of a file Import can't bring in, as Import reads it (hopsFile).
func a16Refusal(t *testing.T, file string) *FormatError {
	t.Helper()
	_, _, _, err := hopsFile([]byte(file))
	var fe *FormatError
	if !errors.As(err, &fe) {
		t.Fatalf("got %v, want a refusal in plain words", err)
	}
	return fe
}

// A16-5: a docker-compose.yml, often beside Homer's config.yml, has services too, but it isn't Homer's: it is refused
// as no dashboard file, never with a line of it to change. A Homer file whose services are written wrongly still is
// Homer's.
func TestComposeFileIsNotHomers(t *testing.T) {
	const want = "HOPS read the file, but it isn't a dashboard file HOPS knows. It looked for " + lookedFor + ". This file has Docker containers instead."
	for _, file := range []string{
		"services:\n  plex:\n    image: plex:latest\n    ports: [\"32400:32400\"]\nvolumes:\n  data:\n",
		"services:\n  homer:\n    build: .\n",
	} {
		if fe := a16Refusal(t, file); fe.Problem != ProblemNotDashboard || fe.Error() != want {
			t.Errorf("got  %q\nwant %q", fe.Error(), want)
		}
	}
	if fe := a16Refusal(t, "title: Lab\nservices:\n  name: Apps\n"); !strings.Contains(fe.Error(), "couldn't read this Homer file") {
		t.Errorf("a Homer file: %q", fe.Error())
	}
}

// A16-6: a text or a list where a group of settings goes is said as that, never as "a single text where a single value
// goes", and with no example that would be wrong too.
func TestWrongKindWhereAGroupGoes(t *testing.T) {
	const homer, dashy = "services:\n  - name: Apps\n    items: ", "sections:\n  - name: Apps\n    items: "
	for _, c := range []struct{ file, want string }{
		{"message: Welcome\n" + homer + "[]\n", "HOPS couldn't read this Homer file: line 1 (`message: Welcome`) has a single text where a group of settings goes. Change that in config.yml to a group of settings, then import it again."},
		{homer + "[Plex]\n", "HOPS couldn't read this Homer file: line 3 (`items: [Plex]`) has a single text where a group of settings goes. Change that in config.yml to a group of settings, then import it again."},
		{"services:\n  - - name: Apps\n", "HOPS couldn't read this Homer file: line 2 (`- - name: Apps`) has a list where a group of settings goes. Change that in config.yml to a group of settings, then import it again."},
		{"pageInfo: My dash\n" + dashy + "[]\n", "HOPS couldn't read this Dashy file: line 1 (`pageInfo: My dash`) has a single text where a group of settings goes. Change that in conf.yml to a group of settings, then import it again."},
		{"pageInfo:\n  navLinks: [Docs]\n" + dashy + "[]\n", "HOPS couldn't read this Dashy file: line 2 (`navLinks: [Docs]`) has a single text where a group of settings goes. Change that in conf.yml to a group of settings, then import it again."},
	} {
		if got := a16Refusal(t, c.file).Error(); got != c.want {
			t.Errorf("got  %q\nwant %q", got, c.want)
		}
	}
}

// A16-8: this HOPS's own database (hops.db from the data folder) is known as a HOPS backup, as an older HOPS's is.
func TestThisHOPSsDatabaseIsKnown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hops.db")
	db, err := openRW(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Create(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ConvertFromHeimdallSQLite(data); !errors.Is(err, ErrHOPSDatabase) {
		t.Errorf("got %v, want ErrHOPSDatabase", err)
	}
}

// a16Heimdall is a Heimdall database of apps, each given as its "title, url, description, appdescription" values.
func a16Heimdall(t *testing.T, apps ...string) []byte {
	t.Helper()
	return emptyDatabase(t, heimdallItemsSQL+"; CREATE TABLE item_tag (item_id int, tag_id int); INSERT INTO items "+
		"(pinned, title, url, description, appdescription) VALUES (1, "+strings.Join(apps, "), (1, ")+")")
}

// A16-7: an app's description in plain words comes in from Heimdall's database as it does from its export; an
// enhanced app's settings, which can hold a key, are still never read.
func TestHeimdallDatabasePlainDescription(t *testing.T) {
	d, notes := convertFixtureBytes(t, a16Heimdall(t,
		"'Plain', 'https://a.example.lan', ' My films', NULL",
		"'Both', 'https://b.example.lan', 'My own words', 'The app''s words'",
		"'Enhanced', 'https://c.example.lan', '{\"apikey\":\"SECRET-1\"}', NULL",
		"'Spaced', 'https://d.example.lan', char(10) || ' {\"apikey\":\"SECRET-2\"}', NULL",
	), ConvertFromHeimdallSQLite)
	for name, want := range map[string]string{"Plain": "My films", "Both": "The app's words", "Enhanced": "", "Spaced": ""} {
		if e := tileNamed(t, folderNamed(t, d, "Home"), name); e.Description != want {
			t.Errorf("%s: description %q, want %q", name, e.Description, want)
		}
	}
	noteWith(t, notes, `Not brought in: enhanced app settings on 2 apps: "Enhanced", "Spaced".`)
	noteWith(t, notes, `Not brought in: descriptions on 1 app, because each also had an app description, which HOPS used: "Both".`)
	neverShown(t, notes, "SECRET", "My own words")
}

// A16-9: an address longer than HOPS holds is listed as cut, from the database as from the export; one it holds comes in
// whole.
func TestHeimdallDatabaseLongAddress(t *testing.T) {
	fits := "https://a.example.lan/" + strings.Repeat("a", 2010)
	d, notes := convertFixtureBytes(t, a16Heimdall(t, "'Fits', '"+fits+"', NULL, NULL",
		"'Long', 'https://b.example.lan/"+strings.Repeat("b", 2100)+"', NULL, NULL"), ConvertFromHeimdallSQLite)
	if e := tileNamed(t, folderNamed(t, d, "Home"), "Fits"); e.URL != fits {
		t.Errorf("the address that fits came in cut to %d characters, want %d", len(e.URL), len(fits))
	}
	if all := strings.Join(notes, "\n"); !strings.Contains(all, `"Long"`) || strings.Contains(all, `"Fits"`) {
		t.Errorf("the cut address isn't listed:\n%s", all)
	}
}

// A16-11: Homer's page icon is said for what it is, never as a logo on the old dashboard's own server.
func TestHomerPageIconIsNotItsLogo(t *testing.T) {
	const services = "services:\n  - name: Apps\n    items:\n      - name: Plex\n        url: https://plex.example.lan\n"
	const icon = "page icon (a HOPS dashboard has no icon; a tab, folder or tile can have one)"
	for file, want := range map[string]string{
		"icon: fas fa-home\n" + services: "Not brought in: Homer's " + icon + ". Nothing to do.",
		"icon: fas fa-home\nlogo: assets/logo.png\n" + services: "Not brought in: Homer's logo (a file on the old dashboard's own server, which HOPS can't fetch) and " +
			icon + ". Nothing to do.",
	} {
		_, notes, err := ConvertFromHomer([]byte(file))
		if err != nil {
			t.Fatal(err)
		}
		if got := noteWith(t, notes, "Homer's"); got != want {
			t.Errorf("got  %q\nwant %q", got, want)
		}
	}
}

// A16-3: a Heimdall export that says nothing of tags (an old one) loses the tag folders, so the import says so, and what
// brings them in.
func TestHeimdallExportWithoutTagsSaysSo(t *testing.T) {
	const want = "This Heimdall export doesn't say which tags its apps are in or which are pinned, so there are no folders for them. " +
		"To bring those in, import Heimdall's database, app.sqlite, instead: stop Heimdall and copy the file from its www folder " +
		"(/config/www/app.sqlite in its Docker image)."
	const plex, unifi = `{"title":"Plex","url":"https://plex.example.lan"`, `{"title":"UniFi","url":"https://unifi.example.lan"`
	_, notes, err := ConvertFromHeimdall([]byte("[" + plex + "}," + unifi + "}]"))
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 || notes[0] != checkNote(want) {
		t.Errorf("got  %q\nwant %q", texts(notes), want)
	}
	// One app with the key is enough: this Heimdall does say, so its other apps have no tags.
	_, notes, err = ConvertFromHeimdall([]byte("[" + plex + `,"tags":[]},` + unifi + "}]"))
	if err != nil || len(notes) != 0 {
		t.Errorf("an export that says: %q, %v", texts(notes), err)
	}
}

// A16-4: a Homer tile or header link with no target opened in the same tab in Homer, and so it does in HOPS.
func TestHomerWithNoTargetOpensInTheSameTab(t *testing.T) {
	d, notes := convertFixtureBytes(t, []byte("links:\n  - name: Wiki\n    url: https://wiki.example.lan\nservices:\n  - name: Apps\n    items:\n"+
		"      - name: None\n        url: https://a.example.lan\n      - name: Self\n        url: https://b.example.lan\n        target: _self\n"+
		"      - name: Blank\n        url: https://c.example.lan\n        target: _blank\n"), ConvertFromHomer)
	apps := folderNamed(t, d, "Apps")
	for name, want := range map[string]string{"None": "sametab", "Self": "sametab", "Blank": "newtab"} {
		if got := tileNamed(t, apps, name).OpenMode; got != want {
			t.Errorf("%s opens as %q, want %q", name, got, want)
		}
	}
	if got := tileNamed(t, folderNamed(t, d, "Links"), "Wiki").OpenMode; got != "sametab" {
		t.Errorf("a header link opens as %q", got)
	}
	if len(notes) != 0 {
		t.Errorf("notes %q", notes)
	}
}
