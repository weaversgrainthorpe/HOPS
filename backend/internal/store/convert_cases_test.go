package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// The converter's rules one at a time, each on a small 3.2-form document.

// doc3 is a 3.2-form document holding one dashboard "Home" whose "Main" tab holds items (JSON objects
// written as text, for reading). extra is merged into the dashboard.
func doc3(t *testing.T, items string, extra string) configdoc.Obj {
	t.Helper()
	if extra != "" {
		extra = ", " + extra
	}
	src := `{"schemaVersion": 3, "layoutVersion": 3, "dashboards": [{"id": "d", "name": "Home", "path": "/home", "tabs": [
		{"id": "t", "name": "Main", "root": {"columns": 48, "children": [` + items + `]}}]` + extra + `}]}`
	var doc configdoc.Obj
	if err := json.Unmarshal([]byte(src), &doc); err != nil {
		t.Fatalf("%v in %s", err, src)
	}
	return doc
}

// link is a link tile at x, with fields merged in.
func link(id, x, fields string) string {
	if fields != "" {
		fields = ", " + fields
	}
	return `{"id": "` + id + `", "kind": "tile", "type": "link", "name": "` + strings.ToUpper(id) + `", "url": "https://` + id +
		`.example.com", "placement": {"x": ` + x + `, "y": 0, "w": 4, "h": 4}` + fields + `}`
}

// folder3 is a tab-level open Medium folder at x, y (written "x, y"), 14×14, holding children, with
// fields merged in.
func folder3(id, xy, fields, children string) string {
	if fields != "" {
		fields = ", " + fields
	}
	x, y, _ := strings.Cut(xy, ",")
	if y == "" {
		y = "0"
	}
	return `{"id": "` + id + `", "kind": "folder", "name": "` + strings.ToUpper(id) + `", "display": "expanded", ` +
		`"size": "medium", "contentSize": "medium", "placement": {"x": ` + x + `, "y": ` + y + `, "w": 14, "h": 14}, ` +
		`"content": {"children": [` + children + `]}` + fields + `}`
}

func mustConvert(t *testing.T, doc configdoc.Obj, prepare func(*dirPictures)) *converted {
	t.Helper()
	got, err := convertInto(t, created(t), doc, prepare)
	if err != nil {
		if d, ok := err.(interface{ Detail() string }); ok {
			t.Fatalf("%v (%s)", err, d.Detail())
		}
		t.Fatal(err)
	}
	return got
}

// changeOf is the one change listed for id and field (failing when there isn't exactly one).
func changeOf(t *testing.T, got *converted, id, field string) Change {
	t.Helper()
	var out []Change
	for _, c := range got.conv.Changes {
		if c.ID == id && c.Field == field {
			out = append(out, c)
		}
	}
	if len(out) != 1 {
		t.Fatalf("%d changes for %s %s, want 1: %+v (all: %+v)", len(out), id, field, out, got.conv.Changes)
	}
	return out[0]
}

func noChangeFor(t *testing.T, got *converted, id string) {
	t.Helper()
	for _, c := range got.conv.Changes {
		if c.ID == id {
			t.Fatalf("listed %+v, want nothing for %s", c, id)
		}
	}
}

func itemOf(t *testing.T, got *converted, id string) *Item {
	t.Helper()
	var out *Item
	for _, tr := range got.trees {
		tr.Dashboard.Walk(func(_ *Tab, _ []*Item, it *Item) {
			if it.ID == id {
				out = it
			}
		})
	}
	if out == nil {
		t.Fatalf("no item %s", id)
	}
	return out
}

func dash(t *testing.T, got *converted) *Dashboard {
	t.Helper()
	tr, ok := got.trees["d"]
	if !ok {
		t.Fatal("no dashboard d")
	}
	return tr.Dashboard
}

// Ruling "folder colour": an old colour background becomes the folder's colour only when it has none;
// otherwise it is dropped; either way it is listed.
func TestConvertFolderColour(t *testing.T) {
	got := mustConvert(t, doc3(t, folder3("a", "0", `"background": {"type": "color", "value": "#AB3", "opacity": 0.5}`, "")+", "+
		folder3("b", "14", `"color": "#123456", "background": {"type": "color", "value": "#ab3"}`, "")+", "+
		folder3("c", "28", `"background": {"type": "color", "value": "teal"}`, ""), ""), nil)
	a := itemOf(t, got, "a")
	if a.Color != "#ab3" || a.Opacity == nil || *a.Opacity != 0.5 || a.Folder.Background != nil {
		t.Fatalf("a: colour %q opacity %v background %+v, want #ab3 at 0.5 and no background", a.Color, a.Opacity, a.Folder.Background)
	}
	if c := changeOf(t, got, "a", "background"); c.Kind != ChangeFolderColour || !strings.Contains(c.Words(), "had an old colour background, which is now its own colour") {
		t.Fatalf("a: %+v %s", c, c.Words())
	}
	b := itemOf(t, got, "b")
	if b.Color != "#123456" || b.Folder.Background != nil {
		t.Fatalf("b: colour %q background %+v, want its own colour kept and the background gone", b.Color, b.Folder.Background)
	}
	if c := changeOf(t, got, "b", "background"); c.Kind != ChangeFolderColourDropped || !strings.Contains(c.Words(), "had both a colour of its own and an old colour background. HOPS 3.2.0 keeps its own colour") {
		t.Fatalf("b: %+v %s", c, c.Words())
	}
	cc := itemOf(t, got, "c")
	if cc.Color != "" || cc.Folder.Background != nil {
		t.Fatalf("c: colour %q background %+v", cc.Color, cc.Folder.Background)
	}
	if c := changeOf(t, got, "c", "background"); c.Kind != ChangeFolderColourDropped || !strings.Contains(c.Words(), "had an old colour background whose colour HOPS couldn't read, so it was removed. To give it a colour:") || strings.Contains(c.Words(), "teal") {
		t.Fatalf("c: %+v %s", c, c.Words())
	}
}

// Colours are written one way or dropped, numbers brought inside their limits, whole numbers rounded;
// each is listed.
func TestConvertColoursAndLimits(t *testing.T) {
	got := mustConvert(t, doc3(t,
		link("a", "0", `"color": " #AABBCC ", "iconBgColor": "red", "opacity": 1.5, "textOpacity": -0.2`)+", "+
			link("b", "4", `"color": "#abc", "opacity": 0.5`),
		`"background": {"type": "slideshow", "images": ["/presets/network-grid.jpg"], "interval": 0.4, "overlayBlur": 30,
		  "transitionDuration": 9, "transition": "sparkle"}`), nil)
	a := itemOf(t, got, "a")
	if a.Color != "#aabbcc" || a.IconBgColor != "" || *a.Opacity != 1 || *a.TextOpacity != 0 {
		t.Fatalf("a's look: %+v", a.Look)
	}
	for field, kind := range map[string]string{"iconBgColor": ChangeColourDropped,
		"opacity": ChangeClamped, "textOpacity": ChangeClamped} {
		if c := changeOf(t, got, "a", field); c.Kind != kind {
			t.Errorf("a %s: %s, want %s", field, c.Kind, kind)
		}
	}
	for _, c := range got.conv.Changes { // " #AABBCC " looks the same as "#aabbcc": not listed (Task 5.B1b, S1)
		if c.ID == "a" && c.Field == "color" {
			t.Errorf("listed a colour that looks the same: %+v", c)
		}
	}
	if b := itemOf(t, got, "b"); b.Color != "#abc" || *b.Opacity != 0.5 {
		t.Fatalf("b: %+v", b.Look)
	}
	noChangeFor(t, got, "b") // #abc and 0.5 are kept as they are
	var rounded, clamped bool
	for _, c := range got.conv.Changes {
		if c.ID == "d" && c.Field == "interval" {
			rounded = rounded || c.Kind == ChangeRounded && c.Old == 0.4 && c.New == 0.0
			clamped = clamped || c.Kind == ChangeClamped && c.Old == 0.0 && c.New == 1.0
		}
	}
	if !rounded || !clamped {
		t.Fatalf("interval 0.4: rounded %v, then clamped %v: %+v", rounded, clamped, got.conv.Changes)
	}
	bg := dash(t, got).Background
	if *bg.Interval != 1 || *bg.OverlayBlur != 20 || *bg.TransitionDuration != 5 || bg.Transition != "" {
		t.Fatalf("the slideshow: %+v", bg)
	}
	for _, f := range []string{"overlayBlur", "transitionDuration"} {
		if c := changeOf(t, got, "d", f); c.Kind != ChangeClamped {
			t.Errorf("%s: %+v", f, c)
		}
	}
	if c := changeOf(t, got, "d", "transition"); c.Kind != ChangeUnknownValue || !strings.Contains(c.Words(), `had its transition set to a value HOPS doesn't know; it moves as Crossfade, the default, as it did. Nothing to do`) {
		t.Fatalf("transition: %+v %s", c, c.Words())
	}
}

// "fade" (HOPS 3.0.0's Sample) is Crossfade, by its name now.
func TestConvertFadeIsCrossfade(t *testing.T) {
	got := mustConvert(t, doc3(t, "", `"background": {"type": "slideshow", "images": ["/presets/network-grid.jpg"], "transition": "fade"}`), nil)
	if tr := dash(t, got).Background.Transition; tr != "crossfade" {
		t.Fatalf("transition %q", tr)
	}
	if c := changeOf(t, got, "d", "transition"); c.Kind != ChangeOldName {
		t.Fatalf("%+v", c)
	}
}

// Decision 4: values another choice hides are dropped, each listed with where and why.
func TestConvertHiddenValues(t *testing.T) {
	got := mustConvert(t, doc3(t,
		link("a", "0", `"statusCheck": {"enabled": false, "timeoutSeconds": 5, "upCodes": "200"}`)+", "+
			link("b", "40", `"noIcon": true, "iconBgColor": "#112233", "iconOpacity": 0.5`)+", "+
			folder3("f", "4", `"shape": "rounded", "tabPosition": "left", "showTitle": false, "icon": "mdi:home", "maxTiles": {"cols": 2, "rows": 2}`, "")+", "+
			`{"id": "n", "kind": "tile", "type": "note", "name": "N", "shape": "speech", "pin": "round", "noteTail": "left",
			  "icon": "mdi:home", "noIcon": true, "placement": {"x": 20, "y": 0, "w": 4, "h": 4}}`,
		`"header": {"leftText": "Hi", "showLeft": false, "centerTitle": "Mine", "showCenter": false}`), nil)
	d := dash(t, got)
	if d.Header.Left != "none" || d.Header.LeftText != "" || d.Header.Title != "none" || d.Header.TitleText != "" {
		t.Fatalf("header %+v", d.Header)
	}
	for _, w := range [][3]string{{"d", "leftText", "switched off"}, {"d", "centerTitle", "switched off"},
		{"a", "timeoutSeconds", "status check was off"}, {"a", "upCodes", "status check was off"},
		{"f", "tabPosition", "its shape has no tab"}, {"f", "icon", "its title is hidden"},
		{"f", "maxTiles", "only a folder inside a folder"}, {"n", "pin", "only a pinned note has a pin"},
		{"n", "noIcon", "a note shows its icon"},
		// No icon keeps no icon look (Task 5.A3c, owner 2026-12-20).
		{"b", "iconBgColor", `"No icon" was on`}, {"b", "iconOpacity", `"No icon" was on`}} {
		c := changeOf(t, got, w[0], w[1])
		if c.Kind != ChangeHidden || !strings.Contains(c.Words(), w[2]) || !strings.Contains(c.Words(), "though it never showed") {
			t.Errorf("%s %s: %+v %q", w[0], w[1], c, c.Words())
		}
	}
	if n := itemOf(t, got, "n"); n.Icon != "mdi:home" || n.Note.Pin != "" || n.Note.Tail != "left" {
		t.Fatalf("note: icon %q %+v", n.Icon, n.Note)
	}
	if b := itemOf(t, got, "b"); b.Icon != "none" || b.IconBgColor != "" || b.IconOpacity != nil {
		t.Fatalf("No icon's look: %+v", b.Look)
	}
	if f := itemOf(t, got, "f"); f.Icon != "" || f.Folder.TabPosition != "" || f.Folder.MaxTiles != nil {
		t.Fatalf("folder: icon %q %+v", f.Icon, f.Folder)
	}
}

// A dashboard with no address opened at /<id>, so that is its address now (listed); one written
// without its slash only gains it (one spelling, nothing listed); a second dashboard at the same
// address gets /<id> too.
func TestConvertDashboardAddresses(t *testing.T) {
	var doc configdoc.Obj
	if err := json.Unmarshal([]byte(`{"schemaVersion": 3, "layoutVersion": 3, "dashboards": [
		{"id": "a", "name": "A", "tabs": []}, {"id": "b", "name": "B", "path": "home", "tabs": []},
		{"id": "c", "name": "C", "path": "/home", "tabs": []}]}`), &doc); err != nil {
		t.Fatal(err)
	}
	got := mustConvert(t, doc, nil)
	for id, want := range map[string]string{"a": "/a", "b": "/home", "c": "/c"} {
		if p := got.trees[id].Dashboard.Path; p != want {
			t.Errorf("%s: %q, want %q", id, p, want)
		}
	}
	noChangeFor(t, got, "b")
	if c := changeOf(t, got, "a", "path"); c.Kind != ChangeAddressGiven || !strings.Contains(c.Words(), "it had no address of its own, so it now has the address it already opened at, /a. Your bookmarks still work. Nothing to do") {
		t.Fatalf("a: %q", c.Words())
	}
	if c := changeOf(t, got, "c", "path"); !strings.Contains(c.Words(), "another dashboard had the same address, so this one now has the address it already opened at, /c. Your bookmarks still work. Nothing to do") {
		t.Fatalf("c: %q", c.Words())
	}
}

// A dashboard's own setting HOPS couldn't use followed the global in the released HOPS, so it is
// removed, never clamped; "on" is the one spelling of "follow" (decision 7), not a change.
func TestConvertDashboardSettings(t *testing.T) {
	got := mustConvert(t, doc3(t, "", `"settings": {"statusChecksEnabled": true, "statusCheckIntervalMinutes": 5000,
		"statusCheckTimeoutSeconds": 30, "editIdleTimeoutMinutes": "ten", "animatedFolderBackgrounds": false}`), nil)
	s := dash(t, got).Settings
	if s.StatusChecksEnabled != nil || s.StatusCheckIntervalMinutes != nil || *s.StatusCheckTimeoutSeconds != 30 ||
		s.EditIdleTimeoutMinutes != nil || *s.AnimatedFolderBackgrounds {
		t.Fatalf("%+v", s)
	}
	changeOf(t, got, "d", "statusCheckIntervalMinutes")
	changeOf(t, got, "d", "editIdleTimeoutMinutes")
	for _, c := range got.conv.Changes {
		if c.Field == "statusChecksEnabled" {
			t.Fatalf("listed %+v", c)
		}
	}
}

// Pictures: a built-in by key; one of yours through the one door; two identical ones become one entry
// (listed); one that isn't in the data folder is removed (listed, with what shows now); a file that
// isn't a picture is removed (listed); a picture at another website is what the one-time pass copied
// (listed) or removed (listed); a Dashboard Icons web address is HOPS's own icon.
func TestConvertPictures(t *testing.T) {
	items := link("a", "0", `"iconUrl": "/icons/upload-1.png"`) + ", " +
		link("b", "4", `"iconUrl": "/icons/upload-2.png"`) + ", " +
		link("c", "8", `"iconUrl": "/icons/gone.png"`) + ", " +
		link("e", "12", `"iconUrl": "/icons/notes.txt"`) + ", " +
		link("o", "16", `"iconUrl": "https://pics.example.com/plex.png"`) + ", " +
		link("p", "20", `"iconUrl": "https://pics.example.com/lost.png"`) + ", " +
		link("q", "24", `"iconUrl": "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/plex.png"`) + ", " +
		link("r", "28", `"iconUrl": "/api/icons/dashboard/plex.svg"`) + ", " +
		link("s", "32", `"icon": "mdi:nosuchicon-zz"`) + ", " +
		folder3("f", "0,10", `"iconUrl": "/icons/gone.png"`, "")
	doc := doc3(t, items, `"background": {"type": "image", "value": "/backgrounds/gone.jpg"}`)
	got := mustConvert(t, doc, func(p *dirPictures) {
		p.put(t, "/icons/upload-2.png", pngBytes("/icons/upload-1.png")) // the same picture as upload-1
		p.put(t, "/icons/notes.txt", []byte("not a picture"))
		p.put(t, "https://pics.example.com/plex.png", pngBytes("plex from the web"))
		for _, gone := range []string{"/icons/gone.png", "/backgrounds/gone.jpg"} {
			if err := os.Remove(p.file(gone)); err != nil {
				t.Fatal(err)
			}
		}
	})
	a, b := itemOf(t, got, "a"), itemOf(t, got, "b")
	if !strings.HasPrefix(a.Icon, "yours:") || a.Icon != b.Icon {
		t.Fatalf("a %q b %q, want one entry of yours for the same picture", a.Icon, b.Icon)
	}
	if n := count(t, got.db, `SELECT count(*) FROM icons WHERE picture_sha256 IS NOT NULL`); n != 2 {
		t.Fatalf("%d icons of yours, want 2 (upload-1 = upload-2, and the copied one)", n)
	}
	// The icon file has no name of its own in the old data, so it is named after the first tile using it, "A" (phase 3.9
	// b12x: one rule with the import, as the old start-up adoption named it; was its file's name "upload-1").
	if c := changeOf(t, got, "b", "iconUrl"); c.Kind != ChangePictureMerged || !strings.Contains(c.Words(), `used a picture that is the same as "A" in your uploaded icons (Settings › Icons), so HOPS keeps one copy`) {
		t.Fatalf("b: %q", c.Words())
	}
	noChangeFor(t, got, "a")
	// R29 (owner, 2026-12-05): the reader's words, never a file name or an address (Details hold those).
	const missing, plain = "used a picture as its icon that HOPS couldn't find among its files", "so it was removed and HOPS now shows its plain icon. To choose another:"
	for id, want := range map[string]string{"c": missing + ", " + plain, "f": missing + ", so it was removed and the folder now has no icon. To choose another:",
		"e": "used a picture as its icon that wasn't a picture HOPS can use, " + plain,
		"o": "used a picture from its website as its icon. HOPS now keeps its own copy of that picture, so the tile looks the same",
		"p": "used a picture from a website as its icon, and HOPS couldn't copy it, so it was removed and HOPS now shows its plain icon. " +
			"Its old address is on Settings › Database › Removed pictures. To choose another:", // review r30, R30-2
		"q": "used a picture from a website as its icon that is one of HOPS's own built-in icons, so HOPS now uses its own. The tile looks exactly as before. Nothing to do",
		"s": "has an icon HOPS 3.2.0 doesn't have, so it couldn't be shown and HOPS now shows its plain icon. To choose another:"} {
		field := "iconUrl"
		if id == "s" {
			field = "icon"
		}
		if c := changeOf(t, got, id, field); !strings.Contains(c.Words(), want) {
			t.Errorf("%s: %q, want it to say %q", id, c.Words(), want)
		}
	}
	for id, want := range map[string]string{"c": "", "e": "", "p": "", "s": "", "q": "app:plex", "r": "app:plex"} {
		if ic := itemOf(t, got, id).Icon; ic != want {
			t.Errorf("%s: icon %q, want %q", id, ic, want)
		}
	}
	if !strings.HasPrefix(itemOf(t, got, "o").Icon, "yours:") {
		t.Errorf("o: %q", itemOf(t, got, "o").Icon)
	}
	noChangeFor(t, got, "r")
	if dash(t, got).Background != nil {
		t.Fatal("a missing background picture is what's behind")
	}
	if c := changeOf(t, got, "d", "value"); !strings.Contains(c.Words(), "the dashboard now shows what's behind it") {
		t.Fatalf("%q", c.Words())
	}
	// Each old reference is asked for once however often it is used.
	seen := map[string]bool{}
	for _, a := range got.old.asked {
		if seen[a] {
			t.Errorf("asked twice: %s", a)
		}
		seen[a] = true
	}
}

// The converter never fetches (R1, tenet 10): a picture at another website is only what OldPictures
// says the one-time pass copied.
func TestConvertNeverFetches(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes("x"))
	}))
	defer srv.Close()
	got := mustConvert(t, doc3(t, link("a", "0", `"iconUrl": "`+srv.URL+`/a.png"`), `"background": {"type": "image", "value": "`+srv.URL+`/b.jpg"}`), nil)
	if n := hits.Load(); n != 0 {
		t.Fatalf("the converter fetched %d times", n)
	}
	if c := changeOf(t, got, "a", "iconUrl"); c.Kind != ChangeOutsideRemoved {
		t.Fatalf("%+v", c)
	}
	if c := changeOf(t, got, "d", "value"); c.Kind != ChangeOutsideRemoved {
		t.Fatalf("%+v", c)
	}
}

// filesIn is the files under dir (none when it doesn't exist).
func filesIn(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out = append(out, p)
		}
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A refusal or a failure changes nothing: no rows, and no picture file left behind (the door's
// transaction rolls back and it settles its files).
func TestConvertNeverHalfWrites(t *testing.T) {
	cases := map[string]struct {
		items   string
		prepare func(*dirPictures)
		want    string
	}{
		"OldPictures couldn't look": {link("a", "0", `"iconUrl": "/icons/one.png"`) + ", " + link("b", "4", `"iconUrl": "/icons/two.png"`),
			func(p *dirPictures) { p.fail = errors.New("disk unreadable") }, "stopped and changed nothing"},
		"two tiles in one place": {link("a", "0", `"iconUrl": "/icons/one.png"`) + ", " + link("b", "0", ""),
			nil, "stopped and changed nothing"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			db := created(t)
			before := dump(t, db)
			got, err := convertInto(t, db, doc3(t, tc.items, ""), tc.prepare)
			if err == nil {
				t.Fatal("converted")
			}
			plain := err.Error()
			if p, ok := err.(interface{ Plain() string }); ok {
				plain = p.Plain()
			}
			if !strings.Contains(plain, tc.want) {
				t.Fatalf("%q, want it to say %q", plain, tc.want)
			}
			if dump(t, db) != before {
				t.Fatal("the database changed")
			}
			if f := filesIn(t, got.pics.Dir()); len(f) != 0 {
				t.Fatalf("picture files left behind: %v", f)
			}
		})
	}
}

// Data from a HOPS this one doesn't know is refused, nothing changed.
func TestConvertRefusesUnknownForms(t *testing.T) {
	for name, src := range map[string]string{
		"a newer schema":   `{"schemaVersion": 4, "dashboards": []}`,
		"a newer layout":   `{"schemaVersion": 3, "layoutVersion": 9, "dashboards": []}`,
		"no layout at all": `{"schemaVersion": 3, "dashboards": []}`,
	} {
		t.Run(name, func(t *testing.T) {
			var doc configdoc.Obj
			if err := json.Unmarshal([]byte(src), &doc); err != nil {
				t.Fatal(err)
			}
			_, _, err := CurrentForm(doc)
			var refused *ConvertRefusal
			if !errors.As(err, &refused) || !strings.Contains(refused.Plain(), "HOPS this one doesn't know") &&
				!strings.Contains(refused.Plain(), "doesn't know") {
				t.Fatalf("%v", err)
			}
		})
	}
}

// A setting HOPS doesn't know is listed, never kept quietly.
func TestConvertUnknownFields(t *testing.T) {
	got := mustConvert(t, doc3(t, link("a", "0", `"sparkle": true`), `"futureKey": 1`), nil)
	if c := changeOf(t, got, "a", "sparkle"); c.Kind != ChangeUnknownField || !strings.Contains(c.Words(), `the tile "A" had a setting saved that HOPS doesn't know, which nothing showed, so it wasn't kept`) {
		t.Fatalf("%+v %q", c, c.Words())
	}
	changeOf(t, got, "d", "futureKey")

	// A key that no released HOPS wrote (A17-6) is one of them, wherever it is put, in 3.1's form too.
	doc := rawFixture(t, "configdoc/testdata/v2_basic.v31.json")
	d := doc["dashboards"].([]any)[0].(configdoc.Obj)
	tab := d["tabs"].([]any)[0].(configdoc.Obj)
	folder := tab["root"].(configdoc.Obj)["children"].([]any)[0].(configdoc.Obj)
	tile := folder["content"].(configdoc.Obj)["children"].([]any)[0].(configdoc.Obj)
	keys := map[string]configdoc.Obj{"defaultLayout": d, "layout": tab, "designWidth": tab, "backgroundEnabled": tab, "openSize": folder,
		"collapsed": folder, "displayStyle": folder, "width": folder, "_sourceGroupId": folder}
	for k, at := range keys {
		at[k] = "x"
	}
	tile["_sourceGroupId"] = "g9" // HOPS 2's drag tag: a leftover, counted
	got = mustConvert(t, doc, nil)
	for k, at := range keys {
		if c := changeOf(t, got, at["id"].(string), k); c.Kind != ChangeUnknownField {
			t.Errorf("%s: listed as %s: %s", k, c.Kind, c.Words())
		}
	}
}

// Every kind of change has words of its own (none falls through to the "changed (kind)" catch-all).
func TestConvertEveryKindHasWords(t *testing.T) {
	kinds := ChangeKinds
	for _, k := range kinds {
		w := WordsFor(Change{Kind: k, Place: Place{Kind: KindLink, Name: "A", Dashboard: "D", Tab: "T"}, Field: "opacity", Old: 0.5, New: "y", Count: 2})
		if strings.Contains(w, "changed ("+k) || w == "" {
			t.Errorf("%s: %q", k, w)
		}
	}
	if w := WordsFor(Change{Kind: "no-such-kind", Field: "color"}); !strings.Contains(w, "HOPS changed something it has no words for here") ||
		!strings.Contains(Change{Kind: "no-such-kind", Field: "color"}.Detail(), "no-such-kind") {
		t.Errorf("an unknown kind is still said: %q", w)
	}
}

// HOPS 2's own app-wide settings not at HOPS 2's default are listed (the CSS itself never shown);
// repeated inner references (v2_dup_ids) are given their own, as MigrateV2Full does, and listed.
func TestConvertHOPS2Settings(t *testing.T) {
	var doc configdoc.Obj
	if err := json.Unmarshal([]byte(`{"theme": {"mode": "light", "customCss": "body{}"}, "settings": {"searchHotkey": "k"},
		"dashboards": [{"id": "d", "name": "Home", "path": "/home", "tabs": []}]}`), &doc); err != nil {
		t.Fatal(err)
	}
	got := mustConvert(t, doc, nil)
	var words []string
	for _, c := range got.conv.Changes {
		if c.Kind == ChangeV2Setting {
			words = append(words, c.Words())
		}
	}
	all := strings.Join(words, " | ")
	if len(words) != 3 || !strings.Contains(all, `"Theme" was "light"`) || !strings.Contains(all, "choose Light under Brightness mode") || strings.Contains(all, "body{}") || !strings.Contains(all, "your own style sheet") {
		t.Fatalf("%s", all)
	}
	// The repeated ids of v2_dup_ids.json are no line of the list (review 3.6c list r5, R5-2):
	// TestTheUpgradeListSaysNothingOfRepeatedIDs.
}

// Owner, 2026-11-29 ("helpers are new in 3.2 so will not need conversion"): an imported file's remote script tile whose
// computer this HOPS hasn't paired, or that names none, is left out and listed, never refused; one whose computer is
// paired is kept. The preview says the same. (No released HOPS had remote script tiles, so the start-up upgrade has
// none, and this 3.1 file is made up: b9b, it was a 3.2 development build's file, which the import now refuses.)
func TestImportScriptTileWithNoPairedComputer(t *testing.T) {
	script := func(id, computer, x string) string {
		return `{"id": "` + id + `", "kind": "tile", "type": "sshScript", "name": "Backup ` + id + `", "computer": "` + computer +
			`", "action": "x", "placement": {"x": ` + x + `, "y": 0, "w": 4, "h": 4}}`
	}
	file := envelope(t, doc3(t, link("a", "0", "")+", "+script("s1", "gone", "4")+", "+script("s2", "paired", "8")+", "+script("s3", "", "12"), ""))
	db := created(t)
	mustExec(t, db, `INSERT INTO helpers (id, name, secret_hash, added_at, paired_at) VALUES ('paired', 'Desk', x'00', 1, 1)`)
	said := func(changes []Change) string {
		var lines []string
		for _, c := range changes {
			if c.Kind == ChangeScriptNoComputer {
				lines = append(lines, c.Words())
			}
		}
		all := strings.Join(lines, " | ")
		if len(lines) != 2 || !strings.Contains(all, `"Backup s1"`) || !strings.Contains(all, `"Backup s3"`) {
			t.Fatalf("%q", lines)
		}
		return all
	}
	pv, err := ImportFilePreview(context.Background(), db, file)
	if err != nil {
		t.Fatal(err)
	}
	if pv.Counts.Tiles != 2 { // the link and the paired remote script tile: the preview leaves out what the import leaves out
		t.Fatalf("the preview counts %+v", pv.Counts)
	}
	im, err := ImportFile(context.Background(), db, newPictures(t), file, ImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	wantRows(t, db, `SELECT i.name FROM script_tiles s JOIN items i ON i.id = s.item_id`, "Backup s2")
	all := said(im.Changes)
	if strings.Count(all, "To add it: on Settings › HOPS helpers, click Add a computer") != 2 ||
		!strings.Contains(all, `the remote script tile "Backup s1" wasn't brought in, because the computer it runs its script on isn't paired with this HOPS, and the file doesn't name that computer (its script is "x").`) ||
		!strings.Contains(all, `the remote script tile "Backup s3" wasn't brought in, because the file doesn't say which computer it runs its script on (its script is "x").`) {
		t.Fatalf("%q", all)
	}
	// The preview names the same 2 tiles, worded for before the import (wording round W1).
	if got := strings.Join(ImportPreviewLines(pv.ScriptsLeftOut), " | "); strings.Count(got, "won't be brought in") != 2 ||
		!strings.Contains(got, `"Backup s1"`) || !strings.Contains(got, `"Backup s3"`) {
		t.Fatalf("the preview's lines: %q", got)
	}
}

// The two old values the e2e can't seed any more (a save refuses both): a tab colour HOPS can't read, and a
// folder slideshow's 99 s transition. The upgrade removes the one and brings the other inside its limits, and
// lists each (step 17 rulings, 2026-12-01): never silently.
func TestConvertTabColourAndFolderTransitionAreListed(t *testing.T) {
	doc := doc3(t, folder3("f", "0", `"background": {"type": "slideshow", "images": ["/presets/network-grid.jpg"],
		"transition": "flip", "transitionDuration": 99}`,
		`{"id": "k", "kind": "tile", "type": "link", "name": "K", "url": "https://k.example.com"}`), "")
	doc["dashboards"].([]any)[0].(map[string]any)["tabs"].([]any)[0].(map[string]any)["color"] = "bluish"
	got := mustConvert(t, doc, nil)
	if c := dash(t, got).Tabs[0].Color; c != "" {
		t.Fatalf("the tab's colour %q, want none", c)
	}
	if c := changeOf(t, got, "t", "color"); c.Kind != ChangeColourDropped || c.Old != "bluish" {
		t.Fatalf("the tab's colour change: %+v", c)
	}
	bg := itemOf(t, got, "f").Folder.Background
	if bg == nil || bg.TransitionDuration == nil || *bg.TransitionDuration != 5 {
		t.Fatalf("the folder's slideshow: %+v", bg)
	}
	if c := changeOf(t, got, "f", "transitionDuration"); c.Kind != ChangeClamped || c.Old != 99.0 || c.New != 5.0 {
		t.Fatalf("the transition change: %+v", c)
	}
}

// Task 166's check, now the upgrade's (phase 3.6c; owner, 2026-12-05: the old migration's notices become lines
// of the upgrade's list): a tile whose address or away address an older import brought in with a password or key
// is listed, by tile, never with the key, and kept as it was (HOPS can't tell an imported link from one typed).
func TestConvertListsAnAddressHoldingAKey(t *testing.T) {
	doc := doc3(t, link("a", "0", `"awayUrl": "https://a.example.com/?token=s3cr3t"`)+", "+
		link("b", "4", `"url": "https://admin:pw@b.example.com/"`)+", "+link("c", "8", ""), "")
	got := mustConvert(t, doc, nil)
	if c := changeOf(t, got, "a", configdoc.AwayURLKey); c.Kind != ChangeAddressHasKey ||
		!strings.Contains(c.Words(), "has a password or key in its away address, which everyone who can see the dashboard can read") || strings.Contains(c.Words(), "s3cr3t") {
		t.Fatalf("a: %+v %q", c, c.Words())
	}
	if c := changeOf(t, got, "b", "url"); c.Kind != ChangeAddressHasKey || !strings.Contains(c.Words(), "has a password or key in its address, which everyone who can see the dashboard can read") ||
		strings.Contains(c.Words()+c.Detail(), "pw@") {
		t.Fatalf("b: %+v %q", c, c.Words())
	}
	noChangeFor(t, got, "c")
	if u := itemOf(t, got, "b").Link.URL; u != "https://admin:pw@b.example.com/" {
		t.Fatalf("the address was changed: %q", u)
	}
}

// Review S11: one tile's address and away address lines come out in one order every time (address first), never
// in the order a Go map happens to give.
func TestAnAddressAndAwayAddressWithKeysAreListedInOneOrder(t *testing.T) {
	for i := 0; i < 20; i++ {
		doc := doc3(t, link("a", "0", `"url": "https://admin:pw@a.example.com/", "awayUrl": "https://a.example.com/?token=s3cr3t"`), "")
		got := mustConvert(t, doc, nil)
		var fields []string
		for _, c := range got.conv.Changes {
			if c.ID == "a" && c.Kind == ChangeAddressHasKey {
				fields = append(fields, c.Field)
			}
		}
		if strings.Join(fields, ",") != "url,"+configdoc.AwayURLKey {
			t.Fatalf("run %d: %v", i, fields)
		}
	}
}

// 3.0/3.1 data whose layout can't be upgraded is refused naming the dashboard, the tab and why, at start-up and on
// an import alike (one path, CurrentForm); one over a size limit is refused for that first, in a save's words.
func TestConvertLayoutRefusalNamesTheDashboard(t *testing.T) {
	tabs := func(root string, extra int) string {
		s := `{"id": "t1", "name": "Main", "root": ` + root + `}`
		for i := 0; i < extra; i++ {
			s += fmt.Sprintf(`, {"id": "x%d", "name": "Extra", "root": {"columns": 24, "children": []}}`, i)
		}
		return s
	}
	for _, tc := range []struct{ name, tabs, want, notWant string }{
		// Grid units only in Detail (R4, phase 3.9 b13b item 7).
		{"a grid not 24 columns", tabs(`{"columns": 30, "children": []}`, 0),
			`the dashboard "Home" couldn't be brought up to date for this HOPS, because its "Main" tab isn't laid out the way HOPS 3.0.0, 3.0.1 and 3.1.0 wrote their tabs`, "columns"},
		{"a grid with no width", tabs(`{"children": []}`, 0),
			`the dashboard "Home" couldn't be brought up to date for this HOPS, because its "Main" tab isn't laid out the way HOPS 3.0.0, 3.0.1 and 3.1.0 wrote their tabs`, "columns"},
		{"a tab with no grid", tabs(`"none"`, 0),
			`the dashboard "Home" couldn't be brought up to date for this HOPS, because its "Main" tab isn't laid out the way HOPS 3.0.0, 3.0.1 and 3.1.0 wrote their tabs`, ""},
		{"over the tab limit", tabs(`{"columns": 30, "children": []}`, MaxTabs),
			`the dashboard "Home": it has more than 200 tabs, the most one dashboard can have`, "columns"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var doc configdoc.Obj
			src := `{"schemaVersion": 3, "layoutVersion": 2, "dashboards": [{"id": "d", "name": "Home", "path": "/home", "tabs": [` + tc.tabs + `]}]}`
			if err := json.Unmarshal([]byte(src), &doc); err != nil {
				t.Fatal(err)
			}
			_, _, err := CurrentForm(doc)
			var refused *ConvertRefusal
			if !errors.As(err, &refused) {
				t.Fatalf("got %v, want a refusal", err)
			}
			if want := "The upgrade stopped and changed nothing, so HOPS keeps your data as it was: " + tc.want; refused.Plain() != want {
				t.Errorf("start-up words\n got %q\nwant %q", refused.Plain(), want)
			}
			if tc.notWant != "" && strings.Contains(refused.Plain(), tc.notWant) {
				t.Errorf("%q says %q", refused.Plain(), tc.notWant)
			}
			if strings.HasPrefix(tc.name, "a grid") && !strings.Contains(refused.Detail(), "columns") {
				t.Errorf("Detail %q doesn't say the grid's width", refused.Detail())
			}
			if strings.Contains(refused.Plain(), "tabs[") || strings.Contains(refused.Plain(), "root") {
				t.Errorf("%q names the data's insides (R29)", refused.Plain())
			}
		})
	}
}

// Wording round W2: data of an older release HOPS couldn't convert is said of the file at an import (never "the data",
// the start-up's word), and of your data at start-up, each once, with the technical side kept for Settings › Logs.
func TestCouldntConvertIsSaidOfTheFileAtAnImport(t *testing.T) {
	for _, from := range []string{"HOPS 2", "HOPS 3.0.0, 3.0.1 or 3.1.0"} {
		r := couldntConvert(from, "the converter's own words")
		im := convertImportRefused(r)
		want := "couldn't import the file, nothing was changed: HOPS couldn't convert this " + from + " file to the form " +
			"it uses now. " + importOtherFile + ". " + plainerr.LogsHaveReason
		if im.Plain() != want || im.Detail() != "the converter's own words" {
			t.Errorf("%s at an import:\n got %q (%q)\nwant %q", from, im.Plain(), im.Detail(), want)
		}
		start := "The upgrade stopped and changed nothing, so HOPS keeps your data as it was: HOPS couldn't convert your " +
			from + " data to the form it uses now"
		if r.Plain() != start {
			t.Errorf("%s at start-up:\n got %q\nwant %q", from, r.Plain(), start)
		}
	}
}

// Released 3.1 drew a tab's icon background only with an icon, and a note had no icon at all, so a 3.1 tab or note
// with no icon may hold an icon background or icon opacity that never showed. The upgrade drops each and lists it;
// a link tile with nothing chosen draws the plain icon on its background, so it keeps it (Task 5.A3c, owner
// 2026-12-20).
func TestConvertDropsTheIconLookWithNoIcon(t *testing.T) {
	var doc configdoc.Obj
	if err := json.Unmarshal([]byte(`{"schemaVersion": 3, "layoutVersion": 3, "dashboards": [{"id": "d", "name": "Home",
		"path": "/home", "tabs": [{"id": "t", "name": "Main", "iconBgColor": "#112233", "iconOpacity": 0.5, "root": {"columns": 48,
		"children": [`+link("a", "0", `"iconBgColor": "#112233", "iconOpacity": 0.5`)+`,
		{"id": "n", "kind": "tile", "type": "note", "name": "N", "iconBgColor": "#112233", "placement": {"x": 8, "y": 0, "w": 4, "h": 4}}]}}]}]}`),
		&doc); err != nil {
		t.Fatal(err)
	}
	got := mustConvert(t, doc, nil)
	for _, w := range [][2]string{{"t", "iconBgColor"}, {"t", "iconOpacity"}, {"n", "iconBgColor"}} {
		c := changeOf(t, got, w[0], w[1])
		if c.Kind != ChangeHidden || c.Reason != reasonNoIconToShow ||
			!strings.Contains(c.Words(), "though it never showed (it has no icon), so it was removed") {
			t.Errorf("%s %s: %+v %q", w[0], w[1], c, c.Words())
		}
	}
	if tab := dash(t, got).Tabs[0]; tab.IconBgColor != "" || tab.IconOpacity != nil {
		t.Errorf("the tab kept %+v", tab.Look)
	}
	if n := itemOf(t, got, "n"); n.IconBgColor != "" {
		t.Errorf("the note kept %+v", n.Look)
	}
	if a := itemOf(t, got, "a"); a.IconBgColor != "#112233" || a.IconOpacity == nil {
		t.Errorf("the tile's plain icon lost its look: %+v", a.Look)
	}
	noChangeFor(t, got, "a")
}
