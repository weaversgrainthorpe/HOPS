package api

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Task 166: ONE shared step every import goes through (Homer, Dashy, Heimdall and HOPS files alike):
//   - every address loses a password or key: store.StripDocSecrets on the old copy, and the store's import on the
//     tables as it reads the file (store/import_secrets.go, THE rule: configdoc.StripURLSecretsNamed), before any
//     picture is copied in, so a key never reaches a fetch, the database, a backup or a viewer;
//   - an icon name from an icon set HOPS doesn't include is left out (it would be fetched from the
//     Iconify service): a tile then shows HOPS's plain icon, a folder or tab none.
// The result lists each place this happened to, by name only (never the key), so the person can put
// it back by hand where an app needs it (secretLines, the one wording for both).

// cleanedPlace is one tile, folder, tab or dashboard an import changed.
type cleanedPlace struct {
	dashboard, kind, name, detail string
}

// importCleanup is what cleanImported did.
type importCleanup struct {
	secrets  store.ImportSecrets // the addresses and picture addresses that lost a password or key
	iconSets []cleanedPlace      // an icon name from a set HOPS doesn't include, left out
}

// removedWords is what was removed, for the result: "X-Plex-Token", "the login part and apikey".
func removedWords(names []string) string {
	shown := make([]string, len(names))
	for i, n := range names {
		shown[i] = trunc(n, 40)
	}
	return joinNames(shown)
}

// dropIconOutsideSets leaves out o's icon name when it is from a set HOPS doesn't include; it returns
// the name left out, or "".
func dropIconOutsideSets(o configdoc.Obj) string {
	name, ok := o["icon"].(string)
	if !ok || iconNameProblem(name) == "" {
		return ""
	}
	delete(o, "icon")
	return name
}

// cleanImported runs the step over the dashboards being imported (changed in place).
func cleanImported(imported []configdoc.Obj) importCleanup {
	list := make([]any, len(imported))
	for i, d := range imported {
		list[i] = d
	}
	c := importCleanup{secrets: store.StripDocSecrets(configdoc.Obj{"dashboards": list})}
	for _, d := range imported {
		dash := dashboardLabel(d)
		icons := func(kind string, o configdoc.Obj) {
			if n := dropIconOutsideSets(o); n != "" {
				name, _ := o["name"].(string)
				c.iconSets = append(c.iconSets, cleanedPlace{dashboard: dash, kind: kind, name: name, detail: n})
			}
		}
		icons("dashboard", d)
		tabs, _ := d["tabs"].([]any)
		for _, t := range tabs {
			if tab, ok := t.(configdoc.Obj); ok {
				icons("tab", tab)
			}
		}
		configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
			kind := "tile"
			if n["kind"] == "folder" {
				kind = "folder"
			}
			icons(kind, n)
			return true
		})
	}
	return c
}

// placeLabel is how a line names a place: `tile "Name"`, with its dashboard when the file has more than one.
func placeLabel(kind, name, dashboard string, dashboards int) string {
	s := fmt.Sprintf("%s %q", kind, trunc(untitled(name), 80))
	if dashboards > 1 && kind != "dashboard" {
		s += fmt.Sprintf(" (on %q)", trunc(dashboard, 80))
	}
	return s
}

// listPlaces is up to 8 parts, then how many more.
func listPlaces(parts []string) string {
	const max = 8
	s := strings.Join(parts[:min(len(parts), max)], "; ")
	if len(parts) > max {
		s += "; and " + counted.Text(len(parts)-max) + " more"
	}
	return s
}

// secretLines are the import's lines (the preview's and the result's) for the places whose addresses lost a password
// or key (none when there were none).
func secretLines(s store.ImportSecrets) []string {
	var addresses, pictures []string
	for _, p := range s.Places {
		label := placeLabel(p.Kind, p.Name, p.Dashboard, s.Dashboards)
		var parts []string
		if len(p.Address) > 0 {
			parts = append(parts, "its address: "+removedWords(p.Address))
		}
		if len(p.Away) > 0 {
			parts = append(parts, "its away address: "+removedWords(p.Away))
		}
		if len(parts) > 0 {
			addresses = append(addresses, label+" ("+strings.Join(parts, "; ")+")")
		}
		if len(p.Icon) > 0 {
			pictures = append(pictures, "the icon of "+label+" ("+removedWords(p.Icon)+")")
		}
		if len(p.Background) > 0 {
			pictures = append(pictures, "the background of "+label+" ("+removedWords(p.Background)+")")
		}
	}
	var out []string
	if n := len(addresses); n > 0 {
		out = append(out, fmt.Sprintf("Not brought in: a password or key in the address of %s (each named by what was taken out, never its value): %s. HOPS never keeps one from an import. "+
			"If an app needs one back, add it by hand: %s, put it back in Address or Away address, and click Save.",
			countTiles(n), listPlaces(addresses), tileDialogHow))
	}
	if n := len(pictures); n > 0 {
		out = append(out, fmt.Sprintf("Not brought in: a password or key in the address of %s: %s. HOPS copies each picture without it, and never keeps one from an import.",
			counted.Words(n, "picture", "pictures"), listPlaces(pictures)))
	}
	return out
}

// lines are the import result's lines for what cleanImported did (none when it did nothing). The
// dashboard is named only when the file has more than one.
func (c importCleanup) lines(dashboards int) []string {
	out := secretLines(store.ImportSecrets{Places: c.secrets.Places, Dashboards: dashboards})
	if n := len(c.iconSets); n > 0 {
		each := "each is"
		if n == 1 {
			each = "it is"
		}
		var parts []string
		for _, p := range c.iconSets {
			parts = append(parts, placeLabel(p.kind, p.name, p.dashboard, dashboards)+" ("+trunc(p.detail, 60)+")")
		}
		out = append(out, fmt.Sprintf("Not brought in: %s, because %s from an icon set HOPS doesn't include (only Material Design Icons, Simple Icons, Font Awesome and Iconoir can be used): %s. %s",
			counted.Words(n, "icon", "icons"), each, listPlaces(parts), iconSetsNow(c.iconSets)))
	}
	return out
}

// iconSetsNow is what each place that lost an icon from a set HOPS doesn't include now shows, and the clicks to choose
// another, naming only the kinds there are: the one sentence the converters' icon lines end with too (store.IconsNow;
// review 3.6c list r14, R14-3; r15, R15-2).
func iconSetsNow(places []cleanedPlace) string {
	var tiles, folders, tabs int
	for _, p := range places {
		switch p.kind {
		case "folder":
			folders++
		case "tab":
			tabs++
		default:
			tiles++
		}
	}
	return store.IconsNow(tiles, folders, tabs, false)
}

// forEachIconName calls fn with each dashboard's, tab's, folder's and tile's icon name in doc.
func forEachIconName(doc configdoc.Obj, fn func(kind, name, icon string) bool) {
	dashes, _ := doc["dashboards"].([]any)
	for _, d := range dashes {
		dm, _ := d.(configdoc.Obj)
		tabs, _ := dm["tabs"].([]any)
		for _, t := range tabs {
			tm, _ := t.(configdoc.Obj)
			if s, ok := tm["icon"].(string); ok {
				name, _ := tm["name"].(string)
				if !fn("tab", name, s) {
					return
				}
			}
		}
	}
	configdoc.Walk(doc, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		s, ok := n["icon"].(string)
		if !ok {
			return true
		}
		kind := "tile"
		if n["kind"] == "folder" {
			kind = "folder"
		}
		name, _ := n["name"].(string)
		return fn(kind, name, s)
	})
}

// storedIconNames is every icon name stored in doc: one from another set, stored before Task 166, is
// kept while unchanged (it shows HOPS's plain icon).
func storedIconNames(doc configdoc.Obj) map[string]bool {
	kept := map[string]bool{}
	forEachIconName(doc, func(_, _, icon string) bool {
		kept[icon] = true
		return true
	})
	return kept
}

// iconNameBoundsError refuses a save that sets an icon name from a set HOPS doesn't include, naming
// the place and the sets that can be used; one of kept is allowed. A visible 400, nothing stored.
func iconNameBoundsError(d configdoc.Obj, kept map[string]bool) *apiError {
	var ae *apiError
	forEachIconName(configdoc.Obj{"dashboards": []any{d}}, func(kind, name, icon string) bool {
		if kept[icon] {
			return true
		}
		if why := iconNameProblem(icon); why != "" {
			ae = newAPIError(http.StatusBadRequest, fmt.Sprintf("The icon %q of %s %q can't be used: %s. Click Edit icon, then Browse, to pick one. Nothing was saved.", trunc(icon, 80), kind, name, why))
			return false
		}
		return true
	})
	return ae
}
