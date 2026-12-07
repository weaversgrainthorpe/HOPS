package api

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
)

// Task 166: ONE shared step every import goes through (Homer, Dashy, Heimdall and HOPS files alike:
// each is a HOPS dashboard by now), after the checks that may leave a tile out and before any picture
// is copied in, so a key never reaches a fetch, the database, a backup or a viewer:
//   - every address loses a password or key (configdoc.StripURLSecrets): a tile's address and away
//     address, and an icon's or background's picture address;
//   - an icon name from an icon set HOPS doesn't include is left out (it would be fetched from the
//     Iconify service): a tile then shows HOPS's plain icon, a folder or tab none.
// The result lists each place this happened to, by name only (never the key), so the person can put
// it back by hand where an app needs it.

// cleanedPlace is one tile, folder, tab or dashboard an import changed.
type cleanedPlace struct {
	dashboard, kind, name, detail string
}

// importCleanup is what cleanImported did.
type importCleanup struct {
	addresses []cleanedPlace // a tile's address or away address lost a password or key
	pictures  []cleanedPlace // an icon's or background's address lost a password or key
	iconSets  []cleanedPlace // an icon name from a set HOPS doesn't include, left out
}

// stripStringField strips the secrets from o[key] when it is a string; it returns what was removed,
// named (configdoc.StripURLSecretsNamed: the login part, parameter names; never a value).
func stripStringField(o configdoc.Obj, key string) []string {
	s, ok := o[key].(string)
	if !ok {
		return nil
	}
	clean, removed := configdoc.StripURLSecretsNamed(s)
	if len(removed) > 0 {
		o[key] = clean
	}
	return removed
}

// stripBackground strips the secrets from a background's picture and slideshow pictures, naming them.
func stripBackground(raw any) []string {
	bg, ok := raw.(configdoc.Obj)
	if !ok {
		return nil
	}
	var removed []string
	if bg["type"] == "image" {
		removed = addNames(removed, stripStringField(bg, "value"))
	}
	if imgs, ok := bg["images"].([]any); ok {
		for i, im := range imgs {
			if s, ok := im.(string); ok {
				if clean, r := configdoc.StripURLSecretsNamed(s); len(r) > 0 {
					imgs[i] = clean
					removed = addNames(removed, r)
				}
			}
		}
	}
	return removed
}

// addNames adds each of more not yet in names.
func addNames(names, more []string) []string {
	for _, n := range more {
		if !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	return names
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
	var c importCleanup
	for _, d := range imported {
		dash := dashboardLabel(d)
		place := func(kind string, o configdoc.Obj, detail string) cleanedPlace {
			name, _ := o["name"].(string)
			return cleanedPlace{dashboard: dash, kind: kind, name: name, detail: detail}
		}
		pictures := func(kind string, o configdoc.Obj) {
			if r := stripStringField(o, "iconUrl"); len(r) > 0 {
				c.pictures = append(c.pictures, place(kind, o, "icon: "+removedWords(r)))
			}
			if r := stripBackground(o["background"]); len(r) > 0 {
				c.pictures = append(c.pictures, place(kind, o, "background: "+removedWords(r)))
			}
			if n := dropIconOutsideSets(o); n != "" {
				c.iconSets = append(c.iconSets, place(kind, o, n))
			}
		}
		pictures("dashboard", d)
		tabs, _ := d["tabs"].([]any)
		for _, t := range tabs {
			if tab, ok := t.(configdoc.Obj); ok {
				pictures("tab", tab)
			}
		}
		configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
			kind := "tile"
			if n["kind"] == "folder" {
				kind = "folder"
			} else {
				var parts []string
				if r := stripStringField(n, "url"); len(r) > 0 {
					parts = append(parts, "its address: "+removedWords(r))
				}
				if r := stripStringField(n, configdoc.AwayURLKey); len(r) > 0 {
					parts = append(parts, "its away address: "+removedWords(r))
				}
				if len(parts) > 0 {
					c.addresses = append(c.addresses, place(kind, n, strings.Join(parts, "; ")))
				}
			}
			pictures(kind, n)
			return true
		})
	}
	return c
}

// lines are the import result's lines for what cleanImported did (none when it did nothing). The
// dashboard is named only when the file has more than one.
func (c importCleanup) lines(dashboards int) []string {
	label := func(p cleanedPlace) string {
		s := fmt.Sprintf("%s %q", p.kind, trunc(untitled(p.name), 80))
		if dashboards > 1 && p.kind != "dashboard" {
			s += fmt.Sprintf(" (on %q)", trunc(p.dashboard, 80))
		}
		return s
	}
	list := func(ps []cleanedPlace, part func(cleanedPlace) string) string {
		const max = 8
		var parts []string
		for _, p := range ps[:min(len(ps), max)] {
			parts = append(parts, part(p))
		}
		s := strings.Join(parts, "; ")
		if len(ps) > max {
			s += "; and " + counted.Text(len(ps)-max) + " more"
		}
		return s
	}
	var out []string
	if n := len(c.addresses); n > 0 {
		out = append(out, fmt.Sprintf("Not brought in: a password or key in the address of %s (each named by what was taken out, never its value): %s. HOPS never keeps one from an import. "+
			"If an app needs one back, add it by hand: %s, put it back in Address or Away address, and click Save.",
			countTiles(n), list(c.addresses, func(p cleanedPlace) string { return label(p) + " (" + p.detail + ")" }), tileDialogHow))
	}
	if n := len(c.pictures); n > 0 {
		out = append(out, fmt.Sprintf("Not brought in: a password or key in the address of %s: %s. HOPS copies each picture without it, and never keeps one from an import.",
			counted.Words(n, "picture", "pictures"), list(c.pictures, func(p cleanedPlace) string {
				kind, what, _ := strings.Cut(p.detail, ": ")
				return "the " + kind + " of " + label(p) + " (" + what + ")"
			})))
	}
	if n := len(c.iconSets); n > 0 {
		each := "each is"
		if n == 1 {
			each = "it is"
		}
		out = append(out, fmt.Sprintf("Not brought in: %s, because %s from an icon set HOPS doesn't include (only Material Design Icons, Simple Icons and Font Awesome can be used): %s. %s",
			counted.Words(n, "icon", "icons"), each, list(c.iconSets, func(p cleanedPlace) string { return label(p) + " (" + trunc(p.detail, 60) + ")" }), iconSetsNow(c.iconSets)))
	}
	return out
}

// iconSetsNow is what each place that lost an icon from a set HOPS doesn't include now shows, and the clicks to choose
// another, naming only the kinds there are (review 3.6c list r14, R14-3; the converters' iconAdvice and
// folderIconAdvice): a tile shows HOPS's plain icon (its pencil, Edit icon), a folder or a tab no icon (its pencil, or
// the pencil next to the tab's name, Choose an icon). "The" for one of a kind, "each" for several.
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
	const top = "open the dashboard, click the pencil in the top bar, then "
	// The folders' and tabs' part: who has no icon, and the pencil to click.
	var none, pencil string
	switch {
	case folders > 0 && tabs > 0:
		none, pencil = "each folder or tab", "the folder's pencil or the pencil next to the tab's name"
	case folders == 1:
		none, pencil = "the folder", "the folder's pencil"
	case folders > 1:
		none, pencil = "each folder", "the folder's pencil"
	case tabs == 1:
		none, pencil = "the tab", "the pencil next to the tab's name"
	case tabs > 1:
		none, pencil = "each tab", "the pencil next to the tab's name"
	}
	tile := "each tile"
	if tiles == 1 {
		tile = "the tile"
	}
	switch {
	case tiles > 0 && none == "":
		return capitalize(tile) + " now shows HOPS's plain icon. To choose another: " + top + "the tile's pencil, and click Edit icon."
	case tiles == 0:
		return capitalize(none) + " now has no icon. To choose one: " + top + pencil + ", and click Choose an icon."
	}
	return capitalize(tile) + " now shows HOPS's plain icon, and " + none + " has no icon. To choose one: " + top +
		"the tile's pencil and click Edit icon, or " + pencil + " and click Choose an icon."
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
