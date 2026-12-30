package store

import (
	"regexp"
	"strings"
	"testing"
)

// Review 3.6c list r4, R4-6: a line for several things named alike says its step in the kind's own words for several
// ("To give each an address", "open each dashboard"), never a blind "it" → "them": words about another thing stay
// ("tidy it", the tab; "the part … that holds it", the key). Every line of the every-line list that can stand for two
// things named alike is made so here, and its merged line is in the list.
func TestEveryLineForTwoNamedAlike(t *testing.T) {
	two := func(c Change) (string, bool) {
		a, b := c, c
		a.ID, b.ID = c.ID+"-a", c.ID+"-b"
		items := alikeAsOne([]Change{a, b})
		if len(items) != 1 {
			return "", false
		}
		return sentenceOf(items[0].Words), items[0].LookAt
	}
	oneThing := regexp.MustCompile(`\b(it|its)\b`)
	for _, l := range append(append([]struct {
		name string
		c    Change
	}{}, everyLine...), alikeOnlyLines...) {
		if l.c.Kind == ChangeAddressGiven && l.c.Reason != reasonNoName {
			continue // each dashboard has an address of its own, so two never read alike (review 3.6c list r5, R5-8)
		}
		if _, _, _, named := yourListNamedAlike(l.c, WordsFor(l.c)); l.c.Place.Kind == "" && !named {
			continue // not about a thing with a name of its own: its lines for several are counted (TestEveryMergedLine…)
		}
		w, lookAt := two(l.c)
		if w == "" || !strings.Contains(strings.ToLower(w), "each of ") {
			continue // the kind counts several in its own words (countedWords): listed by TestEveryMergedLine…
		}
		at := stepAt(w)
		if at >= 0 && oneThing.MatchString(keptOne.Replace(w[at:])) {
			t.Errorf("%s: its step for two named alike speaks of one: %q", l.name, w)
		}
		if _, listed := severalSteps[l.c.Kind]; listed && strings.Contains(w, "This happened") {
			t.Errorf("%s: the last resort for a kind with words for several: %q", l.name, w)
		}
		class := "nothing to do"
		if lookAt {
			class = "look at"
		}
		t.Logf("LINE %s, 2 named alike [%s]: %s", l.name, class, w)
	}
	for _, c := range []struct {
		c          Change
		want, nope string
	}{
		{Change{Kind: ChangeNoAddress, Place: tilePlace, Field: "url", ID: "t"}, "To give each an address: open the dashboard, " +
			"click the pencil in the top bar, then each tile's pencil, and fill in Address.", "give them one"},
		{Change{Kind: ChangePictureMissing, Place: dashPlace, Field: "value", ID: "d", ShowsNow: reasonBehind},
			"To choose others: open each dashboard, click the pencil in the top bar, then Dashboard", "open the dashboard"},
		{Change{Kind: ChangeFolderGrown, Place: folderPlace, Field: "placement", Old: "4×2", New: "4×3", ID: "f"},
			"you may want to look at the tab and tidy it.", "tidy them"},
		{Change{Kind: ChangeAddressHasKey, Place: tilePlace, Field: "url", ID: "t"},
			`To take them out: open the dashboard, click the pencil in the top bar, then each tile's pencil, remove the ` +
				`password (the name:password@ part) or the key (the part after "?" that holds it)`, "holds them"},
	} {
		w, _ := two(c.c)
		if !strings.Contains(w, c.want) || strings.Contains(w, c.nope) {
			t.Errorf("%s:\n%s\nwant it to say %q, never %q", c.c.Kind, w, c.want, c.nope)
		}
	}
}
