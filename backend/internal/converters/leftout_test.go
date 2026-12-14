package converters

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Each *-leftout fixture holds one of each thing its dashboard has that HOPS doesn't bring in; every
// one is listed in plain words, naming the tiles (or folders, or apps) that had it, so an import
// never drops anything silently. What can be brought in (folder icons, a closed section, grouped
// links) is brought in, and not listed.

// noteWith is the one note that contains prefix, failing when there isn't exactly one.
func noteWith[T noteLines](t *testing.T, ns T, prefix string) string {
	t.Helper()
	notes := linesOf(ns)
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

// neverShown fails when a note names any of never (a value, or a field that holds nothing to bring).
func neverShown[T noteLines](t *testing.T, ns T, never ...string) {
	t.Helper()
	notes := linesOf(ns)
	all := strings.Join(notes, "\n")
	for _, n := range never {
		if strings.Contains(all, n) {
			t.Errorf("notes name %q:\n%s", n, all)
		}
	}
}

func TestHomerLeftOutIsListed(t *testing.T) {
	d, notes := convertFixture(t, "homer-leftout.yml", ConvertFromHomer)
	if n := noteWith(t, notes, "Not brought in: tags on 1 tile"); !strings.Contains(n, "Tagged") || !strings.Contains(n, "HOPS has no tags") {
		t.Errorf("tags: %s", n)
	}
	// A smart card's own settings (endpoint, apikey) are part of the one smart-cards line.
	if n := noteWith(t, notes, "Not brought in: smart cards"); !strings.Contains(n, `on 1 tile: "Smart".`) {
		t.Errorf("smart cards: %s", n)
	}
	noteWith(t, notes, `Not brought in: search keywords on 1 tile: "Keyworded".`)
	// Its background is the tile's Colour (b14b), so it isn't listed.
	if c, ok := colourOf(d, "Keyworded"); !ok || c != "#123456" {
		t.Errorf("Keyworded: Colour %q (found %v), want #123456", c, ok)
	}
	neverShown(t, notes, "background colours", "colours HOPS can't read")
	noteWith(t, notes, `Not brought in: folder settings HOPS doesn't know: "class" ("Apps").`)
	noteWith(t, notes, `opened another way in Homer and now open in a new tab: "Parent" (_parent).`)
	// Folder icons: drawn ones are carried over; one on the old server is listed, with the folder.
	if n := noteWith(t, notes, "Not brought in: the icon for 1 folder"); !strings.Contains(n, `server): "Apps".`) || !strings.Contains(n, "folder's pencil") {
		t.Errorf("folder icon: %s", n)
	}
	if g := folderNamed(t, d, "Drawn"); g.Icon != "mdi:server" || g.IconURL != "" {
		t.Errorf("Drawn folder icon: %q %q", g.Icon, g.IconURL)
	}
	if g := folderNamed(t, d, "Logo first"); g.IconURL != "https://logo.example.lan/folder.svg" || g.Icon != "" {
		t.Errorf("Logo first folder icon: %q %q", g.Icon, g.IconURL)
	}
	if g := folderNamed(t, d, "Apps"); g.Icon != "" || g.IconURL != "" {
		t.Errorf("Apps folder kept an icon HOPS can't draw: %q %q", g.Icon, g.IconURL)
	}
	page := noteWith(t, notes, "Not brought in: Homer's ")
	// The theme step is HOPS's one wording for the Theme settings button (review 3.6c list r2, N4: tenet 12).
	for _, want := range []string{"theme and colours", "footer", "logo (a file on the old dashboard's own server", "number of columns", `the settings "connectivityCheck"`, store.ChooseThemePreset} {
		if !strings.Contains(page, want) {
			t.Errorf("page note lacks %q: %s", want, page)
		}
	}
	// The header links, the message and the subtitle are brought in (Task 144).
	for _, never := range []string{"header links", "message", "subtitle"} {
		if strings.Contains(page, never) {
			t.Errorf("page note still lists %q: %s", never, page)
		}
	}
	tileNamed(t, folderNamed(t, d, "Links"), "Wiki")
	if n := tileNamed(t, folderNamed(t, d, "Message"), "Hello"); n.Type != "note" || n.Description != "Home" {
		t.Errorf("message note: %+v", n)
	}
	// Colours, the theme and the stylesheet are said once; the logo and the page icon once.
	if strings.Count(page, "theme and colours") != 1 || strings.Count(page, "logo") != 1 {
		t.Errorf("said more than once: %s", page)
	}
	neverShown(t, notes, "secret-homer-key", `"apikey"`, `"endpoint"`, `"stylesheet"`, `"icon"`)
}

func TestDashyLeftOutIsListed(t *testing.T) {
	d, notes := convertFixture(t, "dashy-leftout.yml", ConvertFromDashy)
	// The sub-item One's tag is listed too: sub-items are checked like any tile.
	noteWith(t, notes, `Not brought in: tags on 2 tiles: "Tagged", "One". HOPS has no tags. To keep`)
	// statusCheck itself is brought in (b14); the check's own address and headers aren't.
	if n := noteWith(t, notes, `Not brought in: status check settings on 1 tile: "Checked".`); !strings.Contains(n, "Status check") {
		t.Errorf("status checks: %s", n)
	}
	// Its backgroundColor is the tile's Colour (b14b); its color was the text colour, which HOPS doesn't have.
	if c, ok := colourOf(d, "Coloured"); !ok || c != "#00ff00" {
		t.Errorf("Coloured: Colour %q (found %v), want #00ff00", c, ok)
	}
	noteWith(t, notes, `Not brought in: text colours on 1 tile: "Coloured". HOPS picks each tile's text colour itself, so it reads well on the tile's colour. Nothing to do.`)
	neverShown(t, notes, "colours HOPS can't read")
	noteWith(t, notes, `Not brought in: keyboard shortcuts on 1 tile: "Coloured".`)
	noteWith(t, notes, `Not brought in: tile settings HOPS doesn't know: "provider" ("Provided").`)
	noteWith(t, notes, "Not brought in: the icon for 1 folder")
	noteWith(t, notes, `Not brought in: display settings on 1 folder: "Apps".`)
	noteWith(t, notes, `Not brought in: folder settings HOPS doesn't know: "collapsedByDefault" ("Apps").`)
	page := noteWith(t, notes, "Not brought in: Dashy's ")
	for _, want := range []string{`app settings (theme, "someNewSetting")`, "footer", "logo (a HOPS dashboard has no logo", `the settings "extraTop"`, store.ChooseThemePreset} {
		if !strings.Contains(page, want) {
			t.Errorf("page note lacks %q: %s", want, page)
		}
	}
	// Dashy's own ids and a closed section are nothing lost; a value is never shown.
	neverShown(t, notes, `"id"`, "0_apps", "secret-dashy-token", "Bearer", "Closed", "grouped links", "header links", "page description")
	if n := tileNamed(t, folderNamed(t, d, "Subtitle"), "Everything"); n.Type != "note" {
		t.Errorf("page description note: %+v", n)
	}
	if e := tileNamed(t, folderNamed(t, d, "Links"), "Docs"); e.URL != "https://docs.example.lan" {
		t.Errorf("Docs link: %+v", e)
	}

	// Brought in: a folder icon HOPS can draw, a closed section.
	closed := folderNamed(t, d, "Closed")
	if closed.Icon != "mdi:lan" || !closed.Collapsed {
		t.Errorf("Closed: icon %q, collapsed %v", closed.Icon, closed.Collapsed)
	}
	// Grouped links: a folder of their own (with the item's icon), after their section; no
	// empty-address tile for the group.
	apps := folderNamed(t, d, "Apps")
	for _, e := range apps.Entries {
		if e.Name == "Grouped" || e.URL == "" {
			t.Errorf("Apps kept a tile with no address: %+v", e)
		}
	}
	grouped := folderNamed(t, d, "Grouped")
	if grouped.Icon != "mdi:link" || len(grouped.Entries) != 2 {
		t.Fatalf("Grouped folder: %+v", grouped)
	}
	if e := tileNamed(t, grouped, "One"); e.URL != "https://one.example.lan" || e.OpenMode != "newtab" {
		t.Errorf("One: %+v", e)
	}
	if e := tileNamed(t, grouped, "Two"); e.OpenMode != "sametab" {
		t.Errorf("Two: %+v", e)
	}
	order := map[string]int{}
	for i, g := range d.Tabs[0].Groups {
		order[g.Name] = i
		if g.Order != i {
			t.Errorf("folder %q order %d at %d", g.Name, g.Order, i)
		}
	}
	if !(order["Apps"] < order["Grouped"] && order["Grouped"] < order["Closed"]) {
		t.Errorf("folder order %v", order)
	}
}

// An item with an address AND sub-items keeps its tile, and its sub-items get a folder.
func TestDashySubItemsWithAddress(t *testing.T) {
	data := "sections:\n  - name: S\n    items:\n      - title: Both\n        url: https://both.example.lan\n        subItems:\n          - title: In\n            url: https://in.example.lan\n            subItems:\n              - title: Deep\n                url: https://deep.example.lan\n"
	_, notes, err := ConvertFromDashy([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	d, _ := convertFixtureBytes(t, []byte(data), ConvertFromDashy)
	tileNamed(t, folderNamed(t, d, "S"), "Both")
	tileNamed(t, folderNamed(t, d, "Both"), "In")
	noteWith(t, notes, `Not brought in: grouped links inside grouped links on 1 tile: "In".`)
}

func TestHeimdallLeftOutIsListed(t *testing.T) {
	d, notes := convertFixture(t, "heimdall-leftout.json", ConvertFromHeimdall)
	// An icon uploaded to Heimdall is a file beside it: named, with why.
	if n := noteWith(t, notes, "Not brought in: icons uploaded to Heimdall for 2 apps"); !strings.Contains(n, `"Iconed", "Enhanced"`) || !strings.Contains(n, "click Edit icon") {
		t.Errorf("icons: %s", n)
	}
	if n := noteWith(t, notes, "Not brought in: enhanced app settings"); !strings.Contains(n, `on 1 app: "Enhanced".`) || !strings.Contains(n, "API keys") {
		t.Errorf("enhanced: %s", n)
	}
	// Not pinned is a folder of its own now, never a lost setting.
	tileNamed(t, folderNamed(t, d, "Not pinned in Heimdall"), "Unpinned")
	neverShown(t, notes, "not pinned", "Unpinned")
	noteWith(t, notes, `Not brought in: colours HOPS can't read on 1 app: "Odd colour".`)
	noteWith(t, notes, `Not brought in: app settings HOPS doesn't know: "weather" ("Odd colour").`)
	noteWith(t, notes, "Not brought in: descriptions on 1 app, because each also had an app description, which HOPS used: \"Two descriptions\".")
	// Heimdall's bookkeeping (ids, timestamps, order) is nothing lost; a value is never shown.
	neverShown(t, notes, "created_at", `"id"`, "user_id", "not-a-real-key", "sunny", "My own words")
}

// A file with nothing left out has no "Not brought in" notes (no false alarms).
func TestNothingLeftOutNoNotes(t *testing.T) {
	homer := "title: Home\nservices:\n  - name: Apps\n    icon: mdi-apps\n    items:\n      - name: A\n        url: https://a.example.lan\n        icon: mdi:home\n"
	dashy := "pageInfo:\n  title: Home\nsections:\n  - name: Apps\n    id: 0_apps\n    displayData:\n      collapsed: true\n    items:\n      - title: A\n        id: 0_a\n        url: https://a.example.lan\n        icon: mdi-home\n"
	for name, c := range map[string]struct {
		data string
		conv func([]byte) ([]byte, []Note, error)
	}{"homer": {homer, ConvertFromHomer}, "dashy": {dashy, ConvertFromDashy}} {
		_, notes, err := c.conv([]byte(c.data))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(notes) != 0 {
			t.Errorf("%s: notes %q", name, texts(notes))
		}
	}
}
