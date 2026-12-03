package store

import (
	"strings"
	"sync"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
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
//   - icon-set icons, "<set>:<name>" (mdi, simple-icons, fa6-solid, fa6-regular, fa6-brands): the
//     names list embedded with the sets (iconnames, about 15,000 names), loaded once on first use. One
//     of HOPS's picks (database.BuiltInIconPicks) has HOPS's name and one of HOPS's categories; any other
//     set icon is listed by its set's own categories (iconsets.CategoriesOf), or in "Other" within its
//     set (owner 2026-11-29);
//   - app icons, "app:<file>": the Dashboard Icons HOPS packages (assets.DashboardIcons, about 2,300
//     files), with the name and category HOPS's own rules give them (database.BuiltInAppIcon);
//   - background presets, "preset:<file>": assets.BuiltInBackgrounds (96);
//   - categories, by their built-in key in each list: icon categories (database.BuiltInIconCategories),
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
	Address  string // where HOPS serves its picture; "" for a set icon, drawn from its set by key
	// Source is the Source it is listed under: "app" (an app icon), a set's ("mdi", "simple-icons",
	// "font-awesome": iconsets.SourceOf) or "preset" (a background).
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
	picks     map[string]database.BuiltInIconPick // a pick's key → the first pick with it
)

// pickOf is HOPS's pick for a set icon's key, if it is one.
func pickOf(key string) (database.BuiltInIconPick, bool) {
	picksOnce.Do(func() {
		picks = make(map[string]database.BuiltInIconPick, len(database.BuiltInIconPicks))
		for _, p := range database.BuiltInIconPicks {
			if _, dup := picks[p.Icon]; !dup {
				picks[p.Icon] = p
			}
		}
	})
	p, ok := picks[key]
	return p, ok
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
		name, category, ok, err := database.BuiltInAppIcon(file)
		if err != nil || !ok {
			return BuiltIn{}, false, err
		}
		return BuiltIn{Key: key, Name: name, Category: category, Address: assets.DashboardIconURL(file), Source: AppSource}, true, nil
	}
	if !iconnames.Checked(key) {
		return BuiltIn{}, false, nil
	}
	ok, err := iconnames.Known(key)
	if err != nil || !ok {
		return BuiltIn{}, false, err
	}
	prefix, name, _ := strings.Cut(key, ":")
	b := BuiltIn{Key: key, Name: database.IconDisplayName(name), Source: iconsets.SourceOf(prefix)}
	if p, ok := pickOf(key); ok {
		b.Name, b.Category = p.Name, p.Category
	}
	return b, true, nil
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
		presetsByKey[k] = BuiltIn{Key: k, Name: b.Name, Category: b.Category, Address: "/presets/" + b.File, Source: PresetSource}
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
		for _, c := range database.BuiltInIconCategories {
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
