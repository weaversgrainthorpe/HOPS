package store

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// The one name rule (R3.4 review M1; tenet 12): every name of an icon, a background or a category, however it
// arrives (an upload, a found icon, From address, Edit…, Add or Edit category), is valid text, at most MaxNameLen
// characters, with no control characters (a line break, a tab), and with the invisible formatting characters
// that can make a name read differently from what it holds removed (discovery.StripInvisible). Names are stored
// and shown as text only.

// MaxNameLen is the most characters a name may have.
const MaxNameLen = 100

// The name rule's refusals (each follows "couldn't …, nothing was changed: ").
const (
	nameEmpty   = "it needs a name. Type one, then try again"
	nameInvalid = "its name isn't valid text. Type it again, then try again"
	nameControl = "its name has a line break, a tab or another hidden control character. Type it on one line, then try again"
)

// nameTooLong is the name rule's refusal of a name over MaxNameLen characters.
var nameTooLong = "its name is too long: at most " + counted.Text(MaxNameLen) + " characters. Shorten it, then try again"

// NameError is a name the rule refuses: Plain says why and what to do.
type NameError struct{ What string }

func (e *NameError) Error() string { return e.What }

// CleanName is the one name rule: the name with its invisible formatting characters removed and its ends
// trimmed, or a *NameError saying in plain words why it can't be used.
func CleanName(s string) (string, error) {
	if !utf8.ValidString(s) {
		return "", &NameError{nameInvalid}
	}
	s = strings.TrimSpace(discovery.StripInvisible(s))
	if s == "" {
		return "", &NameError{nameEmpty}
	}
	if utf8.RuneCountInString(s) > MaxNameLen {
		return "", &NameError{nameTooLong}
	}
	if strings.ContainsFunc(s, unicode.IsControl) {
		return "", &NameError{nameControl}
	}
	return s, nil
}

// TidyName makes a name HOPS takes from outside text (a page's title, a file's name, a tile's name) meet the
// rule: broken text mended, control characters made spaces, runs of spaces made one, cut to MaxNameLen; one
// with nothing left is fallback.
func TidyName(s, fallback string) string {
	s = strings.ToValidUTF8(s, "�")
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, discovery.StripInvisible(s))
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > MaxNameLen {
		s = strings.TrimSpace(string(r[:MaxNameLen]))
	}
	if s == "" {
		return fallback
	}
	return s
}

// RefusedAddName is nil when s meets the one name rule, else the door's own refusal of it (as an add answers it),
// for a caller whose name must be checked even when the picture is already there: the door then uses that entry
// and never reads the name (From address: a blank name is refused, as the page refuses it, never filled in).
func RefusedAddName(s string) error {
	_, err := cleanNameOr(s, refusedAdd)
	return err
}

// cleanNameOr is CleanName as a store refusal (refuse makes it one: refusedAdd or refusedChange).
func cleanNameOr(s string, refuse func(what, detail string) *Refused) (string, error) {
	n, err := CleanName(s)
	if err != nil {
		return "", refuse(err.Error(), "name refused: "+trunc(s))
	}
	return n, nil
}
