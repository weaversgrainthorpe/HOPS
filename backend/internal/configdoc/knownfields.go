package configdoc

import (
	"fmt"
	"sort"
	"strings"
)

// The fields HOPS knows, per level of a dashboard: THE one list. A dashboard
// keeps every key it is given (documents are raw maps), so a field not listed
// here is kept but nothing reads it; an import names such fields rather than
// keeping them silently (UnknownFields). The lists are what the code reads and
// writes: this package (layout, verify, convert, backgrounds, status checks,
// away addresses), the editor's types (frontend/src/lib/types) and the v2
// fields the converter carries over unchanged (marked v2). testdata/
// known_fields.json is the same lists for the frontend's check; a test keeps
// the two equal.
var (
	// DashboardFields: transientDashboardKeys (api) are dropped before an
	// import is checked, so they are not listed.
	DashboardFields = []string{
		"id", "name", "path", "revision", "order", "settings", "header", "background", "newItemSize", "tabs",
		"adminOnly", // Task 93: for a signed-in admin only (api/admin_only.go)
		"theme",     // v2 dashboard colour; carried, unused
	}
	// TabFields is a tab's.
	TabFields = []string{
		"id", "name", "icon", "iconUrl", "iconBgColor", "color", "opacity", "textOpacity", "iconOpacity", "textColor",
		"background", "statusChecksEnabled", "root",
		"order", // v2 tab order; carried
	}
	// TileFields is a tile's (the frontend's Entry, plus its kind and placement).
	TileFields = []string{
		"id", "kind", "type", "name", "url", AwayURLKey, "icon", "iconUrl", "iconBgColor", "description",
		"openMode", "statusCheck", "size", "color", "opacity", "textOpacity", "iconOpacity", "noIcon",
		"textColor", "order", "showStatus", "placement",
		"shape",                               // Task 108: a note tile's shape (NoteShapes)
		"pin", "pinColor", "pinMetal", "tape", // Task 111: a note's pin and tape
		"noteTail", "notePinAt", "noteDroop", "noteFold", // Task 139: where a note's tail, pin and fold go; a pinned note's droop
		// SSH script tiles (type "sshScript"): the HOPS helper on the tile's computer runs the named script.
		"computer", "action", "showOutput", "whenClicked", "stopAfterMinutes", "signedInOnly",
	}
	// FolderFields is a folder's.
	FolderFields = []string{
		"id", "kind", "name", "description", "icon", "iconUrl", "iconBgColor", "color", "opacity",
		"textOpacity", "iconOpacity", "textColor", "display", "size", "contentSize", "shape", "tabPosition", "minimisedIcon",
		"itemSizing", "maxTiles", "showTitle", "background", "statusChecksEnabled", "placement", "content",
		"order", // v2 group order; carried
	}
	// MaxTilesFields is a folder's maxTiles (a folder inside a folder: the most
	// of its own tiles it shows per page when open).
	MaxTilesFields = []string{"cols", "rows"}
	// ContainerFields is a tab's root or a folder's content.
	ContainerFields = []string{"columns", "children"}
	// PlacementFields is a tab-level item's place on the grid.
	PlacementFields = []string{"x", "y", "w", "h", "z"}
	// BackgroundFields is a dashboard's, tab's or folder's background (either form).
	BackgroundFields = []string{
		"type", "inherit", "opacity", "value", "images", "interval", "fit", "transition",
		"transitionDuration", "overlayOpacity", "overlayBlur",
	}
	// StatusCheckFields is a tile's statusCheck.
	StatusCheckFields = []string{"type", "enabled", "interval", "timeoutSeconds", "upCodes", "mustContain"}
	// HeaderFields is a dashboard's header.
	HeaderFields = []string{"leftText", "centerTitle", "showLeft", "showCenter"}
	// ThemeFields is a v2 dashboard's theme.
	ThemeFields = []string{"color", "opacity"}
)

// KnownFields is every list by level name, as testdata/known_fields.json
// holds it. A dashboard's settings are SettingKeys.
func KnownFields() map[string][]string {
	sorted := func(l []string) []string {
		out := append([]string(nil), l...)
		sort.Strings(out)
		return out
	}
	return map[string][]string{
		"dashboard":   sorted(DashboardFields),
		"tab":         sorted(TabFields),
		"tile":        sorted(TileFields),
		"folder":      sorted(FolderFields),
		"container":   sorted(ContainerFields),
		"placement":   sorted(PlacementFields),
		"maxTiles":    sorted(MaxTilesFields),
		"background":  sorted(BackgroundFields),
		"statusCheck": sorted(StatusCheckFields),
		"header":      sorted(HeaderFields),
		"theme":       sorted(ThemeFields),
		"settings":    sorted(settingsKeys),
	}
}

// UnknownField is one field of a dashboard HOPS does not know.
type UnknownField struct {
	// Path is the field's place in the dashboard as stored, e.g.
	// tabs[0].root.children[2].foo.
	Path string
	// Where is the field in the reader's words, its name in quotes and its
	// place after it: "foo" (tab "Home", tile "Plex", its status check). The
	// import's line, its preview and edit mode's Show which all say it this
	// way (review 3.6c list r15, R15-6; tenet 12: built here, once).
	Where string
	// Key is the field's own name, and Under the stored name of the setting
	// it is inside ("statusCheck", "background", …), or "" when it is
	// directly on the dashboard, a tab, a folder or a tile.
	Key, Under string
}

// nestedWords is what a nested setting is called after its owner's place.
var nestedWords = map[string]string{
	"settings":    "its settings",
	"header":      "its header",
	"theme":       "its theme",
	"background":  "its background",
	"statusCheck": "its status check",
	"maxTiles":    "its most tiles per page",
	"placement":   "its place",
}

// UnknownFields lists every field of dashboard d (its tabs, items at any depth
// and their nested objects) that is not in the lists above, in document
// order (keys of one object alphabetically). A nested value of the wrong type
// is left to the verifier; only objects are looked inside.
func UnknownFields(d Obj) []UnknownField {
	var out []UnknownField
	add := func(o Obj, known []string, path string, place []string, under string) {
		for _, k := range unknownKeys(o, known) {
			out = append(out, UnknownField{Path: joinPath(path, k), Where: whereWords(k, place), Key: k, Under: under})
		}
	}
	// nested checks o's object-valued key against known.
	nested := func(o Obj, key string, known []string, path string, place []string) {
		if sub, ok := o[key].(Obj); ok {
			add(sub, known, joinPath(path, key), with(place, nestedWords[key]), key)
		}
	}
	top := []string{"the dashboard"}
	add(d, DashboardFields, "", top, "")
	nested(d, "settings", settingsKeys, "", top)
	nested(d, "header", HeaderFields, "", top)
	nested(d, "theme", ThemeFields, "", top)
	nested(d, "background", BackgroundFields, "", top)
	var walk func(c Obj, path string, place []string)
	walk = func(c Obj, path string, place []string) {
		add(c, ContainerFields, path, place, "")
		kids, _ := c["children"].([]any)
		for i, k := range kids {
			n, ok := k.(Obj)
			if !ok {
				continue
			}
			np := fmt.Sprintf("%s.children[%d]", path, i)
			kind, _ := n["kind"].(string)
			nw := with(place, fmt.Sprintf("%s %s", kindWord(kind), quotedName(n)))
			nested(n, "placement", PlacementFields, np, nw)
			switch kind {
			case "tile":
				add(n, TileFields, np, nw, "")
				nested(n, "statusCheck", StatusCheckFields, np, nw)
			case "folder":
				add(n, FolderFields, np, nw, "")
				nested(n, "background", BackgroundFields, np, nw)
				nested(n, "maxTiles", MaxTilesFields, np, nw)
				if content, ok := n["content"].(Obj); ok {
					walk(content, np+".content", nw)
				}
			}
			// Any other kind is refused by the verifier.
		}
	}
	tabs, _ := d["tabs"].([]any)
	for i, t := range tabs {
		tm, ok := t.(Obj)
		if !ok {
			continue
		}
		tp := fmt.Sprintf("tabs[%d]", i)
		tw := []string{"tab " + quotedName(tm)}
		add(tm, TabFields, tp, tw, "")
		nested(tm, "background", BackgroundFields, tp, tw)
		if root, ok := tm["root"].(Obj); ok {
			walk(root, tp+".root", tw)
		}
	}
	return out
}

// with is place with one more part, never sharing place's array.
func with(place []string, part string) []string {
	return append(append([]string{}, place...), part)
}

// whereWords is a field's name in quotes, then its place: "foo" (tab "Home", tile "Plex").
func whereWords(k string, place []string) string {
	return fmt.Sprintf("%q (%s)", trunc(k), strings.Join(place, ", "))
}

func unknownKeys(o Obj, known []string) []string {
	var out []string
	for k := range o {
		if !containsString(known, k) {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func containsString(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func joinPath(path, k string) string {
	if path == "" {
		return k
	}
	return path + "." + k
}

func kindWord(kind string) string {
	if kind == "tile" || kind == "folder" {
		return kind
	}
	return "item"
}

// quotedName is an object's name in quotes, or "Untitled".
func quotedName(o Obj) string {
	name, _ := o["name"].(string)
	return fmt.Sprintf("%q", trunc(Untitled(name)))
}
