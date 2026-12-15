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

// firstTile returns the first tile of dashboard body d (a GET payload).
func firstTile(t *testing.T, d map[string]interface{}) map[string]interface{} {
	t.Helper()
	var found map[string]interface{}
	configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if n["kind"] == "tile" {
			found = n
			return false
		}
		return true
	})
	if found == nil {
		t.Fatal("no tile in dashboard")
	}
	return found
}

func TestPutDashboard_RefusesUnknownFieldNamingIt(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	d := v3BodyOldForB5e(t, c, "d1")
	tile := firstTile(t, d)
	tile["name"] = "Plex"
	tile["mystery"] = 1
	before := storedRawOldForB5e(db)
	code, resp := v3PutOldForB5e(c, "d1", d, d["revision"])
	msg, _ := resp["error"].(string)
	if code != 400 || !strings.Contains(msg, `tile "Plex"`) || !strings.Contains(msg, "mystery") ||
		!strings.HasPrefix(msg, "Not saved: HOPS doesn't recognise these fields: ") || !strings.HasSuffix(msg, ". Remove them and save again.") {
		t.Fatalf("got %d %v", code, resp)
	}
	if storedRawOldForB5e(db) != before {
		t.Error("a refused save changed the stored document")
	}
}

func TestPutDashboard_RefusesSeveralAndCapsList(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	d := v3BodyOldForB5e(t, c, "d1")
	tile := firstTile(t, d)
	for i := 0; i < 13; i++ {
		tile[fmt.Sprintf("extra%02d", i)] = i
	}
	code, resp := v3PutOldForB5e(c, "d1", d, d["revision"])
	msg, _ := resp["error"].(string)
	if code != 400 || !strings.Contains(msg, "extra00") || !strings.Contains(msg, "extra09") ||
		strings.Contains(msg, "extra10") || !strings.Contains(msg, " and 3 more. Remove them") {
		t.Fatalf("got %d %v", code, resp)
	}
}

func TestPutDashboard_TransientKeysNeverTrigger(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	d := v3BodyOldForB5e(t, c, "d1")
	d["notices"] = []any{"x"}
	d["layout"] = map[string]any{"a": 1}
	d["display"] = map[string]any{"b": 1}
	d["signedOutButtons"] = true
	d["dateStyle"] = "us"
	if code, resp := v3PutOldForB5e(c, "d1", d, d["revision"]); code != 200 {
		t.Fatalf("got %d %v", code, resp)
	}
}

func TestPutDashboard_StoredUnknownDoesNotBlock(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	doc := storedDocOldForB5e(t, db)
	storedDashboards(doc)["d1"]["foo"] = "kept"
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	d := v3BodyOldForB5e(t, c, "d1")
	if d["foo"] != "kept" {
		t.Fatalf("GET lost foo: %v", d["foo"])
	}
	d["name"] = "Renamed"
	if code, resp := v3PutOldForB5e(c, "d1", d, d["revision"]); code != 200 {
		t.Fatalf("got %d %v", code, resp)
	}
	if got := storedDashboards(storedDocOldForB5e(t, db))["d1"]; got["foo"] != "kept" || got["name"] != "Renamed" {
		t.Errorf("stored = foo %v name %v", got["foo"], got["name"])
	}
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
			if f == "v3_full_fields.json" { // a bare v3 config: wrap it as an export
				var cfg map[string]any
				if err := json.Unmarshal(raw, &cfg); err != nil {
					t.Fatal(err)
				}
				cfg["layoutVersion"] = configdoc.LayoutVersion
				raw = v3ExportOf(t, cfg)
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
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	d := v3BodyOldForB5e(t, c, "d1")
	d["settings"] = map[string]any{"nonsense": true}
	code, resp := v3PutOldForB5e(c, "d1", d, d["revision"])
	if msg, _ := resp["error"].(string); code != 400 || !strings.Contains(msg, `"nonsense" (the dashboard, its settings)`) {
		t.Fatalf("got %d %v", code, resp)
	}
}

// On the tables (phase 3.9 b12w): a setting HOPS doesn't know on a dashboard of an older HOPS 3 export is listed, by
// the preview and the result, in the reader's words (the setting's own key left to the log), and isn't kept (b4/b8b:
// the upgrade's rows); the dashboard still comes in. The fixture's dashboard has 2 such settings already; "mood" makes 3.
func TestImport_UnknownFieldsStillListedAndImported(t *testing.T) {
	r, router, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	cfg := v3CfgOf(t, "v2_basic.v31.json")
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
