package database

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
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

// notMappedApps are icons whose Dashboard Icons categories are wrong for them, so the mapping skips
// them and the next rule decides (an explicit name in appNames, a keyword, or Other apps). Upstream
// tags some apps with whatever is near: homarr (a dashboard) and ilo (HPE server management) are in
// 8 and 10 categories; the rest are members of a mapped category that are not that kind of app.
var notMappedApps = map[string]bool{
	// Tagged with nearly everything.
	"homarr": true, "ilo": true,
	// In "Communication", not communication apps.
	"4chan": true, "bitmagnet": true, "build-better": true, "clickup": true, "elgato-wave-link": true,
	"fios": true, "hathway": true, "openwebrx-plus": true, "zashboard": true, "free-sas": true,
	// In "Networking tools", not networking tools.
	"davical": true, "emq": true, "emqx": true, "mosquitto": true, "rabbitmq": true, "guacamole": true,
	"screenconnect": true, "kutt": true, "openstreetmap": true, "pushfish": true, "slash": true, "hatsh": true,
	// In "Media", not media apps.
	"capacities": true, "alexa": true, "readwise-reader": true,
}

// appNames are whole icon names HOPS places itself (Task 154): with SpecificApps they are rule 0,
// before the Dashboard Icons mapping. Kept apart from SpecificApps, whose old contents also say which
// categories the importer before Task 154 could have chosen (legacyGuesses).
var appNames = map[string]string{
	// Upstream puts these somewhere wrong (see notMappedApps and the Task 154 report).
	"knx": "automation", "idrac": "hardware", "samba-server": "storage", "signoz": "monitoring",
	"snikket": "communication", "signal": "communication", "mysterium": "networking",
	"kali-linux": "os", "musicbrainz": "media", "microsoft-power-automate": "automation", "openldap": "security",
	// Names a keyword can't safely find ("os", "db", "log" also end many other names).
	"nixos": "os", "coreos": "os", "casaos": "os", "hexos": "os", "talos": "os",
	"graylog": "monitoring", "victorialogs": "monitoring",
	"questdb": "databases", "omnidb": "databases", "nocodb": "databases", "undb": "databases",
	// Clear apps with no rule of their own.
	"thunderbird": "communication", "apache": "networking", "infoblox": "networking", "javascript": "development",
}

func newAppIconRules(data map[string][]string, cats map[string]iconCategoryRow) appIconRules {
	r := appIconRules{mapped: map[string]string{}, mappedAll: map[string][]string{}, cats: cats}
	for _, m := range dashboardToHOPS {
		if c, ok := cats[m.Category]; !ok || !c.preset {
			continue // only into HOPS's own built-in categories
		}
		for _, n := range data[m.Upstream] {
			if notMappedApps[n] {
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
// changed in HOPS 3 (the server refuses), but earlier versions let you change one, and such a row came
// along on the upgrade. So a row counts as HOPS's only when its id, picture, (no) icon, (no) colour
// and name are the ones some HOPS importer gave it (the Go one's name, or the HOPS 0.10/0.11 Python
// script's), AND its category is one a HOPS importer could have given it: any guess the Go importer
// ever made (legacyGuesses), the Python scripts' guesses and fixes (pyGuesses), any category these
// rules can give it or its logo, or Other apps (only when that is HOPS's own). Anything else is
// yours and is left alone. A rule change in a later release must keep this release's results in
// that set, so rows it sorted stay movable.
func (r appIconRules) untouched(row appIconRow, file string) bool {
	if !row.preset || row.icon != "" || row.color != "" || row.imageURL != dashboardImageURL(file) ||
		row.id != strings.ToLower(file) || (row.name != formatDisplayName(file) && row.name != pyFormatName(file)) {
		return false
	}
	allowed := map[string]bool{}
	if r.otherApps {
		allowed[OtherAppsCategoryID] = true
	}
	for c := range pyGuesses(file) {
		allowed[c] = true
	}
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
		if c, ok := r.category(n); ok {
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
	if c, ok := appNames[n]; ok {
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

// pyAcronyms are the words HOPS 0.10/0.11's Python importer wrote in capitals.
var pyAcronyms = map[string]bool{
	"AI": true, "ML": true, "API": true, "UI": true, "UX": true, "DB": true, "SQL": true, "AWS": true, "GCP": true,
	"DNS": true, "VPN": true, "SSH": true, "FTP": true, "NFS": true, "SMB": true, "HTTP": true, "HTTPS": true,
	"TCP": true, "UDP": true, "IP": true, "NAS": true, "VPS": true, "VM": true, "OS": true, "TV": true, "PC": true,
	"IT": true, "ID": true, "LLM": true, "GPU": true, "CPU": true, "RAM": true, "SSD": true, "HDD": true, "USB": true,
}

// pyFormatName is the name HOPS 0.10/0.11's Python importer gave a file (format_name): -light / -dark
// dropped, words capitalised, known acronyms in capitals ("apple-tv-plus-dark" → "Apple TV Plus").
func pyFormatName(file string) string {
	name := file
	if b, ok := strings.CutSuffix(name, "-light"); ok {
		name = b
	} else if b, ok := strings.CutSuffix(name, "-dark"); ok {
		name = b
	}
	words := strings.Fields(strings.NewReplacer("-", " ", "_", " ").Replace(name))
	for i, w := range words {
		if pyAcronyms[strings.ToUpper(w)] {
			words[i] = strings.ToUpper(w)
		} else {
			words[i] = strings.ToUpper(w[:1]) + strings.ToLower(w[1:])
		}
	}
	return strings.Join(words, " ")
}

// pyGuesses is every category HOPS 0.10/0.11's Python scripts could have given the icon: each
// importer version's categorize_icon, and fix_icon_categories.py's exact list.
func pyGuesses(file string) map[string]bool {
	out := map[string]bool{}
	for _, v := range pyImporters {
		out[pyCategorize(file, v.keywords, v.apps)] = true
	}
	if c, ok := pyFixed[strings.ToLower(file)]; ok {
		out[c] = true
	}
	return out
}

// pyCategorize is the Python importer's categorize_icon, line for line.
func pyCategorize(file string, keywords []pyKeywordList, apps []pyApp) string {
	nameLower := strings.NewReplacer("-light", "", "-dark", "").Replace(strings.ToLower(file))
	words := map[string]bool{}
	for _, w := range strings.Fields(strings.NewReplacer("-", " ", "_", " ").Replace(nameLower)) {
		words[w] = true
	}
	for _, a := range apps {
		if nameLower == a.name || strings.HasPrefix(nameLower, a.name+"-") || strings.HasSuffix(nameLower, "-"+a.name) {
			return a.category
		}
	}
	for _, list := range keywords {
		for _, k := range list.keywords {
			kwords := strings.Fields(strings.ReplaceAll(k, "-", " "))
			if nameLower == k || strings.HasPrefix(nameLower, k+"-") || words[k] {
				return list.category
			}
			if len(kwords) > 1 {
				all := true
				for _, w := range kwords {
					all = all && words[w]
				}
				if all {
					return list.category
				}
			}
			if len(k) >= 8 && strings.Contains(nameLower, k) {
				return list.category
			}
		}
	}
	return "development"
}

var (
	builtInRulesOnce sync.Once
	builtInRules     appIconRules
	builtInRulesErr  error
)

// loadBuiltInRules makes the rules once, against HOPS's own built-in categories only.
func loadBuiltInRules() error {
	builtInRulesOnce.Do(func() {
		data, derr := dashboardCategoryData()
		if derr != nil {
			builtInRulesErr = derr
			return
		}
		cats := make(map[string]iconCategoryRow, len(BuiltInIconCategories))
		for _, c := range BuiltInIconCategories {
			cats[c.ID] = iconCategoryRow{name: c.Name, preset: true}
		}
		builtInRules = newAppIconRules(data, cats)
	})
	return builtInRulesErr
}

// OldAppIconRow is a row of the icons table of a released HOPS (2.x, 3.0, 3.1) or a 3.2 development
// build, as the data rework's upgrade reads it (store's old-tables conversion).
type OldAppIconRow struct {
	ID, Name, Icon, Category, Color, ImageURL string
	Preset                                    bool
}

// AppIconUntouched says whether an old icons row is an app icon exactly as some HOPS importer made it:
// the test the re-sort uses (untouched), with HOPS's own built-in categories. file is the Dashboard Icons
// file its picture names ("" when it names none); isApp is false for a row that isn't a shipped app
// icon's. Unwired: only the data rework's upgrade calls it (phase 2.2). err is set only when HOPS's own
// embedded lists can't be read (a broken build).
func AppIconUntouched(row OldAppIconRow) (file string, isApp, untouched bool, err error) {
	f, ok := strings.CutPrefix(row.ImageURL, "/api/icons/dashboard/")
	if !ok || !strings.HasSuffix(f, ".svg") {
		return "", false, false, nil
	}
	f = strings.TrimSuffix(f, ".svg")
	if !assets.ShipsDashboardIcon(f) {
		return f, false, false, nil
	}
	if err := loadBuiltInRules(); err != nil {
		return f, true, false, err
	}
	r := appIconRow{id: row.ID, name: row.Name, icon: row.Icon, category: row.Category, color: row.Color,
		imageURL: row.ImageURL, preset: row.Preset}
	return f, true, builtInRules.untouched(r, f), nil
}

// BuiltInAppIcon is the name and category HOPS gives an app icon it ships (a Dashboard Icons logo, by
// its file name without ".svg"), for the data rework's built-in catalogue (store.BuiltInIcon). The
// rules are this file's, applied against HOPS's own built-in categories (BuiltInIconCategories, every
// one of them there), so the answer comes from the running HOPS and never from a database. A light or
// dark copy (name-dark, name-light, whose logo ships too) is in its logo's category, as the icon lists
// show it. ok is false when HOPS doesn't ship that file. err is set only when HOPS's own embedded
// category list can't be read (a broken build), never for a file it doesn't ship.
func BuiltInAppIcon(file string) (name, category string, ok bool, err error) {
	if !assets.ShipsDashboardIcon(file) {
		return "", "", false, nil
	}
	if err := loadBuiltInRules(); err != nil {
		return "", "", false, err
	}
	placed := file
	for _, suffix := range []string{"-dark", "-light"} {
		if base, cut := strings.CutSuffix(file, suffix); cut && base != "" && assets.ShipsDashboardIcon(base) {
			placed = base
			break
		}
	}
	category, placedOK := builtInRules.category(placed)
	if !placedOK {
		return "", "", false, fmt.Errorf("HOPS's built-in Other apps category is missing from its own list")
	}
	return formatDisplayName(file), category, true, nil
}
