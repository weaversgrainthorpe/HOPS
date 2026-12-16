package store

import (
	"slices"
	"strings"
	"sync"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
	"github.com/weaversgrainthorpe/HOPS/internal/builtinicons"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/iconnames"
	"github.com/weaversgrainthorpe/HOPS/internal/iconsets"
)

// The built-in catalogue (ruling "built-ins read from HOPS", owner 2026-11-27: "Built-ins read from
// HOPS (Recommended)"; design §2.4). A built-in icon, background or category is named by its key and
// read from the running binary, in place, from the one list that already holds it; nothing here is a
// copy, and nothing is ever written to the database but the key (a thin row, decision 2) and what the
// admin changed. So a new release's names and pictures reach every install.
//
// What it reads:
//   - icon-set icons, "<set>:<name>" (mdi, simple-icons, fa6-solid, fa6-regular, fa6-brands, iconoir): the
//     names list embedded with the sets (iconnames, about 22,000 names), loaded once on first use. One
//     of HOPS's picks (builtinicons.BuiltInIconPicks) has HOPS's name and one of HOPS's categories; any other
//     set icon is listed by its set's own categories (iconsets.CategoriesOf), or in "Other" within its
//     set (owner 2026-11-29);
//   - app icons, "app:<file>": the Dashboard Icons HOPS packages (assets.DashboardIcons, about 2,300
//     files), with the name and category HOPS's own rules give them (builtinicons.BuiltInAppIcon);
//   - background presets, "preset:<file>": assets.BuiltInBackgrounds (96);
//   - categories, by their built-in key in each list: icon categories (builtinicons.BuiltInIconCategories),
//     background categories (assets.BuiltInBackgroundCategories and the Uploads one), Discovery's
//     (discovery.BuiltinCategories).

// The three category lists (decision 15), by their table's name.
const (
	IconCategories       = "icon_categories"
	BackgroundCategories = "background_categories"
	DiscoveryCategories  = "discovery_categories"
)

// appPrefix starts an app icon's key.
const appPrefix = "app:"

// presetPrefix starts a background preset's key.
const presetPrefix = "preset:"

// A BuiltIn is a built-in icon or background, as the running HOPS has it.
type BuiltIn struct {
	Key      string
	Name     string
	Category string // the built-in category's key in its list; "" for a set icon that isn't one of HOPS's picks
	// Categories is every one of HOPS's categories it is in: Category first, then any other a pick puts it in
	// (R3.4 review S8: listed under each); empty when Category is.
	Categories []string
	Address    string // where HOPS serves its picture; "" for a set icon, drawn from its set by key
	// Source is the Source it is listed under: "app" (an app icon), a set's ("mdi", "simple-icons",
	// "font-awesome", "iconoir": iconsets.SourceOf) or "preset" (a background).
	Source string
}

// AppSource is the Source of the app icons (the Dashboard Icons HOPS packages); PresetSource the background
// presets'.
const (
	AppSource    = "app"
	PresetSource = "preset"
)

var (
	picksOnce sync.Once
	picks     map[string][]builtinicons.BuiltInIconPick // a pick's key → every pick with it, in HOPS's order
)

// picksOf is HOPS's picks for a set icon's key: none, one, or more than one when HOPS put the icon in more than
// one of its categories (mdi:database is in Database Storage and in Databases).
func picksOf(key string) []builtinicons.BuiltInIconPick {
	picksOnce.Do(func() {
		picks = make(map[string][]builtinicons.BuiltInIconPick, len(builtinicons.BuiltInIconPicks))
		for _, p := range builtinicons.BuiltInIconPicks {
			picks[p.Icon] = append(picks[p.Icon], p)
		}
	})
	return picks[key]
}

// BuiltInIcon is the built-in icon with key, read from the running HOPS. ok is false for a key HOPS
// doesn't have (a later release removed it, or the data came from a newer HOPS). err is set only when
// HOPS can't read its own embedded lists (a broken build), never for an unknown key: "couldn't check"
// is never "not there" (R2).
func BuiltInIcon(key string) (BuiltIn, bool, error) {
	if !isIconKey(key) {
		return BuiltIn{}, false, nil
	}
	if file, isApp := strings.CutPrefix(key, appPrefix); isApp {
		name, category, ok, err := builtinicons.BuiltInAppIcon(file)
		if err != nil || !ok {
			return BuiltIn{}, false, err
		}
		b := BuiltIn{Key: key, Name: name, Category: category, Address: assets.DashboardIconURL(file), Source: AppSource}
		if category != "" {
			b.Categories = []string{category}
		}
		return b, true, nil
	}
	if !iconnames.Checked(key) {
		return BuiltIn{}, false, nil
	}
	ok, err := iconnames.Known(key)
	if err != nil || !ok {
		return BuiltIn{}, false, err
	}
	prefix, name, _ := strings.Cut(key, ":")
	b := BuiltIn{Key: key, Name: builtinicons.IconDisplayName(name), Source: iconsets.SourceOf(prefix)}
	for i, p := range picksOf(key) {
		if i == 0 {
			b.Name, b.Category = p.Name, p.Category
		}
		if !slices.Contains(b.Categories, p.Category) {
			b.Categories = append(b.Categories, p.Category)
		}
	}
	return b, true, nil
}

// builtInPicture is the built-in icon or background with key, for table (icons or backgrounds): the one answer to
// "does this HOPS have it" that the list and Check database both ask (R3.4 review S1), so they never disagree. An
// alias or hidden icon HOPS draws is known, though the list doesn't offer it.
func builtInPicture(table, key string) (BuiltIn, bool, error) {
	if table == "backgrounds" {
		b, ok := BuiltInBackground(key)
		return b, ok, nil
	}
	return BuiltInIcon(key)
}

var (
	presetsOnce  sync.Once
	presetsByKey map[string]BuiltIn
	presetKeys   []string
)

func loadPresets() {
	presetsByKey = make(map[string]BuiltIn, len(assets.BuiltInBackgrounds))
	for _, b := range assets.BuiltInBackgrounds {
		k := presetPrefix + b.File
		bi := BuiltIn{Key: k, Name: b.Name, Category: b.Category, Address: "/presets/" + b.File, Source: PresetSource}
		if b.Category != "" {
			bi.Categories = []string{b.Category}
		}
		presetsByKey[k] = bi
		presetKeys = append(presetKeys, k)
	}
}

// BuiltInBackground is the built-in background with key ("preset:<file>"), read from the running HOPS.
func BuiltInBackground(key string) (BuiltIn, bool) {
	presetsOnce.Do(loadPresets)
	b, ok := presetsByKey[key]
	return b, ok
}

// BuiltInBackgroundKeys are every built-in background's key, in the order the lists show them.
func BuiltInBackgroundKeys() []string {
	presetsOnce.Do(loadPresets)
	return append([]string(nil), presetKeys...)
}

// A BuiltInCat is a built-in category of one of the three lists.
type BuiltInCat struct {
	Key  string
	Name string
	Icon string // a built-in icon's key
}

// BuiltInCategories are the built-in categories of list (IconCategories, BackgroundCategories or
// DiscoveryCategories), in HOPS's order; nil for any other list.
func BuiltInCategories(list string) []BuiltInCat {
	var out []BuiltInCat
	switch list {
	case IconCategories:
		for _, c := range builtinicons.BuiltInIconCategories {
			out = append(out, BuiltInCat{Key: c.ID, Name: c.Name, Icon: c.Icon})
		}
	case BackgroundCategories:
		for _, c := range append(append([]assets.BuiltInBackgroundCategory(nil), assets.BuiltInBackgroundCategories...),
			assets.UploadsBackgroundCategory) {
			out = append(out, BuiltInCat{Key: c.ID, Name: c.Name, Icon: c.Icon})
		}
	case DiscoveryCategories:
		for _, c := range discovery.BuiltinCategories() {
			out = append(out, BuiltInCat{Key: c.Slug, Name: c.DisplayName, Icon: c.Icon})
		}
	}
	return out
}

// BuiltInCategory is list's built-in category with key.
func BuiltInCategory(list, key string) (BuiltInCat, bool) {
	for _, c := range BuiltInCategories(list) {
		if c.Key == key {
			return c, true
		}
	}
	return BuiltInCat{}, false
}

// isCategoryList reports whether list is one of the three category tables.
func isCategoryList(list string) bool {
	for _, l := range CategoryLists {
		if l == list {
			return true
		}
	}
	return false
}
