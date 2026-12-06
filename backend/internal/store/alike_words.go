package store

import (
	"regexp"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
)

// The words of a line that stands for several lines that read the same (alikeAsOne; review 3.6c list fixes, M1 and
// M2): said in the reader's words, with the count in the line itself, never a singular line with a count tacked on
// after "Nothing to do".

// sameThingWords are the words w of c's line, said of n facts about the one thing c is about (one tile with two
// settings HOPS doesn't know): the kind's own words for several when it has them, else w with how many times, before
// the line's step.
func sameThingWords(c Change, w string, n int) string {
	if m, ok := countedWords(c, n); ok {
		return m
	}
	return countBeforeStep(w, "This happened "+counted.Text(n)+" times to "+thingAlone(c.Place))
}

// manyThingsWords are the words w of c's line, said of n different things that read the same. Things of their own
// (a tile, folder, tab or dashboard with its inner reference: named) are named all at once where the line names the
// one ("each of the 2 tiles named "Untitled"", `Dashboard "Home", each of the 2 tabs named "Apps"`); facts with no
// thing of their own take the kind's own words for several ("2 files that aren't pictures"), and entries of your lists
// named alike are named all at once ("each of your 2 icons named "router""); else w with how many times, before the
// line's step (the last resort).
func manyThingsWords(c Change, w string, n int, named bool) string {
	name := quotedText(nameOr(c.Place.Name))
	if named {
		var one, all string
		switch c.Place.Kind {
		case "":
		case PlaceDashboard:
			one, all = whereWords(c.Place)+": ", "Each of the "+counted.Text(n)+" dashboards named "+quotedText(nameOr(c.Place.Dashboard))+": "
		case PlaceTab:
			one = whereWords(c.Place) + ": "
			all = "Dashboard " + quotedText(nameOr(c.Place.Dashboard)) + ", each of the " + counted.Text(n) + " tabs named " +
				quotedText(nameOr(c.Place.Tab)) + ": "
		default:
			one = "the " + kindWord(c.Place.Kind) + " " + name
			all = "each of the " + counted.Text(n) + " " + kindWord(c.Place.Kind) + "s named " + name
		}
		if one != "" && strings.Contains(w, one) {
			if m, ok := stepForSeveral(c, strings.Replace(w, one, all, 1)); ok {
				return m
			}
		}
	}
	if c.Place.Kind == "" { // facts with no thing of their own: the count is of them (files, settings, backups)
		if m, ok := countedWords(c, n); ok {
			return m
		}
		if m := yourListNamedAlike.FindStringSubmatchIndex(w); m != nil {
			what, quoted := w[m[2]:m[3]], w[m[4]:m[5]]
			if m, ok := stepForSeveral(c, w[:m[0]]+"each of your "+counted.Text(n)+" "+pluralOf(what)+" named "+quoted+w[m[1]:]); ok {
				return m
			}
		}
	}
	return countBeforeStep(w, "This happened "+counted.Text(n)+" times")
}

// yourListNamedAlike finds where a line names an entry of your lists ("your icon "router"", "your detector "Media
// box"", "your background category "Trips""), so several named alike are named at once.
var yourListNamedAlike = regexp.MustCompile(`your ((?:icon |background |Discovery )?category|icon|background|detector) ("[^"]*")`)

// detailsAside is a line's own pointer to its Details ("(Details name it)"), which a line for several replaces.
var detailsAside = regexp.MustCompile(` \(Details [^)]*\)`)

// lineSteps start the part of a line that says what to do, or that there is nothing to do.
var lineSteps = []string{". Nothing", ". To ", ". If ", ". Once "}

// stepAt is where w's step starts (lineSteps), or -1.
func stepAt(w string) int {
	at := -1
	for _, s := range lineSteps {
		if i := strings.Index(w, s); i >= 0 && (at < 0 || i < at) {
			at = i
		}
	}
	return at
}

// severalSteps are, per kind, the words of each step the kind's line can end with, said of several things named alike
// ("each of your 2 icons named "router"… To add them again: …"; review 3.6c list r3, P5): written out for each step,
// never a blind "it" → "them", which also changed words about other things (review 3.6c list r4, R4-6). Each pair is
// the step's words for one, then for several.
var severalSteps = map[string][]string{
	ChangeClamped:             {"To change it: ", "To change them: "},
	ChangeSizeSet:             {"To change it: ", "To change them: "},
	ChangeColourDropped:       {"To choose a colour: ", "To choose their colours: "},
	ChangeFolderColourDropped: {"To give it a colour: ", "To give each a colour: ", "If it looks different, to change its colour: ", "If they look different, to change their colours: "},
	ChangePictureMissing:      {"To choose another: ", "To choose others: "},
	ChangePictureUnusable:     {"To choose another: ", "To choose others: "},
	ChangeOutsideRemoved:      {"To choose another: ", "To choose others: "},
	ChangeBuiltInMissing:      {"To choose another: ", "To choose others: "},
	ChangeUnknownValue:        {"To check it: ", "To check them: ", "To choose another: ", "To choose others: "},
	ChangeScriptNoComputer: {"To get it back: pair that computer again on Settings › Helpers, then add the script tile again",
		"To get them back: pair the computers they ran their scripts on again on Settings › Helpers, then add the script tiles again"},
	ChangeNoAddress: {"To give it one: ", "To give each an address: "},
	// "the part after "?" that holds it" is the key: one in each address, so it stays.
	ChangeAddressHasKey: {"To take it out: ", "To take them out: "},
	ChangeAddressGiven:  {"To choose another address: ", "To choose other addresses: "},
	// "look at the tab and tidy it": the one tab they are on, so it stays.
	ChangeFolderGrown:         {},
	ChangeListPictureMissing:  {"To add it again: ", "To add them again: "},
	ChangeListPictureUnusable: {"To add it again: ", "To add them again: "},
	ChangeListOutsideRemoved:  {"To add it again: ", "To add them again: "},
	ChangePictureUseLost: {"To pick another: ", "To pick others: ", "To choose another: ", "To choose others: ",
		"click Edit… on \"", "click Edit… on each \"", "click Edit… beside it", "click Edit… beside each"},
	ChangeCategoryRenamed: {"To rename it: ", "To rename them: ", "click Edit… beside it", "click Edit… beside each"},
	ChangeEntryDropped: {"To make it again: ", "To make them again: ",
		"To add it again after deleting another: ", "To add them again after deleting as many others: "},
	ChangeEntryFixed: {"To pick another: ", "To pick others: ", "To change it: ", "To change them: ",
		"To choose another: ", "To choose others: ", "To check its ports: ", "To check their ports: ",
		"To check it: ", "To check them: ", "To rename it: ", "To rename them: ", "To colour it: ", "To colour them: ",
		"To move it: ", "To move them: ", "click Edit… on \"", "click Edit… on each \"",
		"click Edit… beside it", "click Edit… beside each"},
}

// eachPlaceSteps are the words of editWords (where to click) for one thing, then for each of several named alike: a
// tile's, folder's or note's pencil, a tab's pencil, or each dashboard to open.
func eachPlaceSteps(p Place) []string {
	switch p.Kind {
	case "":
		return nil
	case PlaceDashboard:
		return []string{"open the dashboard, ", "open each dashboard, "}
	case PlaceTab:
		return []string{"the pencil next to the tab's name", "the pencil next to each tab's name"}
	}
	k := kindWord(p.Kind)
	return []string{"then the " + k + "'s pencil", "then each " + k + "'s pencil"}
}

// stillOne finds words of a step that are about one thing ("it", "its") after severalSteps' words; the ones a kind
// keeps on purpose (the tab to tidy, the part of an address that holds the key) are taken out first.
var (
	stillOne = regexp.MustCompile(`\b(it|its)\b`)
	keptOne  = strings.NewReplacer("look at the tab and tidy it", "", `the part after "?" that holds it`, "")
)

// stepForSeveral is w's step said of the several things named alike that w now names, with c's kind's own words for
// several (severalSteps). False when the kind has none, or when its step would still speak of one thing: the line then
// takes the last resort, never words written for one.
func stepForSeveral(c Change, w string) (string, bool) {
	at := stepAt(w)
	if at < 0 {
		return w, true
	}
	pairs, ok := severalSteps[c.Kind]
	step := w[at:]
	if !ok {
		return w, !stillOne.MatchString(step) // a step with nothing about one thing ("Nothing to do") reads for several
	}
	step = strings.NewReplacer(append(append([]string{}, pairs...), eachPlaceSteps(c.Place)...)...).Replace(step)
	if stillOne.MatchString(keptOne.Replace(step)) {
		return w, false
	}
	return w[:at] + step, true
}

// countBeforeStep puts how many (said) into w, before what to do ("This happened 2 times; Details name each.
// Nothing to do"), and drops w's own pointer to its Details.
func countBeforeStep(w, said string) string {
	w = detailsAside.ReplaceAllString(w, "")
	said += "; Details name each"
	at := stepAt(w)
	if at < 0 {
		return w + ". " + said
	}
	return w[:at] + ". " + said + w[at:]
}
