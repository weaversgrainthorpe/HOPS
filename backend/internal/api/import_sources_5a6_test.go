package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// Task 5.A6: every source HOPS imports from imports, and its result is true. Each file here was made by the real old
// release (tests/prerelease, the upgrade proof's binaries, filled with made-up data through each release's own API, in
// a container with no network) or is another app's file (package converters' testdata). Each test reads the file with
// a small reader of its own (never the import's code), imports it through the API as the Import dialog does (preview,
// then every dashboard added), and compares every dashboard, tab, folder, tile and note the file holds with what the
// import made; anything that differs must be named in the import's own lines, and nothing may be made that the file
// didn't hold.

// srcNode is one thing on a dashboard, as a file holds it or as the import made it: a "link", "note" or "folder".
type srcNode struct {
	kind, name, url, away, openMode, size, desc, colour, icon string
	status, closed                                            bool
	kids                                                      []srcNode
}

type srcTab struct {
	name, icon string
	background bool
	items      []srcNode
}

type srcDash struct {
	name, path string
	background bool
	tabs       []srcTab
}

// readAnyFile reads JSON or YAML as plain maps and lists, with the reader of its own kind.
func readAnyFile(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if json.Valid(data) {
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	if err := yaml.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func srcMap(v any) map[string]any { m, _ := v.(map[string]any); return m }
func srcList(v any) []any         { l, _ := v.([]any); return l }
func srcText(v any) string        { s, _ := v.(string); return s }

// oldHOPSDashboards is what a HOPS 2 (dashboards → tabs → groups → entries) or HOPS 3.0/3.1 export (config →
// dashboards → tabs → root.children, folders' content.children) holds, read independently of the import.
func oldHOPSDashboards(t *testing.T, data []byte) []srcDash {
	t.Helper()
	f := readAnyFile(t, data)
	cfg := f
	if c := srcMap(f["config"]); c != nil {
		cfg = c
	}
	var out []srcDash
	for _, dv := range srcList(cfg["dashboards"]) {
		d := srcMap(dv)
		sd := srcDash{name: srcText(d["name"]), path: srcText(d["path"]), background: oldBackground(d["background"])}
		for _, tv := range srcList(d["tabs"]) {
			tm := srcMap(tv)
			st := srcTab{name: srcText(tm["name"]), icon: srcText(tm["icon"]) + srcText(tm["iconUrl"])}
			// A tab's own background shows only where the dashboard has per-tab backgrounds (HOPS 2) or always (3.x).
			st.background = oldBackground(tm["background"]) && (d["perTabBackgrounds"] == true || tm["root"] != nil)
			if root := srcMap(tm["root"]); root != nil {
				st.items = v3Nodes(srcList(root["children"]))
			} else {
				for _, gv := range srcList(tm["groups"]) {
					g := srcMap(gv)
					folder := srcNode{kind: "folder", name: srcText(g["name"]), icon: srcText(g["icon"]) + srcText(g["iconUrl"]),
						colour: strings.ToLower(srcText(g["color"])), closed: g["collapsed"] == true}
					for _, ev := range srcList(g["entries"]) {
						folder.kids = append(folder.kids, oldTile(srcMap(ev)))
					}
					st.items = append(st.items, folder)
				}
			}
			sd.tabs = append(sd.tabs, st)
		}
		out = append(out, sd)
	}
	return out
}

func oldBackground(v any) bool {
	b := srcMap(v)
	if b == nil || b["inherit"] == true {
		return false
	}
	return srcText(b["value"]) != "" || len(srcList(b["images"])) > 0
}

func v3Nodes(children []any) []srcNode {
	var out []srcNode
	for _, cv := range children {
		c := srcMap(cv)
		if c["kind"] == "folder" {
			out = append(out, srcNode{kind: "folder", name: srcText(c["name"]), icon: srcText(c["icon"]) + srcText(c["iconUrl"]),
				colour: strings.ToLower(srcText(c["color"])), closed: c["display"] == "collapsed",
				kids: v3Nodes(srcList(srcMap(c["content"])["children"]))})
			continue
		}
		out = append(out, oldTile(c))
	}
	return out
}

func oldTile(e map[string]any) srcNode {
	n := srcNode{kind: "link", name: srcText(e["name"]), url: srcText(e["url"]), away: srcText(e["awayUrl"]),
		openMode: srcText(e["openMode"]), size: srcText(e["size"]), desc: srcText(e["description"]),
		colour: strings.ToLower(srcText(e["color"])), icon: srcText(e["icon"]) + srcText(e["iconUrl"]),
		status: srcMap(e["statusCheck"])["enabled"] == true}
	if e["type"] == "note" {
		n.kind, n.url, n.openMode, n.status = "note", "", "", false
	}
	if n.openMode == "" && n.kind == "link" {
		n.openMode = "newtab"
	}
	if n.size == "" {
		n.size = "medium"
	}
	return n
}

// madeDashboards is what the import made: this HOPS's export (content → dashboards → tabs → items, folders' items).
func madeDashboards(t *testing.T, export []byte) []srcDash {
	t.Helper()
	var f map[string]any
	if err := json.Unmarshal(export, &f); err != nil {
		t.Fatal(err)
	}
	var out []srcDash
	for _, dv := range srcList(srcMap(f["content"])["dashboards"]) {
		d := srcMap(dv)
		sd := srcDash{name: srcText(d["name"]), path: srcText(d["path"]), background: d["background"] != nil}
		for _, tv := range srcList(d["tabs"]) {
			tm := srcMap(tv)
			sd.tabs = append(sd.tabs, srcTab{name: srcText(tm["name"]), icon: srcText(tm["icon"]), background: tm["background"] != nil,
				items: madeNodes(srcList(tm["items"]))})
		}
		out = append(out, sd)
	}
	return out
}

func madeNodes(items []any) []srcNode {
	var out []srcNode
	for _, iv := range items {
		it := srcMap(iv)
		n := srcNode{kind: srcText(it["kind"]), name: srcText(it["name"]), size: srcText(it["size"]), desc: srcText(it["description"]),
			colour: srcText(it["color"]), icon: srcText(it["icon"])}
		if l := srcMap(it["link"]); l != nil {
			n.url, n.away, n.openMode, n.status = srcText(l["url"]), srcText(l["awayUrl"]), srcText(l["openMode"]), l["statusCheck"] == true
		}
		if f := srcMap(it["folder"]); f != nil {
			n.closed = f["open"] != true
			n.kids = madeNodes(srcList(f["items"]))
		}
		out = append(out, n)
	}
	return out
}

// importLines is every line the import's result shows (Check these, You may want to look at, Nothing to do).
func importLines(res map[string]any) []string {
	var out []string
	for _, k := range []string{"notCarried", "changes", "changesNothingToDo", "notCarriedNothingToDo"} {
		for _, l := range srcList(res[k]) {
			out = append(out, srcText(l))
		}
	}
	return out
}

// sourceCheck compares what a file holds with what the import made, item by item. A difference is allowed only when
// one of the import's lines names the item (its name in double quotes) and says what happened (why, a pattern).
type sourceCheck struct {
	t     *testing.T
	lines []string
	// said: the differences found and the line that explains each, for the log (the status table).
	said []string
	// capped: the differences a line counts in its "and n more" but doesn't name, by why.
	capped map[string]int
	// nestedClosed: the open folders inside folders the import closed, which its one counted line says (not by name).
	nestedClosed int
}

func (sc *sourceCheck) explained(where, name, why string) bool {
	re := regexp.MustCompile(why)
	q := strconv.Quote(name)
	for _, l := range sc.lines {
		if (name == "" || strings.Contains(l, q) || strings.Contains(l, name)) && re.MatchString(l) {
			sc.said = append(sc.said, fmt.Sprintf("%s %q: %s", where, name, why))
			return true
		}
	}
	// A line names at most 8, then "and n more" (noteListMax): one past them is counted, and checkCapped checks that
	// the lines' "more" cover them.
	for _, l := range sc.lines {
		if re.MatchString(l) && moreRe.MatchString(l) {
			if sc.capped == nil {
				sc.capped = map[string]int{}
			}
			sc.capped[why]++
			return true
		}
	}
	return false
}

var moreRe = regexp.MustCompile(`and (\d+) more`)

// checkCapped: the differences said only as "and n more" are no more than the lines' n say.
func (sc *sourceCheck) checkCapped() {
	sc.t.Helper()
	for why, n := range sc.capped {
		re, more := regexp.MustCompile(why), 0
		for _, l := range sc.lines {
			if re.MatchString(l) {
				for _, m := range moreRe.FindAllStringSubmatch(strings.ReplaceAll(l, ",", ""), -1) {
					k, _ := strconv.Atoi(m[1])
					more += k
				}
			}
		}
		if n > more {
			sc.t.Errorf("%d differences (%s) are named by no line, and the lines' \"and n more\" count only %d", n, why, more)
		}
		sc.said = append(sc.said, fmt.Sprintf("%d more, counted not named: %s", n, why))
	}
}

func (sc *sourceCheck) differ(where, name, what string, file, made any, why string) {
	sc.t.Helper()
	if fmt.Sprint(file) == fmt.Sprint(made) {
		return
	}
	if why != "" && sc.explained(where, name, why) {
		return
	}
	sc.t.Errorf("%s %q: %s is %q in the file, %q after the import, and no line of the import says so", where, name, what, fmt.Sprint(file), fmt.Sprint(made))
}

// iconOf is an icon as HOPS 3.2 names it, for an icon in an old HOPS file: the same built-in name, a Dashboard Icon by
// its file name, or a picture of the admin's own.
func iconOf(old string) string {
	switch {
	case old == "":
		return ""
	case strings.HasPrefix(old, "/api/icons/dashboard/"):
		return "app:" + strings.TrimSuffix(strings.TrimPrefix(old, "/api/icons/dashboard/"), ".svg")
	case strings.HasPrefix(old, "/icons/"):
		return "yours:"
	}
	return old
}

func (sc *sourceCheck) nodes(where string, file, made []srcNode, nested bool) {
	sc.t.Helper()
	if len(file) != len(made) {
		sc.t.Errorf("%s: the file has %d items, the import made %d:\n file %v\n made %v", where, len(file), len(made), srcNames(file), srcNames(made))
		return
	}
	for i, f := range file {
		m := made[i]
		at := where + " › " + f.name
		sc.differ(at, f.name, "the name", f.name, m.name, "")
		sc.differ(at, f.name, "the kind", f.kind, m.kind, "")
		sc.differ(at, f.name, "the address", f.url, m.url, `password or key|address`)
		sc.differ(at, f.name, "the away address", f.away, m.away, `password or key|away address`)
		sc.differ(at, f.name, "the way it opens", f.openMode, m.openMode, `way of opening|now opens in`) // a HOPS 2 pop-up: "…so it now opens in a new tab" (Task 5.A6b)
		sc.differ(at, f.name, "the colour", f.colour, m.colour, `colour`)
		sc.differ(at, f.name, "the description", f.desc, m.desc, `description`)
		if f.kind != "folder" {
			sc.differ(at, f.name, "the size", f.size, m.size, `size`)
			sc.differ(at, f.name, "the status check", f.status, m.status, `status check`)
		}
		if want := iconOf(f.icon); !strings.HasPrefix(m.icon, want) || (want == "" && m.icon != "" && f.kind == "folder") {
			sc.differ(at, f.name, "the icon", f.icon, m.icon, `icon`)
		}
		if nested && f.kind == "folder" && !f.closed && m.closed {
			sc.nestedClosed++ // said by one counted line (checkNestedClosed)
		} else {
			sc.differ(at, f.name, "closed", f.closed, m.closed, "")
		}
		sc.nodes(at, f.kids, m.kids, true)
	}
}

func srcNames(ns []srcNode) []string {
	var out []string
	for _, n := range ns {
		out = append(out, n.kind+":"+n.name)
	}
	return out
}

// dashboards compares the file's dashboards with those the import added (by name; made holds the fresh install's too).
func (sc *sourceCheck) dashboards(file, made []srcDash) {
	sc.t.Helper()
	for _, fd := range file {
		i := slices.IndexFunc(made, func(m srcDash) bool { return m.name == fd.name })
		if i < 0 {
			if !sc.explained("dashboard", fd.name, `skipped|not imported|left out`) {
				sc.t.Errorf("the dashboard %q is in the file, not in HOPS after the import, and no line says why", fd.name)
			}
			continue
		}
		md := made[i]
		made = slices.Delete(made, i, i+1)
		sc.differ("dashboard", fd.name, "the address", fd.path, md.path, `address`)
		sc.differ("dashboard", fd.name, "the background", fd.background, md.background, `background`)
		if len(fd.tabs) != len(md.tabs) {
			sc.t.Errorf("dashboard %q: the file has %d tabs, the import made %d", fd.name, len(fd.tabs), len(md.tabs))
			continue
		}
		for j, ft := range fd.tabs {
			mt := md.tabs[j]
			where := fmt.Sprintf("dashboard %q, tab %q", fd.name, ft.name)
			sc.differ(where, ft.name, "the tab's name", ft.name, mt.name, "")
			sc.differ(where, ft.name, "the tab's background", ft.background, mt.background, `background`)
			if want := iconOf(ft.icon); !strings.HasPrefix(mt.icon, want) {
				sc.differ(where, ft.name, "the tab's icon", ft.icon, mt.icon, `icon`)
			}
			sc.nodes(where, ft.items, mt.items, false)
		}
	}
}

// checkNestedClosed: the import's line counts the open folders inside folders it closed, as many as it closed.
func (sc *sourceCheck) checkNestedClosed() {
	sc.t.Helper()
	if sc.nestedClosed == 0 {
		return
	}
	want := fmt.Sprintf("%d folders inside other folders were closed", sc.nestedClosed)
	if sc.nestedClosed == 1 {
		want = "1 folder inside another folder was closed"
	}
	if !slices.ContainsFunc(sc.lines, func(l string) bool { return strings.Contains(l, want) }) {
		sc.t.Errorf("the import closed %d folders inside folders, and no line says %q", sc.nestedClosed, want)
	}
}

// fileCounts is what the file holds, counted as the import's summary counts it: every tile and note (tiles), the
// notes alone, and every folder, nested or not.
func fileCounts(ds []srcDash) map[string]int {
	c := map[string]int{"dashboards": len(ds)}
	var walk func([]srcNode)
	walk = func(ns []srcNode) {
		for _, n := range ns {
			switch n.kind {
			case "folder":
				c["folders"]++
				walk(n.kids)
			case "note":
				c["notes"]++
				c["tiles"]++
			default:
				c["tiles"]++
			}
		}
	}
	for _, d := range ds {
		c["tabs"] += len(d.tabs)
		for _, t := range d.tabs {
			walk(t.items)
		}
	}
	return c
}

// importAsTheDialog previews file, checks the preview, imports every dashboard (added, or kept beside one of the same
// name) and returns the preview, the result and this HOPS's export after it.
func importAsTheDialog(t *testing.T, file []byte) (prev, res map[string]any, after []byte) {
	t.Helper()
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	// A picture the file holds at another website is copied in as if that site answered with a small picture: no test
	// contacts anything, and the copy works, so the preview's count (which can't know) is the import's.
	pic := distinctPNG(t, 3)
	r.importFetch = func(_ context.Context, _ string, w io.Writer) error {
		_, err := w.Write(pic)
		return err
	}
	c := newClient(t, h)
	code, prev := c.importFileWith(file, map[string]string{"preview": "true"})
	if code != 200 {
		t.Fatalf("preview: %d %v", code, prev)
	}
	res = importWith(t, c, file)
	return prev, res, c.export("?scope=dashboards")
}

// previewAgrees: the preview and the import count the same, and every name a preview line gives is named by a line
// of the result.
func previewAgrees(t *testing.T, prev, res map[string]any) {
	t.Helper()
	if a, b := fmt.Sprint(prev["counts"]), fmt.Sprint(res["counts"]); a != b {
		t.Errorf("the preview counts %s, the import %s", a, b)
	}
	all := strings.Join(importLines(res), "\n")
	quoted := regexp.MustCompile(`"[^"]+"`)
	for _, l := range srcList(prev["notCarried"]) {
		for _, q := range quoted.FindAllString(srcText(l), -1) {
			if !strings.Contains(all, q) {
				t.Errorf("the preview's line names %s, which no line of the result names:\n %s", q, srcText(l))
			}
		}
	}
}

func countsOf(res map[string]any) map[string]int {
	out := map[string]int{}
	for k, v := range srcMap(res["counts"]) {
		if f, ok := v.(float64); ok && f != 0 {
			out[k] = int(f)
		}
	}
	return out
}

func TestImportOldHOPSExportsLineByLine(t *testing.T) {
	for _, name := range []string{"hops-2.2.1.json", "hops-2.2.1-one-dashboard.json", "hops-3.0.1.json",
		"hops-3.1.0.json", "hops-3.1.0.yaml"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("testdata", "imports", name))
			if err != nil {
				t.Fatal(err)
			}
			file := oldHOPSDashboards(t, data)
			if len(file) == 0 {
				t.Fatal("the reader found no dashboards in the file")
			}
			prev, res, after := importAsTheDialog(t, data)
			previewAgrees(t, prev, res)
			want := fileCounts(file)
			got := countsOf(res)
			for _, k := range []string{"dashboards", "tabs", "folders", "tiles", "notes"} {
				if want[k] != got[k] {
					t.Errorf("the file holds %d %s, the import counted %d", want[k], k, got[k])
				}
			}
			sc := &sourceCheck{t: t, lines: importLines(res)}
			sc.dashboards(file, madeDashboards(t, after))
			sc.checkNestedClosed()
			sc.checkCapped()
			t.Logf("SUMMARY: the file holds %v; the import made %v; %d differences said; %d lines", want, got,
				len(sc.said), len(sc.lines))
			for _, s := range sc.said {
				t.Logf("changed, and said: %s", s)
			}
			for _, l := range sc.lines {
				t.Logf("IMPORT line: %s", l)
			}
		})
	}
}

// Task 5.A6: a Heimdall database with a column HOPS doesn't know is refused (it is read as a hostile file), but a newer
// Heimdall than HOPS knows may have added the column: the refusal says so and what the admin can import instead,
// never that "a database Heimdall made never has that" and to copy it again, which can't help (R29: accurate, what next).
func TestImportNewerHeimdallDatabaseSaysWhatToDo(t *testing.T) {
	db := filepath.Join(t.TempDir(), "app.sqlite")
	orig, err := os.ReadFile(filepath.Join("..", "converters", "testdata", "heimdall", "heimdall-2.8.4-app.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(db, orig, 0o600); err != nil {
		t.Fatal(err)
	}
	conn, err := sql.Open("sqlite", "file:"+db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`ALTER TABLE items ADD COLUMN appearance TEXT`); err != nil {
		t.Fatal(err)
	}
	conn.Close()
	data, err := os.ReadFile(db)
	if err != nil {
		t.Fatal(err)
	}
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	code, prev := newClient(t, h).importFileWith(data, map[string]string{"preview": "true"})
	msg := srcText(prev["error"])
	if code != 400 {
		t.Fatalf("preview: %d %v", code, prev)
	}
	for _, w := range []string{`"appearance"`, "newer Heimdall", "/api/item", ".json", "Nothing was imported."} {
		if !strings.Contains(msg, w) {
			t.Errorf("the refusal lacks %q:\n%s", w, msg)
		}
	}
	for _, bad := range []string{"never has that", "copy app.sqlite again"} {
		if strings.Contains(msg, bad) {
			t.Errorf("the refusal says %q, which can't help with a newer Heimdall's database:\n%s", bad, msg)
		}
	}
}

// Task 5.A6: an export of this HOPS that a save would refuse (here a tile of a kind HOPS doesn't know, as a hand-edited
// or damaged file can hold) is refused by the preview with the import's own words, so the preview and the import
// agree; and the words say what to do with the file, never a save's "reload the page and make the change again".
func TestImportOwnFileASaveRefusesIsRefusedAtThePreview(t *testing.T) {
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	f := exportAllOf(t, r)
	dash := srcList(srcMap(f["content"])["dashboards"])[0].(map[string]any)
	item := srcList(srcList(dash["tabs"])[0].(map[string]any)["items"])[0].(map[string]any)
	item["kind"] = "widget"
	file, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	c := newClient(t, h)
	pcode, prev := c.importFileWith(file, map[string]string{"preview": "true"})
	icode, res := c.importFileWith(file, map[string]string{"choices": `["keep","keep"]`, "targets": `["sample-3-2","admin-tools-3-2"]`})
	pmsg, imsg := srcText(prev["error"]), srcText(res["error"])
	if pcode != 400 || icode != 400 {
		t.Fatalf("preview %d %v, import %d %v: want both refused", pcode, prev, icode, res)
	}
	if pmsg != imsg {
		t.Errorf("the preview and the import say different things:\n preview %s\n import  %s", pmsg, imsg)
	}
	for _, m := range []string{pmsg, imsg} {
		if strings.Contains(m, "reload the page") || !strings.Contains(m, "Choose another file") || !strings.Contains(m, "isn't a kind of tile or folder HOPS knows") {
			t.Errorf("the refusal doesn't say what to do with the file:\n%s", m)
		}
	}
}
