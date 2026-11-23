package converters

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
	"github.com/weaversgrainthorpe/HOPS/internal/models"
	"gopkg.in/yaml.v3"
)

// Each ConvertFrom* returns the HOPS v2-shaped config (the import brings it to v3) and notes:
// one line per kind of thing in the file that could not be carried over, naming the tiles or
// sections, so an import never loses anything silently.

// genericIcon is the placeholder for a tile with no usable icon; the import's icon matching
// replaces it with one matched by the tile's name where it can.
const genericIcon = "mdi:application"

// GenericIcon is that placeholder, for the import's counts.
const GenericIcon = genericIcon

// HomerConfig represents Homer dashboard config structure
type HomerConfig struct {
	Title    string         `yaml:"title"`
	Subtitle string         `yaml:"subtitle"`
	Logo     string         `yaml:"logo"`
	Services []HomerService `yaml:"services"`
	Links    []HomerLink    `yaml:"links"`
	Message  *HomerMessage  `yaml:"message"`
}

// HomerLink is one of Homer's header links.
type HomerLink struct {
	Name   string `yaml:"name"`
	Icon   string `yaml:"icon"`
	URL    string `yaml:"url"`
	Target string `yaml:"target"`
}

// HomerMessage is Homer's message box: a title and HTML content, or content fetched from url.
type HomerMessage struct {
	Title   string `yaml:"title"`
	Content string `yaml:"content"`
	URL     string `yaml:"url"`
}

type HomerService struct {
	Name  string      `yaml:"name"`
	Icon  string      `yaml:"icon"`
	Items []HomerItem `yaml:"items"`
}

type HomerItem struct {
	Name     string `yaml:"name"`
	Logo     string `yaml:"logo"`
	Icon     string `yaml:"icon"`
	Subtitle string `yaml:"subtitle"`
	Tag      string `yaml:"tag"`
	URL      string `yaml:"url"`
	Target   string `yaml:"target"`
}

// DashyConfig represents Dashy dashboard config structure
type DashyConfig struct {
	PageInfo PageInfo       `yaml:"pageInfo"`
	Pages    []DashyPage    `yaml:"pages"`
	Sections []DashySection `yaml:"sections"`
}

type DashyPage struct {
	Name string `yaml:"name"`
	Path string `yaml:"path"`
}

type PageInfo struct {
	Title       string `yaml:"title"`
	Description string `yaml:"description"`
	Logo        string `yaml:"logo"`
	NavLinks    []struct {
		Title  string `yaml:"title"`
		Path   string `yaml:"path"`
		Target string `yaml:"target"`
	} `yaml:"navLinks"`
}

type DashySection struct {
	Name        string        `yaml:"name"`
	Icon        string        `yaml:"icon"`
	DisplayData interface{}   `yaml:"displayData"`
	Items       []DashyItem   `yaml:"items"`
	Widgets     []interface{} `yaml:"widgets"`
}

type DashyItem struct {
	Title       string      `yaml:"title"`
	Description string      `yaml:"description"`
	Icon        string      `yaml:"icon"`
	URL         string      `yaml:"url"`
	Target      string      `yaml:"target"`
	Tags        []string    `yaml:"tags"`
	SubItems    []DashyItem `yaml:"subItems"`
}

// convertIcon turns another dashboard's icon reference into HOPS's (icon, iconURL); usable is
// false when the reference can't be drawn by HOPS (emoji, "favicon", an image path on the old
// dashboard's own server, an icon set HOPS doesn't ship) and the generic icon stands in. Font
// Awesome is read before this, by iconTally (fa.go).
func convertIcon(ref string) (icon, iconURL string, usable bool) {
	ref = strings.TrimSpace(ref)
	switch {
	case ref == "":
		return genericIcon, "", true
	case strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://"):
		return "", ref, true
	case strings.HasPrefix(ref, "mdi:"), strings.HasPrefix(ref, "simple-icons:"):
		return ref, "", true
	case strings.HasPrefix(ref, "si:"):
		return "simple-icons:" + strings.TrimPrefix(ref, "si:"), "", true
	case strings.HasPrefix(ref, "mdi-"):
		return "mdi:" + strings.TrimPrefix(ref, "mdi-"), "", true
	case strings.HasPrefix(ref, "si-"):
		return "simple-icons:" + strings.TrimPrefix(ref, "si-"), "", true
	case strings.HasPrefix(ref, "hl-"):
		// Dashy's homelab icons are the dashboard-icons set HOPS packages.
		name := strings.ToLower(strings.TrimPrefix(ref, "hl-"))
		if _, err := fs.Stat(assets.DashboardIcons, "dashboard-icons/"+name+".svg"); err == nil {
			return "", "/api/icons/dashboard/" + name + ".svg", true
		}
	}
	return genericIcon, "", false
}

// noteList is "a, b and 3 more" for a note.
func noteList(names []string) string {
	const max = 8
	if len(names) <= max {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:max], ", "), len(names)-max)
}

// iconNote lists the tiles and folders whose icon HOPS can't draw.
func iconNote(lostTiles, lostFolders []string) []string {
	if len(lostTiles) == 0 && len(lostFolders) == 0 {
		return nil
	}
	var whats []string
	names := noteList(lostTiles)
	advice := iconAdvice
	if len(lostTiles) > 0 {
		whats = append(whats, countNoun(len(lostTiles), "tile"))
	}
	if len(lostFolders) > 0 {
		whats = append(whats, countNoun(len(lostFolders), "folder"))
		advice = folderIconAdvice
		if names != "" {
			names += "; folders: " + noteList(lostFolders)
		} else {
			names = noteList(lostFolders)
		}
	}
	return []string{fmt.Sprintf("Not brought in: icons for %s, because HOPS can't draw them (emoji, \"favicon\", or an icon stored on the old dashboard's own server): %s. %s", joinAnd(whats), names, advice)}
}

// folderIconAdvice ends a note about icons that names folders: a folder lost its icon has none.
const folderIconAdvice = "Each tile got the generic icon, or one matched by its name when Auto-match icons is ticked, and each folder has no icon; to choose one, open the tile's or folder's dialog in edit mode and use Icon."

// tagsAdvice ends a note that lists tags: HOPS makes no folders for them, but one can by hand.
const tagsAdvice = "HOPS has no tags: to keep a tag's tiles together, make a folder for each tag in edit mode and move its tiles into it."

// themeAdvice ends a note that lists another dashboard's theme.
const themeAdvice = "To choose a HOPS theme, click Theme settings in the top bar."

// statusAdvice ends a note that lists another dashboard's status checks.
const statusAdvice = "Imported tiles start with status checks Off: to turn one on, open the tile's dialog in edit mode and use Status check."

// colourAdvice ends a note that lists tile colours.
const colourAdvice = "To set one, open the tile's dialog in edit mode and use Colour."

// statusOff is an imported tile's status-check setting: {"enabled": false}.
// Imported tiles arrive Off; the user turns checks On per tile.
func statusOff() *models.StatusCheck {
	off := false
	return &models.StatusCheck{Enabled: &off}
}

// ConvertFromHomer converts Homer config to HOPS format
func ConvertFromHomer(yamlData []byte) ([]byte, []string, error) {
	if err := CheckImportLimits(yamlData); err != nil {
		return nil, nil, err
	}
	var homer HomerConfig
	if err := yaml.Unmarshal(yamlData, &homer); err != nil {
		return nil, nil, fmt.Errorf("failed to parse Homer config: %w", err)
	}
	// The same file as plain maps, to list what isn't brought in.
	var raw map[string]any
	if err := yaml.Unmarshal(yamlData, &raw); err != nil {
		return nil, nil, fmt.Errorf("failed to parse Homer config: %w", err)
	}
	rawServices := asList(raw["services"])
	tiles := newLeftOut("tile", []string{"name", "logo", "icon", "subtitle", "url", "target"},
		leftKind{label: "tags", keys: []string{"tag", "tagstyle"}, advice: tagsAdvice},
		// A smart card's own settings (where it reads from, its key) are part of the card.
		leftKind{label: "smart cards (Homer's live information; here they are plain links)",
			keys: []string{"type", "endpoint", "apikey", "useCredentials", "headers", "updateIntervalMs"}},
		leftKind{label: "search keywords", keys: []string{"keywords"}},
		leftKind{label: "background colours", keys: []string{"background"}, advice: colourAdvice},
	)
	folders := newLeftOut("folder", []string{"name", "items", "icon", "logo"})
	var otherTargets []string
	icons := &iconTally{}

	name := strings.TrimSpace(homer.Title)
	if name == "" {
		name = "Homer Import"
	}
	dashboard := models.Dashboard{ID: "home", Name: name, Path: "/home", Tabs: make([]models.Tab, 0)}
	tab := models.Tab{ID: "main", Name: "Main", Groups: make([]models.Group, 0)}

	// The top of the tab: the message (with the subtitle as its first line) as a note, then the
	// header links as a "Links" folder. HOPS dashboards have no description, so the subtitle goes
	// in the note; with no message it is a note of its own.
	var messageNotes []string
	if g, more := homerMessage(homer, raw); g != nil {
		tab.Groups = append(tab.Groups, *g)
		messageNotes = more
	} else {
		messageNotes = more
	}
	var links []headerLink
	for _, l := range homer.Links {
		links = append(links, headerLink{name: l.Name, url: l.URL, icon: l.Icon, target: l.Target})
	}
	linkGroup, linksLeft := linksFolder(links, icons, func(target string) string {
		return homerOpenMode("", target, nil)
	})
	if linkGroup != nil {
		tab.Groups = append(tab.Groups, *linkGroup)
	}

	for i, service := range homer.Services {
		gname := strings.TrimSpace(service.Name)
		if gname == "" {
			gname = "Services" // Homer allows a group with only items
		}
		group := models.Group{ID: fmt.Sprintf("group-%d", i), Name: gname, Order: len(tab.Groups), Entries: make([]models.Entry, 0)}
		var rawItems []any
		var gLogo string
		if i < len(rawServices) {
			rs := asMap(rawServices[i])
			folders.check(rs, gname)
			rawItems = asList(rs["items"])
			gLogo = asString(rs["logo"])
		}
		// A group's logo first, then its icon, as Homer shows them.
		group.Icon, group.IconURL = icons.folder(gname, gLogo, service.Icon)
		for j, item := range service.Items {
			if j < len(rawItems) {
				tiles.check(asMap(rawItems[j]), item.Name)
			}
			// Homer shows the logo when there is one, else the icon.
			icon, iconURL := icons.tile(item.Name, item.Logo, item.Icon)
			openMode := homerOpenMode(item.Name, item.Target, &otherTargets)
			group.Entries = append(group.Entries, models.Entry{
				ID: fmt.Sprintf("entry-%d-%d", i, j), Name: item.Name, Description: item.Subtitle,
				URL: item.URL, Icon: icon, IconURL: iconURL, OpenMode: openMode, Size: "medium", Order: j,
				StatusCheck: statusOff(),
			})
		}
		tab.Groups = append(tab.Groups, group)
	}
	dashboard.Tabs = append(dashboard.Tabs, tab)

	notes := icons.notes()
	if len(otherTargets) > 0 {
		notes = append(notes, fmt.Sprintf("These tiles opened another way in Homer and now open in a new tab: %s.", noteList(otherTargets)))
	}
	notes = append(notes, messageNotes...)
	notes = append(notes, linksNote("Homer's", linksLeft)...)
	notes = append(notes, tiles.notes()...)
	notes = append(notes, folders.notes()...)
	page := pageLeftOut("Homer's", raw, []string{"title", "services", "links", "message", "subtitle"}, []pageKind{
		{key: "theme", label: "theme and colours"},
		{key: "colors", label: "theme and colours"},
		{key: "stylesheet", label: "theme and colours"},
		{key: "footer", label: "footer"},
		{key: "logo", label: logoLabel(homer.Logo)},
		{key: "icon", label: logoLabel(homer.Logo)},
		{key: "columns", label: "number of columns"},
	})
	if raw["theme"] != nil || raw["colors"] != nil || raw["stylesheet"] != nil {
		page = withAdvice(page, themeAdvice)
	}
	notes = append(notes, page...)
	out, err := json.Marshal(map[string]interface{}{"dashboards": []models.Dashboard{dashboard}})
	return out, notes, err
}

// homerOpenMode is how a tile opens, from a Homer target; another kind of target is listed (when
// others is given) and opens in a new tab.
func homerOpenMode(name, target string, others *[]string) string {
	switch target {
	case "", "_blank":
		return "newtab"
	case "_self":
		return "sametab"
	}
	if others != nil { // _parent, _top, a named window
		*others = append(*others, fmt.Sprintf("%s (%s)", name, target))
	}
	return "newtab"
}

// logoLabel names another dashboard's logo in the "Not brought in" line, with why.
func logoLabel(logo string) string {
	logo = strings.TrimSpace(logo)
	if strings.HasPrefix(logo, "http://") || strings.HasPrefix(logo, "https://") {
		return "logo (a HOPS dashboard has no logo; a tab, folder or tile can have an icon)"
	}
	return "logo (a file on the old dashboard's own server, which HOPS can't fetch)"
}

// homerMessage is the folder holding Homer's message as a note (its title the heading, its HTML
// content as plain text), with the subtitle as the note's first line; with no message, a note of the
// subtitle alone; nil when there is neither. The lines are what of the message isn't brought in.
func homerMessage(homer HomerConfig, raw map[string]any) (*models.Group, []string) {
	var notes []string
	subtitle := strings.TrimSpace(homer.Subtitle)
	m := homer.Message
	var heading, body string
	folder := "Message"
	if m != nil {
		heading = strings.TrimSpace(m.Title)
		body = htmlToText(m.Content)
		if u := strings.TrimSpace(m.URL); u != "" {
			notes = append(notes, "Not brought in: Homer's message from an address (Homer read it from that address each time; a HOPS note holds its own text).")
		}
		// Its look and how it updated (style, icon, refreshInterval, mapping) belong to Homer's box.
		var look []string
		for _, k := range sortedKeys(asMap(raw["message"])) {
			switch k {
			case "title", "content", "url":
			default:
				look = append(look, fmt.Sprintf("%q", k))
			}
		}
		if len(look) > 0 {
			notes = append(notes, fmt.Sprintf("Not brought in: Homer's message settings %s (a HOPS note has its own look).", strings.Join(look, ", ")))
		}
	}
	if heading == "" && body == "" {
		if subtitle == "" {
			return nil, notes
		}
		heading, folder = subtitle, "Subtitle"
	} else {
		if subtitle != "" {
			body = strings.TrimSpace(subtitle + "\n" + body)
		}
		if heading == "" {
			heading = "Message"
		}
	}
	body, cut := capNote(body)
	if cut {
		notes = append(notes, fmt.Sprintf("Homer's message was longer than a HOPS note holds (%d characters): the note has its start.", MaxNoteRunes))
	}
	g := &models.Group{ID: "group-message", Name: folder, Entries: []models.Entry{noteTile("entry-message", heading, body)}}
	return g, notes
}

// dashyAppSettings names Dashy's app settings (appConfig) in plain words; any other is named as
// it is in the file.
var dashyAppSettings = map[string]string{
	"theme": "theme", "statusCheck": "status checks for every tile", "layout": "layout", "iconSize": "icon size",
	"language": "language", "auth": "sign-in", "hideComponents": "hidden parts of the page", "customCss": "custom styles",
	"cssThemes": "extra themes", "colorPalette": "colours", "defaultOpeningMethod": "how tiles open",
	"statusCheckInterval": "how often status checks run", "webSearch": "web search", "backgroundImg": "background",
}

// dashyAppNames is Dashy's app settings, in plain words where known.
func dashyAppNames(v any) []string {
	var known, unknown []string
	for _, k := range keysOf(v) {
		if w, ok := dashyAppSettings[k]; ok {
			known = append(known, w)
		} else {
			unknown = append(unknown, fmt.Sprintf("%q", k))
		}
	}
	return append(known, unknown...)
}

// dashyOpenMode is how a tile opens, from a Dashy target; another kind of target is listed (when
// others is given) and opens in a new tab.
func dashyOpenMode(name, target string, others *[]string) string {
	switch target {
	case "", "newtab":
		return "newtab"
	case "sametab":
		return "sametab"
	}
	if others != nil { // modal, workspace, clipboard, top, parent
		*others = append(*others, fmt.Sprintf("%s (%s)", name, target))
	}
	return "newtab"
}

// dashyTile converts one Dashy item (or sub-item) to a tile.
func dashyTile(item DashyItem, id string, order int, icons *iconTally, otherTargets *[]string) models.Entry {
	icon, iconURL := icons.tile(item.Title, item.Icon)
	openMode := dashyOpenMode(item.Title, item.Target, otherTargets)
	return models.Entry{
		ID: id, Name: item.Title, Description: item.Description,
		URL: item.URL, Icon: icon, IconURL: iconURL, OpenMode: openMode, Size: "medium", Order: order,
		StatusCheck: statusOff(),
	}
}

// ConvertFromDashy converts Dashy config to HOPS format
func ConvertFromDashy(yamlData []byte) ([]byte, []string, error) {
	if err := CheckImportLimits(yamlData); err != nil {
		return nil, nil, err
	}
	var dashy DashyConfig
	if err := yaml.Unmarshal(yamlData, &dashy); err != nil {
		return nil, nil, fmt.Errorf("failed to parse Dashy config: %w", err)
	}
	// The same file as plain maps, to list what isn't brought in.
	var raw map[string]any
	if err := yaml.Unmarshal(yamlData, &raw); err != nil {
		return nil, nil, fmt.Errorf("failed to parse Dashy config: %w", err)
	}
	rawSections := asList(raw["sections"])
	// Dashy writes an id on items and sections it saves: nothing to bring in. Sub-items become a
	// folder of their own (below).
	tiles := newLeftOut("tile", []string{"title", "description", "icon", "url", "target", "id", "subItems"},
		leftKind{label: "tags", keys: []string{"tags"}, advice: tagsAdvice},
		leftKind{label: "status checks", keys: []string{"statusCheck", "statusCheckUrl", "statusCheckHeaders", "statusCheckAllowInsecure", "statusCheckAcceptCodes", "statusCheckMaxRedirects"}, present: truthy, advice: statusAdvice},
		leftKind{label: "colours", keys: []string{"color", "backgroundColor"}, advice: colourAdvice},
		leftKind{label: "keyboard shortcuts", keys: []string{"hotkey"}},
	)
	folders := newLeftOut("folder", []string{"name", "items", "widgets", "icon", "id"},
		// displayData.collapsed is brought in (the folder starts closed); the rest isn't.
		leftKind{label: "display settings", keys: []string{"displayData"}, present: func(v any) bool {
			for _, k := range keysOf(v) {
				if k != "collapsed" {
					return true
				}
			}
			return false
		}},
	)

	name := strings.TrimSpace(dashy.PageInfo.Title)
	if name == "" {
		name = "Dashy Import"
	}
	dashboard := models.Dashboard{ID: "home", Name: name, Path: "/home", Tabs: make([]models.Tab, 0)}
	tab := models.Tab{ID: "main", Name: "Main", Groups: make([]models.Group, 0)}

	var otherTargets, widgetSections, nestedSubs []string
	icons := &iconTally{}

	// The header links first, as a "Links" folder at the top of the tab.
	var links []headerLink
	for _, l := range dashy.PageInfo.NavLinks {
		links = append(links, headerLink{name: l.Title, url: l.Path, target: l.Target})
	}
	linkGroup, linksLeft := linksFolder(links, icons, func(target string) string {
		return dashyOpenMode("", target, nil)
	})
	if linkGroup != nil {
		tab.Groups = append(tab.Groups, *linkGroup)
	}
	for i, section := range dashy.Sections {
		if len(section.Widgets) > 0 {
			widgetSections = append(widgetSections, section.Name)
		}
		if len(section.Items) == 0 {
			continue // a widgets-only section: nothing HOPS can show
		}
		group := models.Group{ID: fmt.Sprintf("group-%d", i), Name: section.Name, Entries: make([]models.Entry, 0)}
		var rawItems []any
		if i < len(rawSections) {
			rs := asMap(rawSections[i])
			folders.check(rs, section.Name)
			rawItems = asList(rs["items"])
			if c, _ := asMap(rs["displayData"])["collapsed"].(bool); c {
				group.Collapsed = true
			}
		}
		group.Icon, group.IconURL = icons.folder(section.Name, section.Icon)
		// Grouped links (an item's sub-items) become a folder of their own, after this one.
		var subFolders []models.Group
		for j, item := range section.Items {
			var rawItem map[string]any
			if j < len(rawItems) {
				rawItem = asMap(rawItems[j])
				tiles.check(rawItem, item.Title)
			}
			// An item that is only a group of links (no address of its own) is no tile.
			if strings.TrimSpace(item.URL) != "" || len(item.SubItems) == 0 {
				group.Entries = append(group.Entries, dashyTile(item, fmt.Sprintf("entry-%d-%d", i, j), len(group.Entries), icons, &otherTargets))
			}
			if len(item.SubItems) == 0 {
				continue
			}
			sub := models.Group{ID: fmt.Sprintf("group-%d-%d", i, j), Name: item.Title, Entries: make([]models.Entry, 0)}
			if sub.Name == "" {
				sub.Name = section.Name
			}
			// The item's own icon is its tile's (counted there); the folder shows it too.
			sub.Icon, sub.IconURL = (&iconTally{}).folder(item.Title, item.Icon)
			rawSubs := asList(rawItem["subItems"])
			for k, si := range item.SubItems {
				if k < len(rawSubs) {
					rs := asMap(rawSubs[k])
					if _, deeper := rs["subItems"]; deeper {
						nestedSubs = append(nestedSubs, si.Title)
					}
					tiles.check(rs, si.Title)
				}
				sub.Entries = append(sub.Entries, dashyTile(si, fmt.Sprintf("entry-%d-%d-%d", i, j, k), k, icons, &otherTargets))
			}
			subFolders = append(subFolders, sub)
		}
		tab.Groups = append(tab.Groups, group)
		tab.Groups = append(tab.Groups, subFolders...)
	}
	for gi := range tab.Groups {
		tab.Groups[gi].Order = gi
	}
	dashboard.Tabs = append(dashboard.Tabs, tab)

	notes := icons.notes()
	if len(widgetSections) > 0 {
		notes = append(notes, fmt.Sprintf("Not brought in: Dashy widgets, which HOPS doesn't have, in these sections (a section with only widgets was not imported): %s.", noteList(widgetSections)))
	}
	if len(otherTargets) > 0 {
		notes = append(notes, fmt.Sprintf("These tiles opened another way in Dashy and now open in a new tab: %s.", noteList(otherTargets)))
	}
	if len(nestedSubs) > 0 {
		notes = append(notes, fmt.Sprintf("Not brought in: grouped links inside grouped links on %s: %s.", countNoun(len(nestedSubs), "tile"), noteList(nestedSubs)))
	}
	if len(dashy.Pages) > 0 {
		var pages []string
		for _, p := range dashy.Pages {
			pages = append(pages, p.Name)
		}
		notes = append(notes, fmt.Sprintf("This config links %d other Dashy page(s), which live in their own files; import each of those to bring them in: %s.", len(pages), noteList(pages)))
	}
	notes = append(notes, linksNote("Dashy's", linksLeft)...)
	notes = append(notes, tiles.notes()...)
	notes = append(notes, folders.notes()...)
	// The page-wide settings: the top level, and pageInfo's own fields (named pageInfo.<field>).
	page := map[string]any{}
	for k, v := range raw {
		if k != "pageInfo" {
			page[k] = v
		}
	}
	for k, v := range asMap(raw["pageInfo"]) {
		page["pageInfo."+k] = v
	}
	pageNote := pageLeftOut("Dashy's", page, []string{"sections", "pages", "pageInfo.title", "pageInfo.navLinks"}, []pageKind{
		{key: "appConfig", label: "app settings", names: dashyAppNames},
		{key: "pageInfo.description", label: "page description"},
		{key: "pageInfo.footerText", label: "footer"},
		{key: "pageInfo.logo", label: logoLabel(dashy.PageInfo.Logo)},
	})
	app := asMap(raw["appConfig"])
	if truthy(app["statusCheck"]) {
		pageNote = withAdvice(pageNote, statusAdvice)
	}
	if app["theme"] != nil || app["cssThemes"] != nil || app["colorPalette"] != nil {
		pageNote = withAdvice(pageNote, themeAdvice)
	}
	notes = append(notes, pageNote...)
	out, err := json.Marshal(map[string]interface{}{"dashboards": []models.Dashboard{dashboard}})
	return out, notes, err
}

// HeimdallItem is one app in a Heimdall export (Heimdall's /api/item list).
type HeimdallItem struct {
	Title          string   `json:"title"`
	Colour         string   `json:"colour"`
	URL            string   `json:"url"`
	Description    *string  `json:"description"`
	AppID          string   `json:"appid"`
	AppDescription *string  `json:"appdescription"`
	Tags           []string `json:"tags"`
}

// ConvertFromHeimdall converts a Heimdall export to HOPS format: each tag (Heimdall's
// grouping) becomes a folder, untagged apps go in "Services", and each app keeps its colour.
func ConvertFromHeimdall(jsonData []byte) ([]byte, []string, error) {
	if err := CheckImportLimits(jsonData); err != nil {
		return nil, nil, err
	}
	var items []HeimdallItem
	if err := json.Unmarshal(jsonData, &items); err != nil {
		return nil, nil, fmt.Errorf("failed to parse Heimdall config: %w", err)
	}
	// The same file as plain maps, to list what isn't brought in.
	var raw []map[string]any
	if err := json.Unmarshal(jsonData, &raw); err != nil {
		return nil, nil, fmt.Errorf("failed to parse Heimdall config: %w", err)
	}
	// Heimdall's own bookkeeping (ids, order, timestamps, which app it is) holds nothing to bring
	// in; its icon is listed for every app below.
	apps := newLeftOut("app", []string{"title", "colour", "url", "description", "appdescription", "tags", "icon",
		"id", "appid", "class", "type", "order", "pinned_order", "user_id", "created_at", "updated_at", "deleted_at"},
		leftKind{label: "enhanced app settings (Heimdall's live information, which can hold API keys)", keys: []string{"description"},
			present: func(v any) bool { return strings.HasPrefix(asString(v), "{") }},
		leftKind{label: "Heimdall's \"not pinned\" setting", keys: []string{"pinned"}, present: notPinned, advice: "In HOPS it is a tile like the rest."},
		leftKind{label: "colours HOPS can't read", keys: []string{"colour"},
			present: func(v any) bool { s := asString(v); return s != "" && !strings.HasPrefix(s, "#") }},
	)
	var allApps, secondDescriptions []string

	dashboard := models.Dashboard{ID: "heimdall", Name: "Heimdall Import", Path: "/heimdall", Tabs: make([]models.Tab, 0)}
	tab := models.Tab{ID: "main", Name: "Main", Groups: make([]models.Group, 0)}
	groupIdx := map[string]int{}
	var multiTag []string

	for i, item := range items {
		if i < len(raw) {
			apps.check(raw[i], item.Title)
		}
		allApps = append(allApps, item.Title)
		// The description holds an enhanced app's settings (JSON, with API keys): never imported.
		description := ""
		if item.AppDescription != nil && *item.AppDescription != "" {
			description = *item.AppDescription
			// A plain description as well: only one fits, so the other is listed.
			if item.Description != nil && strings.TrimSpace(*item.Description) != "" && !strings.HasPrefix(strings.TrimSpace(*item.Description), "{") {
				secondDescriptions = append(secondDescriptions, item.Title)
			}
		} else if item.Description != nil && len(*item.Description) > 0 && (*item.Description)[0] != '{' {
			description = *item.Description
		}
		folder := "Services"
		for _, tg := range item.Tags {
			if strings.TrimSpace(tg) != "" {
				folder = strings.TrimSpace(tg)
				break
			}
		}
		if len(item.Tags) > 1 {
			multiTag = append(multiTag, fmt.Sprintf("%s (in %s)", item.Title, folder))
		}
		gi, ok := groupIdx[folder]
		if !ok {
			gi = len(tab.Groups)
			groupIdx[folder] = gi
			tab.Groups = append(tab.Groups, models.Group{ID: fmt.Sprintf("group-%d", gi), Name: folder, Order: gi, Entries: make([]models.Entry, 0)})
		}
		g := &tab.Groups[gi]
		color := ""
		if strings.HasPrefix(item.Colour, "#") {
			color = item.Colour
		}
		g.Entries = append(g.Entries, models.Entry{
			ID: fmt.Sprintf("entry-%d", i), Name: item.Title, Description: description, URL: item.URL,
			Icon: genericIcon, Color: color, OpenMode: "newtab", Size: "medium", Order: len(g.Entries),
			StatusCheck: statusOff(),
		})
	}
	dashboard.Tabs = append(dashboard.Tabs, tab)

	var notes []string
	if len(allApps) > 0 {
		// Heimdall's export names an icon file on Heimdall's own server, which HOPS can't fetch.
		notes = append(notes, fmt.Sprintf("Not brought in: icons for %s, because Heimdall keeps them on its own server: %s. %s", countNoun(len(allApps), "app"), noteList(allApps), iconAdvice))
	}
	if len(multiTag) > 0 {
		notes = append(notes, fmt.Sprintf("Apps with several tags are placed in their first tag's folder only: %s.", noteList(multiTag)))
	}
	if len(secondDescriptions) > 0 {
		notes = append(notes, fmt.Sprintf("Not brought in: descriptions on %s, because each also had an app description, which HOPS used: %s.", countNoun(len(secondDescriptions), "app"), noteList(secondDescriptions)))
	}
	notes = append(notes, apps.notes()...)
	out, err := json.Marshal(map[string]interface{}{"dashboards": []models.Dashboard{dashboard}})
	return out, notes, err
}

// DetectFormat attempts to detect the dashboard format
func DetectFormat(data []byte) (string, error) {
	// Size and depth caps (and YAML alias bombs) are refused before any
	// decode into Go values.
	if err := CheckImportLimits(data); err != nil {
		return "", err
	}
	// A v3 export envelope as JSON (checked first: YAML rejects tab indentation).
	var envMap map[string]interface{}
	if err := json.Unmarshal(data, &envMap); err == nil &&
		envMap["format"] == "hops-export" && isVersion3(envMap["schemaVersion"]) {
		return "hops-v3", nil
	}

	// Try to parse as YAML first (JSON is a subset, so this covers both
	// encodings of a v3 export envelope).
	var yamlMap map[string]interface{}
	if err := yaml.Unmarshal(data, &yamlMap); err == nil {
		// v3 export envelope: {format: hops-export, schemaVersion: 3, config}.
		if yamlMap["format"] == "hops-export" && isVersion3(yamlMap["schemaVersion"]) {
			return "hops-v3", nil
		}
		// Check for Homer-specific fields
		if _, hasServices := yamlMap["services"]; hasServices {
			return "homer", nil
		}

		// Check for Dashy-specific fields
		if _, hasSections := yamlMap["sections"]; hasSections {
			return "dashy", nil
		}
	}

	// Try to parse as JSON object (HOPS format)
	var jsonMap map[string]interface{}
	if err := json.Unmarshal(data, &jsonMap); err == nil {
		// Check for HOPS format
		if _, hasDashboards := jsonMap["dashboards"]; hasDashboards {
			return "hops", nil
		}
	}

	// Try to parse as JSON array (Heimdall format)
	var jsonArray []map[string]interface{}
	if err := json.Unmarshal(data, &jsonArray); err == nil {
		// Check if it looks like Heimdall (has title, url, colour fields)
		if len(jsonArray) > 0 {
			first := jsonArray[0]
			if _, hasTitle := first["title"]; hasTitle {
				if _, hasURL := first["url"]; hasURL {
					return "heimdall", nil
				}
			}
		}
	}

	return "", fmt.Errorf("unknown dashboard format")
}

// isVersion3 reports whether a decoded schemaVersion value is 3 (YAML decodes
// it as int, JSON as float64).
func isVersion3(v interface{}) bool {
	switch n := v.(type) {
	case int:
		return n == 3
	case float64:
		return n == 3
	}
	return false
}
