package converters

import (
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"strings"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/models"
)

// What one import may make (Task 144, reviews C2 and C3): ONE mechanism for every importer.
//
//  1. Each text a converter reads is cut to HOPS's own limit for that kind of field as it is read
//     (importFields.text), before anything uses or copies it: names, descriptions, addresses, icon
//     references, tags. A cut is listed in the result.
//  2. A running count of the bytes the dashboard will take (importBudget) is charged as each tile
//     and folder is added, and the import is refused (ErrImportTooLarge) the moment it passes
//     MaxImportOutputBytes: never after building it.
//
// With both, no file (a huge description copied into many tag folders, a YAML alias repeating a big
// string) can make more than a bounded amount, whatever its shape.

// HOPS's own field limits, as the rest of HOPS has them (none invented here):
const (
	// MaxImportNameRunes: a dashboard's or tab's name (api MaxDashboardNameRunes).
	MaxImportNameRunes = 200
	// MaxImportDescriptionRunes: a tile's or folder's description, a note's text (api
	// maxDescriptionRunes, MaxNoteRunes).
	MaxImportDescriptionRunes = MaxNoteRunes
	// MaxImportURLBytes: a tile's address (the frontend's URL_MAX, Add to HOPS's limit).
	MaxImportURLBytes = 2048
	// MaxImportShortRunes: a colour, a target, an app id: short values by nature.
	MaxImportShortRunes = 100
)

// MaxImportOutputBytes is the most one import may make, counted as the JSON bytes it is written as
// (jsonLen) while it is built, its notes included:
// 10 MB, far above a large real dashboard (5,000 tiles of a few hundred bytes each is about 2 MB).
const MaxImportOutputBytes = 10 << 20

// importFields cuts each text to its limit as it is read, and remembers what was cut and where it is changed.
type importFields struct {
	cut        []string         // "Name (description)"
	addressCut bool             // a tile's address was cut: the note says what to check
	at         [placeCount]bool // the kinds of place a cut field belongs to (fieldPlace)
}

// fieldPlace is what a cut field belongs to, so the note says where to change it (review 3.6c list r17, R17-3).
type fieldPlace int

const (
	atTile fieldPlace = iota
	atFolder
	atNote
	atDashboard
	placeCount
)

// placeClicks is, once in edit mode, where to click to change a field of each kind of place: the words of
// store.placePencil.
var placeClicks = [placeCount]string{
	atTile:      "the tile's pencil",
	atFolder:    "the folder's pencil",
	atNote:      "the note's pencil",
	atDashboard: "Dashboard in the bar at the bottom",
}

// capRunes is s cut to at most max runes (a prefix: never a copy of the whole string).
func capRunes(s string, max int) (string, bool) {
	if len(s) <= max { // bytes >= runes: short enough
		return s, false
	}
	n := 0
	for i := range s {
		if n == max {
			return s[:i], true
		}
		n++
	}
	return s, false
}

// capBytes is s cut to at most max bytes, on a character boundary.
func capBytes(s string, max int) (string, bool) {
	if len(s) <= max {
		return s, false
	}
	i := max
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return s[:i], true
}

// text cuts one field of the thing named owner ("a name", "a description", ...), a field of a place of kind at, to its
// limit.
func (f *importFields) text(s string, max int, what, owner string, at fieldPlace) string {
	out, cut := capRunes(s, max)
	if cut {
		f.note(owner, what, at)
	}
	return out
}

// url cuts a tile's address to MaxImportURLBytes.
func (f *importFields) url(s, owner string) string {
	out, cut := capBytes(s, MaxImportURLBytes)
	if cut {
		f.addressCut = true
		f.note(owner, "address", atTile)
	}
	return out
}

// icon cuts an icon reference of a place of kind at to MaxImportURLBytes: listed as an icon, never as an address.
func (f *importFields) icon(s, owner string, at fieldPlace) string {
	out, cut := capBytes(s, MaxImportURLBytes)
	if cut {
		f.note(owner, "icon", at)
	}
	return out
}

func (f *importFields) name(s string, at fieldPlace) string {
	out, cut := capRunes(s, MaxImportNameRunes)
	if cut {
		f.note(out, "name", at)
	}
	return out
}

func (f *importFields) desc(s, owner string, at fieldPlace) string {
	return f.text(s, MaxImportDescriptionRunes, "description", owner, at)
}

func (f *importFields) short(s, owner string, at fieldPlace) string {
	return f.text(s, MaxImportShortRunes, "setting", owner, at)
}

// unlisted cuts a text HOPS never brings in (a Dashy page, the dashboard's logo, Homer's message address): bounded
// like the rest, but not listed as cut, as there is nothing in HOPS to change (its own note says it wasn't brought in).
func unlisted(s string) string {
	out, _ := capBytes(s, MaxImportURLBytes)
	return out
}

func (f *importFields) note(owner, what string, at fieldPlace) {
	owner, _ = capRunes(strings.TrimSpace(owner), 60)
	f.cut = append(f.cut, quotedName(owner)+" ("+what+")")
	f.at[at] = true
}

// notes is the result's line about cut fields, or none.
func (f *importFields) notes() []Note {
	if len(f.cut) == 0 {
		return nil
	}
	// Where to change each: the places the cut fields belong to (review 3.6c list r17, R17-3; R29 4 + 7).
	var places []string
	for at, on := range f.at {
		if on {
			places = append(places, placeClicks[at])
		}
	}
	clicks := "open the dashboard, click the pencil in the top bar, then " + strings.Join(places, ", or ") + "."
	// What may have gone wrong is said only when it can have (review 3.6c list r16, R16-3; R29 4): a cut address may
	// no longer open its page; a cut name or description is only shorter.
	next := "To change one: " + clicks
	if f.addressCut {
		next = "A cut address may no longer open the page it did. To check one: " + clicks
	}
	return []Note{checkNote(fmt.Sprintf("Cut to HOPS's limits (names %s characters, descriptions %s, addresses %s): %s. %s",
		counted.Text(MaxImportNameRunes), counted.Text(MaxImportDescriptionRunes), counted.Text(MaxImportURLBytes), noteListAsIs(f.cut), next))}
}

// importBudget counts the bytes the dashboard will take as it is built.
type importBudget struct{ n int }

// perItem is a tile's or folder's fixed cost in JSON (its keys, id, status check and so on).
const perItem = 256

// charge adds one tile's or folder's texts, counted as the JSON they are written as (jsonLen).
func (b *importBudget) charge(parts ...string) error {
	n := perItem
	for _, p := range parts {
		n += jsonLen(p)
	}
	return b.add(n)
}

// notes charges the result's notes (they go back in the preview and the result too), before they
// are returned.
func (b *importBudget) notes(lines []Note) error {
	n := 0
	for _, l := range lines {
		n += jsonLen(l.Text) + 3 // its quotes and comma
	}
	return b.add(n)
}

func (b *importBudget) add(n int) error {
	b.n += n
	if b.n > MaxImportOutputBytes {
		return tooBig(TooBigSize, "it would make a dashboard of more than %d MB", MaxImportOutputBytes>>20)
	}
	return nil
}

// tile charges one tile, before it is added.
func (b *importBudget) tile(e models.Entry) error {
	return b.charge(e.ID, e.Name, e.URL, e.Icon, e.IconURL, e.Description, e.Color)
}

// folder charges one folder (its own fields; its tiles are charged one by one), before it is added.
func (b *importBudget) folder(g models.Group) error {
	return b.charge(g.ID, g.Name, g.Icon, g.IconURL)
}

// group charges a whole small folder built in one go (the message note, the Links folder).
func (b *importBudget) group(g *models.Group) error {
	if g == nil {
		return nil
	}
	if err := b.folder(*g); err != nil {
		return err
	}
	for _, e := range g.Entries {
		if err := b.tile(e); err != nil {
			return err
		}
	}
	return nil
}

// jsonLen is how many bytes encoding/json writes for s inside its quotes, with its default HTML
// escaping (review I7): '<', '>' and '&', control characters, U+2028 and U+2029 are 6 bytes each
// ("\u003c"); '"', '\\' and \b \f \n \r \t are 2; each byte of invalid UTF-8 is a 3-byte U+FFFD.
// Counting the raw bytes let a file of all '<' make six times the budget.
func jsonLen(s string) int {
	n := 0
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			switch {
			case c == '"' || c == '\\' || c == '\b' || c == '\f' || c == '\n' || c == '\r' || c == '\t':
				n += 2
			case c < 0x20 || c == '<' || c == '>' || c == '&':
				n += 6
			default:
				n++
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1: // written as U+FFFD
			n += 3
		case r == '\u2028', r == '\u2029':
			n += 6
		default:
			n += size
		}
		i += size
	}
	return n
}
