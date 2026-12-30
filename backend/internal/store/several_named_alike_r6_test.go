package store

import (
	"regexp"
	"strings"
	"testing"
)

// Review 3.6c list r5, R5-3: a line for several things named alike speaks of all of them in its body too, not only in
// its place words and its step: after the place words, the thing's own short name ("the tile", "the tab", "The
// folder") becomes "each" ("each tab", "each dashboard"), and "it" for the thing becomes "each" (or "they"). Every
// line of the every-line list that can stand for two things named alike is made so here.

// oneThingInABody finds, in the words before a merged line's step, words that speak of one thing where the line counts
// several: "it" as the thing ("it now shows", "it is open", "it was kept as it was"); the thing's own short name is
// checked apart (thingAloneIn). "it" for a thing's own picture, colour or setting stays ("so it was removed").
var oneThingInABody = regexp.MustCompile(`\b[Ii]t (now shows|is open|is a link tile|moves as|uses what's behind|follows the|` +
	`is now (taller|wider|bigger)|looks)\b|; it was kept as it was|so it is now Medium|the slideshow (goes on|looks|already)|HOPS hasn't changed it\b`)

// oneEntryInABody: the same for a line about entries of your lists named alike ("each of your 2 icons named "router"").
var oneEntryInABody = regexp.MustCompile(`so it (was removed|wasn't kept|now shows|is now|is in|is marked|was shortened)\b|` +
	`anything that used it\b|\bIt (looks|is now)\b|; it (still matches|finds|is kept)\b|HOPS couldn't copy it\b|, so it looks|` +
	`Everything in it\b|the detector (now shows|still uses)`)

// thingAloneIn: body names the line's own thing on its own ("the tile", "The tab"), not another thing by its name
// ("the folder "Printers"").
func thingAloneIn(c Change, body string) bool {
	alone := thingAlone(c.Place)
	if c.Place.Kind == "" {
		return false
	}
	for _, a := range []string{alone, upperFirst(alone)} {
		for i := strings.Index(body, a); i >= 0; {
			rest := body[i+len(a):]
			if !strings.HasPrefix(rest, ` "`) && (rest == "" || !isLetter(rest[0])) {
				return true
			}
			j := strings.Index(rest, a)
			if j < 0 {
				break
			}
			i += len(a) + j
		}
	}
	return false
}

// twoNamedAlike is c's line said of two things named alike (alikeAsOne), or "" when it doesn't merge.
func twoNamedAlike(c Change) string {
	a, b := c, c
	a.ID, b.ID = c.ID+"-a", c.ID+"-b"
	items := alikeAsOne([]Change{a, b})
	if len(items) != 1 {
		return ""
	}
	return sentenceOf(items[0].Words)
}

func TestAMergedLineSpeaksOfEachThingInItsBody(t *testing.T) {
	n := 0
	for _, l := range append(append([]struct {
		name string
		c    Change
	}{}, everyLine...), alikeOnlyLines...) {
		w := twoNamedAlike(l.c)
		if w == "" || !strings.Contains(strings.ToLower(w), "each of ") {
			continue
		}
		n++
		body := w
		if at := stepAt(w); at >= 0 {
			body = w[:at]
		}
		if thingAloneIn(l.c, body) {
			t.Errorf("%s: names one %q where it counts two: %q", l.name, thingAlone(l.c.Place), w)
		}
		re := oneThingInABody
		if l.c.Place.Kind == "" {
			re = oneEntryInABody
		}
		if m := re.FindString(body); m != "" {
			t.Errorf("%s: %q speaks of one where it counts two: %q", l.name, m, w)
		}
	}
	if n < 40 {
		t.Fatalf("only %d merged lines checked", n)
	}
	// The review's own sentences.
	for _, c := range []struct {
		c    Change
		want string
	}{
		{Change{Kind: ChangePictureUnusable, Place: tabPlace, Field: "value", Reason: reasonTooBig, ShowsNow: reasonBehind},
			`Dashboard "Home", each of the 2 tabs named "Apps": each tab's background was bigger than HOPS takes, so ` +
				`it was removed and each tab now shows what's behind it. To choose others: `},
		{Change{Kind: ChangeBuiltInMissing, Place: dashPlace, Field: "value", Old: "/presets/old-sky.jpg", ShowsNow: reasonBehind},
			`Each of the 2 dashboards named "Home" had a built-in background that HOPS 3.2.0 doesn't have, so it was removed and ` +
				`each dashboard now shows what's behind it. To choose others: `},
		{Change{Kind: ChangePictureMissing, Place: dashPlace, Field: "images", ShowsNow: reasonSlideGone},
			`Each of the 2 dashboards named "Home": each dashboard's slideshow used a background that HOPS couldn't find`},
		{Change{Kind: ChangePictureMissing, Place: tabPlace, Field: "images", ShowsNow: reasonSlideshowEmpty},
			`with no backgrounds left in it, each tab now shows what's behind it.`},
		{Change{Kind: ChangeHidden, Place: tilePlace, Field: "icon", Reason: reasonPictureIconShown}, `. Each looks exactly as before. Nothing to do.`},
		{Change{Kind: ChangeColourWritten, Place: folderPlace, Field: "color", Reason: reasonColourFilled}, `so each looks exactly as before.`},
		{Change{Kind: ChangePictureFromData, Place: tilePlace, Field: "icon", New: "Uploaded Image 1"}, `, and each still uses it.`},
		{Change{Kind: ChangeOutsideCopied, Place: tilePlace, Field: "icon"}, `so each looks the same and keeps its icon`},
		{Change{Kind: ChangeUnknownValue, Place: folderPlace, Field: "display", Old: "sideways", Reason: reasonReadOpen}, `; each is open, as it was drawn.`},
	} {
		if w := twoNamedAlike(c.c); !strings.Contains(w, c.want) {
			t.Errorf("%s: %q, want %q", c.c.Kind, w, c.want)
		}
	}
	// One of them: the thing by its short name, once (the singular the review's replacements start from).
	for _, c := range []struct {
		c    Change
		want string
	}{
		{Change{Kind: ChangePictureUnusable, Place: tabPlace, Field: "value", Reason: reasonTooBig, ShowsNow: reasonBehind},
			`Dashboard "Home", tab "Apps": the tab's background was bigger than HOPS takes, so it was removed and the ` +
				`tab now shows what's behind it. To choose another: `},
		{Change{Kind: ChangePictureMissing, Place: tabPlace, Field: "value", ShowsNow: reasonBehind},
			`Dashboard "Home", tab "Apps": the tab's background was one HOPS couldn't find among its files, so it was ` +
				`removed and the tab now shows what's behind it. To choose another: `},
		{Change{Kind: ChangeBuiltInMissing, Place: dashPlace, Field: "value", Old: "/presets/old-sky.jpg", ShowsNow: reasonBehind},
			`Dashboard "Home": the dashboard had a built-in background that HOPS 3.2.0 doesn't have, so it was removed and the ` +
				`dashboard now shows what's behind it. To choose another: `},
	} {
		if w := sentenceOf(WordsFor(c.c)); !strings.HasPrefix(w, c.want) || strings.Contains(w, "and it now shows") {
			t.Errorf("%s: %q, want %q", c.c.Kind, w, c.want)
		}
	}
}

// alikeOnlyLines are lines real data can give for two things named alike that the every-line list has no fixture of
// its own for (review 3.6c list r5, R5-8: in place of the address given to two dashboards named alike, which can't
// read alike, as each dashboard has an address of its own).
var alikeOnlyLines = []struct {
	name string
	c    Change
}{
	{"outside-removed (a dashboard's background)", Change{Kind: ChangeOutsideRemoved, Place: dashPlace, Field: "value",
		Reason: removalUnreached, ShowsNow: reasonBehind}},
	{"picture-missing (a folder's background)", Change{Kind: ChangePictureMissing, Place: folderBackground, Field: "value",
		ShowsNow: reasonBehind}},
	{"unknown-value (read as before, a link tile)", Change{Kind: ChangeUnknownValue, Place: tilePlace, Field: "type",
		Old: "sideways", Reason: reasonReadLink}},
}

// R5-8: an address given to a dashboard never reads the same for two (each has its own), so the list holds no merged
// line for it; the line made in its place is one real data can give.
func TestNoMergedLineForAnAddressGiven(t *testing.T) {
	for _, l := range everyLine {
		if l.c.Kind != ChangeAddressGiven || l.c.Reason == reasonNoName {
			continue
		}
		a, b := l.c, l.c
		a.ID, b.ID = "a", "b"
		b.New = textOf(a.New) + "-2" // two dashboards never share an address
		if items := alikeAsOne([]Change{a, b}); len(items) != 2 {
			t.Errorf("%s: two dashboards' addresses read as one line: %+v", l.name, items)
		}
	}
	for _, l := range alikeOnlyLines {
		if w := twoNamedAlike(l.c); !strings.Contains(strings.ToLower(w), "each of the 2 ") {
			t.Errorf("%s: no line for two named alike: %q", l.name, w)
		}
	}
}

// Review 3.6c list r5, R5-2 (controller, 2026-12-06, as R4-1): the upgrade list says nothing about ids HOPS 2 had
// repeated, as nothing a person keeps or shares holds them and nothing they see changed; the log keeps it.
func TestTheUpgradeListSaysNothingOfRepeatedIDs(t *testing.T) {
	for _, k := range ChangeKinds {
		if k == "renamed" {
			t.Fatal(`the list still has a kind "renamed"`)
		}
	}
	dup, err := convertFixture(t, "configdoc/testdata/v2_dup_ids.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(dup.conv.Changes) == 0 {
		t.Log("no lines at all for the fixture")
	}
	for _, c := range dup.conv.Changes {
		if c.Kind == "renamed" || strings.Contains(c.Words(), "tells them apart") || strings.Contains(c.Words(), "mix them up") {
			t.Errorf("a line about repeated ids: %+v %q", c, c.Words())
		}
	}
}
