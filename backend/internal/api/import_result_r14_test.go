package api

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Review 3.6c list r13 (R13-1, R13-2, R13-4, R13-6, R13-8 … R13-11): the preview says when the file's pictures can't be
// read or its list of missing pictures is damaged; a picture the dashboards use that the file neither carries nor lists
// is said, in the preview and the import; names in import lines are quoted, and a nameless thing is "Untitled"; the
// icon-set line names the real buttons; a picture held but not shown is under Nothing to do; one walk of where a
// dashboard holds a picture, tested against the other walks; a nameless index entry's refusal; the edit-lease refusal
// never names a dashboard by its id.

// previewOf is the preview's "What it will leave out" for file, imported into a router with nothing stored.
func previewOf(t *testing.T, file []byte) []string {
	t.Helper()
	router, _ := setupTestRouter(t)
	code, prev := newClient(t, router).importFileWith(file, map[string]string{"preview": "true"})
	if code != 200 {
		t.Fatalf("preview: %d %v", code, prev)
	}
	lines := stringsOf(prev["notCarried"])
	for _, l := range lines {
		t.Logf("IMPORT preview line (What it will leave out): %s", l)
	}
	return lines
}

// The preview's two whole-file lines, exact (review r13, R13-1's text).
const (
	wantPreviewAssetsUnreadable = "The pictures in the file can't be read, so the import will add none of them. To bring them in, " +
		"export the dashboards again from the HOPS that made the file, and import that file instead."
	wantPreviewListDamaged = "The file's list of the pictures it couldn't include is damaged, so HOPS can't say which are " +
		"missing. The import lists what to do."
)

// R13-1: the file's pictures unreadable, or its list of missing pictures damaged (not a list, or an entry with no
// path), is said by the preview, from the file alone, first among the picture lines. Phase 3.9 b12l: on the tables.
func TestImportPreviewSaysTheFilesPicturesCantBeRead(t *testing.T) {
	for _, c := range []struct {
		name   string
		change func(cfg, tile map[string]interface{})
		want   []string
	}{
		{"assets not an object", func(cfg, _ map[string]interface{}) { cfg["assets"] = "not a map" }, []string{wantPreviewAssetsUnreadable}},
		{"missingAssets not a list", func(cfg, _ map[string]interface{}) { cfg["missingAssets"] = "nope" }, []string{wantPreviewListDamaged}},
		{"an entry with no path", func(cfg, _ map[string]interface{}) {
			cfg["missingAssets"] = []interface{}{map[string]interface{}{"reason": "x"}}
		}, []string{wantPreviewListDamaged}},
		{"damaged list, before a picture the file lacks", func(cfg, tile map[string]interface{}) {
			tile["iconUrl"] = "/icons/lacking-r14.png"
			cfg["missingAssets"] = []interface{}{map[string]interface{}{"reason": "x"}, map[string]interface{}{"path": "/icons/lacking-r14.png"}}
		}, []string{wantPreviewListDamaged,
			`1 picture the dashboards use isn't in the file: "lacking-r14.png". The import lists where it is used and what to do.`}},
	} {
		got := tablesPreviewOf(t, tablesV3FileOf(t, c.change))
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

// R13-2: a picture the dashboards use that the file neither carries nor lists as missing, and this HOPS hasn't got, is
// said by the import (under Check these, where it is used and what to do) and by the preview: a built-in one this
// version doesn't include, and an uploaded one.
func TestAUsedPictureInNeitherListIsSaid(t *testing.T) {
	// Both halves on the tables (b12l: the uploaded one; b12m: the built-in one).
	builtIn := tablesV3FileOf(t, func(cfg, tile map[string]interface{}) {
		tile["iconUrl"] = "/api/icons/dashboard/not-shipped-r14.svg"
		delete(cfg, "assets")
	})
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	code, res := newClient(t, router).importFile(builtIn)
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	for _, l := range stringsOf(res["notCarried"]) {
		t.Logf("IMPORT line (a built-in icon in neither list, under Check these): %s", l)
	}
	want := `The built-in icon "not-shipped-r14.svg" isn't in this version of HOPS, so it couldn't be added. Dashboard "First", tab "Tab": the tile "Example" in the folder "Group" now shows HOPS's plain icon. To choose another: open the dashboard, click the pencil in the top bar, then the tile's pencil, and click Edit icon.`
	if got := stringsOf(res["notCarried"]); len(got) != 1 || got[0] != want {
		t.Errorf("built-in:\n got %q\nwant %q", got, want)
	}
	for _, l := range stringsOf(res["changes"]) {
		if strings.Contains(l, "not-shipped") || strings.Contains(l, "doesn't have") {
			t.Errorf("the built-in icon is also said in the upgrade's words: %q", l)
		}
	}
	msg := res["message"].(string)
	t.Logf("IMPORT result (a built-in icon in neither list): %s", msg)
	if !strings.Contains(msg, "1 picture from the file couldn't be added; it is listed below, under Check these.") {
		t.Errorf("built-in message: %q", msg)
	}
	if got := tablesPreviewOf(t, builtIn); len(got) != 1 || got[0] != `1 built-in picture the dashboards use isn't in this version of HOPS: "not-shipped-r14.svg". The import lists where it is used and how to choose another.` {
		t.Errorf("built-in preview: %q", got)
	}

	ghost := tablesV3FileOf(t, func(cfg, tile map[string]interface{}) {
		tile["iconUrl"] = "/icons/ghost.png"
		delete(cfg, "assets")
		delete(cfg, "missingAssets")
	})
	_, router, _ = tablesInstall(t, "v2_basic.v31.json")
	code, res = newClient(t, router).importFile(ghost)
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	for _, l := range stringsOf(res["notCarried"]) {
		t.Logf("IMPORT line (an uploaded icon in neither list, under Check these): %s", l)
	}
	want = `The icon "ghost.png" couldn't be added: it isn't in the file. Dashboard "First", tab "Tab": the tile "Example" in the folder "Group" now shows HOPS's plain icon. ` +
		iconUpload + "the tile's pencil, and click Edit icon."
	if got := stringsOf(res["notCarried"]); len(got) != 1 || got[0] != want {
		t.Errorf("uploaded:\n got %q\nwant %q", got, want)
	}
	if got := tablesPreviewOf(t, ghost); len(got) != 1 || got[0] != `1 picture the dashboards use isn't in the file: "ghost.png". The import lists where it is used and what to do.` {
		t.Errorf("uploaded preview: %q", got)
	}
}

// R13-4: a left-out tile's name is in double quotes, with its dashboard when the file has several; a nameless one is
// "Untitled".
func TestALeftOutTileIsNamedInQuotes(t *testing.T) {
	const why = `its address "javascript:alert(1)" isn't one HOPS can open (a web address, or one starting ssh://, ftp:// or mailto:)`
	const tail = ". To add one, make a tile in edit mode and give it an address HOPS can open."
	for _, c := range []struct {
		name       string
		tile       string
		dashboards int
		want       string
	}{
		{"one dashboard", "Odd", 1, `Not brought in: 1 tile with an address HOPS can't open: "Odd": ` + why + tail},
		{"two dashboards", "Odd", 2, `Not brought in: 1 tile with an address HOPS can't open: "Odd" (on "Home"): ` + why + tail},
		{"no name", "  ", 1, `Not brought in: 1 tile with an address HOPS can't open: "Untitled": ` + why + tail},
	} {
		got := addressLines([]addressLeftOut{{dashboard: "Home", tile: c.tile, why: why}}, nil, c.dashboards)
		t.Logf("IMPORT line (a left-out tile, %s): %s", c.name, strings.Join(got, " | "))
		if len(got) != 1 || got[0] != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
	// A nameless tile whose address lost a key is "Untitled" too.
	lines := secretLines(store.ImportSecrets{Dashboards: 1, Places: []store.SecretPlace{{Dashboard: "Home", Kind: "tile", Name: "", Address: []string{"a password"}}}})
	if len(lines) != 1 || !strings.Contains(lines[0], `tile "Untitled" (its address: a password)`) || strings.Contains(lines[0], "(no name)") {
		t.Errorf("cleanup: %q", lines)
	}
}

// R13-6: the icon-set line says a tile's Edit icon and a folder's or tab's Choose an icon, never "item".
func TestIconSetLineNamesTheRealButtons(t *testing.T) {
	// Review 3.6c list r14, R14-3 (R29 4, tenet 12): the line names only the kinds it lost an icon from, "it" for
	// one and "each" for several, with "To choose …:" and a colon as every picture line.
	const lead = "because %s from an icon set HOPS doesn't include (only Material Design Icons, Simple Icons, Font Awesome and Iconoir can be used): "
	const top = "open the dashboard, click the pencil in the top bar, then "
	tile := cleanedPlace{dashboard: "Home", kind: "tile", name: "Docker", detail: "logos:docker"}
	tile2 := cleanedPlace{dashboard: "Home", kind: "tile", name: "Git", detail: "logos:git"}
	folder := cleanedPlace{dashboard: "Home", kind: "folder", name: "Tools", detail: "logos:tools"}
	tab := cleanedPlace{dashboard: "Home", kind: "tab", name: "Apps", detail: "logos:apps"}
	tab2 := cleanedPlace{dashboard: "Home", kind: "tab", name: "Media", detail: "logos:media"}
	for _, c := range []struct {
		name   string
		places []cleanedPlace
		want   string
	}{
		{"one tile", []cleanedPlace{tile}, "Not brought in: 1 icon, " + fmt.Sprintf(lead, "it is") + `tile "Docker" (logos:docker). ` +
			"The tile now shows HOPS's plain icon. To choose another: " + top + "the tile's pencil, and click Edit icon."},
		{"two tiles", []cleanedPlace{tile, tile2}, "Not brought in: 2 icons, " + fmt.Sprintf(lead, "each is") + `tile "Docker" (logos:docker); tile "Git" (logos:git). ` +
			"Each tile now shows HOPS's plain icon. To choose another: " + top + "the tile's pencil, and click Edit icon."},
		{"one folder", []cleanedPlace{folder}, "Not brought in: 1 icon, " + fmt.Sprintf(lead, "it is") + `folder "Tools" (logos:tools). ` +
			"The folder now has no icon. To choose one: " + top + "the folder's pencil, and click Choose an icon."},
		{"two tabs", []cleanedPlace{tab, tab2}, "Not brought in: 2 icons, " + fmt.Sprintf(lead, "each is") + `tab "Apps" (logos:apps); tab "Media" (logos:media). ` +
			"Each tab now has no icon. To choose one: " + top + "the pencil next to the tab's name, and click Choose an icon."},
		{"a tile and a folder", []cleanedPlace{tile, folder}, "Not brought in: 2 icons, " + fmt.Sprintf(lead, "each is") + `tile "Docker" (logos:docker); folder "Tools" (logos:tools). ` +
			"The tile now shows HOPS's plain icon, and the folder has no icon. To choose one: " + top + "the tile's pencil and click Edit icon, or the folder's pencil and click Choose an icon."},
		{"tiles, a folder and a tab", []cleanedPlace{tile, tile2, folder, tab}, "Not brought in: 4 icons, " + fmt.Sprintf(lead, "each is") +
			`tile "Docker" (logos:docker); tile "Git" (logos:git); folder "Tools" (logos:tools); tab "Apps" (logos:apps). ` +
			"Each tile now shows HOPS's plain icon, and each folder or tab has no icon. To choose one: " + top +
			"the tile's pencil and click Edit icon, or the folder's pencil or the pencil next to the tab's name and click Choose an icon."},
		{"a folder and a tab", []cleanedPlace{folder, tab}, "Not brought in: 2 icons, " + fmt.Sprintf(lead, "each is") + `folder "Tools" (logos:tools); tab "Apps" (logos:apps). ` +
			"Each folder or tab now has no icon. To choose one: " + top + "the folder's pencil or the pencil next to the tab's name, and click Choose an icon."},
	} {
		lines := importCleanup{iconSets: c.places}.lines(1)
		t.Logf("IMPORT line (icons from a set HOPS doesn't include, %s): %s", c.name, strings.Join(lines, " | "))
		if len(lines) != 1 || lines[0] != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, lines, c.want)
		}
	}
}

// R13-8: a picture held only where it doesn't show (a tile with No icon on) is under Nothing to do, said as one nothing
// you imported shows; the export still carries it.
func TestAPictureHeldButNotShownIsNothingToDo(t *testing.T) {
	res := importInto(t, v3FileOf(t, func(cfg, tile map[string]interface{}) {
		tile["iconUrl"] = "/icons/hidden-r14.png"
		tile["noIcon"] = true
		cfg["assets"] = map[string]interface{}{"/icons/hidden-r14.png": map[string]interface{}{"contentType": "image/png", "data": "!!!not base64!!!"}}
	}), nil)
	unused, failed := stringsOf(res["assetsUnused"]), stringsOf(res["assetsFailed"])
	for _, l := range unused {
		t.Logf("IMPORT line (a picture only a No icon tile holds, under Nothing to do): %s", l)
	}
	want := `The icon "hidden-r14.png" couldn't be added: its copy in the file is damaged. Nothing you imported shows it, so nothing you see is missing. Nothing to do.`
	if len(failed) != 0 || len(unused) != 1 || unused[0] != want {
		t.Errorf("failed %q\nunused %q\nwant %q", failed, unused, want)
	}
	msg := res["message"].(string)
	t.Logf("IMPORT result (a picture only a No icon tile holds): %s", msg)
	if !strings.Contains(msg, "1 picture from the file couldn't be added, but nothing you imported shows it; it is listed below, under Nothing to do.") {
		t.Errorf("message: %q", msg)
	}
	// Each hidden kind: a folder whose icon doesn't show, and a background set to what's behind.
	doc := []configdoc.Obj{{"id": "d", "name": "Home", "tabs": []any{configdoc.Obj{"id": "t", "name": "Main",
		"background": configdoc.Obj{"type": "image", "value": "/backgrounds/behind.jpg", "inherit": true},
		"root": configdoc.Obj{"children": []any{
			configdoc.Obj{"id": "f", "kind": "folder", "name": "Tools", "iconUrl": "/icons/fold.png", "showTitle": false,
				"content": configdoc.Obj{"children": []any{}}},
			configdoc.Obj{"id": "f2", "kind": "folder", "name": "Own", "iconUrl": "/icons/own.png", "showTitle": false, "minimisedIcon": "own",
				"content": configdoc.Obj{"children": []any{}}},
		}}}}}}
	for p, hidden := range map[string]bool{"/backgrounds/behind.jpg": true, "/icons/fold.png": true, "/icons/own.png": false} {
		line, used := assetFailLine(p, assetDamaged, pictureUses(doc, p))
		which := "a picture held where it shows"
		if hidden {
			which = "a picture held only where it doesn't show, under Nothing to do"
		}
		t.Logf("IMPORT line (%s): %s", which, line)
		if used == hidden || hidden != strings.HasSuffix(line, " Nothing you imported shows it, so nothing you see is missing. Nothing to do.") {
			t.Errorf("%s (hidden %v): used %v, %q", p, hidden, used, line)
		}
	}
	if refs := collectLocalAssetRefs(configdoc.Obj{"dashboards": []any{doc[0]}}); len(refs) != 3 {
		t.Errorf("the export must still carry every held picture: %q", refs)
	}
}

// R13-9: forEachPictureRef finds every picture address a dashboard holds, in every field that can hold one, and the
// Settings usage walks (icons and backgrounds) find the same set, so the walks can't drift apart silently.
func TestEveryWalkOfPicturesFindsTheSamePlaces(t *testing.T) {
	bg := func(p string) configdoc.Obj { return configdoc.Obj{"type": "image", "value": p} }
	dash := configdoc.Obj{"id": "d", "name": "Home", "path": "/home", "background": bg("/backgrounds/dash.jpg"),
		"tabs": []any{configdoc.Obj{"id": "t", "name": "Main", "iconUrl": "/icons/tab.png", "background": bg("/backgrounds/tab.jpg"),
			"root": configdoc.Obj{"children": []any{
				configdoc.Obj{"id": "a", "kind": "tile", "name": "Router", "url": "https://r.example", "iconUrl": "/icons/tile.png"},
				configdoc.Obj{"id": "n", "kind": "tile", "type": "note", "name": "Read me", "iconUrl": "/icons/note.png"},
				configdoc.Obj{"id": "s", "kind": "tile", "type": "sshScript", "name": "Reboot", "iconUrl": "/icons/script.png"},
				configdoc.Obj{"id": "f1", "kind": "folder", "name": "Outer", "iconUrl": "/icons/outer.png", "background": bg("/backgrounds/outer.jpg"),
					"content": configdoc.Obj{"children": []any{
						configdoc.Obj{"id": "f2", "kind": "folder", "name": "Inner", "iconUrl": "/icons/inner.png",
							"background": configdoc.Obj{"type": "slideshow", "images": []any{"/backgrounds/s1.jpg", "/backgrounds/s2.jpg"}},
							"content": configdoc.Obj{"children": []any{
								configdoc.Obj{"id": "deep", "kind": "tile", "name": "Deep", "url": "https://d.example", "iconUrl": "/icons/deep.png"},
							}}},
					}}},
			}}}}}
	doc := configdoc.Obj{"dashboards": []any{dash}}
	refs := collectLocalAssetRefs(doc)
	set := func(l []string) string {
		m := map[string]bool{}
		for _, s := range l {
			m[s] = true
		}
		out := make([]string, 0, len(m))
		for s := range m {
			out = append(out, s)
		}
		sort.Strings(out)
		return strings.Join(out, " ")
	}
	// (a) Every string of the document that is a picture address, found without any walker (the dashboard's own
	// address, "path", is an address of a page, not a picture).
	var all []string
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case configdoc.Obj:
			for k, e := range x {
				if k != "path" {
					walk(e)
				}
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		case string:
			if isLocalAssetRef(x) {
				all = append(all, x)
			}
		}
	}
	walk(doc)
	if len(all) != 12 {
		t.Fatalf("the fixture holds %d picture addresses, want 12: %q", len(all), all)
	}
	if set(all) != set(refs) {
		t.Errorf("the export's walk misses pictures:\n every %s\n walk  %s", set(all), set(refs))
	}
	// (b) The Settings usage walks (icons by address, backgrounds by address, reading every stored background picture).
	var usage []string
	for u := range iconUsageByURL(doc) {
		if isLocalAssetRef(u) {
			usage = append(usage, u)
		}
	}
	for u := range backgroundUsageWith(doc, storedBackgroundPictures) {
		if isLocalAssetRef(u) {
			usage = append(usage, u)
		}
	}
	if set(usage) != set(refs) {
		t.Errorf("the usage walks and the one walk differ:\n usage %s\n walk  %s", set(usage), set(refs))
	}
}

// R13-10: an index entry with no name is refused without naming it "Untitled". On the tables a dashboard marked
// partial is brought in as the upgrade brings it (decision b4; TestImportTablesOldExportPutRightAsTheUpgradeDoes), so
// one with no name is refused as any nameless dashboard is, in one wording (b12k).
func TestANamelessIndexEntryIsRefusedPlainly(t *testing.T) {
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	for name, d := range map[string]map[string]interface{}{
		"saved only in part": {"id": "dash-inner-77", "partial": true},
		"blank name":         {"id": "dash-inner-78", "name": "  ", "path": "/blank", "tabs": []interface{}{}},
	} {
		file, _ := json.Marshal(map[string]interface{}{"dashboards": []interface{}{d}})
		code, res := newClient(t, router).importFile(file)
		const want = "Couldn't import the file, nothing was changed: a dashboard has no name. Choose another file, or " +
			"export the dashboards again from the HOPS they came from, then import that file. Settings › Logs has the " +
			"technical reason, until HOPS next restarts."
		t.Logf("IMPORT refusal (a dashboard with no name, %s): %v", name, res["error"])
		if code != 400 || res["error"] != want {
			t.Errorf("%s: %d:\n got %q\nwant %q", name, code, res["error"], want)
		}
	}
}

// R13-11: an edit-lease refusal for a dashboard HOPS has no stored copy of never names it by its id.
func TestEditLeaseRefusalNeverNamesADashboardByItsID(t *testing.T) {
	r := &Router{leases: newEditLeases()}
	now := time.Now()
	r.leases.m["dash-inner-9"] = &editLease{token: strings.Repeat("a", 32), since: now, lastSeen: now, lastActive: now, holder: "Chrome on Windows", session: "s1"}
	r.leases.revoked["tok"] = revokedLease{at: now, by: "Firefox on Linux", dashboardID: "dash-inner-8"}
	for _, c := range []struct {
		name, want string
		e          *apiError
	}{
		{"being edited", "This dashboard is being edited in another browser (Chrome on Windows, since " + leaseClock(now) + "). Save or discard there first.",
			r.editLeaseRefusal("dash-inner-9", nil, leaseWriter{token: "b", session: "s2"})},
		{"taken over", "Editing this dashboard was taken over in another browser (Firefox on Linux, at " + leaseClock(now) + "). Your changes here were not saved there.",
			r.editLeaseRefusal("dash-inner-8", nil, leaseWriter{token: "tok", session: "s2"})},
	} {
		if c.e == nil {
			t.Fatalf("%s: not refused", c.name)
		}
		shown := fmt.Sprint(c.e.body["error"], c.e.body["detail"], c.e.body["dashboardName"])
		t.Logf("EDIT refusal (%s, no stored copy): %v", c.name, c.e.body["error"])
		// Review r14, R14-5: a name HOPS doesn't know is "this dashboard", and none is sent (the browser names it).
		if strings.Contains(shown, "dash-inner") || c.e.body["error"] != c.want || c.e.body["detail"] != c.want || c.e.body["dashboardName"] != "" {
			t.Errorf("%s:\n got %q\nwant %q", c.name, shown, c.want)
		}
	}
}
