package store

import "github.com/weaversgrainthorpe/HOPS/internal/counted"

// What a place that lost its icon shows now, one way wherever it is said (Task 6.1, R5-2; tenet 12): with no icon
// chosen a tile shows HOPS's plain icon, and anything else (a folder, a tab, a note, a category) has no icon
// (iconPointer.ts drawnIcon's "nothing chosen").

// showsPlainIcon: an item or place of kind shows HOPS's plain icon when it has none of its own.
func showsPlainIcon(kind string) bool { return kind == KindLink || kind == KindScript }

// lostIconNow is what one place of kind, or several, now shows: "now shows HOPS's plain icon", "now have no icon".
func lostIconNow(kind string, several bool) string {
	switch {
	case showsPlainIcon(kind) && several:
		return "now show HOPS's plain icon"
	case showsPlainIcon(kind):
		return "now shows HOPS's plain icon"
	case several:
		return "now have no icon"
	}
	return "now has no icon"
}

// LostIconPlaces is what the n places that used an icon now show, tiles of them being tiles: "2 places that used it now
// have no icon"; with both kinds, "of the 3 places that used it, tiles now show HOPS's plain icon and the others have no
// icon" (mixed: the words then start with "of the").
func LostIconPlaces(n, tiles int) (words string, mixed bool) {
	places := counted.Words(n, "place", "places") + " that used it"
	switch {
	case tiles <= 0:
		return places + " " + lostIconNow("", n > 1), false
	case tiles >= n:
		return places + " " + lostIconNow(KindLink, n > 1), false
	}
	others := "the others have"
	if n-tiles == 1 {
		others = "the other has"
	}
	tilesNow := "tiles now show"
	if tiles == 1 {
		tilesNow = "the tile now shows"
	}
	return "of the " + places + ", " + tilesNow + " HOPS's plain icon and " + others + " no icon", true
}
