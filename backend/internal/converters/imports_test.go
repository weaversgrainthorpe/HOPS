package converters

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/models"
)

// The sample files in testdata/ are Homer's and Dashy's own published example configs, a
// homelab-style config for each written in the forms their users actually have, and a Heimdall
// export in the shape Heimdall's own API produces.

func convertFixture(t *testing.T, name string, conv func([]byte) ([]byte, []Note, error)) (models.Dashboard, []string) {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return convertFixtureBytes(t, data, conv)
}

// convertFixtureNotes is convertFixture with the notes as the converter gave them.
func convertFixtureNotes(t *testing.T, name string, conv func([]byte) ([]byte, []Note, error)) (models.Dashboard, []Note) {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	out, notes, err := conv(data)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var cfg struct {
		Dashboards []models.Dashboard `json:"dashboards"`
	}
	if err := json.Unmarshal(out, &cfg); err != nil || len(cfg.Dashboards) != 1 {
		t.Fatalf("%s: %v %+v", name, err, cfg.Dashboards)
	}
	return cfg.Dashboards[0], notes
}

// convertFixtureBytes converts data as convertFixture does.
func convertFixtureBytes(t *testing.T, data []byte, conv func([]byte) ([]byte, []Note, error)) (models.Dashboard, []string) {
	t.Helper()
	name := "data"
	out, notes, err := conv(data)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var cfg struct {
		Dashboards []models.Dashboard `json:"dashboards"`
	}
	if err := json.Unmarshal(out, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Dashboards) != 1 || len(cfg.Dashboards[0].Tabs) != 1 {
		t.Fatalf("%s: want 1 dashboard with 1 tab, got %+v", name, cfg.Dashboards)
	}
	return cfg.Dashboards[0], texts(notes)
}

func folderNamed(t *testing.T, d models.Dashboard, name string) models.Group {
	t.Helper()
	for _, g := range d.Tabs[0].Groups {
		if g.Name == name {
			return g
		}
	}
	t.Fatalf("no folder %q in %q", name, d.Name)
	return models.Group{}
}

func tileNamed(t *testing.T, g models.Group, name string) models.Entry {
	t.Helper()
	for _, e := range g.Entries {
		if e.Name == name {
			return e
		}
	}
	t.Fatalf("no tile %q in folder %q", name, g.Name)
	return models.Entry{}
}

func notesContain[T noteLines](t *testing.T, ns T, want ...string) {
	t.Helper()
	notes := linesOf(ns)
	all := strings.Join(notes, "\n")
	for _, w := range want {
		if !strings.Contains(all, w) {
			t.Errorf("notes lack %q:\n%s", w, all)
		}
	}
}

func TestConvertIcon(t *testing.T) {
	cases := []struct {
		in, icon, url string
		usable        bool
	}{
		{"", genericIcon, "", true},
		{"mdi:home", "mdi:home", "", true},
		{"simple-icons:github", "simple-icons:github", "", true},
		{"si:github", "simple-icons:github", "", true},
		{"mdi-home-assistant", "mdi:home-assistant", "", true},
		{"si-github", "simple-icons:github", "", true},
		{"hl-plex", "", "/api/icons/dashboard/plex.svg", true},
		{"hl-no-such-app-xyz", genericIcon, "", false},
		{"https://cdn.example/x.svg", "", "https://cdn.example/x.svg", true},
		{"fas fa-film", genericIcon, "", false},
		{"fa-solid fa-download", genericIcon, "", false},
		{"fab fa-github", genericIcon, "", false},
		{"fa fa-grin", genericIcon, "", false},
		{"favicon", genericIcon, "", false},
		{"🐍", genericIcon, "", false},
		{"assets/tools/sonarr.png", genericIcon, "", false},
		{"fa:film", genericIcon, "", false}, // an Iconify set HOPS doesn't ship
	}
	for _, c := range cases {
		icon, url, usable := convertIcon(c.in)
		if icon != c.icon || url != c.url || usable != c.usable {
			t.Errorf("convertIcon(%q) = %q, %q, %v; want %q, %q, %v", c.in, icon, url, usable, c.icon, c.url, c.usable)
		}
	}
}

// Homer's own demo config (Task 144): the owner's "it is missing rather a lot". Every icon, the
// header links, the message and the subtitle come across; only what HOPS truly has no place for is
// listed.
func TestHomerUpstreamExample(t *testing.T) {
	d, notes := convertFixture(t, "homer-upstream.yml", ConvertFromHomer)
	if d.Name != "Demo dashboard" {
		t.Errorf("name %q", d.Name)
	}
	groups := d.Tabs[0].Groups
	if len(groups) != 3 || groups[0].Name != "Message" || groups[1].Name != "Links" || groups[2].Name != "Applications" {
		t.Fatalf("folders: %+v", groups)
	}
	g := folderNamed(t, d, "Applications")
	if len(g.Entries) != 5 {
		t.Fatalf("tiles %d", len(g.Entries))
	}
	if g.Icon != "fa6-solid:cloud" {
		t.Errorf("Applications folder icon: %q", g.Icon)
	}
	// Every icon is Font Awesome: each is the built-in Font Awesome icon, none the generic one.
	for _, e := range g.Entries {
		if !strings.HasPrefix(e.Icon, "fa6-") || !knownIcon(e.Icon) {
			t.Errorf("%q: want a built-in Font Awesome icon, got %q", e.Name, e.Icon)
		}
	}
	links := folderNamed(t, d, "Links")
	if e := tileNamed(t, links, "Contribute"); e.Icon != "fa6-brands:github" || e.URL != "https://github.com/homer-dashboard/homer" || e.OpenMode != "newtab" {
		t.Errorf("Contribute: %+v", e)
	}
	if e := tileNamed(t, links, "Wiki"); e.Icon != "fa6-solid:book" || e.URL != "https://www.wikipedia.org/" {
		t.Errorf("Wiki: %+v", e)
	}
	// The message: a note, its title the heading, the subtitle then the content as plain text.
	msg := tileNamed(t, folderNamed(t, d, "Message"), "Demo !")
	want := "Homer\nThis is a dummy homepage demo.\nFind more information on github.com/homer-dashboard/homer (https://github.com/homer-dashboard/homer)"
	if msg.Type != "note" || msg.Description != want {
		t.Errorf("message note: type %q, text %q; want %q", msg.Type, msg.Description, want)
	}
	if strings.ContainsAny(msg.Description, "<>") {
		t.Errorf("the note kept HTML: %q", msg.Description)
	}
	// Only what is truly left out: the tags (with what to do), the theme, footer, logo, the
	// header switch, the refresh interval and the message's look.
	all := strings.Join(notes, "\n")
	for _, want := range []string{"tags on 5 tiles", "a folder for each tag", "theme and colours", "footer", "logo (a file on the old dashboard's own server", `"header"`, `"updateIntervalMs"`, `message settings "icon", "style"`} {
		if !strings.Contains(all, want) {
			t.Errorf("notes lack %q:\n%s", want, all)
		}
	}
	neverShown(t, notes, "icons for", "Font Awesome", "header links", "subtitle", "Contribute", "Wiki", "message from an address")
}

func TestHomerHomelab(t *testing.T) {
	d, notes := convertFixture(t, "homer-homelab.yml", ConvertFromHomer)
	media := folderNamed(t, d, "Media")
	// A Dashboard Icons address HOPS ships uses HOPS's own copy (Task 157): png and svg alike.
	if e := tileNamed(t, media, "Jellyfin"); e.IconURL != "/api/icons/dashboard/jellyfin.svg" || e.Icon != "" || e.OpenMode != "newtab" {
		t.Errorf("Jellyfin logo/target: %+v", e)
	}
	if e := tileNamed(t, folderNamed(t, d, "Infrastructure"), "Proxmox"); e.IconURL != "/api/icons/dashboard/proxmox.svg" {
		t.Errorf("Proxmox logo: %+v", e)
	}
	if e := tileNamed(t, media, "Sonarr"); e.Icon != genericIcon || e.IconURL != "" {
		t.Errorf("Sonarr's relative logo can't be fetched: want the plain icon, got %+v", e)
	}
	if e := tileNamed(t, media, "Radarr"); e.Icon != "fa6-solid:film" {
		t.Errorf("Radarr: %q", e.Icon)
	}
	if e := tileNamed(t, folderNamed(t, d, "Infrastructure"), "Pi-hole"); e.Icon != "fa6-solid:shield-halved" {
		t.Errorf("Pi-hole: %q", e.Icon)
	}
	// A group with no name gets one.
	tileNamed(t, folderNamed(t, d, "New folder"), "No-group item") // as HOPS names a new folder (Task 5.A6b)
	// Sonarr's logo is on the old server; Grafana has no Font Awesome Free icon.
	notesContain(t, notes, "Sonarr", "Font Awesome Pro or unknown icon for 1 tile", `"Grafana" (fab fa-grafana)`)
	neverShown(t, notes, "Radarr", "Pi-hole")
}

func TestDashyUpstreamExample(t *testing.T) {
	d, notes := convertFixture(t, "dashy-upstream.yml", ConvertFromDashy)
	if e := tileNamed(t, folderNamed(t, d, "Getting Started"), "GitHub"); e.Icon != "simple-icons:github" {
		t.Errorf("si-github: %q", e.Icon)
	}
	tileNamed(t, folderNamed(t, d, "Support Dashy"), "Sponsor")
	for _, g := range d.Tabs[0].Groups {
		if g.Name == "Latest Updates" {
			t.Error("a widgets-only section became an empty folder")
		}
	}
	notesContain(t, notes, "widget", "Latest Updates", "Support Dashy")
}

func TestDashyHomelab(t *testing.T) {
	d, notes := convertFixture(t, "dashy-homelab.yml", ConvertFromDashy)
	media := folderNamed(t, d, "Media")
	if e := tileNamed(t, media, "Plex"); e.IconURL != "/api/icons/dashboard/plex.svg" {
		t.Errorf("hl-plex: %+v", e)
	}
	// Its jsDelivr Dashboard Icons address uses HOPS's own copy (Task 157).
	if e := tileNamed(t, media, "Radarr"); e.OpenMode != "sametab" || e.IconURL != "/api/icons/dashboard/radarr.svg" {
		t.Errorf("Radarr: %+v", e)
	}
	net := folderNamed(t, d, "Network")
	if e := tileNamed(t, net, "Pi-hole"); e.Icon != "simple-icons:pihole" {
		t.Errorf("si-pihole: %q", e.Icon)
	}
	if e := tileNamed(t, net, "Home Assistant"); e.Icon != "mdi:home-assistant" || e.OpenMode != "newtab" {
		t.Errorf("Home Assistant: %+v", e)
	}
	if e := tileNamed(t, net, "Router"); e.Icon != "fa6-solid:network-wired" || e.OpenMode != "newtab" {
		t.Errorf("Router: %+v", e)
	}
	notesContain(t, notes, "Sonarr", "Router", "Snake", `"Home Assistant" (workspace)`, `"Router" (modal)`)
}

func TestHeimdallExport(t *testing.T) {
	d, notes := convertFixture(t, "heimdall-export.json", ConvertFromHeimdall)
	media := folderNamed(t, d, "Media")
	if len(media.Entries) != 2 {
		t.Errorf("Media tiles: %d", len(media.Entries))
	}
	if e := tileNamed(t, media, "Sonarr"); e.Color != "#2193b5" || strings.Contains(e.Description, "apikey") {
		t.Errorf("Sonarr colour/description: %+v", e)
	}
	infra := folderNamed(t, d, "Infrastructure")
	tileNamed(t, infra, "Proxmox")
	// An app in two tags is in both folders, even when not pinned.
	tileNamed(t, infra, "Pi-hole")
	tileNamed(t, folderNamed(t, d, "Network"), "Pi-hole")
	tileNamed(t, folderNamed(t, d, "Home"), "Wiki")
	neverShown(t, notes, "first tag", "xxxx")
}

// An imported dashboard's tiles arrive Off (statusCheck.enabled false) unless the old dashboard had the tile's check
// on (phase 3.9 b14: Dashy's statusCheck, the tile's own or appConfig's; offIn names a file's tiles that stay Off when
// appConfig turns checks on), and keep it through the v2->v3 conversion.
func TestImportedTilesAreOff(t *testing.T) {
	onIn := map[string][]string{"dashy-homelab.yml": {"Pi-hole"}}
	// appConfig.statusCheck: true; "Unchecked" says false; the description's note and the header link aren't Dashy items.
	offIn := map[string][]string{"dashy-leftout.yml": {"Unchecked", "Everything", "Docs"}}
	cases := map[string]func([]byte) ([]byte, []Note, error){
		"homer-upstream.yml":    ConvertFromHomer,
		"homer-homelab.yml":     ConvertFromHomer,
		"dashy-upstream.yml":    ConvertFromDashy,
		"dashy-homelab.yml":     ConvertFromDashy,
		"heimdall-export.json":  ConvertFromHeimdall,
		"homer-leftout.yml":     ConvertFromHomer,
		"dashy-leftout.yml":     ConvertFromDashy,
		"heimdall-leftout.json": ConvertFromHeimdall,
	}
	isAs := func(sc any, on bool) bool {
		m, ok := sc.(map[string]any)
		v, has := m["enabled"]
		return ok && len(m) == 1 && has && v == on
	}
	wantOn := func(file, tile string) bool {
		if off, ok := offIn[file]; ok {
			return !slices.Contains(off, tile)
		}
		return slices.Contains(onIn[file], tile)
	}
	for name, conv := range cases {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile("testdata/" + name)
			if err != nil {
				t.Fatal(err)
			}
			out, _, err := conv(data)
			if err != nil {
				t.Fatal(err)
			}
			var cfg struct {
				Dashboards []configdoc.Obj `json:"dashboards"`
			}
			if err := json.Unmarshal(out, &cfg); err != nil {
				t.Fatal(err)
			}
			tiles := 0
			for _, tb := range cfg.Dashboards[0]["tabs"].([]any) {
				for _, g := range tb.(map[string]any)["groups"].([]any) {
					for _, e := range g.(map[string]any)["entries"].([]any) {
						tiles++
						em := e.(map[string]any)
						if on := wantOn(name, fmt.Sprint(em["name"])); !isAs(em["statusCheck"], on) {
							t.Errorf("converted tile %v: statusCheck %v, want {enabled: %v}", em["name"], em["statusCheck"], on)
						}
					}
				}
			}
			if tiles == 0 {
				t.Fatal("sample has no tiles")
			}
			doc, _, _, _, err := configdoc.MigrateV2WithLayout(configdoc.Obj{"dashboards": []any{cfg.Dashboards[0]}})
			if err != nil {
				t.Fatal(err)
			}
			v3 := doc["dashboards"].([]any)[0].(configdoc.Obj)
			seen := 0
			configdoc.Walk(configdoc.Obj{"dashboards": []any{v3}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
				if n["kind"] == "tile" {
					seen++
					if on := wantOn(name, fmt.Sprint(n["name"])); !isAs(n["statusCheck"], on) {
						t.Errorf("v3 tile %v: statusCheck %v, want {enabled: %v}", n["name"], n["statusCheck"], on)
					}
				}
				return true
			})
			if seen != tiles {
				t.Errorf("v3 has %d tiles, want %d", seen, tiles)
			}
		})
	}
}

// Dashy's own sample (Task 144): the header links become a Links folder, Font Awesome icons the
// built-in ones, and a regular icon Font Awesome Free has only in solid uses the solid one, counted.
func TestDashySample(t *testing.T) {
	d, notes := convertFixture(t, "dashy-sample.yml", ConvertFromDashy)
	if d.Name != "Dashy" {
		t.Errorf("name %q", d.Name)
	}
	groups := d.Tabs[0].Groups
	if len(groups) != 3 || groups[0].Name != "Subtitle" || groups[1].Name != "Links" || groups[2].Name != "Getting Started" {
		t.Fatalf("folders: %+v", groups)
	}
	// The page description follows Homer's subtitle rule: a note at the top (review I4).
	if n := tileNamed(t, groups[0], "Welcome to your new dashboard!"); n.Type != "note" {
		t.Errorf("description note: %+v", n)
	}
	links := folderNamed(t, d, "Links")
	if len(links.Entries) != 2 || links.Entries[0].Name != "GitHub" || links.Entries[1].Name != "Documentation" {
		t.Errorf("links: %+v", links.Entries)
	}
	g := folderNamed(t, d, "Getting Started")
	if g.Icon != "fa6-solid:rocket" {
		t.Errorf("section icon %q", g.Icon)
	}
	want := map[string]string{
		"Docs":         "fa6-solid:book",               // far fa-book: regular is Pro, solid is Free
		"Showcase":     "fa6-regular:face-grin-hearts", // far fa-grin-hearts: renamed, regular is Free
		"Config Guide": "fa6-solid:wrench",
		"Support":      "fa6-solid:handshake-angle", // far fa-hands-helping: renamed, regular is Pro
		"GitHub":       genericIcon,                 // "favicon": the site's own icon, which HOPS can't fetch
	}
	for name, icon := range want {
		if e := tileNamed(t, g, name); e.Icon != icon {
			t.Errorf("%s: %q, want %q", name, e.Icon, icon)
		}
	}
	if e := tileNamed(t, g, "Dashy Live"); e.IconURL == "" {
		t.Errorf("Dashy Live keeps its picture address: %+v", e)
	}
	notesContain(t, notes, "2 icons are shown in Font Awesome's solid style, because its regular style isn't in Font Awesome Free: \"Docs\", \"Support\". Nothing to do.", "the icon for 1 tile", "GitHub")
	neverShown(t, notes, "header links", "Font Awesome Pro", "page description")
}
