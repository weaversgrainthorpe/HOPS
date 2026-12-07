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
	// assetUsedNowhere ends the line of a picture nothing in the file used (under Nothing to do; review 3.6c list r11,
	// R11-2).
	assetUsedNowhere = "Nothing in the file used it, so nothing you see is missing. Nothing to do."
)

// assetTooBig: a picture over the size HOPS takes for its kind inside an import.
func assetTooBig(limit int64, kind string) string {
	return fmt.Sprintf("it is bigger than the %s HOPS takes for %s in an import", formatMB(limit), imageKindWord(kind))
}

// assetFailLine is one picture of the file that couldn't be added: named by its file name, why, then where the file
// used it and what each place shows now, in the upgrade list's place words, and the clicks to use it there (review 3.6c
// list r10, R10-7; r11, R11-2). urlPath only says which kind it is; it is never shown. used is false when nothing in
// the file used it: the line then says there is nothing to do, and goes under Nothing to do.
func assetFailLine(urlPath, why string, uses []store.PictureUse) (line string, used bool) {
	name := path.Base(urlPath)
	head, upload := fmt.Sprintf("The picture %q couldn't be added: %s.", name, why),
		"Upload icons on Settings › Icons (or, for a background, Upload backgrounds on Settings › Backgrounds)"
	switch {
	case strings.HasPrefix(urlPath, "/icons/") || strings.HasPrefix(urlPath, "/api/icons/"):
		head, upload = fmt.Sprintf("The icon %q couldn't be added: %s.", name, why), "Upload icons on Settings › Icons"
	case strings.HasPrefix(urlPath, "/backgrounds/") || strings.HasPrefix(urlPath, "/presets/"):
		head, upload = fmt.Sprintf("The background %q couldn't be added: %s.", name, why),
			"Upload backgrounds on Settings › Backgrounds"
	}
	shows, clicks := store.PictureUsesWords(uses)
	if shows == "" {
		return head + " " + assetUsedNowhere, false
	}
	return head + " " + shows + ". To use the picture, add it with " + upload + ", then " + clicks + ".", true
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
		return head + " " + assetUsedNowhere, false
	}
	return head + " " + shows + ". To choose another: " + clicks + ".", true
}

// pictureUses is where the imported dashboards use the picture at urlPath, named as stored: each tab's, folder's and
// tile's icon, and each dashboard's, tab's and folder's background (or one picture of its slideshow), in the order
// they are on the dashboards (review 3.6c list r11, R11-2).
func pictureUses(dashboards []configdoc.Obj, urlPath string) []store.PictureUse {
	var out []store.PictureUse
	bg := func(v any, p store.Place) {
		b, _ := v.(configdoc.Obj)
		switch b["type"] {
		case "image":
			if b["value"] == urlPath {
				out = append(out, store.PictureUse{Place: p, Background: true})
			}
		case "slideshow":
			images, _ := b["images"].([]any)
			for _, img := range images {
				if img == urlPath {
					out = append(out, store.PictureUse{Place: p, Background: true, Slideshow: len(images) > 1})
					break
				}
			}
		}
	}
	for _, d := range dashboards {
		dash := dashboardLabel(d)
		bg(d["background"], store.Place{Kind: store.PlaceDashboard, Dashboard: dash})
		tabs, _ := d["tabs"].([]any)
		for _, t := range tabs {
			tab, _ := t.(configdoc.Obj)
			if tab == nil {
				continue
			}
			tabName, _ := tab["name"].(string)
			at := store.Place{Kind: store.PlaceTab, Dashboard: dash, Tab: tabName}
			if tab["iconUrl"] == urlPath {
				out = append(out, store.PictureUse{Place: at})
			}
			bg(tab["background"], at)
		}
		configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, tab configdoc.Obj, path []configdoc.Obj, n configdoc.Obj) bool {
			p := store.Place{Kind: configdoc.ItemKindOf(n), Dashboard: dash}
			p.Name, _ = n["name"].(string)
			p.Tab, _ = tab["name"].(string)
			if len(path) > 0 {
				p.Folder, _ = path[len(path)-1]["name"].(string)
			}
			if n["iconUrl"] == urlPath {
				out = append(out, store.PictureUse{Place: p})
			}
			bg(n["background"], p)
			return true
		})
	}
	return out
}

// picturesUnusedWords is the import result's sentence for n pictures of the file that couldn't be added and that
// nothing used (under Nothing to do; review 3.6c list r11, R11-2). "" for none.
func picturesUnusedWords(n int) string {
	if n == 0 {
		return ""
	}
	return counted.Words(n, "picture from the file couldn't be added, but nothing used it",
		"pictures from the file couldn't be added, but nothing used them") + "; " + listedBelow(n, groupNothingToDo)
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
