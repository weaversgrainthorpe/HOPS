package converters

import (
	"strings"
	"testing"
)

// Review 3.6c list r13, R13-4 (R7: double quotes around names; R29 2; the controller's rule: a nameless thing is
// "Untitled", never "(no name)"): every name a converter's note lists is in double quotes.
func TestConverterNotesQuoteNamesAndSayUntitled(t *testing.T) {
	// Dashy: an emoji icon HOPS can't draw.
	_, notes, err := ConvertFromDashy([]byte(`pageInfo: {title: Icons}
sections:
  - name: A
    items:
      - {title: Rocket, url: "https://b.example", icon: "🚀"}
      - {url: "javascript:alert(1)"}
`))
	if err != nil {
		t.Fatal(err)
	}
	n := noteWith(t, notes, "Not brought in: the icon for 1 tile")
	t.Logf("IMPORT note (Dashy, an icon HOPS can't draw): %s", n)
	if want := `Not brought in: the icon for 1 tile, because HOPS can't draw it (an emoji): "Rocket". ` + wantIconAdvice; n != want {
		t.Errorf("Dashy emoji:\n got %q\nwant %q", n, want)
	}
	// A nameless tile left out for its address.
	n = noteWith(t, notes, "with an address HOPS can't open")
	t.Logf("IMPORT note (Dashy, a nameless tile left out): %s", n)
	if !strings.Contains(n, `open: "Untitled": its address`) {
		t.Errorf("Dashy nameless: %q", n)
	}

	// Heimdall: icons uploaded to Heimdall.
	_, notes = convertFixtureNotes(t, "heimdall-leftout.json", ConvertFromHeimdall)
	n = noteWith(t, notes, "Not brought in: icons uploaded to Heimdall for 2 apps")
	t.Logf("IMPORT note (Heimdall, uploaded icons): %s", n)
	if want := `: "Iconed", "Enhanced". ` + wantIconsAdvice; !strings.HasSuffix(n, want) {
		t.Errorf("Heimdall:\n got %q\nwant it to end %q", n, want)
	}

	// Homer: a folder's icon on the old server.
	_, notes = convertFixtureNotes(t, "homer-leftout.yml", ConvertFromHomer)
	n = noteWith(t, notes, "Not brought in: the icon for 1 folder")
	if want := `server): "Apps". ` + wantFolderIconAdvice; !strings.HasSuffix(n, want) {
		t.Errorf("Homer folder:\n got %q\nwant it to end %q", n, want)
	}
	for _, all := range texts(notes) {
		if strings.Contains(all, "(no name)") {
			t.Errorf("a note says (no name): %s", all)
		}
	}
}

// The composite entries (a name and what it had) quote the name only; a blank name is "Untitled".
func TestConverterNoteEntriesQuoteTheName(t *testing.T) {
	var others []string
	homerOpenMode("Plex", "_top", &others)
	dashyOpenMode("", "modal", &others)
	if got := noteListAsIs(others); got != `"Plex" (_top), "Untitled" (modal)` {
		t.Errorf("open modes: %q", got)
	}
	var f importFields
	f.note("", "name", atTile)
	if got := noteListAsIs(f.cut); got != `"Untitled" (name)` {
		t.Errorf("cut: %q", got)
	}
	if got := noteList([]string{"A", " ", strings.Repeat("x", 90)}); got != `"A", "Untitled", "`+strings.Repeat("x", 80)+`…"` {
		t.Errorf("noteList: %q", got)
	}
}
