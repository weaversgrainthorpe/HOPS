package store

import "strings"

// PictureUse is one place a picture of an imported file was used: a tile's, folder's or tab's icon, or a dashboard's,
// tab's or folder's background (Background), one of several pictures of a slideshow when Slideshow is set.
type PictureUse struct {
	Place      Place
	Background bool
	Slideshow  bool
	// Hidden: held there but not shown (configdoc.IconHidden, configdoc.BackgroundHidden): nothing there changes
	// without it, so the words leave it out (review 3.6c list r13, R13-8).
	Hidden bool
}

// PictureUsesWords is, for a picture of an import that couldn't be added, what each place that used it now shows, in
// the upgrade list's place words (`Dashboard "Home", tab "Main": the tile "Router" now shows HOPS's plain icon`, or a folder
// or tab "now has no icon"; the icons of one tab said together), and the clicks that choose another picture there ("open the
// dashboard, click the pencil in the top bar, then the tile's pencil, and click Edit icon"), each place kind's own path (review 3.6c list
// r11, R11-2). A use where the picture is held but not shown (Hidden) is left out: nothing there changes (r13, R13-8).
// Neither ends with a full stop. "", "" when nothing used it, or nothing showed it.
func PictureUsesWords(uses []PictureUse) (shows, clicks string) {
	shown := ShownUses(uses)
	if len(shown) == 0 {
		return "", ""
	}
	return pictureShows(shown), pictureClicks(shown)
}

// ShownUses is uses without those where the picture is held but not shown (Hidden), in the same order.
func ShownUses(uses []PictureUse) []PictureUse {
	var out []PictureUse
	for _, u := range uses {
		if !u.Hidden {
			out = append(out, u)
		}
	}
	return out
}

// pictureShows: one sentence for the icons of each tab, one for each background.
func pictureShows(uses []PictureUse) string {
	var sentences []string
	type tabKey struct{ dashboard, tab string }
	iconsAt := map[tabKey]int{} // the sentence index of a tab's icons
	var iconThings [][]Place
	for _, u := range uses {
		if u.Background {
			sentences = append(sentences, backgroundShows(u))
			continue
		}
		k := tabKey{u.Place.Dashboard, u.Place.Tab}
		if i, ok := iconsAt[k]; ok {
			iconThings[i] = append(iconThings[i], u.Place)
			continue
		}
		iconsAt[k] = len(iconThings)
		iconThings = append(iconThings, []Place{u.Place})
		sentences = append(sentences, "") // filled below, in its place
	}
	n := 0
	for i, s := range sentences {
		if s == "" {
			sentences[i] = iconsShow(iconThings[n])
			n++
		}
	}
	return strings.Join(sentences, ". ")
}

// iconsShow: `Dashboard "Home", tab "Main": the tiles "NAS" and "Pi" now show HOPS's plain icon`; of places of both kinds
// (lostIconNow), the tiles first: `the tile "NAS" now shows HOPS's plain icon, and the folder "Tools" now has no icon`.
func iconsShow(places []Place) string {
	var plain, none []Place
	for _, p := range places {
		if showsPlainIcon(p.Kind) {
			plain = append(plain, p)
		} else {
			none = append(none, p)
		}
	}
	var parts []string
	for _, of := range [][]Place{plain, none} {
		if len(of) > 0 {
			parts = append(parts, namesOfPlaces(of)+" "+lostIconNow(of[0].Kind, len(of) > 1))
		}
	}
	return whereWords(places[0]) + ": " + strings.Join(parts, ", and ")
}

// namesOfPlaces: `the tiles "NAS" and "Pi" in the folder "Apps"`.
func namesOfPlaces(places []Place) string {
	// Several tiles of one folder (or of none) are named once, with their folder: `the tiles "E" and "F" in the folder
	// "Apps"`; otherwise each thing with its own place.
	oneFolder := true
	var names, things []string
	for _, p := range places {
		oneFolder = oneFolder && p.Kind == KindLink && p.Folder == places[0].Folder
		names = append(names, quotedText(nameOr(p.Name)))
		things = append(things, thingWords(p))
	}
	what := andList(things)
	if oneFolder && len(places) > 1 {
		what = "the tiles " + andList(names)
		if f := places[0].Folder; f != "" {
			what += " in the folder " + quotedText(nameOr(f))
		}
	}
	return what
}

// backgroundShows: `Dashboard "Home", tab "Main" now shows what's behind it`, or a slideshow that goes on without it.
func backgroundShows(u PictureUse) string {
	p := u.Place
	if u.Slideshow {
		switch p.Kind {
		case PlaceDashboard:
			return whereWords(p) + ": the dashboard's slideshow goes on without it"
		case PlaceTab:
			return whereWords(p) + ": the tab's slideshow goes on without it"
		}
		// The slideshow is the background: "the slideshow of the folder", never "of the background of the folder"
		// (as the old import and the upgrade's lines say it; b12n).
		thing := p
		thing.Part = ""
		return whereWords(p) + ": the slideshow of " + thingWords(thing) + " goes on without it"
	}
	switch p.Kind {
	case PlaceDashboard, PlaceTab:
		return whereWords(p) + " now shows what's behind it"
	}
	return whereWords(p) + ": " + thingWords(p) + " now shows what's behind it"
}

// pictureClicks: each dashboard opened, then each place kind's pencil (placePencil), then the button.
func pictureClicks(uses []PictureUse) string {
	dashboards := map[string]bool{}
	seen := map[Place]bool{}
	counts := map[string]int{}
	var kinds []string
	edit, choose, background := false, false, false // Edit icon on a tile (it shows the plain one), Choose an icon elsewhere
	for _, u := range uses {
		dashboards[u.Place.Dashboard] = true
		switch {
		case u.Background:
			background = true
		case showsPlainIcon(u.Place.Kind):
			edit = true
		default:
			choose = true
		}
		if seen[u.Place] {
			continue
		}
		seen[u.Place] = true
		if counts[u.Place.Kind] == 0 {
			kinds = append(kinds, u.Place.Kind)
		}
		counts[u.Place.Kind]++
	}
	open := "open the dashboard"
	if len(dashboards) > 1 {
		open = "open each dashboard"
	}
	var steps []string
	for _, k := range kinds {
		steps = append(steps, placePencil(k, counts[k] > 1))
	}
	var clicks []string
	switch {
	case edit && choose:
		clicks = append(clicks, "click Edit icon or Choose an icon")
	case edit:
		clicks = append(clicks, "click Edit icon")
	case choose:
		clicks = append(clicks, "click Choose an icon")
	}
	if background {
		clicks = append(clicks, "choose a background")
	}
	return open + ", click the pencil in the top bar, then " + strings.Join(steps, " or ") + ", and " + strings.Join(clicks, " or ")
}
