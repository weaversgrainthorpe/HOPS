package store

// IconsNow is the one sentence, after an import's line about icons it couldn't bring in, saying what each place that
// lost its icon shows now and the clicks to choose another, naming only the kinds there are (review 3.6c list r14,
// R14-3; r15, R15-2: the api's icon-set line and the converters' icon lines share it, tenet 12): a tile shows HOPS's
// plain icon (its pencil, Edit icon), a folder or a tab no icon (its pencil, or the pencil next to the tab's name,
// Choose an icon). "The" for one of a kind, "each" for several. autoMatch is the converters' tiles: the plain icon,
// or one matched by its name when Auto-match icons is ticked. "" when no place lost its icon.
func IconsNow(tiles, folders, tabs int, autoMatch bool) string {
	const top = "open the dashboard, click the pencil in the top bar, then "
	// The folders' and tabs' part: who has no icon, and the pencil to click.
	var none, pencil string
	switch {
	case folders > 0 && tabs > 0:
		none, pencil = "each folder or tab", "the folder's pencil or the pencil next to the tab's name"
	case folders == 1:
		none, pencil = "the folder", "the folder's pencil"
	case folders > 1:
		none, pencil = "each folder", "the folder's pencil"
	case tabs == 1:
		none, pencil = "the tab", "the pencil next to the tab's name"
	case tabs > 1:
		none, pencil = "each tab", "the pencil next to the tab's name"
	}
	tile := "Each tile"
	if tiles == 1 {
		tile = "The tile"
	}
	shows := " now shows HOPS's plain icon"
	if autoMatch {
		shows = " got the plain icon, or one matched by its name when Auto-match icons is ticked"
	}
	switch {
	case tiles > 0 && none == "":
		return tile + shows + ". To choose another: " + top + "the tile's pencil, and click Edit icon."
	case tiles == 0 && none == "":
		return ""
	case tiles == 0:
		return capitalFirst(none) + " now has no icon. To choose one: " + top + pencil + ", and click Choose an icon."
	}
	return tile + shows + ", and " + none + " has no icon. To choose one: " + top +
		"the tile's pencil and click Edit icon, or " + pencil + " and click Choose an icon."
}

// capitalFirst is s with its first letter a capital (s is HOPS's own words, plain ASCII).
func capitalFirst(s string) string {
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		return s
	}
	return string(s[0]-'a'+'A') + s[1:]
}
