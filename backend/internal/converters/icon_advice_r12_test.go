package converters

import (
	"strings"
	"testing"
)

// Review 3.6c list r11, R11-5 (R5, tenet 12: one click path; R29 7): a note about icons HOPS couldn't bring in ends
// with the clicks every other line gives, naming the button that is on screen (Edit icon for a tile, Choose an icon
// for a folder that has none), never "open the tile's dialog in edit mode and use Icon".
const (
	wantIconAdvice = "Each got the plain icon, or one matched by its name when Auto-match icons is ticked. To choose " +
		"another: open the dashboard, click the pencil in the top bar, then the tile's pencil, and click Edit icon."
	wantFolderIconAdvice = "Each tile got the plain icon, or one matched by its name when Auto-match icons is ticked, " +
		"and each folder has no icon. To choose one: open the dashboard, click the pencil in the top bar, then the " +
		"tile's pencil and click Edit icon, or the folder's pencil and click Choose an icon."
)

func TestIconNotesEndWithTheClicks(t *testing.T) {
	// Dashy: icons for tiles HOPS can't draw.
	_, notes, err := ConvertFromDashy([]byte(`pageInfo: {title: Icons}
sections:
  - name: A
    items:
      - {title: Rocket, url: "https://b.example", icon: "🚀"}
`))
	if err != nil {
		t.Fatal(err)
	}
	n := noteWith(t, notes, "Not brought in: icons for 1 tile")
	t.Logf("IMPORT note (Dashy, an icon HOPS can't draw): %s", n)
	if want := "Not brought in: icons for 1 tile, because HOPS can't draw them (an emoji): \"Rocket\". " + wantIconAdvice; n != want {
		t.Errorf("Dashy:\n got %q\nwant %q", n, want)
	}

	// Heimdall: icons uploaded to Heimdall.
	_, notes = convertFixture(t, "heimdall-leftout.json", ConvertFromHeimdall)
	n = noteWith(t, notes, "Not brought in: icons uploaded to Heimdall for 2 apps")
	t.Logf("IMPORT note (Heimdall, uploaded icons): %s", n)
	if !strings.HasSuffix(n, `: "Iconed", "Enhanced". `+wantIconAdvice) {
		t.Errorf("Heimdall:\n got %q\nwant it to end %q", n, `: "Iconed", "Enhanced". `+wantIconAdvice)
	}

	// Homer: a folder's icon on the old server.
	_, notes = convertFixture(t, "homer-leftout.yml", ConvertFromHomer)
	n = noteWith(t, notes, "Not brought in: icons for 1 folder")
	t.Logf("IMPORT note (Homer, a folder's icon): %s", n)
	if !strings.HasSuffix(n, `server): "Apps". `+wantFolderIconAdvice) {
		t.Errorf("Homer folder:\n got %q\nwant it to end %q", n, `server): "Apps". `+wantFolderIconAdvice)
	}
	for _, all := range [][]string{notes} {
		if s := strings.Join(all, "\n"); strings.Contains(s, "use Icon") || strings.Contains(s, "dialog in edit mode and use Icon") {
			t.Errorf("a note still says \"use Icon\":\n%s", s)
		}
	}
}
