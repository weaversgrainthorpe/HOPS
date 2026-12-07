package converters

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestHTMLToText(t *testing.T) {
	cases := []struct{ in, want string }{
		{"plain text", "plain text"},
		{"one<br>two<br/>three<BR />four", "one\ntwo\nthree\nfour"},
		{"see <a href='https://x.example/a'>the docs</a> now", "see the docs (https://x.example/a) now"},
		{`<a href="https://x.example">https://x.example</a>`, "https://x.example"},
		// A link that isn't a web address keeps its text only.
		{`<a href="javascript:alert(1)">click</a>`, "click"},
		{`<p>First</p><p>Second</p>`, "First\nSecond"},
		{`<b>bold</b> and <i>it</i><span class="x">s</span>`, "bold and its"},
		{`a<script>alert("x")</script>b<style>p{}</style>c`, "abc"},
		{`Tom &amp; Jerry &lt;3`, "Tom & Jerry <3"},
		{`<img src=x onerror=alert(1)>left`, "left"},
		{`unclosed <a href="https://x.example">link`, "unclosed link"},
		{"", ""},
	}
	for _, c := range cases {
		if got, _ := htmlToText(c.in); got != c.want {
			t.Errorf("htmlToText(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	// Never any raw HTML out, whatever comes in.
	for _, in := range []string{"<<script>>", "<a href='x'<b>", "<!-- <a> -->x", "<![CDATA[<b>]]>", "<div <p>>"} {
		if got, _ := htmlToText(in); strings.ContainsAny(got, "<>") && !strings.Contains(in, "&lt;") {
			if strings.Contains(got, "<a") || strings.Contains(got, "<b") || strings.Contains(got, "<p") || strings.Contains(got, "<s") {
				t.Errorf("htmlToText(%q) kept a tag: %q", in, got)
			}
		}
	}
}

// htmlToText is linear and stops at what a note can hold (review I2): a message of a few MB of
// links is read in well under a second, and a link-heavy one that adds no text grows linearly.
func TestHTMLToTextIsBounded(t *testing.T) {
	big := strings.Repeat(`<a href="http://a.example/x"></a>`, 120_000) // about 4 MB, every link adds text
	start := time.Now()
	out, cut := htmlToText(big)
	if d := time.Since(start); d > 200*time.Millisecond {
		t.Errorf("4 MB of links took %v", d)
	}
	if !cut || len(out) > maxHTMLTextBytes+200 {
		t.Errorf("not stopped at the cap: %d bytes, cut %v", len(out), cut)
	}
	if note, c := capNote(out); !c || utf8.RuneCountInString(note) > MaxNoteRunes {
		t.Errorf("note not capped: %d runes", utf8.RuneCountInString(note))
	}
	// Links that add nothing (not web addresses) are read to the end: twice the input, about twice
	// the time (quadratic work would be four times).
	timeOf := func(n int) time.Duration {
		in := strings.Repeat(`<a href="javascript:x"> </a><b>`, n)
		best := time.Hour
		for i := 0; i < 3; i++ {
			s := time.Now()
			htmlToText(in)
			if d := time.Since(s); d < best {
				best = d
			}
		}
		return best
	}
	small, large := timeOf(50_000), timeOf(200_000)
	if large > 8*small+20*time.Millisecond {
		t.Errorf("4x the input took %v vs %v: not linear", large, small)
	}
}

func TestCapNote(t *testing.T) {
	short, cut := capNote("hello")
	if short != "hello" || cut {
		t.Errorf("short: %q %v", short, cut)
	}
	long, cut := capNote(strings.Repeat("word ", 1000))
	if !cut || utf8.RuneCountInString(long) > MaxNoteRunes || !strings.HasSuffix(long, "…") {
		t.Errorf("long: %d runes, cut %v", utf8.RuneCountInString(long), cut)
	}
}

func TestLinkProblem(t *testing.T) {
	for in, ok := range map[string]bool{
		"https://x.example": true, "http://x.example/a?b": true,
		"#additional-page": false, "": false, "/local/path": false, "javascript:alert(1)": false, "ftp://x.example": false,
	} {
		if (linkProblem(in) == "") != ok {
			t.Errorf("linkProblem(%q) = %q", in, linkProblem(in))
		}
	}
}

// Homer's header links: a #page link (another Homer page) is named as left out, with why.
func TestHomerLinksLeftOut(t *testing.T) {
	yml := []byte(`
title: T
links:
  - name: "Page two"
    icon: "fas fa-file-alt"
    url: "#additional-page"
  - name: "Docs"
    icon: "fas fa-file-alt"
    url: "https://docs.example"
    target: "_self"
services:
  - name: G
    items:
      - name: A
        url: https://a.example
`)
	d, notes := convertFixtureBytes(t, yml, ConvertFromHomer)
	links := folderNamed(t, d, "Links")
	if len(links.Entries) != 1 {
		t.Fatalf("links: %+v", links.Entries)
	}
	if e := links.Entries[0]; e.Name != "Docs" || e.Icon != "fa6-solid:file-lines" || e.OpenMode != "sametab" {
		t.Errorf("Docs: %+v", e)
	}
	notesContain(t, notes, "Not brought in: Homer's header links that can't be tiles: \"Page two\" (#additional-page): it opens another page of the old dashboard, which lives in its own file.")
	// No message: the subtitle-less file makes no note.
	for _, g := range d.Tabs[0].Groups {
		if g.Name == "Message" || g.Name == "Subtitle" {
			t.Errorf("made a %s folder with nothing to say", g.Name)
		}
	}
}

// A remote message is left out with why; a subtitle with no message is a note of its own.
func TestHomerRemoteMessageAndSubtitle(t *testing.T) {
	yml := []byte(`
title: T
subtitle: My homelab
message:
  url: https://msg.example/api
services:
  - name: G
    items:
      - name: A
        url: https://a.example
`)
	d, notes := convertFixtureBytes(t, yml, ConvertFromHomer)
	n := tileNamed(t, folderNamed(t, d, "Subtitle"), "My homelab")
	if n.Type != "note" || n.Description != "" {
		t.Errorf("subtitle note: %+v", n)
	}
	notesContain(t, notes, "Not brought in: Homer's message from an address")
}
