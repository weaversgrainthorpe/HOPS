package api

import (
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

func firstFolder(d map[string]interface{}) map[string]interface{} {
	for _, k := range rootOf(d)["children"].([]interface{}) {
		if m := k.(map[string]interface{}); m["kind"] == "folder" {
			return m
		}
	}
	return nil
}

func TestPut_RefusesUnknownShapeOrTabPosition(t *testing.T) {
	for _, tc := range badShapeCases {
		t.Run(tc.name, func(t *testing.T) {
			router, db := setupOldHarnessForB5e(t)
			c := newClient(t, router)
			seedOldForB5e(t, db)
			d := v3BodyOldForB5e(t, c, "d1")
			tc.set(firstFolder(d))
			before := storedRawOldForB5e(db)
			logs := problemLog(t)
			code, resp := v3PutOldForB5e(c, "d1", d, 1)
			if code != 400 {
				t.Fatalf("code %d %v, want 400", code, resp)
			}
			refusedByTheCheck(t, tc.name, apiErrorText(resp), logs, tc.field)
			if storedRawOldForB5e(db) != before {
				t.Error("a refused save changed the stored document")
			}
		})
	}
	// Every listed shape and tab position saves.
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	rev := 1
	for _, s := range configdoc.FolderShapes {
		for _, p := range configdoc.FolderTabPositions {
			d := v3BodyOldForB5e(t, c, "d1")
			f := firstFolder(d)
			f["shape"], f["tabPosition"] = s, p
			if code, resp := v3PutOldForB5e(c, "d1", d, rev); code != 200 {
				t.Fatalf("shape %s tabPosition %s: %d %v", s, p, code, resp)
			}
			rev++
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
			cfg := v3CfgOf(t, "v2_basic.v31.json")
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
