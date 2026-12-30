package store

import (
	"context"
	"database/sql"
	"path"
	"slices"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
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
	Why string
	// BuiltIn: a built-in picture (one HOPS ships) the file names that this version of HOPS doesn't include, so there
	// is nothing to upload (ChangeBuiltInMissing named by its picture address; review 3.6c list r11, R11-1).
	BuiltIn bool
	// Refusal: why an upload's checks refused it, in the upload's words (upload_checks.go); "" for any other Why.
	Refusal string
	Uses    []PictureUse
}

// filePictureChanges takes out of changes the lines about the file's own pictures that couldn't be added (missing, or
// unusable, or a built-in one named by its picture address that this HOPS doesn't have), grouped by picture in the
// order the dashboards first used each; the rest are returned as they were. A picture inside an address (data:) or at
// another website isn't one of the file's pictures, nor is a built-in named by its key: its line stays.
func filePictureChanges(changes []Change) (rest []Change, pics []ImportFilePicture) {
	at := map[string]int{}
	for _, c := range changes {
		ref, builtIn := textOf(c.Old), c.Kind == ChangeBuiltInMissing
		if builtIn {
			ref = c.pictureRef
		}
		if (c.Kind != ChangePictureMissing && c.Kind != ChangePictureUnusable && !builtIn) || ref == "" || isDataAddress(ref) || isOutside(ref) {
			rest = append(rest, c)
			continue
		}
		why := ""
		if c.Kind == ChangePictureUnusable {
			why = c.Reason
		}
		k := shown(ref) + "\x00" + why + "\x00" + c.Kind + "\x00" + c.refusal
		i, seen := at[k]
		if !seen {
			i = len(pics)
			at[k] = i
			pics = append(pics, ImportFilePicture{Ref: shown(ref), Why: why, BuiltIn: builtIn, Refusal: c.refusal})
		}
		pics[i].Uses = append(pics[i].Uses, PictureUse{
			Place:      c.Place,
			Background: c.Field == "value" || c.Field == "images",
			Slideshow:  c.Field == "images",
		})
	}
	return rest, pics
}

// filePictureWhy is why a picture of the file couldn't be added, in the old import's plain words; list ("icons" or
// "backgrounds") is the kind it was used as, for the size HOPS takes.
func filePictureWhy(why, list string) string {
	switch why {
	case "":
		return "it isn't in the file"
	case reasonUnreadable, reasonEmptyFile:
		return "its copy in the file is damaged"
	case reasonTooBig:
		kind := "an icon"
		if list == "backgrounds" {
			kind = "a background"
		}
		return "it is bigger than the " + mbWords(maxDataPicture(list)) + " HOPS takes for " + kind + " in an import"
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
	name := p.name()
	shows, clicks := PictureUsesWords(p.Uses)
	if p.BuiltIn {
		// Nothing to upload: where it was used, and how to choose another (the old import's builtInMissingLine).
		what := "built-in background"
		if strings.HasPrefix(p.Ref, "/api/icons/") {
			what = "built-in icon"
		}
		return "The " + what + " " + quotedText(name) + " isn't in this version of HOPS, so it couldn't be added. " +
			shows + ". To choose another: " + clicks + "."
	}
	var head, upload string
	why := func(list string) string {
		if p.Refusal != "" {
			return p.Refusal
		}
		return filePictureWhy(p.Why, list)
	}
	switch {
	case strings.HasPrefix(p.Ref, "/icons/") || strings.HasPrefix(p.Ref, "/api/icons/"):
		head, upload = "The icon "+quotedText(name)+" couldn't be added: "+why("icons")+".", icons
	case strings.HasPrefix(p.Ref, "/backgrounds/") || strings.HasPrefix(p.Ref, "/presets/"):
		head, upload = "The background "+quotedText(name)+" couldn't be added: "+why("backgrounds")+".", backgrounds
	default:
		// Its address says no kind: the upload of the kind it was used as, both only when it was used as both.
		asIcon, asBackground := p.usedAs()
		head = "The picture " + quotedText(name) + " couldn't be added: " + why(p.list()) + "."
		switch {
		case asIcon && !asBackground:
			upload = icons
		case asBackground && !asIcon:
			upload = backgrounds
		default:
			upload = icons + " (or, for a background, " + backgrounds + ")"
		}
	}
	return head + " " + shows + ". To use the picture, add it with " + upload + ", then " + clicks + "."
}

// usedAs is whether the picture was used as an icon (anywhere not a background), and as a background.
func (p ImportFilePicture) usedAs() (asIcon, asBackground bool) {
	for _, u := range p.Uses {
		asBackground = asBackground || u.Background
		asIcon = asIcon || !u.Background
	}
	return asIcon, asBackground
}

// list is the kind the picture is, for the size HOPS takes ("icons" or "backgrounds"): its address's kind, or, when
// the address says none, a background only when it was used only as one.
func (p ImportFilePicture) list() string {
	switch {
	case strings.HasPrefix(p.Ref, "/icons/") || strings.HasPrefix(p.Ref, "/api/icons/"):
		return "icons"
	case strings.HasPrefix(p.Ref, "/backgrounds/") || strings.HasPrefix(p.Ref, "/presets/"):
		return "backgrounds"
	}
	if asIcon, asBackground := p.usedAs(); asBackground && !asIcon {
		return "backgrounds"
	}
	return "icons"
}

// name is the picture's file name as its lines say it.
func (p ImportFilePicture) name() string {
	name := path.Base(pathOf(p.Ref))
	if name == "." || name == "/" || name == "" {
		name = "a picture with no name"
	}
	return name
}

// TooBigPreviewLines are the preview's lines for the pictures of an older file over the most HOPS takes for their kind
// in an import (phase 3.9 b12n): one line for each kind, counted, the limit said as the import's line says it (Line),
// each picture named by its file name, once; none for none. The import lists where each was used.
func TooBigPreviewLines(pics []ImportFilePicture) []string {
	var out []string
	for _, k := range []struct{ list, one, many, kind string }{
		{"icons", "icon in the file is", "icons in the file are", "an icon"},
		{"backgrounds", "background in the file is", "backgrounds in the file are", "a background"},
	} {
		var names []string
		for _, p := range pics {
			if p.Why == reasonTooBig && p.list() == k.list && !slices.Contains(names, quotedText(p.name())) {
				names = append(names, quotedText(p.name()))
			}
		}
		if len(names) == 0 {
			continue
		}
		limit := " bigger than the " + mbWords(maxDataPicture(k.list)) + " HOPS takes for " + k.kind + " in an import"
		out = append(out, counted.Words(len(names), k.one+limit, k.many+limit)+": "+joinAnd(names)+
			ImportListsWhere(len(names), "what to do"))
	}
	return out
}

// DamagedPreviewLines are the preview's lines for the pictures an older file carries that the import can't add because
// their copy in the file is damaged or empty, or the file names them in a way HOPS can't use: one line for each
// reason, counted, each picture named by its file name, once, the reason as the import's line says it
// (filePictureWhy); none for none.
func DamagedPreviewLines(pics []ImportFilePicture) []string {
	var out []string
	var reasons []string
	names := map[string][]string{}
	for _, p := range pics {
		why := filePictureWhy(p.Why, p.list())
		if _, ok := names[why]; !ok {
			reasons = append(reasons, why)
		}
		if n := quotedText(p.name()); !slices.Contains(names[why], n) {
			names[why] = append(names[why], n)
		}
	}
	for _, why := range reasons {
		n := names[why]
		reason := "The reason for each: "
		if len(n) == 1 {
			reason = "The reason: "
		}
		out = append(out, counted.Words(len(n), "picture in the file", "pictures in the file")+" can't be added: "+
			joinAnd(n)+". "+reason+why+ImportListsWhere(len(n), "what to do"))
	}
	return out
}

// ImportListsWhere ends a preview line about n pictures (", the import lists where it is used and <then>."): the
// import lists one only where a dashboard it brings in uses it, and the preview doesn't know the choices yet.
func ImportListsWhere(n int, then string) string {
	if n == 1 {
		return ". If you bring in a dashboard that uses it, the import lists where it is used and " + then + "."
	}
	return ". If you bring in a dashboard that uses one, the import lists where each is used and " + then + "."
}

// ImportRefusedPicture is a picture of the file that an upload's checks refuse (upload_checks.go), for the preview: the
// import leaves it out and lists it, with the upload's reason (phase 3.9 b12q).
type ImportRefusedPicture struct {
	List    string // "icons" or "backgrounds"
	Name    string // its file name (an older file's) or its name in the file (an export of this HOPS)
	Refusal string // why, in the upload's words, as the import's line says it
}

// refusedOf is the pictures of an older file's dry run that an upload's checks refused, each once, icons first.
func refusedOf(pics []ImportFilePicture) []ImportRefusedPicture {
	var out []ImportRefusedPicture
	for _, list := range []string{"icons", "backgrounds"} {
		for _, p := range pics {
			r := ImportRefusedPicture{List: p.list(), Name: p.name(), Refusal: p.Refusal}
			if r.Refusal != "" && r.List == list && !slices.Contains(out, r) {
				out = append(out, r)
			}
		}
	}
	return out
}

// leftOutEntries puts in out the entries of an export of this HOPS that the import leaves out, as its entries checks
// them: a built-in this HOPS doesn't have (BuiltInLacking), and a picture of yours that isn't in the file (Lacking) or
// that an upload's checks refuse (Refused), not one already here (the import uses the one here); icons first, in the
// file's order. A picture that isn't its fingerprint refuses the file as the import refuses it.
func leftOutEntries(ctx context.Context, db *sql.DB, file *Export, out *ImportPreview) error {
	for _, l := range []struct {
		list    pictureList
		entries []ExportEntry
	}{{iconList, file.Icons}, {backgroundList, file.Backgrounds}} {
		for _, e := range l.entries {
			if _, mine := parseYours(e.Ref); !mine {
				if known, err := builtInHere(l.list, e.Ref); err != nil {
					return err
				} else if !known {
					out.BuiltInLacking = append(out.BuiltInLacking, e.nameInFile())
				}
				continue
			}
			b, err := filePictureBytes(file, e)
			if err != nil {
				return err
			}
			var here int
			if err := db.QueryRowContext(ctx, `SELECT count(*) FROM `+l.list.table+` WHERE picture_sha256 = ?`, e.Picture).Scan(&here); err != nil {
				return failure(importFailed, "looking for the same picture in "+l.list.table, err)
			}
			if here > 0 {
				continue
			}
			if b == nil {
				out.Lacking = append(out.Lacking, e.nameInFile())
				continue
			}
			if _, err := asUploaded(l.list.table, e.MediaType, b); err != nil {
				out.Refused = append(out.Refused, ImportRefusedPicture{List: l.list.table, Name: e.Name, Refusal: err.Error()})
			}
		}
	}
	return nil
}

// RefusedPreviewLines are the preview's lines for the pictures an upload's checks refuse (phase 3.9 b12q), as
// TooBigPreviewLines words the too-big ones: one line for each kind and reason, counted, each picture named once, in
// the order first met; the reason in the upload's words, as the import's line says it; none for none.
func RefusedPreviewLines(pics []ImportRefusedPicture) []string {
	var out []string
	for _, k := range []struct{ list, one, many string }{
		{"icons", "icon in the file", "icons in the file"},
		{"backgrounds", "background in the file", "backgrounds in the file"},
	} {
		var reasons []string
		names := map[string][]string{}
		for _, p := range pics {
			if p.List != k.list {
				continue
			}
			why := strings.TrimSuffix(p.Refusal, ".")
			if _, ok := names[why]; !ok {
				reasons = append(reasons, why)
			}
			if n := quotedText(p.Name); !slices.Contains(names[why], n) {
				names[why] = append(names[why], n)
			}
		}
		for _, why := range reasons {
			n := names[why]
			reason := "The reason for each: "
			if len(n) == 1 {
				reason = "The reason: "
			}
			out = append(out, counted.Words(len(n), k.one, k.many)+" can't be added: "+joinAnd(n)+". "+reason+why+
				ImportListsWhere(len(n), "what to do"))
		}
	}
	return out
}
