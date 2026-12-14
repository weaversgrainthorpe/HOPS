package store

import (
	"sort"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// iconNamesOf is, for each icon picture address the document's tiles, folders and tabs use (trimmed), the name an
// icon brought in from it gets when the old data gave it no name of its own (phase 3.9 b12x, controller
// 2026-12-14): the first tile or folder that uses it in reading order (dashboards and tabs in the document's order,
// a tab's or folder's items by row then column, a folder's items where the folder is), else the first tab that
// uses it. One rule for the upgrade and an import (tenet 12), as the old import and start-up adoption named them.
// An address nothing with a name uses is not in the map: the icon gets its file's name.
func iconNamesOf(doc configdoc.Obj) map[string]string {
	items, tabs := map[string]string{}, map[string]string{}
	use := func(into map[string]string, o configdoc.Obj) {
		u, _ := o["iconUrl"].(string)
		name, _ := o["name"].(string)
		u, name = strings.TrimSpace(u), strings.TrimSpace(name)
		if u == "" || name == "" || o["noIcon"] == true {
			return
		}
		if _, ok := into[u]; !ok {
			into[u] = name
		}
	}
	var walk func(children []any)
	walk = func(children []any) {
		kids := make([]configdoc.Obj, 0, len(children))
		for _, k := range children {
			if o, ok := k.(configdoc.Obj); ok {
				kids = append(kids, o)
			}
		}
		at := func(o configdoc.Obj, k string) float64 {
			p, _ := o["placement"].(configdoc.Obj)
			v, _ := p[k].(float64)
			return v
		}
		sort.SliceStable(kids, func(a, b int) bool {
			if ya, yb := at(kids[a], "y"), at(kids[b], "y"); ya != yb {
				return ya < yb
			}
			return at(kids[a], "x") < at(kids[b], "x")
		})
		for _, o := range kids {
			use(items, o)
			if content, ok := o["content"].(configdoc.Obj); ok {
				sub, _ := content["children"].([]any)
				walk(sub)
			}
		}
	}
	list, _ := doc["dashboards"].([]any)
	for _, x := range list {
		d, _ := x.(configdoc.Obj)
		ts, _ := d["tabs"].([]any)
		for _, y := range ts {
			tab, ok := y.(configdoc.Obj)
			if !ok {
				continue
			}
			use(tabs, tab)
			if root, ok := tab["root"].(configdoc.Obj); ok {
				kids, _ := root["children"].([]any)
				walk(kids)
			}
		}
	}
	for u, name := range tabs {
		if _, ok := items[u]; !ok {
			items[u] = name
		}
	}
	return items
}
