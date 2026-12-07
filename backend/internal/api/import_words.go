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
// R10-6). "" for none.
func broughtInWords(n int) string {
	if n == 0 {
		return ""
	}
	return "It brought in " + counted.Words(n, "Font Awesome icon (built into HOPS: it shows with no internet)",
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
	// assetsUnreadable: the file's whole list of pictures couldn't be read.
	assetsUnreadable = "The pictures in the file couldn't be read, so none were added."
	// assetsListDamaged: the file's list of the pictures it couldn't include is damaged.
	assetsListDamaged = "The file's list of the pictures it couldn't include is damaged, so HOPS can't say which they " +
		"are. Where they were used, HOPS shows its plain icon, or for a background what's behind it."
)

// assetTooBig: a picture over the size HOPS takes for its kind inside an import.
func assetTooBig(limit int64, kind string) string {
	return fmt.Sprintf("it is bigger than the %s HOPS takes for %s in an import", formatMB(limit), imageKindWord(kind))
}

// assetFailLine is one picture of the file that couldn't be added: named by its file name, why, what shows instead,
// and what to do (review 3.6c list r10, R10-7). urlPath only says which kind it is; it is never shown.
func assetFailLine(urlPath, why string) string {
	name := path.Base(urlPath)
	switch {
	case strings.HasPrefix(urlPath, "/icons/") || strings.HasPrefix(urlPath, "/api/icons/"):
		return fmt.Sprintf("The icon %q couldn't be added: %s. Where it was used, HOPS shows its plain icon. To use it, "+
			"add it with Upload icons on Settings › Icons, then choose it for the tile: open its dashboard, click the "+
			"pencil in the top bar, then the tile's pencil, and click Edit icon.", name, why)
	case strings.HasPrefix(urlPath, "/backgrounds/") || strings.HasPrefix(urlPath, "/presets/"):
		return fmt.Sprintf("The background %q couldn't be added: %s. Where it was used, HOPS shows what's behind it. "+
			"To use it, add it with Upload backgrounds on Settings › Backgrounds, then choose it again where it was "+
			"used: open its dashboard and click the pencil in the top bar.", name, why)
	}
	return fmt.Sprintf("The picture %q couldn't be added: %s. Where it was used, HOPS shows its plain icon, or for a "+
		"background what's behind it. To use it, add it on Settings › Icons or Settings › Backgrounds, then choose it "+
		"again where it was used: open its dashboard and click the pencil in the top bar.", name, why)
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
