package builtinicons

import (
	"os"
	"regexp"
	"sort"
	"testing"
)

func TestAppIconRulesOrder(t *testing.T) {
	data := map[string][]string{
		"Operating systems": {"proxmox", "zz-tagged"},
		"Media servers":     {"foo-cloud", "homarr"},
		"Communication":     {"knx", "4chan"},
		"Development":       {"zz-tagged"},
	}
	all := append([]string{OtherAppsCategoryID}, keywordCategoryOrder...)
	r := NewAppIconRules(data, presetCats(all...))
	cases := []struct{ file, want string }{
		{"proxmox", "virtualization"}, // 1. HOPS's own exact name beats the Dashboard Icons category (Operating systems)
		{"calibre", "storage"},        // 1. a keyword that is the whole name is exact too
		{"foo-cloud", "media"},        // 2. the mapping beats the keyword ("cloud")
		{"zz-tagged", "os"},           // 2. the first table entry that holds it (Operating systems before Development)
		{"my-vpn", "networking"},      // 3. a keyword, as a whole word
		{"nordvpnx", OtherAppsCategoryID},
		{"pinterest", OtherAppsCategoryID}, // "pi" hidden inside a word is not a match
		{"zzqq", OtherAppsCategoryID},      // 4. nothing matched: Other apps, never Development
		{"homarr", OtherAppsCategoryID},    // on the named skip list (notMappedApps): not mapped
		{"4chan", OtherAppsCategoryID},     // a misfit in Communication: skipped, nothing else places it
		{"knx", "automation"},              // a misfit with an explicit name (appNames, rule 0)
		{"questdb", "databases"},           // appNames: a name "db" can't safely find
		{"nordvpn", "networking"},          // a suffix keyword at a word's end
		{"zohomail", "communication"},
		{"freenas", "storage"},
	}
	for _, c := range cases {
		if got, ok := r.Category(c.file); !ok || got != c.want {
			t.Errorf("category(%q) = %q, %v; want %q", c.file, got, ok, c.want)
		}
	}
	// A target HOPS category that isn't a built-in one here is skipped (the next rule applies).
	r2 := NewAppIconRules(map[string][]string{"Media servers": {"foo-cloud"}}, presetCats("cloud", OtherAppsCategoryID))
	if got, _ := r2.Category("foo-cloud"); got != "cloud" {
		t.Errorf("unmapped target: got %q, want the keyword's cloud", got)
	}
	// No Other apps to use: ok is false.
	r3 := NewAppIconRules(nil, presetCats("media"))
	if got, ok := r3.Category("zzqq"); ok {
		t.Errorf("no Other apps: got %q, ok", got)
	}
}

func TestKeywordIn(t *testing.T) {
	for _, c := range []struct {
		name, kw string
		want     bool
	}{
		{"arch-linux", "arch", true}, {"opensearch", "arch", false}, {"mailcow", "mail", true},
		{"pi-hole", "pi", true}, {"pinterest", "pi", false}, {"costco", "os", false}, {"eliza-os", "os", true},
		{"logitech", "log", false}, {"victoriametrics", "metric", true}, {"my_db", "db", true},
		{"thanos", "os", false}, {"tmdb", "db", false}, {"openchangelog", "log", false}, {"strapi", "pi", false},
		{"lunasea", "nas", false},
	} {
		if got := keywordIn(c.name, c.kw); got != c.want {
			t.Errorf("keywordIn(%q, %q) = %v", c.name, c.kw, got)
		}
	}
	// An app name counts at a word's start only, never inside one or the other way round.
	if c, _ := keywordGuess("plexrequests"); c != "media" {
		t.Errorf("plexrequests = %q", c)
	}
	if c, ok := keywordGuess("perplexity"); ok {
		t.Errorf("perplexity matched %q", c)
	}
	if c, ok := keywordGuess("box"); ok {
		t.Errorf("box matched %q (virtualbox the other way round)", c)
	}
	// Whole-rule results, both directions (Task 154 fix round 1).
	r := NewAppIconRules(nil, presetCats(append([]string{OtherAppsCategoryID}, keywordCategoryOrder...)...))
	for name, want := range map[string]string{
		"nordvpn": "networking", "airvpn": "networking", "graylog": "monitoring", "victorialogs": "monitoring",
		"freenas": "storage", "nixos": "os", "coreos": "os", "questdb": "databases", "zohomail": "communication",
		"pinterest": OtherAppsCategoryID, "costco": OtherAppsCategoryID, "thanos": OtherAppsCategoryID,
		"tmdb": OtherAppsCategoryID, "strapi": OtherAppsCategoryID, "lunasea": OtherAppsCategoryID,
		"openchangelog": OtherAppsCategoryID,
		// Suffix keywords (vpn, nas, mail, chat, auth, dns) at a word's end, only when nothing matched outright.
		"purelymail": "communication", "fluffychat": "communication", "fusionauth": "security", "ddns-updater": "networking",
		"truenas-scale": "os",
	} {
		if got, _ := r.Category(name); got != want {
			t.Errorf("category(%q) = %q, want %q", name, got, want)
		}
	}
}

// The mapping table against the real data and the seeded categories.
func TestDashboardToHOPSTable(t *testing.T) {
	data, err := DashboardCategoryData()
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile("icon_seeds.go")
	if err != nil {
		t.Fatal(err)
	}
	seeded := map[string]bool{}
	for _, m := range regexp.MustCompile(`\{"([a-z]+)", "[^"]+", "mdi:[^"]+", \d+\}`).FindAllStringSubmatch(string(src), -1) {
		seeded[m[1]] = true
	}
	if !seeded["media"] || !seeded["virtualization"] {
		t.Fatalf("seed ids not read: %v", seeded)
	}
	ruled := map[string]bool{}
	for _, m := range dashboardToHOPS {
		if _, ok := data[m.Upstream]; !ok {
			t.Errorf("%q is not a Dashboard Icons category", m.Upstream)
		}
		if !seeded[m.Category] || m.Category == "uploads" || m.Category == "found" {
			t.Errorf("%q → %q is not a built-in app category", m.Upstream, m.Category)
		}
		if ruled[m.Upstream] {
			t.Errorf("%q twice", m.Upstream)
		}
		ruled[m.Upstream] = true
	}
	for _, u := range unmappedDashboardCategories {
		if ruled[u] {
			t.Errorf("%q is both mapped and unmapped", u)
		}
		ruled[u] = true
	}
	var missing []string
	for c := range data {
		if !ruled[c] {
			missing = append(missing, c)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 || len(ruled) != len(data) {
		t.Errorf("rule on every Dashboard Icons category (mapped or unmapped); not ruled: %v", missing)
	}
}

func presetCats(ids ...string) map[string]CategoryRow {
	m := map[string]CategoryRow{}
	for _, id := range ids {
		m[id] = CategoryRow{Name: id, Preset: true}
	}
	return m
}

func TestFormatDisplayName(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"home-assistant", "Home Assistant"},
		{"plex", "Plex"},
		{"nginx_proxy_manager", "Nginx Proxy Manager"},
		{"jellyfin-media-server", "Jellyfin Media Server"},
		{"PROXMOX", "Proxmox"},
		{"", ""},
		{"a", "A"},
	}

	for _, tt := range tests {
		got := formatDisplayName(tt.input)
		if got != tt.expected {
			t.Errorf("formatDisplayName(%q) = %q, want %q", tt.input, got, tt.expected)
		}
	}
}

func TestCategorizeIconSpecificApp(t *testing.T) {
	// SpecificApps maps known apps directly
	tests := []struct {
		icon     string
		expected string
	}{
		{"docker", "containers"},
		{"plex", "media"},
		{"vaultwarden", "security"},
		{"proxmox", "virtualization"},
		{"grafana", "monitoring"},
		{"nextcloud", "storage"},
	}

	for _, tt := range tests {
		got, ok := keywordGuess(tt.icon)
		if !ok || got != tt.expected {
			t.Errorf("keywordGuess(%q) = %q, %v; want %q", tt.icon, got, ok, tt.expected)
		}
	}
}

func TestCategorizeIconKeywordMatch(t *testing.T) {
	// Icons matching category keywords (not in SpecificApps)
	got, ok := keywordGuess("sonarr")
	if !ok || got != "media" {
		t.Errorf("keywordGuess(%q) = %q, %v; want %q", "sonarr", got, ok, "media")
	}
}

// Task 154: no fallback any more; an unmatched name is not a match (it goes to Other apps, not Development).
func TestKeywordGuessUnknownIsNoMatch(t *testing.T) {
	if got, ok := keywordGuess("zzqqxx-unknown"); ok {
		t.Errorf("keywordGuess of an unknown name matched %q; want no match", got)
	}
}

func TestCategorizeIconCaseInsensitive(t *testing.T) {
	got, _ := keywordGuess("DOCKER")
	if got != "containers" {
		t.Errorf("keywordGuess should be case-insensitive, got %q for DOCKER", got)
	}
}

func TestCategorizeIconHops(t *testing.T) {
	// "hops" contains the "os" keyword; HOPS itself is not an operating system.
	if got, _ := keywordGuess("hops"); got != "monitoring" {
		t.Errorf("keywordGuess(hops) = %q, want monitoring", got)
	}
}

// HOPS 0.10/0.11's Python script's own guesses (shown by its port, pyCategorize) and names: the re-sort counts a row
// with them as HOPS's (the old database package's TestResortRecognisesPythonImporterRows).
func TestPythonImporterGuessesAndNames(t *testing.T) {
	// The Python script's own guesses (shown by its port, pyCategorize).
	if g := pyGuesses("nordvpn"); !g["security"] {
		t.Fatalf("pyGuesses(nordvpn) = %v", g)
	}
	if g := pyGuesses("zzqq"); !g["development"] {
		t.Fatalf("pyGuesses(zzqq) = %v", g)
	}
	if got := pyFormatName("apple-tv-plus-dark"); got != "Apple TV Plus" {
		t.Fatalf("pyFormatName = %q", got)
	}
}
