package converters

import (
	"os"
	"strings"
	"testing"
)

// Task 3.9 b14c: a Heimdall tag's colour is its folder's Colour by the tiles' one rule (importColour); one HOPS can't
// read is listed with the folder's name and the folder's click path, never dropped without a word.

const b14cFolderAdvice = "To set one: " + r16Top + "the folder's pencil, and use Colour."

func TestHeimdallDatabaseTagColourHOPSCantReadIsListed(t *testing.T) {
	heimdallTempDir = t.TempDir()
	defer func() { heimdallTempDir = "" }()
	sql, err := os.ReadFile("testdata/heimdall-bad-address.sql")
	if err != nil {
		t.Fatal(err)
	}
	s := strings.NewReplacer(
		`'Apps', '#2a9d8f'`, `'Apps', 'teal'`,
		`'Hidden', '#e76f51'`, `'Hidden', '#E76F51'`,
		// No folder is made for these tags (no apps, or only apps left out): nothing about them is lost.
		`'Unused hidden', '#000000'`, `'Unused hidden', 'nope'`,
		`'Phantom', '#123456'`, `'Phantom', 'bad'`,
	).Replace(string(sql))
	for _, want := range []string{`'Apps', 'teal'`, `'Hidden', '#E76F51'`, `'Unused hidden', 'nope'`, `'Phantom', 'bad'`} {
		if !strings.Contains(s, want) {
			t.Fatalf("the fixture no longer has the row this test changes (%s)", want)
		}
	}
	d, notes := convertFixtureBytes(t, emptyDatabase(t, s), ConvertFromHeimdallSQLite)
	if c := folderNamed(t, d, "Apps").Color; c != "" {
		t.Errorf("Apps: Colour %q, want none", c)
	}
	if c := folderNamed(t, d, "Hidden").Color; c != "#e76f51" {
		t.Errorf("Hidden: Colour %q, want #e76f51", c)
	}
	if got, want := noteWith(t, notes, b14bCantRead+"1 folder"), b14bCantRead+`1 folder: "Apps". `+b14cFolderAdvice; got != want {
		t.Errorf("\n got %q\nwant %q", got, want)
	}
	neverShown(t, notes, `"Unused hidden"`, `"Phantom"`, "teal", "nope")
}

// A Heimdall export carries only each tag's name, never its colour: its tag folders have no Colour, and no folder
// colour is listed as not brought in.
func TestHeimdallExportHasNoTagColourToList(t *testing.T) {
	d, notes := convertFixture(t, "heimdall-export.json", ConvertFromHeimdall)
	for _, name := range []string{"Media", "Infrastructure", "Network"} {
		if c := folderNamed(t, d, name).Color; c != "" {
			t.Errorf("%s: Colour %q, want none", name, c)
		}
	}
	for _, n := range notes {
		if strings.HasPrefix(n, b14bCantRead) && strings.Contains(n, "folder") {
			t.Errorf("an export lists a folder colour: %s", n)
		}
	}
}
