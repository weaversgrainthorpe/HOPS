package api

import (
	"io/fs"
	"sort"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// The Dashboard Icons that ship with HOPS (the embedded files), and "where used" for packaged icons. Kept apart
// from the upload and delete code in icons_manage.go. What ships is counted by the one list's Source counts
// (GET /api/icons); the old counts route, /api/icons/packaged, is gone (R3.4 review N1).

const dashboardIconURLPrefix = "/api/icons/dashboard/"

// shippedDashboardIcons lists the embedded Dashboard Icons SVGs by bare name
// (no ".svg"), sorted. An unreadable embed is an error, never an empty list.
func shippedDashboardIcons() ([]string, error) {
	entries, err := fs.ReadDir(assets.DashboardIcons, "dashboard-icons")
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".svg") {
			continue
		}
		names = append(names, strings.TrimSuffix(e.Name(), ".svg"))
	}
	sort.Strings(names)
	return names, nil
}

// packagedIconUsage is "where used" for packaged icons, from the same walk of
// the stored layout as the uploads' usage: images under /api/icons/dashboard/
// (by URL) and Iconify names (by name). A place with an image shows the image,
// so its Iconify name is not counted. Only used icons are keys; the whole
// layout is walked, so an absent key means "not used".
func packagedIconUsage(doc configdoc.Obj, byURL map[string][]iconUse) map[string]any {
	images := map[string][]iconUse{}
	for u, uses := range byURL {
		if strings.HasPrefix(u, dashboardIconURLPrefix) {
			images[u] = uses
		}
	}
	names := map[string][]iconUse{}
	// shown: the Iconify name a node displays, or "" when it has an image (or none).
	shown := func(o configdoc.Obj) string {
		if useStr(o, "iconUrl") != "" {
			return ""
		}
		return useStr(o, "icon")
	}
	dashes, _ := doc["dashboards"].([]any)
	for _, d := range dashes {
		dash, _ := d.(configdoc.Obj)
		if dash == nil {
			continue
		}
		if n := shown(dash); n != "" {
			names[n] = append(names[n], dashboardIconUse(dash))
		}
		tabs, _ := dash["tabs"].([]any)
		for _, t := range tabs {
			tab, _ := t.(configdoc.Obj)
			if tab == nil {
				continue
			}
			if n := shown(tab); n != "" {
				names[n] = append(names[n], tabIconUse(dash, tab))
			}
		}
	}
	configdoc.Walk(doc, func(dash, tab configdoc.Obj, path []configdoc.Obj, node configdoc.Obj) bool {
		if n := shown(node); n != "" {
			names[n] = append(names[n], nodeIconUse(dash, tab, path, node))
		}
		return true
	})
	return map[string]any{"images": images, "names": names}
}
