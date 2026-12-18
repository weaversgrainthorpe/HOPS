package api

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// On the tables: the unknown field is refused naming it and the tile, with nothing changed.
func TestPutDashboard_RefusesUnknownFieldNamingIt(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	d := v3Body(t, c, "d1")
	tile := itemByID(d, "e1")
	tile["name"] = "Plex"
	tile["mystery"] = 1
	before := tablesDump(t, db)
	code, resp := v3Put(c, "d1", d, d["revision"])
	const want = `Not saved: this page sent a setting HOPS doesn't know ("mystery") on the tile "Plex" in the folder "Group" on the "Tab" tab; reload ` +
		`the page, then make your change again.`
	if code != 400 || resp["error"] != want {
		t.Fatalf("got %d %v, want 400 %q", code, resp, want)
	}
	assertNothingChanged(t, db, before, "a save with an unknown field")
}

// The UI echoes the dashboard it was given: that never trips the refusal. On the tables (phase 3.9 b12y): each
// dashboard a file brought in, read as the editor reads it and sent back unchanged, saves.
func TestPutDashboard_UIPayloadRoundTrips(t *testing.T) {
	for _, f := range []string{"v3_full_fields.json", "real_sample.json"} {
		t.Run(f, func(t *testing.T) {
			r, router, _ := tablesInstall(t, "v2_basic.v31.json")
			c := newClient(t, router)
			session, csrf := loginTestUserWithCSRF(t, router)
			raw, err := os.ReadFile("../configdoc/testdata/" + f)
			if err != nil {
				t.Fatal(err)
			}
			if f == "v3_full_fields.json" { // a document in this HOPS's layout: this HOPS's own export of it (Task 3.12 b9c)
				var cfg map[string]any
				if err := json.Unmarshal(raw, &cfg); err != nil {
					t.Fatal(err)
				}
				cfg["layoutVersion"] = configdoc.LayoutVersion
				raw = fileBytes(t, ownFileOf(t, cfg))
			}
			before := indexNames(t, r)
			if code, resp := c.importFile(raw); code != 200 {
				t.Fatalf("import: %d %v", code, resp)
			}
			index, err := store.Index(t.Context(), r.storeDB)
			if err != nil {
				t.Fatal(err)
			}
			if len(index) <= len(before) {
				t.Fatalf("no dashboards added by the import: %v", indexNames(t, r))
			}
			for _, e := range index {
				d := wireOf(t, router, session, e.ID)
				if code, resp := send(t, router, http.MethodPut, "/api/dashboards/"+e.ID, saveBody(d, d["revision"]), session, csrf); code != 200 {
					t.Fatalf("PUT %v unchanged: %d %v", e.ID, code, resp)
				}
			}
		})
	}
}

func TestPutDashboard_UnknownSettingsKeyRefused(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	d := v3Body(t, c, "d1")
	d["settings"] = map[string]any{"nonsense": true}
	before := tablesDump(t, db)
	code, resp := v3Put(c, "d1", d, d["revision"])
	const want = `Not saved: this page sent a setting HOPS doesn't know ("nonsense") on the dashboard; reload the page, then ` +
		`make your change again.`
	if code != 400 || resp["error"] != want {
		t.Fatalf("got %d %v, want 400 %q", code, resp, want)
	}
	assertNothingChanged(t, db, before, "a save with an unknown setting")
}

// On the tables (phase 3.9 b12w): a setting HOPS doesn't know on a dashboard of an older HOPS 3 export is listed, by
// the preview and the result, in the reader's words (the setting's own key left to the log), and isn't kept (b4/b8b:
// the upgrade's rows); the dashboard still comes in. The fixture's dashboard has 2 such settings already; "mood" makes 3.
func TestImport_UnknownFieldsStillListedAndImported(t *testing.T) {
	r, router, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	cfg := v31CfgOf(t, "v2_basic.v31.json") // an older HOPS 3 export (3.1's; Task 3.12 b9c)
	dashboardLine := func(lines []string) string {
		for _, l := range lines {
			if strings.Contains(l, "the dashboard ") && strings.Contains(l, "HOPS doesn't know") {
				return l
			}
		}
		return ""
	}
	_, base := c.importFileWith(v3ExportOf(t, cfg), map[string]string{"preview": "true"})
	if l := dashboardLine(stringsOf(base["notCarried"])); !strings.Contains(l, "the dashboard has 2 settings saved") {
		t.Fatalf("without mood, preview's dashboard line = %q", l)
	}
	dashOf(cfg)["mood"] = "sunny"
	file := v3ExportOf(t, cfg)
	_, pre := c.importFileWith(file, map[string]string{"preview": "true"})
	if l := dashboardLine(stringsOf(pre["notCarried"])); l != `Dashboard "Home": the dashboard has 3 settings saved that HOPS doesn't know, which nothing shows, so they won't be kept. Nothing you see will change. Nothing to do.` {
		t.Errorf("preview's dashboard line = %q", l)
	}
	before := len(fileDashboards(exportAllOf(t, r)))
	code, resp := chooseTables(t, c, file, "keep")
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	if l := dashboardLine(stringsOf(resp["changesNothingToDo"])); l != `Dashboard "Home (2)": the dashboard had 3 settings saved that HOPS doesn't know, which nothing showed, so they weren't kept. Nothing you see has changed. Nothing to do.` {
		t.Errorf("result's dashboard line = %q", l)
	}
	if after := len(fileDashboards(exportAllOf(t, r))); after != before+1 {
		t.Errorf("dashboards %d -> %d, want the file's kept as well", before, after)
	}
}
