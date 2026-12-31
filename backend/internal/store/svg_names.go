package store

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// An SVG may declare names of its own at its start (XML calls them entities), each standing for a text it then uses:
// Adobe Illustrator does by default. HOPS takes such a file (owner 2026-12-30) after every check it makes of any other:
// a name's text is checked as if it stood in the picture, so a name hides nothing HOPS refuses. HOPS never writes the
// names out: it works out how long the text would be, and refuses a file that would grow huge. It never opens a file or
// an address a name points at: an SVG with such a name is refused.

const (
	// maxSVGNamesText is how many bytes an SVG's names may add to it in all, written out: about where browsers stop too.
	maxSVGNamesText = 1_000_000
	// maxSVGNamesDeep is how deep names may stand inside one another, as in browsers.
	maxSVGNamesDeep = 40
	// What the reader (svgPicture) puts in place of a name: a letter, or, for a name that holds a part of a picture
	// (which can't stand in a setting), a character no text has.
	svgNameText, svgNamePart = "x", "\U0010FFFF"
)

// errSVGWritten marks a refusal for how an SVG's names are written: the picture itself may be sound (pictureSVGWritten).
var errSVGWritten = errors.New("the way its names are written")

var (
	svgDoctype = regexp.MustCompile(`^DOCTYPE\s(?:[^\["']|"[^"]*"|'[^']*')*\[((?s:.*))\]\s*$`)
	// svgDeclares is one declaration: a name (1) with its text (2), or one of what a part may hold (3), which may use no
	// name: every such part would grow by it. A name from outside the file, or one for more declarations, is neither.
	svgDeclares = regexp.MustCompile(`^(?:<!ENTITY\s+([\pL_:][\pL\pM\pN_:.\-]*)\s+("[^"%]*"|'[^'%]*')\s*>|` +
		`<!(?:ELEMENT|ATTLIST|NOTATION)\s((?:[^<>"'&%]|"[^"<&]*"|'[^'<&]*')*)>)`)
	svgNameUsed  = regexp.MustCompile(`&([^#;&\s<>"'][^;&\s<>"']*);`)
	svgCharacter = regexp.MustCompile(`&#(x[0-9a-fA-F]+|[0-9]+);`)
)

// An svgName is one name an SVG declares.
type svgName struct {
	text string // what it stands for, its characters given by number written as themselves
	long int    // how long that is with the names inside it written out
	deep int    // how deep names stand inside it, itself counted; 0 until it is checked
}

type svgNames struct {
	declared map[string]*svgName
	shown    map[string]string // for each name checked, what the reader puts in its place
}

// svgNamesOf reads and checks the names a DOCTYPE declares.
func svgNamesOf(doctype []byte) (*svgNames, error) {
	m := svgDoctype.FindSubmatch(doctype)
	if m == nil {
		return nil, fmt.Errorf("%w: a DOCTYPE HOPS can't read", errSVGWritten)
	}
	names := &svgNames{declared: map[string]*svgName{}, shown: map[string]string{}}
	for rest := bytes.TrimSpace(m[1]); len(rest) > 0; {
		d := svgDeclares.FindSubmatch(rest)
		if d == nil {
			return nil, fmt.Errorf("%w: a declaration HOPS doesn't take (a name from outside the file, or one it can't read)", errSVGWritten)
		}
		if name := string(d[1]); name != "" && names.declared[name] == nil { // the first of 2 counts, as in browsers
			names.declared[name] = &svgName{text: svgCharacter.ReplaceAllStringFunc(string(d[2][1:len(d[2])-1]), svgCharacterOf)}
		}
		rest = bytes.TrimSpace(rest[len(d[0]):])
	}
	for name := range names.declared {
		if err := names.check(name, 0); err != nil {
			return nil, fmt.Errorf("the name %s: %w", trunc(name), err)
		}
	}
	return names, nil
}

// svgCharacterOf is the character given by its number ("&#38;"), or the number as it was for one that isn't a character
// (the reader then refuses it).
func svgCharacterOf(number string) string {
	digits, base := strings.Trim(number, "&#;"), 10
	if hex, ok := strings.CutPrefix(digits, "x"); ok {
		digits, base = hex, 16
	}
	n, err := strconv.ParseInt(digits, base, 32)
	if err != nil || !utf8.ValidRune(rune(n)) {
		return number
	}
	return string(rune(n))
}

// check checks what name stands for, the names inside it first; inside is how many names it stands in itself.
func (s *svgNames) check(name string, inside int) error {
	n := s.declared[name]
	if inside+max(n.deep, 1) > maxSVGNamesDeep {
		return fmt.Errorf("%w: names inside one another too deep, or in a circle", errSVGWritten)
	}
	if n.deep > 0 {
		return nil
	}
	deep, part := 0, strings.Contains(n.text, "<")
	long, err := s.writtenOut([]byte(n.text), func(in string) error {
		if err := s.check(in, inside+1); err != nil {
			return err
		}
		deep, part = max(deep, s.declared[in].deep), part || s.shown[in] == svgNamePart
		return nil
	})
	if err != nil {
		return err
	}
	if err := svgPicture([]byte("<svg>"+n.text+"</svg>"), s.shown); err != nil {
		return err
	}
	n.long, n.deep, s.shown[name] = len(n.text)+long, deep+1, svgNameText
	if part {
		s.shown[name] = svgNamePart
	}
	return nil
}

// writtenOut is how much longer text would be with the names in it written out; each, when not nil, is told each name
// before it is counted. A text the names would make too long is refused.
func (s *svgNames) writtenOut(text []byte, each func(name string) error) (int, error) {
	long := 0
	for {
		at := svgNameUsed.FindSubmatchIndex(text)
		if at == nil {
			return long, nil
		}
		name := string(text[at[2]:at[3]])
		text = text[at[1]:]
		n := s.declared[name]
		if n == nil {
			continue // one every reader knows (&lt;), or one the reader refuses
		}
		if each != nil {
			if err := each(name); err != nil {
				return 0, err
			}
		}
		if long += n.long; long > maxSVGNamesText {
			return 0, fmt.Errorf("%w: its names, written out, would make it far too long", errSVGWritten)
		}
	}
}
