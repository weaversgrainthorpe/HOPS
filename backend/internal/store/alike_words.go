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
			if m, ok := stepForSeveral(c, speakOfEach(c, strings.Replace(w, one, all, 1))); ok {
				return m
			}
		}
	}
	if c.Place.Kind == "" { // facts with no thing of their own: the count is of them (files, settings, backups)
		if m, ok := countedWords(c, n); ok {
			return m
		}
		if before, what, after, ok := yourListNamedAlike(c, w); ok {
			if m, ok := stepForSeveral(c, speakOfEach(c, before+"each of your "+counted.Text(n)+" "+pluralOf(what)+" named "+
				quotedText(nameOr(textOf(c.Old)))+after)); ok {
				return m
			}
		}
	}
	return countBeforeStep(w, "This happened "+counted.Text(n)+" times")
}

// yourListNamedAlike finds where a line names an entry of your lists ("your icon "router"", "your detector "Media
// box"", "your background category "Trips""), so several named alike are named at once: what it is, and the words before
// and after. The name is looked for as the line has it (c.Old), never by its quotes: a name can hold one.
func yourListNamedAlike(c Change, w string) (before, what, after string, ok bool) {
	m := regexp.MustCompile(`your ((?:icon |background |Discovery )?category|icon|background|detector) ` +
		regexp.QuoteMeta(quotedText(nameOr(textOf(c.Old))))).FindStringSubmatchIndex(w)
	if m == nil {
		return "", "", "", false
	}
	return w[:m[0]], w[m[2]:m[3]], w[m[1]:], true
}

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
	ChangeColourDropped:       {"To choose a colour: ", "To choose their colours: ", "To choose another: ", "To choose others: "},
	ChangeFolderColourDropped: {"To give it a colour: ", "To give each a colour: ", "If it looks different, to change its colour: ", "If they look different, to change their colours: "},
	ChangePictureMissing:      {"To choose another: ", "To choose others: "},
	ChangePictureUnusable:     {"To choose another: ", "To choose others: "},
	ChangeOutsideRemoved:      {"To choose another: ", "To choose others: "},
	ChangeBuiltInMissing:      {"To choose another: ", "To choose others: "},
	ChangeUnknownValue: {"To check it: ", "To check them: ", "To choose another: ", "To choose others: ",
		"To open it another way: ", "To open them another way: "},
	ChangeScriptNoComputer: {scriptTileBack, "To add them: on Settings › HOPS helpers, click Add a computer to pair each " +
		"computer they run their scripts on with this HOPS; then open the dashboard, click the pencil in the top bar, " +
		"then Add tile in the bar at the bottom for each, and choose Remote script under Tile type"},
	ChangeScriptSignedInOnly: {"to run the script: then ", "to run the scripts: then "},
	ChangeNoAddress:          {"To give it one: ", "To give each an address: "},
	ChangeNameTooLong:        {"To shorten it: ", "To shorten them: "},
	// "the part after "?" that holds it" is the key: one in each address, so it stays.
	ChangeAddressHasKey:   {"To take it out: ", "To take them out: "},
	ChangeAddressGiven:    {"To choose another address: ", "To choose other addresses: "},
	ChangeNameGiven:       {"To choose another name: ", "To choose other names: "},
	ChangeTextColourShown: {"To check or change it: ", "To check or change them: "},
	// "look at the tab and tidy it": the one tab they are on, so it stays.
	ChangeFolderGrown:         {},
	ChangeListPictureMissing:  {"To add it again: ", "To add them again: "},
	ChangeListPictureUnusable: {"To add it again: ", "To add them again: "},
	ChangeListOutsideRemoved:  {"To add it again: ", "To add them again: "},
	ChangePictureUseLost: {"To pick another: ", "To pick others: ", "To choose another: ", "To choose others: ",
		"click Edit… on \"", "click Edit… on each \"", "click Edit… on its row", "click Edit… on each one's row"},
	ChangeCategoryRenamed: {"To rename it: ", "To rename them: ", "click Edit… on its row", "click Edit… on each one's row"},
	ChangeEntryDropped: {"To make it again: ", "To make them again: ",
		"To add it again after deleting another: ", "To add them again after deleting as many others: "},
	ChangeEntryFixed: {"To pick another: ", "To pick others: ", "To change it: ", "To change them: ",
		"To choose another: ", "To choose others: ", "To check its ports: ", "To check their ports: ",
		"To check it: ", "To check them: ", "To rename it: ", "To rename them: ", "To colour it: ", "To colour them: ",
		"To move it: ", "To move them: ", "click Edit… on \"", "click Edit… on each \"",
		"click Edit… on its row", "click Edit… on each one's row"},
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
		return []string{placePencil(PlaceTab, false), placePencil(PlaceTab, true)}
	}
	return []string{"then " + placePencil(p.Kind, false), "then " + placePencil(p.Kind, true)}
}

// stillOne finds words of a step that are about one thing ("it", "its") after severalSteps' words; the ones a kind
// keeps on purpose (the tab to tidy, the part of an address that holds the key) are taken out first.
var (
	stillOne = regexp.MustCompile(`\b(it|its)\b`)
	keptOne  = strings.NewReplacer("look at the tab and tidy it", "", `the part after "?" that holds it`, "", "Who can run it", "")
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

// severalBodies are, per kind, the words before a line's step that speak of its one thing as "it", each with its
// words for several named alike ("so it is now taller" → "so each is now taller"; review 3.6c list
// r5, R5-3): written out for each kind, as severalSteps are, never a blind "it" → "each" ("it" for a thing's colour or
// picture stays: "so it was removed"). Each pair is the words for one, then for several.
var severalBodies = map[string][]string{
	// The reasons a value read as before keeps the thing as it was drawn (changeReasonWords' reasonRead…).
	ChangeUnknownValue: {"; it is open", "; each is open", "; it is a link tile", "; each is a link tile",
		"; it moves as", "; each moves as", "; it uses what's behind", "; each uses what's behind", "; it follows", "; each follows",
		"so it now opens in a new tab", "so each now opens in a new tab"},
	ChangeNoAddress: {"; it was kept as it was", "; each was kept as it was"},
	ChangeNameTooLong: {"its name is longer", "their names are longer", "; it was kept as it was", "; each was kept as it was",
		"; the import keeps it as it is", "; the import keeps each as it is"},
	ChangeAddressHasKey: {"HOPS hasn't changed it", "HOPS hasn't changed them"},
	ChangeFolderGrown:   {"so it is now", "so each is now"},
	ChangeTextColourShown: {"HOPS 3.2.0 shows it, so its text may look different",
		"HOPS 3.2.0 shows them, so their text may look different"},
	ChangeSizeSet: {"so it is now Medium", "so each is now Medium"},
	ChangeListPictureMissing: {"so it was removed, and anything that used it",
		"so each was removed, and anything that used one", "so it was removed, and tiles that used it",
		"so each was removed, and tiles that used one", "so it was removed. Nothing used it", "so each was removed. Nothing used them"},
	ChangeListPictureUnusable: {"so it was removed, and anything that used it",
		"so each was removed, and anything that used one", "so it was removed, and tiles that used it",
		"so each was removed, and tiles that used one", "so it was removed. Nothing used it", "so each was removed. Nothing used them"},
	ChangeListOutsideRemoved: {"HOPS couldn't copy it", "HOPS couldn't copy them",
		"so it was removed, and anything that used it", "so each was removed, and anything that used one",
		"so it was removed, and tiles that used it", "so each was removed, and tiles that used one",
		"so it was removed. Nothing used it", "so each was removed. Nothing used them",
		"Its old address is", "Their old addresses are"},
	ChangeOutsideRemoved: {"Its old address is", "Their old addresses are"},
	ChangeListOutsideCopied: {"HOPS now keeps its own copy, so it looks the same",
		"HOPS now keeps its own copy of each, so each looks the same"},
	ChangeListOutsideBuiltIn: {". It looks the same", ". Each looks the same"},
	ChangeEntryDropped:       {"so it wasn't kept", "so they weren't kept", "Anything that used it has", "Anything that used them has"},
	ChangeEntryFixed: {"so it now shows", "so each now shows", "so it is now", "so each is now", "so it is in Other",
		"so each is in Other", "; it still matches", "; each still matches", "; it finds", "; each finds",
		". It looks the same", ". Each looks the same", "so it was shortened", "so each was shortened",
		"; it is kept, marked", "; each is kept, marked", "so it is marked", "so each is marked"},
	ChangePictureUseLost: {"so the detector now shows", "so each now shows", "so it now shows", "so each now shows",
		"so it now has", "so each now has"},
	ChangeListPictureFromData: {"It is now in your uploaded icons (Settings › Icons), and the detector still uses it",
		"They are now in your uploaded icons (Settings › Icons), and each detector still uses its own"},
	ChangeCategoryRenamed: {"Everything in it stays in it", "Everything in each stays where it was"},
}

// speakOfEach is w, a line that now names several things named alike in its place words, with the words before its
// step speaking of each of them too (review 3.6c list r5, R5-3): the thing's own short name ("the tile", "The folder")
// becomes "each" ("each tab", "each dashboard"); a tab or dashboard named right after the place words is said once
// (`each of the 2 tabs named "Apps" had …`); and the kind's own words for "it" (severalBodies).
func speakOfEach(c Change, w string) string {
	at := stepAt(w)
	if at < 0 {
		at = len(w)
	}
	body, step := w[:at], w[at:]
	if c.Place.Kind != "" {
		alone, each := thingAlone(c.Place), "each"
		switch c.Place.Kind {
		case PlaceTab:
			each = "each tab"
		case PlaceDashboard:
			each = "each dashboard"
		}
		if c.Place.Kind == PlaceTab || c.Place.Kind == PlaceDashboard {
			body = strings.Replace(body, ": "+alone+" ", " ", 1)
		}
		body = sayEach(body, alone, each)
		body = sayEach(body, upperFirst(alone), upperFirst(each))
	}
	if pairs := severalBodies[c.Kind]; len(pairs) > 0 {
		body = strings.NewReplacer(pairs...).Replace(body)
	}
	if c.Field == "images" { // each thing named alike has its own slideshow
		body = eachSlideshow.Replace(body)
	}
	return body + step
}

// eachSlideshow: a line about the slideshows of several things named alike speaks of each slideshow.
var eachSlideshow = strings.NewReplacer("the slideshow goes on", "each slideshow goes on", "the slideshow looks",
	"each slideshow looks", "the slideshow already skipped", "each slideshow already skipped")

// sayEach puts each in place of the thing's short name alone in body: never where it starts another thing's name
// ("the folder "Printers"") or a longer word.
func sayEach(body, alone, each string) string {
	var b strings.Builder
	for {
		i := strings.Index(body, alone)
		if i < 0 {
			b.WriteString(body)
			return b.String()
		}
		rest := body[i+len(alone):]
		b.WriteString(body[:i])
		switch {
		case strings.HasPrefix(rest, ` "`), rest != "" && isLetter(rest[0]):
			b.WriteString(alone)
		case strings.HasPrefix(rest, "'s") && each == "each":
			b.WriteString("each one")
		default:
			b.WriteString(each)
		}
		body = rest
	}
}

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// countBeforeStep puts how many (said) into w, before what to do ("This happened 2 times. Nothing to do").
func countBeforeStep(w, said string) string {
	at := stepAt(w)
	if at < 0 {
		return w + ". " + said
	}
	return w[:at] + ". " + said + w[at:]
}
