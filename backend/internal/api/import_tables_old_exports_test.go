package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Phase 3.9 b12b2: the old import's checks of older HOPS 3 exports and other apps' files (import_export_v3_test.go,
// on the old copy) that nothing on the tables checked yet, run on the tables.

// v3CfgOf is fixture (a stored document of any released form) in today's form, decoded for a test to change: for
// ownFileOf (this HOPS's own export of it), or as31 then v3ExportOf (an older file). No release wrote an older-form
// file in this form, and the import refuses one (Task 3.12 b9b).
func v3CfgOf(t *testing.T, fixture string) map[string]any {
	t.Helper()
	cur, _, err := store.CurrentForm(fixtureDocument(t, fixture))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(cur)
	var cfg map[string]any
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

// firstRoot is the first tab's root of cfg's first dashboard.
func firstRoot(cfg map[string]any) map[string]any {
	return dashOf(cfg)["tabs"].([]any)[0].(map[string]any)["root"].(map[string]any)
}

// cfgFirstFolder is the first folder on cfg's first tab.
func cfgFirstFolder(t *testing.T, cfg map[string]any) map[string]any {
	t.Helper()
	for _, k := range firstRoot(cfg)["children"].([]any) {
		if f := k.(map[string]any); f["kind"] == "folder" {
			return f
		}
	}
	t.Fatal("the fixture has no folder on its first tab")
	return nil
}

// An older HOPS 3 export the save's own checks refuse is refused whole (400), and nothing changes and no backup is
// kept (was TestImport_V3ShapeChecks, TestImport_VerifyFailureIs400AndWritesNothing,
// TestImport_LegacyTabBackgroundSwitchRefused, TestImport_TooDeepIsRefusedAtImport and
// TestImport_RefusesLessThanAWholeDashboard). A refusal by HOPS's own check is plain and sends the reader to
// Settings › Logs, which has the check's problem.
func TestImportTablesOldExportRefusals(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	before, backups := tablesDump(t, db), backupsMade(t, r)
	shape := map[string]func(cfg map[string]any){
		"free-layout key": func(c map[string]any) { dashOf(c)["defaultLayout"] = "free" },
		"placed folder child": func(c map[string]any) {
			f := cfgFirstFolder(t, c)
			tile := f["content"].(map[string]any)["children"].([]any)[0].(map[string]any)
			tile["placement"] = map[string]any{"x": 0, "y": 0, "w": 2, "h": 2}
		},
		"background opacity 2": func(c map[string]any) {
			dashOf(c)["background"] = map[string]any{"type": "color", "value": "#000", "opacity": 2}
		},
		"duplicate ids inside dashboard": func(c map[string]any) {
			dashOf(c)["tabs"].([]any)[0].(map[string]any)["id"] = dashOf(c)["id"]
		},
	}
	for name, mutate := range shape {
		cfg := v31CfgOf(t, "v2_basic.v31.json")
		mutate(cfg)
		if code, resp := c.importFile(v3ExportOf(t, cfg)); code != http.StatusBadRequest {
			t.Errorf("%s: %d %v, want 400", name, code, resp)
		}
	}

	// A tab background switched off by a key 3.0 dropped.
	for _, k := range []string{"perTabBackgrounds", "backgroundEnabled"} {
		cfg := v31CfgOf(t, "v2_basic.v31.json")
		d := dashOf(cfg)
		tab := d["tabs"].([]any)[0].(map[string]any)
		tab["background"] = map[string]any{"type": "image", "value": "/x.jpg", "fit": "cover"}
		if k == "perTabBackgrounds" {
			d[k] = false
		} else {
			tab[k] = false
		}
		logs := problemLog(t)
		code, resp := c.importFile(v3ExportOf(t, cfg))
		if code != http.StatusBadRequest {
			t.Errorf("%s: %d %v, want 400", k, code, resp)
		}
		refusedByTheCheck(t, k, fmt.Sprint(resp["error"]), logs, k)
	}

	// Nested deeper than HOPS draws.
	leaf := map[string]any{"kind": "tile", "id": "deep-tile", "name": "Deep", "url": "https://deep.example", "size": "medium"}
	node := leaf
	for i := configdoc.MaxNestingDepth; i >= 1; i-- {
		node = map[string]any{"kind": "folder", "id": fmt.Sprintf("deep-f%d", i), "name": "F", "size": "medium",
			"contentSize": "medium", "display": "expanded", "shape": "rounded", "showTitle": true,
			"content": map[string]any{"children": []any{node}}}
	}
	node["placement"] = map[string]any{"x": 0, "y": 0, "w": 8, "h": 8}
	deep := map[string]any{"schemaVersion": configdoc.SchemaVersion, configdoc.LayoutVersionKey: configdoc.LayoutVersion,
		"dashboards": []any{map[string]any{"id": "deep", "name": "Deep", "path": "/deep",
			"tabs": []any{map[string]any{"id": "deep-t", "name": "T",
				"root": map[string]any{"columns": configdoc.RootColumns, "children": []any{node}}}}}}}
	if code, resp := c.importFile(v3ExportOf(t, as31(t, deep))); code != http.StatusBadRequest ||
		!strings.Contains(fmt.Sprint(resp["error"]), `the dashboard "Deep": its folders are inside each other more than 12 deep`) {
		t.Errorf("a %d-deep dashboard: %d %v, want 400 naming it and saying more than 12 deep", configdoc.MaxNestingDepth+1, code, resp)
	}

	if tablesDump(t, db) != before || backupsMade(t, r) != backups {
		t.Fatal("a refused import changed something or kept its backup")
	}
}

// What the old import refused but the upgrade of the same data puts right comes in as the upgrade brings it in (phase
// 3.9 b4: an older file gives the same rows as an in-place upgrade), each listed where the upgrade lists it: a 3.x
// dashboard with no address, no or partial settings, no tabs or marked partial, and a HOPS 2 dashboard with two tiles
// of one id or no tabs, and a 3.x tile with a box of its own (was the accepted-by-the-upgrade cases of TestImport_V3ShapeChecks,
// TestImport_VerifyFailureIs400AndWritesNothing and TestImport_RefusesLessThanAWholeDashboard).
func TestImportTablesOldExportPutRightAsTheUpgradeDoes(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	settings := map[string]any{"statusChecksEnabled": nil, "statusCheckIntervalMinutes": nil, "statusCheckTimeoutSeconds": nil,
		"editIdleTimeoutMinutes": nil, "animatedFolderBackgrounds": nil}
	dash := func(id string, extra map[string]any) []byte {
		d := map[string]any{"id": id, "name": id, "path": "/" + id, "revision": 1, "settings": settings}
		for k, v := range extra {
			d[k] = v
		}
		return v3ExportOf(t, map[string]any{"schemaVersion": configdoc.SchemaVersion, "layoutVersion": configdoc.UpgradesFromLayoutVersion,
			"dashboards": []any{d}}) // 3.0's and 3.1's layout (Task 3.12 b9c)
	}
	changed := func(mutate func(cfg map[string]any)) []byte {
		cfg := v31CfgOf(t, "v2_basic.v31.json")
		cfg["dashboards"] = cfg["dashboards"].([]any)[:1]
		mutate(cfg)
		return v3ExportOf(t, cfg)
	}
	for _, tc := range []struct {
		name, says string // says: "" when the upgrade lists nothing for it
		file       []byte
	}{
		{"no address", "it had no address of its own, so it now has the address", changed(func(c map[string]any) { dashOf(c)["path"] = "" })},
		{"no settings", "", changed(func(c map[string]any) { delete(dashOf(c), "settings") })},
		{"partial settings", "", changed(func(c map[string]any) { dashOf(c)["settings"] = map[string]any{} })},
		{"no tabs", "", dash("imp1", nil)},
		{"marked partial", "had a setting saved that HOPS doesn't know", dash("imp2", map[string]any{"partial": true, "tabs": []any{}})},
		{"empty", "", dash("imp3", map[string]any{"tabs": []any{}})},
		// A tile's own box that isn't its size's square (3.1 refused one on save): the box is dropped, as the store's
		// converter drops it, and listed (the layout rules are the store's alone; Task 3.12 f1).
		{"custom tile span", "had its own width and height saved", changed(func(c map[string]any) {
			root := firstRoot(c)
			root["children"] = append(root["children"].([]any), map[string]any{"id": "cx", "kind": "tile", "name": "C",
				"placement": map[string]any{"x": 0, "y": 10, "w": 3, "h": 3}})
		})},
		{"HOPS 2, two tiles of one id", "", []byte(`{"dashboards":[{"id":"x","name":"X","path":"/x","order":0,"tabs":[{"id":"t","name":"T","order":0,
		  "groups":[{"id":"g","name":"G","order":0,"entries":[
		  {"id":"e","name":"A","url":"https://a.example","order":0},{"id":"e","name":"B","url":"https://b.example","order":1}]}]}]}]}`)},
		{"HOPS 2, no tabs", "", []byte(`{"dashboards":[{"id":"imp4","name":"Bare","path":"/bare","order":0}]}`)},
	} {
		start := len(indexNames(t, r))
		code, resp := c.importFile(tc.file)
		if code != 200 || len(indexNames(t, r)) != start+1 {
			t.Errorf("%s: %d %v, want it brought in", tc.name, code, resp)
			continue
		}
		if all := fmt.Sprint(resp["changes"], resp["changesNothingToDo"], resp["notCarried"]); tc.says != "" && !strings.Contains(all, tc.says) {
			t.Errorf("%s: the result doesn't say %q: %s", tc.name, tc.says, all)
		}
	}
	// The two tiles of one id are both there, each with its own id.
	ex := exportAllOf(t, r)
	last := fileDashboards(ex)[len(fileDashboards(ex))-2].(map[string]any)
	if b, _ := json.Marshal(last); last["name"] != "X" || !strings.Contains(string(b), `"name":"A"`) || !strings.Contains(string(b), `"name":"B"`) {
		t.Errorf("the HOPS 2 dashboard with two tiles of one id: %s", b)
	}
}

// A 3.x tile with no status check setting comes in with none, so it reads as Off; only a HOPS 2 file's are pinned (was
// TestHopsV3ImportNotPinned).
func TestImportTablesOldExportTileStatusCheckNotPinned(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	cfg := v31CfgOf(t, "v2_basic.v31.json")
	cfg["dashboards"] = cfg["dashboards"].([]any)[:1]
	dashOf(cfg)["name"] = "Unpinned"
	stripped := 0
	configdoc.Walk(cfg, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if n["kind"] == "tile" {
			delete(n, "statusCheck")
			stripped++
		}
		return true
	})
	if stripped == 0 {
		t.Fatal("the fixture has no tiles")
	}
	if code, resp := c.importFile(v3ExportOf(t, cfg)); code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	var f map[string]any
	ex := exportAllOf(t, r)
	for _, d := range fileDashboards(ex) {
		if n, _ := d.(map[string]any)["name"].(string); strings.HasPrefix(n, "Unpinned") {
			f = d.(map[string]any)
		}
	}
	if f == nil {
		t.Fatalf("Unpinned not in the export: %v", ex)
	}
	seen := 0
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if l, ok := x["link"].(map[string]any); ok {
				seen++
				if l["statusCheck"] == true {
					t.Errorf("tile %v: status check On, want Off", x["name"])
				}
			}
			for _, c := range x {
				walk(c)
			}
		case []any:
			for _, c := range x {
				walk(c)
			}
		}
	}
	walk(f)
	if seen != stripped {
		t.Errorf("imported %d tiles, want %d", seen, stripped)
	}
}

// Pictures a 3.x export carries that couldn't be added and nothing imported uses are counted in the message and each
// named once, under Nothing to do, never dropped and never named in the message; a HOPS 2 file's dashboard whose
// address is taken says where it went (was TestImport_AssetFailureIsSurfaced, TestImport_ReportsRenamesAndUnrestoredImages
// and TestExportImport_BundledPicturesAreNotFailedAssets).
func TestImportTablesUnusedPicturesThatCouldntBeAdded(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	cfg := v31CfgOf(t, "v2_basic.v31.json")
	cfg["assets"] = map[string]any{
		"/icons/broken.png":    map[string]any{"contentType": "image/png", "data": "!!!not base64!!!"},
		"/icons/empty.png":     map[string]any{"contentType": "image/png"},
		"/presets/gone.jpg":    map[string]any{"contentType": "image/jpeg", "data": "AAAA"},
		"/backgrounds/bad.png": map[string]any{"contentType": "image/png", "data": "!!!not base64!!!"},
	}
	code, resp := c.importFile(v3ExportOf(t, cfg))
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	unused := stringsOf(resp["notCarriedNothingToDo"])
	msg, _ := resp["message"].(string)
	joined := strings.Join(unused, " | ")
	for _, name := range []string{"broken.png", "empty.png", "gone.jpg", "bad.png"} {
		if strings.Count(joined, name) != 1 || strings.Contains(msg, name) {
			t.Errorf("%q isn't named once under Nothing to do: %q / message %q", name, unused, msg)
		}
	}
	if strings.Contains(fmt.Sprint(resp["notCarried"]), ".png") {
		t.Errorf("unused pictures under Check these: %v", resp["notCarried"])
	}
	if !strings.Contains(joined, "wasn't brought in, because nothing you imported uses it. Nothing to do.") ||
		!strings.Contains(msg, "need nothing from you; each is listed below, under Nothing to do") {
		t.Errorf("the unused pictures aren't counted and said under Nothing to do: %q / %q", unused, msg)
	}

	// A HOPS 2 dashboard at an address already taken, with a picture named in a way HOPS can't use.
	v2 := map[string]any{
		"dashboards": []any{map[string]any{
			"id": "syn", "name": "Synthetic", "path": "/d1",
			"tabs": []any{map[string]any{"id": "syn-t", "name": "Main", "order": 0,
				"groups": []any{map[string]any{"id": "grp1", "name": "G", "width": "half", "collapsed": true, "displayStyle": "folder",
					"entries": []any{map[string]any{"id": "ent1", "name": "A", "url": "http://a.invalid"}}}}}},
		}},
		"assets": map[string]any{"/weird/x.png": map[string]any{"contentType": "image/png", "data": "AAAA"}},
	}
	b, _ := json.Marshal(v2)
	code, resp = c.importFile(b)
	if code != 200 {
		t.Fatalf("HOPS 2 import: %d %v", code, resp)
	}
	msg, _ = resp["message"].(string)
	if !strings.Contains(msg, ", because ") || !strings.Contains(msg, " is already taken by your dashboard \"Home\"; its name has the same number)") || strings.Contains(msg, "internal names") {
		t.Errorf("the new address isn't said: %q", msg)
	}
	if u := stringsOf(resp["notCarriedNothingToDo"]); len(u) != 1 || !strings.Contains(u[0], "x.png") {
		t.Errorf("the unusable picture isn't listed under Nothing to do: %q (message %q)", u, msg)
	}
}

// Each other app's sample file comes in with its notes in the result, counted in the message, Homer's Font Awesome
// icons counted, Heimdall's key never kept, and no setting HOPS doesn't know listed (was TestImport_OtherDashboardSamples
// and converters' TestConvertedFilesHaveNoUnknownFields).
func TestImportTablesOtherAppSamples(t *testing.T) {
	cases := map[string]string{
		"homer-upstream.yml":                  "tags",
		"homer-homelab.yml":                   "Font Awesome Pro or unknown icon",
		"dashy-upstream.yml":                  "display settings",
		"dashy-homelab.yml":                   "new tab",
		"heimdall-export.json":                "home dashboard",
		"heimdall/heimdall-2.8.4-export.json": "home dashboard",
		"heimdall/heimdall-2.8.4-app.sqlite":  "uploaded to Heimdall",
		"heimdall/heimdall-2.4.15-app.sqlite": "uploaded to Heimdall",
	}
	for f, want := range cases {
		data, err := os.ReadFile("../converters/testdata/" + f)
		if err != nil {
			t.Fatal(err)
		}
		r, h, db := tablesInstall(t, "v2_basic.v31.json")
		c := newClient(t, h)
		start := len(indexNames(t, r))
		code, resp := c.importFile(data)
		if code != 200 {
			t.Fatalf("%s: %d %v", f, code, resp)
		}
		msg := resp["message"].(string)
		if joined := fmt.Sprint(resp["notCarried"], resp["notCarriedNothingToDo"]); !strings.Contains(joined, want) {
			t.Errorf("%s: the result lacks %q: %s", f, want, joined)
		}
		if !strings.Contains(msg, "of the file couldn't come across as") {
			t.Errorf("%s: the message doesn't count them: %v", f, msg)
		}
		if strings.Contains(msg, "The import also brought in 1 Font Awesome icon ") &&
			!strings.Contains(msg, "1 Font Awesome icon (built into HOPS: it shows with no internet)") {
			t.Errorf("%s: one icon not said as one: %v", f, msg)
		}
		if strings.HasPrefix(f, "homer") && !strings.Contains(msg, "Font Awesome icons (built into HOPS") {
			t.Errorf("%s: the message doesn't count the Font Awesome icons: %v", f, msg)
		}
		if len(indexNames(t, r)) != start+1 {
			t.Errorf("%s: no dashboard came in", f)
		}
		if counts, _ := resp["counts"].(map[string]any); counts == nil {
			t.Errorf("%s: no counts: %v", f, resp)
		}
		if strings.Contains(tablesDump(t, db)+fmt.Sprint(resp), "dummy-key-123") {
			t.Errorf("%s: the Heimdall API key came across", f)
		}
		// The converters build HOPS's own form, so nothing foreign comes across to be listed as a setting HOPS doesn't
		// know.
		if strings.Contains(fmt.Sprint(resp), "saved that HOPS doesn't know") {
			t.Errorf("%s: a setting HOPS doesn't know came across: %v", f, resp)
		}
	}
}

// A dashboard brought in at another address says where, in brackets right after its one quoted name, and why: its
// own address, its name, or both already taken (the clash rule takes the next free name and address together), or a
// HOPS page's address (was TestImportNewAddressIsInBracketsAfterTheOneName, review 3.6c list r10, R10-1).
func TestImportTablesNewAddressIsInBracketsAfterTheOneName(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	check := func(name, got, want string) {
		t.Helper()
		if !strings.HasPrefix(got, want) || (len(got) > len(want) && got[len(want)] != ' ') {
			t.Errorf("%s:\n got %q\nwant %q", name, got, want)
		}
	}
	own := exportOf(t, r, "d1")
	check("HOPS 3, with the dialog's choices", importWith(t, c, own)["message"].(string),
		`From a HOPS 3.2.0 export: kept both, the new one is "Home (2)" (at /d1-2, because /d1 is already taken by your dashboard "Home").`)
	_, res := c.importFile(own)
	check("HOPS 3, without choices", res["message"].(string),
		`From a HOPS 3.2.0 export: added 1 dashboard, "Home (3)" (at /d1-3, because you already have a dashboard called "Home" at /d1).`)

	solo := v2File(v2Dash("solo", "Solo", "/solo"))
	check("HOPS 2, with the dialog's choices", importWith(t, c, solo)["message"].(string), `From a HOPS 2 export: added 1 dashboard, "Solo".`)
	_, res = c.importFile(solo)
	check("HOPS 2, without choices", res["message"].(string),
		`From a HOPS 2 export: added 1 dashboard, "Solo (2)" (at /solo-2, because you already have a dashboard called "Solo" at /solo).`)
	check("HOPS 2, with the dialog's choices, its address taken",
		importWith(t, c, v2File(v2Dash("solo2", "Solo two", "/solo")))["message"].(string),
		`From a HOPS 2 export: added 1 dashboard, "Solo two (3)" (at /solo-3, because /solo is already taken by your dashboard "Solo"; its name has the same number).`)
	_, res = c.importFile(v2File(v2Dash("solo3", "Solo", "/elsewhere")))
	check("HOPS 2, its name taken", res["message"].(string),
		`From a HOPS 2 export: added 1 dashboard, "Solo (3)" (at /elsewhere-3, because you already have a dashboard called "Solo"; its address has the same number).`)
	_, res = c.importFile(v2File(v2Dash("h2", "House", "/d1"), v2Dash("w", "Work", "/work")))
	check("HOPS 2, two dashboards, one address taken", res["message"].(string),
		`From a HOPS 2 export: added 2 dashboards, "House (4)" (at /d1-4, because /d1 is already taken by your dashboard "Home"; its name has the same number), "Work".`)
	_, res = c.importFile(v2File(v2Dash("s", "Settings", "/settings")))
	check("HOPS 2, a HOPS page's address", res["message"].(string),
		`From a HOPS 2 export: added 1 dashboard, "Settings (2)" (at /settings-2, because /settings is one of HOPS's own pages; its name has the same number).`)
}

// The preview says where a dashboard whose address is taken goes, and by what (one of yours, or a HOPS page), and the
// import puts it there (was TestImportPreviewSaysWhereATakenAddressGoes).
func TestImportTablesPreviewSaysWhereATakenAddressGoes(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	file := v2File(v2Dash("x1", "Fresh name", "/d1"), v2Dash("x2", "Settings page", "/settings"))
	code, prev := c.importFileWith(file, map[string]string{"preview": "true"})
	if code != 200 {
		t.Fatalf("preview: %d %v", code, prev)
	}
	rows := prev["dashboards"].([]any)
	r0, r1 := rows[0].(map[string]any), rows[1].(map[string]any)
	// What it will be called and where, and why: the clash rule moves the name with the address.
	if r0["addsAs"] != `/d1 is already taken by your dashboard "Home", so it will be "Fresh name (2)" at /d1-2.` {
		t.Errorf("taken address: %v", r0)
	}
	if r1["addsAs"] != `/settings is one of HOPS's own pages, so it will be "Settings page (2)" at /settings-2.` {
		t.Errorf("HOPS page address: %v", r1)
	}
	code, res := c.importFileWith(file, map[string]string{"choices": `["add","add"]`, "targets": `["",""]`})
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	got := map[string]bool{}
	for _, d := range fileDashboards(exportAllOf(t, r)) {
		got[fmt.Sprint(d.(map[string]any)["name"])+" at "+fmt.Sprint(d.(map[string]any)["path"])] = true
	}
	for _, want := range []string{"Fresh name (2) at /d1-2", "Settings page (2) at /settings-2"} {
		if !got[want] {
			t.Errorf("the preview said %q, the import put it elsewhere: %v", want, got)
		}
	}
	if got["/settings"] {
		t.Error("a dashboard was put at a HOPS page's address")
	}
}

// Phase 3.9 b12o (found porting import_unknown_fields): a 3.x file the conversion refuses (here two dashboards sharing
// their tabs', folders' and tiles' ids) is refused by the preview in the import's words, as the import refuses it;
// never in the upgrade's ("The upgrade stopped …"): the reader is importing a file.
func TestImportPreviewRefusesAFileTheConversionRefusesInTheImportsWords(t *testing.T) {
	file := tablesV3FileOf(t, func(cfg, _ map[string]interface{}) {
		dashes := cfg["dashboards"].([]interface{})
		b, _ := json.Marshal(dashes[0])
		var twin map[string]interface{}
		_ = json.Unmarshal(b, &twin)
		twin["id"], twin["name"], twin["path"] = "d-twin", "Twin", "/twin"
		cfg["dashboards"] = append(dashes, twin)
	})
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	code, res := c.importFile(file)
	imp, _ := res["error"].(string)
	t.Logf("IMPORT refusal (the conversion refuses the file): %s", imp)
	if code != http.StatusBadRequest || !strings.HasPrefix(imp, "Couldn't import the file, nothing was changed: ") {
		t.Fatalf("import: %d %v", code, res)
	}
	code, res = c.importFileWith(file, map[string]string{"preview": "true"})
	prev, _ := res["error"].(string)
	t.Logf("IMPORT preview refusal (the conversion refuses the file): %s", prev)
	if code != http.StatusBadRequest || prev != imp {
		t.Errorf("preview: %d %q\nwant the import's %q", code, prev, imp)
	}
}

// Wording round W6: a HOPS 2 group whose text colour HOPS 2 never offered (a colour code, written into the file by
// hand) is the file's fault, never "a fault in HOPS": the refusal names the folder, its tab and dashboard, says why
// without the code (R4) and what to do; nothing changes and no backup is kept; Settings › Logs keeps the value.
func TestImportRefusesAHOPS2TextColourItNeverOfferedInTheFilesWords(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	before, backups := tablesDump(t, db), backupsMade(t, r)
	d := v2Dash("hx", "V2 home", "/v2-home")
	d["tabs"].([]interface{})[0].(map[string]interface{})["groups"].([]interface{})[1].(map[string]interface{})["textColor"] = "#fde68a"
	code, res := c.importFile(v2File(d))
	want := `Couldn't import the file, nothing was changed: the folder "Tools" on the "Main" tab of the dashboard "V2 home": ` +
		`its text colour isn't one HOPS 2 offered (Auto, Light or Dark), so HOPS can't tell how to show it. To import it: ` +
		`in the HOPS the file came from, choose Auto, Light or Dark as that folder's text colour, export the dashboards ` +
		`again, and import that file. Settings › Logs has the technical reason, until HOPS next restarts.`
	if code != http.StatusBadRequest || res["error"] != want {
		t.Fatalf("%d %q\nwant %q", code, res["error"], want)
	}
	if strings.Contains(fmt.Sprint(res), "fde68a") || strings.Contains(fmt.Sprint(res), "fault in HOPS") {
		t.Errorf("the refusal shows the colour's code or blames HOPS: %v", res)
	}
	if tablesDump(t, db) != before || backupsMade(t, r) != backups {
		t.Error("the refused import changed something or kept a backup")
	}
}
