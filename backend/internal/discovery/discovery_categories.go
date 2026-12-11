package discovery

import (
	"fmt"
	"strings"
)

// Your own Discovery categories live in the tables (store, Settings › Discovery › Detectors' Manage categories
// dialog), beside the built-in ones in categories.go. What the engine and the store share about them is here.

// MaxCategories bounds your own categories (the same for every kind of category: store.MaxCategories).
const MaxCategories = 200

// ErrCategoryLimit: you have MaxCategories of your own already.
var ErrCategoryLimit = fmt.Errorf("You have %d categories, the most HOPS keeps. Delete one first.", MaxCategories)

// CategoryNote is the note on a row whose category no longer exists.
func CategoryNote(slug string) string {
	// Names nothing: the slug is an id the user never saw.
	return "Its category no longer exists, so it is in Other. Choose another to keep it."
}

// StripInvisible removes the bidi controls (U+200E, U+200F, U+202A–U+202E,
// U+2066–U+2069) and the zero-width space and BOM (U+200B, U+FEFF). They can
// make a name read differently from what it holds ("‮nimda" shows as
// "admin"), and no name needs them. The zero-width joiner (U+200D), the
// variation selectors and the tag characters stay, so emoji such as 👨‍💻 and
// the flags of Scotland or Wales stay whole.
func StripInvisible(s string) string {
	if !strings.ContainsFunc(s, isStrippedInvisible) {
		return s
	}
	return strings.Map(func(r rune) rune {
		if isStrippedInvisible(r) {
			return -1
		}
		return r
	}, s)
}

func isStrippedInvisible(r rune) bool {
	switch {
	case r == 0x200B, r == 0x200E, r == 0x200F, r == 0xFEFF:
		return true
	case r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069:
		return true
	}
	return false
}
