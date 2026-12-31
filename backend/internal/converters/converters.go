package converters

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/models"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Each ConvertFrom* returns the HOPS v2-shaped config (the import brings it to v3) and notes:
// one line per kind of thing in the file that could not be carried over, naming the tiles or
// sections, so an import never loses anything silently.

// Note is one line of what an import couldn't bring in as it was. Each says how much it matters and what to do next,
// or ends "Nothing to do." (review 3.6c list r15, R15-1; R29 5–7). NothingToDo is set where the note is worded
// (nothingNote), never read back from its words: the import lists such a note under Nothing to do, any other under
// Check these.
type Note struct {
	Text        string
	NothingToDo bool
}

// nothingToDo ends a note that needs nothing from the admin.
const nothingToDo = "Nothing to do."

// checkNote is a note that asks something of the admin (it says what to do).
func checkNote(text string) Note { return Note{Text: text} }

// nothingNote is a note that needs nothing from the admin: its words end "Nothing to do." and it is flagged so.
func nothingNote(text string) Note { return Note{Text: text + " " + nothingToDo, NothingToDo: true} }

// genericIcon is the placeholder for a tile with no usable icon; the import's icon matching
// replaces it with one matched by the tile's name where it can.
const genericIcon = "mdi:application"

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
	// Background is the tile's colour (Homer's background, any colour a web page can draw): kept when it is one a
	// save takes (importColour), else listed.
	Background string `yaml:"background"`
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
	// StatusCheck: Dashy's own switch for the tile (nil when the file doesn't say; appConfig's then stands).
	StatusCheck any `yaml:"statusCheck"`
	// BackgroundColor is the tile's colour: kept when it is one a save takes (importColour), else listed. Dashy's
	// color is the tile's text colour, which HOPS doesn't have (listed).
	BackgroundColor string `yaml:"backgroundColor"`
}

// convertIcon turns another dashboard's icon reference into HOPS's (icon, iconURL); usable is
// false when the reference can't be drawn by HOPS (emoji, "favicon", an image path on the old
// dashboard's own server, an icon set HOPS doesn't ship) and the plain icon stands in. Font
// Awesome is read before this, by iconTally (fa.go).
func convertIcon(ref string) (icon, iconURL string, usable bool) {
	ref = strings.TrimSpace(ref)
	switch {
	case ref == "":
		return genericIcon, "", true
	case strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://"):
		// A Dashboard Icons address HOPS ships uses HOPS's own copy, as hl- does (Task 157): no fetch.
		if builtIn, ok := assets.BuiltInIconForAddress(ref); ok {
			return "", builtIn, true
		}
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
		if assets.ShipsDashboardIcon(name) {
			return "", assets.DashboardIconURL(name), true
		}
		// Else the one name-matching rule Heimdall's apps use, which ignores dashes and underscores ("pihole" is
		// "pi-hole"): no two built-in names meet under it (b14).
		if u := dashboardIconFor(name); u != "" {
			return "", u, true
		}
	}
	return genericIcon, "", false
}

// folderCount is how many folders a converted dashboard has.
func folderCount(d models.Dashboard) int {
	n := 0
	for _, t := range d.Tabs {
		n += len(t.Groups)
	}
	return n
}

// tileCount is how many tiles a converted dashboard has. A file that converts to none is empty (a
// FormatError, ProblemEmpty), never an empty dashboard shown as "everything comes across".
func tileCount(d models.Dashboard) int {
	n := 0
	for _, t := range d.Tabs {
		for _, g := range t.Groups {
			n += len(g.Entries)
		}
	}
	return n
}

// noteList is `"a", "b" and 3 more` for a note: each name in double quotes, "Untitled" for a blank one (quotedName;
// review 3.6c list r13, R13-4).
func noteList(names []string) string {
	quoted := make([]string, 0, min(len(names), noteListMax))
	for _, n := range names[:min(len(names), noteListMax)] {
		quoted = append(quoted, quotedName(n))
	}
	return noteListAsIs(quoted, len(names))
}

// noteListMax is the most entries one note lists; past it, "and n more".
const noteListMax = 8

// noteListAsIs joins entries already worded for a note (a quoted name and what it had, `"Plex" (_top)`; a quoted key),
// at most noteListMax of them, then "and n more" for the rest of total (len(entries) when not given).
func noteListAsIs(entries []string, total ...int) string {
	n := len(entries)
	if len(total) > 0 {
		n = total[0]
	}
	shown := strings.Join(entries[:min(len(entries), noteListMax)], ", ")
	if n <= noteListMax {
		return shown
	}
	return shown + " and " + counted.Text(n-noteListMax) + " more"
}

// quotedName is a name of the file for a note: trimmed, at most 80 characters (a note never repeats a huge value),
// "Untitled" when blank, in double quotes (R7; review 3.6c list r13, R13-4).
func quotedName(name string) string {
	name = configdoc.Untitled(strings.TrimSpace(name))
	if c, cut := capRunes(name, 80); cut {
		name = c + "…"
	}
	return plainerr.Quoted(name)
}

// iconNote lists the tiles and folders whose icon HOPS can't draw, and why (each reason that applies), "the icon … it"
// for one and "icons … them" for several, ending with what each now shows and the clicks to choose another, for only
// the kinds there are (store.IconsNow; review 3.6c list r15, R15-2).
func iconNote(lostTiles, lostFolders, whys []string) []Note {
	if len(lostTiles) == 0 && len(lostFolders) == 0 {
		return nil
	}
	why := "icons HOPS doesn't have"
	if len(whys) > 0 {
		why = joinOr(whys)
	}
	what := "icons for %s, because HOPS can't draw them"
	if len(lostTiles)+len(lostFolders) == 1 {
		what = "the icon for %s, because HOPS can't draw it"
	}
	whats, names := tilesAndFolders(len(lostTiles), len(lostFolders), noteList(lostTiles), noteList(lostFolders))
	return []Note{checkNote(fmt.Sprintf("Not brought in: "+what+" (%s): %s. %s", whats, why, names,
		store.IconsNow(len(lostTiles), len(lostFolders), 0, true)))}
}

// tilesAndFolders is "1 tile and 2 folders" and the names listed: the tiles', then "; folders: " and the folders'
// (only the folders' when there are no tiles).
func tilesAndFolders(tiles, folders int, tileNames, folderNames string) (whats, names string) {
	var parts []string
	if tiles > 0 {
		parts = append(parts, countNoun(tiles, "tile"))
		names = tileNames
	}
	if folders > 0 {
		parts = append(parts, countNoun(folders, "folder"))
		if names != "" {
			names += "; folders: " + folderNames
		} else {
			names = folderNames
		}
	}
	return joinAnd(parts), names
}

// tagsAdvice ends a note that lists tags: HOPS makes no folders for them, but one can by hand.
const tagsAdvice = "HOPS has no tags. To keep a tag's tiles together, make a folder for each tag in edit mode and move its tiles into it."

// themeAdvice ends a note that lists another dashboard's theme: HOPS's one wording for the step (store; review 3.6c
// list r2, N4: tenet 12).
const themeAdvice = "To choose a HOPS theme in this browser: " + store.ChooseThemePreset + "."

// tilePencil is the one click path to a tile's dialog (review 3.6c list r11, R11-5; r15, R15-3).
const tilePencil = "open the dashboard, click the pencil in the top bar, then the tile's pencil"

// statusAdvice ends a note that lists another dashboard's status check settings HOPS doesn't have (StatusCheckSetting's
// "Status check"): each tile's check is On or Off as the old dashboard had it (Off when it didn't say), and checks the
// tile's own address.
const statusAdvice = "Each tile's status check is On or Off as it was there, and HOPS checks the tile's own address. " +
	"To change one: " + tilePencil + ", and use Status check."

// colourAdvice ends a note that lists tile colours (ColourBlock's "Colour").
const colourAdvice = "To set one: " + tilePencil + ", and use Colour."

// folderColourAdvice ends a note that lists folder colours (the folder dialog's ColourBlock, "Colour").
const folderColourAdvice = "To set one: open the dashboard, click the pencil in the top bar, then the folder's pencil, and use Colour."

// importColour is a tile's or folder's colour from another dashboard (Heimdall's colour, Homer's background, Dashy's
// backgroundColor), by the one rule a save checks (store.IsColour: #rgb or #rrggbb in lower case), so an import never
// brings in a colour a save would refuse. One written in capitals or with spaces round it is kept in HOPS's way;
// anything else ("red", a gradient, a see-through #rrggbbaa) is no colour, and ok is false so it is listed
// (cantReadColours). No colour at all is ok.
func importColour(s string) (colour string, ok bool) {
	n := strings.ToLower(strings.TrimSpace(s))
	if n == "" {
		return "", true
	}
	if !store.IsColour(n) {
		return "", false
	}
	return n, true
}

// cantReadColours is the one note kind for the colours importColour can't read, in the fields keys: "Not brought in:
// colours HOPS can't read on 1 tile: …", with colourAdvice. A value that isn't text (a number) is no colour either.
func cantReadColours(keys ...string) leftKind {
	return leftKind{label: "colours HOPS can't read", keys: keys, advice: colourAdvice,
		present: func(v any) bool {
			s, isText := v.(string)
			if !isText {
				return true
			}
			_, ok := importColour(s)
			return !ok
		}}
}

// textColourWords end the note of Dashy tiles that had a text colour (Dashy's color): a HOPS tile has no text colour
// of its own, it is chosen to read well on the tile's Colour.
const textColourWords = "HOPS picks each tile's text colour itself, so it reads well on the tile's colour."

// opensAdvice ends the note of tiles that opened another way in the old dashboard.
const opensAdvice = "To change how one opens: " + tilePencil + "."

// openingAdvice and backgroundAdvice end the note that lists Dashy's own settings for how tiles open and for the page's
// background: HOPS has both, so each says where to set it (R16-2).
const (
	openingAdvice    = "Tiles that followed Dashy's setting for how they open now open in a new tab. To change one: " + tilePencil + ", and use When clicked, open."
	backgroundAdvice = "To give the dashboard a background: open the dashboard, click the pencil in the top bar, then Dashboard in the bar at the bottom, then Background, and choose a background."
)

// addTileAdvice ends a note of links left out: the HOPS-file import's words (shared.go; review 3.6c list r14, R14-1).
const addTileAdvice = "To add one, make a tile in edit mode and give it an address HOPS can open."

// statusOff is an imported tile's status-check setting when the old dashboard didn't say: {"enabled": false} (R16:
// Off by default). The user turns checks On per tile.
func statusOff() *models.StatusCheck { return statusAs(false) }

// statusAs is an imported tile's status-check setting as the old dashboard had it (b14: keep what the admin had).
func statusAs(on bool) *models.StatusCheck { return &models.StatusCheck{Enabled: &on} }

// Homer converts the file, read once, as Homer's config: its typed view and its plain maps are both decoded from
// the one tree ReadImport kept (review 3.6c list r16, R16-5).
func (f *ImportFile) Homer() ([]byte, []Note, error) {
	var homer HomerConfig
	if err := f.decode(&homer); err != nil {
		return nil, nil, fmt.Errorf("failed to parse Homer config: %w", f.wrongKindProblem("Homer", "config.yml", err))
	}
	// Every text cut to HOPS's own limits as it is read, before anything uses it (budget.go).
	fields := &importFields{}
	capHomer(&homer, fields)
	budget := &importBudget{}
	// The same file as plain maps, to list what isn't brought in.
	var raw map[string]any
	if err := f.decode(&raw); err != nil {
		return nil, nil, fmt.Errorf("failed to parse Homer config: %w", err)
	}
	rawServices := asList(raw["services"])
	tiles := newLeftOut("tile", []string{"name", "logo", "icon", "subtitle", "url", "target"},
		leftKind{label: "tags", keys: []string{"tag", "tagstyle"}, advice: tagsAdvice},
		// A smart card's own settings (where it reads from, its key) are part of the card.
		leftKind{label: "smart cards (Homer's live information)",
			keys:   []string{"type", "endpoint", "apikey", "useCredentials", "headers", "updateIntervalMs"},
			advice: "HOPS shows no live information on a tile, so each is a plain link.", nothing: true},
		leftKind{label: "search keywords", keys: []string{"keywords"}, advice: "HOPS's search has no keywords.", nothing: true},
		cantReadColours("background"),
	)
	folders := newLeftOut("folder", []string{"name", "items", "icon", "logo"})
	var otherTargets []string
	icons := &iconTally{}
	unusable := &unopenable{}

	name := strings.TrimSpace(homer.Title)
	if name == "" {
		name = "Homer Import"
	}
	dashboard := models.Dashboard{ID: "home", Name: name, Path: configdoc.AddressFromName(name), Tabs: make([]models.Tab, 0)}
	tab := models.Tab{ID: "main", Name: "Main", Groups: make([]models.Group, 0)}

	// The top of the tab: the message (with the subtitle as its first line) as a note, then the
	// header links as a "Links" folder. HOPS dashboards have no description, so the subtitle goes
	// in the note; with no message it is a note of its own.
	var messageNotes []Note
	if g, more := homerMessage(homer, raw); g != nil {
		if err := budget.group(g); err != nil {
			return nil, nil, err
		}
		tab.Groups = append(tab.Groups, *g)
		messageNotes = more
	} else {
		messageNotes = more
	}
	var links []headerLink
	for _, l := range homer.Links {
		links = append(links, headerLink{name: l.Name, url: l.URL, icon: l.Icon, target: l.Target})
	}
	linkGroup, linksLeft, err := linksFolder(links, icons, budget, func(target string) string {
		return homerOpenMode("", target, nil)
	})
	if err != nil {
		return nil, nil, err
	}
	if linkGroup != nil {
		tab.Groups = append(tab.Groups, *linkGroup)
	}

	for i, service := range homer.Services {
		gname := folderName(service.Name) // Homer allows a group with only items
		group := models.Group{ID: fmt.Sprintf("group-%d", i), Name: gname, Order: len(tab.Groups), Entries: make([]models.Entry, 0)}
		var rawItems []any
		var gLogo string
		if i < len(rawServices) {
			rs := asMap(rawServices[i])
			folders.check(rs, gname)
			rawItems = asList(rs["items"])
			gLogo = fields.icon(asString(rs["logo"]), gname, atFolder)
		}
		// A group's logo first, then its icon, as Homer shows them.
		group.Icon, group.IconURL = icons.folder(gname, gLogo, service.Icon)
		if err := budget.folder(group); err != nil {
			return nil, nil, err
		}
		groupLeftBefore := len(unusable.items)
		for j, item := range service.Items {
			// An item with no address a tile can open (a smart card with none, a typo) is left out
			// on its own and listed, never a tile that does nothing, never the whole file refused.
			if !unusable.keep(item.Name, item.URL) {
				continue
			}
			if j < len(rawItems) {
				tiles.check(asMap(rawItems[j]), item.Name)
			}
			// Homer shows the logo when there is one, else the icon.
			icon, iconURL := icons.tile(item.Name, item.Logo, item.Icon)
			openMode := homerOpenMode(item.Name, item.Target, &otherTargets)
			e := models.Entry{
				ID: fmt.Sprintf("entry-%d-%d", i, j), Name: item.Name, Description: item.Subtitle,
				URL: strings.TrimSpace(item.URL), Icon: icon, IconURL: iconURL, OpenMode: openMode, Size: "medium", Order: len(group.Entries),
				StatusCheck: statusOff(),
			}
			e.Color, _ = importColour(item.Background) // one it can't read is listed (tiles.check)
			if err := budget.tile(e); err != nil {
				return nil, nil, err
			}
			group.Entries = append(group.Entries, e)
		}
		// A folder whose every item was left out for its address isn't made (it would be empty).
		if len(group.Entries) == 0 && len(unusable.items) > groupLeftBefore {
			unusable.folders = append(unusable.folders, group.Name)
			continue
		}
		tab.Groups = append(tab.Groups, group)
	}
	dashboard.Tabs = append(dashboard.Tabs, tab)

	notes := append(fields.notes(), icons.notes()...)
	if len(otherTargets) > 0 {
		notes = append(notes, checkNote(fmt.Sprintf("These tiles opened another way in Homer and now open in a new tab: %s. %s", noteListAsIs(otherTargets), opensAdvice)))
	}
	notes = append(notes, messageNotes...)
	notes = append(notes, linksNote("Homer's", linksLeft)...)
	notes = append(notes, unusable.notes("tile")...)
	notes = append(notes, tiles.notes()...)
	notes = append(notes, folders.notes()...)
	page := pageLeftOut("Homer's", raw, []string{"title", "services", "links", "message", "subtitle"}, []pageKind{
		{key: "theme", label: "theme and colours"},
		{key: "colors", label: "theme and colours"},
		{key: "stylesheet", label: "theme and colours"},
		{key: "footer", label: "footer"},
		{key: "logo", label: logoLabel(homer.Logo)},
		{key: "icon", label: "page icon (a HOPS dashboard has no icon; a tab, folder or tile can have one)"},
		{key: "columns", label: "number of columns"},
	})
	var pageAdvice []string
	if raw["theme"] != nil || raw["colors"] != nil || raw["stylesheet"] != nil {
		pageAdvice = append(pageAdvice, themeAdvice)
	}
	notes = append(notes, pageNote(page, pageAdvice...)...)
	if tileCount(dashboard) == 0 && len(unusable.items) > 0 {
		return nil, nil, noneOpenable("Homer file", "tile", unusable)
	}
	if tileCount(dashboard) == 0 {
		return nil, nil, &FormatError{ProblemEmpty, "HOPS read this Homer file, but it is empty: it has no services with links in them, no header links and no message, so there is nothing to import."}
	}
	if err := placementsProblem(tileCount(dashboard), folderCount(dashboard)); err != nil {
		return nil, nil, err
	}
	if err := budget.notes(notes); err != nil {
		return nil, nil, err
	}
	out, err := json.Marshal(map[string]interface{}{"dashboards": []models.Dashboard{dashboard}})
	return out, notes, err
}

// capHomer cuts every text of a Homer config to HOPS's limits (budget.go), as it is read. Each cut field is listed
// with the place it belongs to: a service is a folder, its items and the header links are tiles, the subtitle and the
// message are a note, the title is the dashboard's name (review 3.6c list r17, R17-3).
func capHomer(h *HomerConfig, f *importFields) {
	h.Title = f.name(h.Title, atDashboard)
	h.Subtitle = f.desc(h.Subtitle, "the subtitle", atNote)
	h.Logo = unlisted(h.Logo) // a HOPS dashboard has no logo: listed as not brought in
	for i := range h.Services {
		sv := &h.Services[i]
		sv.Name = f.name(sv.Name, atFolder)
		sv.Icon = f.icon(sv.Icon, sv.Name, atFolder)
		for j := range sv.Items {
			it := &sv.Items[j]
			it.Name = f.name(it.Name, atTile)
			it.Logo = f.icon(it.Logo, it.Name, atTile)
			it.Icon = f.icon(it.Icon, it.Name, atTile)
			it.Subtitle = f.desc(it.Subtitle, it.Name, atTile)
			it.Tag = f.short(it.Tag, it.Name, atTile)
			it.URL = f.url(it.URL, it.Name)
			it.Target = f.short(it.Target, it.Name, atTile)
		}
	}
	for i := range h.Links {
		l := &h.Links[i]
		l.Name = f.name(l.Name, atTile)
		l.Icon = f.icon(l.Icon, l.Name, atTile)
		l.URL = f.url(l.URL, l.Name)
		l.Target = f.short(l.Target, l.Name, atTile)
	}
	if m := h.Message; m != nil {
		m.Title = f.name(m.Title, atNote)
		m.URL = unlisted(m.URL) // a message read from an address is listed as not brought in
		// The content is HTML: htmlToText reads it in one pass and stops at what a note holds.
	}
}

// capDashy cuts every text of a Dashy config to HOPS's limits (budget.go), as it is read, each cut field listed with
// the place it belongs to (as capHomer). Dashy's other pages are never brought in (their own note says so), so they are
// cut but not listed.
func capDashy(d *DashyConfig, f *importFields) {
	d.PageInfo.Title = f.name(d.PageInfo.Title, atDashboard)
	d.PageInfo.Description = f.desc(d.PageInfo.Description, "the page description", atNote)
	d.PageInfo.Logo = unlisted(d.PageInfo.Logo) // a HOPS dashboard has no logo: listed as not brought in
	for i := range d.PageInfo.NavLinks {
		l := &d.PageInfo.NavLinks[i]
		l.Title = f.name(l.Title, atTile)
		l.Path = f.url(l.Path, l.Title)
		l.Target = f.short(l.Target, l.Title, atTile)
	}
	for i := range d.Pages {
		d.Pages[i].Name, _ = capRunes(d.Pages[i].Name, MaxImportNameRunes)
		d.Pages[i].Path = unlisted(d.Pages[i].Path)
	}
	var item func(it *DashyItem)
	item = func(it *DashyItem) {
		it.Title = f.name(it.Title, atTile)
		it.Description = f.desc(it.Description, it.Title, atTile)
		it.Icon = f.icon(it.Icon, it.Title, atTile)
		it.URL = f.url(it.URL, it.Title)
		it.Target = f.short(it.Target, it.Title, atTile)
		for k := range it.Tags {
			it.Tags[k] = f.short(it.Tags[k], it.Title, atTile)
		}
		for k := range it.SubItems {
			item(&it.SubItems[k])
		}
	}
	for i := range d.Sections {
		sc := &d.Sections[i]
		sc.Name = f.name(sc.Name, atFolder)
		sc.Icon = f.icon(sc.Icon, sc.Name, atFolder)
		for j := range sc.Items {
			item(&sc.Items[j])
		}
	}
}

// noneOpenable is the refusal of a file whose every tile was left out for its address: nothing is
// left to import, and the reason is the tiles' own. Nothing was made, so it names no folder that wasn't
// made and asks for no tile on a dashboard that doesn't exist: what to do is change the file (review 3.6c
// list r16, R16-6; R29 4 + 7). The import adds "Nothing was imported."
func noneOpenable(what, noun string, u *unopenable) error {
	return &FormatError{ProblemEmpty, fmt.Sprintf("HOPS read this %s, but none of its %ss has an address HOPS can open, so there is nothing to import. %s To import it, change those addresses in the file, then import it again.", what, noun, u.listed(noun))}
}

// homerOpenMode is how a tile opens, from a Homer target (none is the same tab, as in Homer); another kind of target is
// listed (when others is given) and opens in a new tab.
func homerOpenMode(name, target string, others *[]string) string {
	switch target {
	case "_blank":
		return "newtab"
	case "", "_self":
		return "sametab"
	}
	if others != nil { // _parent, _top, a named window
		*others = append(*others, quotedName(name)+" ("+target+")")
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
func homerMessage(homer HomerConfig, raw map[string]any) (*models.Group, []Note) {
	var notes []Note
	subtitle := strings.TrimSpace(homer.Subtitle)
	m := homer.Message
	var heading, body string
	messageCut := false
	folder := "Message"
	if m != nil {
		heading = strings.TrimSpace(m.Title)
		var htmlCut bool
		body, htmlCut = htmlToText(m.Content)
		messageCut = htmlCut
		if u := strings.TrimSpace(m.URL); u != "" {
			notes = append(notes, checkNote("Not brought in: Homer's message from an address (Homer read it from that address each time; a HOPS note holds its own text). To show its text, make a note in edit mode and type it in."))
		}
		// Its look and how it updated (style, icon, refreshInterval, mapping) belong to Homer's box.
		var look []string
		for _, k := range sortedKeys(asMap(raw["message"])) {
			switch k {
			case "title", "content", "url":
			default:
				look = append(look, keyName(k))
			}
		}
		if len(look) > 0 {
			notes = append(notes, nothingNote(fmt.Sprintf("Not brought in: Homer's message settings %s (a HOPS note has its own look).", keyList(look, ", "))))
		}
	}
	if heading == "" && body == "" {
		return subtitleFolder(subtitle), notes
	} else {
		if subtitle != "" {
			body = strings.TrimSpace(subtitle + "\n" + body)
		}
		if heading == "" {
			heading = "Message"
		}
	}
	body, cut := capNote(body)
	if cut || messageCut {
		notes = append(notes, checkNote("Homer's message was longer than a HOPS note holds ("+counted.Text(MaxNoteRunes)+" characters): the note has its start. To keep the rest, copy it from Homer's config.yml into another note in edit mode."))
	}
	g := &models.Group{ID: "group-message", Name: folder, Entries: []models.Entry{noteTile("entry-message", heading, body)}}
	return g, notes
}

// subtitleFolder is THE rule for another dashboard's subtitle with no message to go with it (Homer's
// subtitle, Dashy's page description): HOPS dashboards have no description, so it is a note of its
// own in a "Subtitle" folder at the top of the tab; nil when there is none.
func subtitleFolder(subtitle string) *models.Group {
	subtitle = strings.Join(strings.Fields(subtitle), " ")
	if subtitle == "" {
		return nil
	}
	heading, body := subtitle, ""
	// A long one keeps its start as the heading and all of it (capped) as the note's text.
	if r := []rune(subtitle); len(r) > 120 {
		heading = string(r[:119]) + "…"
		body, _ = capNote(subtitle)
	}
	return &models.Group{ID: "group-message", Name: "Subtitle", Entries: []models.Entry{noteTile("entry-message", heading, body)}}
}

// dashyAppSettings names Dashy's app settings (appConfig) in plain words; any other is named as
// it is in the file.
var dashyAppSettings = map[string]string{
	"theme": "theme", "layout": "layout", "iconSize": "icon size",
	"language": "language", "hideComponents": "hidden parts of the page", "customCss": "custom styles",
	"cssThemes": "extra themes", "colorPalette": "colours", "defaultOpeningMethod": "how tiles open",
	"statusCheckInterval": "how often status checks run", "webSearch": "web search", "backgroundImg": "background",
	"auth": "sign-in",
}

// dashyHides: a section's displayData setting that hid it from some people (hideForGuests, showForUsers, …).
func dashyHides(key string) bool {
	return strings.HasPrefix(key, "hideFor") || strings.HasPrefix(key, "showFor")
}

// dashySignIn is whether Dashy's auth (appConfig's) had a sign-in: somebody in its users (the older form is the list of them), or
// another way of signing in switched on (enableKeycloak, …); and whether guests saw the dashboard without it.
func dashySignIn(auth any) (has, guests bool) {
	settings := asMap(auth)
	has = truthy(asList(auth)) || truthy(settings["users"])
	for k, v := range settings {
		has = has || strings.HasPrefix(k, "enable") && k != "enableGuestAccess" && truthy(v)
	}
	return has, truthy(settings["enableGuestAccess"])
}

// dashyAccessNote is the note of a Dashy dashboard people had to sign in to see (auth, appConfig's), or with folders
// hidden from some of them: HOPS shows it to anyone, so it says how to keep it to yourself (A16-1; R17). None for
// neither.
func dashyAccessNote(auth any, hidden []string) []Note {
	var had []string
	if has, guests := dashySignIn(auth); has && !guests {
		had = append(had, "asked for a sign-in before it showed this dashboard")
	}
	if len(hidden) > 0 {
		had = append(had, "hid "+countNoun(len(hidden), "folder")+" from some people: "+noteList(hidden))
	}
	if len(had) == 0 {
		return nil
	}
	return []Note{checkNote("Dashy " + strings.Join(had, ", and ") + ". HOPS shows this dashboard to anyone who can open HOPS. " +
		"To keep it to yourself: on Settings › Dashboards, click the pencil on its row, then Settings in the Edit dashboard " +
		"dialog, tick Admin only, and click Save.")}
}

// dashyAppNames is Dashy's app settings, in plain words where known.
func dashyAppNames(v any) []string {
	var known, unknown []string
	for _, k := range keysOf(v) {
		if w, ok := dashyAppSettings[k]; ok {
			known = append(known, w)
		} else {
			unknown = append(unknown, keyName(k))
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
		*others = append(*others, quotedName(name)+" ("+target+")")
	}
	return "newtab"
}

// dashyTile converts one Dashy item (or sub-item) to a tile.
// Its status check is the item's own statusCheck, else appConfig's (allOn), as Dashy reads them.
func dashyTile(item DashyItem, id string, order int, icons *iconTally, otherTargets *[]string, allOn bool) models.Entry {
	icon, iconURL := icons.tile(item.Title, item.Icon)
	openMode := dashyOpenMode(item.Title, item.Target, otherTargets)
	colour, _ := importColour(item.BackgroundColor) // one it can't read is listed (tiles.check)
	on := allOn
	if item.StatusCheck != nil {
		on = truthy(item.StatusCheck)
	}
	return models.Entry{
		ID: id, Name: item.Title, Description: item.Description,
		URL: item.URL, Icon: icon, IconURL: iconURL, OpenMode: openMode, Size: "medium", Order: order,
		StatusCheck: statusAs(on), Color: colour,
	}
}

// Dashy converts the file, read once, as Dashy's config: its typed view and its plain maps are both decoded from
// the one tree ReadImport kept (review 3.6c list r16, R16-5).
func (f *ImportFile) Dashy() ([]byte, []Note, error) {
	var dashy DashyConfig
	if err := f.decode(&dashy); err != nil {
		return nil, nil, fmt.Errorf("failed to parse Dashy config: %w", f.wrongKindProblem("Dashy", "conf.yml", err))
	}
	// Every text cut to HOPS's own limits as it is read, before anything uses it (budget.go).
	fields := &importFields{}
	capDashy(&dashy, fields)
	budget := &importBudget{}
	// The same file as plain maps, to list what isn't brought in.
	var raw map[string]any
	if err := f.decode(&raw); err != nil {
		return nil, nil, fmt.Errorf("failed to parse Dashy config: %w", err)
	}
	rawSections := asList(raw["sections"])
	// Dashy writes an id on items and sections it saves: nothing to bring in. Sub-items become a
	// folder of their own (below).
	tiles := newLeftOut("tile", []string{"title", "description", "icon", "url", "target", "id", "subItems", "statusCheck"},
		leftKind{label: "tags", keys: []string{"tags"}, advice: tagsAdvice},
		leftKind{label: "status check settings", keys: []string{"statusCheckUrl", "statusCheckHeaders", "statusCheckAllowInsecure", "statusCheckAcceptCodes", "statusCheckMaxRedirects"}, present: truthy, advice: statusAdvice},
		cantReadColours("backgroundColor"),
		leftKind{label: "text colours", keys: []string{"color"}, advice: textColourWords, nothing: true},
		leftKind{label: "keyboard shortcuts", keys: []string{"hotkey"}, advice: "HOPS has no keyboard shortcut for a tile.", nothing: true},
	)
	folders := newLeftOut("folder", []string{"name", "items", "widgets", "icon", "id"},
		// displayData.collapsed is brought in (the folder starts closed) and who it was hidden from has a note of its
		// own (dashyAccessNote); the rest isn't.
		leftKind{label: "display settings", keys: []string{"displayData"},
			advice: "The folder takes HOPS's own look. To change it: open the dashboard, click the pencil in the top bar, then the folder's pencil.",
			present: func(v any) bool {
				for _, k := range keysOf(v) {
					if k != "collapsed" && !dashyHides(k) {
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
	dashboard := models.Dashboard{ID: "home", Name: name, Path: configdoc.AddressFromName(name), Tabs: make([]models.Tab, 0)}
	tab := models.Tab{ID: "main", Name: "Main", Groups: make([]models.Group, 0)}

	var otherTargets, widgetSections, nestedSubs, hiddenSections []string
	icons := &iconTally{}
	unusable := &unopenable{}
	// appConfig's statusCheck turns every tile's check on unless the tile says otherwise (b14: brought in).
	allOn := truthy(asMap(raw["appConfig"])["statusCheck"])

	// The page description (Homer's subtitle rule: a note at the top), then the header links as a
	// "Links" folder.
	if g := subtitleFolder(dashy.PageInfo.Description); g != nil {
		if err := budget.group(g); err != nil {
			return nil, nil, err
		}
		tab.Groups = append(tab.Groups, *g)
	}
	var links []headerLink
	for _, l := range dashy.PageInfo.NavLinks {
		links = append(links, headerLink{name: l.Title, url: l.Path, target: l.Target})
	}
	linkGroup, linksLeft, err := linksFolder(links, icons, budget, func(target string) string {
		return dashyOpenMode("", target, nil)
	})
	if err != nil {
		return nil, nil, err
	}
	if linkGroup != nil {
		tab.Groups = append(tab.Groups, *linkGroup)
	}
	for i, section := range dashy.Sections {
		section.Name = folderName(section.Name) // Dashy allows a section with no name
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
			display := asMap(rs["displayData"])
			if c, _ := display["collapsed"].(bool); c {
				group.Collapsed = true
			}
			if slices.ContainsFunc(sortedKeys(display), func(k string) bool { return dashyHides(k) && truthy(display[k]) }) {
				hiddenSections = append(hiddenSections, section.Name)
			}
		}
		group.Icon, group.IconURL = icons.folder(section.Name, section.Icon)
		if err := budget.folder(group); err != nil {
			return nil, nil, err
		}
		// Grouped links (an item's sub-items) become a folder of their own, after this one.
		var subFolders []models.Group
		sectionLeftBefore := len(unusable.items)
		for j, item := range section.Items {
			var rawItem map[string]any
			if j < len(rawItems) {
				rawItem = asMap(rawItems[j])
			}
			// An item that is only a group of links (no address of its own) is no tile. Any other
			// item with no address a tile can open (Dashy's clipboard mode copies plain text such as
			// "ssh admin@host") is left out on its own and listed, never the whole file refused.
			if strings.TrimSpace(item.URL) != "" || len(item.SubItems) == 0 {
				if unusable.keep(item.Title, item.URL) {
					if rawItem != nil {
						tiles.check(rawItem, item.Title)
					}
					e := dashyTile(item, fmt.Sprintf("entry-%d-%d", i, j), len(group.Entries), icons, &otherTargets, allOn)
					if err := budget.tile(e); err != nil {
						return nil, nil, err
					}
					group.Entries = append(group.Entries, e)
				}
			} else if rawItem != nil {
				tiles.check(rawItem, item.Title)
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
			if err := budget.folder(sub); err != nil {
				return nil, nil, err
			}
			rawSubs := asList(rawItem["subItems"])
			leftBefore := len(unusable.items)
			for k, si := range item.SubItems {
				if !unusable.keep(si.Title, si.URL) {
					continue
				}
				if k < len(rawSubs) {
					rs := asMap(rawSubs[k])
					if _, deeper := rs["subItems"]; deeper {
						nestedSubs = append(nestedSubs, si.Title)
					}
					tiles.check(rs, si.Title)
				}
				e := dashyTile(si, fmt.Sprintf("entry-%d-%d-%d", i, j, k), len(sub.Entries), icons, &otherTargets, allOn)
				if err := budget.tile(e); err != nil {
					return nil, nil, err
				}
				sub.Entries = append(sub.Entries, e)
			}
			// A folder whose every item was left out for its address isn't made (it would be empty):
			// the items are listed, and so is the folder.
			if len(sub.Entries) == 0 && len(unusable.items) > leftBefore {
				unusable.folders = append(unusable.folders, sub.Name)
				continue
			}
			subFolders = append(subFolders, sub)
		}
		if len(group.Entries) == 0 && len(unusable.items) > sectionLeftBefore {
			unusable.folders = append(unusable.folders, group.Name) // emptied by left-out items
		} else {
			tab.Groups = append(tab.Groups, group)
		}
		tab.Groups = append(tab.Groups, subFolders...)
	}
	for gi := range tab.Groups {
		tab.Groups[gi].Order = gi
	}
	dashboard.Tabs = append(dashboard.Tabs, tab)

	app := asMap(raw["appConfig"])
	notes := append(dashyAccessNote(app["auth"], hiddenSections), fields.notes()...)
	notes = append(notes, icons.notes()...)
	if len(widgetSections) > 0 {
		notes = append(notes, nothingNote(fmt.Sprintf("Not brought in: Dashy widgets, which HOPS doesn't have, in these sections (a section with only widgets was not imported): %s.", noteList(widgetSections))))
	}
	if len(otherTargets) > 0 {
		notes = append(notes, checkNote(fmt.Sprintf("These tiles opened another way in Dashy and now open in a new tab: %s. %s", noteListAsIs(otherTargets), opensAdvice)))
	}
	if len(nestedSubs) > 0 {
		notes = append(notes, checkNote(fmt.Sprintf("Not brought in: grouped links inside grouped links on %s: %s. To add one, make a tile in edit mode and give it the link's address.", countNoun(len(nestedSubs), "tile"), noteList(nestedSubs))))
	}
	if len(dashy.Pages) > 0 {
		var pages []string
		for _, p := range dashy.Pages {
			pages = append(pages, p.Name)
		}
		// Counted words that agree with the count (review 3.6c list r4, R4-4), from the reader's side: "this file"; what to
		// do in a sentence of its own (review 3.6c list r15, R15-1).
		next := "To bring it in, import that file too."
		if len(pages) > 1 {
			next = "To bring them in, import each of those files too."
		}
		notes = append(notes, checkNote("This file links "+counted.Words(len(pages), "other Dashy page, which is in a file of its own",
			"other Dashy pages, each in a file of its own")+": "+noteList(pages)+". "+next))
	}
	notes = append(notes, linksNote("Dashy's", linksLeft)...)
	notes = append(notes, unusable.notes("tile")...)
	notes = append(notes, tiles.notes()...)
	notes = append(notes, folders.notes()...)
	// The page-wide settings: the top level, and pageInfo's own fields (named pageInfo.<field>).
	page := map[string]any{}
	for k, v := range raw {
		if k != "pageInfo" {
			page[k] = v
		}
	}
	// appConfig's statusCheck is brought in (each tile's check) and its auth has a note of its own (dashyAccessNote): only
	// the rest of appConfig is listed, with a sign-in that guests didn't need.
	if app != nil {
		has, guests := dashySignIn(app["auth"])
		rest := map[string]any{}
		for k, v := range app {
			if k != "statusCheck" && (k != "auth" || has && guests) {
				rest[k] = v
			}
		}
		page["appConfig"] = rest
		if len(rest) == 0 {
			delete(page, "appConfig")
		}
	}
	for k, v := range asMap(raw["pageInfo"]) {
		page["pageInfo."+k] = v
	}
	pageLine := pageLeftOut("Dashy's", page, []string{"sections", "pages", "pageInfo.title", "pageInfo.navLinks", "pageInfo.description"}, []pageKind{
		{key: "appConfig", label: "app settings", names: dashyAppNames},
		{key: "pageInfo.footerText", label: "footer"},
		{key: "pageInfo.logo", label: logoLabel(dashy.PageInfo.Logo)},
	})
	var pageAdvice []string
	if app["statusCheckInterval"] != nil {
		pageAdvice = append(pageAdvice, statusAdvice)
	}
	if app["theme"] != nil || app["cssThemes"] != nil || app["colorPalette"] != nil {
		pageAdvice = append(pageAdvice, themeAdvice)
	}
	if m := asString(app["defaultOpeningMethod"]); m != "" && m != "newtab" { // HOPS opens a tile in a new tab too
		pageAdvice = append(pageAdvice, openingAdvice)
	}
	if app["backgroundImg"] != nil {
		pageAdvice = append(pageAdvice, backgroundAdvice)
	}
	notes = append(notes, pageNote(pageLine, pageAdvice...)...)
	if tileCount(dashboard) == 0 && len(unusable.items) > 0 {
		return nil, nil, noneOpenable("Dashy file", "tile", unusable)
	}
	if tileCount(dashboard) == 0 {
		return nil, nil, &FormatError{ProblemEmpty, "HOPS read this Dashy file, but it is empty: it has no sections with links in them (a section with only widgets has nothing HOPS can show) and no header links, so there is nothing to import."}
	}
	if err := placementsProblem(tileCount(dashboard), folderCount(dashboard)); err != nil {
		return nil, nil, err
	}
	if err := budget.notes(notes); err != nil {
		return nil, nil, err
	}
	out, err := json.Marshal(map[string]interface{}{"dashboards": []models.Dashboard{dashboard}})
	return out, notes, err
}

// Format is the file's dashboard format, worked out from the one read ReadImport made (its YAML tree decoded, never
// parsed again; review 3.6c list r16, R16-5).
func (f *ImportFile) Format() (string, error) {
	data := f.data
	// A SQLite file is read as Heimdall's database (its converter says if it isn't one).
	if f.sqlite {
		return "heimdall-sqlite", nil
	}
	// Only the few keys that say what a JSON file is are read, never its values (Task 5.A5b, pen test C3: reading the
	// whole file into a map made a copy of every text in it, a 45 MB one included).
	var head struct {
		Format        any        `json:"format"`
		SchemaVersion any        `json:"schemaVersion"`
		Dashboards    jsonMarked `json:"dashboards"`
	}
	headErr := json.Unmarshal(data, &head)
	// A v3 export envelope as JSON (checked first: YAML rejects tab indentation).
	if headErr == nil && head.Format == "hops-export" && isVersion3(head.SchemaVersion) {
		return "hops-v3", nil
	}
	// An export of this HOPS: its lists are inside "content", never a top-level "dashboards" (store.Export), so it
	// is known by its format; store.ImportFile reads it, and refuses a newer version in its own words.
	if headErr == nil && head.Format == store.ExportFormat {
		return "hops", nil
	}

	// Try to parse as YAML first (JSON is a subset, so this covers both
	// encodings of a v3 export envelope).
	var yamlMap map[string]interface{}
	if err := f.decode(&yamlMap); err == nil {
		// v3 export envelope: {format: hops-export, schemaVersion: 3, config}.
		if yamlMap["format"] == "hops-export" && isVersion3(yamlMap["schemaVersion"]) {
			return "hops-v3", nil
		}
		// Check for Homer-specific fields
		if services, hasServices := yamlMap["services"]; hasServices && !isCompose(services) {
			return "homer", nil
		}

		// Check for Dashy-specific fields
		if _, hasSections := yamlMap["sections"]; hasSections {
			return "dashy", nil
		}
	}

	// A JSON object with dashboards: a HOPS 2 file.
	if headErr == nil && head.Dashboards {
		return "hops", nil
	}

	// A JSON array whose first app has a title and an address: Heimdall's export (only those two keys are read).
	var apps []struct {
		Title jsonMarked `json:"title"`
		URL   jsonMarked `json:"url"`
	}
	if err := json.Unmarshal(data, &apps); err == nil && len(apps) > 0 && apps[0].Title && apps[0].URL {
		return "heimdall", nil
	}

	return "", formatProblem(data)
}

// isCompose reports whether a file's services are Docker Compose's (each its image or build), not Homer's list (A16-5).
func isCompose(services any) bool {
	for _, s := range asMap(services) {
		if m := asMap(s); m["image"] != nil || m["build"] != nil {
			return true
		}
	}
	return false
}

// jsonMarked is true when its key is in the JSON object, whatever its value (which is never copied).
type jsonMarked bool

func (m *jsonMarked) UnmarshalJSON([]byte) error { *m = true; return nil }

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
