package converters

import (
	"os"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/models"
)

// Task 151: things found importing the big sample files.

// tileNames is every tile's name on the dashboard, folder by folder.
func tileNames(d models.Dashboard) []string {
	var out []string
	for _, g := range d.Tabs[0].Groups {
		for _, e := range g.Entries {
			out = append(out, e.Name)
		}
	}
	return out
}

// everyAddressOpens fails when a tile has an address the save checks refuse, or a link tile has none.
func everyAddressOpens(t *testing.T, d models.Dashboard) {
	t.Helper()
	for _, g := range d.Tabs[0].Groups {
		for _, e := range g.Entries {
			if e.Type == "note" {
				continue
			}
			if !configdoc.ValidTileURL(e.URL) {
				t.Errorf("tile %q kept the address %q, which HOPS can't open", e.Name, e.URL)
			}
		}
	}
}

func TestTileAddressProblem(t *testing.T) {
	for in, want := range map[string]string{
		"https://a.example":        "",
		"ssh://admin@198.51.100.5": "",
		"/relative/path":           "",
		"":                         "it has no address",
		"  ":                       "it has no address",
		"ssh admin@198.51.100.5":   `its address "ssh admin@198.51.100.5" isn't one HOPS can open (a web address, or one starting ssh://, ftp:// or mailto:)`,
		"javascript:alert(1)":      `its address "javascript:alert(1)" isn't one HOPS can open`,
	} {
		got := TileAddressProblem(in)
		if (want == "") != (got == "") || !strings.HasPrefix(got, want) {
			t.Errorf("TileAddressProblem(%q) = %q, want %q", in, got, want)
		}
	}
	// A long address is cut in the line, never repeated whole.
	if got := TileAddressProblem("bad " + strings.Repeat("x", 500)); len(got) > 200 || !strings.Contains(got, "…") {
		t.Errorf("long address shown as %q", got)
	}
}

// One item whose address HOPS can't open is left out on its own and listed; the rest comes in.
func TestBadAddressLeftOutHomer(t *testing.T) {
	d, notes := convertFixture(t, "homer-bad-address.yml", ConvertFromHomer)
	if got := strings.Join(tileNames(d), ","); got != "Good one,Good two,Good three" {
		t.Errorf("tiles %s", got)
	}
	everyAddressOpens(t, d)
	notesContain(t, notes,
		`Not brought in: 4 items with no address a tile can open: "Copy SSH command": its address "ssh admin@198.51.100.5" isn't one HOPS can open`,
		// Fix round 1: a folder emptied by left-out items isn't made, and says so.
		"No folder was made for 1 folder, because every item in it was left out: \"Dead\".",
		// Ruling: an item with no address (Homer's Weather card) is left out and listed, as Dashy and
		// Heimdall items and header links are, never a tile that opens nothing.
		`"Weather": it has no address`,
		`"Script": its address "javascript:alert(1)" isn't one HOPS can open`)
	// Its other fields aren't listed as well: the whole item is.
	neverShown(t, notes, "smart cards")
	if len(d.Tabs[0].Groups) != 1 {
		t.Errorf("want only the Apps folder, got %d folders", len(d.Tabs[0].Groups))
	}
	// Each tile is in order, with no gap.
	for i, e := range folderNamed(t, d, "Apps").Entries {
		if e.Order != i {
			t.Errorf("%s: order %d, want %d", e.Name, e.Order, i)
		}
	}
}

func TestBadAddressLeftOutDashy(t *testing.T) {
	d, notes := convertFixture(t, "dashy-bad-address.yml", ConvertFromDashy)
	if got := strings.Join(tileNames(d), ","); got != "GitHub,Wikipedia,Grouped,Sub good" {
		t.Errorf("tiles %s", got)
	}
	everyAddressOpens(t, d)
	notesContain(t, notes,
		`Not brought in: 6 items with no address a tile can open: "Copy SSH command": its address "ssh admin@198.51.100.5" isn't one HOPS can open`,
		`"No address": it has no address`,
		`"Sub bad": its address "data:text/html,hello" isn't one HOPS can open`,
		`"docker-01": its address "ssh docker-01"`,
		// Fix round 1 (M3): a folder emptied by left-out items isn't made, and says so.
		"No folder was made for 2 folders, because every item in each was left out: \"Docker hosts\", \"All bad\".")
	var folders []string
	for _, g := range d.Tabs[0].Groups {
		folders = append(folders, g.Name)
	}
	if got := strings.Join(folders, ","); got != "Public sites,Grouped" {
		t.Errorf("folders %s", got)
	}
	// A left-out item is listed once, for its address: not also for its tags or its target.
	neverShown(t, notes, "tags", "clipboard")
}

func TestBadAddressLeftOutHeimdallExport(t *testing.T) {
	d, notes := convertFixture(t, "heimdall-bad-address.json", ConvertFromHeimdall)
	if got := strings.Join(tileNames(d), ","); got != "Good one,Good two" {
		t.Errorf("tiles %s", got)
	}
	everyAddressOpens(t, d)
	notesContain(t, notes,
		`Not brought in: 2 apps with no address a tile can open: "Copy SSH command": its address "ssh admin@198.51.100.5" isn't one HOPS can open`,
		`"Blank": it has no address`)
}

// heimdallFromSQL builds app.sqlite from a testdata SQL file.
func heimdallFromSQL(t *testing.T, name string) []byte {
	t.Helper()
	sql, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return emptyDatabase(t, string(sql))
}

func TestBadAddressLeftOutHeimdallDatabase(t *testing.T) {
	heimdallTempDir = t.TempDir()
	defer func() { heimdallTempDir = "" }()
	d, notes := convertFixtureBytes(t, heimdallFromSQL(t, "heimdall-bad-address.sql"), ConvertFromHeimdallSQLite)
	if got := strings.Join(tileNames(d), ","); got != "Good one,Good two,Secret" {
		t.Errorf("tiles %s", got)
	}
	everyAddressOpens(t, d)
	notesContain(t, notes,
		`Not brought in: 3 apps with no address a tile can open: "Copy SSH command": its address "ssh admin@198.51.100.5" isn't one HOPS can open`,
		`"Script": its address "javascript:alert(1)"`, `"Phantom app": its address "ssh phantom"`)
}

// Every unusable item: nothing left to import is said plainly, with each item's reason.
func TestEveryAddressBadIsPlainEmpty(t *testing.T) {
	_, _, err := ConvertFromDashy([]byte("sections:\n  - name: A\n    items:\n      - title: Copy\n        url: ssh admin@host\n"))
	var fe *FormatError
	if !asFormatError(err, &fe) || fe.Problem != ProblemEmpty ||
		!strings.Contains(fe.Error(), "none of its items has an address a tile can open") || !strings.Contains(fe.Error(), `"Copy": its address "ssh admin@host"`) {
		t.Fatalf("got %v", err)
	}
}

func asFormatError(err error, fe **FormatError) bool {
	f, ok := err.(*FormatError)
	*fe = f
	return ok
}

// Each lost icon is named with its real reason: a Dashboard Icons name HOPS's set doesn't have is
// said so, never "emoji, favicon or a file on the old server".
func TestIconLossReasons(t *testing.T) {
	_, notes, err := ConvertFromDashy([]byte(`pageInfo: {title: Icons}
sections:
  - name: A
    items:
      - {title: Missing, url: "https://a.example", icon: hl-no-such-icon-anywhere}
      - {title: Rocket, url: "https://b.example", icon: "🚀"}
      - {title: Fav, url: "https://c.example", icon: favicon}
      - {title: Gen, url: "https://d.example", icon: generative}
      - {title: Local, url: "https://e.example", icon: lab-nas.png}
`))
	if err != nil {
		t.Fatal(err)
	}
	notesContain(t, notes,
		"Not brought in: icons for 1 tile or folder, because HOPS's built-in icons (Dashboard Icons) have no icon called that: \"Missing\" (hl-no-such-icon-anywhere).",
		`Not brought in: icons for 4 tiles, because HOPS can't draw them (an emoji, a "favicon" the old dashboard fetched from the site, a "generative" picture the old dashboard made up or an icon stored on the old dashboard's own server): "Rocket", "Fav", "Gen", "Local".`)
	// Only the reasons that apply are named.
	_, notes, _ = ConvertFromDashy([]byte("sections:\n  - name: A\n    items:\n      - {title: Rocket, url: \"https://b.example\", icon: \"🚀\"}\n"))
	notesContain(t, notes, `because HOPS can't draw them (an emoji): "Rocket".`)
	neverShown(t, notes, "favicon", "built-in icons")
}

// A Heimdall export can't say which apps were also on the home dashboard: said once, only when the
// file has tags.
func TestHeimdallExportHomeAndTagLine(t *testing.T) {
	const line = "A Heimdall export doesn't say which apps were also on Heimdall's home dashboard"
	_, notes := convertFixture(t, "heimdall-bad-address.json", ConvertFromHeimdall)
	notesContain(t, notes, line, "import Heimdall's database, app.sqlite")
	_, notes, err := ConvertFromHeimdall([]byte(`[{"title":"A","url":"https://a.example","pinned":1,"tags":[]}]`))
	if err != nil {
		t.Fatal(err)
	}
	neverShown(t, notes, line)
	// The database says it, so never there.
	heimdallTempDir = t.TempDir()
	defer func() { heimdallTempDir = "" }()
	_, notes = convertFixtureBytes(t, heimdallFromSQL(t, "heimdall-bad-address.sql"), ConvertFromHeimdallSQLite)
	neverShown(t, notes, line)
}

// The database's tag colours are the tag folders' colours; a tag hidden from the tag bar is listed
// (ruling: HOPS has no "folder kept off the bar", so it shows like any other folder, and says so).
func TestHeimdallTagColourAndHiddenTag(t *testing.T) {
	heimdallTempDir = t.TempDir()
	defer func() { heimdallTempDir = "" }()
	d, notes := convertFixtureBytes(t, heimdallFromSQL(t, "heimdall-bad-address.sql"), ConvertFromHeimdallSQLite)
	if c := folderNamed(t, d, "Apps").Color; c != "#2a9d8f" {
		t.Errorf("Apps colour %q", c)
	}
	if c := folderNamed(t, d, "Hidden").Color; c != "#e76f51" {
		t.Errorf("Hidden colour %q", c)
	}
	if c := folderNamed(t, d, "Home").Color; c != "" {
		t.Errorf("Home has a colour %q (it is no tag)", c)
	}
	// Fix round 1 (M6): words that fit both of Heimdall's modes (tags as tags, or as folders).
	const line = "Not brought in: that 1 tag wasn't shown on Heimdall's home dashboard or tag list: \"Hidden\". HOPS shows each tag's folder like any other"
	notesContain(t, notes, line)
	// A hidden tag with no apps, or whose apps were all left out, is no folder: nothing about it is lost.
	neverShown(t, notes, "Unused hidden")
	for _, n := range notes {
		if strings.HasPrefix(n, "Not brought in: that ") && strings.Contains(n, "Phantom") {
			t.Errorf("a hidden tag with no folder is listed: %s", n)
		}
	}
	for _, g := range d.Tabs[0].Groups {
		if g.Name == "Phantom" {
			t.Error("Phantom has a folder")
		}
	}
}

// Task 166 (K3): a refused address is quoted without its password or key.
func TestTileAddressProblem_NeverQuotesASecret(t *testing.T) {
	got := TileAddressProblem("smb://user:pw3SECRET@nas.example.com/share?token=SECRET2")
	if strings.Contains(got, "SECRET") || !strings.Contains(got, "smb://nas.example.com/share") {
		t.Errorf("TileAddressProblem quoted a secret or lost the address: %q", got)
	}
}
