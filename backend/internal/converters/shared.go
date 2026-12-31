package converters

import (
	"bytes"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/models"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	xhtml "golang.org/x/net/html"
)

// What Homer, Dashy and Heimdall share on import (Task 144): the header links become a "Links"
// folder at the top of the tab, and a message becomes a note.

// MaxNoteRunes is the longest note body HOPS saves (api maxDescriptionRunes); a longer message is
// cut there, and the result says so.
const MaxNoteRunes = 2000

// headerLink is one of the other dashboard's header links (Homer links, Dashy navLinks).
type headerLink struct {
	name, url, icon, target string
}

// newFolderName is the name HOPS gives a new folder made in edit mode (the browser's blankFolder, in
// frontend/src/lib/editor/editorActions.ts), and so a Homer group's or Dashy section's when it has none (Task 5.A6b).
const newFolderName = "New folder"

// folderName is a Homer group's or Dashy section's name as its folder's: its own, or newFolderName when it has none.
func folderName(name string) string {
	if n := strings.TrimSpace(name); n != "" {
		return n
	}
	return newFolderName
}

// otherPageWhy is why a link to another page of the old dashboard ("#page") isn't brought in.
const otherPageWhy = "it opens another page of the old dashboard, which lives in its own file"

// linkProblem is why a link in a message's text isn't written out after its words, or "": only a web address (http
// or https) is (htmlToText).
func linkProblem(raw string) string {
	raw = strings.TrimSpace(raw)
	switch {
	case raw == "":
		return "it has no address"
	case strings.HasPrefix(raw, "#"):
		return otherPageWhy
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "its address isn't a web address HOPS can open"
	}
	return ""
}

// TileAddressProblem is why an address can't be a tile's, in plain words ("it has no address", or
// that HOPS can't open it), or "" when it can. It is the rule a saved tile is checked by
// (configdoc.ValidTileURL), so a tile an importer keeps never fails the save checks after it, and one
// unusable address leaves out only its own tile, never the whole file (Task 151).
func TileAddressProblem(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "it has no address"
	}
	if configdoc.ValidTileURL(s) {
		return ""
	}
	// Never a password or key in a message (Task 166): the address is quoted without them.
	shown := configdoc.MaskURLSecrets(s)
	if c, cut := capRunes(shown, 60); cut {
		shown = c + "…"
	}
	return fmt.Sprintf("its address %s isn't one HOPS can open (a web address, or one starting ssh://, ftp:// or mailto:)", plainerr.Quoted(shown))
}

// unopenable collects, over one import, the items left out because their address can't be a tile's.
type unopenable struct {
	items   []string
	folders []string // folders not made because every item in them was left out
}

// keep reports whether an item with this address can be a tile; when it can't, the item is listed
// with why.
func (u *unopenable) keep(name, address string) bool {
	why := TileAddressProblem(address)
	if why == "" {
		return true
	}
	u.items = append(u.items, quotedName(name)+": "+why)
	return false
}

// listed is the tiles (what: "tile", or Heimdall's "app") left out for their address, counted, each with why:
// `1 tile with an address HOPS can't open: "Bad": its address …`.
func (u *unopenable) listed(what string) string {
	const max = 8
	shown := strings.Join(u.items[:min(len(u.items), max)], "; ")
	if len(u.items) > max {
		shown += "; and " + counted.Text(len(u.items)-max) + " more"
	}
	return fmt.Sprintf("%s with an address HOPS can't open: %s.", countNoun(len(u.items), what), shown)
}

// notes is the result's line for the tiles (what: "tile", or Heimdall's "app") left out, or nil.
func (u *unopenable) notes(what string) []Note {
	if len(u.items) == 0 {
		return nil
	}
	folders := ""
	if len(u.folders) > 0 {
		in := "it"
		if len(u.folders) > 1 {
			in = "each"
		}
		folders = fmt.Sprintf(" No folder was made for %s, because every %s in %s was left out: %s.", countNoun(len(u.folders), "folder"), what, in, noteList(u.folders))
	}
	// The HOPS-file import's words for the same fact (review 3.6c list r14, R14-1; tenet 12).
	return []Note{checkNote(fmt.Sprintf("Not brought in: %s%s %s", u.listed(what), folders, addTileAdvice))}
}

// linksFolder makes the "Links" folder from the header links (nil when none can be a tile), and
// lists each link left out with why. openMode turns a link's target into how the tile opens.
func linksFolder(links []headerLink, icons *iconTally, budget *importBudget, openMode func(target string) string) (*models.Group, []string, error) {
	g := &models.Group{ID: "group-links", Name: "Links", Entries: make([]models.Entry, 0)}
	if err := budget.folder(*g); err != nil {
		return nil, nil, err
	}
	var left []string
	for i, l := range links {
		name := strings.TrimSpace(l.name)
		if name == "" {
			// Named from its address without a password or key (Task 166 review, I2): the name is shown
			// to every viewer and never stripped later.
			name = configdoc.MaskURLSecrets(strings.TrimSpace(l.url))
		}
		// The tiles' own address rule (TileAddressProblem), so an address is kept or left out the same in the header
		// and in a folder (Task 5.A6b); a link to another page of the old dashboard says so, with its address.
		if raw := strings.TrimSpace(l.url); strings.HasPrefix(raw, "#") {
			label := quotedName(name)
			if u := configdoc.MaskURLSecrets(raw); u != name {
				label = fmt.Sprintf("%s (%s)", label, u)
			}
			left = append(left, fmt.Sprintf("%s: %s", label, otherPageWhy))
			continue
		}
		if why := TileAddressProblem(l.url); why != "" {
			left = append(left, fmt.Sprintf("%s: %s", quotedName(name), why))
			continue
		}
		icon, iconURL := icons.tile(name, l.icon)
		e := models.Entry{
			ID: fmt.Sprintf("entry-link-%d", i), Name: name, URL: strings.TrimSpace(l.url), Icon: icon, IconURL: iconURL,
			OpenMode: openMode(l.target), Size: "medium", Order: len(g.Entries), StatusCheck: statusOff(),
		}
		if err := budget.tile(e); err != nil {
			return nil, nil, err
		}
		g.Entries = append(g.Entries, e)
	}
	if len(g.Entries) == 0 {
		return nil, left, nil
	}
	return g, left, nil
}

// linksNote is the result's line for header links left out, or nil, with the HOPS-file import's words for adding one
// (review 3.6c list r15, R15-1).
func linksNote(whose string, left []string) []Note {
	if len(left) == 0 {
		return nil
	}
	return []Note{checkNote(fmt.Sprintf("Not brought in: %s header links that can't be tiles: %s. %s", whose, strings.Join(left, "; "), addTileAdvice))}
}

// noteTile is a note: heading and body text.
func noteTile(id, heading, body string) models.Entry {
	// Off like every imported tile (a note is never checked anyway).
	return models.Entry{ID: id, Type: "note", Name: heading, Description: body, Size: "medium", OpenMode: "newtab", StatusCheck: statusOff()}
}

// capNote cuts a note body to MaxNoteRunes (at a line or word end where it can); cut is true when
// it had to.
func capNote(s string) (string, bool) {
	if utf8.RuneCountInString(s) <= MaxNoteRunes {
		return s, false
	}
	r := []rune(s)[:MaxNoteRunes-1]
	out := string(r)
	if i := strings.LastIndexAny(out, "\n "); i > MaxNoteRunes/2 {
		out = out[:i]
	}
	return strings.TrimRight(out, " \n") + "…", true
}

// maxHTMLTextBytes is where htmlToText stops: well past what a note holds (MaxNoteRunes runes of up
// to 4 bytes each), so the rest of a huge message is never worked on.
const maxHTMLTextBytes = 4*MaxNoteRunes + 64

// htmlToText turns a message's HTML into a note's plain text: <br> and the end of a paragraph or
// block are a new line, a link <a href=u>t</a> is "t (u)" (only "u" when t is u, or t is empty),
// entities are decoded, and every other tag is dropped, with the contents of <script> and <style>.
// No raw HTML is ever kept. The work is linear: the tokenizer reads each byte once, the output is
// only ever appended to or cut back (never copied again), and reading stops once the text is past
// what a note can hold; cut is true then.
func htmlToText(s string) (text string, cut bool) {
	z := xhtml.NewTokenizer(strings.NewReader(s))
	buf := make([]byte, 0, 256)
	var href string
	inLink := false
	linkStart := 0
	skip := 0 // inside <script> or <style>
	last := func() byte {
		if len(buf) == 0 {
			return 0
		}
		return buf[len(buf)-1]
	}
	newline := func() {
		if len(buf) > 0 && last() != '\n' {
			buf = append(buf, '\n')
		}
	}
	for {
		if len(buf) > maxHTMLTextBytes {
			return tidyText(string(buf)), true
		}
		tt := z.Next()
		switch tt {
		case xhtml.ErrorToken:
			return tidyText(string(buf)), false
		case xhtml.TextToken:
			if skip == 0 {
				raw := z.Raw()
				lead, trail := len(raw) > 0 && isSpace(raw[0]), len(raw) > 0 && isSpace(raw[len(raw)-1])
				words := strings.Join(strings.Fields(string(z.Text())), " ")
				if lead && len(buf) > 0 && last() != ' ' && last() != '\n' {
					buf = append(buf, ' ')
				}
				buf = append(buf, words...)
				if trail && words != "" {
					buf = append(buf, ' ')
				}
			}
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken, xhtml.EndTagToken:
			name, hasAttr := z.TagName()
			tag := string(name)
			end := tt == xhtml.EndTagToken
			switch tag {
			case "script", "style":
				if tt == xhtml.StartTagToken {
					skip++
				} else if end && skip > 0 {
					skip--
				}
			case "br":
				buf = append(buf, '\n')
			case "p", "div", "li", "ul", "ol", "h1", "h2", "h3", "h4", "h5", "h6", "tr", "blockquote", "pre", "hr", "table":
				newline()
			case "a":
				if !end {
					href, inLink, linkStart = "", true, len(buf)
					for hasAttr {
						var k, v []byte
						k, v, hasAttr = z.TagAttr()
						if string(k) == "href" {
							href = strings.TrimSpace(string(v))
						}
					}
				} else if inLink {
					inLink = false
					linkText := strings.TrimSpace(string(buf[linkStart:]))
					if href != "" && linkProblem(href) == "" && linkText != href {
						if linkText == "" {
							// No text: the address stands in its place (cut back, never copied).
							buf = bytes.TrimRight(buf[:linkStart], " ")
							if len(buf) > 0 && last() != '\n' {
								buf = append(buf, ' ')
							}
							buf = append(buf, href...)
						} else {
							buf = append(buf, " ("+href+")"...)
						}
					}
				}
			}
		}
	}
}

// isSpace: a text run that starts or ends with white space keeps one space there ("a <b>b</b>").
func isSpace(c byte) bool { return c == ' ' || c == '\n' || c == '\t' || c == '\r' }

// tidyText trims each line and drops empty lines at the ends and runs of more than one.
func tidyText(s string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" && (len(out) == 0 || out[len(out)-1] == "") {
			continue
		}
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
