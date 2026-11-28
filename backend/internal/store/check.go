package store

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
)

// Problem is one reason a dashboard is refused: which thing, and which rule, in plain words (R2).
type Problem struct {
	Where string // e.g. the tile "Plex" on the "Home" tab
	Rule  string // e.g. its size must be one of small, smallplus, medium, mediumplus, large
}

// Refusal is a dashboard the model or the database refused, with every reason found. Nothing was
// changed.
type Refusal struct{ Problems []Problem }

func (r *Refusal) Error() string {
	parts := make([]string, len(r.Problems))
	for i, p := range r.Problems {
		parts[i] = p.Where + ": " + p.Rule
	}
	return "couldn't save the dashboard, nothing was changed: " + strings.Join(parts, "; ")
}

// maxProblems is the most reasons a refusal lists; more are counted, never dropped silently.
const maxProblems = 20

// checker gathers problems.
type checker struct {
	problems []Problem
	more     int
}

func (c *checker) add(where, format string, args ...any) {
	if len(c.problems) >= maxProblems {
		c.more++
		return
	}
	c.problems = append(c.problems, Problem{where, fmt.Sprintf(format, args...)})
}

func (c *checker) err() error {
	if len(c.problems) == 0 {
		return nil
	}
	if c.more > 0 {
		c.problems = append(c.problems, Problem{"and", fmt.Sprintf("%d more problems like these", c.more)})
	}
	return &Refusal{Problems: c.problems}
}

// Bounds on one dashboard, as configdoc's (MaxTabs, MaxDashboardNodes, MaxNestingDepth): copies for
// now; configdoc goes in phase 3.12.
const (
	MaxTabs           = 200
	MaxDashboardNodes = 5000
	MaxNestingDepth   = 12
	MaxSlides         = 200 // the most pictures in one slideshow (slideshow_pictures.position 0..199)
)

// CheckDashboard is every rule a dashboard must keep before it is saved (design §4.3 step 1): the tables'
// own rules, said in plain words naming the item; decision 4 (a value another choice hides is
// refused here; the editor drops it at Save, phase 3.2); and the layout rules the database can't
// hold (design §2.3, layout.go). It changes nothing. A refusal is a *Refusal.
func CheckDashboard(d *Dashboard) error { return checkDashboard(d, nil) }

// checkDashboard is CheckDashboard; kept is the stored open box of each tab-level folder, for the
// layout rule that keeps a folder left at the size it was stored (layout_rules.go).
func checkDashboard(d *Dashboard, kept map[string]Placement) error {
	c := &checker{}
	if d == nil {
		c.add("the dashboard", "there is no dashboard to save")
		return c.err()
	}
	if len(d.Tabs) > MaxTabs {
		c.add("the dashboard", "it has more than %d tabs (the limit for one dashboard)", MaxTabs)
		return c.err()
	}
	if msg := boundsProblem(d); msg != "" {
		c.add("the dashboard", "%s", msg)
		return c.err()
	}
	c.dashboard(d)
	tabIDs, itemIDs := map[string]bool{}, map[string]bool{}
	for _, t := range d.Tabs {
		if t == nil {
			c.add("the dashboard", "one of its tabs is empty")
			continue
		}
		w := tabWhere(t)
		c.id(w, "tabs", t.ID, tabIDs)
		c.look(w, "tabs", t.Look)
		c.background(w, t.Background)
		c.items(t, nil, t.Items, itemIDs)
	}
	checkLayout(d, c, kept)
	return c.err()
}

// boundsProblem is the first bound d crosses, or "".
func boundsProblem(d *Dashboard) string {
	count := 0
	var walk func(items []*Item, depth int) string
	walk = func(items []*Item, depth int) string {
		for _, it := range items {
			count++
			if count > MaxDashboardNodes {
				return fmt.Sprintf("it has more than %d tiles and folders (the limit for one dashboard)", MaxDashboardNodes)
			}
			if depth > MaxNestingDepth {
				return fmt.Sprintf("its folders are nested more than %d deep (the limit)", MaxNestingDepth)
			}
			if it != nil && it.Folder != nil {
				if msg := walk(it.Folder.Items, depth+1); msg != "" {
					return msg
				}
			}
		}
		return ""
	}
	for _, t := range d.Tabs {
		if t != nil {
			if msg := walk(t.Items, 1); msg != "" {
				return msg
			}
		}
	}
	return ""
}

func (c *checker) dashboard(d *Dashboard) {
	w := "the dashboard"
	if strings.TrimSpace(d.Name) != "" {
		w = fmt.Sprintf("the dashboard %q", d.Name)
	}
	c.col(w, "dashboards", "id", "its id", d.ID)
	if strings.TrimSpace(d.Name) == "" {
		c.add(w, "it needs a name")
	}
	if !strings.HasPrefix(d.Path, "/") || len(d.Path) < 2 || strings.HasPrefix(d.Path, "//") {
		c.add(w, "its address must start with one / and have more after it, such as /home")
	}
	c.col(w, "dashboards", "new_item_size", "its size for new tiles", d.NewItemSize)
	c.col(w, "dashboards", "header_left_text", "its header's left text", d.Header.LeftText)
	c.col(w, "dashboards", "header_title", "its header's title choice", d.Header.Title)
	if d.Header.Title != "own" && d.Header.TitleText != "" {
		c.add(w, "its header has its own title text, but the title is set to show %s (decision 4: a hidden value isn't kept)",
			map[string]string{"": "the dashboard's name", "none": "no title"}[d.Header.Title])
	}
	s := d.Settings
	if s.StatusChecksEnabled != nil && *s.StatusChecksEnabled {
		c.add(w, "its status checks can follow the global setting or be turned off, never turned on here")
	}
	c.col(w, "dashboards", "status_interval_minutes", `its "Check every"`, s.StatusCheckIntervalMinutes)
	c.col(w, "dashboards", "status_timeout_seconds", `its "Wait for an answer for"`, s.StatusCheckTimeoutSeconds)
	c.col(w, "dashboards", "edit_idle_minutes", `its "Leave edit mode after"`, s.EditIdleTimeoutMinutes)
	c.background(w, d.Background)
}

func (c *checker) id(where, table, id string, seen map[string]bool) {
	if id == "" {
		c.add(where, "it has no id")
		return
	}
	if len(id) > 100 {
		c.add(where, "its id is longer than 100 characters")
	}
	if seen[id] {
		c.add(where, "its id %q is used twice on this dashboard", trunc(id))
	}
	seen[id] = true
}

func (c *checker) look(where, table string, l Look) {
	c.iconRef(where, "its icon", l.Icon)
	c.col(where, table, "icon_backing", "its icon's backing colour", l.IconBgColor)
	c.col(where, table, "colour", "its colour", l.Color)
	c.col(where, table, "opacity", "its opacity", l.Opacity)
	c.col(where, table, "text_opacity", "its text opacity", l.TextOpacity)
	c.col(where, table, "icon_opacity", "its icon opacity", l.IconOpacity)
	c.col(where, table, "text_colour", "its text colour", l.TextColor)
}

func (c *checker) iconRef(where, what, ref string) {
	if ref == "" || ref == "none" || isIconKey(ref) {
		return
	}
	if _, ok := parseYours(ref); ok {
		return
	}
	c.add(where, "%s %q isn't a built-in icon or one of yours", what, trunc(ref))
}

func (c *checker) pictureRef(where, what, ref string) {
	if isBackgroundKey(ref) {
		return
	}
	if _, ok := parseYours(ref); ok {
		return
	}
	c.add(where, "%s %q isn't a built-in background or one of yours", what, trunc(ref))
}

func (c *checker) background(where string, b *Background) {
	if b == nil {
		return
	}
	w := where + "'s background"
	if !slices.Contains(BackgroundKinds, b.Kind) {
		c.add(w, "its kind must be one of %s", strings.Join(BackgroundKinds, ", "))
		return
	}
	hidden := func(what string, set bool) {
		if set {
			c.add(w, "a %s background has no %s (decision 4: a hidden value isn't kept)", b.Kind, what)
		}
	}
	switch b.Kind {
	case BackgroundColour:
		if b.Color == "" {
			c.add(w, "a colour background needs its colour")
		}
		hidden("picture", b.Picture != "")
		hidden("slideshow pictures", len(b.Images) > 0)
		hidden("fit", b.Fit != "")
		hidden("overlay", b.OverlayOpacity != nil || b.OverlayBlur != nil)
	case BackgroundPicture:
		if b.Picture == "" {
			c.add(w, "a picture background needs its picture")
		} else {
			c.pictureRef(w, "its picture", b.Picture)
		}
		hidden("colour", b.Color != "")
		hidden("slideshow pictures", len(b.Images) > 0)
	case BackgroundSlideshow:
		hidden("colour", b.Color != "")
		hidden("single picture", b.Picture != "")
		if len(b.Images) > MaxSlides {
			c.add(w, "a slideshow can hold at most %d pictures; it has %d", MaxSlides, len(b.Images))
		}
		for _, ref := range b.Images {
			c.pictureRef(w, "its slideshow picture", ref)
		}
	}
	if b.Kind != BackgroundSlideshow {
		hidden("time per picture", b.Interval != nil)
		hidden("transition", b.Transition != "" || b.TransitionDuration != nil)
	}
	c.col(w, "background_choices", "colour", "its colour", b.Color)
	c.col(w, "background_choices", "opacity", "its opacity", b.Opacity)
	c.col(w, "background_choices", "fit", "its fit", b.Fit)
	c.col(w, "background_choices", "overlay_opacity", "its overlay's opacity", b.OverlayOpacity)
	c.col(w, "background_choices", "overlay_blur", "its overlay's blur", b.OverlayBlur)
	c.col(w, "background_choices", "slide_seconds", "its time per picture, in seconds,", b.Interval)
	c.col(w, "background_choices", "transition", "its transition", b.Transition)
	c.col(w, "background_choices", "transition_seconds", "its transition time, in seconds,", b.TransitionDuration)
}

func (c *checker) items(tab *Tab, folder *Item, items []*Item, seen map[string]bool) {
	for _, it := range items {
		if it == nil {
			c.add(tabWhere(tab), "one of its tiles is empty")
			continue
		}
		w := itemWhere(tab, it)
		c.id(w, "items", it.ID, seen)
		c.item(w, tab, folder, it)
		if it.Folder != nil {
			c.items(tab, it, it.Folder.Items, seen)
		}
	}
}

func (c *checker) item(w string, tab *Tab, folder *Item, it *Item) {
	parts := map[string]bool{KindFolder: it.Folder != nil, KindLink: it.Link != nil, KindNote: it.Note != nil,
		KindScript: it.Script != nil}
	if !slices.Contains(ItemKinds, it.Kind) {
		c.add(w, "its kind must be one of %s", strings.Join(ItemKinds, ", "))
		return
	}
	for kind, set := range parts {
		if set != (kind == it.Kind) {
			if set {
				c.add(w, "it is a %s but carries a %s's settings", kindWord(it.Kind), kindWord(kind))
			} else {
				c.add(w, "it is a %s but has no %s settings", kindWord(it.Kind), kindWord(kind))
			}
		}
	}
	if folder == nil && it.Placement == nil {
		c.add(w, "it is on a tab but has no place on the tab's grid")
	}
	if folder != nil && it.Placement != nil {
		c.add(w, "it is inside a folder, so it has no place of its own on the grid (a folder's items are in order)")
	}
	c.col(w, "items", "size", "its size", it.Size)
	c.look(w, "items", it.Look)
	switch {
	case it.Folder != nil:
		f := it.Folder
		c.col(w, "folders", "content_size", "its contents' size", f.ContentSize)
		c.col(w, "folders", "item_sizing", "its item sizing", f.ItemSizing)
		c.col(w, "folders", "shape", "its shape", f.Shape)
		c.col(w, "folders", "tab_position", "its tab's position", f.TabPosition)
		c.col(w, "folders", "minimised_icon", "its closed picture", f.MinimisedIcon)
		if f.MaxTiles != nil {
			if folder == nil {
				c.add(w, "a folder on a tab has no most-per-page (only a folder inside a folder has one; decision 4)")
			}
			c.col(w, "folders", "max_cols", "its most columns per page", &f.MaxTiles.Cols)
			c.col(w, "folders", "max_rows", "its most rows per page", &f.MaxTiles.Rows)
		}
		c.background(w, f.Background)
	case it.Link != nil:
		l := it.Link
		c.col(w, "link_tiles", "url", "its address", l.URL)
		if l.URL == "" {
			c.add(w, "it needs an address")
		}
		c.col(w, "link_tiles", "away_url", "its away address", l.AwayURL)
		c.col(w, "link_tiles", "open_mode", "how it opens", l.OpenMode)
		if !l.StatusCheck && (l.TimeoutSeconds != nil || l.MustContain != "" || len(l.UpCodes) > 0) {
			c.add(w, "its status check is off, so it keeps no check rules (decision 4: a hidden value isn't kept)")
		}
		c.col(w, "link_tiles", "check_timeout_seconds", "its check's wait, in seconds,", l.TimeoutSeconds)
		from := map[int]bool{}
		for _, r := range l.UpCodes {
			if r.From < 100 || r.To > 599 || r.From > r.To {
				c.add(w, "its status codes %d-%d must run upwards, from 100 to 599", r.From, r.To)
			}
			if from[r.From] {
				c.add(w, "its status codes start at %d twice", r.From)
			}
			from[r.From] = true
		}
	case it.Note != nil:
		c.note(w, it)
	case it.Script != nil:
		s := it.Script
		if s.Computer == "" {
			c.add(w, "it needs a computer to run on")
		}
		if n := len([]rune(s.Action)); n < 1 || n > 200 || strings.ContainsAny(s.Action, `/\`) {
			c.add(w, `its script's name must be 1 to 200 characters, with no / or \`)
		}
		c.col(w, "script_tiles", "when_clicked", "what clicking it does", s.WhenClicked)
		if s.WhenClicked == "" {
			c.add(w, "it needs what clicking it does (run, or ask first)")
		}
		c.col(w, "script_tiles", "stop_after_minutes", "its stop-after time, in minutes,", s.StopAfterMinutes)
	}
}

// note checks a note's own values, and decision 4: each only where its shape uses it.
func (c *checker) note(w string, it *Item) {
	n := it.Note
	for _, f := range []struct {
		col, what, value string
	}{{"shape", "its shape", n.Shape}, {"pin", "its pin", n.Pin}, {"pin_colour", "its pin's colour", n.PinColor},
		{"pin_metal", "its pin's metal", n.PinMetal}, {"pin_place", "its pin's place", n.PinAt},
		{"tape", "its tape", n.Tape}, {"tail", "its tail", n.Tail}, {"fold", "its fold", n.Fold}} {
		c.col(w, "note_tiles", f.col, f.what, f.value)
	}
	shape := n.Shape
	if shape == "" {
		shape = "rounded"
	}
	hidden := func(what string, set bool, belongs string) {
		if set {
			c.add(w, "it is a %s note, and %s only belongs on %s (decision 4: a hidden value isn't kept)", shape, what, belongs)
		}
	}
	if n.Shape != "pinned" {
		hidden("a pin", n.Pin != "" || n.PinColor != "" || n.PinMetal != "" || n.PinAt != "" || n.Droop, "a pinned note")
	} else if n.Droop && n.PinAt != "left" && n.PinAt != "right" {
		c.add(w, "a note droops only when its pin is at the left or the right, not the centre (decision 4)")
	}
	if n.Shape != "taped" {
		hidden("tape", n.Tape != "", "a taped note")
	}
	if n.Shape != "speech" && n.Shape != "thought" {
		hidden("a tail", n.Tail != "", "a speech or thought bubble")
	}
	if n.Shape != "sticky" {
		hidden("a fold", n.Fold != "", "a sticky note")
	}
}

// col checks value against the rule of table.column (the schema's own Col, so the rule is written
// once), saying it in words: "<what> must be <rule>". An empty value ("" or nil) is the default and
// always allowed.
func (c *checker) col(where, table, column, what string, value any) {
	cl, ok := schemaCol(table, column)
	if !ok {
		if colsErr != nil {
			c.add(where, "HOPS couldn't check %s, because its own table rules couldn't be built (%v); please report this", what, colsErr)
			return
		}
		c.add(where, "HOPS has no rule for %s (%s.%s); please report this", what, table, column)
		return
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
	case *bool:
		return // a yes/no in Go is always 0 or 1
	}
	good := true
	switch cl.kind {
	case ruleChoice:
		good = slices.Contains(cl.Choices, s)
	case ruleColour:
		good = isColour(s)
	case ruleRange:
		good = isNum && !math.IsNaN(f) && f >= cl.lo && f <= cl.hi
	case ruleAtLeast:
		good = isNum && !math.IsNaN(f) && f >= cl.lo
	case ruleLength:
		n := len([]rune(s))
		good = float64(n) >= cl.lo && float64(n) <= cl.hi
	case ruleNotEmpty, ruleNotBlank:
		good = strings.Trim(s, " ") != "" || cl.kind == ruleNotEmpty
	}
	if !good {
		c.add(where, "%s must be %s", what, cl.Rule)
	}
}

// isColour is the colour rule: #rgb or #rrggbb, lower case.
func isColour(s string) bool {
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

func itemWhere(t *Tab, it *Item) string {
	return fmt.Sprintf("the %s %q on the %q tab", kindWord(it.Kind), nameOr(it.Name), nameOr(t.Name))
}

func nameOr(s string) string {
	if strings.TrimSpace(s) == "" {
		return "Untitled"
	}
	return trunc(s)
}

// trunc keeps a name or value short enough to read in a message.
func trunc(s string) string {
	r := []rune(s)
	if len(r) > 60 {
		return string(r[:57]) + "…"
	}
	return s
}
