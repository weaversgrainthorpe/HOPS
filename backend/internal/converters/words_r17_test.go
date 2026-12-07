package converters

import (
	"errors"
	"strings"
	"testing"
)

// Review 3.6c list r16. A file refused for its depth is never called "too big", and the alias words are the reader's
// (R16-1); the cut note says what to check only when an address was cut, and five reworded notes are tested exactly and
// logged so the "Every line" list carries them (R16-3).

// R16-1: the refusal's own words, true of size and depth alike.
func TestDepthRefusalIsNotTooBig(t *testing.T) {
	deepJSON := strings.Repeat("[", MaxImportDepth+1) + strings.Repeat("]", MaxImportDepth+1)
	err := CheckImportLimits([]byte(deepJSON))
	if !errors.Is(err, ErrImportTooLarge) {
		t.Fatalf("want refused, got %v", err)
	}
	t.Logf("IMPORT refusal (JSON, nested 65 deep): %s", err)
	if want := "the file is more than HOPS can import: it is nested more than 64 levels deep"; err.Error() != want {
		t.Errorf("JSON:\n got %q\nwant %q", err.Error(), want)
	}

	deepYAML := "a: " + strings.Repeat("[", MaxImportDepth+1) + strings.Repeat("]", MaxImportDepth+1) + "\n"
	err = CheckImportLimits([]byte(deepYAML))
	if !errors.Is(err, ErrImportTooLarge) {
		t.Fatalf("want refused, got %v", err)
	}
	t.Logf("IMPORT refusal (YAML, nested 65 deep): %s", err)
	if want := "the file is more than HOPS can import: it is nested more than 64 levels deep, or one of its repeated parts (YAML aliases) refers to itself"; err.Error() != want {
		t.Errorf("YAML:\n got %q\nwant %q", err.Error(), want)
	}

	// A 1 MB text repeated by aliases 10 times: 9 MB more than the file, over the 8 MB it may add.
	big := strings.Repeat("x", 1<<20)
	y := "a: &a " + big + "\nb: [*a, *a, *a, *a, *a, *a, *a, *a, *a, *a]\n"
	err = CheckImportLimits([]byte(y))
	if !errors.Is(err, ErrImportTooLarge) {
		t.Fatalf("want refused, got %v", err)
	}
	t.Logf("IMPORT refusal (YAML, aliases written out): %s", err)
	if want := "the file is more than HOPS can import: its text comes to more than 9 MB once its repeated parts (YAML aliases) are written out (8 MB more than the file itself)"; err.Error() != want {
		t.Errorf("aliases:\n got %q\nwant %q", err.Error(), want)
	}
}

// R16-3: the cut note says "A cut address may no longer open the page it did" only when an address was cut.
func TestCutNoteSaysAddressOnlyWhenOneWasCut(t *testing.T) {
	const limits = "Cut to HOPS's limits (names 200 characters, descriptions 2,000, addresses 2,048): "
	long := strings.Repeat("n", MaxImportNameRunes+1)
	cutName := strings.Repeat("n", MaxImportNameRunes)
	_, notes, err := ConvertFromHomer([]byte("title: t\nservices:\n  - name: G\n    items:\n      - {name: " + long + ", url: \"https://a.example\"}\n"))
	if err != nil {
		t.Fatal(err)
	}
	got := noteWith(t, notes, "Cut to HOPS's limits")
	t.Logf("IMPORT note (Homer, a name cut): %s", strings.Replace(got, cutName, "nnn…", 1))
	if want := limits + `"` + cutName[:60] + `" (name). To change one: ` + tilePencil + "."; got != want {
		t.Errorf("name cut:\n got %q\nwant %q", got, want)
	}

	longURL := "https://a.example/" + strings.Repeat("u", MaxImportURLBytes)
	_, notes, err = ConvertFromHomer([]byte("title: t\nservices:\n  - name: G\n    items:\n      - {name: Long, url: \"" + longURL + "\"}\n"))
	if err != nil {
		t.Fatal(err)
	}
	got = noteWith(t, notes, "Cut to HOPS's limits")
	t.Logf("IMPORT note (Homer, an address cut): %s", got)
	if want := limits + `"Long" (address). A cut address may no longer open the page it did. To check one: ` + tilePencil + "."; got != want {
		t.Errorf("address cut:\n got %q\nwant %q", got, want)
	}
}

// R16-3: Homer's message notes, exact.
func TestHomerMessageNotesExact(t *testing.T) {
	_, notes, err := ConvertFromHomer([]byte("title: t\nmessage:\n  title: News\n  url: \"https://m.example/msg.json\"\n  content: hello\nservices:\n  - name: G\n    items:\n      - {name: A, url: \"https://a.example\"}\n"))
	if err != nil {
		t.Fatal(err)
	}
	got := noteWith(t, notes, "Not brought in: Homer's message from an address")
	t.Logf("IMPORT note (Homer, a message from an address): %s", got)
	if want := "Not brought in: Homer's message from an address (Homer read it from that address each time; a HOPS note holds its own text). To show its text, make a note in edit mode and type it in."; got != want {
		t.Errorf("message from an address:\n got %q\nwant %q", got, want)
	}

	_, notes, err = ConvertFromHomer([]byte("title: t\nmessage:\n  title: News\n  content: " + strings.Repeat("w", MaxNoteRunes+10) + "\nservices:\n  - name: G\n    items:\n      - {name: A, url: \"https://a.example\"}\n"))
	if err != nil {
		t.Fatal(err)
	}
	got = noteWith(t, notes, "Homer's message was longer")
	t.Logf("IMPORT note (Homer, a message too long): %s", got)
	if want := "Homer's message was longer than a HOPS note holds (2,000 characters): the note has its start. To keep the rest, copy it from Homer's config.yml into another note in edit mode."; got != want {
		t.Errorf("message too long:\n got %q\nwant %q", got, want)
	}
}

// R16-3: Dashy's grouped links inside grouped links, and its other pages (one and several), exact.
func TestDashyNestedAndPagesNotesExact(t *testing.T) {
	_, notes, err := ConvertFromDashy([]byte(`pageInfo: {title: Lab}
sections:
  - name: A
    items:
      - title: Group
        subItems:
          - title: Inner
            url: "https://i.example"
            subItems:
              - {title: Deep, url: "https://d.example"}
          - {title: Plain, url: "https://p.example"}
`))
	if err != nil {
		t.Fatal(err)
	}
	got := noteWith(t, notes, "Not brought in: grouped links inside grouped links")
	t.Logf("IMPORT note (Dashy, grouped links inside grouped links): %s", got)
	if want := `Not brought in: grouped links inside grouped links on 1 tile: "Inner". To add one, make a tile in edit mode and give it the link's address.`; got != want {
		t.Errorf("nested:\n got %q\nwant %q", got, want)
	}

	pages := func(list string) string {
		t.Helper()
		_, notes, err := ConvertFromDashy([]byte("pageInfo: {title: Lab}\npages:\n" + list + "sections:\n  - name: A\n    items:\n      - {title: X, url: \"https://x.example\"}\n"))
		if err != nil {
			t.Fatal(err)
		}
		return noteWith(t, notes, "This file links")
	}
	got = pages("  - {name: Media, path: media.yml}\n")
	t.Logf("IMPORT note (Dashy, one other page): %s", got)
	if want := `This file links 1 other Dashy page, which is in a file of its own: "Media". To bring it in, import that file too.`; got != want {
		t.Errorf("one page:\n got %q\nwant %q", got, want)
	}
	got = pages("  - {name: Media, path: media.yml}\n  - {name: Tools, path: tools.yml}\n")
	t.Logf("IMPORT note (Dashy, two other pages): %s", got)
	if want := `This file links 2 other Dashy pages, each in a file of its own: "Media", "Tools". To bring them in, import each of those files too.`; got != want {
		t.Errorf("two pages:\n got %q\nwant %q", got, want)
	}
}
