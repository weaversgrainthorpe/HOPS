package iconsets

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCounts(t *testing.T) {
	for _, tc := range []struct {
		prefix string
		want   int
	}{{"mdi", 7447}, {"simple-icons", 3467}, {"fa6-solid", 1402}, {"fa6-regular", 163}, {"fa6-brands", 495}, {"iconoir", 1671}} {
		n, err := Count(tc.prefix)
		if err != nil {
			t.Fatal(err)
		}
		// From the pack's header: the visible icons, as the package's info.json counts them.
		if n != tc.want {
			t.Errorf("%s: %d icons, want %d", tc.prefix, n, tc.want)
		}
	}
	if _, err := Count("logos"); err == nil {
		t.Error("logos is not a set HOPS includes")
	}
}

type subsetAnswer struct {
	Prefix   string                     `json:"prefix"`
	Icons    map[string]json.RawMessage `json:"icons"`
	Aliases  map[string]json.RawMessage `json:"aliases"`
	NotFound []string                   `json:"not_found"`
	Width    int                        `json:"width"`
	Height   int                        `json:"height"`
}

func subset(t *testing.T, prefix string, names ...string) subsetAnswer {
	t.Helper()
	raw, err := Subset(prefix, names)
	if err != nil {
		t.Fatal(err)
	}
	var out subsetAnswer
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	return out
}

func TestSubset(t *testing.T) {
	out := subset(t, "fa6-brands", "github", "github-square", "no-such-icon")
	if out.Prefix != "fa6-brands" || out.Icons["github"] == nil {
		t.Fatalf("github missing: %+v", out)
	}
	// An alias comes with the icon it names.
	if string(out.Aliases["github-square"]) != `{"parent":"square-github"}` || out.Icons["square-github"] == nil {
		t.Errorf("alias not resolved: %+v", out)
	}
	if len(out.NotFound) != 1 || out.NotFound[0] != "no-such-icon" {
		t.Errorf("not_found = %v", out.NotFound)
	}
	if out.Width <= 0 || out.Height != 512 {
		t.Errorf("the set's default size: %d×%d", out.Width, out.Height)
	}
	if _, err := Subset("logos", []string{"x"}); err == nil {
		t.Error("only the sets HOPS includes are served")
	}
}

// Task 171: Material Design Icons and Simple Icons are built in, whole, and sent by HOPS itself;
// the body is the package's own JSON for that icon.
func TestSubset_MaterialDesignAndSimpleIcons(t *testing.T) {
	for _, tc := range []struct{ prefix, name string }{{"mdi", "server"}, {"mdi", "test-tube"}, {"mdi", "zodiac-virgo"}, {"mdi", "ab-testing"}, {"simple-icons", "github"}, {"simple-icons", "plex"}, {"simple-icons", "42"}} {
		out := subset(t, tc.prefix, tc.name)
		var body struct {
			Body string `json:"body"`
		}
		if err := json.Unmarshal(out.Icons[tc.name], &body); err != nil || !strings.Contains(body.Body, "<path") {
			t.Errorf("%s:%s missing or not an icon: %s", tc.prefix, tc.name, out.Icons[tc.name])
		}
	}
}

// Task R3.6c-IC (owner, 2026-12-09: "i suggest we include it"): Iconoir is built in, whole, and sent by HOPS
// itself, like the other sets; the body is the package's own JSON for that icon, at the set's own size.
func TestSubset_Iconoir(t *testing.T) {
	out := subset(t, "iconoir", "internet", "home", "no-such-icon")
	for _, name := range []string{"internet", "home"} {
		var body struct {
			Body string `json:"body"`
		}
		if err := json.Unmarshal(out.Icons[name], &body); err != nil || !strings.Contains(body.Body, "<path") {
			t.Errorf("iconoir:%s missing or not an icon: %s", name, out.Icons[name])
		}
	}
	if len(out.NotFound) != 1 || out.NotFound[0] != "no-such-icon" {
		t.Errorf("not_found = %v", out.NotFound)
	}
	if out.Width != 24 || out.Height != 24 {
		t.Errorf("the set's default size: %d×%d, want 24×24", out.Width, out.Height)
	}
}

// The index is sorted and searched by bytes: every name in a pack is found, in its own entry.
func TestIndexLookup_EveryName(t *testing.T) {
	for _, prefix := range Prefixes {
		p, err := get(prefix)
		if err != nil {
			t.Fatal(err)
		}
		prev := ""
		for i := 0; i < p.entries; i++ {
			n := p.name(i)
			if n == "" || (i > 0 && n <= prev) {
				t.Fatalf("%s: entry %d %q not sorted after %q", prefix, i, n, prev)
			}
			if j, ok := p.find(n); !ok || j != i {
				t.Fatalf("%s: %q found at %d, %v (want %d)", prefix, n, j, ok, i)
			}
			prev = n
		}
		for _, miss := range []string{"", "-", "zzzzzz-no", "aaaa-no", strings.Repeat("x", 300)} {
			if _, ok := p.find(miss); ok {
				t.Errorf("%s: %q found", prefix, miss)
			}
		}
	}
}

// Every alias was resolved when the pack was built: it names an icon, never another alias (N5).
func TestAliasChains_ResolvedToAnIcon(t *testing.T) {
	aliases := 0
	for _, prefix := range Prefixes {
		p, _ := get(prefix)
		for i := 0; i < p.entries; i++ {
			e := p.entry(i)
			if !e.alias {
				continue
			}
			aliases++
			if e.target < 0 || e.target >= p.entries || p.entry(e.target).alias {
				t.Fatalf("%s: alias %q names %d, not an icon", prefix, p.name(i), e.target)
			}
		}
	}
	if aliases < 6000 {
		t.Errorf("only %d aliases across the sets (mdi alone has 6,363)", aliases)
	}
	// An mdi alias answers with its icon, in the Iconify form.
	p, _ := get("mdi")
	alias := ""
	for i := 0; i < p.entries && alias == ""; i++ {
		if p.entry(i).alias {
			alias = p.name(i)
		}
	}
	out := subset(t, "mdi", alias)
	var a struct {
		Parent string `json:"parent"`
	}
	if json.Unmarshal(out.Aliases[alias], &a) != nil || a.Parent == "" || out.Icons[a.Parent] == nil {
		t.Errorf("alias %q answer: %+v", alias, out)
	}
}

func TestPrefixes_TheSetsHOPSIncludes(t *testing.T) {
	want := "mdi simple-icons fa6-solid fa6-regular fa6-brands iconoir"
	if got := strings.Join(Prefixes, " "); got != want {
		t.Errorf("Prefixes = %q, want %q", got, want)
	}
	for _, p := range Prefixes {
		if !IsPrefix(p) {
			t.Errorf("IsPrefix(%q) = false", p)
		}
	}
}

// The start-up check verifies every pack's checksum and says which one is missing or damaged.
func TestCheck(t *testing.T) {
	if probs := Check(); len(probs) != 0 {
		t.Fatalf("the embedded sets: %v", probs)
	}
	good := mdiPack
	flip := func(at int) string { b := []byte(good); b[at] ^= 0xff; return string(b) }
	for _, tc := range []struct {
		name, data, want string
	}{
		{"missing", "", "not an icon pack"},
		{"not a pack", "plain text, nothing more", "not an icon pack"},
		{"a damaged block", flip(len(good) - 100), "checksum"},
		{"a damaged index", flip(packHeader + 50), "checksum"},
	} {
		_, err := openPack("mdi", tc.data, true)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", tc.name, err, tc.want)
		}
	}
	if _, err := openPack("simple-icons", good, true); err == nil || !strings.Contains(err.Error(), "another set") {
		t.Errorf("mdi's pack opened as simple-icons: %v", err)
	}
}

// A block that can't be unpacked is an error for the icons in it (the route then answers an error,
// the page draws the plain icon and HOPS raises the notice), never a panic or a wrong icon.
func TestDamagedBlock_AnErrorNotAPanic(t *testing.T) {
	good := mdiPack
	b := []byte(good)
	p0, err := openPack("mdi", good, true)
	if err != nil {
		t.Fatal(err)
	}
	i, _ := p0.find("ab-testing") // the first icon: block 0
	e := p0.entry(i)
	off := u32(good, p0.tableOff+e.block*12)
	for k := 0; k < 64; k++ {
		b[off+k] ^= 0x5a
	}
	p, err := openPack("mdi", string(b), false) // the checksum would refuse it: read past it
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.unpack(e.block); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Errorf("a damaged block unpacked: %v", err)
	}
	// Out-of-bounds index fields are refused too.
	if _, err := p.unpack(p.blocks + 3); err == nil {
		t.Error("a block that doesn't exist unpacked")
	}
}

// The unpacked blocks kept are bounded, however many icons are asked for.
func TestBlockCache_Bounded(t *testing.T) {
	p, _ := get("simple-icons")
	if p.blocks <= cacheBlocks {
		t.Fatalf("simple-icons has only %d blocks", p.blocks)
	}
	var names []string
	for i := 0; i < p.entries; i += 17 {
		names = append(names, p.name(i))
	}
	for i := 0; i < len(names); i += MaxIcons {
		if _, err := Subset("simple-icons", names[i:min(i+MaxIcons, len(names))]); err != nil {
			t.Fatal(err)
		}
	}
	if n := blockCache.size(); n == 0 || n > cacheBlocks {
		t.Errorf("the cache holds %d blocks, want 1..%d", n, cacheBlocks)
	}
}

func TestLabelAndPhrase(t *testing.T) {
	for p, want := range map[string][2]string{
		"mdi":          {"Material Design", "Material Design icons"},
		"simple-icons": {"Simple Icons", "Simple Icons"},
		"fa6-solid":    {"Font Awesome", "Font Awesome icons"},
		"fa6-brands":   {"Font Awesome", "Font Awesome icons"},
		"iconoir":      {"Iconoir", "Iconoir icons"},
	} {
		if Label(p) != want[0] || Phrase(p) != want[1] {
			t.Errorf("%s: Label %q Phrase %q", p, Label(p), Phrase(p))
		}
	}
}

// Phase 3.4: the one list of icons lists every visible icon of each set, as many as the set's header counts.
func TestVisibleListsEveryPickableIcon(t *testing.T) {
	for _, p := range Prefixes {
		names, err := Visible(p)
		if err != nil {
			t.Fatal(err)
		}
		n, _ := Count(p)
		if len(names) != n || n == 0 {
			t.Fatalf("%s: %d names, header counts %d", p, len(names), n)
		}
	}
}
