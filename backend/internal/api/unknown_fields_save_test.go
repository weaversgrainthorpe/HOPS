package api

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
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
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	d := v3Body(t, c, "d1")
	tile := firstTile(t, d)
	tile["name"] = "Plex"
	tile["mystery"] = 1
	before := storedRaw(db)
	backups := backupCount(t, c)
	code, resp := v3Put(c, "d1", d, d["revision"])
	msg, _ := resp["error"].(string)
	if code != 400 || !strings.Contains(msg, `tile "Plex"`) || !strings.Contains(msg, "mystery") ||
		!strings.HasPrefix(msg, "Not saved: HOPS doesn't recognise these fields: ") || !strings.HasSuffix(msg, ". Remove them and save again.") {
		t.Fatalf("got %d %v", code, resp)
	}
	if storedRaw(db) != before {
		t.Error("a refused save changed the stored document")
	}
	if n := backupCount(t, c); n != backups {
		t.Errorf("refused save took %d backups", n-backups)
	}
}

func TestPutDashboard_RefusesSeveralAndCapsList(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	d := v3Body(t, c, "d1")
	tile := firstTile(t, d)
	for i := 0; i < 13; i++ {
		tile[fmt.Sprintf("extra%02d", i)] = i
	}
	code, resp := v3Put(c, "d1", d, d["revision"])
	msg, _ := resp["error"].(string)
	if code != 400 || !strings.Contains(msg, "extra00") || !strings.Contains(msg, "extra09") ||
		strings.Contains(msg, "extra10") || !strings.Contains(msg, " and 3 more. Remove them") {
		t.Fatalf("got %d %v", code, resp)
	}
}

func TestPutDashboard_TransientKeysNeverTrigger(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	d := v3Body(t, c, "d1")
	d["notices"] = []any{"x"}
	d["layout"] = map[string]any{"a": 1}
	d["display"] = map[string]any{"b": 1}
	d["signedOutButtons"] = true
	d["dateStyle"] = "us"
	if code, resp := v3Put(c, "d1", d, d["revision"]); code != 200 {
		t.Fatalf("got %d %v", code, resp)
	}
}

func TestPutDashboard_StoredUnknownDoesNotBlock(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	doc := storedDoc(t, db)
	storedDashboards(doc)["d1"]["foo"] = "kept"
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	d := v3Body(t, c, "d1")
	if d["foo"] != "kept" {
		t.Fatalf("GET lost foo: %v", d["foo"])
	}
	d["name"] = "Renamed"
	if code, resp := v3Put(c, "d1", d, d["revision"]); code != 200 {
		t.Fatalf("got %d %v", code, resp)
	}
	if got := storedDashboards(storedDoc(t, db))["d1"]; got["foo"] != "kept" || got["name"] != "Renamed" {
		t.Errorf("stored = foo %v name %v", got["foo"], got["name"])
	}
}

// The UI echoes the dashboard it was given: that never trips the refusal.
func TestPutDashboard_UIPayloadRoundTrips(t *testing.T) {
	for _, f := range []string{"v3_full_fields.json", "real_sample.json"} {
		t.Run(f, func(t *testing.T) {
			router, _ := setupTestRouter(t)
			c := newClient(t, router)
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
			if code, resp := c.importFile(raw); code != 200 {
				t.Fatalf("import: %d %v", code, resp)
			}
			ds := getView(t, c)["dashboards"].([]interface{})
			if len(ds) == 0 {
				t.Fatal("no dashboards after import")
			}
			for _, x := range ds {
				d := x.(map[string]interface{})
				b, _ := json.Marshal(d)
				var cp map[string]interface{}
				_ = json.Unmarshal(b, &cp)
				if code, resp := v3Put(c, fmt.Sprint(cp["id"]), cp, cp["revision"]); code != 200 {
					t.Fatalf("PUT %v unchanged: %d %v", cp["id"], code, resp)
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
	code, resp := v3Put(c, "d1", d, d["revision"])
	if msg, _ := resp["error"].(string); code != 400 || !strings.Contains(msg, "settings.nonsense") {
		t.Fatalf("got %d %v", code, resp)
	}
}

// Ruling 3: a copy clones what is stored, unknown fields included; it is not
// client input and is not refused.
func TestTransfer_CopyOfNodeWithStoredUnknownStillWorks(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addD2(t, db)
	doc := storedDoc(t, db)
	for _, n := range findNode(storedDashboards(doc)["d1"], "e1") {
		n["legacyThing"] = 1
	}
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	tabID := v3Body(t, c, "d2")["tabs"].([]interface{})[0].(map[string]interface{})["id"].(string)
	code, resp := c.do("POST", "/api/dashboards/transfer", transferBody(map[string]interface{}{"target": map[string]interface{}{"tabId": tabID}}))
	if code != 200 {
		t.Fatalf("copy: %d %v", code, resp)
	}
}

func TestImport_UnknownFieldsStillListedAndImported(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	var env map[string]interface{}
	if err := json.Unmarshal(c.export("?scope=dashboards"), &env); err != nil {
		t.Fatal(err)
	}
	fileDash(t, env, "First")["mood"] = "sunny"
	file, _ := json.Marshal(env)
	code, resp := choose(t, c, file, "keep")
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	if l := stringsOf(resp["unknownFields"]); len(l) != 1 || !strings.Contains(l[0], "mood") {
		t.Errorf("unknownFields = %q", l)
	}
}
