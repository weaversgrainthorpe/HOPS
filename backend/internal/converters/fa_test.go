package converters

import (
	"bufio"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/iconnames"
)

// knownIcon reports whether an Iconify name is a real icon of a set HOPS ships.
func knownIcon(name string) bool {
	ok, err := iconnames.Known(name)
	return err == nil && ok
}

func TestConvertFontAwesome(t *testing.T) {
	cases := []struct {
		in, want string
		status   faStatus
	}{
		// Every prefix, short and long.
		{"fas fa-rocket", "fa6-solid:rocket", faOK},
		{"fa-solid fa-rocket", "fa6-solid:rocket", faOK},
		{"far fa-file-lines", "fa6-regular:file-lines", faOK},
		{"fa-regular fa-file-lines", "fa6-regular:file-lines", faOK},
		{"fab fa-github", "fa6-brands:github", faOK},
		{"fa-brands fa-github", "fa6-brands:github", faOK},
		// Font Awesome 4's style: solid.
		{"fa fa-cloud", "fa6-solid:cloud", faOK},
		{"fa-rocket", "fa6-solid:rocket", faOK},
		// Order and size or animation classes don't matter.
		{"fa-github fab fa-fw fa-2x", "fa6-brands:github", faOK},
		{"  fas   fa-spin fa-gear ", "fa6-solid:gear", faOK},
		// Old names, by Font Awesome's own rename list: v5...
		{"fas fa-file-alt", "fa6-solid:file-lines", faOK},
		{"far fa-file-alt", "fa6-regular:file-lines", faOK},
		{"fas fa-tachometer-alt", "fa6-solid:gauge-high", faOK},
		{"far fa-grin-hearts", "fa6-regular:face-grin-hearts", faOK},
		// ... and v4 (an "-o" outline icon is regular, a brand is brands).
		{"fa fa-tachometer", "fa6-solid:gauge-high", faOK},
		{"fa fa-file-text-o", "fa6-regular:file-lines", faOK},
		{"fa fa-github-square", "fa6-brands:square-github", faOK},
		// Font Awesome's complete v4 list: names that only changed style (review I1), and a v4 name
		// that v6 also has, drawn as FA4 drew it (M1).
		{"fa fa-github", "fa6-brands:github", faOK},
		{"fa fa-twitter", "fa6-brands:twitter", faOK},
		{"fa fa-linux", "fa6-brands:linux", faOK},
		{"fa fa-star-o", "fa6-regular:star", faOK},
		{"fa fa-envelope-o", "fa6-regular:envelope", faOK},
		{"fa fa-calendar-o", "fa6-regular:calendar", faOK},
		{"fa fa-calendar", "fa6-solid:calendar-days", faOK},
		// Family and pull classes are never the name (M2).
		{"fa-classic fa-solid fa-house", "fa6-solid:house", faOK},
		{"fa-pull-start fas fa-house", "fa6-solid:house", faOK},
		// Regular that Free has only in solid: the solid one.
		{"far fa-book", "fa6-solid:book", faSolid},
		{"far fa-hands-helping", "fa6-solid:handshake-angle", faSolid},
		// Pro-only styles and names, and typos: not brought in.
		{"fal fa-rocket", "", faUnknown},
		{"fa-duotone fa-house", "", faUnknown},
		{"fas fa-abacus", "", faUnknown},
		{"fab fa-grafana", "", faUnknown},
		{"fas fa-not-an-icon-at-all", "", faUnknown},
		{"fas", "", faUnknown},
		// Not Font Awesome at all.
		{"mdi:server", "", faNone},
		{"https://x.example/fa-thing.png", "", faNone},
		{"favicon", "", faNone},
		{"hl-plex", "", faNone},
	}
	for _, c := range cases {
		got, st := convertFontAwesome(c.in)
		if got != c.want || st != c.status {
			t.Errorf("convertFontAwesome(%q) = %q, %v; want %q, %v", c.in, got, st, c.want, c.status)
		}
		if got != "" && !knownIcon(got) {
			t.Errorf("%q gave %q, which isn't in the shipped sets", c.in, got)
		}
	}
}

// Every rename target is an icon of the shipped Font Awesome Free sets (in some style).
func TestFARenameTargetsExist(t *testing.T) {
	sc := bufio.NewScanner(strings.NewReader(faRenamesTSV))
	n, v4 := 0, 0
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 4 || (f[0] != "v4" && f[0] != "v5") {
			t.Fatalf("bad line %q", line)
		}
		n++
		if f[0] == "v4" {
			v4++
		}
		styles := []string{"solid", "regular", "brands"}
		if f[3] != "" {
			styles = []string{f[3]}
		}
		found := false
		for _, st := range styles {
			found = found || knownIcon("fa6-"+st+":"+f[2])
		}
		if !found {
			t.Errorf("%s %s -> %s (%s): not in the shipped sets", f[0], f[1], f[2], f[3])
		}
	}
	if n < 800 || v4 < 400 {
		t.Errorf("only %d renames (%d from Font Awesome's v4 list)", n, v4)
	}
}

func TestIconTallyNotes(t *testing.T) {
	var ic iconTally
	if i, _ := ic.tile("Docs", "far fa-book"); i != "fa6-solid:book" {
		t.Errorf("Docs: %q", i)
	}
	if i, _ := ic.tile("Pro", "fal fa-rocket"); i != genericIcon {
		t.Errorf("Pro: %q", i)
	}
	// A logo HOPS can't fetch, then a Font Awesome icon: the icon is used, nothing is lost.
	if i, _ := ic.tile("Both", "assets/x.png", "fas fa-cloud"); i != "fa6-solid:cloud" {
		t.Errorf("Both: %q", i)
	}
	if i, _ := ic.folder("Smile", "😀"); i != "" {
		t.Errorf("Smile folder: %q", i)
	}
	if i, _ := ic.tile("None"); i != genericIcon {
		t.Errorf("None: %q", i)
	}
	all := strings.Join(texts(ic.notes()), "\n")
	for _, want := range []string{
		"Not brought in: the Font Awesome Pro or unknown icon for 1 tile: \"Pro\" (fal fa-rocket).",
		"1 icon is shown in Font Awesome's solid style, because its regular style isn't in Font Awesome Free: \"Docs\". Nothing to do.",
		"the icon for 1 folder",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("notes lack %q:\n%s", want, all)
		}
	}
	for _, never := range []string{"Both", "None"} {
		if strings.Contains(all, never) {
			t.Errorf("notes name %q:\n%s", never, all)
		}
	}
}
