package store

import (
	"fmt"
	"strings"
)

// The upgrade's listing (design §5.3; owner: "the user should be informed of this change"): every
// value the conversion dropped, clamped, converted or couldn't find is one Change, a fact. Its words
// come from code when it is shown (WordsFor), as words.go's do for a save, so a wording fix reaches an
// old listing; the technical side (the old field's name and value) is kept apart, for Details.
//
// Unwired (phase 2.1): nothing raises the upgrade-changes notice yet; the start-up upgrade (phase 2.4)
// does, from these.

// The kinds of change, one per group of design §5.3 (and the groups the middle step, configdoc's
// MigrateV2Full and UpgradeLayout, reports today).
const (
	// ChangeHidden: a value another choice hides, not kept (decision 4: "Dropped when saved").
	ChangeHidden = "hidden-value"
	// ChangeLeftovers: HOPS 2's leftovers removed (a count only: no detail is useful there).
	ChangeLeftovers = "leftovers"
	// ChangeClamped: a number outside what HOPS allows, brought inside it.
	ChangeClamped = "clamped"
	// ChangeRounded: a number that must be whole, rounded.
	ChangeRounded = "rounded"
	// ChangeColourWritten: a colour written another way (capitals, spaces), now in HOPS's one way.
	ChangeColourWritten = "colour-written"
	// ChangeColourDropped: a colour HOPS can't read, removed.
	ChangeColourDropped = "colour-dropped"
	// ChangeFolderColour: an old colour background turned into the folder's own colour.
	ChangeFolderColour = "folder-colour"
	// ChangeFolderColourDropped: an old colour background dropped: the folder has a colour of its own,
	// or its colour couldn't be read.
	ChangeFolderColourDropped = "folder-colour-dropped"
	// ChangePictureMerged: a picture identical to one already in the list; that entry is used.
	ChangePictureMerged = "picture-merged"
	// ChangePictureMissing: a picture of yours that isn't in the data folder; removed.
	ChangePictureMissing = "picture-missing"
	// ChangePictureUnusable: a file that isn't a picture HOPS can use; removed.
	ChangePictureUnusable = "picture-unusable"
	// ChangeOutsideCopied: a picture at another website, copied into HOPS by the one-time pass.
	ChangeOutsideCopied = "outside-copied"
	// ChangeOutsideRemoved: a picture at another website the one-time pass couldn't copy; removed.
	ChangeOutsideRemoved = "outside-removed"
	// ChangeOutsideBuiltIn: a picture at another website that is one of HOPS's own built-in icons.
	ChangeOutsideBuiltIn = "outside-built-in"
	// ChangeBuiltInMissing: a built-in icon or background this HOPS doesn't have.
	ChangeBuiltInMissing = "built-in-missing"
	// ChangeUnknownValue: a value HOPS doesn't know (or of the wrong type), removed.
	ChangeUnknownValue = "unknown-value"
	// ChangeOldName: a value under an old name HOPS once stored, now under its name.
	ChangeOldName = "old-name"
	// ChangeUnknownField: a setting HOPS doesn't know, not kept.
	ChangeUnknownField = "unknown-field"
	// ChangeAddressGiven: a dashboard with no address of its own (or another's), given one from its
	// inner reference, where it already opened.
	ChangeAddressGiven = "address-given"
	// ChangeSlidesCut: a slideshow over the most pictures one can hold.
	ChangeSlidesCut = "slides-cut"
	// ChangeRenamed: a repeated inner reference given a new one (configdoc.MigrateV2Full).
	ChangeRenamed = "renamed"
	// ChangeSizeSet: a HOPS 2 tile size HOPS doesn't know, set to Medium (configdoc.MigrateV2Full).
	ChangeSizeSet = "size-set"
	// ChangeV2Setting: a HOPS 2 setting HOPS 3 doesn't use (configdoc.V2GlobalsNotCarried).
	ChangeV2Setting = "v2-setting"
	// ChangeFolderGrown: a folder made bigger to its 3.2 minimum (configdoc.UpgradeLayout).
	ChangeFolderGrown = "folder-grown"
	// ChangeInnerClosed: folders inside folders closed (configdoc.UpgradeLayout; a count).
	ChangeInnerClosed = "inner-folders-closed"
	// ChangeTextColourCleared: folders with no colour of their own whose text colour had no effect
	// (configdoc.UpgradeLayout; a count).
	ChangeTextColourCleared = "text-colours-cleared"
)

// A Change is one thing the conversion changed, as a fact.
type Change struct {
	Kind string
	// Where names the dashboard, tab, tile or folder by name, never by id ("" for the whole data).
	Where string
	// What names the value in plain words ("its pin", "its icon").
	What string
	// Why, for a hidden value: what hides it, in plain words ("only a pinned note shows a pin").
	Why string
	// Old and New are the value before and after, as the admin can read them ("" for New: removed).
	Old, New string
	// Count is how many, for a counted kind (leftovers, folders closed).
	Count int
	// The technical side, kept apart (Details, the log, the tests): the inner reference of the
	// dashboard, tab, tile or folder, and the old data's name for the field.
	ID, Field string
}

// Words is the change in plain words for the admin.
func (c Change) Words() string { return WordsFor(c) }

// Detail is the technical side: the inner reference and the old field, for Details.
func (c Change) Detail() string {
	var parts []string
	if c.ID != "" {
		parts = append(parts, "id "+trunc(c.ID))
	}
	if c.Field != "" {
		parts = append(parts, "field "+c.Field)
	}
	return strings.Join(parts, ", ")
}

// WordsFor is the plain words of c.
func WordsFor(c Change) string {
	at := c.Where
	if at != "" {
		at = upperFirst(at) + ": "
	}
	switch c.Kind {
	case ChangeHidden:
		why := ""
		if c.Why != "" {
			why = " (" + c.Why + ")"
		}
		return at + c.What + " wasn't kept, because nothing showed it" + why
	case ChangeLeftovers:
		return fmt.Sprintf("%s that nothing used, left over from HOPS 2, %s removed", countOf(c.Count, "setting"), wasWere(c.Count))
	case ChangeClamped:
		return at + c.What + " was " + c.Old + ", outside what HOPS allows, so it is now " + c.New
	case ChangeRounded:
		return at + c.What + " was " + c.Old + "; it must be a whole number, so it is now " + c.New
	case ChangeColourWritten:
		return at + c.What + " was written " + quotedText(c.Old) + "; it is now written " + quotedText(c.New) + ", the same colour"
	case ChangeColourDropped:
		return at + c.What + " " + quotedText(c.Old) + " isn't a colour HOPS can use, so it was removed (the default is used)"
	case ChangeFolderColour:
		return at + "its old colour background is now the folder's own colour"
	case ChangeFolderColourDropped:
		if c.Why != "" {
			return at + "its old colour background was removed, because " + c.Why
		}
		return at + "its old colour background was removed, because the folder has a colour of its own"
	case ChangePictureMerged:
		return at + c.What + " was the same picture as " + quotedText(c.New) + ", so HOPS uses that one"
	case ChangePictureMissing:
		return at + c.What + " (" + c.Old + ") wasn't in HOPS's data folder, so it was removed; " + c.New
	case ChangePictureUnusable:
		return at + c.What + " (" + c.Old + ") isn't a picture HOPS can use, so it was removed; " + c.New
	case ChangeOutsideCopied:
		return at + c.What + " came from another website (" + c.Old + "); HOPS now uses its own copy, " + quotedText(c.New)
	case ChangeOutsideRemoved:
		return at + c.What + " came from another website (" + c.Old + ") and HOPS couldn't copy it, so it was removed; " + c.New
	case ChangeOutsideBuiltIn:
		return at + c.What + " came from another website (" + c.Old + "); it is one of HOPS's own icons, so HOPS uses that"
	case ChangeBuiltInMissing:
		return at + c.What + " " + quotedText(c.Old) + " isn't one this HOPS has, so it was removed; " + c.New
	case ChangeUnknownValue:
		return at + c.What + " " + quotedText(c.Old) + " isn't one HOPS knows, so it was removed (the default is used)"
	case ChangeOldName:
		return at + c.What + " " + quotedText(c.Old) + " is an old name; it is now " + quotedText(c.New) + ", the same"
	case ChangeUnknownField:
		return at + "a setting HOPS doesn't know (" + quotedText(c.Old) + ") wasn't kept"
	case ChangeAddressGiven:
		return at + c.Why + ", so its address is now " + c.New + ", where it already opened"
	case ChangeSlidesCut:
		return at + "its slideshow had " + c.Old + " pictures; a slideshow holds at most " + c.New + ", so HOPS kept the first " + c.New
	case ChangeRenamed:
		return at + "it shared its inner reference with another, so HOPS gave it its own"
	case ChangeSizeSet:
		return at + "its size " + quotedText(c.Old) + " isn't one HOPS knows, so it is Medium"
	case ChangeV2Setting:
		return "HOPS 2's setting " + c.What + " (" + c.Old + ") isn't used by HOPS 3, so it was removed"
	case ChangeFolderGrown:
		return at + "it was smaller than it can be drawn (" + c.Old + "), so it was made " + c.New
	case ChangeInnerClosed:
		return fmt.Sprintf("%s inside folders %s closed, as HOPS 3.2 opens them in place", countOf(c.Count, "folder"), wasWere(c.Count))
	case ChangeTextColourCleared:
		return fmt.Sprintf("%s with no colour of their own no longer %s a text colour (it had no effect)",
			countOf(c.Count, "folder"), map[bool]string{true: "keeps", false: "keep"}[c.Count == 1])
	}
	// A kind with no words is a bug; it is still said, never dropped.
	return at + c.What + " changed (" + c.Kind + ")"
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func quotedText(s string) string { return fmt.Sprintf("%q", trunc(s)) }

func countOf(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func wasWere(n int) string {
	if n == 1 {
		return "was"
	}
	return "were"
}

// What a missing picture becomes, in words.
const (
	nowGenericIcon = "it now shows the generic icon"
	nowNoIcon      = "it now shows no icon"
	nowBehind      = "it now shows what's behind it"
	nowSlideGone   = "the slideshow goes on without it"
)
