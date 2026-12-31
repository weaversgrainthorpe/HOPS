package api

import (
	"bytes"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

// Task 5.A6: Homer, Dashy and Heimdall files, each read by a small reader of the test's own (what the app shows from
// it, as its own documentation and HOPS's user guide say HOPS lays it out), imported through the API as the Import
// dialog does, and compared tile by tile: every tile is on the new dashboard in its folder as the file meant it, or
// one of the import's lines names it with why; and the import makes nothing the file doesn't hold.

// appTile is one tile an app's file holds: the folder HOPS puts it in, and what it is.
type appTile struct {
	folder, name, url, desc, open, colour string
	status                                bool
}

// appFile is what an app's file holds: its tiles, its folders (each, even one with no tiles), and the notes HOPS
// makes from the page (Homer's message or subtitle, Dashy's page description).
type appFile struct {
	tiles   []appTile
	folders []string
	notes   int
}

func plainYAML(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := yaml.Unmarshal(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// word is a YAML value as the app shows it: text as it is, a number as its digits, nothing as "".
func word(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return fmt.Sprint(v)
}

// hexColour is a colour HOPS can keep: #rgb or #rrggbb, in lower case; "" for anything else.
func hexColour(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if regexp.MustCompile(`^#([0-9a-f]{3}|[0-9a-f]{6})$`).MatchString(s) {
		return s
	}
	return ""
}

// homerFile: each service a folder (named "New folder" when it has no name, as HOPS names a new folder), each item a
// tile; the header links a "Links" folder; the message or the subtitle a note.
func homerFile(t *testing.T, data []byte) appFile {
	t.Helper()
	m := plainYAML(t, data)
	var f appFile
	open := func(target string) string {
		if target == "" || target == "_self" { // none is the same tab, as in Homer (A16-4)
			return "sametab"
		}
		return "newtab"
	}
	for _, sv := range srcList(m["services"]) {
		s := srcMap(sv)
		folder := strings.TrimSpace(word(s["name"]))
		if folder == "" {
			folder = "New folder"
		}
		f.folders = append(f.folders, folder)
		for _, iv := range srcList(s["items"]) {
			it := srcMap(iv)
			f.tiles = append(f.tiles, appTile{folder: folder, name: word(it["name"]), url: word(it["url"]), desc: word(it["subtitle"]),
				open: open(word(it["target"])), colour: hexColour(word(it["background"]))})
		}
	}
	for _, lv := range srcList(m["links"]) {
		l := srcMap(lv)
		name := word(l["name"])
		if name == "" {
			name = maskedAddress(word(l["url"])) // a header link with no name is named by its address, as it shows
		}
		f.tiles = append(f.tiles, appTile{folder: "Links", name: name, url: word(l["url"]), open: open(word(l["target"]))})
	}
	if msg := srcMap(m["message"]); word(msg["title"]) != "" || word(msg["content"]) != "" || word(m["subtitle"]) != "" {
		f.notes = 1
	}
	return f
}

// dashyFile: each section a folder (one with only widgets shows nothing), each item a tile; an item's sub-items a
// folder of their own, named by the item; the header links a "Links" folder; the page description a note. A tile's
// status check is its own statusCheck, else appConfig's.
func dashyFile(t *testing.T, data []byte) appFile {
	t.Helper()
	m := plainYAML(t, data)
	var f appFile
	allOn := truthyWord(srcMap(m["appConfig"])["statusCheck"])
	open := func(target string) string {
		if target == "sametab" {
			return "sametab"
		}
		return "newtab"
	}
	tile := func(folder string, it map[string]any) appTile {
		on := allOn
		if v, ok := it["statusCheck"]; ok {
			on = truthyWord(v)
		}
		return appTile{folder: folder, name: word(it["title"]), url: word(it["url"]), desc: word(it["description"]),
			open: open(word(it["target"])), colour: hexColour(word(it["backgroundColor"])), status: on}
	}
	for _, sv := range srcList(m["sections"]) {
		s := srcMap(sv)
		folder := strings.TrimSpace(word(s["name"]))
		if folder == "" {
			folder = "New folder" // as HOPS names a new folder, and a nameless Homer group (Task 5.A6b)
		}
		items := srcList(s["items"])
		if len(items) == 0 {
			continue // widgets only: nothing HOPS shows
		}
		f.folders = append(f.folders, folder)
		for _, iv := range items {
			it := srcMap(iv)
			subs := srcList(it["subItems"])
			if word(it["url"]) != "" || len(subs) == 0 {
				f.tiles = append(f.tiles, tile(folder, it))
			}
			if len(subs) > 0 {
				sub := word(it["title"])
				if sub == "" {
					sub = folder
				}
				f.folders = append(f.folders, sub)
				for _, sv := range subs {
					f.tiles = append(f.tiles, tile(sub, srcMap(sv)))
				}
			}
		}
	}
	for _, lv := range srcList(srcMap(m["pageInfo"])["navLinks"]) {
		l := srcMap(lv)
		name := word(l["title"])
		if name == "" {
			name = maskedAddress(word(l["path"])) // a header link with no name is named by its address, as it shows
		}
		f.tiles = append(f.tiles, appTile{folder: "Links", name: name, url: word(l["path"]), open: open(word(l["target"]))})
	}
	if word(srcMap(m["pageInfo"])["description"]) != "" {
		f.notes = 1
	}
	return f
}

// maskedAddress is an address without a login part or a query (the test's own: an address used as a name never shows
// a secret).
func maskedAddress(s string) string {
	u, err := url.Parse(s)
	if err != nil {
		return s
	}
	u.User, u.RawQuery = nil, ""
	return u.String()
}

func truthyWord(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != "" && x != "false"
	case int:
		return x != 0
	}
	return true
}

// heimdallApp is one app as Heimdall shows it.
type heimdallTestApp struct {
	title, url, colour, desc string
	pinned, home             bool
	tags                     []string
}

// heimdallFolders lays apps out as HOPS's user guide says (Settings › Import): pinned apps with no tag in "Home", a
// folder for each tag (an app in several tags in each, and in Home too when the database says it is on Heimdall's
// home dashboard), the apps not pinned in "Not pinned in Heimdall"; a tag called Home is "Home (tag)" beside it.
func heimdallFolders(apps []heimdallTestApp) appFile {
	var f appFile
	hasHome := slices.ContainsFunc(apps, func(a heimdallTestApp) bool { return a.pinned && (len(a.tags) == 0 || a.home) })
	add := func(folder string, a heimdallTestApp) {
		if folder == "Home" && len(a.tags) > 0 && !a.home {
			return
		}
		if !slices.Contains(f.folders, folder) {
			f.folders = append(f.folders, folder)
		}
		f.tiles = append(f.tiles, appTile{folder: folder, name: a.title, url: a.url, desc: a.desc, open: "newtab", colour: hexColour(a.colour)})
	}
	for _, a := range apps {
		if a.pinned && (len(a.tags) == 0 || a.home) {
			add("Home", a)
		}
		seen := map[string]bool{}
		for _, tag := range a.tags {
			if tag = strings.TrimSpace(tag); tag == "" || seen[tag] {
				continue
			}
			seen[tag] = true
			if tag == "Home" && hasHome {
				tag = "Home (tag)"
			}
			add(tag, a)
		}
		if len(a.tags) == 0 && !a.pinned {
			add("Not pinned in Heimdall", a)
		}
	}
	return f
}

// heimdallExportFile: Heimdall's list of apps (GET /api/item). An app's description is its appdescription, else its
// description unless that is enhanced settings (JSON).
func heimdallExportFile(t *testing.T, data []byte) appFile {
	t.Helper()
	var list []map[string]any
	if err := yaml.Unmarshal(data, &list); err != nil { // JSON is YAML: the test's own reader, not the import's
		t.Fatal(err)
	}
	var apps []heimdallTestApp
	for _, it := range list {
		desc := word(it["appdescription"])
		if d := word(it["description"]); desc == "" && !strings.HasPrefix(d, "{") {
			desc = d
		}
		pinned := it["pinned"] == nil || truthyWord(it["pinned"]) && word(it["pinned"]) != "0"
		var tags []string
		for _, tg := range srcList(it["tags"]) {
			tags = append(tags, word(tg))
		}
		apps = append(apps, heimdallTestApp{title: word(it["title"]), url: word(it["url"]), colour: word(it["colour"]), desc: desc,
			pinned: pinned, tags: tags})
	}
	return heimdallFolders(apps)
}

// heimdallDatabaseFile: Heimdall's app.sqlite, read with plain SQL: its apps (items of type 0) in their order, its tags
// (type 1), and item_tag, where tag 0 is the home dashboard.
func heimdallDatabaseFile(t *testing.T, data []byte) appFile {
	t.Helper()
	path := filepath.Join(t.TempDir(), "app.sqlite")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tags := map[int]string{}
	rows, err := db.Query(`SELECT id, title FROM items WHERE type = 1 AND deleted_at IS NULL`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int
		var title string
		if err := rows.Scan(&id, &title); err != nil {
			t.Fatal(err)
		}
		tags[id] = title
	}
	rows.Close()
	in := map[int][]int{}
	rows, err = db.Query(`SELECT item_id, tag_id FROM item_tag ORDER BY rowid`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var item, tag int
		if err := rows.Scan(&item, &tag); err != nil {
			t.Fatal(err)
		}
		in[item] = append(in[item], tag)
	}
	rows.Close()
	rows, err = db.Query(`SELECT id, title, COALESCE(url, ''), COALESCE(colour, ''), COALESCE(appdescription, ''), pinned
		FROM items WHERE type = 0 AND deleted_at IS NULL ORDER BY "order", id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var apps []heimdallTestApp
	for rows.Next() {
		var id, pinned int
		var a heimdallTestApp
		if err := rows.Scan(&id, &a.title, &a.url, &a.colour, &a.desc, &pinned); err != nil {
			t.Fatal(err)
		}
		a.pinned = pinned != 0
		for _, tg := range in[id] {
			if tg == 0 {
				a.home = true
			} else if name, ok := tags[tg]; ok {
				a.tags = append(a.tags, name)
			}
		}
		apps = append(apps, a)
	}
	return heimdallFolders(apps)
}

// madeTile is a tile the import made, with its folder.
type madeTile struct {
	folder string
	n      srcNode
	used   bool
}

// compareAppFile checks the one dashboard an app's file made against what the file holds.
func compareAppFile(t *testing.T, f appFile, res map[string]any, after []byte, dashboard string) {
	t.Helper()
	sc := &sourceCheck{t: t, lines: importLines(res)}
	var made []*madeTile
	var madeFolders []string
	notes := 0
	for _, d := range madeDashboards(t, after) {
		if d.name != dashboard {
			continue
		}
		for _, tb := range d.tabs {
			for _, g := range tb.items {
				if g.kind != "folder" {
					t.Errorf("the import made %s %q outside a folder", g.kind, g.name)
					continue
				}
				madeFolders = append(madeFolders, g.name)
				for _, k := range g.kids {
					if k.kind == "note" {
						notes++
						continue
					}
					made = append(made, &madeTile{folder: g.name, n: k})
				}
			}
		}
	}
	if len(madeFolders) == 0 {
		t.Fatalf("no dashboard %q after the import", dashboard)
	}
	if notes != f.notes {
		t.Errorf("the file makes %d notes, the import made %d", f.notes, notes)
	}
	for _, ft := range f.tiles {
		var m *madeTile
		for _, c := range made {
			if !c.used && c.folder == ft.folder && c.n.name == ft.name {
				m = c
				break
			}
		}
		where := fmt.Sprintf("folder %q", ft.folder)
		if m == nil {
			if !sc.explained(where, ft.name, `Not brought in|left out|can't open`) {
				t.Errorf("%s: the tile %q (%s) is in the file, not on the dashboard, and no line says why", where, ft.name, ft.url)
			}
			continue
		}
		m.used = true
		sc.differ(where, ft.name, "the address", ft.url, m.n.url, `password or key`)
		sc.differ(where, ft.name, "the description", ft.desc, m.n.desc, `description`)
		sc.differ(where, ft.name, "the way it opens", ft.open, m.n.openMode, `opened another way`)
		sc.differ(where, ft.name, "the colour", ft.colour, m.n.colour, `colour`)
		sc.differ(where, ft.name, "the status check", ft.status, m.n.status, `status check`)
	}
	for _, m := range made {
		if !m.used {
			t.Errorf("the import made the tile %q in %q (%s), which the file doesn't hold", m.n.name, m.folder, m.n.url)
		}
	}
	for _, mf := range madeFolders {
		if !slices.Contains(f.folders, mf) && mf != "Links" && mf != "Message" && mf != "Subtitle" {
			t.Errorf("the import made the folder %q, which the file doesn't hold", mf)
		}
	}
	for _, ff := range f.folders {
		if !slices.Contains(madeFolders, ff) && !sc.explained("folder", ff, `Not brought in|left out|not imported`) {
			t.Errorf("the folder %q is in the file, not on the dashboard, and no line says why", ff)
		}
	}
	sc.checkCapped()
	used := 0
	for _, m := range made {
		if m.used {
			used++
		}
	}
	t.Logf("SUMMARY: %d tiles and %d notes in the file, %d folders; %d tiles made as the file has them or changed and "+
		"said; %d differences said; %d lines", len(f.tiles), f.notes, len(f.folders), used, len(sc.said), len(sc.lines))
	for _, s := range sc.said {
		t.Logf("changed, and said: %s", s)
	}
}

func TestImportAppFilesLineByLine(t *testing.T) {
	for _, c := range []struct {
		file, dashboard string
		read            func(*testing.T, []byte) appFile
	}{
		{"homer-upstream.yml", "Demo dashboard", homerFile},
		{"homer-homelab.yml", "Homelab", homerFile},
		{"homer-messy.yml", "Messy lab", homerFile},
		{"homer-leftout.yml", "Left out", homerFile},
		{"homer-secrets.yml", "", homerFile},
		{"dashy-upstream.yml", "Dashy", dashyFile},
		{"dashy-sample.yml", "", dashyFile},
		{"dashy-homelab.yml", "Homelab", dashyFile},
		{"dashy-messy.yml", "Messy Dashy", dashyFile},
		{"dashy-leftout.yml", "Left out", dashyFile},
		{"heimdall-export.json", "Heimdall", heimdallExportFile},
		{"heimdall-messy.json", "Heimdall", heimdallExportFile},
		{"heimdall-leftout.json", "Heimdall", heimdallExportFile},
		{"heimdall/heimdall-2.8.4-export.json", "Heimdall", heimdallExportFile},
		{"heimdall/heimdall-2.8.4-app.sqlite", "Heimdall", heimdallDatabaseFile},
		{"heimdall/heimdall-2.4.15-app.sqlite", "Heimdall", heimdallDatabaseFile},
	} {
		t.Run(c.file, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("..", "converters", "testdata", c.file))
			if err != nil {
				t.Fatal(err)
			}
			prev, res, after := importAsTheDialog(t, data)
			previewAgrees(t, prev, res)
			dashboard := c.dashboard
			if dashboard == "" {
				names := srcList(res["dashboards"])
				if len(names) != 1 {
					t.Fatalf("imported %v, want 1 dashboard", names)
				}
				dashboard = srcText(names[0])
			}
			f := c.read(t, data)
			compareAppFile(t, f, res, after, dashboard)
			for _, l := range importLines(res) {
				t.Logf("IMPORT line: %s", l)
			}
		})
	}
}

// Task 5.A6: a big file of each app, made here (never committed): near the most one dashboard holds (5,000 tiles and
// folders), with secrets, bad addresses and odd names among the hundreds of good tiles. Each imports whole and true;
// one tile more than a dashboard holds is refused, naming the limit, with nothing imported.
const bigTiles, bigFolders = 4900, 49

func bigHomer(tiles int) []byte {
	var b strings.Builder
	b.WriteString("title: Big lab\nservices:\n")
	for g := 0; g < bigFolders; g++ {
		fmt.Fprintf(&b, "  - name: \"Group %d ✨\"\n    items:\n", g)
		for i := g; i < tiles; i += bigFolders {
			switch {
			case i%97 == 0:
				fmt.Fprintf(&b, "      - name: \"Bad %d\"\n        url: \"javascript:alert(%d)\"\n", i, i)
			case i%89 == 0:
				fmt.Fprintf(&b, "      - name: \"Secret %d\"\n        url: \"https://admin:pw%d@svc-%d.example.lan/\"\n", i, i, i)
			default:
				fmt.Fprintf(&b, "      - name: \"Service %d <b>\\\"q\\\"</b>\"\n        subtitle: \"Number %d\"\n        url: \"https://svc-%d.example.lan:%d/\"\n", i, i, i, 1000+i)
			}
		}
	}
	return []byte(b.String())
}

func bigDashy(tiles int) []byte {
	var b strings.Builder
	b.WriteString("pageInfo:\n  title: Big Dashy\nappConfig:\n  statusCheck: true\nsections:\n")
	for g := 0; g < bigFolders; g++ {
		fmt.Fprintf(&b, "  - name: \"Section %d 🚀\"\n    items:\n", g)
		for i := g; i < tiles; i += bigFolders {
			switch {
			case i%97 == 0:
				fmt.Fprintf(&b, "      - title: \"Bad %d\"\n        url: \"vbscript:x\"\n", i)
			case i%89 == 0:
				fmt.Fprintf(&b, "      - title: \"Secret %d\"\n        url: \"https://svc-%d.example.lan/?api_key=k%d\"\n        statusCheck: false\n", i, i, i)
			default:
				fmt.Fprintf(&b, "      - title: \"Service %d\"\n        description: \"Number %d\"\n        url: \"https://svc-%d.example.lan/\"\n", i, i, i)
			}
		}
	}
	return []byte(b.String())
}

func bigHeimdallExport(tiles int) []byte {
	var apps []string
	for i := 0; i < tiles; i++ {
		url := fmt.Sprintf("https://svc-%d.example.lan/", i)
		switch {
		case i%97 == 0:
			url = "javascript:void(0)"
		case i%89 == 0:
			url = fmt.Sprintf("https://u:p%d@svc-%d.example.lan/", i, i)
		}
		apps = append(apps, fmt.Sprintf(`{"id":%d,"title":"App %d","colour":"#%06x","url":%q,"pinned":%d,"order":%d,"tags":["Tag %d"],"appdescription":"Number %d"}`,
			i+1, i, i*2654435%0xffffff, url, i%2, i, i%(bigFolders-2), i))
	}
	return []byte("[" + strings.Join(apps, ",\n") + "]")
}

// bigHeimdallDatabase is Heimdall 2.8.4's own database (the real file) with tiles apps more, in tags of its own.
func bigHeimdallDatabase(t *testing.T, tiles int) []byte {
	t.Helper()
	orig, err := os.ReadFile(filepath.Join("..", "converters", "testdata", "heimdall", "heimdall-2.8.4-app.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "app.sqlite")
	if err := os.WriteFile(path, orig, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		if _, err := tx.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	// The real file has 13 apps in 4 folders; the tags made here bring it to bigFolders, the apps to tiles.
	for g := 0; g < bigFolders-4; g++ {
		exec(`INSERT INTO items (id, title, url, type, pinned, "order") VALUES (?, ?, ?, 1, 1, 0)`, 1000+g, fmt.Sprintf("Big tag %d", g), fmt.Sprintf("big-tag-%d", g))
	}
	for i := 0; i < tiles-14; i++ {
		url := fmt.Sprintf("https://svc-%d.example.lan/", i)
		if i%97 == 0 {
			url = "javascript:void(0)"
		}
		exec(`INSERT INTO items (id, title, url, colour, type, pinned, "order", appdescription) VALUES (?, ?, ?, '#336699', 0, 1, ?, ?)`,
			5000+i, fmt.Sprintf("Big app %d", i), url, 100+i, fmt.Sprintf("Number %d", i))
		exec(`INSERT INTO item_tag (item_id, tag_id) VALUES (?, ?)`, 5000+i, 1000+i%(bigFolders-4))
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	db.Close()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestImportBigAppFiles(t *testing.T) {
	for _, c := range []struct {
		name     string
		make     func(int) []byte
		read     func(*testing.T, []byte) appFile
		database bool
	}{
		{"Homer", bigHomer, homerFile, false},
		{"Dashy", bigDashy, dashyFile, false},
		{"Heimdall export", bigHeimdallExport, heimdallExportFile, false},
		{"Heimdall database", nil, heimdallDatabaseFile, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var data, over []byte
			if c.database {
				data, over = bigHeimdallDatabase(t, bigTiles), bigHeimdallDatabase(t, 5100)
			} else {
				data, over = c.make(bigTiles), c.make(5100)
			}
			start := time.Now()
			prev, res, after := importAsTheDialog(t, data)
			t.Logf("%s: %d bytes, preview and import in %v", c.name, len(data), time.Since(start).Round(time.Millisecond))
			previewAgrees(t, prev, res)
			f := c.read(t, data)
			if len(f.tiles) < bigTiles-100 {
				t.Fatalf("the reader found %d tiles, want about %d", len(f.tiles), bigTiles)
			}
			compareAppFile(t, f, res, after, srcText(srcList(res["dashboards"])[0]))

			_, h, _ := setupTestRouterInDir(t, t.TempDir())
			code, refused := newClient(t, h).importFileWith(over, map[string]string{"preview": "true"})
			msg := srcText(refused["error"])
			if code != 400 || !strings.Contains(msg, "5,000 tiles and folders on one dashboard") || !strings.Contains(msg, "Nothing was imported") {
				t.Errorf("one tile over a dashboard's most: %d %q, want refused naming the limit", code, msg)
			}
		})
	}
}
