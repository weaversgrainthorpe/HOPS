package store

import (
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// maxProblems is the most reasons a refusal lists; more are counted, never dropped silently.
const maxProblems = 20

// checker gathers problems.
type checker struct {
	problems []Problem
	more     int
	// failed: a rule couldn't be checked at all (HOPS couldn't read its own built-in lists). It wins
	// over any refusal: "couldn't check" is never "refused" or "all clear" (R2).
	failed error
	// kept: what may stay as it is though the same thing new would be refused.
	kept keptChoices
	// at and atTab: the tile or folder, and the tab, the rules now being checked are about (Problem.item, .tab).
	at, atTab string
}

// keptChoices is what a dashboard already holds (stored so, a copy's source, or the old data being
// converted) that may stay as it is while unchanged, though the same thing new would be refused (owner,
// 2026-11-29: one old tile never blocks a save). A new or changed one is checked.
type keptChoices struct {
	// links: each link tile's address and away address, by id (no address, or one outside the address list).
	links map[string]Link
	// pictures: every picture pointer it uses (a built-in this HOPS doesn't have draws the plain icon, or
	// what's behind; Check database names it).
	pictures map[string]bool
}

// keptIn is what d holds that may stay as it is.
func keptIn(d *Dashboard) keptChoices {
	k := keptChoices{links: map[string]Link{}, pictures: map[string]bool{}}
	pic := func(ref string) {
		if ref != "" && ref != "none" {
			k.pictures[ref] = true
		}
	}
	bg := func(b *Background) {
		if b == nil {
			return
		}
		pic(b.Picture)
		for _, ref := range b.Images {
			pic(ref)
		}
	}
	bg(d.Background)
	for _, t := range d.Tabs {
		pic(t.Icon)
		bg(t.Background)
	}
	d.Walk(func(_ *Tab, _ []*Item, it *Item) {
		pic(it.Icon)
		if it.Folder != nil {
			bg(it.Folder.Background)
		}
		if it.Link != nil {
			k.links[it.ID] = Link{URL: it.Link.URL, AwayURL: it.Link.AwayURL}
		}
	})
	return k
}

// keepNoAddress adds to k each link tile of d with no address: one stored so may stay so (owner, 2026-11-29: "it
// should stay as a link with empty address"), as a dashboard saved as new or imported keeps the ones it had. Only the
// missing address is kept: any address it has, and its away address, are checked as new ones are.
func keepNoAddress(d *Dashboard, k keptChoices) {
	d.Walk(func(_ *Tab, _ []*Item, it *Item) {
		if _, ok := k.links[it.ID]; !ok && it.Link != nil && it.Link.URL == "" {
			k.links[it.ID] = Link{}
		}
	})
}

// tileAddressRefused is the save's rule for a link tile's address and its away address (configdoc.ValidTileURL, the
// one rule the browser shares): one that is set must be one HOPS can open. An import leaves out what it refuses
// (import_addresses.go).
func tileAddressRefused(s string) bool { return s != "" && !configdoc.ValidTileURL(s) }

// with is k and o together.
func (k keptChoices) with(o keptChoices) keptChoices {
	out := keptChoices{links: map[string]Link{}, pictures: map[string]bool{}}
	for _, x := range []keptChoices{k, o} {
		for id, l := range x.links {
			out.links[id] = l
		}
		for ref := range x.pictures {
			out.pictures[ref] = true
		}
	}
	return out
}

// add is one problem: where, the rule in plain words, and its technical detail ("" for none).
func (c *checker) add(where, rule, detail string) {
	if len(c.problems) >= maxProblems {
		c.more++
		return
	}
	c.problems = append(c.problems, Problem{Where: where, Rule: rule, Detail: detail, item: c.at, tab: c.atTab})
}

func (c *checker) err() error {
	if c.failed != nil {
		return c.failed
	}
	if len(c.problems) == 0 && c.more == 0 {
		return nil
	}
	if c.more > 0 {
		c.problems = append(c.problems, Problem{Where: "and", Rule: counted.Words(c.more, "more problem like this", "more problems like these")})
	}
	return &Refusal{Problems: c.problems}
}

// Bounds on one dashboard. The tabs, items and nesting bounds are configdoc's, the one place they are
// written (an older file is read under the same bounds before it reaches the model).
const (
	MaxTabs           = configdoc.MaxTabs
	MaxDashboardNodes = configdoc.MaxDashboardNodes
	MaxNestingDepth   = configdoc.MaxNestingDepth
	MaxSlides         = 200 // the most pictures in one slideshow (slideshow_pictures.position 0..199)
	// MaxMustContain is the longest "must contain" text a status check may have (configdoc's).
	MaxMustContain = configdoc.MaxMustContainRunes
	// MaxScriptName is the longest script name (configdoc.SSHActionMaxChars).
	MaxScriptName = configdoc.SSHActionMaxChars
)

// reloadAndRetry ends a refusal that only a broken editor (or a hand-made request) can cause.
const reloadAndRetry = "reload the page and make the change again"

// CheckDashboard is every rule a dashboard must keep before it is saved (design §4.3 step 1): the
// tables' own rules, said in plain words naming the item; decision 4 (a value another choice hides is
// refused here; the editor drops it at Save, phase 3.2); and the layout rules the database can't hold
// (design §2.3, layout_rules.go). It changes nothing. A refusal is a *Refusal.
func CheckDashboard(d *Dashboard) error { return checkDashboard(d, nil) }

// checkDashboardWith is checkDashboard where what may stays as it is (keptChoices).
func checkDashboardWith(d *Dashboard, kept map[string]KeptBox, choices keptChoices) error {
	return (&checker{kept: choices}).dashboardAll(d, kept)
}

// addressRule is the tile address rule (configdoc.ValidTileURL, the one rule the browser shares) in plain
// words; what names the address.
func addressRule(what string) string {
	return "its " + what + " must start with http://, https://, ftp://, ftps://, ssh:// or mailto:, or be a computer's " +
		"name or address; javascript: and data: addresses are refused"
}

// checkDashboard is CheckDashboard; kept is the stored open box and minimum of each tab-level folder, for the
// layout rule that keeps a folder left at the size it was stored (layout_rules.go).
func checkDashboard(d *Dashboard, kept map[string]KeptBox) error {
	return (&checker{}).dashboardAll(d, kept)
}

func (c *checker) dashboardAll(d *Dashboard, kept map[string]KeptBox) error {
	if d == nil {
		c.add("the dashboard", "there is no dashboard to save; "+reloadAndRetry, "nil dashboard")
		return c.err()
	}
	if len(d.Tabs) > MaxTabs {
		c.add(dashWhere(d), boundRule(configdoc.BoundTabs), boundDetail(configdoc.BoundTabs, len(d.Tabs)))
		return c.err()
	}
	if msg, detail := boundsProblem(d); msg != "" {
		c.add(dashWhere(d), msg, detail)
		return c.err()
	}
	c.dashboard(d)
	// One id space for the dashboard, its tabs, tiles and folders (as configdoc's checkIDs).
	ids := map[string]bool{}
	c.id(dashWhere(d), d.ID, ids)
	for _, t := range d.Tabs {
		if t == nil {
			c.add(dashWhere(d), "one of its tabs is missing; "+reloadAndRetry, "nil tab")
			continue
		}
		w := tabWhere(t)
		c.atTab = t.ID
		c.id(w, t.ID, ids)
		c.look(w, PlaceTab, "tabs", t.Look)
		c.background(w, PlaceTab, t.Background)
		c.items(t, nil, t.Items, ids)
		c.atTab = ""
	}
	checkLayout(d, c, kept)
	return c.err()
}

// boundsProblem is the first bound d crosses, in words, with its detail (boundDetail), or "".
func boundsProblem(d *Dashboard) (msg, detail string) {
	count := 0
	var walk func(items []*Item, depth int) configdoc.Bound
	walk = func(items []*Item, depth int) configdoc.Bound {
		for _, it := range items {
			count++
			if count > MaxDashboardNodes {
				detail = boundDetail(configdoc.BoundNodes, count)
				return configdoc.BoundNodes
			}
			if depth > MaxNestingDepth {
				detail = boundDetail(configdoc.BoundDepth, depth)
				return configdoc.BoundDepth
			}
			if it != nil && it.Folder != nil {
				if b := walk(it.Folder.Items, depth+1); b != configdoc.BoundNone {
					return b
				}
			}
		}
		return configdoc.BoundNone
	}
	for _, t := range d.Tabs {
		if t != nil {
			if b := walk(t.Items, 1); b != configdoc.BoundNone {
				return boundRule(b), detail
			}
		}
	}
	return "", ""
}

// boundDetail is the log's detail (ruleDetail) for a size limit b that a dashboard crosses, given the count reached:
// "tabs: at most 200 on one dashboard (given 201)". A count stops where the limit was crossed.
func boundDetail(b configdoc.Bound, given int) string {
	switch b {
	case configdoc.BoundTabs:
		return ruleDetail(fmt.Sprintf("tabs: at most %d on one dashboard", MaxTabs), given)
	case configdoc.BoundNodes:
		return ruleDetail(fmt.Sprintf("items: at most %d on one dashboard", MaxDashboardNodes), given)
	case configdoc.BoundDepth:
		return ruleDetail(fmt.Sprintf("items: at most %d folders deep", MaxNestingDepth), given)
	}
	return ""
}

// boundRule is a size limit a dashboard crosses, in the reader's words: one wording for a save and for the
// conversion of older data, which checks the limits before it walks a dashboard (configdoc.BoundCrossed).
func boundRule(b configdoc.Bound) string {
	switch b {
	case configdoc.BoundTabs:
		return "it has more than " + counted.Words(MaxTabs, "tab", "tabs") + ", the most one dashboard can have"
	case configdoc.BoundNodes:
		return "it has more than " + counted.Text(MaxDashboardNodes) + " tiles and folders, the most one dashboard can have"
	case configdoc.BoundDepth:
		return "its folders are inside each other more than " + counted.Text(MaxNestingDepth) + " deep, the most HOPS allows"
	}
	return ""
}

func dashWhere(d *Dashboard) string {
	if strings.TrimSpace(d.Name) == "" {
		return "the dashboard"
	}
	return fmt.Sprintf("the dashboard %q", trunc(d.Name))
}

func (c *checker) dashboard(d *Dashboard) {
	w := dashWhere(d)
	if strings.TrimSpace(d.Name) == "" {
		c.add(w, "it needs a name", colDetail("dashboards", "name", d.Name))
	}
	if !strings.HasPrefix(d.Path, "/") || len(d.Path) < 2 || strings.HasPrefix(d.Path, "//") {
		c.add(w, "its address must start with one / and have something after it, such as /home", "path "+trunc(d.Path))
	}
	c.col(w, "dashboards", "new_item_size", d.NewItemSize)
	c.col(w, "dashboards", "header_left", d.Header.Left)
	if d.Header.Left != "own" && d.Header.LeftText != "" {
		shows := map[string]string{"": "the HOPS logo", "none": "nothing"}[d.Header.Left]
		c.add(w, "its header has its own left text, but the left side is set to show "+shows+"; remove the text, or show it",
			"decision 4: header_left_text only with header_left own")
	}
	if d.Header.Left == "own" && d.Header.LeftText == "" {
		c.add(w, "its header's left side is set to show its own text, but there is no text; type the text, or show the HOPS logo",
			"header_left own needs header_left_text")
	}
	c.col(w, "dashboards", "header_title", d.Header.Title)
	if d.Header.Title != "own" && d.Header.TitleText != "" {
		shows := map[string]string{"": "the dashboard's name", "none": "no title"}[d.Header.Title]
		c.add(w, "its header has its own title text, but the title is set to show "+shows+"; remove the text, or show it",
			"decision 4: header_title_text only with header_title own")
	}
	if d.Header.Title == "own" && d.Header.TitleText == "" {
		c.add(w, "its header's title is set to show its own text, but there is no text; type the title, or show the dashboard's name",
			"header_title own needs header_title_text")
	}
	s := d.Settings
	if s.StatusChecksEnabled != nil && *s.StatusChecksEnabled {
		c.add(w, "its status checks can follow the global setting or be turned off here, but not turned on here",
			"decision 7: status_checks_enabled is empty or 0")
	}
	c.col(w, "dashboards", "status_interval_minutes", s.StatusCheckIntervalMinutes)
	c.col(w, "dashboards", "status_timeout_seconds", s.StatusCheckTimeoutSeconds)
	c.col(w, "dashboards", "edit_idle_minutes", s.EditIdleTimeoutMinutes)
	c.background(w, PlaceDashboard, d.Background)
}

// id checks one id of the dashboard's one id space.
func (c *checker) id(where, id string, seen map[string]bool) {
	switch {
	case id == "":
		c.add(where, "HOPS can't tell it apart from the others; "+reloadAndRetry, "no id")
	case len(id) > 100:
		c.add(where, "HOPS can't tell it apart from the others; "+reloadAndRetry, "id longer than 100 characters")
	case seen[id]:
		c.add(where, "it is the same as another tab, tile or folder on this dashboard; "+reloadAndRetry,
			fmt.Sprintf("id %q used twice", trunc(id)))
	}
	seen[id] = true
}

// look checks a tab's or item's look; kind is the place's kind (PlaceTab, or the item's), for where to choose another.
func (c *checker) look(where, kind, table string, l Look) {
	c.iconRef(where, kind, l.Icon)
	c.col(where, table, "icon_backing", l.IconBgColor)
	c.col(where, table, "colour", l.Color)
	c.col(where, table, "opacity", l.Opacity)
	c.col(where, table, "text_opacity", l.TextOpacity)
	c.col(where, table, "icon_opacity", l.IconOpacity)
	c.col(where, table, "text_colour", l.TextColor)
	if NoIconDrawn(kind, l.Icon) && (l.IconBgColor != "" || l.IconOpacity != nil) {
		c.add(where, "it has no icon, so it can't keep an icon background or icon opacity; edit it and save it to remove "+
			"them, or choose an icon", "decision 4: icon_backing and icon_opacity only with an icon drawn")
	}
}

// NoIconDrawn: a tab or item of kind (PlaceTab, or the item's kind) with the icon pointer icon draws no icon, so an
// icon background or icon opacity would show on nothing (decision 4; Task 5.A3c, owner 2026-12-20). A link or remote
// script tile with nothing chosen draws the plain icon; with No icon ("none"), none. A tab and a note draw an icon only
// when one is chosen. A folder's own icon has its own rules (its title, Show when closed), so it is never counted here.
// The layout's rule is the same (tabs' and items' "no icon background or icon opacity without an icon").
func NoIconDrawn(kind, icon string) bool {
	switch kind {
	case KindFolder:
		return false
	case KindLink, KindScript:
		return icon == "none"
	}
	return icon == "" || icon == "none"
}

// iconRef: an icon is nothing chosen, No icon, one of yours, or a built-in this HOPS has (read from
// the running binary: the built-in catalogue, catalogue.go).
func (c *checker) iconRef(where, kind, ref string) {
	if ref == "" || ref == "none" || c.kept.pictures[ref] {
		return
	}
	if _, ok := parseYours(ref); ok {
		return
	}
	if isIconKey(ref) {
		_, ok, err := BuiltInIcon(ref)
		if err != nil {
			if c.failed == nil {
				c.failed = failure(builtInListsFailed, "reading the built-in icons for "+trunc(ref), err)
			}
			return
		}
		if ok {
			return
		}
	}
	c.add(where, "its icon isn't one HOPS has or one of yours; choose another (click "+placePencil(kind, false)+
		", then Edit icon)", "icon "+trunc(ref))
}

// pictureRef refuses a background HOPS doesn't have, an image background's one or one of a slideshow's, in the
// background screens' word (owner, 2026-11-21, Task 112).
func (c *checker) pictureRef(where, kind, ref string, inSlideshow bool) {
	if c.kept.pictures[ref] {
		return
	}
	if _, ok := BuiltInBackground(ref); ok {
		return
	}
	if _, ok := parseYours(ref); ok {
		return
	}
	if inSlideshow {
		c.add(where, "one of its backgrounds isn't one of HOPS's or one of yours; choose another"+chooseBackground(kind),
			"picture "+trunc(ref))
		return
	}
	c.add(where, "it isn't one of HOPS's backgrounds or one of yours; choose another"+chooseBackground(kind), "picture "+trunc(ref))
}

// chooseBackground is where to choose another background, in a save's words (as a background no longer in Your
// backgrounds says it: save.go).
func chooseBackground(kind string) string {
	return " (click " + placePencil(kind, false) + ", and choose a background)"
}

// backgroundWords names a kind of background by its screen name (the kind buttons: Colour, Image, Slideshow).
var backgroundWords = map[string]string{BackgroundColour: "a colour background", BackgroundPicture: "an image background",
	BackgroundSlideshow: "a slideshow"}

func (c *checker) background(where, kind string, b *Background) {
	if b == nil {
		return
	}
	w := where + "'s background"
	if !slices.Contains(BackgroundKinds, b.Kind) {
		c.add(w, "it isn't a kind of background HOPS knows; choose another", "kind "+trunc(b.Kind))
		return
	}
	hidden := func(what string, set bool) {
		if set {
			c.add(w, backgroundWords[b.Kind]+" has no "+what+"; remove it", "decision 4: a hidden value isn't kept")
		}
	}
	switch b.Kind {
	case BackgroundColour:
		if b.Color == "" {
			c.add(w, "a colour background needs its colour", ruleDetail("background_choices: colour set exactly for a colour background", b.Color))
		}
		hidden("image", b.Picture != "")
		hidden("slideshow backgrounds", len(b.Images) > 0)
		hidden("fit", b.Fit != "") // its overlay is its own (owner, 2026-11-30: "Allow it, with sliders")
	case BackgroundPicture:
		if b.Picture == "" {
			c.add(w, "an image background needs a background chosen: choose one, or choose another kind",
				ruleDetail("background_choices: picture_id set exactly for a picture background", b.Picture))
		} else {
			c.pictureRef(w, kind, b.Picture, false)
		}
		hidden("colour", b.Color != "")
		hidden("slideshow backgrounds", len(b.Images) > 0)
	case BackgroundSlideshow:
		hidden("colour", b.Color != "")
		hidden("single background", b.Picture != "")
		// A slideshow's pictures are "backgrounds" in every word (owner, 2026-11-21, Task 112), as the editor says them.
		if len(b.Images) == 0 { // the editor's own words (BackgroundSection); never made by the upgrade (what's behind shows)
			c.add(w, "a slideshow needs at least "+counted.Words(1, "background", "backgrounds")+": add one, or choose another kind",
				ruleDetail("slideshow_pictures: at least 1 on a slideshow", len(b.Images)))
		}
		if len(b.Images) > MaxSlides {
			c.add(w, "a slideshow can hold at most "+counted.Words(MaxSlides, "background", "backgrounds")+"; it has "+counted.Text(len(b.Images)),
				ruleDetail(fmt.Sprintf("slideshow_pictures: at most %d on a slideshow", MaxSlides), len(b.Images)))
		}
		for _, ref := range b.Images {
			c.pictureRef(w, kind, ref, true)
		}
	}
	if b.Kind != BackgroundSlideshow {
		hidden("time per background", b.Interval != nil)
		hidden("transition", b.Transition != "" || b.TransitionDuration != nil)
	}
	c.col(w, "background_choices", "colour", b.Color)
	c.col(w, "background_choices", "opacity", b.Opacity)
	c.col(w, "background_choices", "fit", b.Fit)
	c.col(w, "background_choices", "overlay_opacity", b.OverlayOpacity)
	c.col(w, "background_choices", "overlay_blur", b.OverlayBlur)
	c.col(w, "background_choices", "slide_seconds", b.Interval)
	c.col(w, "background_choices", "transition", b.Transition)
	c.col(w, "background_choices", "transition_seconds", b.TransitionDuration)
}

func (c *checker) items(tab *Tab, folder *Item, items []*Item, ids map[string]bool) {
	for _, it := range items {
		if it == nil {
			c.add(tabWhere(tab), "one of its tiles is missing; "+reloadAndRetry, "nil item")
			continue
		}
		w := itemWhere(tab, folder, it)
		c.at = it.ID
		c.id(w, it.ID, ids)
		c.item(w, folder, it)
		c.at = ""
		if it.Folder != nil {
			c.items(tab, it, it.Folder.Items, ids)
		}
	}
}

func (c *checker) item(w string, folder *Item, it *Item) {
	if !slices.Contains(ItemKinds, it.Kind) {
		c.add(w, "it isn't a kind of tile or folder HOPS knows; "+reloadAndRetry, "kind "+trunc(it.Kind))
		return
	}
	for _, kind := range ItemKinds {
		set := map[string]bool{KindFolder: it.Folder != nil, KindLink: it.Link != nil, KindNote: it.Note != nil,
			KindScript: it.Script != nil}[kind]
		switch {
		case set && kind != it.Kind:
			c.add(w, fmt.Sprintf("it is a %s but carries a %s's settings; %s", kindWord(it.Kind), kindWord(kind), reloadAndRetry),
				"kind part "+kind+" on an item of kind "+it.Kind)
		case !set && kind == it.Kind:
			c.add(w, fmt.Sprintf("it is a %s but has no %s settings; %s", kindWord(it.Kind), kindWord(kind), reloadAndRetry),
				"no kind part "+kind)
		}
	}
	if folder == nil && it.Placement == nil {
		c.add(w, "it is on a tab but has no place on it; "+reloadAndRetry, "no placement")
	}
	if folder != nil && it.Placement != nil {
		c.add(w, "it is inside a folder, so it can't also have its own place on the tab; "+reloadAndRetry,
			"placement inside a folder")
	}
	c.col(w, "items", "size", it.Size)
	c.look(w, it.Kind, "items", it.Look)
	switch {
	case it.Folder != nil:
		c.folder(w, folder, it)
	case it.Link != nil:
		c.link(w, it.ID, it.Link)
	case it.Note != nil:
		c.note(w, it.Note)
	case it.Script != nil:
		s := it.Script
		if s.Computer == "" {
			c.add(w, "it needs a computer to run on", colDetail("script_tiles", "helper_id", s.Computer))
		}
		if n := utf8.RuneCountInString(s.Action); n < 1 || n > MaxScriptName || strings.TrimSpace(s.Action) == "" ||
			strings.ContainsAny(s.Action, `/\`) {
			c.add(w, fmt.Sprintf("its script's name must be 1 to %d characters, not only spaces, with no slash or backslash", MaxScriptName),
				colDetail("script_tiles", "script_name", s.Action))
		}
		if s.WhenClicked == "" {
			c.add(w, "it needs what clicking it does (run, or ask first)", colDetail("script_tiles", "when_clicked", s.WhenClicked))
		}
		c.col(w, "script_tiles", "when_clicked", s.WhenClicked)
		c.col(w, "script_tiles", "stop_after_minutes", s.StopAfterMinutes)
	}
}

// shapeWords is a folder or note shape as the screen names it, near enough: "simple-tab" is "Simple tab".
func shapeWords(s string) string {
	s = strings.ReplaceAll(s, "-", " ")
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func (c *checker) folder(w string, parent *Item, it *Item) {
	f := it.Folder
	c.col(w, "folders", "content_size", f.ContentSize)
	c.col(w, "folders", "item_sizing", f.ItemSizing)
	c.col(w, "folders", "shape", f.Shape)
	c.col(w, "folders", "tab_position", f.TabPosition)
	c.col(w, "folders", "minimised_icon", f.MinimisedIcon)
	if f.TabPosition != "" && !slices.Contains(FolderShapesWithTab, f.Shape) {
		shape := f.Shape
		if shape == "" {
			shape = "rounded"
		}
		c.add(w, "only a folder shape with a tab has a tab position, and this folder is "+shapeWords(shape)+
			"; remove the tab position", "decision 4: tab_position only with a shape in FolderShapesWithTab")
	}
	// Owner, 2026-11-28, "Kept while empty": an each-own folder's one size is used while it is empty (its
	// minimum, Fit to contents) and hidden once it has items.
	if f.ItemSizing == "own" && f.ContentSize != "" && len(f.Items) > 0 {
		c.add(w, "when open, its tiles are each at their own size, so it has no one contents size; remove that size",
			"decision 4: content_size only while item_sizing isn't own or the folder is empty")
	}
	if it.Icon != "" && it.Icon != "none" && !f.ShowTitle && f.MinimisedIcon != "own" { // No icon: nothing to remove
		c.add(w, "its icon isn't shown anywhere (its title is hidden, and closed it shows what's inside); "+
			"remove the icon, show the title, or show the icon when closed", "decision 4: a folder's icon while hidden")
	}
	if f.MaxTiles != nil {
		if parent == nil {
			c.add(w, "a folder on a tab has no most-per-page setting (only a folder inside a folder has one); remove it",
				"decision 4: max_cols/max_rows only inside a folder")
		}
		c.col(w, "folders", "max_cols", &f.MaxTiles.Cols)
		c.col(w, "folders", "max_rows", &f.MaxTiles.Rows)
	}
	// A folder's colour is its own Colour (3.2: the upgrade and every import turn an old colour background into it),
	// so a folder's background is a picture or a slideshow, never a colour.
	if f.Background != nil && f.Background.Kind == BackgroundColour {
		c.add(w+"'s background", "a folder has no colour background: click the folder's pencil, set its colour under "+
			"Colour, then click Background… and choose \"No background of its own — show what's behind\"",
			"a folder's background is a picture or a slideshow")
		return
	}
	c.background(w, KindFolder, f.Background)
}

func (c *checker) link(w, id string, l *Link) {
	k, stored := c.kept.links[id]
	switch {
	case l.URL == "" && !(stored && k.URL == ""):
		c.add(w, "it needs an address", colDetail("link_tiles", "url", l.URL))
	case tileAddressRefused(l.URL) && !(stored && k.URL == l.URL):
		c.add(w, addressRule("address"), trunc(l.URL))
	}
	c.col(w, "link_tiles", "away_url", l.AwayURL)
	if tileAddressRefused(l.AwayURL) && !(stored && k.AwayURL == l.AwayURL) {
		c.add(w, addressRule("away address"), trunc(l.AwayURL))
	}
	c.col(w, "link_tiles", "open_mode", l.OpenMode)
	if !l.StatusCheck && (l.TimeoutSeconds != nil || l.MustContain != "" || len(l.UpCodes) > 0) {
		c.add(w, "its status check is off, so it can't keep check settings; remove them, or turn the check on",
			"decision 4: check rules only while status_check is 1")
	}
	c.col(w, "link_tiles", "check_timeout_seconds", l.TimeoutSeconds)
	if l.MustContain != "" {
		if strings.TrimSpace(l.MustContain) == "" {
			c.add(w, `its "must contain" text can't be only spaces`, ruleDetail("link_tiles.check_must_contain: not only spaces", l.MustContain))
		}
		if utf8.RuneCountInString(l.MustContain) > MaxMustContain {
			c.add(w, fmt.Sprintf(`its "must contain" text can be at most %d characters`, MaxMustContain),
				ruleDetail(fmt.Sprintf("link_tiles.check_must_contain: at most %d characters", MaxMustContain), utf8.RuneCountInString(l.MustContain)))
		}
	}
	from := map[int]bool{}
	for _, r := range l.UpCodes {
		if r.From < 100 || r.To > 599 || r.From > r.To {
			c.add(w, "its status codes must be from 100 to 599, each range from low to high", fmt.Sprintf("%d-%d", r.From, r.To))
		}
		if from[r.From] {
			c.add(w, "its status codes list the same code twice", fmt.Sprintf("%d", r.From))
		}
		from[r.From] = true
	}
}

// noteWords names a note's shape as the screen does.
var noteWords = map[string]string{"": "rounded", "plain": "rounded", "speech": "a speech bubble", "thought": "a thought bubble",
	"sticky": "a sticky note", "pinned": "pinned", "taped": "taped", "index-card": "an index card"}

// note checks a note's own values, and decision 4: each only where its shape uses it.
func (c *checker) note(w string, n *Note) {
	for _, f := range []struct{ col, value string }{
		{"shape", n.Shape}, {"pin", n.Pin}, {"pin_colour", n.PinColor}, {"pin_metal", n.PinMetal},
		{"pin_place", n.PinAt}, {"tape", n.Tape}, {"tail", n.Tail}, {"fold", n.Fold}} {
		c.col(w, "note_tiles", f.col, f.value)
	}
	is := noteWords[n.Shape]
	if is == "" {
		is = n.Shape
	}
	hidden := func(what, only string, set bool) {
		if set {
			c.add(w, "only "+only+" has "+what+", and this note is "+is+"; remove the "+strings.TrimPrefix(strings.TrimPrefix(what, "a "), "an "),
				"decision 4: a hidden value isn't kept")
		}
	}
	if n.Shape != "pinned" {
		hidden("a pin", "a pinned note", n.Pin != "" || n.PinColor != "" || n.PinMetal != "" || n.PinAt != "" || n.Droop)
	} else if n.Droop && n.PinAt != "left" && n.PinAt != "right" {
		c.add(w, "a note droops only when its pin is at the left or the right, not the centre", "decision 4")
	}
	if n.Shape != "taped" {
		hidden("tape", "a taped note", n.Tape != "")
	}
	if n.Shape != "speech" && n.Shape != "thought" {
		hidden("a tail", "a speech or thought bubble", n.Tail != "")
	}
	if n.Shape != "sticky" {
		hidden("a fold", "a sticky note", n.Fold != "")
	}
}

// couldntCheckWords is a check's words for a value HOPS has no rule for: a fault in HOPS.
func couldntCheckWords(what string) string {
	return "HOPS couldn't check its " + what + "; please report this" + plainerr.ReportWithLogs
}

// col checks value against the rule of table.column (the schema's own Col, so the rule is written
// once), in plain words: "its <what> isn't …" (what from words.go, the one set of column words), with the
// rule itself as the detail. An empty value
// ("" or nil) is the default and always allowed.
func (c *checker) col(where, table, column string, value any) {
	if rule, detail := colRefusal(table, column, value); rule != "" {
		c.add(where, rule, detail)
	}
}

// colRefusal is col's words for value against table.column's rule ("" when it keeps the rule), and the detail
// for the log. A number out of its range says the range only where the screen shows that number (shownNumbers), as
// the screen shows it (amountWords): "its check's wait must be from 1 second to 2 minutes". Any other (a place or a
// size on the tab's grid, a place in a list, an inner value) is refused without its numbers, which the admin never
// sees: "its place across the tab isn't one HOPS can use; reload the page and make the change again" (review 3.7b
// re-check R3).
func colRefusal(table, column string, value any) (rule, detail string) {
	what, named := colWords(table, column)
	if !named || innerColumns[column] {
		what = "value"
	}
	cl, ok := schemaCol(table, column)
	if !ok {
		detail := table + "." + column + " has no rule"
		if colsErr != nil {
			detail = "the schema couldn't be built: " + colsErr.Error()
		}
		return couldntCheckWords(what), detail
	}
	var (
		s     string
		f     float64
		isNum bool
	)
	switch v := value.(type) {
	case string:
		if v == "" {
			return
		}
		s = v
	case *int:
		if v == nil {
			return
		}
		f, isNum = float64(*v), true
	case *float64:
		if v == nil {
			return
		}
		f, isNum = *v, true
	}
	amount := columnAmounts[column]
	_, amountShown := columnAmounts[column]
	shown := amountShown || shownNumbers[column]
	cantUse := "its " + what + " isn't one HOPS can use; " + reloadAndRetry
	if what == "value" {
		cantUse = "one of its values isn't one HOPS can use; " + reloadAndRetry
	}
	switch cl.kind {
	case ruleChoice:
		if !slices.Contains(cl.Choices, s) {
			rule = "its " + what + " isn't one HOPS knows; choose another"
		}
	case ruleColour:
		if !IsColour(s) {
			rule = "its " + what + " isn't a colour HOPS can use; choose another"
		}
	case ruleRange:
		switch {
		case isNum && !math.IsNaN(f) && f >= cl.lo && f <= cl.hi:
		case shown:
			rule = "its " + what + " must be from " + amountWords(amount, cl.lo) + " to " + amountWords(amount, cl.hi)
		default:
			rule = cantUse
		}
	case ruleAtLeast:
		switch {
		case isNum && !math.IsNaN(f) && f >= cl.lo:
		case shown:
			rule = "its " + what + " must be at least " + amountWords(amount, cl.lo)
		default:
			rule = cantUse
		}
	case ruleLength:
		switch n := float64(utf8.RuneCountInString(s)); {
		case n >= cl.lo && n <= cl.hi:
		case shown:
			rule = "its " + what + " must be from " + counted.Text(int(cl.lo)) + " to " + counted.Text(int(cl.hi)) +
				" characters long"
		default:
			rule = cantUse
		}
	case ruleNotBlank:
		if strings.Trim(s, " ") == "" {
			rule = "its " + what + " can't be only spaces"
		}
	}
	if rule == "" {
		return "", ""
	}
	return rule, ruleDetail(cl.CheckName(table), value)
}

// ruleDetail is the one form of a refusal's detail for the log: the rule broken, as the schema names it where it
// has one ("folders.max_cols: from 1 to 12"), and the value given: "folders.max_cols: from 1 to 12 (given 13)".
func ruleDetail(rule string, given any) string {
	return rule + " (given " + trunc(fmt.Sprint(valueText(given))) + ")"
}

// colDetail is ruleDetail for value against table.column's rule; a column with no rule of its own is one a save
// needs filled in ("needed").
func colDetail(table, column string, value any) string {
	if cl, ok := schemaCol(table, column); ok && cl.Rule != "" {
		return ruleDetail(cl.CheckName(table), value)
	}
	return ruleDetail(table+"."+column+": needed", value)
}

// valueText is a value as a detail shows it: a number as itself, a text as itself unless it is empty or holds a
// character that isn't printable (a tab, a line break), which is quoted, so a detail is never blank and never breaks
// a log line.
func valueText(v any) any {
	switch x := v.(type) {
	case *int:
		return *x
	case *float64:
		return *x
	case string:
		if x == "" || strings.IndexFunc(x, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
			return strconv.Quote(x)
		}
	}
	return v
}

// shownNumbers are the columns, besides columnAmounts' (opacities, waits and times), whose number the screen shows or
// the admin types, so a refusal may say their range (colRefusal): the overlay's blur (its slider shows 0 to 20), a
// folder's most tiles across and down a page (its handle shows them), status codes, ports and the addresses of
// trusted proxies. A place or size on the tab's grid, a place in a list and an inner value are not here: the
// screen never shows their numbers (Ruling R4: no grid units; R29).
var shownNumbers = map[string]bool{
	"overlay_blur": true, "max_cols": true, "max_rows": true, "from_code": true, "to_code": true, "port": true,
	"cidr": true,
}

// innerColumns are columns whose words name something the admin never sees ("inner reference"): a refusal says
// "one of its values" instead (R29).
var innerColumns = map[string]bool{"id": true}

// IsColour is the colour rule a save checks: #rgb or #rrggbb, lower case. The imports from other dashboards use it
// too (converters.importColour), so an import never brings in a colour a save would refuse.
func IsColour(s string) bool {
	if len(s) != 4 && len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, r := range s[1:] {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

var (
	colsOnce sync.Once
	cols     map[string]Col
	colsErr  error // the schema couldn't be built: every check then says so
)

// schemaCol is the schema's column table.column.
func schemaCol(table, column string) (Col, bool) {
	colsOnce.Do(func() {
		cols = map[string]Col{}
		tables, err := Schema()
		if err != nil {
			colsErr = err
			return
		}
		for _, t := range tables {
			for _, cl := range t.Cols {
				cols[t.Name+"."+cl.Name] = cl
			}
		}
	})
	cl, ok := cols[table+"."+column]
	return cl, ok
}

// Where words: a thing named by its name, never its id.

func tabWhere(t *Tab) string { return fmt.Sprintf("the %q tab", nameOr(t.Name)) }

// itemWhere names a tile or folder with its folder, when it is inside one (b4w B4: a tile in a folder was named by its
// tab alone), and its tab: `the tile "A" in the folder "Media" on the "Main" tab`. folder is the one it is directly
// inside; nil on the tab.
func itemWhere(t *Tab, folder, it *Item) string {
	in := ""
	if folder != nil {
		in = fmt.Sprintf(" in the folder %q", nameOr(folder.Name))
	}
	return fmt.Sprintf("the %s %q%s on the %q tab", kindWord(it.Kind), nameOr(it.Name), in, nameOr(t.Name))
}

// innermost is the folder an item is directly inside, from Walk's chain of folders; nil on the tab.
func innermost(folders []*Item) *Item {
	if len(folders) == 0 {
		return nil
	}
	return folders[len(folders)-1]
}

func nameOr(s string) string {
	return trunc(configdoc.Untitled(s))
}

// trunc keeps a name or value short enough to read in a message.
func trunc(s string) string {
	r := []rune(s)
	if len(r) > 60 {
		return string(r[:57]) + "…"
	}
	return s
}
