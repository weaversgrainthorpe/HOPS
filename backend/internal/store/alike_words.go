package store

import "strings"

// The words of a line that stands for several lines that read the same (alikeAsOne; review 3.6c list fixes, M1):
// said in the reader's words, never "each of the N" of one thing.

// sameThingWords are the words w of c's line, said of n facts about the one thing c is about (one tile with two
// settings HOPS doesn't know): the kind's own words for several when it has them, else w with how many times.
func sameThingWords(c Change, w string, n int) string {
	switch c.Kind {
	case ChangeUnknownField:
		return unknownFieldWords(c, n)
	}
	return w + ". This happened " + CountText(n) + " times to " + thingAlone(c.Place) + "; Details name each"
}

// manyThingsWords are the words w of c's line, said of n different things that read the same. Things of their own (a
// tile or folder with its inner reference: named) are named all at once where the line names the one ("each of the 2
// tiles named "Untitled""); otherwise w with how many times.
func manyThingsWords(c Change, w string, n int, named bool) string {
	switch c.Place.Kind {
	case "", PlaceDashboard, PlaceTab:
	default:
		one := "the " + kindWord(c.Place.Kind) + " " + quotedText(nameOr(c.Place.Name))
		if named && strings.Contains(w, one) {
			all := "each of the " + CountText(n) + " " + kindWord(c.Place.Kind) + "s named " + quotedText(nameOr(c.Place.Name))
			return strings.Replace(w, one, all, 1)
		}
	}
	return w + ". This happened " + CountText(n) + " times here; Details name each"
}
