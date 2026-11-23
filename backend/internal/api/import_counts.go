package api

import (
	"fmt"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/converters"
)

// importCounts is what an import brings in, counted from the dashboards it would add (THE one count:
// the Import dialog's preview and the import's result both use it, so they can never disagree).
type importCounts struct {
	Dashboards int `json:"dashboards"`
	Tabs       int `json:"tabs"`
	Folders    int `json:"folders"`
	Tiles      int `json:"tiles"` // every tile, notes included
	Notes      int `json:"notes"` // note tiles
	// The tiles' icons (notes have none): Font Awesome (built in), any other icon or picture, and
	// the generic icon, where the file's icon couldn't be brought in or it had none.
	FontAwesome int `json:"fontAwesome"`
	OtherIcons  int `json:"otherIcons"`
	Generic     int `json:"generic"`
	// Links: tiles in the Links folder an import makes from another dashboard's header links.
	Links int `json:"links"`
}

// importLinksFolderID is the Links folder's id as the converters make it (converters.linksFolder).
const importLinksFolderID = "group-links"

// importKinds names each format for the Import dialog's preview: what kind of file it is.
var importKinds = map[string]string{
	"hops-v3": "A HOPS export", "hops": "A HOPS export", "homer": "A Homer file", "dashy": "A Dashy file",
	"heimdall": "A Heimdall export", "heimdall-sqlite": "A Heimdall database (app.sqlite)",
}

func countImport(dashboards []configdoc.Obj) importCounts {
	var c importCounts
	list := make([]any, len(dashboards))
	for i, d := range dashboards {
		list[i] = d
		tabs, _ := d["tabs"].([]any)
		c.Tabs += len(tabs)
	}
	c.Dashboards = len(dashboards)
	configdoc.Walk(configdoc.Obj{"dashboards": list}, func(_, _ configdoc.Obj, path []configdoc.Obj, n configdoc.Obj) bool {
		kind, _ := n["kind"].(string)
		if kind == "folder" {
			c.Folders++
			return true
		}
		if kind != "tile" {
			return true
		}
		c.Tiles++
		if len(path) == 1 && path[0]["id"] == importLinksFolderID {
			c.Links++
		}
		if t, _ := n["type"].(string); t == "note" {
			c.Notes++
			return true // a note shows no icon
		}
		icon, _ := n["icon"].(string)
		iconURL, _ := n["iconUrl"].(string)
		switch {
		case iconURL != "":
			c.OtherIcons++
		case strings.HasPrefix(icon, "fa6-"):
			c.FontAwesome++
		case icon == "" || icon == converters.GenericIcon:
			c.Generic++
		default:
			c.OtherIcons++
		}
		return true
	})
	return c
}

// importPath is where an added dashboard goes (importPathFor).
type importPath struct {
	path       string // its address
	page       string // the HOPS page its own address is ("/settings"), or ""
	freeOfPage string // the address it gets instead of that page's, or ""
}

// importPathFor is THE address an added (or kept-both) dashboard gets, given the addresses already
// taken (normalised, as the import keeps them): its own; the next free one when its own is a HOPS
// page (/settings -> /settings-2); then "-1", "-2", ... while that is taken. The import and its
// preview both use it, so the preview's "will be at" is what the import does.
func importPathFor(taken map[string]bool, path string) importPath {
	out := importPath{path: path}
	if reservedPath(path) {
		list := make([]any, 0, len(taken))
		for ep := range taken {
			list = append(list, map[string]interface{}{"path": ep})
		}
		out.freeOfPage = ensureUniqueDashboardPath(list, path)
		out.page = "/" + strings.ToLower(strings.SplitN(strings.TrimLeft(path, "/"), "/", 2)[0])
		out.path = out.freeOfPage
	}
	base := out.path
	for suffix := 1; taken[normPath(out.path)]; suffix++ {
		out.path = fmt.Sprintf("%s-%d", base, suffix)
	}
	return out
}
