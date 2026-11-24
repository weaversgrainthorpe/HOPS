package database

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
)

// Task 154: which HOPS category each app icon (Dashboard Icons logo) HOPS puts in its library goes in.
//
// The rules, in order (presetCategory):
//  1. The Dashboard Icons project's own category, through dashboardToHOPS, where it maps clearly.
//  2. Otherwise HOPS's own guess from the name (keywordGuess), only when a name or keyword matched.
//  3. Otherwise the built-in "Other apps" category.
//
// A light or dark copy follows its logo's row (ImportDashboardIcons). The server is the one place
// these rules live: the web page only reads the rows (Settings › Icons and the icon picker list a
// copy with no row under its logo's category).

// dashboardIconCategoriesJSON is the Dashboard Icons project's categories (names tidied), only for the
// icons HOPS ships. Written by frontend/scripts/generate-dashboard-icon-categories.mjs together with
// the web page's copy (frontend/src/lib/icons/set-categories-dashboard.ts); a test checks they agree.
//
//go:embed dashboard_icon_categories.json
var dashboardIconCategoriesJSON []byte

// OtherAppsCategoryID is the built-in category for app icons no rule places (Task 154).
const OtherAppsCategoryID = "other-apps"

// OtherAppsCategoryName is its shown name ("Other apps (built-in)" if one of yours already has it).
const OtherAppsCategoryName = "Other apps"

// dashboardToHOPS maps a (tidied) Dashboard Icons category to a HOPS category id, only where the
// match is clear for its real members. ORDER MATTERS: an icon in several mapped categories takes the
// first entry here that holds it, so the specific kinds of app come first and the broad ones last.
// Every Dashboard Icons category is either here or in unmappedDashboardCategories (a test checks it),
// so a regenerated list with a new category fails until it is ruled on.
var dashboardToHOPS = []struct{ Upstream, Category string }{
	{"Download managers", "downloads"},
	{"Password managers", "security"},
	{"Containerization & orchestration", "containers"},
	{"Databases", "databases"},
	{"Version control systems", "development"},
	{"Programming languages", "development"},
	{"Linux distributions", "os"},
	{"Operating systems", "os"},
	{"Email providers", "communication"},
	{"VPN", "networking"},
	{"Monitoring tools", "monitoring"},
	{"Communication", "communication"},
	{"File sharing & sync", "storage"},
	{"Security", "security"},
	{"Networking tools", "networking"},
	{"Hardware", "hardware"},
	{"Media servers", "media"},
	{"DevOps", "development"},
	{"Developer tools", "development"},
	{"Development", "development"},
	{"Video streaming", "media"},
	{"Music streaming", "media"},
	{"Streaming", "media"},
	{"Video", "media"},
	{"Music", "media"},
	{"Media", "media"},
}

// unmappedDashboardCategories are the Dashboard Icons categories with no clear HOPS category, or whose
// real members are mostly not that kind of app (see the Task 154 report).
var unmappedDashboardCategories = []string{
	"AI & LLM platforms", "Animal", "Automation", "Cloud", "Cloud computing", "Database", "Design",
	"E-commerce", "E-commerce platforms", "Education", "Entertainment", "File", "Finance",
	"Finance & banking", "Gaming", "Gaming platforms", "Graphics editors", "Health", "Home automation", "Location",
	"Logistics", "Monitoring", "Network", "News", "Note taking apps", "Office suites", "Organization",
	"Other", "Personal", "Search", "Search engines", "Server panels", "Smart home", "Social",
	"Social media", "Software", "Storage", "Technology news", "Tools", "Travel", "Utility",
	"Web browsers", "Wiki",
}

var (
	dashboardDataOnce sync.Once
	dashboardData     map[string][]string
	dashboardDataErr  error
)

// dashboardCategoryData is the embedded Dashboard Icons categories: category → icon names.
func dashboardCategoryData() (map[string][]string, error) {
	dashboardDataOnce.Do(func() {
		var f struct {
			Categories map[string][]string `json:"categories"`
		}
		if err := json.Unmarshal(dashboardIconCategoriesJSON, &f); err != nil {
			dashboardDataErr = fmt.Errorf("the Dashboard Icons categories can't be read: %w", err)
			return
		}
		if len(f.Categories) == 0 {
			dashboardDataErr = fmt.Errorf("the Dashboard Icons categories are empty")
			return
		}
		dashboardData = f.Categories
	})
	return dashboardData, dashboardDataErr
}

// dashboardImageURL is the picture a Dashboard Icons row points at.
func dashboardImageURL(file string) string { return "/api/icons/dashboard/" + file + ".svg" }

// copyBase: a light or dark copy is name-light / name-dark where name is shipped too.
func copyBase(file string, shipped map[string]bool) (string, bool) {
	for _, suffix := range []string{"-dark", "-light"} {
		if base, ok := strings.CutSuffix(file, suffix); ok && base != "" && shipped[base] {
			return base, true
		}
	}
	return "", false
}

type iconCategoryRow struct {
	name   string
	preset bool
}

func readIconCategories(tx *sql.Tx) (map[string]iconCategoryRow, error) {
	rows, err := tx.Query(`SELECT id, name, is_preset FROM icon_categories`)
	if err != nil {
		return nil, fmt.Errorf("failed to read the icon categories: %w", err)
	}
	defer rows.Close()
	out := map[string]iconCategoryRow{}
	for rows.Next() {
		var id string
		var c iconCategoryRow
		if err := rows.Scan(&id, &c.name, &c.preset); err != nil {
			return nil, fmt.Errorf("failed to read the icon categories: %w", err)
		}
		out[id] = c
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the icon categories: %w", err)
	}
	return out, nil
}

type appIconRow struct {
	id, name, icon, category, color, imageURL string
	preset                                    bool
}

// readAppIconRows reads every icon row (yours too: an id a logo would take is then left alone).
func readAppIconRows(tx *sql.Tx) (map[string]appIconRow, error) {
	rows, err := tx.Query(`SELECT id, name, icon, category_id, color, image_url, is_preset FROM icons`)
	if err != nil {
		return nil, fmt.Errorf("failed to check dashboard icons: %w", err)
	}
	defer rows.Close()
	out := map[string]appIconRow{}
	for rows.Next() {
		var r appIconRow
		var color, img sql.NullString
		if err := rows.Scan(&r.id, &r.name, &r.icon, &r.category, &color, &img, &r.preset); err != nil {
			return nil, fmt.Errorf("failed to check dashboard icons: %w", err)
		}
		r.color, r.imageURL = color.String, img.String
		out[r.id] = r
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to check dashboard icons: %w", err)
	}
	return out, nil
}

// appIconRules applies the rules against the categories this database has.
type appIconRules struct {
	// mapped: icon name → HOPS category id, from the first dashboardToHOPS entry that holds it.
	mapped map[string]string
	// mappedAll: icon name → every HOPS category any of its Dashboard Icons categories maps to.
	mappedAll map[string][]string
	cats      map[string]iconCategoryRow
	// otherApps: the built-in Other apps category is there to use.
	otherApps bool
}

// maxDashboardTags: an icon the Dashboard Icons project puts in more categories than this is not mapped:
// tags that wide (homarr has 8, ilo 10) don't say what the app is.
const maxDashboardTags = 5

func newAppIconRules(data map[string][]string, cats map[string]iconCategoryRow) appIconRules {
	r := appIconRules{mapped: map[string]string{}, mappedAll: map[string][]string{}, cats: cats}
	tags := map[string]int{}
	for _, names := range data {
		for _, n := range names {
			tags[n]++
		}
	}
	for _, m := range dashboardToHOPS {
		if c, ok := cats[m.Category]; !ok || !c.preset {
			continue // only into HOPS's own built-in categories
		}
		for _, n := range data[m.Upstream] {
			if tags[n] > maxDashboardTags {
				continue
			}
			if _, ok := r.mapped[n]; !ok {
				r.mapped[n] = m.Category
			}
			r.mappedAll[n] = append(r.mappedAll[n], m.Category)
		}
	}
	c, ok := cats[OtherAppsCategoryID]
	r.otherApps = ok && c.preset
	return r
}

// category is presetCategory for this database: ok is false only when no rule places the icon and
// Other apps can't be used.
func (r appIconRules) category(file string) (string, bool) {
	// HOPS's own hand-picked app names (SpecificApps, or a keyword that is the whole name) are the
	// surest statement there is, so they come before the Dashboard Icons project's categories.
	if c, ok := exactName(file); ok {
		if cat, has := r.cats[c]; has && cat.preset {
			return c, true
		}
	}
	if c, ok := r.mapped[file]; ok {
		return c, true
	}
	if c, ok := keywordGuess(file); ok {
		if cat, has := r.cats[c]; has && cat.preset {
			return c, true
		}
	}
	if r.otherApps {
		return OtherAppsCategoryID, true
	}
	return "", false
}

// untouched: the row is exactly as HOPS made it, so the re-sort may move it. Built-in rows can't be
// changed in HOPS 3 (the server refuses), but HOPS 2 let you change one, and such a row came along
// on the upgrade. So a row counts as HOPS's only when its id, name, picture and (no) icon and colour
// are the ones HOPS gives it, AND its category is one HOPS itself could have given it: any guess the
// importer ever made (legacyGuesses), any category these rules can give it or its logo, or Other
// apps. Anything else is yours and is left alone. A rule change in a later release must keep this
// release's results in that set, so rows it sorted stay movable.
func (r appIconRules) untouched(row appIconRow, file string) bool {
	if !row.preset || row.icon != "" || row.color != "" || row.imageURL != dashboardImageURL(file) ||
		row.id != strings.ToLower(file) || row.name != formatDisplayName(file) {
		return false
	}
	allowed := map[string]bool{OtherAppsCategoryID: true}
	names := []string{file}
	if base, ok := strings.CutSuffix(file, "-dark"); ok {
		names = append(names, base)
	} else if base, ok := strings.CutSuffix(file, "-light"); ok {
		names = append(names, base)
	}
	for _, n := range names {
		for c := range legacyGuesses(n) {
			allowed[c] = true
		}
		for _, c := range r.mappedAll[n] {
			allowed[c] = true
		}
		if c, ok := keywordGuess(n); ok {
			allowed[c] = true
		}
	}
	return allowed[row.category]
}

// exactName: the icon's whole name is one HOPS names itself (a SpecificApps entry, or a keyword).
func exactName(file string) (string, bool) {
	n := strings.ToLower(file)
	if c, ok := SpecificApps[n]; ok {
		return c, true
	}
	for _, c := range keywordCategoryOrder {
		for _, k := range CategoryKeywords[c] {
			if k == n {
				return c, true
			}
		}
	}
	return "", false
}
