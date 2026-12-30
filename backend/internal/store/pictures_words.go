package store

import (
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"strings"
)

// The plain words of pictures, icons, backgrounds and categories (R4, R5, R7), in one place, like
// words.go's for a dashboard's save. Each error keeps its plain part (Plain) apart from its technical
// part (Detail), so a screen never shows the technical part by mistake.

// Refused is an add, a change or a delete the store refused because of what was asked; nothing was
// changed. Uses lists where a picture or category is used, when that is why.
type Refused struct {
	What string // plain: what couldn't be done, why, and what to do
	// Cause: for a restore's refusal, which cause it is, by its key (restoreCauseWords) (the restore-failed notice keeps it, worded
	// when shown); "" for any other refusal.
	Cause     string
	Technical string
	Uses      []Use // for a delete refused because something uses it: where (at most maxUsesListed)
	MoreUses  int   // how many more uses there are beyond Uses (never dropped silently)
	// Conflict: the request no longer fits what is stored here (an import's choice that clashes with a dashboard
	// here, or a dashboard changed since the file was checked); answered as HOPS answers every such clash (409).
	Conflict bool
	// InCategory: for a category's delete refused because things are in it, how many, so the page can ask where they go
	// (CategoryNotEmpty); 0 for any other refusal.
	InCategory int
}

func (r *Refused) Plain() string  { return r.What }
func (r *Refused) Detail() string { return r.Technical }
func (r *Refused) Error() string  { return r.What }

func refusedAdd(what, detail string) *Refused {
	return &Refused{What: "couldn't add the picture, nothing was changed: " + what, Technical: detail}
}

// The door's refusals.
const (
	pictureEmpty         = "the file is empty. Choose another file"
	pictureSVGUnreadable = "the SVG picture's text can't be read (it may be damaged or cut short). Choose another file"
	pictureSVGEntities   = "this SVG declares its own entities, which HOPS doesn't accept. Save it again without them, then upload it"
	pictureNoCategory    = "the category you chose isn't there any more. Reload the page, choose a category, then try again"
)

func pictureUnknownKind(l pictureList) string {
	if l.table == "icons" {
		return "the file isn't a picture HOPS can use as an icon. Choose a PNG, JPEG, GIF, WebP or SVG picture"
	}
	return "the file isn't a picture HOPS can use as a background. Choose a PNG, JPEG, GIF, WebP or SVG picture, or an MP4 or WebM video"
}

// alreadyThere tells the admin which entry HOPS used for a picture that was already there (owner:
// "if at point of loading new logos we can identify an existing logo we should - and inform admin").
// sameNameWords: a new entry called name, which same other entries of yours already have (Task 5.A8b, owner
// 2026-12-22: "replace picture"): said, with how to give the one you had this picture instead.
func sameNameWords(l pictureList, name string, same int) string {
	what := singular(l)
	had := fmt.Sprintf("You already had %s called %q", aOrAnWord(what), trunc(name))
	if same > 1 {
		had = fmt.Sprintf("You already had %s called %q", counted.Words(same, what, what+"s"), trunc(name))
	}
	word := "picture" // a background is never a "picture" in its words (owner 2026-11-21, Task 112)
	if l.table == "backgrounds" {
		word = "background"
	}
	return fmt.Sprintf("%s, so now %s have that name. To give the one you had this file instead: delete the new "+
		"one, then click Edit… on the other and use Replace %s", had, counted.Text(same+1), word)
}

func aOrAnWord(what string) string {
	if strings.ContainsRune("aeiou", rune(what[0])) {
		return "an " + what
	}
	return "a " + what
}

// alreadyThere names the one of yours that has the same picture. It names no page: it is shown on Settings › Icons
// itself as well as in the pickers (Task 5.A8c, U12), and a background is never a "picture" (owner 2026-11-21).
func alreadyThere(l pictureList, name string) string {
	if l.table == "backgrounds" {
		return fmt.Sprintf("This background is already one of your backgrounds, %q; HOPS used that one", trunc(name))
	}
	return fmt.Sprintf("This picture is already one of your icons, %q; HOPS used that one", trunc(name))
}

// The door's failures (something went wrong that isn't what was asked).
const (
	addFailed = "couldn't add the picture, nothing was changed. Try again; if it keeps happening, restart HOPS from " +
		"Settings › Global settings"
	pictureWriteFailed = "couldn't add the picture, nothing was changed: HOPS couldn't write it into its data folder. " +
		plainerr.DataFolderCheckSentence + ", then try again"
	changeFailed = "couldn't make the change, nothing was changed. Try again; if it keeps happening, restart HOPS from " +
		"Settings › Global settings"
	picturesCheckFailed = "couldn't check the pictures. Try again; if it keeps happening, restart HOPS from Settings › Global settings"
)

// A Use is one place an icon, background or category is used, in words: the dashboard (empty for a
// category, which is on no dashboard) and the place on it.
type Use struct {
	Dashboard string // e.g. Home
	Place     string // e.g. the tile "Plex" in the "Media" tab
}

// String is the use as one phrase: `the tile "Plex" in the "Media" tab on the dashboard "Home"`.
func (u Use) String() string {
	if u.Dashboard == "" {
		return u.Place
	}
	return u.Place + " on the dashboard " + fmt.Sprintf("%q", nameOr(u.Dashboard))
}

// maxUsesListed is the most uses a refusal names; the rest are counted.
const maxUsesListed = 10

// usesPhrase names uses in a sentence: the first few, and how many more.
func usesPhrase(uses []Use, more int) string {
	parts := make([]string, len(uses))
	for i, u := range uses {
		parts[i] = u.String()
	}
	s := strings.Join(parts, "; ")
	if more > 0 {
		s += "; and " + counted.Text(more) + " more"
	}
	return s
}

// What an entry is, in words: "the icon "Plex"".
func entryWords(table, name string) string {
	if table == "backgrounds" {
		return fmt.Sprintf("the background %q", nameOr(name))
	}
	return fmt.Sprintf("the icon %q", nameOr(name))
}

// categoryListWords names a category list's kind: "icon", "background", "Discovery".
var categoryListWords = map[string]string{IconCategories: "icon", BackgroundCategories: "background",
	DiscoveryCategories: "Discovery"}

// categoryWords names a category: `the icon category "Media"`.
func categoryWords(list, name string) string {
	return fmt.Sprintf("the %s category %q", categoryListWords[list], nameOr(name))
}

// detectorWords names a detector where it is used, and where to find it.
func detectorWords(name string) string {
	return fmt.Sprintf("the detector %q on Settings › Discovery › Detectors", nameOr(name))
}

// resultWords names a result of the latest scan, and where to find it.
func resultWords(name string) string {
	return fmt.Sprintf("the result %q of the latest scan on Settings › Discovery", nameOr(name))
}

// The category refusals.
const (
	categoryGone       = "that category isn't there any more. Reload the page"
	categoryBuiltIn    = "it is one of HOPS's built-in categories, which can't be renamed, changed or deleted"
	categoryMoveToGone = "the category you chose to move them to isn't there any more. Reload the page, choose another, then try again"
	categoryMoveToSelf = "choose another category to move them to, not the one you are deleting"
	categoryIconGone   = "the icon you chose isn't one HOPS has or one of yours. Choose another"
)

func categoryNameTaken(name string) string {
	return fmt.Sprintf("there is already a category called %q. Choose another name", trunc(name))
}

func categoryFull(max int) string {
	return fmt.Sprintf("you have %d categories here, the most HOPS keeps. Delete one first", max)
}

// categoryHasUses: n things in the category, counted in words by kind ("1 detector and 2 scan results").
func categoryHasUses(n int, counts string) string {
	if n == 1 {
		return "it has " + counts + ". Choose where it goes, then delete the category"
	}
	return "it has " + counts + ". Choose where they go, then delete the category"
}
