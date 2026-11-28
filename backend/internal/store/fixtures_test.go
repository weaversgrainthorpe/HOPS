package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// A TEST-ONLY mapper from today's dashboard document (configdoc's fixtures) to the model, so the round
// trip runs over real dashboards (controller's ruling, 2026-11-28, Q3). It is NOT the converter:
// phase 2.1 builds that (with decision 6 and the listing for the admin) and replaces this. It maps
// pictures simply (a built-in key this HOPS has stays a key, others are dropped, /api/icons/dashboard/x.svg is app:x, /presets/f is
// preset:f, an uploaded picture becomes a test row of yours). Every key it reads is taken out of its
// object as it is read, and every key left over is named, as is every value it drops, changes or rounds,
// so nothing is lost quietly even here.

// dashboardFixtures are the fixtures that hold dashboards (the others in testdata are case files).
var dashboardFixtures = []string{"real_sample.json", "real_weavers.json", "v2_dup_ids.json", "v2_basic.v31.json",
	"v2_messy.v31.json", "v3_full_fields.json", "v3_showcase_export.json"}

type fixtureMapper struct {
	t       *testing.T
	db      *sql.DB
	dropped []string
	yours   map[string]string // a picture's old address → its "yours:<id>"
	helpers map[string]bool
}

// fixtureDoc reads a fixture as today's current document form.
func fixtureDoc(t *testing.T, name string) configdoc.Obj {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "configdoc", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var doc configdoc.Obj
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if c, ok := doc["config"].(configdoc.Obj); ok { // an export: the version is on the envelope
		if _, has := c["schemaVersion"]; !has {
			c["schemaVersion"] = doc["schemaVersion"]
		}
		doc = c
	}
	if !configdoc.IsV3(doc) {
		if doc, err = configdoc.MigrateV2(doc); err != nil {
			t.Fatalf("%s: converting from 2.x: %v", name, err)
		}
	}
	if v, _ := configdoc.LayoutVersionOf(doc); v != configdoc.LayoutVersion {
		if doc, _, err = configdoc.UpgradeLayout(doc); err != nil {
			t.Fatalf("%s: upgrading the layout: %v", name, err)
		}
	}
	return doc
}

// fixtureDashboards maps every dashboard of fixture name into the model, adding the rows of yours and
// the helpers they need to db. It returns what it named.
func fixtureDashboards(t *testing.T, db *sql.DB, name string) ([]*Dashboard, []string) {
	t.Helper()
	m := &fixtureMapper{t: t, db: db, yours: map[string]string{}, helpers: map[string]bool{}}
	doc := fixtureDoc(t, name)
	var out []*Dashboard
	list, _ := doc["dashboards"].([]any)
	for i, x := range list {
		d, _ := x.(configdoc.Obj)
		out = append(out, m.dashboard(m.open("dashboard "+fmt.Sprint(d["id"]), d), i))
	}
	return out, m.dropped
}

func (m *fixtureMapper) drop(where, format string, args ...any) {
	m.dropped = append(m.dropped, where+": "+fmt.Sprintf(format, args...))
}

// obj is one object of the document being read: each key is taken out as it is read; done names what
// is left.
type obj struct {
	m *fixtureMapper
	w string
	o configdoc.Obj
}

func (m *fixtureMapper) open(where string, o configdoc.Obj) *obj {
	c := configdoc.Obj{}
	for k, v := range o {
		c[k] = v
	}
	return &obj{m, where, c}
}

func (x *obj) take(k string) any {
	v := x.o[k]
	delete(x.o, k)
	return v
}

func (x *obj) has(k string) bool { _, ok := x.o[k]; return ok }

func (x *obj) str(k string) string {
	v := x.take(k)
	s, ok := v.(string)
	if v != nil && !ok {
		x.m.drop(x.w, "%s is %T, not text", k, v)
	}
	return s
}

func (x *obj) num(k string) *float64 {
	v := x.take(k)
	f, ok := v.(float64)
	if !ok {
		if v != nil {
			x.m.drop(x.w, "%s is %T, not a number", k, v)
		}
		return nil
	}
	return &f
}

func (x *obj) int(k string) *int {
	f := x.num(k)
	if f == nil {
		return nil
	}
	i := int(math.Round(*f))
	if float64(i) != *f {
		x.m.drop(x.w, "%s %v rounded to %d", k, *f, i)
	}
	return &i
}

func (x *obj) whole(k string) int {
	if i := x.int(k); i != nil {
		return *i
	}
	return 0
}

func (x *obj) bool(k string, def bool) bool {
	v := x.take(k)
	if b, ok := v.(bool); ok {
		return b
	}
	if v != nil {
		x.m.drop(x.w, "%s is %T, not true or false", k, v)
	}
	return def
}

func (x *obj) sub(k, where string) *obj {
	v := x.take(k)
	o, ok := v.(configdoc.Obj)
	if !ok {
		if v != nil {
			x.m.drop(x.w, "%s is %T, not an object", k, v)
		}
		return nil
	}
	return x.m.open(x.w+" "+where, o)
}

// done names every key nobody read.
func (x *obj) done() {
	var left []string
	for k := range x.o {
		left = append(left, k)
	}
	sort.Strings(left)
	for _, k := range left {
		x.m.drop(x.w, "%s (not in the model)", k)
	}
}

func (m *fixtureMapper) colour(where, what, s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s != "" && !isColour(s) {
		m.drop(where, "%s %q isn't #rgb or #rrggbb", what, s)
		return ""
	}
	return s
}

func (m *fixtureMapper) dashboard(x *obj, i int) *Dashboard {
	out := &Dashboard{ID: x.str("id"), Name: x.str("name"), Path: x.str("path"), Position: i, Revision: 1,
		AdminOnly: x.bool("adminOnly", false), NewItemSize: x.str("newItemSize"), Tabs: []*Tab{}}
	x.take("revision") // the stored revision starts again at 1
	if strings.Trim(out.Path, "/") == "" {
		m.drop(x.w, "no address (given /%s for the test)", out.ID)
		out.Path = out.ID
	}
	out.Path = "/" + strings.TrimLeft(out.Path, "/")
	if h := x.sub("header", "header"); h != nil {
		left, title := h.str("leftText"), h.str("centerTitle")
		if h.bool("showLeft", true) {
			out.Header.LeftText = left
		} else if left != "" {
			m.drop(h.w, "hidden left text (decision 4)")
		}
		switch {
		case !h.bool("showCenter", true):
			out.Header.Title = "none"
			if title != "" {
				m.drop(h.w, "hidden title text (decision 4)")
			}
		case title != "":
			out.Header.Title, out.Header.TitleText = "own", title
		}
		h.done()
	}
	if s := x.sub("settings", "settings"); s != nil {
		if s.o["statusChecksEnabled"] == nil {
			s.take("statusChecksEnabled") // null or absent: follow the global
		} else {
			if b := s.bool("statusChecksEnabled", true); b {
				m.drop(s.w, "status checks 'on' (only off is stored, decision 7)")
			} else {
				out.Settings.StatusChecksEnabled = &b
			}
		}
		out.Settings.StatusCheckIntervalMinutes = s.int("statusCheckIntervalMinutes")
		out.Settings.StatusCheckTimeoutSeconds = s.int("statusCheckTimeoutSeconds")
		out.Settings.EditIdleTimeoutMinutes = s.int("editIdleTimeoutMinutes")
		if s.o["animatedFolderBackgrounds"] != nil {
			b := s.bool("animatedFolderBackgrounds", false)
			out.Settings.AnimatedFolderBackgrounds = &b
		}
		s.take("animatedFolderBackgrounds")
		s.done()
	}
	out.Background = m.background(x.sub("background", "background"))
	tabs, _ := x.take("tabs").([]any)
	for _, tx := range tabs {
		to, _ := tx.(configdoc.Obj)
		t := m.open(x.w+" tab "+fmt.Sprint(to["id"]), to)
		tab := &Tab{ID: t.str("id"), Name: t.str("name"), Look: m.look(t), Items: []*Item{}}
		tab.StopsStatusChecks = t.take("statusChecksEnabled") == false
		tab.Background = m.background(t.sub("background", "background"))
		if root := t.sub("root", "root"); root != nil {
			root.take("columns") // always 48: a constant in code
			tab.Items = m.items(root, true)
			root.done()
		}
		t.done()
		out.Tabs = append(out.Tabs, tab)
	}
	x.done()
	return out
}

func (m *fixtureMapper) look(x *obj) Look {
	return Look{Icon: m.icon(x), IconBgColor: m.colour(x.w, "icon backing", x.str("iconBgColor")),
		Color: m.colour(x.w, "colour", x.str("color")), Opacity: x.num("opacity"),
		TextOpacity: x.num("textOpacity"), IconOpacity: x.num("iconOpacity"), TextColor: x.str("textColor")}
}

func (m *fixtureMapper) icon(x *obj) string {
	noIcon := x.bool("noIcon", false)
	u, s := x.str("iconUrl"), x.str("icon")
	switch {
	case noIcon:
		if u != "" || s != "" {
			m.drop(x.w, "an icon behind No icon (decision 4)")
		}
		return "none"
	case u != "":
		if s != "" {
			m.drop(x.w, "icon %q beside its address (the address wins)", s)
		}
		if name, ok := strings.CutPrefix(u, "/api/icons/dashboard/"); ok {
			return m.builtInIcon(x.w, "app:"+strings.TrimSuffix(strings.TrimSuffix(name, ".svg"), ".png"))
		}
		if strings.HasPrefix(u, "/icons/") || strings.HasPrefix(u, "/api/icons/") {
			return m.mine("icons", u)
		}
		m.drop(x.w, "icon address %q (the converter's job)", u)
		return ""
	case s != "":
		if isIconKey(s) {
			return m.builtInIcon(x.w, s)
		}
		m.drop(x.w, "icon %q", s)
	}
	return ""
}

// builtInIcon is key when this HOPS has that built-in icon; otherwise it is dropped and listed (a
// built-in key this HOPS doesn't have is refused at Save).
func (m *fixtureMapper) builtInIcon(w, key string) string {
	_, ok, err := BuiltInIcon(key)
	if err != nil {
		m.t.Fatal(err)
	}
	if !ok {
		m.drop(w, "icon %q, which this HOPS doesn't have (the converter's job)", key)
		return ""
	}
	return key
}

func (m *fixtureMapper) picture(w, addr string) string {
	if f, ok := strings.CutPrefix(addr, "/presets/"); ok {
		if _, known := BuiltInBackground("preset:" + f); known {
			return "preset:" + f
		}
		m.drop(w, "background picture %q, which this HOPS doesn't have (the converter's job)", addr)
		return ""
	}
	if strings.HasPrefix(addr, "/api/backgrounds/") || strings.HasPrefix(addr, "/backgrounds/") {
		return m.mine("backgrounds", addr)
	}
	m.drop(w, "background picture %q (the converter's job)", addr)
	return ""
}

// mine is a test row of yours for an uploaded picture at addr: a picture file named by a made-up
// fingerprint, and its icon or background entry.
func (m *fixtureMapper) mine(table, addr string) string {
	if ref, ok := m.yours[table+addr]; ok {
		return ref
	}
	sha := fmt.Sprintf("%064x", len(m.yours)+1)
	ctx := context.Background()
	cat := "icon_categories"
	if table == "backgrounds" {
		cat = "background_categories"
	}
	if _, err := m.db.ExecContext(ctx, `INSERT OR IGNORE INTO `+cat+` (id, name, position) VALUES (1, 'Uploads', 0)`); err != nil {
		m.t.Fatal(err)
	}
	if _, err := m.db.ExecContext(ctx, `INSERT INTO picture_files (sha256, media_type, bytes, added_at) VALUES (?, 'image/png', 1, 1)`, sha); err != nil {
		m.t.Fatal(err)
	}
	r, err := m.db.ExecContext(ctx, `INSERT INTO `+table+` (picture_sha256, name, category_id, added_at) VALUES (?, ?, 1, 1)`,
		sha, filepath.Base(addr))
	if err != nil {
		m.t.Fatal(err)
	}
	id, err := r.LastInsertId()
	if err != nil {
		m.t.Fatal(err)
	}
	m.yours[table+addr] = YoursRef(id)
	return YoursRef(id)
}

func (m *fixtureMapper) background(b *obj) *Background {
	if b == nil {
		return nil
	}
	defer b.done()
	kind, value := b.str("type"), b.str("value")
	imgs, _ := b.take("images").([]any)
	if b.bool("inherit", false) {
		if value != "" || len(imgs) > 0 {
			m.drop(b.w, "kept picture behind 'use what's behind' (decision 4)")
		}
		for _, k := range []string{"opacity", "fit", "interval", "transition", "transitionDuration", "overlayOpacity", "overlayBlur"} {
			if b.take(k) != nil {
				m.drop(b.w, "%s behind 'use what's behind' (decision 4)", k)
			}
		}
		return nil
	}
	out := &Background{Opacity: b.num("opacity")}
	fit, overlay, blur := b.str("fit"), b.num("overlayOpacity"), b.int("overlayBlur")
	interval, transition, duration := b.int("interval"), b.str("transition"), b.num("transitionDuration")
	switch kind {
	case "color":
		out.Kind = BackgroundColour
		if out.Color = m.colour(b.w, "colour", value); out.Color == "" {
			return nil
		}
		if len(imgs) > 0 {
			m.drop(b.w, "slideshow pictures on a colour background (decision 4)")
		}
	case "image":
		out.Kind = BackgroundPicture
		if out.Picture = m.picture(b.w, value); out.Picture == "" {
			return nil
		}
		if len(imgs) > 0 {
			m.drop(b.w, "slideshow pictures on a picture background (decision 4)")
		}
	case "slideshow":
		out.Kind = BackgroundSlideshow
		if value != "" {
			m.drop(b.w, "a single picture %q on a slideshow (decision 4)", value)
		}
		for _, im := range imgs {
			s, _ := im.(string)
			if ref := m.picture(b.w, s); ref != "" {
				out.Images = append(out.Images, ref)
			}
		}
		out.Interval, out.TransitionDuration = interval, duration
		if transition != "" && !slices.Contains(BackgroundTransitions, transition) {
			m.drop(b.w, "transition %q, not one HOPS knows (the converter's job)", transition)
		} else {
			out.Transition = transition
		}
	default:
		m.drop(b.w, "background of type %q", kind)
		return nil
	}
	if out.Kind != BackgroundSlideshow && (interval != nil || transition != "" || duration != nil) {
		m.drop(b.w, "slideshow timing on a %s background (decision 4)", out.Kind)
	}
	if out.Kind == BackgroundColour {
		if fit != "" || overlay != nil || blur != nil {
			m.drop(b.w, "fit or overlay on a colour background (decision 4)")
		}
	} else {
		out.Fit, out.OverlayOpacity, out.OverlayBlur = fit, overlay, blur
	}
	return out
}

func (m *fixtureMapper) items(c *obj, tabLevel bool) []*Item {
	out := []*Item{}
	kids, _ := c.take("children").([]any)
	for _, k := range kids {
		n, _ := k.(configdoc.Obj)
		out = append(out, m.item(m.open(c.w+" item "+fmt.Sprint(n["id"]), n), n, tabLevel))
	}
	return out
}

// item maps item x (raw is the same object, untouched, for configdoc's helpers).
func (m *fixtureMapper) item(x *obj, raw configdoc.Obj, tabLevel bool) *Item {
	defer x.done()
	it := &Item{ID: x.str("id"), Size: x.str("size"), Name: x.str("name"), Description: x.str("description"), Look: m.look(x)}
	var w, h int
	if p := x.sub("placement", "placement"); p != nil {
		if tabLevel {
			it.Placement = &Placement{X: p.whole("x"), Y: p.whole("y")}
			w, h = p.whole("w"), p.whole("h")
		}
		p.done()
	}
	for _, k := range []string{"order", "showStatus"} {
		if x.take(k) != nil {
			m.drop(x.w, "%s (a leftover)", k)
		}
	}
	kind, typ := x.str("kind"), x.str("type")
	if kind == "folder" {
		it.Kind = KindFolder
		f := &Folder{Open: x.str("display") != "collapsed", ContentSize: x.str("contentSize"), ItemSizing: x.str("itemSizing"),
			Shape: x.str("shape"), TabPosition: x.str("tabPosition"), MinimisedIcon: x.str("minimisedIcon"),
			ShowTitle: x.bool("showTitle", true), StopsStatusChecks: x.take("statusChecksEnabled") == false}
		if mt := x.sub("maxTiles", "maxTiles"); mt != nil {
			cols, rows := mt.whole("cols"), mt.whole("rows")
			mt.done()
			if tabLevel {
				m.drop(x.w, "most-per-page on a tab-level folder (decision 4)")
			} else {
				f.MaxTiles = &MaxTiles{Cols: cols, Rows: rows}
			}
		}
		if f.TabPosition != "" && !slices.Contains(FolderShapesWithTab, f.Shape) {
			m.drop(x.w, "tab position on a shape without a tab (decision 4)")
			f.TabPosition = ""
		}
		if it.Icon != "" && it.Icon != "none" && !f.ShowTitle && f.MinimisedIcon != "own" {
			m.drop(x.w, "an icon shown nowhere (decision 4)")
			it.Icon = ""
		}
		if tabLevel {
			it.Placement.W, it.Placement.H = w, h
		}
		f.Background = m.background(x.sub("background", "background"))
		f.Items = []*Item{}
		if content := x.sub("content", "content"); content != nil {
			f.Items = m.items(content, false)
			content.done()
		}
		if f.ItemSizing == "own" && f.ContentSize != "" && len(f.Items) > 0 {
			m.drop(x.w, "one size for items that each keep their own (decision 4)")
			f.ContentSize = ""
		}
		it.Folder = f
		return it
	}
	if kind != "tile" {
		m.drop(x.w, "kind %q (read as a tile)", kind)
	}
	switch typ {
	case "note":
		it.Kind = KindNote
		it.Note = m.note(x)
		if tabLevel && configdoc.IsWideNote(raw) {
			it.Placement.W, it.Placement.H = w, h
		}
		for _, k := range []string{"url", "openMode", "statusCheck", "awayUrl"} {
			if x.take(k) != nil {
				m.drop(x.w, "a note's %s", k)
			}
		}
	case "sshScript":
		it.Kind = KindScript
		s := &Script{Computer: x.str("computer"), Action: x.str("action"), ShowOutput: x.bool("showOutput", true),
			WhenClicked: x.str("whenClicked"), StopAfterMinutes: x.int("stopAfterMinutes"),
			SignedInOnly: x.bool("signedInOnly", true)}
		if s.WhenClicked == "" {
			s.WhenClicked = "run"
		}
		for _, k := range []string{"url", configdoc.AwayURLKey, "openMode", "statusCheck"} {
			if x.take(k) != nil {
				m.drop(x.w, "a script tile's %s", k)
			}
		}
		if !m.helpers[s.Computer] {
			if _, err := m.db.Exec(`INSERT INTO helpers (id, name, secret_hash, added_at, paired_at) VALUES (?, 'Test', x'00', 1, 1)`, s.Computer); err != nil {
				m.t.Fatal(err)
			}
			m.helpers[s.Computer] = true
		}
		it.Script = s
	default:
		if typ != "" && typ != "link" {
			m.drop(x.w, "tile type %q (read as a link)", typ)
		}
		it.Kind = KindLink
		l := &Link{URL: x.str("url"), AwayURL: x.str(configdoc.AwayURLKey), OpenMode: x.str("openMode")}
		if l.URL == "" {
			m.drop(x.w, "an empty address (set to https://example.invalid for the test)")
			l.URL = "https://example.invalid"
		}
		if sc := x.sub("statusCheck", "statusCheck"); sc != nil {
			l.StatusCheck = sc.bool("enabled", false)
			timeout, must, codes := sc.int("timeoutSeconds"), sc.str("mustContain"), sc.str("upCodes")
			if l.StatusCheck {
				l.TimeoutSeconds, l.MustContain = timeout, must
				parsed, err := configdoc.ParseUpCodes(codes)
				if err != nil {
					m.drop(sc.w, "up codes %q don't read: %v", codes, err)
				}
				for _, r := range parsed {
					l.UpCodes = append(l.UpCodes, CodeRange{r.Lo, r.Hi})
				}
			} else if timeout != nil || must != "" || codes != "" {
				m.drop(sc.w, "check rules while the check is off (decision 4)")
			}
			sc.done()
		}
		it.Link = l
	}
	return it
}

func (m *fixtureMapper) note(x *obj) *Note {
	out := &Note{Shape: x.str("shape"), Pin: x.str("pin"), PinColor: m.colour(x.w, "pin colour", x.str("pinColor")),
		PinMetal: x.str("pinMetal"), PinAt: x.str("notePinAt"), Droop: x.bool("noteDroop", false), Tape: x.str("tape"),
		Tail: x.str("noteTail"), Fold: x.str("noteFold")}
	if out.Shape != "pinned" && (out.Pin != "" || out.PinColor != "" || out.PinMetal != "" || out.PinAt != "" || out.Droop) {
		m.drop(x.w, "pin on a %q note (decision 4)", out.Shape)
		out.Pin, out.PinColor, out.PinMetal, out.PinAt, out.Droop = "", "", "", "", false
	}
	if out.Droop && out.PinAt != "left" && out.PinAt != "right" {
		m.drop(x.w, "droop with a centre pin (decision 4)")
		out.Droop = false
	}
	if out.Shape != "taped" && out.Tape != "" {
		m.drop(x.w, "tape on a %q note (decision 4)", out.Shape)
		out.Tape = ""
	}
	if out.Shape != "speech" && out.Shape != "thought" && out.Tail != "" {
		m.drop(x.w, "tail on a %q note (decision 4)", out.Shape)
		out.Tail = ""
	}
	if out.Shape != "sticky" && out.Fold != "" {
		m.drop(x.w, "fold on a %q note (decision 4)", out.Shape)
		out.Fold = ""
	}
	return out
}
