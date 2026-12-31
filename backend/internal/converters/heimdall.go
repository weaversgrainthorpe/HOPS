package converters

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"io/fs"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
	"github.com/weaversgrainthorpe/HOPS/internal/models"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Heimdall (Task 144). Two files are read: its export (GET /api/item, Heimdall 2.5.4 and later) and
// its database, app.sqlite (every version; heimdall_sqlite.go). Both become the same list of apps,
// laid out as Heimdall shows them:
//   - each tag is a folder, and an app in several tags is in each of them;
//   - pinned apps with no tag (Heimdall's home dashboard) are a "Home" folder, first;
//   - apps with no tag that aren't pinned are a "Not pinned in Heimdall" folder, last;
//   - tiles in Heimdall's one global order.
//
// An app's enhanced settings (its "description" field when it is JSON, which can hold an API key) are never
// read into HOPS: the export's is dropped unread when it starts with "{", and the database's is never
// selected then. The human description is "appdescription", else a "description" in plain words.
//
// Icons: the export has none, so each app's icon is found from its app id in Heimdall's public app
// list (heimdall_apps.tsv: id, name, icon file); the database names the icon file itself. Either is
// matched to a built-in Dashboard Icon by the file name, then the app's name, then the tile's title.
// An icon uploaded to Heimdall (icons/<random>.png) is a file beside the database, so it can't come.

//go:embed heimdall_apps.tsv
var heimdallAppsTSV string

type heimdallCatalogueApp struct{ name, icon string }

var (
	heimdallAppsOnce sync.Once
	heimdallApps     map[string]heimdallCatalogueApp
)

func loadHeimdallApps() {
	heimdallApps = map[string]heimdallCatalogueApp{}
	sc := bufio.NewScanner(strings.NewReader(heimdallAppsTSV))
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if f := strings.Split(line, "\t"); len(f) == 3 {
			heimdallApps[f[0]] = heimdallCatalogueApp{name: f[1], icon: f[2]}
		}
	}
}

// heimdallCatalogue is the app with this id in Heimdall's public app list.
func heimdallCatalogue(appID string) (heimdallCatalogueApp, bool) {
	heimdallAppsOnce.Do(loadHeimdallApps)
	a, ok := heimdallApps[strings.TrimSpace(appID)]
	return a, ok
}

var (
	dashIconsOnce sync.Once
	dashIconsNorm map[string]string // "homeassistant" -> "home-assistant"
)

// iconKey is a name as Dashboard Icons file names are compared: lower case, letters and digits only.
func iconKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func loadDashIcons() {
	dashIconsNorm = map[string]string{}
	entries, err := fs.ReadDir(assets.DashboardIcons, "dashboard-icons")
	if err != nil {
		return // nsf: allow The icons are embedded at build time, so this fails only in a broken binary; each app then gets the plain icon, and the import result lists it.
	}
	var names []string
	for _, e := range entries {
		if n, ok := strings.CutSuffix(e.Name(), ".svg"); ok && !e.IsDir() {
			names = append(names, n)
		}
	}
	sort.Strings(names) // "home-assistant" before "home-assistant-alt": the base icon wins a key
	for _, n := range names {
		if k := iconKey(n); k != "" {
			if _, taken := dashIconsNorm[k]; !taken {
				dashIconsNorm[k] = n
			}
		}
	}
}

// dashboardIconFor is the built-in Dashboard Icon whose file name matches name ("pihole.svg",
// "Pi-hole", "ProxmoxBackupServer"), as /api/icons/dashboard/<file>.svg, or "".
func dashboardIconFor(name string) string {
	dashIconsOnce.Do(loadDashIcons)
	name = strings.TrimSpace(name)
	for _, ext := range []string{".svg", ".png", ".jpg", ".jpeg", ".webp", ".gif"} {
		if strings.HasSuffix(strings.ToLower(name), ext) {
			name = name[:len(name)-len(ext)]
			break
		}
	}
	if slug, ok := dashIconsNorm[iconKey(name)]; ok && len(iconKey(name)) >= 2 {
		return "/api/icons/dashboard/" + slug + ".svg"
	}
	return ""
}

// heimdallApp is one app, from the export or the database, as the import uses it.
type heimdallApp struct {
	title, colour, url, appID, appDescription string
	// plainDescription is the description field when it isn't enhanced settings (an old Heimdall).
	plainDescription string
	enhanced         bool // it has enhanced settings (never read)
	pinned           bool
	onHome           bool // on Heimdall's home dashboard as well as its tags (the database says; the export can't)
	order            int
	tags             []string
	icon             string // the icon file (the database, or an export that has one)
}

// heimdallSource is the file the apps came from, for the result's words.
type heimdallSource struct {
	export bool   // the export (no icons in it), else the database
	notes  []Note // what the reader itself found left out (fields of the export)
	// tagOrder is each tag's own place in Heimdall's tag bar (the database has it; the export doesn't).
	tagOrder map[string]int
	// tagColour is each tag's own colour, kept as its folder's colour (the database has it).
	tagColour map[string]string
	// hiddenTags are tags Heimdall didn't show on its home dashboard or tag list ("pinned" off; the
	// database has it).
	hiddenTags []string
}

// buildHeimdall lays the apps out as Heimdall shows them and returns the HOPS dashboard and notes.
func buildHeimdall(apps []heimdallApp, src heimdallSource) ([]byte, []Note, error) {
	// Every text cut to HOPS's limits first, before anything uses or copies it (budget.go), for the
	// export and the database alike; and the bytes made counted as each tile is placed.
	caps := &importFields{}
	for i := range apps {
		a := &apps[i]
		a.title = caps.name(a.title, atTile)
		a.url = caps.url(a.url, a.title)
		a.icon = caps.icon(a.icon, a.title, atTile)
		a.colour = caps.short(a.colour, a.title, atTile)
		a.appID = caps.short(a.appID, a.title, atTile)
		a.appDescription = caps.desc(a.appDescription, a.title, atTile)
		a.plainDescription = caps.desc(a.plainDescription, a.title, atTile)
		if len(a.tags) <= MaxImportTagsPerApp*4 { // more is refused just below
			for k := range a.tags {
				a.tags[k] = caps.name(a.tags[k], atFolder) // a tag is a folder
			}
		}
	}
	budget := &importBudget{}
	sort.SliceStable(apps, func(i, j int) bool { return apps[i].order < apps[j].order })
	// An app with no address a tile can open is left out on its own and listed (Task 151).
	unusable := &unopenable{}
	kept := apps[:0:0]
	hasTags := false
	for _, a := range apps {
		if unusable.keep(a.title, a.url) {
			a.url = strings.TrimSpace(a.url)
			kept = append(kept, a)
			hasTags = hasTags || len(a.tags) > 0
		}
	}
	apps = kept

	const home, unpinned = "Home", "Not pinned in Heimdall"
	byFolder := map[string][]int{}
	var tagOrder []string
	hasHome, hasUnpinned := false, false
	// Counted before anything is copied: each app is a tile in every one of its folders, so the
	// tiles and folders are checked against the import's caps as they are counted (review C1).
	placements, distinctTags := 0, map[string]bool{}
	for i, a := range apps {
		if len(a.tags) > MaxImportTagsPerApp*4 {
			return nil, nil, tooBig(TooBigHeimdall, "the app %s is in %d tags (HOPS takes at most %d tags for one app)", plainerr.Quoted(snippet(a.title)), len(a.tags), MaxImportTagsPerApp)
		}
		var tags []string
		seen := map[string]bool{}
		for _, t := range a.tags {
			if t = strings.TrimSpace(t); t != "" && !seen[t] {
				seen[t] = true
				tags = append(tags, t)
			}
		}
		if len(tags) > MaxImportTagsPerApp {
			return nil, nil, tooBig(TooBigHeimdall, "the app %s is in %d tags (HOPS takes at most %d tags for one app)", plainerr.Quoted(snippet(a.title)), len(tags), MaxImportTagsPerApp)
		}
		placements += max(len(tags), 1)
		if len(tags) > 0 && a.pinned && a.onHome {
			placements++
		}
		for _, t := range tags {
			distinctTags[t] = true
		}
		if err := placementsProblem(placements, len(distinctTags)+2); err != nil {
			return nil, nil, err
		}
		// An app on the home dashboard and in tags shows in each, as Heimdall shows it.
		if len(tags) > 0 && a.pinned && a.onHome {
			hasHome = true
			byFolder["\x00home"] = append(byFolder["\x00home"], i)
		}
		switch {
		case len(tags) > 0:
			for _, t := range tags {
				if _, ok := byFolder[t]; !ok {
					tagOrder = append(tagOrder, t)
				}
				byFolder[t] = append(byFolder[t], i)
			}
		case a.pinned:
			hasHome = true
			byFolder["\x00home"] = append(byFolder["\x00home"], i)
		default:
			hasUnpinned = true
			byFolder["\x00unpinned"] = append(byFolder["\x00unpinned"], i)
		}
	}
	// Tag folders in the tags' own order when the file has it, else where each tag's first app is.
	if src.tagOrder != nil {
		sort.SliceStable(tagOrder, func(i, j int) bool { return src.tagOrder[tagOrder[i]] < src.tagOrder[tagOrder[j]] })
	}
	type folder struct{ key, name string }
	var folders []folder
	if hasHome {
		folders = append(folders, folder{"\x00home", home})
	}
	for _, t := range tagOrder {
		name := t
		if (t == home && hasHome) || (t == unpinned && hasUnpinned) {
			name = t + " (tag)" // never two folders of one name
		}
		folders = append(folders, folder{t, name})
	}
	if hasUnpinned {
		folders = append(folders, folder{"\x00unpinned", unpinned})
	}

	// Each app's tile, made once (the same tile in each of its folders).
	var uploaded, noIcon, secondDescriptions, enhanced []string
	// The colours HOPS can't read, from the export and the database alike (the one rule, importColour).
	colours := newLeftOut("app", nil, cantReadColours("colour"))
	tiles := make([]models.Entry, len(apps))
	for i, a := range apps {
		description := a.appDescription
		if description == "" {
			description = a.plainDescription
		} else if a.plainDescription != "" {
			secondDescriptions = append(secondDescriptions, a.title)
		}
		if a.enhanced {
			enhanced = append(enhanced, a.title)
		}
		icon, iconURL := genericIcon, ""
		cat, inCatalogue := heimdallCatalogue(a.appID)
		switch {
		case strings.HasPrefix(a.icon, "icons/"):
			uploaded = append(uploaded, a.title)
		default:
			for _, n := range []string{a.icon, cat.icon, cat.name, a.title} {
				if n == "" {
					continue
				}
				if u := dashboardIconFor(n); u != "" {
					icon, iconURL = "", u
					break
				}
			}
			// A catalogue app with no built-in icon is listed; a plain link with none is expected.
			if iconURL == "" && (inCatalogue || a.icon != "") {
				noIcon = append(noIcon, a.title)
			}
		}
		color, _ := importColour(a.colour)
		colours.check(map[string]any{"colour": a.colour}, a.title) // one it can't read is listed
		tiles[i] = models.Entry{
			Name: a.title, Description: description, URL: a.url, Icon: icon, IconURL: iconURL,
			Color: color, OpenMode: "newtab", Size: "medium", StatusCheck: statusOff(),
		}
	}

	// Each tag's colour by its folder's key (the tag's name, cut as the apps' tags were), by the
	// tiles' one rule (importColour); one HOPS can't read is kept aside to be listed with its folder.
	tagColours, tagColourUnread := map[string]string{}, map[string]string{}
	for t, c := range src.tagColour {
		k, _ := capRunes(strings.TrimSpace(t), MaxImportNameRunes)
		if n, ok := importColour(c); !ok {
			tagColourUnread[k] = c
		} else if n != "" {
			tagColours[k] = n
		}
	}
	// The folders whose tag had a colour HOPS can't read (only a tag that is a folder here: one with
	// no apps, or only apps left out, made none, so nothing about it is lost).
	folderColours := newLeftOut("folder", nil, leftKind{label: "colours HOPS can't read", keys: []string{"colour"}, advice: folderColourAdvice})
	dashboard := models.Dashboard{ID: "heimdall", Name: "Heimdall", Path: "/heimdall", Tabs: make([]models.Tab, 0)}
	tab := models.Tab{ID: "main", Name: "Main", Groups: make([]models.Group, 0)}
	for fi, f := range folders {
		g := models.Group{ID: fmt.Sprintf("group-%d", fi), Name: f.name, Order: fi, Entries: make([]models.Entry, 0)}
		// A tag's own colour is its folder's colour (a tag folder's key is the tag's name).
		if c, ok := tagColours[f.key]; ok {
			g.Color = c
		} else if c, ok := tagColourUnread[f.key]; ok && len(byFolder[f.key]) > 0 {
			folderColours.check(map[string]any{"colour": c}, f.name)
		}
		if err := budget.folder(g); err != nil {
			return nil, nil, err
		}
		for _, i := range byFolder[f.key] {
			e := tiles[i]
			e.ID = fmt.Sprintf("entry-%d-%d", fi, len(g.Entries))
			e.Order = len(g.Entries)
			// Charged before it is placed: a big app in many tags is refused as it goes.
			if err := budget.tile(e); err != nil {
				return nil, nil, err
			}
			g.Entries = append(g.Entries, e)
		}
		tab.Groups = append(tab.Groups, g)
	}
	dashboard.Tabs = append(dashboard.Tabs, tab)

	notes := caps.notes()
	if len(enhanced) > 0 {
		notes = append(notes, nothingNote(fmt.Sprintf("Not brought in: enhanced app settings on %s: %s. These are Heimdall's live information and can hold API keys, so HOPS never reads them.", countNoun(len(enhanced), "app"), noteList(enhanced))))
	}
	// Each app is a tile: what it shows now and the clicks, by how many (store.IconsNow; review 3.6c list r15, R15-2).
	if len(uploaded) > 0 {
		where := "the file isn't in Heimdall's export"
		if !src.export {
			where = "the file is in Heimdall's icons folder, not in its database"
		}
		what := "icons uploaded to Heimdall for %s"
		if len(uploaded) == 1 {
			what = "the icon uploaded to Heimdall for %s"
		}
		notes = append(notes, checkNote(fmt.Sprintf("Not brought in: "+what+", because %s: %s. %s", countNoun(len(uploaded), "app"), where, noteList(uploaded), store.IconsNow(len(uploaded), 0, 0, true))))
	}
	if len(noIcon) > 0 {
		what := "icons for %s, because HOPS has no built-in icon for them"
		if len(noIcon) == 1 {
			what = "the icon for %s, because HOPS has no built-in icon for it"
		}
		notes = append(notes, checkNote(fmt.Sprintf("Not brought in: "+what+": %s. %s", countNoun(len(noIcon), "app"), noteList(noIcon), store.IconsNow(len(noIcon), 0, 0, true))))
	}
	if len(secondDescriptions) > 0 {
		// The tile dialog's Description (EntryEditModal; review 3.6c list r15, R15-1).
		notes = append(notes, checkNote(fmt.Sprintf("Not brought in: descriptions on %s, because each also had an app description, which HOPS used: %s. To use the other one instead: %s, and change Description.", countNoun(len(secondDescriptions), "app"), noteList(secondDescriptions), tilePencil)))
	}
	notes = append(notes, colours.notes()...)
	notes = append(notes, folderColours.notes()...)
	notes = append(notes, unusable.notes("app")...)
	if src.export && hasTags {
		notes = append(notes, checkNote("A Heimdall export doesn't say which apps were also on Heimdall's home dashboard, so an app in a tag is only in its tag's folder (Home has only the apps with no tag). To bring that in too, import Heimdall's database, app.sqlite, instead."))
	}
	// A hidden tag is listed only when it is a folder here: one whose apps were all left out made none.
	var hidden []string
	for _, t := range src.hiddenTags {
		if k, _ := capRunes(strings.TrimSpace(t), MaxImportNameRunes); len(byFolder[k]) > 0 {
			hidden = append(hidden, t)
		}
	}
	if len(hidden) > 0 {
		were := "1 tag wasn't"
		if len(hidden) > 1 {
			were = counted.Text(len(hidden)) + " tags weren't"
		}
		notes = append(notes, checkNote(fmt.Sprintf("Not brought in: that %s shown on Heimdall's home dashboard or tag list: %s. HOPS shows each tag's folder like any other. To hide one, delete the folder in edit mode, or close it so it starts closed.", were, noteList(hidden))))
	}
	notes = append(notes, src.notes...)
	if tileCount(dashboard) == 0 && len(unusable.items) > 0 {
		what := "database"
		if src.export {
			what = "export"
		}
		return nil, nil, noneOpenable("Heimdall "+what, "app", unusable)
	}
	if tileCount(dashboard) == 0 {
		what := "database"
		if src.export {
			what = "export"
		}
		return nil, nil, &FormatError{ProblemEmpty, fmt.Sprintf("HOPS read this Heimdall %s, but it is empty: it has no apps in it, so there is nothing to import.", what)}
	}
	if err := budget.notes(notes); err != nil {
		return nil, nil, err
	}
	out, err := json.Marshal(map[string]interface{}{"dashboards": []models.Dashboard{dashboard}})
	return out, notes, err
}

// heimdallExportItem is one app in a Heimdall export (Heimdall's /api/item list).
type heimdallExportItem struct {
	Title          string          `json:"title"`
	Colour         string          `json:"colour"`
	URL            string          `json:"url"`
	Description    *string         `json:"description"`
	AppID          string          `json:"appid"`
	AppDescription *string         `json:"appdescription"`
	Pinned         json.RawMessage `json:"pinned"`
	PinnedOrder    json.RawMessage `json:"pinned_order"`
	Order          json.RawMessage `json:"order"`
	Tags           []string        `json:"tags"`
	Icon           string          `json:"icon"`
}

// rawInt reads a JSON number, string number or bool as an int (0 when it is none of these).
func rawInt(r json.RawMessage) int {
	var v any
	if json.Unmarshal(r, &v) != nil {
		return 0
	}
	switch x := v.(type) {
	case float64:
		return int(x)
	case bool:
		if x {
			return 1
		}
	case string:
		var n int
		if _, err := fmt.Sscanf(strings.TrimSpace(x), "%d", &n); err == nil {
			return n
		}
	}
	return 0
}

// ConvertFromHeimdall converts a Heimdall export (GET /api/item) to HOPS format.
func ConvertFromHeimdall(jsonData []byte) ([]byte, []Note, error) {
	if err := CheckImportLimits(jsonData); err != nil {
		return nil, nil, err
	}
	var items []heimdallExportItem
	if err := json.Unmarshal(jsonData, &items); err != nil {
		return nil, nil, fmt.Errorf("failed to parse Heimdall config: %w", err)
	}
	// The same file as plain maps, to list what isn't brought in.
	var raw []map[string]any
	if err := json.Unmarshal(jsonData, &raw); err != nil {
		return nil, nil, fmt.Errorf("failed to parse Heimdall config: %w", err)
	}
	// Heimdall's own bookkeeping (ids, order, timestamps, which app it is) holds nothing to bring
	// in; the enhanced settings are their own line (buildHeimdall).
	fields := newLeftOut("app", []string{"title", "colour", "url", "description", "appdescription", "tags", "icon",
		"pinned", "id", "appid", "class", "type", "order", "pinned_order", "user_id", "created_at", "updated_at", "deleted_at", "role"},
	)
	apps := make([]heimdallApp, 0, len(items))
	for i, it := range items {
		if i < len(raw) {
			fields.check(raw[i], it.Title)
		}
		a := heimdallApp{title: it.Title, colour: it.Colour, url: it.URL, appID: it.AppID, tags: it.Tags, icon: strings.TrimSpace(it.Icon)}
		if it.AppDescription != nil {
			a.appDescription = strings.TrimSpace(*it.AppDescription)
		}
		// The description is an enhanced app's settings (JSON, with API keys): never imported.
		if it.Description != nil {
			if d := strings.TrimSpace(*it.Description); strings.HasPrefix(d, "{") {
				a.enhanced = true
			} else {
				a.plainDescription = d
			}
		}
		// pinned is 1/0 (or true/false); absent is pinned (an old export without it).
		a.pinned = len(it.Pinned) == 0 || string(it.Pinned) == "null" || rawInt(it.Pinned) != 0
		a.order = i
		if len(it.PinnedOrder) > 0 {
			a.order = rawInt(it.PinnedOrder)
		} else if len(it.Order) > 0 {
			a.order = rawInt(it.Order)
		}
		apps = append(apps, a)
	}
	notes := fields.notes()
	if !slices.ContainsFunc(raw, func(app map[string]any) bool { _, has := app["tags"]; return has }) {
		notes = append(notes, checkNote("This Heimdall export doesn't say which tags its apps are in or which are pinned, so there are no folders for them. "+
			"To bring those in, import Heimdall's database, app.sqlite, instead: stop Heimdall and copy the file from its www folder "+
			"(/config/www/app.sqlite in its Docker image)."))
	}
	return buildHeimdall(apps, heimdallSource{export: true, notes: notes})
}
