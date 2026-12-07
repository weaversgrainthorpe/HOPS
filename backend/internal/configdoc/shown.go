package configdoc

// Whether a picture a dashboard holds is shown: the one rule, read by the store (the pictures it copies in from other
// sites) and the import (a picture it couldn't add that nothing shows is under Nothing to do; review 3.6c list r13,
// R13-8).

// IconHidden reports that o holds an icon picture nothing shows: a tile (tile true: not a folder, a note or a tab) with
// No icon on, or a folder whose title is hidden and whose closed picture isn't its own icon.
func IconHidden(o Obj, tile bool) bool {
	if tile && o["noIcon"] == true {
		return true
	}
	return o["kind"] == "folder" && o["showTitle"] == false && o["minimisedIcon"] != "own"
}

// BackgroundHidden reports that the background b holds a picture or slideshow it doesn't show: it is set to use what's
// behind it.
func BackgroundHidden(b Obj) bool {
	in, has := b["inherit"]
	return has && in != nil && in != false
}
