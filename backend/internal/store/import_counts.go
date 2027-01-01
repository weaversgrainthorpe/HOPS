package store

import (
	"errors"
	"strings"
)

// ImportCounts is what an import brings in, counted from the dashboards it would add, as the Import dialog says it
// ("1 tab, 3 folders and 8 tiles, 1 of them a note"; importResult.ts ImportCounts): the one count, so the preview's
// and the import's can never disagree. Tiles counts every tile, notes included.
type ImportCounts struct {
	Dashboards int `json:"dashboards"`
	Tabs       int `json:"tabs"`
	Folders    int `json:"folders"`
	Tiles      int `json:"tiles"`
	Notes      int `json:"notes"`
	// The tiles' icons (notes have none): Font Awesome (built in), any other icon or picture, and the plain icon,
	// where the file's icon couldn't be brought in or it had none.
	FontAwesome int `json:"fontAwesome"`
	OtherIcons  int `json:"otherIcons"`
	Generic     int `json:"generic"`
	// Links: the tiles in the Links folder an import of another app's file makes from its page's header links.
	Links int `json:"links"`
}

// importLinksFolderID is the Links folder's id as package converters makes it (its linksFolder), kept by the
// conversion until the import gives the folder its own.
const importLinksFolderID = "group-links"

// genericIcon is the plain icon a converted tile shows when its app's icon couldn't come across (the converters' genericIcon).
const genericIcon = "mdi:application"

// Add counts d into c, as it comes from the file (before the import gives it fresh ids, or Auto-match icons an icon).
func (c *ImportCounts) Add(d *Dashboard) {
	c.Dashboards++
	c.Tabs += len(d.Tabs)
	d.Walk(func(_ *Tab, folders []*Item, it *Item) {
		if it.Kind == KindFolder {
			c.Folders++
			return
		}
		c.Tiles++
		if len(folders) == 1 && folders[0].ID == importLinksFolderID {
			c.Links++
		}
		switch {
		case it.Kind == KindNote:
			c.Notes++ // a note shows no icon
		case strings.HasPrefix(it.Icon, "fa6-"):
			c.FontAwesome++
		case it.Icon == "" || it.Icon == "none" || it.Icon == genericIcon:
			c.Generic++
		default:
			c.OtherIcons++
		}
	})
}

// dryRunRef is the picture a dry run of the conversion (ConvertAny with no Adder) gives a thing whose picture the
// import would bring in: one of yours, as it will be (a well-formed one; a dry run saves nothing that points at it).
const dryRunRef = "yours:1"

// dryRunOutsideRef is dryRunRef for a picture at another website, which the import tries to copy: told apart so the
// preview counts a tile's icon once (outsideIcons).
const dryRunOutsideRef = "yours:2"

// outsideIcons is how many of the OtherIcons Add counts for d, as the preview's dry run converted it, are at another
// website.
func outsideIcons(d *Dashboard) int {
	n := 0
	d.Walk(func(_ *Tab, _ []*Item, it *Item) {
		if it.Kind != KindFolder && it.Kind != KindNote && it.Icon == dryRunOutsideRef {
			n++
		}
	})
	return n
}

// previewPics answers a dry run's pictures as the import would find them: those the file carries; one at another
// website as copied in (the import tries once; the preview contacts nothing); any other isn't there.
type previewPics struct {
	file filePictures
}

func (p previewPics) Picture(list, ref string) (OldPicture, bool, error) {
	if pic, ok, err := p.file.Picture(list, ref); ok || err != nil {
		return pic, ok, err
	}
	if isOutside(ref) && outsideRefused(ref) {
		return OldPicture{NotCopied: removalRefused}, false, nil // the import refuses it before any fetch
	}
	if isOutside(ref) {
		return OldPicture{Ref: dryRunOutsideRef}, true, nil
	}
	return OldPicture{}, false, nil
}

func (previewPics) leavesOutRefusedTiles() {}

// UploadCheck gives each picture the dry run would bring in exactly the checks the import gives it (importPics'
// UploadCheck), then the door's own (takes), so the preview names every picture the import leaves out (phase 3.9
// b12q). A picture the door refuses is said as the import's line says it (filePictureWhy). Before any decode each
// picture's header is checked, and icons are decoded one at a time (upload_checks.go), so a preview costs a Pi Zero
// no more than the import does.
func (p previewPics) UploadCheck(list, ref string, b []byte) ([]byte, error) {
	b, err := asUploaded(list, claimedType(ref), b)
	if err != nil {
		return nil, err
	}
	door := iconList
	if list == "backgrounds" {
		door = backgroundList
	}
	if _, err := takes(door, b); err != nil {
		return nil, errors.New(filePictureWhy(reasonNotAPicture, list))
	}
	return b, nil
}

// ImportPreviewLines words the preview's NotKept as the import's result will list them, worded for before it: the
// same items, in the same words (ImportChangeLines), told as what the import will do.
func ImportPreviewLines(changes []Change) []string {
	var out []string
	for _, it := range alikeAsOne(changes) {
		out = append(out, sentenceOf(it.Words))
	}
	return out
}
