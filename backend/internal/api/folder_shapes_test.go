package api

import (
	"fmt"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Folder shapes: an unknown shape or tabPosition is refused on PUT, transfer and import with a clear message, nothing stored;
// Discovery promote creates Flat folders; Homer, Dashy and Heimdall imports
// come out Rounded.

// badShapeCases mutate one folder: each must be refused naming the field.
var badShapeCases = []struct {
	name, field string
	set         func(f map[string]interface{})
}{
	{"retired folder-tab", "shape", func(f map[string]interface{}) { f["shape"] = "folder-tab" }},
	{"unknown shape", "shape", func(f map[string]interface{}) { f["shape"] = "star" }},
	{"markup as shape", "shape", func(f map[string]interface{}) { f["shape"] = "<svg onload=alert(1)>" }},
	{"US spelling", "tabPosition", func(f map[string]interface{}) { f["shape"] = "folder-flat"; f["tabPosition"] = "center" }},
	{"number tabPosition", "tabPosition", func(f map[string]interface{}) { f["tabPosition"] = 1 }},
}

// On the tables a shape or tab position HOPS doesn't know is refused naming the folder and its tab; one that isn't
// text is a page HOPS can't read. Nothing is stored either way.
func TestPut_RefusesUnknownShapeOrTabPosition(t *testing.T) {
	const unreadable = "Not saved: HOPS couldn't read what this page sent; reload the page and try again."
	const lead = `Couldn't save the dashboard, nothing was changed: the folder "Group" on the "Tab" tab: `
	onTables := map[string]struct{ want, logMsg, logHas string }{
		"retired folder-tab": {lead + "its shape isn't one HOPS knows; choose another.", "a dashboard change was refused", "folders.shape"},
		"unknown shape":      {lead + "its shape isn't one HOPS knows; choose another.", "a dashboard change was refused", "folders.shape"},
		"markup as shape":    {lead + "its shape isn't one HOPS knows; choose another.", "a dashboard change was refused", "folders.shape"},
		"US spelling":        {lead + "its tab position isn't one HOPS knows; choose another.", "a dashboard change was refused", "folders.tab_position"},
		"number tabPosition": {unreadable, "dashboard save: unreadable dashboard", "tabPosition"},
	}
	for _, tc := range badShapeCases {
		t.Run(tc.name, func(t *testing.T) {
			w, ok := onTables[tc.name]
			if !ok {
				t.Fatalf("no answer on the tables written for %q", tc.name)
			}
			router, db := setupTestRouter(t)
			c := newClient(t, router)
			seed(t, db)
			d := v3Body(t, c, "d1")
			tc.set(wireFolderOf(t, d))
			before := tablesDump(t, db)
			logs := problemLog(t)
			code, resp := v3Put(c, "d1", d, d["revision"])
			refusedOnTables(t, tc.name, code, resp, logs, "d1", w.want, w.logMsg, w.logHas)
			assertNothingChanged(t, db, before, tc.name)
		})
	}
	// Every listed shape and tab position saves, and is read back.
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	for _, s := range configdoc.FolderShapes {
		for _, p := range configdoc.FolderTabPositions {
			d := v3Body(t, c, "d1")
			f := wireFolderOf(t, d)
			f["shape"], f["tabPosition"] = s, p
			code, resp := v3Put(c, "d1", d, d["revision"])
			if code != 200 {
				t.Fatalf("shape %s tabPosition %s: %d %v", s, p, code, resp)
			}
			got := wireFolderOf(t, v3Body(t, c, "d1"))
			if got["shape"] != s {
				t.Errorf("shape %s read back as %v", s, got["shape"])
			}
			// A shape with no tab has no tab position: left out and said (decision 4), never quietly.
			if got["tabPosition"] != p {
				if got["tabPosition"] != nil || !strings.Contains(fmt.Sprint(resp["dropped"]), "tab position") {
					t.Errorf("shape %s tabPosition %s read back as %v, answer %v", s, p, got["tabPosition"], resp)
				}
			}
		}
	}
}

// apiErrorText is the error text of a 400 body (error or detail).
func apiErrorText(resp map[string]interface{}) string {
	s, _ := resp["error"].(string)
	d, _ := resp["detail"].(string)
	return s + " " + d
}

// On the tables (phase 3.9 b12v): an older HOPS 3 export; nothing changed and no backup kept.
func TestImport_RefusesUnknownShapeOrTabPosition(t *testing.T) {
	for _, tc := range badShapeCases {
		t.Run(tc.name, func(t *testing.T) {
			r, router, db := tablesInstall(t, "v2_basic.v31.json")
			c := newClient(t, router)
			cfg := v31CfgOf(t, "v2_basic.v31.json") // 3.1's (Task 3.12 b9c)
			tc.set(cfgFirstFolder(t, cfg))
			before, backups := tablesDump(t, db), backupsMade(t, r)
			logs := problemLog(t)
			code, resp := c.importFile(v3ExportOf(t, cfg))
			if code != 400 {
				t.Fatalf("code %d %v, want 400", code, resp)
			}
			refusedByTheCheck(t, tc.name, apiErrorText(resp), logs, tc.field)
			if tablesDump(t, db) != before || backupsMade(t, r) != backups {
				t.Error("a refused import changed the stored dashboards or kept a backup")
			}
		})
	}
}

// Homer, Dashy and Heimdall imports are converted folders: Rounded.
func TestImport_OtherDashboardsAreRounded(t *testing.T) {
	sources := map[string][]byte{
		"Homer":    []byte("title: H\nservices:\n  - name: Media\n    items:\n      - name: Plex\n        url: https://plex\n"),
		"Dashy":    []byte("pageInfo:\n  title: D\nsections:\n  - name: Tools\n    items:\n      - title: Grafana\n        url: https://grafana\n"),
		"Heimdall": []byte(`[{"title":"Plex","url":"http://plex"}]`),
	}
	// On the tables (phase 3.9 b12v): the imported dashboard read back from an export of this HOPS.
	for name, data := range sources {
		t.Run(name, func(t *testing.T) {
			_, router, _ := tablesInstall(t, "v2_basic.v31.json")
			c := newClient(t, router)
			had := len(exportedDashboards(t, c))
			if code, resp := c.importFile(data); code != 200 {
				t.Fatalf("import: %d %v", code, resp)
			}
			ds := exportedDashboards(t, c)
			if len(ds) <= had {
				t.Fatalf("no dashboard came in")
			}
			folders, _ := wireFolders(ds[len(ds)-1])
			for _, f := range folders {
				if f["shape"] != "rounded" {
					t.Errorf("folder %v shape %v, want rounded", f["name"], f["shape"])
				}
			}
			if len(folders) == 0 {
				t.Fatal("no folders imported")
			}
		})
	}
}
