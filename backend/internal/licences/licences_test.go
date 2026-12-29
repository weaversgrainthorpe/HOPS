package licences

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

const run = "run scripts/build-licences.sh and commit what it changes"

// What every copy of HOPS carries: a heading with its version, HOPS's own licence and THIRD_PARTY_NOTICES.md as they are
// now, and the licence texts. Either file changed without the texts written again fails here.
func TestTextIsTheNoticesAndTheLicences(t *testing.T) {
	notices, err := os.ReadFile("../../../THIRD_PARTY_NOTICES.md")
	if err != nil {
		t.Fatal(err)
	}
	own, err := os.ReadFile("../../../LICENSE")
	if err != nil {
		t.Fatal(err)
	}
	text := Text("9.8.7")
	if !strings.HasPrefix(text, "HOPS 9.8.7: licences\nHOPS is MIT licensed. It includes the third-party software, icons, photos and data listed below, each under\n"+
		"its own licence.\n\n"+string(own)+"\n# Third-party notices\n") {
		t.Errorf("it doesn't start with the heading, LICENSE as it is now, then the notices: %s. It starts %q", run, text[:min(len(text), 300)])
	}
	if !strings.Contains(text, string(notices)) {
		t.Errorf("THIRD_PARTY_NOTICES.md has changed since licences.txt was written: %s", run)
	}
}

// Every piece of software in the notices' tables has its licence's text here, at the same version, and no text is for
// software the tables don't name.
func TestEveryPieceOfSoftwareHasItsLicenceText(t *testing.T) {
	notices, texts, ok := strings.Cut(texts, "\nLicence texts\n")
	if !ok {
		t.Fatalf("no licence texts: %s", run)
	}
	_, section, _ := strings.Cut(notices, "<!-- software: start")
	section, _, _ = strings.Cut(section, "<!-- software: end")
	named := map[string]bool{}
	for _, row := range regexp.MustCompile(`(?m)^\| (\S+) \| (v?\d\S*) \|`).FindAllStringSubmatch(section, -1) {
		named[row[1]+" "+row[2]] = true
	}
	if len(named) < 10 {
		t.Fatalf("only %d pieces of software read from the notices", len(named))
	}
	with := map[string]bool{}
	line := strings.Repeat("=", 78) + "\n"
	for i, part := range strings.Split(texts, line) {
		if i%2 == 0 { // a text; the names it is for are the part before
			continue
		}
		for name := range strings.Lines(part) {
			piece, _, _ := strings.Cut(strings.TrimSpace(name), " (")
			with[piece] = true
		}
	}
	for piece := range named {
		if !with[piece] {
			t.Errorf("%s is in the notices and has no licence text: %s", piece, run)
		}
	}
	for piece := range with {
		if !named[piece] && piece != "Material Design Icons" && piece != "Dashboard Icons" {
			t.Errorf("there is a licence text for %s, which the notices don't name: %s", piece, run)
		}
	}
	if !strings.Contains(texts, "Dashboard Icons (Apache License 2.0)\n") || !strings.Contains(texts, "END OF TERMS AND CONDITIONS") {
		t.Error("the Apache License 2.0's own text isn't here for the icon sets under it")
	}
}
