package api

import (
	"fmt"
	"path"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The import result's own sentences, from the admin's side (Ruling R29; review 3.6c list r10, R10-1 … R10-7).

// importedAt is what goes in brackets after an added dashboard's name when it isn't at its own address: where it is,
// and why (review 3.6c list r10, R10-1). "" when it is at its own address.
func importedAt(at, own string, page bool) string {
	if at == "" {
		return ""
	}
	if page {
		return " (at " + at + ", because " + own + " is a HOPS page)"
	}
	return " (at " + at + ", because " + own + " is already taken)"
}

// quotedAt is each name in double quotes, followed by its address note (at[i], "" for none).
func quotedAt(names, at []string) []string {
	out := quoted(names)
	for i := range out {
		if i < len(at) {
			out[i] += at[i]
		}
	}
	return out
}

// tileSizesNoted is the import result's count of n tiles whose size HOPS didn't know, now Medium, naming the heading
// each is listed under (review 3.6c list r10, R10-5): the line under it says what to do.
func tileSizesNoted(n int) string {
	return strings.TrimSuffix(tileSizesLead(n), ": ") + "; " + listedBelow(n, groupLookAt)
}

// tileSizeLine is an import's line for one tile whose size HOPS didn't know: the upgrade list's words for the same
// fact (store.ChangeSizeSet; review 3.6c list r10, R10-5), where it is, what changed and how to change it. The old size
// only when it is a word the admin could have seen, never a stored number.
func tileSizeLine(dashboard string, at tilePlace, old any) string {
	c := store.Change{Kind: store.ChangeSizeSet, Field: "size", New: "medium",
		Place: store.Place{Kind: at.kind, Name: at.name, Dashboard: dashboard, Tab: at.tab, Folder: at.folder}}
	if s, ok := old.(string); ok && strings.TrimSpace(s) != "" {
		c.Old = s
	}
	return c.Words() + "."
}

// tilePlace is where a tile is in its dashboard, as the upgrade list names it.
type tilePlace struct{ kind, name, tab, folder string }

// tilePlaces maps each tile id of dash to where it is: its tab and the folder it is directly in.
func tilePlaces(dash configdoc.Obj) map[string]tilePlace {
	out := map[string]tilePlace{}
	configdoc.Walk(configdoc.Obj{"dashboards": []any{dash}}, func(_, tab configdoc.Obj, path []configdoc.Obj, n configdoc.Obj) bool {
		id, _ := n["id"].(string)
		if n["kind"] == "folder" || id == "" {
			return true
		}
		p := tilePlace{kind: configdoc.ItemKindOf(n)}
		p.name, _ = n["name"].(string)
		p.tab, _ = tab["name"].(string)
		if len(path) > 0 {
			p.folder, _ = path[len(path)-1]["name"].(string)
		}
		out[id] = p
		return true
	})
	return out
}

// broughtInWords is the import result's sentence for the Font Awesome icons it brought in (review 3.6c list r10,
// R10-6), with its own subject (r11, R11-8). "" for none.
func broughtInWords(n int) string {
	if n == 0 {
		return ""
	}
	return "The import also brought in " + counted.Words(n, "Font Awesome icon (built into HOPS: it shows with no internet)",
		"Font Awesome icons (built into HOPS: they show with no internet)")
}

// iconTilesWords is the import result's sentence for n tiles that now use one of HOPS's built-in icons (Auto-match
// icons, and pictures at an address that are HOPS's own; review 3.6c list r10, R10-6). "" for none.
func iconTilesWords(n int) string {
	if n == 0 {
		return ""
	}
	return counted.Words(n, "tile now uses one of HOPS's built-in icons", "tiles now use one of HOPS's built-in icons")
}

// Why a picture of the file couldn't be added, in plain words (review 3.6c list r10, R10-7); the raw reason is in the
// log.
const (
	assetDamaged   = "its copy in the file is damaged"
	assetBadName   = "the file names it in a way HOPS can't use"
	assetWrongKind = "it isn't a kind of picture HOPS takes"
	assetNotInFile = "it isn't in the file"
	assetNotSaved  = "HOPS couldn't save it in its data folder"
	// assetsUnreadable: the file's whole list of pictures couldn't be read: what shows, and what to do (review 3.6c
	// list r11, R11-4).
	assetsUnreadable = "The pictures in the file couldn't be read, so none were added. Where the file used them, tiles " +
		"show HOPS's plain icon and backgrounds show what's behind them. To use them, export the dashboards again from " +
		"the HOPS that made the file, and import that file."
	// assetsListDamaged: the file's list of the pictures it couldn't include is damaged (review 3.6c list r11, R11-4).
	assetsListDamaged = "The file's list of the pictures it couldn't include is damaged, so HOPS can't say which they " +
		"are. Where they were used, HOPS shows its plain icon, or for a background what's behind it. To find them, open " +
		"each imported dashboard and look for the plain icon; to use one, add it with Upload icons on Settings › Icons " +
		"or Upload backgrounds on Settings › Backgrounds."
	// assetUsedNowhere ends the line of a picture nothing imported uses (under Nothing to do; review 3.6c list r11,
	// R11-2): a tile left out of the import may have used it, so it says what was imported (r12, R12-2).
	assetUsedNowhere = "Nothing you imported uses it, so nothing you see is missing. Nothing to do."
	// assetShownNowhere ends the line of a picture the imported dashboards hold only where it doesn't show (a tile with
	// No icon, a folder whose icon its closed picture and hidden title don't show, a background set to what's behind;
	// under Nothing to do; review 3.6c list r13, R13-8).
	assetShownNowhere = "Nothing you imported shows it, so nothing you see is missing. Nothing to do."
	// previewAssetsUnreadable, previewListDamaged: the preview's lines, from the file alone, for its pictures as a whole
	// (review 3.6c list r13, R13-1); the import says assetsUnreadable, assetsListDamaged.
	previewAssetsUnreadable = "The pictures in the file can't be read, so the import will add none of them. To bring " +
		"them in, export the dashboards again from the HOPS that made the file, and import that file instead."
	previewListDamaged = "The file's list of the pictures it couldn't include is damaged, so HOPS can't say which are " +
		"missing. The import lists what to do."
)

// noDashboardsRefusal: a file in which HOPS finds no dashboards (none, or not as a list), said one way: HOPS's refusal
// pattern, "Not imported: " what is wrong, then what to do (review 3.6c list r10, R10-8; r11, R11-7; r12, R12-8).
const noDashboardsRefusal = "Not imported: HOPS found no dashboards in this file. Choose a HOPS export, or a Homer, Dashy or Heimdall file, and import that."

// assetTooBig: a picture over the size HOPS takes for its kind inside an import.
func assetTooBig(limit int64, kind string) string {
	return fmt.Sprintf("it is bigger than the %s HOPS takes for %s in an import", formatMB(limit), imageKindWord(kind))
}

// assetFailLine is one picture of the file that couldn't be added: named by its file name, why, then where the imported
// dashboards use it and what each place shows now, in the upgrade list's place words, and the clicks to use it there
// (review 3.6c list r10, R10-7; r11, R11-2). urlPath only says which kind it is; it is never shown. used is false when
// nothing imported shows it: the line then says there is nothing to do, and goes under Nothing to do (r13, R13-8: a
// place that holds it without showing it is left out).
func assetFailLine(urlPath, why string, uses []store.PictureUse) (line string, used bool) {
	const icons, backgrounds = "Upload icons on Settings › Icons", "Upload backgrounds on Settings › Backgrounds"
	name := path.Base(urlPath)
	shown := store.ShownUses(uses)
	var head, upload string
	switch {
	case strings.HasPrefix(urlPath, "/icons/") || strings.HasPrefix(urlPath, "/api/icons/"):
		head, upload = fmt.Sprintf("The icon %q couldn't be added: %s.", name, why), icons
	case strings.HasPrefix(urlPath, "/backgrounds/") || strings.HasPrefix(urlPath, "/presets/"):
		head, upload = fmt.Sprintf("The background %q couldn't be added: %s.", name, why), backgrounds
	default:
		// Its address says no kind: the upload of the kind it was used as, both only when it was used as both (review
		// 3.6c list r12, R12-4).
		head = fmt.Sprintf("The picture %q couldn't be added: %s.", name, why)
		asIcon, asBackground := false, false
		for _, u := range shown {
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
	shows, clicks := store.PictureUsesWords(shown)
	if shows == "" {
		return head + " " + nowhereWords(uses), false
	}
	return head + " " + shows + ". To use the picture, add it with " + upload + ", then " + clicks + ".", true
}

// nowhereWords ends the line of a picture nothing imported shows: nothing uses it, or what holds it doesn't show it.
func nowhereWords(uses []store.PictureUse) string {
	if len(uses) > 0 {
		return assetShownNowhere
	}
	return assetUsedNowhere
}

// builtInMissingLine is a built-in picture (one HOPS ships) the file names that this version of HOPS doesn't include:
// nothing to upload, so the line says where it was used and how to choose another (review 3.6c list r11, R11-1).
func builtInMissingLine(urlPath string, uses []store.PictureUse) (line string, used bool) {
	what := "built-in background"
	if strings.HasPrefix(urlPath, "/api/icons/") {
		what = "built-in icon"
	}
	head := fmt.Sprintf("The %s %q isn't in this version of HOPS, so it couldn't be added.", what, path.Base(urlPath))
	shows, clicks := store.PictureUsesWords(uses)
	if shows == "" {
		return head + " " + nowhereWords(uses), false
	}
	return head + " " + shows + ". To choose another: " + clicks + ".", true
}

// pictureUses is where the imported dashboards use the picture at urlPath, named as stored, in the order they are on
// the dashboards: forEachPictureRef's places that hold it (review 3.6c list r11, R11-2; r12, R12-1).
func pictureUses(dashboards []configdoc.Obj, urlPath string) []store.PictureUse {
	var out []store.PictureUse
	forEachPictureRef(dashboards, func(ref string, use store.PictureUse) {
		if ref == urlPath {
			out = append(out, use)
		}
	})
	return out
}

// picturesUnusedWords is the import result's sentence for n pictures of the file that couldn't be added and that
// nothing imported shows (under Nothing to do; review 3.6c list r11, R11-2; r12, R12-2): "uses" when nothing imported
// holds any of them, "shows" when one is held where it doesn't show (r13, R13-8). "" for none.
func picturesUnusedWords(n int, held bool) string {
	if n == 0 {
		return ""
	}
	verb := "uses"
	if held {
		verb = "shows"
	}
	return counted.Words(n, "picture from the file couldn't be added, but nothing you imported "+verb+" it",
		"pictures from the file couldn't be added, but nothing you imported "+verb+" them") + "; " + listedBelow(n, groupNothingToDo)
}

// pictureLines is what an import says about the pictures of the file it couldn't add, kept apart by what each line is,
// never by its words (review 3.6c list r12, R12-3): the file's pictures couldn't be read at all (unreadable,
// assetsUnreadable), or its list of the pictures it couldn't include is damaged (listDamaged, assetsListDamaged), each
// said by itself; one line for each picture the imported dashboards show (failed, under Check these, counted); and one
// for each nothing imported shows (unused, under Nothing to do, counted; held when one of them is held somewhere that
// doesn't show it, r13, R13-8).
type pictureLines struct {
	unreadable, listDamaged bool
	failed, unused          []string
	held                    bool
}

// asset and builtIn file one picture's line (assetFailLine, builtInMissingLine): under Check these when the imported
// dashboards show it, else under Nothing to do, held when something holds it without showing it (from uses, never the
// line's words).
func (p *pictureLines) asset(urlPath, why string, uses []store.PictureUse) {
	p.file(uses)(assetFailLine(urlPath, why, uses))
}

func (p *pictureLines) builtIn(urlPath string, uses []store.PictureUse) {
	p.file(uses)(builtInMissingLine(urlPath, uses))
}

func (p *pictureLines) file(uses []store.PictureUse) func(line string, used bool) {
	return func(line string, used bool) {
		if used {
			p.failed = append(p.failed, line)
			return
		}
		p.unused = append(p.unused, line)
		p.held = p.held || len(uses) > 0
	}
}

// checkThese is every line the result lists under Check these: the file's pictures as a whole first, then one for each
// picture; never nil.
func (p pictureLines) checkThese() []string {
	out := []string{}
	if p.unreadable {
		out = append(out, assetsUnreadable)
	}
	if p.listDamaged {
		out = append(out, assetsListDamaged)
	}
	return append(out, p.failed...)
}

// leadWords are the result's sentences for the lines under Check these: each line about the file's pictures as a whole
// by itself, then the pictures counted, only the lines that each name one (review 3.6c list r12, R12-3; r13, R13-3).
func (p pictureLines) leadWords() []string {
	var out []string
	if p.unreadable {
		out = append(out, "HOPS couldn't read the file's pictures, so none were added; what to do is listed below, under "+groupCheckThese)
	}
	if p.listDamaged {
		out = append(out, "The file's list of the pictures it couldn't include is damaged, so HOPS can't say which are missing; "+
			"what to do is listed below, under "+groupCheckThese)
	}
	if n := len(p.failed); n > 0 {
		out = append(out, counted.Words(n, "picture from the file couldn't be added", "pictures from the file couldn't be added")+
			"; "+listedBelow(n, groupCheckThese))
	}
	return out
}

// lines are the preview's lines for the file's pictures (review 3.6c list r12, R12-9; r13, R13-1, R13-7): the file's
// pictures as a whole first, each by itself; then those not in the file and the built-in ones this version of HOPS
// doesn't include, each kind counted on one line, named by file name. None for none.
func (p previewPictures) lines() []string {
	var out []string
	if p.unreadable {
		out = append(out, previewAssetsUnreadable)
	}
	if p.listDamaged {
		out = append(out, previewListDamaged)
	}
	itEach := func(n int) string {
		if n == 1 {
			return "it"
		}
		return "each"
	}
	if n := len(p.notInFile); n > 0 {
		out = append(out, counted.Words(n, "picture the dashboards use isn't in the file", "pictures the dashboards use aren't in the file")+
			": "+joinNames(quoted(p.notInFile))+". The import lists where "+itEach(n)+" is used and what to do.")
	}
	if n := len(p.builtIn); n > 0 {
		out = append(out, counted.Words(n, "built-in picture the dashboards use isn't in this version of HOPS",
			"built-in pictures the dashboards use aren't in this version of HOPS")+": "+joinNames(quoted(p.builtIn))+
			". The import lists where "+itEach(n)+" is used and how to choose another.")
	}
	return out
}

// pictureCheckWords is why a picture failed the upload checks of its kind, in their own plain words ("its size … is
// too large", "it is really a GIF picture, not what its name (.png) says"); the one that speaks of "the file" says
// "it" instead, since the file here is the one being imported.
func pictureCheckWords(err error) string {
	if err.Error() == unreadablePicture {
		return "it is damaged or isn't a picture HOPS can read (PNG, JPEG, GIF, WebP, SVG or ICO)"
	}
	return err.Error()
}
