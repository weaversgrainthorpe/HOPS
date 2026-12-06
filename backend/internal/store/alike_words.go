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
			return stepForSeveral(strings.Replace(w, one, all, 1))
		}
	}
	if c.Place.Kind == "" { // facts with no thing of their own: the count is of them (files, settings, backups)
		if m, ok := countedWords(c, n); ok {
			return m
		}
		if m := yourListNamedAlike.FindStringSubmatchIndex(w); m != nil {
			what, quoted := w[m[2]:m[3]], w[m[4]:m[5]]
			return stepForSeveral(w[:m[0]] + "each of your " + counted.Text(n) + " " + pluralOf(what) + " named " + quoted + w[m[1]:])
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

// severalStep words a line's step for several things named alike, in order: what each one is or does ("they look",
// "they are"), where to click ("beside each", "each tile's pencil"), then what to do with them ("To add them again",
// "their ports").
var severalStep = []struct {
	re *regexp.Regexp
	to string
}{
	{regexp.MustCompile(`\bit looks\b`), "they look"},
	{regexp.MustCompile(`\bit is\b`), "they are"},
	{regexp.MustCompile(`\bit was\b`), "they were"},
	{regexp.MustCompile(`\bit has\b`), "they have"},
	{regexp.MustCompile(`\bbeside it\b`), "beside each"},
	{regexp.MustCompile(`\bthe (tile|folder|note|tab|dashboard)'s\b`), "each $1's"},
	{regexp.MustCompile(`\bit\b`), "them"},
	{regexp.MustCompile(`\bits\b`), "their"},
}

// stepForSeveral is w's step said of the several things named alike that w now names ("each of your 2 icons named
// "router"… To add them again: …"; review 3.6c list r3, P5): the step counts them, as the line does.
func stepForSeveral(w string) string {
	at := stepAt(w)
	if at < 0 {
		return w
	}
	step := w[at:]
	for _, r := range severalStep {
		step = r.re.ReplaceAllString(step, r.to)
	}
	return w[:at] + step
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
