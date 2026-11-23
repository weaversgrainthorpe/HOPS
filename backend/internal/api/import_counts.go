package api

import (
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
	configdoc.Walk(configdoc.Obj{"dashboards": list}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		kind, _ := n["kind"].(string)
		if kind == "folder" {
			c.Folders++
			return true
		}
		if kind != "tile" {
			return true
		}
		c.Tiles++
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
