package converters

import (
	"strings"
	"testing"
)

// Review 3.6c list r17.
// R17-1: which of the import's limits a file is over, so the refusal ends with what to do about that one.
// R17-3: the cut note sends each cut field to where it is changed (the tile's, the folder's or the dashboard's own
// place), calls an icon an icon, and never lists a Dashy page (a page is never brought in).

const r18Limits = "Cut to HOPS's limits (names 200 characters, descriptions 2,000, addresses 2,048): "
const r18Top = "open the dashboard, click the pencil in the top bar, then "

func r18Cut(t *testing.T, convert func([]byte) ([]byte, []Note, error), file string) string {
	t.Helper()
	_, notes, err := convert([]byte(file))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range notes {
		if strings.HasPrefix(n.Text, "Cut to HOPS's limits") {
			return n.Text
		}
	}
	return ""
}

func TestCutNoteSendsEachFieldToItsPlace(t *testing.T) {
	long := strings.Repeat("n", MaxImportNameRunes+1)
	cut := strings.Repeat("n", MaxImportNameRunes)
	shown := `"` + cut[:60] + `"`
	longIcon := "https://i.example/" + strings.Repeat("i", MaxImportURLBytes)
	longURL := "https://a.example/" + strings.Repeat("u", MaxImportURLBytes)
	for _, c := range []struct {
		name    string
		convert func([]byte) ([]byte, []Note, error)
		file    string
		want    string
	}{
		{"Homer, a folder's name", ConvertFromHomer,
			"title: t\nservices:\n  - name: " + long + "\n    items:\n      - {name: A, url: \"https://a.example\"}\n",
			r18Limits + shown + " (name). To change one: " + r18Top + "the folder's pencil."},
		{"Homer, a tile's and a folder's name", ConvertFromHomer,
			"title: t\nservices:\n  - name: " + long + "\n    items:\n      - {name: " + long + "x, url: \"https://a.example\"}\n",
			r18Limits + shown + " (name), " + shown + " (name). To change one: " + r18Top + "the tile's pencil, or the folder's pencil."},
		{"Homer, a tile's icon", ConvertFromHomer,
			"title: t\nservices:\n  - name: G\n    items:\n      - {name: Long, url: \"https://a.example\", logo: \"" + longIcon + "\"}\n",
			r18Limits + `"Long" (icon). To change one: ` + r18Top + "the tile's pencil."},
		{"Homer, a folder's icon and a tile's address", ConvertFromHomer,
			"title: t\nservices:\n  - name: G\n    logo: \"" + longIcon + "\"\n    items:\n      - {name: Long, url: \"" + longURL + "\"}\n",
			r18Limits + `"Long" (address), "G" (icon). A cut address may no longer open the page it did. To check one: ` + r18Top + "the tile's pencil, or the folder's pencil."},
		{"Homer, the dashboard's name", ConvertFromHomer,
			"title: " + long + "\nservices:\n  - name: G\n    items:\n      - {name: A, url: \"https://a.example\"}\n",
			r18Limits + shown + " (name). To change one: " + r18Top + "Dashboard in the bar at the bottom."},
		{"Dashy, a folder's icon", ConvertFromDashy,
			"pageInfo: {title: Lab}\nsections:\n  - name: G\n    icon: \"" + longIcon + "\"\n    items:\n      - {title: A, url: \"https://a.example\"}\n",
			r18Limits + `"G" (icon). To change one: ` + r18Top + "the folder's pencil."},
	} {
		got := r18Cut(t, c.convert, c.file)
		t.Logf("IMPORT note (%s cut): %s", c.name, strings.ReplaceAll(got, cut[:60], "nnn…"))
		if got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
	// A Dashy page is never brought in (its own note says so), so a long page name or path is not listed as cut.
	got := r18Cut(t, ConvertFromDashy, "pageInfo: {title: Lab}\npages:\n  - {name: "+long+", path: \""+longURL+"\"}\nsections:\n  - name: A\n    items:\n      - {title: X, url: \"https://x.example\"}\n")
	if got != "" {
		t.Errorf("a Dashy page listed as cut: %q", got)
	}
}
