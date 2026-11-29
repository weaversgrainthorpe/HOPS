package store

import (
	"errors"
	"fmt"
	"math"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// The converter (design §5; plan phase 2.1): today's dashboards document, in any released form, into
// the model, with every change listed (design §5.3).
//
//   - The middle step is today's in-memory pipeline, unchanged: 2.x through configdoc.MigrateV2WithLayout (MigrateV2Full with its closing layout report),
//     3.0/3.1 (layout 2) through configdoc.UpgradeLayout, each checked by its own verifier, to today's
//     3.2 form (layout 3). 3.2 development data enters there (decision 11). R22: no other form has
//     code of its own.
//   - The last step (ConvertDocument) turns that one form into the model: kinds; icons and
//     backgrounds to pointers, a picture of yours through the one door (pictures.go); backgrounds to
//     choices; decision 4's hidden values dropped; the 2.x leftovers removed; an old folder colour
//     background turned into the folder's colour (ruling "folder colour"); colours to #rgb/#rrggbb or
//     dropped; values clamped. Every one is a Change (convert_words.go): nothing is dropped quietly
//     (R2). Every key of the document is taken as it is read, and a key nobody read is listed as a
//     setting HOPS doesn't know.
//   - It never fetches (R1, tenet 10): a picture at another website is whatever the one-time pass
//     (Task 195's rules; plan phase 2.3) copied in beforehand, which OldPictures says.
//   - A dashboard it can't repair is refused, in plain words, before anything uses it: the result is
//     checked with CheckDashboard, the rules a Save keeps. Pictures go in through the caller's
//     WithPictures transaction, so a refusal rolls them back too: never half written.
//
// Unwired: nothing in HOPS calls it yet (phase 2.4 runs it at start-up, 3.9 on an import).

// OldPicture is a picture an old reference points at.
type OldPicture struct {
	Bytes []byte
	// Name is its entry's name, if the old data had one; empty: the file's name is used.
	Name string
}

// OldPictures finds what an old picture reference points at, without fetching anything: a picture
// of yours in the old data folder ("/icons/upload-1.png", "/backgrounds/a.jpg"), or a picture at
// another website that the one-time pass copied in. list is "icons" or "backgrounds". found false:
// it isn't there (the picture is removed and listed). err: it couldn't look, which is never "it isn't
// there" (R2); the conversion stops.
type OldPictures interface {
	Picture(list, ref string) (pic OldPicture, found bool, err error)
}

// Converted is a document as the model, and every change made on the way.
type Converted struct {
	Dashboards []*Dashboard // in the dashboards list's order (Position set)
	Changes    []Change
}

// ConvertAny converts a dashboards document of any released form (2.x, 3.0/3.1, or 3.2's own): the
// middle step (CurrentForm), then ConvertDocument. It doesn't change doc.
func ConvertAny(doc configdoc.Obj, add *Adder, pics OldPictures) (*Converted, error) {
	current, middle, err := CurrentForm(doc)
	if err != nil {
		return nil, err
	}
	out, err := convertDocument(current, add, pics)
	if err != nil {
		return nil, err
	}
	// The middle step's changes go first, named where the converter found their thing.
	for i := range middle {
		if middle[i].Where == "" && middle[i].ID != "" {
			middle[i].Where = out.whereOf[middle[i].ID]
		}
	}
	// One count of 2.x leftovers: the middle step's and the converter's together.
	var changes []Change
	left := 0
	for _, ch := range append(middle, out.Changes...) {
		if ch.Kind == ChangeLeftovers {
			left += ch.Count
			continue
		}
		changes = append(changes, ch)
	}
	if left > 0 {
		changes = append(changes, Change{Kind: ChangeLeftovers, Count: left})
	}
	out.Changes = changes
	return &out.Converted, nil
}

// ConvertRefusal is data the conversion can't use, with every reason, in plain words; nothing was
// changed (the caller's transaction rolls back any picture brought in).
type ConvertRefusal struct{ Problems []Problem }

// Plain is the refusal for the admin.
func (r *ConvertRefusal) Plain() string {
	parts := make([]string, len(r.Problems))
	for i, p := range r.Problems {
		parts[i] = p.Where + ": " + p.Rule
	}
	return "HOPS couldn't convert your dashboards, so it changed nothing: " + strings.Join(parts, "; ")
}

// Detail is the technical side of each reason.
func (r *ConvertRefusal) Detail() string { return (&Refusal{Problems: r.Problems}).Detail() }

func (r *ConvertRefusal) Error() string { return r.Plain() }

func convertRefusal(where, rule, detail string) *ConvertRefusal {
	return &ConvertRefusal{Problems: []Problem{{Where: where, Rule: rule, Detail: detail}}}
}

// CurrentForm brings doc to today's 3.2 form (layout 3) through configdoc's own steps, unchanged,
// each checked by its own verifier, and lists what they did. A form HOPS doesn't know (a newer
// HOPS's data) is refused, nothing changed.
func CurrentForm(doc configdoc.Obj) (configdoc.Obj, []Change, error) {
	var out []Change
	if !configdoc.IsV3(doc) {
		if v, has := doc["schemaVersion"]; has && v != nil && fmt.Sprint(v) != "2" {
			return nil, nil, convertRefusal("the data", "it is from a HOPS this one doesn't know (perhaps a newer one), so HOPS left it as it is",
				"schemaVersion "+trunc(fmt.Sprint(v)))
		}
		v3, renames, sizes, lu, err := configdoc.MigrateV2WithLayout(doc)
		if err == nil {
			err = configdoc.VerifyMigrationFull(doc, v3, renames, sizes)
		}
		if err != nil {
			return nil, nil, convertRefusal("the HOPS 2 data", "HOPS couldn't convert it, so it left it as it is", err.Error())
		}
		for _, r := range renames {
			out = append(out, Change{Kind: ChangeRenamed, ID: r.NewID, Old: r.OldID, New: r.NewID, Field: "id"})
		}
		for _, s := range sizes {
			out = append(out, Change{Kind: ChangeSizeSet, ID: s.TileID, Old: fmt.Sprint(s.OldSize), New: "medium", Field: "size"})
		}
		out = append(out, layoutChanges(lu)...) // the converter's closing layout upgrade (NC3)
		doc = v3
	}
	v, ok := configdoc.LayoutVersionOf(doc)
	switch {
	case ok && v == configdoc.LayoutVersion:
		return doc, out, nil
	case ok && v == configdoc.UpgradesFromLayoutVersion:
		up, lu, err := configdoc.UpgradeLayout(doc)
		if err == nil {
			err = configdoc.VerifyLayoutUpgrade(doc, up)
		}
		if err != nil {
			return nil, nil, convertRefusal("the HOPS 3.0 or 3.1 data", "HOPS couldn't convert it, so it left it as it is", err.Error())
		}
		return up, append(out, layoutChanges(lu)...), nil
	}
	return nil, nil, convertRefusal("the data", "its layout is from a HOPS this one doesn't know (perhaps a newer one), so HOPS left it as it is",
		"layoutVersion "+trunc(fmt.Sprint(doc[configdoc.LayoutVersionKey])))
}

// layoutChanges lists what UpgradeLayout did. Its 2.x leftovers join the converter's count.
func layoutChanges(lu configdoc.LayoutUpgrade) []Change {
	var out []Change
	for _, g := range lu.FoldersGrown {
		out = append(out, Change{Kind: ChangeFolderGrown, ID: g.FolderID, Field: "placement",
			Old: fmt.Sprintf("%d×%d", g.OldW, g.OldH), New: fmt.Sprintf("%d×%d", g.NewW, g.NewH)})
	}
	if lu.InnerFoldersClosed > 0 {
		out = append(out, Change{Kind: ChangeInnerClosed, Count: lu.InnerFoldersClosed})
	}
	if lu.TextColorsCleared > 0 {
		out = append(out, Change{Kind: ChangeTextColourCleared, Count: lu.TextColorsCleared})
	}
	if lu.LegacyKeysCleared > 0 {
		out = append(out, Change{Kind: ChangeLeftovers, Count: lu.LegacyKeysCleared})
	}
	return out
}

// conversion is ConvertDocument's result with what ConvertAny needs besides.
type conversion struct {
	Converted
	whereOf map[string]string // an id → its Where words
}

// ConvertDocument converts a 3.2-form (layout 3) document: see the top of this file. Pictures of yours
// go in through add (the caller's WithPictures transaction); built-ins are keys.
func ConvertDocument(doc configdoc.Obj, add *Adder, pics OldPictures) (*Converted, error) {
	out, err := convertDocument(doc, add, pics)
	if err != nil {
		return nil, err
	}
	return &out.Converted, nil
}

func convertDocument(doc configdoc.Obj, add *Adder, pics OldPictures) (*conversion, error) {
	if v, ok := configdoc.LayoutVersionOf(doc); !configdoc.IsV3(doc) || !ok || v != configdoc.LayoutVersion {
		return nil, convertRefusal("the data", "it isn't in HOPS 3.2's form, so it can't be converted here; "+reloadAndRetry,
			"want schemaVersion 3, layoutVersion 3")
	}
	if err := configdoc.VerifyIDs(doc); err != nil {
		return nil, convertRefusal("the data", "it isn't laid out the way HOPS 3.2 keeps it (Details say where), so HOPS left it as it is",
			err.Error())
	}
	c := &converter{add: add, pics: pics, done: map[string]resolved{}, whereOf: map[string]string{}, noAddress: map[string]bool{}}
	top := c.open("the data", "", doc)
	top.take("schemaVersion")
	top.take(configdoc.LayoutVersionKey)
	for _, g := range configdoc.V2GlobalsNotCarried(doc) {
		value := g.Value
		if g.Setting == configdoc.V2CustomCSS {
			value = "your own style sheet" // never the CSS itself
		} else if g.Dashboard != "" {
			value += fmt.Sprintf(", the dashboard %q", trunc(g.Dashboard))
		}
		c.changes = append(c.changes, Change{Kind: ChangeV2Setting, What: v2SettingWords[g.Setting], Old: value, Field: g.Setting})
	}
	top.take("theme") // HOPS 2's own: listed above when not at HOPS 2's default
	top.take("settings")
	list, _ := top.take("dashboards").([]any)
	type ranked struct {
		d     *Dashboard
		order float64
		i     int
	}
	var all []ranked
	paths := map[string]bool{}
	var pathless []*Dashboard
	for i, x := range list {
		o, _ := x.(configdoc.Obj)
		d, order, err := c.dashboard(o, paths)
		if err == nil {
			err = c.failed
		}
		if err != nil {
			return nil, err
		}
		if d.Path == "" {
			pathless = append(pathless, d)
		}
		all = append(all, ranked{d, order, i})
	}
	// A dashboard with no address of its own opened at /<its id> (the routes look for an address, then an
	// id), so that is its address now, where no other dashboard has it.
	for _, d := range pathless {
		p := "/" + d.ID
		if paths[p] {
			return nil, convertRefusal(dashWhere(d), "it has no address, and the one it opened at ("+trunc(p)+") is another dashboard's; give it an address, then try again", "")
		}
		paths[p] = true
		d.Path = p
		c.changes = append(c.changes, Change{Kind: ChangeAddressGiven, Where: dashWhere(d), ID: d.ID, Field: "path",
			Why: c.pathWhy[d.ID], New: p})
	}
	top.done()
	if c.leftovers > 0 {
		c.changes = append(c.changes, Change{Kind: ChangeLeftovers, Count: c.leftovers})
	}
	// Dashboards in today's order: by order where it is a number, the document's order otherwise.
	sort.SliceStable(all, func(a, b int) bool { return all[a].order < all[b].order })
	out := &conversion{whereOf: c.whereOf}
	for i, r := range all {
		r.d.Position = i
		if err := checkDashboardWith(r.d, nil, func(id string) bool { return c.noAddress[id] }); err != nil {
			var refused *Refusal
			if errors.As(err, &refused) {
				return nil, &ConvertRefusal{Problems: refused.Problems}
			}
			return nil, err
		}
		out.Dashboards = append(out.Dashboards, r.d)
	}
	out.Changes = c.changes
	return out, nil
}

var v2SettingWords = map[string]string{
	configdoc.V2ThemeMode:    `"Theme"`,
	configdoc.V2CustomCSS:    `"Custom CSS"`,
	configdoc.V2SearchHotkey: `"Search hotkey"`,
	configdoc.V2DefaultView:  `"Default view"`,
}

type converter struct {
	add       *Adder
	pics      OldPictures
	done      map[string]resolved // list+old reference → what it became
	changes   []Change
	leftovers int
	whereOf   map[string]string
	pathWhy   map[string]string
	dash      string          // the dashboard being converted, in words
	failed    error           // the first failure (couldn't look for a picture, the door failed): the conversion stops
	noAddress map[string]bool // the link tiles with no address in the old data (kept, listed)
}

// resolved is an old picture reference, converted once however often it is used.
type resolved struct {
	ref    string // the new pointer; "" = removed
	change Change // what happened, if anything (Where and What filled per use)
}

func (c *converter) note(ch Change) { c.changes = append(c.changes, ch) }

// rd is one object of the document being read: each key is taken out as it is read; done lists what
// nobody read.
type rd struct {
	c         *converter
	where, id string
	o         configdoc.Obj
}

func (c *converter) open(where, id string, o configdoc.Obj) *rd {
	cp := configdoc.Obj{}
	for k, v := range o {
		cp[k] = v
	}
	return &rd{c, where, id, cp}
}

func (x *rd) take(k string) any {
	v := x.o[k]
	delete(x.o, k)
	return v
}

// done lists each key nobody read as a setting HOPS doesn't know.
func (x *rd) done() {
	var left []string
	for k := range x.o {
		left = append(left, k)
	}
	sort.Strings(left)
	for _, k := range left {
		x.c.note(Change{Kind: ChangeUnknownField, Where: x.where, ID: x.id, Field: k, Old: k})
	}
}

// unknown lists a value HOPS doesn't know or of the wrong type, removed.
func (x *rd) unknown(field, what string, v any) {
	x.c.note(Change{Kind: ChangeUnknownValue, Where: x.where, ID: x.id, Field: field, What: what, Old: shown(v)})
}

// hidden lists a value decision 4 doesn't keep.
func (x *rd) hidden(field, what, why string, v any) {
	x.c.note(Change{Kind: ChangeHidden, Where: x.where, ID: x.id, Field: field, What: what, Why: why, Old: shown(v)})
}

// leftover counts a 2.x leftover removed, when it is there at all.
func (x *rd) leftover(k string) {
	if v, has := x.o[k]; has {
		delete(x.o, k)
		if v != nil {
			x.c.leftovers++
		}
	}
}

// shown is a value as the admin can read it.
func shown(v any) string {
	switch t := v.(type) {
	case nil:
		return "nothing"
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		if t {
			return "on"
		}
		return "off"
	}
	return trunc(fmt.Sprint(v))
}

// empty: a value that holds nothing (nil, "", false, an empty list, or an object of such values), so
// dropping it loses nothing.
func empty(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return t == ""
	case bool:
		return !t
	case []any:
		return len(t) == 0
	case configdoc.Obj:
		for _, e := range t {
			if !empty(e) {
				return false
			}
		}
		return true
	}
	return false
}

// text is key's text; a value of another type is listed and read as "".
func (x *rd) text(k, what string) string {
	v := x.take(k)
	s, ok := v.(string)
	if v != nil && !ok {
		x.unknown(k, what, v)
	}
	return s
}

// flag is key's yes/no; absent or null is def; another type is listed and read as def.
func (x *rd) flag(k, what string, def bool) bool {
	v := x.take(k)
	b, ok := v.(bool)
	if !ok {
		if v != nil {
			x.unknown(k, what, v)
		}
		return def
	}
	return b
}

// sub is key's object, read as its own rd; another type is listed.
func (x *rd) sub(k, where string) *rd {
	v := x.take(k)
	o, ok := v.(configdoc.Obj)
	if !ok {
		if v != nil {
			x.unknown(k, "its "+k, v)
		}
		return nil
	}
	return x.c.open(where, x.id, o)
}

// choice is key's value when it is one of table.column's choices; anything else is listed and removed.
func (x *rd) choice(k, table, column string) string {
	what := whatOf(table, column)
	s := x.text(k, what)
	if s == "" {
		return ""
	}
	cl, _ := schemaCol(table, column)
	if !slices.Contains(cl.Choices, s) {
		x.unknown(k, what, s)
		return ""
	}
	return s
}

func whatOf(table, column string) string {
	w, ok := colWords(table, column)
	if !ok {
		w = column
	}
	return "its " + w
}

// number is key's number, brought inside table.column's limits (listed); not a number: listed,
// removed. whole: the column holds whole numbers, so it is rounded (listed).
func (x *rd) number(k, table, column string, whole bool) *float64 {
	v := x.take(k)
	if v == nil {
		return nil
	}
	what := whatOf(table, column)
	f, ok := v.(float64)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		x.unknown(k, what, v)
		return nil
	}
	if whole && f != math.Round(f) {
		r := math.Round(f)
		x.c.note(Change{Kind: ChangeRounded, Where: x.where, ID: x.id, Field: k, What: what, Old: shown(f), New: shown(r)})
		f = r
	}
	cl, _ := schemaCol(table, column)
	in := f
	switch cl.kind {
	case ruleRange:
		in = math.Min(math.Max(f, cl.lo), cl.hi)
	case ruleAtLeast:
		in = math.Max(f, cl.lo)
	}
	if in != f {
		x.c.note(Change{Kind: ChangeClamped, Where: x.where, ID: x.id, Field: k, What: what, Old: shown(f), New: shown(in)})
	}
	return &in
}

func (x *rd) float(k, table, column string) *float64 { return x.number(k, table, column, false) }

func (x *rd) int(k, table, column string) *int {
	f := x.number(k, table, column, true)
	if f == nil {
		return nil
	}
	i := int(*f)
	return &i
}

// colour is key's colour in HOPS's one way (#rgb or #rrggbb, lower case): written another way it is
// rewritten (listed); one HOPS can't read is removed (listed).
func (x *rd) colour(k, what string) string {
	s := x.text(k, what)
	return x.c.colourOf(x, k, what, s)
}

func (c *converter) colourOf(x *rd, k, what, s string) string {
	if s == "" {
		return ""
	}
	n := strings.ToLower(strings.TrimSpace(s))
	if !isColour(n) {
		c.note(Change{Kind: ChangeColourDropped, Where: x.where, ID: x.id, Field: k, What: what, Old: s})
		return ""
	}
	if n != s {
		c.note(Change{Kind: ChangeColourWritten, Where: x.where, ID: x.id, Field: k, What: what, Old: s, New: n})
	}
	return n
}

// ---- dashboards -------------------------------------------------------------------------------

func (c *converter) dashboard(o configdoc.Obj, paths map[string]bool) (*Dashboard, float64, error) {
	id, _ := o["id"].(string)
	name, _ := o["name"].(string)
	d := &Dashboard{ID: id, Name: name, Revision: 1, Tabs: []*Tab{}}
	c.dash = dashWhere(d)
	x := c.open(c.dash, id, o)
	c.whereOf[id] = c.dash
	x.take("id")
	d.Name = x.text("name", "its name")
	if strings.TrimSpace(d.Name) == "" {
		return nil, 0, convertRefusal(c.dash, "it has no name; give it one, then try again", "dashboard "+trunc(id))
	}
	x.take("revision") // the stored revision starts again at 1
	order := math.Inf(1)
	if f, ok := x.take("order").(float64); ok && !math.IsNaN(f) && !math.IsInf(f, 0) {
		order = f // its place in the list (today's sort key), now its position
	}
	if p := strings.TrimLeft(x.text("path", "its address"), "/"); p != "" {
		p = "/" + p // its one form, as the routes compare it
		if paths[p] {
			if c.pathWhy == nil {
				c.pathWhy = map[string]string{}
			}
			c.pathWhy[id] = "its address " + p + " was another dashboard's too"
		} else {
			paths[p] = true
			d.Path = p
		}
	} else {
		if c.pathWhy == nil {
			c.pathWhy = map[string]string{}
		}
		c.pathWhy[id] = "it had no address"
	}
	d.AdminOnly = x.flag("adminOnly", `its "Admin only" switch`, false)
	d.NewItemSize = x.choice("newItemSize", "dashboards", "new_item_size")
	x.leftover("theme") // HOPS 2's dashboard colour, never used by HOPS 3
	if h := x.sub("header", c.dash); h != nil {
		c.header(d, h)
	}
	if s := x.sub("settings", c.dash); s != nil {
		c.dashSettings(d, s)
	}
	d.Background = c.background(x, "background", c.dash, false)
	tabs, _ := x.take("tabs").([]any)
	for _, t := range tabs {
		to, _ := t.(configdoc.Obj)
		tab, err := c.tab(to)
		if err != nil {
			return nil, 0, err
		}
		d.Tabs = append(d.Tabs, tab)
	}
	x.done()
	return d, order, nil
}

func (c *converter) header(d *Dashboard, h *rd) {
	left, title := h.text("leftText", "its header's left text"), h.text("centerTitle", "its header's title text")
	if h.flag("showLeft", "its header's left text switch", true) {
		d.Header.LeftText = left
	} else if left != "" {
		h.hidden("leftText", "its header's left text", "the left text was switched off", left)
	}
	switch {
	case !h.flag("showCenter", "its header's title switch", true):
		d.Header.Title = "none"
		if title != "" {
			h.hidden("centerTitle", "its header's title text", "the title was switched off", title)
		}
	case title != "":
		d.Header.Title, d.Header.TitleText = "own", title
	}
	h.done()
}

func (c *converter) dashSettings(d *Dashboard, s *rd) {
	switch v := s.take("statusChecksEnabled"); v {
	case nil, true: // follow the global (a dashboard can't turn checks on against it, decision 7)
	case false:
		off := false
		d.Settings.StatusChecksEnabled = &off
	default:
		s.unknown("statusChecksEnabled", `its "Status checks" setting`, v)
	}
	// A dashboard's own setting HOPS can't use falls back to the global (configdoc.Resolve), so it is
	// removed (listed), never clamped.
	override := func(k, column string) *int {
		v := s.take(k)
		if v == nil {
			return nil
		}
		what := whatOf("dashboards", column)
		f, ok := v.(float64)
		cl, _ := schemaCol("dashboards", column)
		if !ok || f != math.Trunc(f) || f < cl.lo || f > cl.hi {
			s.unknown(k, what, v)
			return nil
		}
		i := int(f)
		return &i
	}
	d.Settings.StatusCheckIntervalMinutes = override("statusCheckIntervalMinutes", "status_interval_minutes")
	d.Settings.StatusCheckTimeoutSeconds = override("statusCheckTimeoutSeconds", "status_timeout_seconds")
	d.Settings.EditIdleTimeoutMinutes = override("editIdleTimeoutMinutes", "edit_idle_minutes")
	if v := s.take("animatedFolderBackgrounds"); v != nil {
		if b, ok := v.(bool); ok {
			d.Settings.AnimatedFolderBackgrounds = &b
		} else {
			s.unknown("animatedFolderBackgrounds", whatOf("dashboards", "animated_folder_backgrounds"), v)
		}
	}
	s.done()
}

// ---- tabs and items ---------------------------------------------------------------------------

func (c *converter) tab(o configdoc.Obj) (*Tab, error) {
	id, _ := o["id"].(string)
	name, _ := o["name"].(string)
	t := &Tab{ID: id, Name: name, Items: []*Item{}}
	w := tabWhere(t) + " of " + c.dash
	c.whereOf[id] = w
	x := c.open(w, id, o)
	x.take("id")
	t.Name = x.text("name", "its name")
	t.Look = c.look(x, "tabs", false)
	t.StopsStatusChecks = c.stops(x)
	t.Background = c.background(x, "background", w, false)
	x.leftover("order")
	if root := x.sub("root", w); root != nil {
		root.take("columns") // always 48: a constant in code
		items, err := c.items(root, t, nil)
		if err != nil {
			return nil, err
		}
		t.Items = items
		root.done()
	}
	x.done()
	return t, nil
}

// stops is a tab's or folder's status-check switch: false stops the checks here (decision 7). A value
// of the wrong type stopped them too (configdoc's SourceInvalid), so it still does, and is listed.
func (c *converter) stops(x *rd) bool {
	switch v := x.take("statusChecksEnabled"); v {
	case nil, true:
		return false
	case false:
		return true
	default:
		x.unknown("statusChecksEnabled", `its "Status checks" switch (the checks stay stopped here, as they were)`, v)
		return true
	}
}

func (c *converter) items(container *rd, tab *Tab, folder *Item) ([]*Item, error) {
	out := []*Item{}
	kids, _ := container.take("children").([]any)
	for _, k := range kids {
		n, _ := k.(configdoc.Obj)
		it, err := c.item(n, tab, folder)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, nil
}

func (c *converter) itemWhere(tab *Tab, folder *Item, it *Item) string {
	w := fmt.Sprintf("the %s %q", kindWord(it.Kind), nameOr(it.Name))
	if folder != nil {
		w += fmt.Sprintf(" in the folder %q", nameOr(folder.Name))
	}
	return w + fmt.Sprintf(" on the %q tab of %s", nameOr(tab.Name), c.dash)
}

func (c *converter) item(raw configdoc.Obj, tab *Tab, folder *Item) (*Item, error) {
	id, _ := raw["id"].(string)
	name, _ := raw["name"].(string)
	it := &Item{ID: id, Name: name}
	kind, _ := raw["kind"].(string)
	typ, _ := raw["type"].(string)
	switch {
	case kind == "folder":
		it.Kind = KindFolder
	case typ == "note":
		it.Kind = KindNote
	case typ == "sshScript":
		it.Kind = KindScript
	default:
		it.Kind = KindLink
	}
	w := c.itemWhere(tab, folder, it)
	c.whereOf[id] = w
	x := c.open(w, id, raw)
	defer x.done()
	x.take("id")
	x.take("kind") // VerifyIDs: tile or folder
	it.Name = x.text("name", "its name")
	it.Description = x.text("description", "its description")
	it.Size = x.choice("size", "items", "size")
	x.leftover("order")
	x.leftover("showStatus")
	tabLevel := folder == nil
	var w0, h0 *int
	if p := x.sub("placement", w); p != nil {
		if tabLevel {
			px, py := p.int("x", "items", "x"), p.int("y", "items", "y")
			if px == nil || py == nil {
				return nil, convertRefusal(w, "it has no place on its tab; "+reloadAndRetry, "placement x/y")
			}
			it.Placement = &Placement{X: *px, Y: *py}
			column := "wide_w"
			if it.Kind == KindFolder {
				column = "open_w"
			}
			table := map[bool]string{true: "folders", false: "note_tiles"}[it.Kind == KindFolder]
			w0, h0 = p.int("w", table, column), p.int("h", table, strings.Replace(column, "_w", "_h", 1))
			p.leftover("z")
		} else {
			for _, k := range []string{"x", "y", "w", "h", "z"} {
				p.leftover(k) // a place inside a folder was never used: the folder lays its items out
			}
		}
		p.done()
	}
	switch it.Kind {
	case KindFolder:
		if err := c.folder(x, it, tab, folder, w0, h0); err != nil {
			return nil, err
		}
		return it, nil
	case KindNote:
		it.Look = c.look(x, "items", false)
		c.noteNoIcon(x, it)
		it.Note = c.noteTile(x)
		if tabLevel && configdoc.IsWideNote(raw) && w0 != nil && h0 != nil {
			it.Placement.W, it.Placement.H = *w0, *h0
		} else {
			c.ownBox(x, it, w0, h0)
		}
		for _, k := range []string{"url", configdoc.AwayURLKey, "openMode", "statusCheck"} {
			c.notFor(x, k, "a note", "a note doesn't open anything")
		}
		x.take("type")
	case KindScript:
		it.Look = c.look(x, "items", true)
		s, err := c.script(x, w)
		if err != nil {
			return nil, err
		}
		it.Script = s
		c.ownBox(x, it, w0, h0)
		for _, k := range []string{"url", configdoc.AwayURLKey, "openMode", "statusCheck"} {
			c.notFor(x, k, "a script tile", "a script tile runs its script")
		}
		x.take("type")
	default:
		if t := x.take("type"); t != nil && t != "link" {
			x.unknown("type", "its kind (it is read as a link tile, as it was drawn)", t)
		}
		it.Look = c.look(x, "items", true)
		l, err := c.link(x, w)
		if err != nil {
			return nil, err
		}
		it.Link = l
		c.ownBox(x, it, w0, h0)
	}
	return it, nil
}

// ownBox lists a tab-level tile's own width and height when they aren't its size's square (only a wide
// note and a folder keep a box of their own).
func (c *converter) ownBox(x *rd, it *Item, w, h *int) {
	if it.Placement == nil || (w == nil && h == nil) {
		return
	}
	span, _ := sizeSpan(it.Size)
	if (w != nil && *w != span) || (h != nil && *h != span) {
		x.hidden("placement", "its own width and height", "a tile is always its size's square", fmt.Sprintf("%v×%v", shownInt(w), shownInt(h)))
	}
}

func shownInt(p *int) string {
	if p == nil {
		return "nothing"
	}
	return strconv.Itoa(*p)
}

// notFor drops key, a field that kind has no use for, listing it unless it holds nothing.
func (c *converter) notFor(x *rd, k, kind, why string) {
	v, has := x.o[k]
	if !has {
		return
	}
	delete(x.o, k)
	if !empty(v) {
		x.hidden(k, "its "+map[string]string{"url": "address", configdoc.AwayURLKey: "away address", "openMode": "way of opening",
			"statusCheck": "status check"}[k], why, v)
	}
}

// look reads what a tab, tile and folder share. tile: a link or script tile, which has a No icon switch
// and shows the generic icon when none is chosen.
func (c *converter) look(x *rd, table string, tile bool) Look {
	l := Look{Icon: c.icon(x, tile)}
	l.IconBgColor = x.colour("iconBgColor", "its icon's backing colour")
	l.Color = x.colour("color", "its colour")
	l.Opacity = x.float("opacity", table, "opacity")
	l.TextOpacity = x.float("textOpacity", table, "text_opacity")
	l.IconOpacity = x.float("iconOpacity", table, "icon_opacity")
	l.TextColor = x.choice("textColor", table, "text_colour")
	return l
}

// noteNoIcon: a note has no No icon switch (it shows its icon when it has one): a switch that was on
// beside an icon had no effect, so it is listed; on its own it held nothing.
func (c *converter) noteNoIcon(x *rd, it *Item) {
	if v := x.take("noIcon"); v == true && it.Icon != "" {
		x.hidden("noIcon", `its "No icon" switch`, "a note shows its icon when it has one", v)
	} else if v != nil && v != true && v != false {
		x.unknown("noIcon", `its "No icon" switch`, v)
	}
}

// icon reads a level's icon into one pointer. The picture (iconUrl) wins over the name (icon), and
// No icon over both, as HOPS draws them.
func (c *converter) icon(x *rd, tile bool) string {
	// A picture that can't be kept is nothing chosen: HOPS's generic icon, never No icon (controller,
	// 2026-11-29, per the owner's ruling for removed pictures), on a tab or folder as on a tile.
	gone := nowGenericIcon
	none := false
	if tile {
		none = x.flag("noIcon", `its "No icon" switch`, false)
	}
	u := strings.TrimSpace(x.text("iconUrl", "its icon"))
	s := strings.TrimSpace(x.text("icon", "its icon"))
	switch {
	case none:
		if u != "" {
			x.hidden("iconUrl", "its icon", `"No icon" was on`, u)
		}
		if s != "" {
			x.hidden("icon", "its icon", `"No icon" was on`, s)
		}
		return "none"
	case u != "":
		if s != "" {
			x.hidden("icon", "its icon "+quotedText(s), "its picture icon was shown instead", s)
		}
		return c.picture(x, "iconUrl", "icons", u, gone)
	case s != "":
		if !isIconKey(s) {
			x.unknown("icon", "its icon", s)
			return ""
		}
		return c.builtInIcon(x, "icon", s, gone)
	}
	return ""
}

// builtInIcon is key when this HOPS has that built-in icon; otherwise it is removed and listed.
func (c *converter) builtInIcon(x *rd, field, key, gone string) string {
	_, ok, err := BuiltInIcon(key)
	if err != nil {
		c.fail(failure(convertFailed, "reading HOPS's built-in icons for "+trunc(key), err))
		return ""
	}
	if !ok {
		c.note(Change{Kind: ChangeBuiltInMissing, Where: x.where, ID: x.id, Field: field, What: "its icon", Old: key, New: gone})
		return ""
	}
	return key
}

// fail keeps the first failure while converting (couldn't read HOPS's own lists, couldn't look for a
// picture, the door failed): the conversion stops on it.
func (c *converter) fail(err error) {
	if c.failed == nil {
		c.failed = err
	}
}

// picture converts an old picture reference (an icon's or a background's) into a pointer: a built-in
// by key, a picture of yours through the one door, a picture at another website as the one-time pass
// left it. "" = removed (listed); gone says what shows instead.
func (c *converter) picture(x *rd, field, list, old, gone string) string {
	what := map[string]string{"icons": "its icon", "backgrounds": "its background picture"}[list]
	if list == "icons" {
		if name, ok := strings.CutPrefix(old, "/api/icons/dashboard/"); ok {
			ext := path.Ext(name)
			return c.builtInIcon(x, field, appPrefix+strings.TrimSuffix(name, ext), gone)
		}
		if name, ok := assets.DashboardIconFromAddress(old); ok {
			c.note(Change{Kind: ChangeOutsideBuiltIn, Where: x.where, ID: x.id, Field: field, What: what, Old: old})
			return c.builtInIcon(x, field, appPrefix+name, gone)
		}
	} else if f, ok := strings.CutPrefix(old, "/presets/"); ok {
		if _, known := BuiltInBackground(presetPrefix + f); known {
			return presetPrefix + f
		}
		c.note(Change{Kind: ChangeBuiltInMissing, Where: x.where, ID: x.id, Field: field, What: what, Old: old, New: gone})
		return ""
	}
	key := list + "\x00" + old
	r, seen := c.done[key]
	if !seen {
		r = c.bringIn(list, old)
		c.done[key] = r
	}
	if r.change.Kind != "" {
		ch := r.change
		ch.Where, ch.ID, ch.Field, ch.What = x.where, x.id, field, what
		if r.ref == "" {
			ch.New = gone
		}
		c.note(ch)
	}

	return r.ref
}

// bringIn brings the picture at old reference into list through the one door.
func (c *converter) bringIn(list, old string) resolved {
	outside := strings.HasPrefix(strings.ToLower(old), "http://") || strings.HasPrefix(strings.ToLower(old), "https://")
	pic, found, err := c.pics.Picture(list, old)
	if err != nil {
		c.fail(failure(convertFailed, "looking for the picture "+trunc(old), err))
		return resolved{}
	}
	if !found {
		kind := ChangePictureMissing
		if outside {
			kind = ChangeOutsideRemoved
		}
		return resolved{change: Change{Kind: kind, Old: old}}
	}
	name := strings.TrimSpace(pic.Name)
	if name == "" {
		base := path.Base(strings.SplitN(strings.SplitN(old, "?", 2)[0], "#", 2)[0])
		name = strings.TrimSuffix(base, path.Ext(base))
		if name == "" || name == "." || name == "/" {
			name = "Picture"
		}
	}
	in := NewPicture{Bytes: pic.Bytes, Name: name}
	var added *Added
	if list == "icons" {
		added, err = c.add.Icon(in)
	} else {
		added, err = c.add.Background(in)
	}
	var refused *Refused
	switch {
	case errors.As(err, &refused):
		return resolved{change: Change{Kind: ChangePictureUnusable, Old: old}}
	case err != nil:
		c.fail(err)
		return resolved{}
	}
	r := resolved{ref: added.Ref}
	switch {
	case outside:
		r.change = Change{Kind: ChangeOutsideCopied, Old: old, New: added.Name}
	case added.Reused:
		r.change = Change{Kind: ChangePictureMerged, Old: old, New: added.Name}
	}
	return r
}

// convertFailed: the conversion couldn't finish, so nothing was changed.
const convertFailed = "HOPS couldn't convert your dashboards, so it changed nothing. Try again; if it keeps happening, " +
	"restore a backup from Settings › Backups"

// ---- folders ----------------------------------------------------------------------------------

func (c *converter) folder(x *rd, it *Item, tab *Tab, parent *Item, w0, h0 *int) error {
	it.Look = c.look(x, "items", false)
	f := &Folder{Items: []*Item{}}
	switch v := x.take("display"); v {
	case nil, "expanded":
		f.Open = true
	case "collapsed":
	default:
		x.unknown("display", "its open or closed setting (it is open, as it was drawn)", v)
		f.Open = true
	}
	f.ContentSize = x.choice("contentSize", "folders", "content_size")
	f.ItemSizing = x.choice("itemSizing", "folders", "item_sizing")
	f.Shape = x.choice("shape", "folders", "shape")
	f.TabPosition = x.choice("tabPosition", "folders", "tab_position")
	f.MinimisedIcon = x.choice("minimisedIcon", "folders", "minimised_icon")
	f.ShowTitle = x.flag("showTitle", `its "Show title" switch`, true)
	f.StopsStatusChecks = c.stops(x)
	if mt := x.sub("maxTiles", x.where); mt != nil {
		cols, rows := mt.int("cols", "folders", "max_cols"), mt.int("rows", "folders", "max_rows")
		mt.done()
		switch {
		case parent == nil:
			x.hidden("maxTiles", "its most tiles per page", "only a folder inside a folder has one", fmt.Sprintf("%s×%s", shownInt(cols), shownInt(rows)))
		case cols == nil || rows == nil:
			x.unknown("maxTiles", "its most tiles per page", fmt.Sprintf("%s×%s", shownInt(cols), shownInt(rows)))
		default:
			f.MaxTiles = &MaxTiles{Cols: *cols, Rows: *rows}
		}
	}
	if f.TabPosition != "" && !slices.Contains(FolderShapesWithTab, f.Shape) {
		x.hidden("tabPosition", "its tab position", "its shape has no tab", f.TabPosition)
		f.TabPosition = ""
	}
	if it.Icon != "" && it.Icon != "none" && !f.ShowTitle && f.MinimisedIcon != "own" {
		x.hidden("icon", "its icon", "its title is hidden, and closed it shows what's inside", it.Icon)
		it.Icon = ""
	}
	if parent == nil {
		if w0 == nil || h0 == nil {
			return convertRefusal(x.where, "it has no open size on its tab; "+reloadAndRetry, "placement w/h")
		}
		it.Placement.W, it.Placement.H = *w0, *h0
	}
	// Ruling "folder colour" (owner: "Upgrade converts it (Recommended)"): an old colour background
	// becomes the folder's own colour only when it has none yet; otherwise it is dropped. Either way
	// it is listed. As "Use as folder colour" did: a colour shown at less than full opacity brings its
	// opacity with it.
	bg := c.background(x, "background", x.where, true)
	if bg != nil && bg.Kind == BackgroundColour {
		switch {
		case it.Color != "":
			c.note(Change{Kind: ChangeFolderColourDropped, Where: x.where, ID: x.id, Field: "background", Old: bg.Color})
		default:
			it.Color = bg.Color
			if bg.Opacity != nil && *bg.Opacity < 1 {
				op := *bg.Opacity
				it.Opacity = &op
			}
			c.note(Change{Kind: ChangeFolderColour, Where: x.where, ID: x.id, Field: "background", Old: bg.Color, New: bg.Color})
		}
		bg = nil
	}
	f.Background = bg
	if content := x.sub("content", x.where); content != nil {
		content.take("columns")
		items, err := c.items(content, tab, it)
		if err != nil {
			return err
		}
		f.Items = items
		content.done()
	}
	// Owner, 2026-11-28, "Kept while empty": a folder whose items each keep their own size keeps its one
	// size only while it is empty.
	if f.ItemSizing == "own" && f.ContentSize != "" && len(f.Items) > 0 {
		x.hidden("contentSize", "its one size for its items", "its items each keep their own size", f.ContentSize)
		f.ContentSize = ""
	}
	it.Folder = f
	return nil
}

// ---- backgrounds ------------------------------------------------------------------------------

// background reads key's background. folder: a colour background is handed back for the folder-colour
// ruling (its colour still read and checked).
func (c *converter) background(x *rd, key, where string, folder bool) *Background {
	b := x.sub(key, "the background of "+where)
	if b == nil {
		return nil
	}
	defer b.done()
	fields := []string{"type", "value", "images", "opacity", "fit", "interval", "transition", "transitionDuration",
		"overlayOpacity", "overlayBlur"}
	if inherit := b.take("inherit"); inherit != nil && inherit != false {
		if inherit != true {
			b.unknown("inherit", `its "Use what's behind" switch (it uses what's behind, as it did)`, inherit)
		}
		for _, k := range fields {
			if v := b.take(k); !empty(v) {
				b.hidden(k, "its "+backgroundFieldWords[k], `it was set to "Use what's behind"`, v)
			}
		}
		return nil
	}
	kind := b.text("type", "its kind")
	value := b.text("value", "its picture")
	var imgs []any
	if v := b.take("images"); v != nil {
		if l, ok := v.([]any); ok {
			imgs = l
		} else {
			b.unknown("images", "its slideshow pictures", v)
		}
	}
	out := &Background{Opacity: b.float("opacity", "background_choices", "opacity")}
	hide := func(k, why string, v any) {
		if !empty(v) {
			b.hidden(k, "its "+backgroundFieldWords[k], why, v)
		}
	}
	switch kind {
	case "color":
		out.Kind = BackgroundColour
		if n := strings.ToLower(strings.TrimSpace(value)); folder && !isColour(n) {
			// Ruling "folder colour": one that can't be read can't become the folder's colour.
			c.note(Change{Kind: ChangeFolderColourDropped, Where: x.where, ID: x.id, Field: "background", Old: value,
				Why: "its colour " + quotedText(value) + " couldn't be read"})
			for _, k := range fields[3:] {
				b.take(k) // what went with it
			}
			hide("images", "a colour background shows no pictures", imgs)
			return nil
		}
		out.Color = c.colourOf(b, "value", "its colour", value)
		hide("images", "a colour background shows no pictures", imgs)
	case "image":
		out.Kind = BackgroundPicture
		if value != "" {
			out.Picture = c.picture(b, "value", "backgrounds", value, nowBehind)
		}
		hide("images", "a picture background shows one picture", imgs)
	case "slideshow":
		out.Kind = BackgroundSlideshow
		hide("value", "a slideshow shows its own pictures", value)
		// At most MaxSlides pictures: configdoc.VerifyIDs refused more (MaxBackgroundImages, the same 200).
		for _, im := range imgs {
			s, ok := im.(string)
			if !ok || strings.TrimSpace(s) == "" {
				b.unknown("images", "one of its slideshow pictures", im)
				continue
			}
			if ref := c.picture(b, "images", "backgrounds", s, nowSlideGone); ref != "" {
				out.Images = append(out.Images, ref)
			}
		}
	default:
		if kind != "" {
			b.unknown("type", "its kind", kind)
		}
		for _, k := range fields[1:] {
			if v := b.take(k); !empty(v) {
				b.hidden(k, "its "+backgroundFieldWords[k], "the background's kind isn't one HOPS knows", v)
			}
		}
		hide("value", "the background's kind isn't one HOPS knows", value)
		hide("images", "the background's kind isn't one HOPS knows", imgs)
		return nil
	}
	if out.Kind == BackgroundColour {
		for _, k := range []string{"fit", "overlayOpacity", "overlayBlur"} {
			hide(k, "a colour background has no "+backgroundFieldWords[k], b.take(k))
		}
	} else {
		out.Fit = b.choice("fit", "background_choices", "fit")
		out.OverlayOpacity = b.float("overlayOpacity", "background_choices", "overlay_opacity")
		out.OverlayBlur = b.int("overlayBlur", "background_choices", "overlay_blur")
	}
	if out.Kind == BackgroundSlideshow {
		out.Interval = b.int("interval", "background_choices", "slide_seconds")
		switch t := b.text("transition", "its transition"); {
		case t == "":
		case t == "fade": // HOPS 3.0.0's own Sample's old name for crossfade (backgroundTransitions.ts)
			out.Transition = "crossfade"
			c.note(Change{Kind: ChangeOldName, Where: b.where, ID: b.id, Field: "transition", What: "its transition", Old: t, New: "crossfade"})
		case slices.Contains(BackgroundTransitions, t):
			out.Transition = t
		default:
			b.unknown("transition", "its transition (it moved as Crossfade, the default)", t)
		}
		out.TransitionDuration = b.float("transitionDuration", "background_choices", "transition_seconds")
	} else {
		for _, k := range []string{"interval", "transition", "transitionDuration"} {
			hide(k, "only a slideshow moves from picture to picture", b.take(k))
		}
	}
	switch {
	case out.Kind == BackgroundColour && out.Color == "":
		return nil // its colour couldn't be read (listed): what's behind shows
	case out.Kind == BackgroundPicture && out.Picture == "":
		if value == "" {
			b.hidden("value", "its picture background", "it had no picture chosen", "nothing")
		}
		return nil
	}
	return out
}

var backgroundFieldWords = map[string]string{"type": "kind", "value": "picture or colour", "images": "slideshow pictures",
	"opacity": "opacity", "fit": "fit", "interval": "time per picture", "transition": "transition",
	"transitionDuration": "transition time", "overlayOpacity": "overlay", "overlayBlur": "overlay's blur"}

// ---- link, note and script tiles --------------------------------------------------------------

func (c *converter) link(x *rd, w string) (*Link, error) {
	l := &Link{URL: x.text("url", "its address"), AwayURL: x.text(configdoc.AwayURLKey, "its away address"),
		OpenMode: x.choice("openMode", "link_tiles", "open_mode")}
	if strings.TrimSpace(l.URL) == "" {
		// Owner, 2026-11-29: "it should stay as a link with empty address, but should be identified by
		// validation/dbcheck that it is an inconsistency". Kept (NULL, the one spelling), listed, and
		// found by Check database (LinksWithNoAddress).
		if l.URL != "" {
			x.unknown("url", "its address (only spaces)", l.URL)
		}
		l.URL = ""
		x.c.noAddress[x.id] = true
		x.c.note(Change{Kind: ChangeNoAddress, Where: w, ID: x.id, Field: "url"})
	}
	sc := x.sub("statusCheck", w)
	if sc == nil {
		return l, nil
	}
	defer sc.done()
	switch v := sc.take("enabled"); v {
	case true:
		l.StatusCheck = true
	case nil, false:
	default:
		sc.unknown("enabled", "its status check switch (it stays off, as it was)", v)
	}
	sc.leftover("type")     // HOPS 2's, never read
	sc.leftover("interval") // HOPS 2's, never read: the dashboard's "Check every" decides
	rules := map[string]any{}
	for _, k := range []string{"timeoutSeconds", "mustContain", "upCodes"} {
		if v := sc.take(k); v != nil {
			rules[k] = v
		}
	}
	if !l.StatusCheck {
		for _, k := range []string{"timeoutSeconds", "mustContain", "upCodes"} {
			if v, has := rules[k]; has && !empty(v) {
				sc.hidden(k, "its "+checkRuleWords[k], "its status check was off", v)
			}
		}
		return l, nil
	}
	// A rule HOPS couldn't use was ignored by the checker (configdoc.TileRules), so it is removed, never
	// clamped.
	if v, has := rules["timeoutSeconds"]; has {
		f, ok := v.(float64)
		if !ok || f != math.Trunc(f) || f < 1 || f > float64(configdoc.MaxTileTimeoutSeconds) {
			sc.unknown("timeoutSeconds", "its check's wait", v)
		} else {
			n := int(f)
			l.TimeoutSeconds = &n
		}
	}
	if v, has := rules["mustContain"]; has {
		s, ok := v.(string)
		if !ok || (s != "" && (strings.TrimSpace(s) == "" || utf8.RuneCountInString(s) > MaxMustContain)) {
			sc.unknown("mustContain", `its "must contain" text`, v)
		} else {
			l.MustContain = s
		}
	}
	if v, has := rules["upCodes"]; has {
		s, ok := v.(string)
		parsed, err := configdoc.ParseUpCodes(s)
		if !ok || err != nil {
			sc.unknown("upCodes", "its status codes", v)
		}
		for _, r := range parsed {
			l.UpCodes = append(l.UpCodes, CodeRange{r.Lo, r.Hi})
		}
	}
	return l, nil
}

var checkRuleWords = map[string]string{"timeoutSeconds": "check's wait", "mustContain": `"must contain" text`, "upCodes": "status codes"}

func (c *converter) noteTile(x *rd) *Note {
	n := &Note{Shape: x.choice("shape", "note_tiles", "shape"), Pin: x.choice("pin", "note_tiles", "pin"),
		PinColor: x.colour("pinColor", "its pin's colour"), PinMetal: x.choice("pinMetal", "note_tiles", "pin_metal"),
		PinAt: x.choice("notePinAt", "note_tiles", "pin_place"), Droop: x.flag("noteDroop", "its droop", false),
		Tape: x.choice("tape", "note_tiles", "tape"), Tail: x.choice("noteTail", "note_tiles", "tail"),
		Fold: x.choice("noteFold", "note_tiles", "fold")}
	shape := noteWords[n.Shape]
	if shape == "" {
		shape = n.Shape
	}
	drop := func(field, what, why string, v *string) {
		if *v != "" {
			x.hidden(field, what, why, *v)
			*v = ""
		}
	}
	if n.Shape != "pinned" {
		why := "only a pinned note has a pin, and this note is " + shape
		drop("pin", "its pin", why, &n.Pin)
		drop("pinColor", "its pin's colour", why, &n.PinColor)
		drop("pinMetal", "its pin's metal", why, &n.PinMetal)
		drop("notePinAt", "its pin's place", why, &n.PinAt)
		if n.Droop {
			x.hidden("noteDroop", "its droop", why, true)
			n.Droop = false
		}
	} else if n.Droop && n.PinAt != "left" && n.PinAt != "right" {
		x.hidden("noteDroop", "its droop", "a note droops only when its pin is at the left or the right", true)
		n.Droop = false
	}
	if n.Shape != "taped" {
		drop("tape", "its tape", "only a taped note has tape, and this note is "+shape, &n.Tape)
	}
	if n.Shape != "speech" && n.Shape != "thought" {
		drop("noteTail", "its tail", "only a speech or thought bubble has a tail, and this note is "+shape, &n.Tail)
	}
	if n.Shape != "sticky" {
		drop("noteFold", "its fold", "only a sticky note has a fold, and this note is "+shape, &n.Fold)
	}
	return n
}

func (c *converter) script(x *rd, w string) (*Script, error) {
	s := &Script{Computer: x.text("computer", "its computer"), Action: x.text("action", "its script"),
		ShowOutput:       x.flag("showOutput", `its "Show the output" switch`, true),
		WhenClicked:      x.choice("whenClicked", "script_tiles", "when_clicked"),
		StopAfterMinutes: x.int("stopAfterMinutes", "script_tiles", "stop_after_minutes"),
		SignedInOnly:     x.flag("signedInOnly", `its "Signed-in only" switch`, true)}
	if s.WhenClicked == "" {
		s.WhenClicked = "run" // today's default when absent; a behaviour, so always stored (decision 5)
	}
	if strings.TrimSpace(s.Computer) == "" {
		return nil, convertRefusal(w, "it has no computer to run on; choose one, then try again", "computer empty")
	}
	return s, nil
}
