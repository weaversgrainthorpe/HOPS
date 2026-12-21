package converters

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Review 3.6c list r15. Every converter note says how much it matters and what to do next, or "Nothing to do." (R15-1,
// R29 5–7); the icon lines name only the kinds there are, in the api's words (R15-2); the status-check and colour advice
// give the one click path (R15-3); the size refusals say no "entries" and count in the one number style (R15-4).

const (
	r16Top          = "open the dashboard, click the pencil in the top bar, then "
	r16StatusAdvice = "Each tile's status check is On or Off as it was there, and HOPS checks the tile's own address. " +
		"To change one: " + r16Top + "the tile's pencil, and use Status check."
	r16ColourAdvice = "To set one: " + r16Top + "the tile's pencil, and use Colour."
	r16ThemeAdvice  = "To choose a HOPS theme in this browser: click Theme settings (the sun, moon or half-and-half button in the top bar), choose a Theme preset, and click Save; each browser keeps its own choice."
	r16TileGot      = "got the plain icon, or one matched by its name when Auto-match icons is ticked"
	r16TileClicks   = "To choose another: " + r16Top + "the tile's pencil, and click Edit icon."
	r16FolderClicks = "To choose one: " + r16Top + "the folder's pencil, and click Choose an icon."
	r16BothClicks   = "To choose one: " + r16Top + "the tile's pencil and click Edit icon, or the folder's pencil and click Choose an icon."
	r16OpensClicks  = " To change how one opens: " + r16Top + "the tile's pencil."
)

// R15-3: the status-check and colour advice give the one click path.
func TestStatusAndColourAdviceGiveTheClickPath(t *testing.T) {
	_, notes := convertFixture(t, "dashy-leftout.yml", ConvertFromDashy)
	for _, c := range []struct{ prefix, want string }{
		{"Not brought in: status check settings on", `Not brought in: status check settings on 1 tile: "Checked". ` + r16StatusAdvice},
	} {
		if got := noteWith(t, notes, c.prefix); got != c.want {
			t.Errorf("dashy-leftout.yml:\n got %q\nwant %q", got, c.want)
		}
	}
	// A colour HOPS can't read (Dashy's own example, a see-through #rrggbbaa) gives the click path (b14b).
	_, upstream := convertFixture(t, "dashy-upstream.yml", ConvertFromDashy)
	if got, want := noteWith(t, upstream, "Not brought in: colours HOPS can't read"), `Not brought in: colours HOPS can't read on 1 tile: "Sponsor". `+r16ColourAdvice; got != want {
		t.Errorf("dashy-upstream.yml:\n got %q\nwant %q", got, want)
	}
	_, notes = convertFixture(t, "homer-leftout.yml", ConvertFromHomer)
	for _, n := range notes {
		if strings.Contains(n, "dialog in edit mode") {
			t.Errorf("a note still says \"the tile's dialog in edit mode\": %s", n)
		}
	}
}

// R15-4: a file over the import's size limits is refused in plain words, counted in the one number style, never
// "entries".
func TestSizeRefusalsSayNoEntries(t *testing.T) {
	values := "[" + strings.Repeat("1,", MaxImportNodes) + "1]" // 250,001 values in one list
	err := CheckImportLimits([]byte(values))
	if !errors.Is(err, ErrImportTooLarge) {
		t.Fatalf("want refused, got %v", err)
	}
	t.Logf("IMPORT refusal (JSON, 250,001 values): %s", err)
	if want := "the file is more than HOPS can import: it holds more than 250,000 settings and values"; err.Error() != want {
		t.Errorf("JSON:\n got %q\nwant %q", err.Error(), want)
	}

	var y strings.Builder
	y.WriteString("a: &a [")
	y.WriteString(strings.Repeat("1, ", 999) + "1]\nb: [")
	y.WriteString(strings.Repeat("*a, ", 299) + "*a]\n")
	err = CheckImportLimits([]byte(y.String()))
	if !errors.Is(err, ErrImportTooLarge) {
		t.Fatalf("want refused, got %v", err)
	}
	t.Logf("IMPORT refusal (YAML, aliases): %s", err)
	if want := "the file is more than HOPS can import: it holds more than 250,000 settings and values once its repeated parts (YAML aliases) are written out"; err.Error() != want {
		t.Errorf("YAML:\n got %q\nwant %q", err.Error(), want)
	}
}

// R15-4: no error text the converters write says entry or entries.
func TestNoConverterErrorSaysEntry(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	bad := regexp.MustCompile(`\bentr(y|ies)\b`)
	errText := regexp.MustCompile(`(Errorf|errors\.New|FormatError\{)\(?.*"`)
	read := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		read++
		for i, line := range strings.Split(string(data), "\n") {
			code := strings.TrimSpace(line)
			if strings.HasPrefix(code, "//") || !errText.MatchString(code) {
				continue
			}
			for _, lit := range regexp.MustCompile(`"(?:[^"\\]|\\.)*"`).FindAllString(code, -1) {
				if bad.MatchString(lit) {
					t.Errorf("%s:%d: an error text says entry: %s", f, i+1, code)
				}
			}
		}
	}
	t.Logf("read %d converter files", read)
	if read < 8 {
		t.Errorf("read only %d files", read)
	}
}

// R15-2: an icon line names only the kinds there are, "the icon … it" for one and "icons … them" for several, and ends
// with the api's sentence for those kinds (store.IconsNow), the tiles' Auto-match clause kept.
func TestIconLinesNameOnlyTheKindsThereAre(t *testing.T) {
	dashy := func(sections string) []string {
		t.Helper()
		_, notes, err := ConvertFromDashy([]byte("pageInfo: {title: Icons}\nsections:\n" + sections))
		if err != nil {
			t.Fatal(err)
		}
		return texts(notes)
	}
	cases := []struct{ name, sections, prefix, want string }{
		{"one tile, emoji", `  - name: A
    items:
      - {title: Rocket, url: "https://b.example", icon: "🚀"}
`, "Not brought in: the icon", `Not brought in: the icon for 1 tile, because HOPS can't draw it (an emoji): "Rocket". The tile ` + r16TileGot + ". " + r16TileClicks},
		{"one folder, emoji", `  - name: Apps
    icon: "🚀"
    items:
      - {title: Fine, url: "https://b.example"}
`, "Not brought in: the icon", `Not brought in: the icon for 1 folder, because HOPS can't draw it (an emoji): "Apps". The folder now has no icon. ` + r16FolderClicks},
		{"a tile and a folder, emoji", `  - name: Apps
    icon: "🚀"
    items:
      - {title: Rocket, url: "https://b.example", icon: "🚀"}
`, "Not brought in: icons", `Not brought in: icons for 1 tile and 1 folder, because HOPS can't draw them (an emoji): "Rocket"; folders: "Apps". The tile ` + r16TileGot + ", and the folder has no icon. " + r16BothClicks},
		{"two tiles, emoji", `  - name: A
    items:
      - {title: Rocket, url: "https://b.example", icon: "🚀"}
      - {title: Moon, url: "https://c.example", icon: "🌙"}
`, "Not brought in: icons", `Not brought in: icons for 2 tiles, because HOPS can't draw them (an emoji): "Rocket", "Moon". Each tile ` + r16TileGot + ". " + r16TileClicks},

		{"one tile, Font Awesome", `  - name: A
    items:
      - {title: Grafana, url: "https://b.example", icon: "fab fa-zzunknown"}
`, "Font Awesome Pro", `Not brought in: the Font Awesome Pro or unknown icon for 1 tile: "Grafana" (fab fa-zzunknown). Font Awesome Free (built into HOPS) has no icon of that name. The tile ` + r16TileGot + ". " + r16TileClicks},
		{"one folder, Font Awesome", `  - name: Apps
    icon: "fas fa-zzunknown"
    items:
      - {title: Fine, url: "https://b.example"}
`, "Font Awesome Pro", `Not brought in: the Font Awesome Pro or unknown icon for 1 folder: "Apps" (fas fa-zzunknown). Font Awesome Free (built into HOPS) has no icon of that name. The folder now has no icon. ` + r16FolderClicks},
		{"a tile and a folder, Font Awesome", `  - name: Apps
    icon: "fas fa-zzunknown"
    items:
      - {title: Grafana, url: "https://b.example", icon: "fab fa-zzunknown"}
`, "Font Awesome Pro", `Not brought in: Font Awesome Pro or unknown icons for 1 tile and 1 folder: "Grafana" (fab fa-zzunknown); folders: "Apps" (fas fa-zzunknown). Font Awesome Free (built into HOPS) has no icons of those names. The tile ` + r16TileGot + ", and the folder has no icon. " + r16BothClicks},
		{"two tiles, Font Awesome", `  - name: A
    items:
      - {title: Grafana, url: "https://b.example", icon: "fab fa-zzunknown"}
      - {title: Loki, url: "https://c.example", icon: "fas fa-zzother"}
`, "Font Awesome Pro", `Not brought in: Font Awesome Pro or unknown icons for 2 tiles: "Grafana" (fab fa-zzunknown), "Loki" (fas fa-zzother). Font Awesome Free (built into HOPS) has no icons of those names. Each tile ` + r16TileGot + ". " + r16TileClicks},

		{"one tile, Dashboard Icons", `  - name: A
    items:
      - {title: Odd, url: "https://b.example", icon: "hl-zzunknown"}
`, "Dashboard Icons", `Not brought in: the icon for 1 tile, because HOPS's built-in icons (Dashboard Icons) have no icon called that: "Odd" (hl-zzunknown). The tile ` + r16TileGot + ". " + r16TileClicks},
		{"one folder, Dashboard Icons", `  - name: Apps
    icon: "hl-zzunknown"
    items:
      - {title: Fine, url: "https://b.example"}
`, "Dashboard Icons", `Not brought in: the icon for 1 folder, because HOPS's built-in icons (Dashboard Icons) have no icon called that: "Apps" (hl-zzunknown). The folder now has no icon. ` + r16FolderClicks},
		{"a tile and a folder, Dashboard Icons", `  - name: Apps
    icon: "hl-zzunknown"
    items:
      - {title: Odd, url: "https://b.example", icon: "hl-zzother"}
`, "Dashboard Icons", `Not brought in: icons for 1 tile and 1 folder, because HOPS's built-in icons (Dashboard Icons) have no icons by those names: "Odd" (hl-zzother); folders: "Apps" (hl-zzunknown). The tile ` + r16TileGot + ", and the folder has no icon. " + r16BothClicks},
		{"two tiles, Dashboard Icons", `  - name: A
    items:
      - {title: Odd, url: "https://b.example", icon: "hl-zzunknown"}
      - {title: Odder, url: "https://c.example", icon: "hl-zzother"}
`, "Dashboard Icons", `Not brought in: icons for 2 tiles, because HOPS's built-in icons (Dashboard Icons) have no icons by those names: "Odd" (hl-zzunknown), "Odder" (hl-zzother). Each tile ` + r16TileGot + ". " + r16TileClicks},
	}
	for _, c := range cases {
		got := noteWith(t, dashy(c.sections), c.prefix)
		t.Logf("IMPORT note (Dashy, %s): %s", c.name, got)
		if got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

// R15-1: each converter note over its fixture, exact: what it left out, how much it matters, and what to do next, or
// "Nothing to do.".
func TestConverterNotesSayWhatNextOverTheirFixtures(t *testing.T) {
	cases := []struct {
		file   string
		conv   func([]byte) ([]byte, []Note, error)
		prefix string
		want   string
	}{
		{"dashy-sample.yml", ConvertFromDashy, "solid style",
			`2 icons are shown in Font Awesome's solid style, because its regular style isn't in Font Awesome Free: "Docs", "Support". Nothing to do.`},
		{"dashy-upstream.yml", ConvertFromDashy, "solid style",
			`1 icon is shown in Font Awesome's solid style, because its regular style isn't in Font Awesome Free: "Docs". Nothing to do.`},
		{"homer-homelab.yml", ConvertFromHomer, "smart cards",
			`Not brought in: smart cards (Homer's live information) on 1 tile: "Grafana". HOPS shows no live information on a tile, so each is a plain link. Nothing to do.`},
		{"homer-leftout.yml", ConvertFromHomer, "search keywords",
			`Not brought in: search keywords on 1 tile: "Keyworded". HOPS's search has no keywords. Nothing to do.`},
		{"dashy-leftout.yml", ConvertFromDashy, "keyboard shortcuts",
			`Not brought in: keyboard shortcuts on 1 tile: "Coloured". HOPS has no keyboard shortcut for a tile. Nothing to do.`},
		{"dashy-leftout.yml", ConvertFromDashy, "display settings",
			`Not brought in: display settings on 1 folder: "Apps". The folder takes HOPS's own look. To change it: ` + r16Top + "the folder's pencil."},
		{"heimdall-leftout.json", ConvertFromHeimdall, "colours HOPS can't read",
			`Not brought in: colours HOPS can't read on 1 app: "Odd colour". ` + r16ColourAdvice},
		{"dashy-leftout.yml", ConvertFromDashy, "folder settings HOPS doesn't know",
			`Not brought in: folder settings HOPS doesn't know: "collapsedByDefault" ("Apps"). Nothing to do.`},
		{"dashy-leftout.yml", ConvertFromDashy, "tile settings HOPS doesn't know",
			`Not brought in: tile settings HOPS doesn't know: "provider" ("Provided"). Nothing to do.`},
		{"heimdall-leftout.json", ConvertFromHeimdall, "app settings HOPS doesn't know",
			`Not brought in: app settings HOPS doesn't know: "weather" ("Odd colour"). Nothing to do.`},
		{"heimdall-leftout.json", ConvertFromHeimdall, "descriptions on",
			`Not brought in: descriptions on 1 app, because each also had an app description, which HOPS used: "Two descriptions". To use the other one instead: ` + r16Top + "the tile's pencil, and change Description."},
		{"homer-upstream.yml", ConvertFromHomer, "message settings",
			`Not brought in: Homer's message settings "icon", "style" (a HOPS note has its own look). Nothing to do.`},
		{"dashy-upstream.yml", ConvertFromDashy, "Dashy widgets",
			`Not brought in: Dashy widgets, which HOPS doesn't have, in these sections (a section with only widgets was not imported): "Support Dashy", "Latest Updates". Nothing to do.`},
		{"homer-homelab.yml", ConvertFromHomer, "Homer's logo",
			`Not brought in: Homer's logo (a file on the old dashboard's own server, which HOPS can't fetch). Nothing to do.`},
		// A header link takes the tiles' address rule (Task 5.A6b): homer-secrets.yml's ftp:// link is now a tile.
		{"homer-messy.yml", ConvertFromHomer, "header links",
			`Not brought in: Homer's header links that can't be tiles: "Bad link": its address "javascript:void(0)" isn't one HOPS can open (a web address, or one starting ssh://, ftp:// or mailto:). To add one, make a tile in edit mode and give it an address HOPS can open.`},
		{"homer-leftout.yml", ConvertFromHomer, "opened another way",
			`These tiles opened another way in Homer and now open in a new tab: "Parent" (_parent).` + r16OpensClicks},
		{"dashy-homelab.yml", ConvertFromDashy, "opened another way",
			`These tiles opened another way in Dashy and now open in a new tab: "Router" (modal), "Home Assistant" (workspace).` + r16OpensClicks},
		{"dashy-leftout.yml", ConvertFromDashy, "Dashy's app settings",
			`Not brought in: Dashy's app settings (theme, "someNewSetting"), footer, logo (a HOPS dashboard has no logo; a tab, folder or tile can have an icon) and the settings "extraTop". ` + r16ThemeAdvice},
	}
	for _, c := range cases {
		_, notes := convertFixture(t, c.file, c.conv)
		got := noteWith(t, notes, c.prefix)
		t.Logf("IMPORT note (%s, exact): %s", c.file, got)
		if got != c.want {
			t.Errorf("%s (%s):\n got %q\nwant %q", c.file, c.prefix, got, c.want)
		}
	}
}
