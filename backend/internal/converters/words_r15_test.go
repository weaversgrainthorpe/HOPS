package converters

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Review 3.6c list r14, R14-1 (R6: never "item" or "entry"; tenet 12: one sentence for one fact): a tile left out for its
// address is said in the HOPS-file import's words, in every converter's note and refusal.

const unopenableJS = `its address "javascript:alert(1)" isn't one HOPS can open (a web address, or one starting ssh://, ftp:// or mailto:)`
const addOne = " To add one, make a tile in edit mode and give it an address HOPS can open."

// The refusal of a file none of whose tiles can open asks for no tile on a dashboard that was never made, and names no
// folder that wasn't made (review 3.6c list r16, R16-6): it says how to import the file.
const changeThem = " To import it, change those addresses in the file, then import it again."

func refusal(t *testing.T, err error) string {
	t.Helper()
	var fe *FormatError
	if !errors.As(err, &fe) {
		t.Fatalf("want a refusal, got %v", err)
	}
	return fe.Error()
}

func TestConverterLinesSayTileNotItem(t *testing.T) {
	// The nameless Dashy tile (names_r14_test's file), exact.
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
	n := noteWith(t, notes, "with an address HOPS can't open")
	t.Logf("IMPORT note (Dashy, a nameless tile left out): %s", n)
	if want := `Not brought in: 1 tile with an address HOPS can't open: "Untitled": ` + unopenableJS + "." + addOne; n != want {
		t.Errorf("Dashy nameless:\n got %q\nwant %q", n, want)
	}

	// A Homer folder whose every link has an address HOPS can't open.
	_, notes, err = ConvertFromHomer([]byte(`title: Lab
services:
  - name: Group
    items:
      - {name: Bad, url: "javascript:alert(1)"}
  - name: Fine
    items:
      - {name: Good, url: "https://a.example"}
`))
	if err != nil {
		t.Fatal(err)
	}
	n = noteWith(t, notes, "with an address HOPS can't open")
	t.Logf("IMPORT note (Homer, a folder whose every tile was left out): %s", n)
	if want := `Not brought in: 1 tile with an address HOPS can't open: "Bad": ` + unopenableJS + `. No folder was made for 1 folder, because every tile in it was left out: "Group".` + addOne; n != want {
		t.Errorf("Homer folder:\n got %q\nwant %q", n, want)
	}

	// Every tile of the file left out: the refusal.
	_, _, err = ConvertFromDashy([]byte(`pageInfo: {title: Lab}
sections:
  - name: A
    items:
      - {title: Bad, url: "javascript:alert(1)"}
`))
	r := refusal(t, err)
	t.Logf("IMPORT refusal (Dashy, no tile HOPS can open): %s", r)
	if want := `HOPS read this Dashy file, but none of its tiles has an address HOPS can open, so there is nothing to import. 1 tile with an address HOPS can't open: "Bad": ` + unopenableJS + `.` + changeThem; r != want {
		t.Errorf("Dashy refusal:\n got %q\nwant %q", r, want)
	}
	_, _, err = ConvertFromHomer([]byte(`title: Lab
services:
  - name: A
    items:
      - {name: Bad, url: "javascript:alert(1)"}
`))
	r = refusal(t, err)
	t.Logf("IMPORT refusal (Homer, no tile HOPS can open): %s", r)
	if want := `HOPS read this Homer file, but none of its tiles has an address HOPS can open, so there is nothing to import. 1 tile with an address HOPS can't open: "Bad": ` + unopenableJS + `.` + changeThem; r != want {
		t.Errorf("Homer refusal:\n got %q\nwant %q", r, want)
	}

	// The two empty files.
	_, _, err = ConvertFromHomer([]byte("title: Lab\nservices: []\n"))
	r = refusal(t, err)
	t.Logf("IMPORT refusal (Homer, empty): %s", r)
	if want := "HOPS read this Homer file, but it is empty: it has no services with links in them, no header links and no message, so there is nothing to import."; r != want {
		t.Errorf("Homer empty:\n got %q\nwant %q", r, want)
	}
	_, _, err = ConvertFromDashy([]byte("pageInfo: {title: Lab}\nsections: []\n"))
	r = refusal(t, err)
	t.Logf("IMPORT refusal (Dashy, empty): %s", r)
	if want := "HOPS read this Dashy file, but it is empty: it has no sections with links in them (a section with only widgets has nothing HOPS can show) and no header links, so there is nothing to import."; r != want {
		t.Errorf("Dashy empty:\n got %q\nwant %q", r, want)
	}

	// A JSON list that isn't Heimdall's apps.
	_, err = DetectFormat([]byte(`[{"name": "x"}, {"name": "y"}]`))
	r = refusal(t, err)
	t.Logf("IMPORT refusal (a list, not Heimdall's apps): %s", r)
	if want := "HOPS read the file, but it isn't a dashboard file HOPS knows. It looked for " + lookedFor + ". This file is a list, but not of Heimdall's apps."; r != want {
		t.Errorf("list:\n got %q\nwant %q", r, want)
	}
}

// Every note and refusal the converters give for their own fixtures (each logged, for the every-line list) says
// "tile", "link" or "app", never "item" or "entry".
func TestNoConverterLineOverTheFixturesSaysItemOrEntry(t *testing.T) {
	bad := regexp.MustCompile(`\b(item|items|entry|entries)\b`)
	files, _ := filepath.Glob("testdata/*")
	more, _ := filepath.Glob("testdata/heimdall/*")
	files = append(files, more...)
	read := 0
	for _, f := range files {
		if st, err := os.Stat(f); err != nil || st.IsDir() {
			continue
		}
		var data []byte
		if strings.HasSuffix(f, ".sql") {
			data = heimdallFromSQL(t, filepath.Base(f))
		} else {
			var err error
			if data, err = os.ReadFile(f); err != nil {
				t.Fatal(err)
			}
		}
		var notes []Note
		var err error
		format, derr := DetectFormat(data)
		switch {
		case derr != nil:
			err = derr
		case format == "homer":
			_, notes, err = ConvertFromHomer(data)
		case format == "dashy":
			_, notes, err = ConvertFromDashy(data)
		case format == "heimdall":
			_, notes, err = ConvertFromHeimdall(data)
		case format == "heimdall-sqlite":
			_, notes, err = ConvertFromHeimdallSQLite(data)
		default:
			continue
		}
		read++
		// Review 3.6c list r15, R15-1 (R29 5–7): every note says what to do next, or that there is nothing to do.
		for _, l := range texts(notes) {
			if !strings.HasSuffix(l, "Nothing to do.") && !strings.Contains(l, "To ") {
				t.Errorf("%s: a note says neither what to do nor \"Nothing to do.\": %s", filepath.Base(f), l)
			}
		}
		// The flag set where the note is worded agrees with its words: under Nothing to do exactly when it says so.
		for _, n := range notes {
			if n.NothingToDo != strings.HasSuffix(n.Text, "Nothing to do.") {
				t.Errorf("%s: flagged needs-nothing %v, but the note reads: %s", filepath.Base(f), n.NothingToDo, n.Text)
			}
		}
		lines := texts(notes)
		if err != nil {
			lines = append(lines, err.Error())
		}
		for _, l := range lines {
			t.Logf("IMPORT note (%s, %s): %s", format, filepath.Base(f), l)
			if bad.MatchString(l) {
				t.Errorf("%s says item or entry: %s", filepath.Base(f), l)
			}
		}
	}
	t.Logf("read %d fixtures", read)
	if read < 15 {
		t.Errorf("read only %d fixtures", read)
	}
}
