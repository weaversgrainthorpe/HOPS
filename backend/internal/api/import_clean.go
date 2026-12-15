package api

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Task 166: every import (Homer, Dashy, Heimdall and HOPS files alike) takes every password and key out of the
// file's addresses as the store reads it (store/import_secrets.go, THE rule: configdoc.StripURLSecretsNamed), before
// any picture is copied in, so a key never reaches a fetch, the database, a backup or a viewer. The preview and the
// result list each place this happened to, by name only (never the key), so the person can put it back by hand where
// an app needs it (secretLines, the one wording for both). An icon name from a set HOPS doesn't include gets the
// upgrade's line (store; TestImportTablesIconNameFromAnotherSet). The save's own icon-name check is below.

// removedWords is what was removed, for the result: "X-Plex-Token", "the login part and apikey".
// tileDialogHow is THE words for opening a tile's dialog (tenet 12).
const tileDialogHow = "open the dashboard, click the pencil in the top bar, then the tile's own pencil to open its dialog"

func removedWords(names []string) string {
	shown := make([]string, len(names))
	for i, n := range names {
		shown[i] = trunc(n, 40)
	}
	return joinNames(shown)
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
