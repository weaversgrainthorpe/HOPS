package converters

import (
	"os"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/models"
)

// Task 3.9 b14b: a tile's colour from Homer and Dashy comes in as the HOPS tile's Colour, by the one rule Heimdall's
// tiles use (importColour): a colour a save takes (#rgb or #rrggbb, kept in lower case) is kept; one HOPS can't read
// is listed. Dashy's color is the tile's text colour: HOPS has none, so it is listed with words that say so.

const (
	b14bCantRead  = "Not brought in: colours HOPS can't read on "
	b14bTextWords = "HOPS picks each tile's text colour itself, so it reads well on the tile's colour. Nothing to do."
)

func TestDashyBackgroundColourIsTheTileColour(t *testing.T) {
	d, notes := convertFixtureBytes(t, []byte(`pageInfo:
  title: Colours
sections:
  - name: Apps
    items:
      - title: Blue
        url: https://blue.example.lan
        backgroundColor: '#1e90ff'
      - title: Shouty
        url: https://shouty.example.lan
        backgroundColor: ' #1E90FF '
      - title: Named
        url: https://named.example.lan
        backgroundColor: dodgerblue
      - title: Seethrough
        url: https://seethrough.example.lan
        backgroundColor: '#c30c844a'
      - title: Texty
        url: https://texty.example.lan
        color: '#ff0000'
`), ConvertFromDashy)
	apps := folderNamed(t, d, "Apps")
	for name, want := range map[string]string{"Blue": "#1e90ff", "Shouty": "#1e90ff", "Named": "", "Seethrough": "", "Texty": ""} {
		if got := tileNamed(t, apps, name).Color; got != want {
			t.Errorf("%s: Colour %q, want %q", name, got, want)
		}
	}
	if got, want := noteWith(t, notes, b14bCantRead), b14bCantRead+`2 tiles: "Named", "Seethrough". `+r16ColourAdvice; got != want {
		t.Errorf("\n got %q\nwant %q", got, want)
	}
	if got, want := noteWith(t, notes, "Not brought in: text colours"), `Not brought in: text colours on 1 tile: "Texty". `+b14bTextWords; got != want {
		t.Errorf("\n got %q\nwant %q", got, want)
	}
	neverShown(t, notes, `"Blue"`, `"Shouty"`, "dodgerblue", "#ff0000")
}

func TestHomerBackgroundIsTheTileColour(t *testing.T) {
	d, notes := convertFixtureBytes(t, []byte(`title: Colours
services:
  - name: Apps
    items:
      - name: Red
        url: https://red.example.lan
        background: "#ff0000"
      - name: Short
        url: https://short.example.lan
        background: "#F00"
      - name: Named
        url: https://named.example.lan
        background: red
      - name: Gradient
        url: https://gradient.example.lan
        background: "linear-gradient(90deg, #ff0000, #0000ff)"
`), ConvertFromHomer)
	apps := folderNamed(t, d, "Apps")
	for name, want := range map[string]string{"Red": "#ff0000", "Short": "#f00", "Named": "", "Gradient": ""} {
		if got := tileNamed(t, apps, name).Color; got != want {
			t.Errorf("%s: Colour %q, want %q", name, got, want)
		}
	}
	if got, want := noteWith(t, notes, b14bCantRead), b14bCantRead+`2 tiles: "Named", "Gradient". `+r16ColourAdvice; got != want {
		t.Errorf("\n got %q\nwant %q", got, want)
	}
	neverShown(t, notes, `"Red"`, `"Short"`, "background colours")
}

// Heimdall's tiles use the same rule: a colour a save would refuse ("#zzz") is listed, never stored; one written in
// capitals is kept in lower case.
func TestHeimdallTileColourIsCheckedAsASaveChecksIt(t *testing.T) {
	d, notes := convertFixtureBytes(t, []byte(`[
  {"id":1,"title":"Capitals","colour":"#ABCDEF","url":"https://caps.example.lan","pinned":1,"tags":[]},
  {"id":2,"title":"Not a colour","colour":"#zzz","url":"https://zzz.example.lan","pinned":1,"tags":[]},
  {"id":3,"title":"Named","colour":"red","url":"https://named.example.lan","pinned":1,"tags":[]}
]`), ConvertFromHeimdall)
	home := folderNamed(t, d, "Home")
	for name, want := range map[string]string{"Capitals": "#abcdef", "Not a colour": "", "Named": ""} {
		if got := tileNamed(t, home, name).Color; got != want {
			t.Errorf("%s: Colour %q, want %q", name, got, want)
		}
	}
	if got, want := noteWith(t, notes, b14bCantRead), b14bCantRead+`2 apps: "Not a colour", "Named". `+r16ColourAdvice; got != want {
		t.Errorf("\n got %q\nwant %q", got, want)
	}
}

// Heimdall's database is read by the same rule, and says so too (it used to drop such a colour without a word).
func TestHeimdallDatabaseColourHOPSCantReadIsListed(t *testing.T) {
	heimdallTempDir = t.TempDir()
	defer func() { heimdallTempDir = "" }()
	sql, err := os.ReadFile("testdata/heimdall-bad-address.sql")
	if err != nil {
		t.Fatal(err)
	}
	s := strings.Replace(string(sql), `'Good two', '#222222'`, `'Good two', 'red'`, 1)
	s = strings.Replace(s, `'Good one', '#222222'`, `'Good one', '#ABCDEF'`, 1)
	if s == string(sql) {
		t.Fatal("the fixture no longer has the rows this test changes")
	}
	d, notes := convertFixtureBytes(t, emptyDatabase(t, s), ConvertFromHeimdallSQLite)
	colours := map[string]string{}
	for _, g := range d.Tabs[0].Groups {
		for _, e := range g.Entries {
			colours[e.Name] = e.Color
		}
	}
	if c, ok := colours["Good two"]; !ok || c != "" {
		t.Errorf("Good two: Colour %q (there %v), want none", c, ok)
	}
	if c := colours["Good one"]; c != "#abcdef" {
		t.Errorf("Good one: Colour %q, want #abcdef", c)
	}
	if got, want := noteWith(t, notes, b14bCantRead), b14bCantRead+`1 app: "Good two". `+r16ColourAdvice; got != want {
		t.Errorf("\n got %q\nwant %q", got, want)
	}
}

// colourOf is the Colour of the tile named name, in any folder of d (found says whether there is one).
func colourOf(d models.Dashboard, name string) (colour string, found bool) {
	for _, g := range d.Tabs[0].Groups {
		for _, e := range g.Entries {
			if e.Name == name {
				return e.Color, true
			}
		}
	}
	return "", false
}
