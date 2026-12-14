package store

import (
	"path"
	"strings"
)

// The pictures an older file carries (or names but doesn't carry) that the import couldn't add (phase 3.9 b12l, gap
// 2). The conversion removes each from where it was used, as the upgrade does, and the removal is recorded for
// Settings › Database › Removed pictures (import_pictures.go); but the reader's lines are the import's own, as the old
// import said them (review 3.6c lists r10, R10-7; r11, R11-2; r12, R12-4): the picture named by its file name, why it
// couldn't be added, where the imported dashboards used it and what each place shows now, and the clicks to put it
// back. Never the upgrade's "HOPS couldn't find among its files": the reader is importing a file, not upgrading.

// ImportFilePicture is one picture of an older file the import couldn't add.
type ImportFilePicture struct {
	// Ref is the picture's address as the file's dashboards used it (with any password or key masked): which kind it
	// is (an icon's /icons/… or a background's /backgrounds/…), never shown. Removal.Pictures names it the same way.
	Ref string
	// Why is the reason key: ChangePictureMissing's "" (not in the file), or one of ChangePictureUnusable's.
	Why  string
	Uses []PictureUse
}

// filePictureChanges takes out of changes the lines about the file's own pictures that couldn't be added (missing, or
// unusable), grouped by picture in the order the dashboards first used each; the rest are returned as they were.
// A picture inside an address (data:) or at another website isn't one of the file's pictures: its line stays.
func filePictureChanges(changes []Change) (rest []Change, pics []ImportFilePicture) {
	at := map[string]int{}
	for _, c := range changes {
		ref := textOf(c.Old)
		if (c.Kind != ChangePictureMissing && c.Kind != ChangePictureUnusable) || ref == "" || isDataAddress(ref) || isOutside(ref) {
			rest = append(rest, c)
			continue
		}
		why := ""
		if c.Kind == ChangePictureUnusable {
			why = c.Reason
		}
		k := shown(ref) + "\x00" + why
		i, seen := at[k]
		if !seen {
			i = len(pics)
			at[k] = i
			pics = append(pics, ImportFilePicture{Ref: shown(ref), Why: why})
		}
		pics[i].Uses = append(pics[i].Uses, PictureUse{
			Place:      c.Place,
			Background: c.Field == "value" || c.Field == "images",
			Slideshow:  c.Field == "images",
		})
	}
	return rest, pics
}

// filePictureWhy is why a picture of the file couldn't be added, in the old import's plain words.
func filePictureWhy(why string) string {
	switch why {
	case "":
		return "it isn't in the file"
	case reasonUnreadable, reasonEmptyFile:
		return "its copy in the file is damaged"
	case reasonTooBig:
		return "it is bigger than HOPS takes for a picture"
	case reasonNotAddress:
		return "the file names it in a way HOPS can't use"
	}
	return "it isn't a kind of picture HOPS takes"
}

// Line is the picture's line for the import's result (under Check these): `The icon "x.png" couldn't be added: why.
// Dashboard "Home", tab "Main": the tile "NAS" now shows HOPS's plain icon. To use the picture, add it with Upload
// icons on Settings › Icons, then open the dashboard, …`.
func (p ImportFilePicture) Line() string {
	const icons, backgrounds = "Upload icons on Settings › Icons", "Upload backgrounds on Settings › Backgrounds"
	name := path.Base(pathOf(p.Ref))
	if name == "." || name == "/" || name == "" {
		name = "a picture with no name"
	}
	why := filePictureWhy(p.Why)
	var head, upload string
	switch {
	case strings.HasPrefix(p.Ref, "/icons/") || strings.HasPrefix(p.Ref, "/api/icons/"):
		head, upload = "The icon "+quotedText(name)+" couldn't be added: "+why+".", icons
	case strings.HasPrefix(p.Ref, "/backgrounds/") || strings.HasPrefix(p.Ref, "/presets/"):
		head, upload = "The background "+quotedText(name)+" couldn't be added: "+why+".", backgrounds
	default:
		// Its address says no kind: the upload of the kind it was used as, both only when it was used as both.
		head = "The picture " + quotedText(name) + " couldn't be added: " + why + "."
		asIcon, asBackground := false, false
		for _, u := range p.Uses {
			asBackground = asBackground || u.Background
			asIcon = asIcon || !u.Background
		}
		switch {
		case asIcon && !asBackground:
			upload = icons
		case asBackground && !asIcon:
			upload = backgrounds
		default:
			upload = icons + " (or, for a background, " + backgrounds + ")"
		}
	}
	shows, clicks := PictureUsesWords(p.Uses)
	return head + " " + shows + ". To use the picture, add it with " + upload + ", then " + clicks + "."
}
