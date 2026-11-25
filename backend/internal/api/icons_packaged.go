package api

import (
	"io/fs"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/iconsets"
)

// Settings › Icons › Packaged icons: what ships with HOPS, counted from the
// real sources (the embedded Dashboard Icons files and the database's preset
// rows), and "where used" for packaged icons. Kept apart from the upload and
// delete code in icons_manage.go.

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

// handlePackagedIcons: GET /api/icons/packaged (admin). The Dashboard Icons
// shipped (every embedded SVG, light/dark variants included), how many of them
// are icon-library rows, and how many preset library (Iconify) rows there are.
func (r *Router) handlePackagedIcons(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	names, err := shippedDashboardIcons()
	if err != nil {
		slog.Error("packaged icons: could not read the embedded Dashboard Icons", "component", "icons", "error", err)
		writeJSONError(w, plainFailure("Couldn't read the Dashboard Icons that come with HOPS", err), http.StatusInternalServerError)
		return
	}
	var presetRows, dashboardRows int
	if err := r.db.QueryRow(`SELECT COUNT(*) FROM icons WHERE is_preset = 1 AND (image_url IS NULL OR image_url = '')`).Scan(&presetRows); err != nil {
		writePlainError(w, http.StatusInternalServerError, "Couldn't count the built-in icons in the library", err)
		return
	}
	if err := r.db.QueryRow(`SELECT COUNT(*) FROM icons WHERE is_preset = 1 AND image_url LIKE '/api/icons/dashboard/%'`).Scan(&dashboardRows); err != nil {
		writePlainError(w, http.StatusInternalServerError, "Couldn't count the Dashboard Icons in the library", err)
		return
	}
	// Font Awesome Free, per set (fa6-solid, fa6-regular, fa6-brands), counted from the sets served.
	fa := map[string]int{}
	for _, p := range iconsets.Prefixes {
		if !strings.HasPrefix(p, "fa6-") {
			continue // Material Design and Simple Icons are counted by the page, from its name lists
		}
		n, err := iconsets.Count(p)
		if err != nil {
			slog.Error("packaged icons: could not read the embedded Font Awesome icons", "component", "icons", "set", p, "error", err)
			writeJSONError(w, plainFailure("Couldn't read the Font Awesome icons that come with HOPS", err), http.StatusInternalServerError)
			return
		}
		fa[p] = n
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{
		"fetchedAt":      hopstime.Stamp(time.Now()),
		"dashboardIcons": map[string]any{"count": len(names), "names": names},
		"dashboardRows":  dashboardRows,
		"presetRows":     presetRows,
		"fontAwesome":    fa,
	})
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
