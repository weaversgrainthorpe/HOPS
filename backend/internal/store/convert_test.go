package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// The converter over every dashboards fixture (plan phase 2.1: "every fixture (v2 basic, messy, duplicate
// ids, the 3.1 forms, the Sample, the owner's real exports) converts; field-by-field, the meaning equals
// the old document's, and every difference is on the list"). It replaces phase 1.3's test-only mapper.

// convertFixtures are the files holding dashboards: configdoc's fixtures and the Sample.
var convertFixtures = []string{
	"configdoc/testdata/real_sample.json", "configdoc/testdata/real_weavers.json", "configdoc/testdata/v2_dup_ids.json",
	"configdoc/testdata/v2_basic.json", "configdoc/testdata/v2_basic.v31.json", "configdoc/testdata/v2_messy.json",
	"configdoc/testdata/v2_messy.v31.json", "configdoc/testdata/v3_full_fields.json",
	"configdoc/testdata/v3_showcase_export.json", "sampleplace/sample.json",
}

// rawFixture reads a fixture as stored: an export's document is inside its envelope, which carries the
// version (an import unwraps it the same way).
func rawFixture(t *testing.T, name string) configdoc.Obj {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", name))
	if err != nil {
		t.Fatal(err)
	}
	var doc configdoc.Obj
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if c, ok := doc["config"].(configdoc.Obj); ok {
		if _, has := c["schemaVersion"]; !has {
			c["schemaVersion"] = doc["schemaVersion"]
		}
		return c
	}
	for _, k := range []string{"exportType", "exportedAt", "format"} {
		delete(doc, k) // the envelope's own keys, on an export with no config wrapper
	}
	return doc
}

// dirPictures is OldPictures over an old data folder made under t.TempDir(): "/icons/x.png" is
// <dir>/icons/x.png. An outside address is found under <dir>/outside/<its address, escaped> (what the
// one-time pass copied). It records every reference asked for.
type dirPictures struct {
	dir   string
	asked []string
	fail  error
}

func (p *dirPictures) file(ref string) string {
	if strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") {
		return filepath.Join(p.dir, "outside", strings.NewReplacer("/", "_", ":", "_", "?", "_").Replace(ref))
	}
	return filepath.Join(p.dir, filepath.FromSlash(strings.TrimPrefix(strings.TrimPrefix(ref, "/api"), "/")))
}

func (p *dirPictures) Picture(list, ref string) (OldPicture, bool, error) {
	p.asked = append(p.asked, list+" "+ref)
	if p.fail != nil {
		return OldPicture{}, false, p.fail
	}
	b, err := os.ReadFile(p.file(ref))
	if errors.Is(err, os.ErrNotExist) {
		return OldPicture{}, false, nil
	}
	return OldPicture{Bytes: b}, err == nil, err
}

func (p *dirPictures) put(t *testing.T, ref string, b []byte) {
	t.Helper()
	f := p.file(ref)
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// oldPictureRefs is every picture reference in doc that is a file of yours (not a built-in).
func oldPictureRefs(doc configdoc.Obj) []string {
	var out []string
	var walk func(v any, key string)
	walk = func(v any, key string) {
		switch t := v.(type) {
		case configdoc.Obj:
			for k, e := range t {
				walk(e, k)
			}
		case []any:
			for _, e := range t {
				walk(e, key)
			}
		case string:
			if (key == "iconUrl" || key == "value" || key == "images") && (strings.HasPrefix(t, "/icons/") ||
				strings.HasPrefix(t, "/api/icons/") && !strings.HasPrefix(t, "/api/icons/dashboard/") ||
				strings.HasPrefix(t, "/backgrounds/") || strings.HasPrefix(t, "/api/backgrounds/")) {
				out = append(out, t)
			}
		}
	}
	walk(doc, "")
	sort.Strings(out)
	return out
}

// computers is every remote script tile's computer in doc.
func computers(doc configdoc.Obj) []string {
	seen := map[string]bool{}
	var out []string
	var walk func(v any)
	walk = func(v any) {
		switch t := v.(type) {
		case configdoc.Obj:
			if c, ok := t["computer"].(string); ok && t["type"] == "sshScript" && c != "" && !seen[c] {
				seen[c] = true
				out = append(out, c)
			}
			for _, e := range t {
				walk(e)
			}
		case []any:
			for _, e := range t {
				walk(e)
			}
		}
	}
	walk(doc)
	return out
}

// converted is one fixture converted and saved into a fresh database (on ONE connection).
type converted struct {
	db    *sql.DB
	pics  *Pictures
	old   *dirPictures
	conv  *Converted
	trees map[string]*Tree
	files map[string][]byte // an old reference → the bytes the test gave it
}

// checkConvertedTrees checks each stored dashboard is what was converted (at its revision: one past the old one,
// or 1; phase 3.2), and that
// Assemble after the commit gives the same tree as the save answered.
func checkConvertedTrees(t *testing.T, db *sql.DB, conv *Converted, trees []*Tree) map[string]*Tree {
	t.Helper()
	out := map[string]*Tree{}
	for i, d := range conv.Dashboards {
		tree := trees[i]
		want := clone(t, d)
		want.Revision, want.Position = max(d.Revision, 1), tree.Dashboard.Position
		got, _ := json.Marshal(tree.Dashboard)
		w, _ := json.Marshal(want)
		if string(got) != string(w) {
			t.Fatalf("the saved dashboard isn't what was converted:\n got %s\nwant %s", got, w)
		}
		again, err := Assemble(bg, db, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		a, _ := json.Marshal(again)
		sv, _ := json.Marshal(tree)
		if string(a) != string(sv) {
			t.Fatalf("Assemble after the save differs from Save's answer:\n%s\n%s", a, sv)
		}
		out[d.ID] = tree
	}
	return out
}

// convertInto converts doc into db, with every picture of yours it names present in the old data
// folder (each different), and saves every dashboard with SaveDashboard.
func convertInto(t *testing.T, db *sql.DB, doc configdoc.Obj, prepare func(*dirPictures)) (*converted, error) {
	t.Helper()
	old := &dirPictures{dir: t.TempDir()}
	files := map[string][]byte{}
	for _, ref := range oldPictureRefs(doc) {
		b := pngBytes(ref)
		files[ref] = b
		old.put(t, ref, b)
	}
	if prepare != nil {
		prepare(old)
	}
	for _, c := range computers(doc) {
		mustExec(t, db, `INSERT INTO helpers (id, name, secret_hash, added_at, paired_at) VALUES (?, 'Test', x'00', 1, 1)`, c)
	}
	pics := NewPictures(filepath.Join(t.TempDir(), "pictures"))
	var conv *Converted
	var trees []*Tree
	// The pictures and every dashboard in ONE transaction (ConvertAndSave inside WithPictures's).
	err := pics.WithPictures(context.Background(), db, func(tx *sql.Tx, add *Adder) (err error) {
		conv, trees, err = ConvertAndSave(context.Background(), tx, add, doc, old)
		return err
	})
	out := &converted{db: db, pics: pics, old: old, conv: conv, trees: map[string]*Tree{}, files: files}
	if err != nil {
		return out, err
	}
	out.trees = checkConvertedTrees(t, db, conv, trees)
	return out, nil
}

func convertFixture(t *testing.T, name string) (*converted, error) {
	t.Helper()
	return convertInto(t, created(t), rawFixture(t, name), nil)
}

// kindsCount is the listing's items by kind, "kind ×n", sorted.
func kindsCount(changes []Change) string {
	n := map[string]int{}
	for _, c := range changes {
		n[c.Kind]++
	}
	var out []string
	for k, v := range n {
		out = append(out, fmt.Sprintf("%s ×%d", k, v))
	}
	sort.Strings(out)
	return strings.Join(out, ", ")
}

// Every fixture converts and saves; the Assemble after each save equals what was converted (mustSave).
func TestConvertEveryFixture(t *testing.T) {
	for _, name := range convertFixtures {
		t.Run(filepath.Base(name), func(t *testing.T) {
			got, err := convertFixture(t, name)
			if err != nil {
				t.Fatalf("not converted: %v", err)
			}
			items := 0
			for _, d := range got.conv.Dashboards {
				d.Walk(func(*Tab, []*Item, *Item) { items++ })
			}
			t.Logf("%d dashboards, %d tiles and folders; listing: %s", len(got.conv.Dashboards), items, kindsCount(got.conv.Changes))
			for _, c := range got.conv.Changes {
				t.Logf("  %s | %s", c.Words(), c.Detail())
			}
		})
	}
}

// ---- field by field: the meaning equals the old document's, and every difference is listed ----

// meaning compares an old document (in today's 3.2 form) with what the converter stored, field by
// field, independently of the converter's code: each old value is spelled the new way here by hand
// (display "collapsed" is closed, a missing type is a link, …), and wherever the stored value differs
// the listing must name that thing and that field.
type meaning struct {
	t      *testing.T
	got    *converted
	listed map[string]map[string][]Change // id → old field → the changes listed for it
	used   map[string]bool                // id+field listings a difference was found for
	bad    []string
}

func newMeaning(t *testing.T, got *converted) *meaning {
	m := &meaning{t: t, got: got, listed: map[string]map[string][]Change{}, used: map[string]bool{}}
	for _, c := range got.conv.Changes {
		if c.ID == "" {
			continue
		}
		if m.listed[c.ID] == nil {
			m.listed[c.ID] = map[string][]Change{}
		}
		m.listed[c.ID][c.Field] = append(m.listed[c.ID][c.Field], c)
	}
	return m
}

// same: old (as the new model spells it) and now are the same, or the difference is listed under one
// of fields for id.
func (m *meaning) same(id, what string, old, now any, fields ...string) {
	if equalValue(old, now) {
		return
	}
	// A difference is excused only by a change that names that value: listed under the value's own
	// field, or, written "background@<kind>" or "background:<reason>", the folder colour ruling's change
	// of that kind or reason (review 1, M8: never any change under the same id).
	for _, f := range fields {
		field, kind, _ := strings.Cut(f, "@")
		field, reason, _ := strings.Cut(field, ":")
		for _, c := range m.listed[id][field] {
			if (kind == "" || c.Kind == kind) && (reason == "" || c.Reason == reason) {
				m.used[id+" "+f] = true
				return
			}
		}
	}
	m.bad = append(m.bad, fmt.Sprintf("%s %s: was %s, now %s, and the listing doesn't say so (fields %v)", id, what,
		showValue(old), showValue(now), fields))
}

// exact: a difference here is never allowed (the structure: which things exist, in which order).
func (m *meaning) exact(id, what string, old, now any) {
	if !equalValue(old, now) {
		m.bad = append(m.bad, fmt.Sprintf("%s %s: was %s, now %s", id, what, showValue(old), showValue(now)))
	}
}

func showValue(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// equalValue compares through JSON with pointers followed, so *int 3, *float64 3 and 3.0 are equal and
// nil, "" and an absent value are equal.
func equalValue(a, b any) bool {
	norm := func(v any) any {
		bs, _ := json.Marshal(v)
		var out any
		_ = json.Unmarshal(bs, &out)
		if out == "" {
			return nil
		}
		if l, ok := out.([]any); ok && len(l) == 0 {
			return nil
		}
		return out
	}
	return showValue(norm(a)) == showValue(norm(b))
}

func str(o configdoc.Obj, k string) string { s, _ := o[k].(string); return s }

func boolOr(o configdoc.Obj, k string, def bool) bool {
	if b, ok := o[k].(bool); ok {
		return b
	}
	return def
}

// pictureMeans says whether pointer now stands for old reference ref: a built-in by key, or a picture of
// yours whose file holds the bytes the test gave ref.
func (m *meaning) pictureMeans(list, ref, now string) bool {
	switch {
	case ref == "":
		return now == ""
	case strings.HasPrefix(ref, "/api/icons/dashboard/"):
		n := strings.TrimPrefix(ref, "/api/icons/dashboard/")
		return now == "app:"+strings.TrimSuffix(n, filepath.Ext(n))
	case strings.HasPrefix(ref, "/presets/"):
		return now == "preset:"+strings.TrimPrefix(ref, "/presets/")
	}
	b, ok := m.got.files[ref]
	id, mine := parseYours(now)
	if !ok || !mine {
		return now == ref // a set icon's name
	}
	var sha string
	if err := m.got.db.QueryRow(`SELECT picture_sha256 FROM `+list+` WHERE id = ?`, id).Scan(&sha); err != nil {
		m.t.Fatal(err)
	}
	return sha == fingerprint(b)
}

// icon checks a level's icon. tile: a link or remote script tile (it has a No icon switch).
func (m *meaning) icon(id string, o configdoc.Obj, now string, tile bool) {
	u, s := strings.TrimSpace(str(o, "iconUrl")), strings.TrimSpace(str(o, "icon"))
	ok := false
	switch {
	case tile && boolOr(o, "noIcon", false):
		ok = now == "none"
	case u != "":
		ok = m.pictureMeans("icons", u, now)
	default:
		ok = now == s
	}
	if !ok {
		m.same(id, "icon", map[string]any{"icon": s, "iconUrl": u, "noIcon": o["noIcon"]}, now, "icon", "iconUrl", "noIcon")
	}
}

func (m *meaning) look(id string, o configdoc.Obj, l Look, tile bool) {
	m.icon(id, o, l.Icon, tile)
	m.same(id, "icon backing", o["iconBgColor"], l.IconBgColor, "iconBgColor")
	m.same(id, "colour", o["color"], l.Color, "color", "background@"+ChangeFolderColour)
	m.same(id, "opacity", o["opacity"], l.Opacity, "opacity", "background:"+reasonOpacityCarried)
	m.same(id, "text opacity", o["textOpacity"], l.TextOpacity, "textOpacity")
	m.same(id, "icon opacity", o["iconOpacity"], l.IconOpacity, "iconOpacity")
	// Auto is the default, stored absent (decision 5): an old "auto" means the same as none.
	oldText := o["textColor"]
	if oldText == "auto" {
		oldText = nil
	}
	m.same(id, "text colour", oldText, l.TextColor, "textColor")
}

// background checks owner id's background. folder: an old colour background may have become the
// folder's colour (ruling "folder colour", listed under "background").
func (m *meaning) background(id string, raw any, now *Background) {
	o, _ := raw.(configdoc.Obj)
	if o == nil || boolOr(o, "inherit", false) {
		if now != nil {
			m.bad = append(m.bad, id+" background: was what's behind, now has one")
		}
		for k, v := range o {
			if k != "inherit" && !empty(v) {
				m.same(id, "background "+k, v, nil, k)
			}
		}
		return
	}
	typ := str(o, "type")
	want := map[string]string{"color": BackgroundColour, "image": BackgroundPicture, "slideshow": BackgroundSlideshow}[typ]
	if now == nil {
		m.same(id, "background", typ, nil, "type", "value", "background")
		return
	}
	m.exact(id, "background kind", want, now.Kind)
	allowed := map[string]bool{"opacity": true}
	switch typ {
	case "color":
		m.same(id, "background colour", o["value"], now.Color, "value")
	case "image":
		if !m.pictureMeans("backgrounds", str(o, "value"), now.Picture) {
			m.same(id, "background picture", o["value"], now.Picture, "value")
		}
	case "slideshow":
		imgs, _ := o["images"].([]any)
		okAll := len(imgs) == len(now.Images)
		for i := 0; okAll && i < len(imgs); i++ {
			s, _ := imgs[i].(string)
			okAll = m.pictureMeans("backgrounds", s, now.Images[i])
		}
		if !okAll {
			m.same(id, "slideshow pictures", imgs, now.Images, "images")
		}
		for _, k := range []string{"interval", "transition", "transitionDuration"} {
			allowed[k] = true
		}
	}
	// The overlay is kept on every kind (owner, 2026-11-30: "Allow it, with sliders"); only a picture has a fit.
	allowed["overlayOpacity"], allowed["overlayBlur"] = true, true
	if typ != "color" {
		allowed["fit"] = true
	}
	nowField := map[string]any{"opacity": now.Opacity, "fit": now.Fit, "overlayOpacity": now.OverlayOpacity,
		"overlayBlur": now.OverlayBlur, "interval": now.Interval, "transition": now.Transition,
		"transitionDuration": now.TransitionDuration}
	for k, v := range nowField {
		old := o[k]
		if !allowed[k] {
			old = nil
			if !empty(o[k]) {
				m.same(id, "background "+k, o[k], nil, k)
			}
		}
		m.same(id, "background "+k, old, v, k)
	}
	if typ != "slideshow" {
		m.same(id, "background images", o["images"], nil, "images")
	}
	if typ == "slideshow" {
		m.same(id, "background picture", o["value"], nil, "value")
	}
}

func (m *meaning) dashboard(o configdoc.Obj, d *Dashboard) {
	id := d.ID
	m.same(id, "name", o["name"], d.Name, "name")
	m.same(id, "address", "/"+strings.TrimLeft(str(o, "path"), "/"), d.Path, "path")
	m.same(id, "admin only", boolOr(o, "adminOnly", false), d.AdminOnly, "adminOnly")
	m.same(id, "new item size", o["newItemSize"], d.NewItemSize, "newItemSize")
	h, _ := o["header"].(configdoc.Obj)
	left, leftText := "", ""
	switch {
	case !boolOr(h, "showLeft", true):
		left = "none" // the left side stays off (owner, 2026-11-30: "Keep it")
	case str(h, "leftText") != "":
		left, leftText = "own", str(h, "leftText")
	}
	m.same(id, "header left side", left, d.Header.Left, "showLeft")
	m.same(id, "header left text", leftText, d.Header.LeftText, "leftText")
	title, text := "", ""
	switch {
	case !boolOr(h, "showCenter", true):
		title = "none"
	case str(h, "centerTitle") != "":
		title, text = "own", str(h, "centerTitle")
	}
	m.same(id, "header title", title, d.Header.Title, "centerTitle")
	m.same(id, "header title text", text, d.Header.TitleText, "centerTitle")
	s, _ := o["settings"].(configdoc.Obj)
	var off any
	if s["statusChecksEnabled"] == false {
		off = false
	}
	m.same(id, "status checks", off, d.Settings.StatusChecksEnabled, "statusChecksEnabled")
	m.same(id, "check every", s["statusCheckIntervalMinutes"], d.Settings.StatusCheckIntervalMinutes, "statusCheckIntervalMinutes")
	m.same(id, "wait for", s["statusCheckTimeoutSeconds"], d.Settings.StatusCheckTimeoutSeconds, "statusCheckTimeoutSeconds")
	m.same(id, "leave edit mode", s["editIdleTimeoutMinutes"], d.Settings.EditIdleTimeoutMinutes, "editIdleTimeoutMinutes")
	m.same(id, "moving backgrounds", s["animatedFolderBackgrounds"], d.Settings.AnimatedFolderBackgrounds, "animatedFolderBackgrounds")
	m.background(id, o["background"], d.Background)
	tabs, _ := o["tabs"].([]any)
	m.exact(id, "tab count", len(tabs), len(d.Tabs))
	for i, x := range tabs {
		if i >= len(d.Tabs) {
			break
		}
		to, _ := x.(configdoc.Obj)
		t := d.Tabs[i]
		m.exact(id, "tab order", to["id"], t.ID)
		m.same(t.ID, "name", to["name"], t.Name, "name")
		m.look(t.ID, to, t.Look, false)
		m.same(t.ID, "stops status checks", to["statusChecksEnabled"] == false, t.StopsStatusChecks, "statusChecksEnabled")
		m.background(t.ID, to["background"], t.Background)
		root, _ := to["root"].(configdoc.Obj)
		m.items(t.ID, root, t.Items, true)
	}
}

func (m *meaning) items(owner string, container configdoc.Obj, now []*Item, tabLevel bool) {
	kids, _ := container["children"].([]any)
	m.exact(owner, "item count", len(kids), len(now))
	for i, x := range kids {
		if i >= len(now) {
			break
		}
		o, _ := x.(configdoc.Obj)
		it := now[i]
		m.exact(owner, "item order", o["id"], it.ID)
		m.item(o, it, tabLevel)
	}
}

func (m *meaning) item(o configdoc.Obj, it *Item, tabLevel bool) {
	id := it.ID
	kind := KindLink
	switch {
	case o["kind"] == "folder":
		kind = KindFolder
	case o["type"] == "note":
		kind = KindNote
	case o["type"] == "sshScript":
		kind = KindScript
	}
	m.exact(id, "kind", kind, it.Kind)
	m.same(id, "name", o["name"], it.Name, "name")
	m.same(id, "description", o["description"], it.Description, "description")
	m.same(id, "size", o["size"], it.Size, "size")
	m.look(id, o, it.Look, kind == KindLink || kind == KindScript)
	p, _ := o["placement"].(configdoc.Obj)
	if tabLevel {
		m.same(id, "x", p["x"], it.Placement.X, "placement")
		m.same(id, "y", p["y"], it.Placement.Y, "placement")
		if kind == KindFolder || (kind == KindNote && configdoc.IsWideNote(o)) {
			m.same(id, "w", p["w"], it.Placement.W, "placement")
			m.same(id, "h", p["h"], it.Placement.H, "placement")
		}
	} else if it.Placement != nil {
		m.bad = append(m.bad, id+": inside a folder, but has a place on the tab")
	}
	switch kind {
	case KindFolder:
		f := it.Folder
		m.same(id, "open", o["display"] != "collapsed", f.Open, "display")
		m.same(id, "content size", o["contentSize"], f.ContentSize, "contentSize")
		m.same(id, "item sizing", o["itemSizing"], f.ItemSizing, "itemSizing")
		m.same(id, "shape", o["shape"], f.Shape, "shape")
		m.same(id, "tab position", o["tabPosition"], f.TabPosition, "tabPosition")
		m.same(id, "closed look", o["minimisedIcon"], f.MinimisedIcon, "minimisedIcon")
		m.same(id, "show title", boolOr(o, "showTitle", true), f.ShowTitle, "showTitle")
		m.same(id, "stops status checks", o["statusChecksEnabled"] == false, f.StopsStatusChecks, "statusChecksEnabled")
		m.same(id, "most per page", o["maxTiles"], f.MaxTiles, "maxTiles")
		m.background(id, o["background"], f.Background)
		content, _ := o["content"].(configdoc.Obj)
		m.items(id, content, f.Items, false)
	case KindLink:
		l := it.Link
		m.same(id, "address", o["url"], l.URL, "url")
		m.same(id, "away address", o[configdoc.AwayURLKey], l.AwayURL, configdoc.AwayURLKey)
		m.same(id, "way of opening", o["openMode"], l.OpenMode, "openMode")
		sc, _ := o["statusCheck"].(configdoc.Obj)
		m.same(id, "status check", sc["enabled"] == true, l.StatusCheck, "enabled")
		m.same(id, "check's wait", sc["timeoutSeconds"], l.TimeoutSeconds, "timeoutSeconds")
		m.same(id, "must contain", sc["mustContain"], l.MustContain, "mustContain")
		var codes []string
		if parsed, err := configdoc.ParseUpCodes(str(sc, "upCodes")); err == nil {
			for _, r := range parsed {
				codes = append(codes, fmt.Sprintf("%d-%d", r.Lo, r.Hi))
			}
		}
		var nowCodes []string
		for _, r := range l.UpCodes {
			nowCodes = append(nowCodes, fmt.Sprintf("%d-%d", r.From, r.To))
		}
		m.same(id, "status codes", codes, nowCodes, "upCodes")
	case KindNote:
		n := it.Note
		for k, v := range map[string]string{"shape": n.Shape, "pin": n.Pin, "pinColor": n.PinColor, "pinMetal": n.PinMetal,
			"notePinAt": n.PinAt, "tape": n.Tape, "noteTail": n.Tail, "noteFold": n.Fold} {
			m.same(id, k, o[k], v, k)
		}
		m.same(id, "droop", boolOr(o, "noteDroop", false), n.Droop, "noteDroop")
	case KindScript:
		s := it.Script
		m.same(id, "computer", o["computer"], s.Computer, "computer")
		m.same(id, "script", o["action"], s.Action, "action")
		m.same(id, "show output", boolOr(o, "showOutput", true), s.ShowOutput, "showOutput")
		when := str(o, "whenClicked")
		if when == "" {
			when = "run"
		}
		m.same(id, "when clicked", when, s.WhenClicked, "whenClicked")
		m.same(id, "stop after", o["stopAfterMinutes"], s.StopAfterMinutes, "stopAfterMinutes")
		m.same(id, "signed in only", boolOr(o, "signedInOnly", true), s.SignedInOnly, "signedInOnly")
	}
}

func TestConvertMeaningFieldByField(t *testing.T) {
	for _, name := range convertFixtures {
		t.Run(filepath.Base(name), func(t *testing.T) {
			raw := rawFixture(t, name)
			got, err := convertInto(t, created(t), raw, nil)
			if err != nil {
				t.Fatal(err)
			}
			old, _, err := CurrentForm(raw)
			if err != nil {
				t.Fatal(err)
			}
			m := newMeaning(t, got)
			list, _ := old["dashboards"].([]any)
			if len(list) != len(got.conv.Dashboards) {
				t.Fatalf("%d dashboards, %d converted", len(list), len(got.conv.Dashboards))
			}
			// The dashboards' order, worked out here: by order where it is a number, the document's order
			// otherwise (review 1, I6).
			want := make([]string, 0, len(list))
			keys := map[string]float64{}
			for _, x := range list {
				o, _ := x.(configdoc.Obj)
				k := math.Inf(1)
				if f, ok := o["order"].(float64); ok {
					k = f
				}
				keys[str(o, "id")] = k
				want = append(want, str(o, "id"))
			}
			sort.SliceStable(want, func(a, b int) bool { return keys[want[a]] < keys[want[b]] })
			for i, id := range want {
				if tr := got.trees[id]; tr == nil || tr.Dashboard.Position != i {
					t.Errorf("dashboard %s: place %v, want %d", id, tr, i)
				}
			}
			for _, x := range list {
				o, _ := x.(configdoc.Obj)
				tree, ok := got.trees[str(o, "id")]
				if !ok {
					t.Fatalf("dashboard %v has no rows", o["id"])
				}
				m.dashboard(o, tree.Dashboard)
			}
			for _, b := range m.bad {
				t.Error(b)
			}
			// Every listed thing is one that was there, and says where it is.
			for _, c := range got.conv.Changes {
				if c.ID != "" && c.Place.Kind == "" {
					t.Errorf("a change with no place: %+v", c)
				}
				if strings.Contains(c.Words(), "changed (") {
					t.Errorf("a change with no words of its own: %+v", c)
				}
			}
		})
	}
}

// ---- phase 1.3's test-only mapper is replaced: every drop it named is in the listing ----

// mapperDrops are the values phase 1.3's test-only mapper (fixtures_test.go, deleted in phase 2.1) named
// as not held by the model, by fixture, thing and old field: each must be in the converter's listing,
// unless it held nothing (an empty note address, which loses nothing). "NEEDS:" rows are the link tiles
// with no address (kept, listed: owner, 2026-11-29) and dashboards with no address (/<id>, listed:
// controller, 2026-11-29).
// (The mapper also named real_weavers' two folders' iconoir:internet icons: Iconoir is built in since Task R3.6c-IC,
// owner 2026-12-09, so they are kept, not dropped: TestConvertKeepsIconoirIcons.)
var mapperDrops = [][3]string{
	{"v2_basic.v31", "d1", "NEEDS:path"},
	{"v2_basic.v31", "d1", "futureKey"},
	{"v2_basic.v31", "d1", "slug"},
	{"v2_basic.v31", "e3", "custom"},
	{"v2_basic.v31", "e4", "NEEDS:url"},
	{"v2_basic.v31", "e5", "NEEDS:url"},
	{"v2_basic.v31", "e6", "NEEDS:url"},
	{"v2_basic.v31", "e7", "NEEDS:url"},
	{"v2_basic.v31", "e8", "NEEDS:url"},
	{"v2_basic.v31", "e9", "NEEDS:url"},
	{"v2_basic.v31", "g1", "extra"},
	{"v2_messy.v31", "d1", "NEEDS:path"},
	{"v2_messy.v31", "d1", "weird"},
	{"v2_messy.v31", "d2", "NEEDS:path"},
	{"v2_messy.v31", "d3", "NEEDS:path"},
	{"v2_messy.v31", "e1", "NEEDS:url"},
	{"v2_messy.v31", "e1", "x-extra"},
	{"v2_messy.v31", "e2", "NEEDS:url"},
	{"v2_messy.v31", "e3", "NEEDS:url"},
	{"v2_messy.v31", "t1", "tabExtra"},
	{"v2_messy.v31", "t2", "value"},
	{"v3_full_fields", "full", "centerTitle"},
	{"v3_full_fields", "full-a", "awayUrl"},
	{"v3_full_fields", "full-a", "openMode"},
	{"v3_full_fields", "full-a", "statusCheck"},
	{"v3_full_fields", "full-a", "url"},
	{"v3_full_fields", "full-b", "noteTail"},
	{"v3_full_fields", "full-b", "openMode"},
	{"v3_full_fields", "full-b", "pin"},
	{"v3_full_fields", "full-b", "tape"},
	{"v3_full_fields", "full-b", "url"},
	{"v3_full_fields", "full-f", "fit"},
	{"v3_full_fields", "full-f", "value"},
	{"v3_full_fields", "full-g", "contentSize"},
	{"v3_showcase_export", "sc-dash", "interval"},
	{"v3_showcase_export", "sc-f-see", "interval"},
	{"v3_showcase_export", "sc-f-slide", "transition"},
	{"v3_showcase_export", "sc-note", "openMode"},
	{"v3_showcase_export", "sc-note", "url"},
	{"v3_showcase_export", "sc-tab-sizes", "interval"},
}

// mapperLeftovers is how many 2.x leftovers each fixture holds: since Task 5.B1b (W1), only the keys HOPS 2 wrote and
// no HOPS 3 release wrote itself (the mapper's other leftovers, an item's or a tab's order, a status check's type, a
// place's z, and in 3.x data a status check's interval and a note's showStatus, are 3.x's own: removed, not counted).
// real_weavers: one status check's interval; v3_full_fields: its dashboard colour (theme).
var mapperLeftovers = map[string]int{"real_sample": 0, "real_weavers": 1, "v2_basic.v31": 0, "v2_dup_ids": 0,
	"v2_messy.v31": 0, "v3_full_fields": 1, "v3_showcase_export": 0}

func TestConvertListsEveryMapperDrop(t *testing.T) {
	byFixture := map[string][][2]string{}
	for f := range mapperLeftovers {
		byFixture[f] = nil
	}
	for _, r := range mapperDrops {
		byFixture[r[0]] = append(byFixture[r[0]], [2]string{r[1], r[2]})
	}
	for fixture, want := range byFixture {
		t.Run(fixture, func(t *testing.T) {
			name := "configdoc/testdata/" + fixture + ".json"
			raw := rawFixture(t, name)
			got, err := convertInto(t, created(t), raw, nil)
			if err != nil {
				t.Fatal(err)
			}
			listed := map[[2]string]bool{}
			leftovers := 0
			for _, c := range got.conv.Changes {
				listed[[2]string{c.ID, c.Field}] = true
				if c.Kind == ChangeLeftovers {
					leftovers += c.Count
				}
			}
			old, _, err := CurrentForm(raw)
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range want {
				if f, ok := strings.CutPrefix(w[1], "NEEDS:"); ok {
					w[1] = f // the owner's and the controller's rulings of 2026-11-29: listed
				}
				if listed[w] {
					continue
				}
				if _, _, _, node, ok := findNode(old, w[0]); ok && empty(node[w[1]]) {
					continue // it held nothing
				}
				t.Errorf("the mapper named %s's %s; the listing doesn't", w[0], w[1])
			}
			if n := mapperLeftovers[fixture]; leftovers != n {
				t.Errorf("leftovers listed: %d, the mapper named %d", leftovers, n)
			}
		})
	}
}

// Task R3.6c-IC (owner, 2026-12-09: "i suggest we include it"): the folders whose iconoir:internet the mapper once
// named as dropped keep it, and nothing about their icons is listed.
func TestConvertKeepsIconoirIcons(t *testing.T) {
	got := mustConvert(t, rawFixture(t, "configdoc/testdata/real_weavers.json"), nil)
	for _, id := range []string{"group-1767758203176-iysv2", "group-1779143500733-39emdd"} {
		if ic := itemOf(t, got, id).Icon; ic != "iconoir:internet" {
			t.Errorf("%s: icon %q, want iconoir:internet kept", id, ic)
		}
		for _, c := range got.conv.Changes {
			if c.ID == id && c.Field == "icon" {
				t.Errorf("%s: its icon is listed: %q", id, c.Words())
			}
		}
	}
}

// findNode is the dashboard, tab or item with id in doc.
func findNode(doc configdoc.Obj, id string) (dash, tab configdoc.Obj, folders []configdoc.Obj, node configdoc.Obj, ok bool) {
	list, _ := doc["dashboards"].([]any)
	for _, d := range list {
		if dm, _ := d.(configdoc.Obj); dm["id"] == id {
			return dm, nil, nil, dm, true
		}
	}
	configdoc.Walk(doc, func(d, t configdoc.Obj, path []configdoc.Obj, n configdoc.Obj) bool {
		if t != nil && t["id"] == id && !ok {
			dash, tab, node, ok = d, t, t, true
		}
		if n != nil && n["id"] == id && !ok {
			dash, tab, folders, node, ok = d, t, path, n, true
		}
		return !ok
	})
	return
}
