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
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// A TEST-ONLY mapper from today's dashboard document (configdoc's fixtures) to the model, so the round
// trip runs over real dashboards (controller's ruling, 2026-11-28, Q3). It is NOT the converter:
// phase 2.1 builds that (with decision 6 and the listing for the admin) and replaces this. It maps
// pictures simply (mdi:/iconoir: keys stay keys, /api/icons/dashboard/x.svg is app:x, /presets/f is
// preset:f, an uploaded picture becomes a test row of yours) and names every value the model can't
// hold or that decision 4 drops, so nothing is lost quietly even here.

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
// the helpers they need to db.
func fixtureDashboards(t *testing.T, db *sql.DB, name string) ([]*Dashboard, []string) {
	t.Helper()
	m := &fixtureMapper{t: t, db: db, yours: map[string]string{}, helpers: map[string]bool{}}
	doc := fixtureDoc(t, name)
	var out []*Dashboard
	list, _ := doc["dashboards"].([]any)
	for i, x := range list {
		d, _ := x.(configdoc.Obj)
		out = append(out, m.dashboard(d, i))
	}
	return out, m.dropped
}

func (m *fixtureMapper) drop(where, format string, args ...any) {
	m.dropped = append(m.dropped, where+": "+fmt.Sprintf(format, args...))
}

func str(o configdoc.Obj, k string) string { s, _ := o[k].(string); return s }

func numPtr(o configdoc.Obj, k string) *float64 {
	f, ok := o[k].(float64)
	if !ok {
		return nil
	}
	return &f
}

func intPtr(o configdoc.Obj, k string) *int {
	f, ok := o[k].(float64)
	if !ok {
		return nil
	}
	i := int(math.Round(f))
	return &i
}

func boolOr(o configdoc.Obj, k string, def bool) bool {
	if b, ok := o[k].(bool); ok {
		return b
	}
	return def
}

func (m *fixtureMapper) colour(where, what, s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s != "" && !isColour(s) {
		m.drop(where, "%s %q isn't #rgb or #rrggbb", what, s)
		return ""
	}
	return s
}

func (m *fixtureMapper) dashboard(d configdoc.Obj, i int) *Dashboard {
	w := "dashboard " + str(d, "id")
	out := &Dashboard{ID: str(d, "id"), Name: str(d, "name"), Path: str(d, "path"), Position: i, Revision: 1,
		AdminOnly: boolOr(d, "adminOnly", false), NewItemSize: str(d, "newItemSize"), Tabs: []*Tab{}}
	if strings.Trim(out.Path, "/") == "" {
		m.drop(w, "no address (given /%s for the test)", out.ID)
		out.Path = out.ID
	}
	out.Path = "/" + strings.TrimLeft(out.Path, "/")
	if h, ok := d["header"].(configdoc.Obj); ok {
		if boolOr(h, "showLeft", true) {
			out.Header.LeftText = str(h, "leftText")
		} else if str(h, "leftText") != "" {
			m.drop(w, "hidden left text (decision 4)")
		}
		switch {
		case !boolOr(h, "showCenter", true):
			out.Header.Title = "none"
			if str(h, "centerTitle") != "" {
				m.drop(w, "hidden title text (decision 4)")
			}
		case str(h, "centerTitle") != "":
			out.Header.Title, out.Header.TitleText = "own", str(h, "centerTitle")
		}
	}
	if s, ok := d["settings"].(configdoc.Obj); ok {
		if b, ok := s["statusChecksEnabled"].(bool); ok {
			if b {
				m.drop(w, "status checks 'on' (only off is stored, decision 7)")
			} else {
				out.Settings.StatusChecksEnabled = &b
			}
		}
		out.Settings.StatusCheckIntervalMinutes = intPtr(s, "statusCheckIntervalMinutes")
		out.Settings.StatusCheckTimeoutSeconds = intPtr(s, "statusCheckTimeoutSeconds")
		out.Settings.EditIdleTimeoutMinutes = intPtr(s, "editIdleTimeoutMinutes")
		if b, ok := s["animatedFolderBackgrounds"].(bool); ok {
			out.Settings.AnimatedFolderBackgrounds = &b
		}
	}
	for _, k := range []string{"theme", "order"} {
		if _, has := d[k]; has {
			m.drop(w, "%s (a 2.x leftover)", k)
		}
	}
	out.Background = m.background(w, d["background"])
	tabs, _ := d["tabs"].([]any)
	for _, x := range tabs {
		t, _ := x.(configdoc.Obj)
		tw := w + " tab " + str(t, "id")
		tab := &Tab{ID: str(t, "id"), Name: str(t, "name"), Look: m.look(tw, t), Items: []*Item{}}
		tab.StopsStatusChecks = t["statusChecksEnabled"] == false
		tab.Background = m.background(tw, t["background"])
		root, _ := t["root"].(configdoc.Obj)
		tab.Items = m.items(tw, root, true)
		out.Tabs = append(out.Tabs, tab)
	}
	return out
}

func (m *fixtureMapper) look(w string, o configdoc.Obj) Look {
	return Look{Icon: m.icon(w, o), IconBgColor: m.colour(w, "icon backing", str(o, "iconBgColor")),
		Color: m.colour(w, "colour", str(o, "color")), Opacity: numPtr(o, "opacity"),
		TextOpacity: numPtr(o, "textOpacity"), IconOpacity: numPtr(o, "iconOpacity"), TextColor: str(o, "textColor")}
}

func (m *fixtureMapper) icon(w string, o configdoc.Obj) string {
	if o["noIcon"] == true {
		return "none"
	}
	if u := str(o, "iconUrl"); u != "" {
		if name, ok := strings.CutPrefix(u, "/api/icons/dashboard/"); ok {
			return "app:" + strings.TrimSuffix(strings.TrimSuffix(name, ".svg"), ".png")
		}
		if strings.HasPrefix(u, "/icons/") || strings.HasPrefix(u, "/api/icons/") {
			return m.mine("icons", u)
		}
		m.drop(w, "icon address %q (the converter's job)", u)
		return ""
	}
	if s := str(o, "icon"); s != "" {
		if isIconKey(s) {
			return s
		}
		m.drop(w, "icon %q", s)
	}
	return ""
}

func (m *fixtureMapper) picture(w, addr string) string {
	if f, ok := strings.CutPrefix(addr, "/presets/"); ok {
		return "preset:" + f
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
	id, _ := r.LastInsertId()
	m.yours[table+addr] = YoursRef(id)
	return YoursRef(id)
}

func (m *fixtureMapper) background(w string, x any) *Background {
	b, ok := x.(configdoc.Obj)
	if !ok {
		return nil
	}
	w += " background"
	if b["inherit"] == true {
		if str(b, "value") != "" || b["images"] != nil {
			m.drop(w, "kept picture behind 'use what's behind' (decision 4)")
		}
		return nil
	}
	out := &Background{Opacity: numPtr(b, "opacity")}
	switch str(b, "type") {
	case "color":
		out.Kind = BackgroundColour
		out.Color = m.colour(w, "colour", str(b, "value"))
		if out.Color == "" {
			return nil
		}
	case "image":
		out.Kind = BackgroundPicture
		if out.Picture = m.picture(w, str(b, "value")); out.Picture == "" {
			return nil
		}
	case "slideshow":
		out.Kind = BackgroundSlideshow
		imgs, _ := b["images"].([]any)
		for _, im := range imgs {
			s, _ := im.(string)
			if ref := m.picture(w, s); ref != "" {
				out.Images = append(out.Images, ref)
			}
		}
		out.Interval, out.Transition = intPtr(b, "interval"), str(b, "transition")
		out.TransitionDuration = numPtr(b, "transitionDuration")
		if out.Transition != "" && !slices.Contains(BackgroundTransitions, out.Transition) {
			m.drop(w, "transition %q, not one HOPS knows (the converter's job)", out.Transition)
			out.Transition = ""
		}
	default:
		m.drop(w, "background of type %q", str(b, "type"))
		return nil
	}
	if out.Kind != BackgroundColour {
		out.Fit, out.OverlayOpacity, out.OverlayBlur = str(b, "fit"), numPtr(b, "overlayOpacity"), intPtr(b, "overlayBlur")
	}
	return out
}

func (m *fixtureMapper) items(w string, c configdoc.Obj, tabLevel bool) []*Item {
	out := []*Item{}
	kids, _ := c["children"].([]any)
	for _, x := range kids {
		n, _ := x.(configdoc.Obj)
		out = append(out, m.item(w, n, tabLevel))
	}
	return out
}

func (m *fixtureMapper) item(w string, n configdoc.Obj, tabLevel bool) *Item {
	w += " item " + str(n, "id")
	it := &Item{ID: str(n, "id"), Size: str(n, "size"), Name: str(n, "name"), Description: str(n, "description"),
		Look: m.look(w, n)}
	p, _ := n["placement"].(configdoc.Obj)
	if tabLevel {
		it.Placement = &Placement{X: int(p["x"].(float64)), Y: int(p["y"].(float64))}
	}
	for _, k := range []string{"order", "showStatus"} {
		if _, has := n[k]; has {
			m.drop(w, "%s (a leftover)", k)
		}
	}
	if n["kind"] == "folder" {
		it.Kind = KindFolder
		f := &Folder{Open: n["display"] != "collapsed", ContentSize: str(n, "contentSize"), ItemSizing: str(n, "itemSizing"),
			Shape: str(n, "shape"), TabPosition: str(n, "tabPosition"), MinimisedIcon: str(n, "minimisedIcon"),
			ShowTitle: boolOr(n, "showTitle", true), StopsStatusChecks: n["statusChecksEnabled"] == false}
		if mt, ok := n["maxTiles"].(configdoc.Obj); ok {
			if tabLevel {
				m.drop(w, "most-per-page on a tab-level folder (decision 4)")
			} else {
				f.MaxTiles = &MaxTiles{Cols: int(mt["cols"].(float64)), Rows: int(mt["rows"].(float64))}
			}
		}
		if tabLevel {
			it.Placement.W, it.Placement.H = int(p["w"].(float64)), int(p["h"].(float64))
		}
		f.Background = m.background(w, n["background"])
		content, _ := n["content"].(configdoc.Obj)
		f.Items = m.items(w, content, false)
		it.Folder = f
		return it
	}
	switch str(n, "type") {
	case "note":
		it.Kind = KindNote
		it.Note = m.note(w, n)
		if tabLevel && configdoc.IsWideNote(n) {
			it.Placement.W, it.Placement.H = int(p["w"].(float64)), int(p["h"].(float64))
		}
		for _, k := range []string{"url", "openMode", "statusCheck"} {
			if _, has := n[k]; has {
				m.drop(w, "a note's %s", k)
			}
		}
	case "sshScript":
		it.Kind = KindScript
		s := &Script{Computer: str(n, "computer"), Action: str(n, "action"), ShowOutput: boolOr(n, "showOutput", true),
			WhenClicked: str(n, "whenClicked"), StopAfterMinutes: intPtr(n, "stopAfterMinutes"),
			SignedInOnly: boolOr(n, "signedInOnly", true)}
		if s.WhenClicked == "" {
			s.WhenClicked = "run"
		}
		if !m.helpers[s.Computer] {
			if _, err := m.db.Exec(`INSERT INTO helpers (id, name, secret_hash, paired_at) VALUES (?, 'Test', x'00', 1)`, s.Computer); err != nil {
				m.t.Fatal(err)
			}
			m.helpers[s.Computer] = true
		}
		it.Script = s
	default:
		it.Kind = KindLink
		l := &Link{URL: str(n, "url"), AwayURL: str(n, configdoc.AwayURLKey), OpenMode: str(n, "openMode")}
		if l.URL == "" {
			m.drop(w, "an empty address (set to https://example.invalid for the test)")
			l.URL = "https://example.invalid"
		}
		if sc, ok := n["statusCheck"].(configdoc.Obj); ok {
			l.StatusCheck = sc["enabled"] == true
			rules := intPtr(sc, "timeoutSeconds") != nil || str(sc, "mustContain") != "" || str(sc, "upCodes") != ""
			if l.StatusCheck {
				l.TimeoutSeconds, l.MustContain = intPtr(sc, "timeoutSeconds"), str(sc, "mustContain")
				if codes, err := configdoc.ParseUpCodes(str(sc, "upCodes")); err == nil {
					for _, r := range codes {
						l.UpCodes = append(l.UpCodes, CodeRange{r.Lo, r.Hi})
					}
				}
			} else if rules {
				m.drop(w, "check rules while the check is off (decision 4)")
			}
		}
		it.Link = l
	}
	return it
}

func (m *fixtureMapper) note(w string, n configdoc.Obj) *Note {
	out := &Note{Shape: str(n, "shape"), Pin: str(n, "pin"), PinColor: m.colour(w, "pin colour", str(n, "pinColor")),
		PinMetal: str(n, "pinMetal"), PinAt: str(n, "notePinAt"), Droop: n["noteDroop"] == true, Tape: str(n, "tape"),
		Tail: str(n, "noteTail"), Fold: str(n, "noteFold")}
	if out.Shape != "pinned" && (out.Pin != "" || out.PinColor != "" || out.PinMetal != "" || out.PinAt != "" || out.Droop) {
		m.drop(w, "pin on a %q note (decision 4)", out.Shape)
		out.Pin, out.PinColor, out.PinMetal, out.PinAt, out.Droop = "", "", "", "", false
	}
	if out.Droop && out.PinAt != "left" && out.PinAt != "right" {
		m.drop(w, "droop with a centre pin (decision 4)")
		out.Droop = false
	}
	if out.Shape != "taped" && out.Tape != "" {
		m.drop(w, "tape on a %q note (decision 4)", out.Shape)
		out.Tape = ""
	}
	if out.Shape != "speech" && out.Shape != "thought" && out.Tail != "" {
		m.drop(w, "tail on a %q note (decision 4)", out.Shape)
		out.Tail = ""
	}
	if out.Shape != "sticky" && out.Fold != "" {
		m.drop(w, "fold on a %q note (decision 4)", out.Shape)
		out.Fold = ""
	}
	return out
}
