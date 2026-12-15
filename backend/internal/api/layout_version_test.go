package api

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// One layoutVersion marks the stored layout form. Every write
// that carries placements must carry the current one (a 409 otherwise); GET
// and every export carry it; an import of a v3 export at another version is
// refused naming both versions. v2, Homer, Dashy and Heimdall imports go
// through the v2→v3 converter and come out in the current form.

// assertCurrentDashboard checks d is in the current layout form: it verifies, and
// every folder child is placement-free in an ordered list.
func assertCurrentDashboard(t *testing.T, d configdoc.Obj) {
	t.Helper()
	if err := configdoc.VerifyDashboard(d); err != nil {
		t.Fatalf("dashboard %v is not in the current layout form: %v", d["id"], err)
	}
	for _, k := range []string{"defaultLayout"} {
		if _, has := d[k]; has {
			t.Errorf("dashboard %v has %q", d["id"], k)
		}
	}
	configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, _ configdoc.Obj, path []configdoc.Obj, n configdoc.Obj) bool {
		if _, placed := n["placement"]; placed == (len(path) > 0) {
			t.Errorf("node %v at depth %d: placement present=%v", n["id"], len(path), placed)
		}
		if n["kind"] == "folder" && (n["size"] == nil || n["contentSize"] == nil) {
			t.Errorf("folder %v lacks size/contentSize", n["id"])
		}
		return true
	})
}

// The tables' wire form has one format number (store.ReadFormat), in place of the old document's layoutVersion: a
// dashboard PUT or Save as new from a page that sends another form, or none (a page loaded before HOPS was
// updated), is refused with a 409 saying HOPS was updated and to reload the page; nothing changes and no backup is
// made. The same save carrying today's format goes through.
func TestLayoutVersionGuard_RefusesMismatchedWrites(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	addDash(t, db, "d2", "Second")

	body := func() map[string]any {
		d := v3Body(t, c, "d1")
		d["name"] = "Stale rename"
		return saveBody(d, d["revision"])
	}
	without := func(b map[string]any) map[string]any {
		delete(b, "format")
		return b
	}
	with := func(b map[string]any, k string, v any) map[string]any {
		delete(b, "format")
		b[k] = v
		return b
	}
	asNew := func(b map[string]any) map[string]any {
		delete(b, "revision")
		return b
	}
	cases := []struct {
		name, method, path string
		body               map[string]any
	}{
		{"save, no format", "PUT", "/api/dashboards/d1", without(body())},
		{"save, the old layoutVersion only", "PUT", "/api/dashboards/d1", with(body(), "layoutVersion", configdoc.LayoutVersion)},
		{"save, the old gridUnit only", "PUT", "/api/dashboards/d1", with(body(), "gridUnit", 2)},
		{"save, 3.1's schema 3 only (the CHANGELOG's case)", "PUT", "/api/dashboards/d1", with(body(), "schema", 3)},
		{"save, format 0", "PUT", "/api/dashboards/d1", with(body(), "format", 0)},
		{"save, a newer format", "PUT", "/api/dashboards/d1", with(body(), "format", store.ReadFormat+1)},
		{"save, format as a string", "PUT", "/api/dashboards/d1", with(body(), "format", fmt.Sprint(store.ReadFormat))},
		{"save, format not whole", "PUT", "/api/dashboards/d1", with(body(), "format", float64(store.ReadFormat)+0.5)},
		{"save, format null", "PUT", "/api/dashboards/d1", with(body(), "format", nil)},
		{"save as new, no format", "POST", "/api/dashboards", asNew(without(body()))},
		{"save as new, a newer format", "POST", "/api/dashboards", asNew(with(body(), "format", store.ReadFormat+1))},
	}
	before := tablesDump(t, db)
	for _, tc := range cases {
		code, resp := c.do(tc.method, tc.path, tc.body)
		if code != 409 {
			t.Errorf("%s: %d %v, want 409", tc.name, code, resp)
			continue
		}
		if resp["error"] != "layout_version_mismatch" {
			t.Errorf("%s: error %v, want layout_version_mismatch", tc.name, resp["error"])
		}
		detail, _ := resp["detail"].(string)
		if !strings.Contains(detail, "reload the page") || !strings.Contains(detail, "HOPS was updated") {
			t.Errorf("%s: detail %q does not say HOPS was updated and to reload", tc.name, detail)
		}
		assertNothingChanged(t, db, before, tc.name)
	}
	if rows := backupRows(backupsListed(t, h, c.token)); len(rows) != 0 {
		t.Fatalf("a refused write made a backup: %v", rows)
	}
	// The same save carrying today's format goes through.
	if code, resp := c.do("PUT", "/api/dashboards/d1", body()); code != 200 {
		t.Fatalf("save with today's format: %d %v", code, resp)
	}
}

// GET /api/config carries the wire form's one format number, and none of the old document's markers.
func TestGetConfig_CarriesLayoutVersion(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	v := getView(t, c)
	if v["format"] != float64(store.ReadFormat) {
		t.Errorf("GET /api/config format = %v, want %d", v["format"], store.ReadFormat)
	}
	for _, old := range []string{"gridUnit", "layoutVersion", "schemaVersion"} {
		if _, has := v[old]; has {
			t.Errorf("GET /api/config still serves %s", old)
		}
	}
}

// Old v3 exports and exports from a newer layout form are refused
// visibly, and nothing is written. On the tables (phase 3.9 b12v): a newer
// layout keeps the old words ("made by a newer HOPS", "Update ... HOPS"); one
// with no marker, a gridUnit or layout version 1 (pre-release builds, never
// released) is refused as a layout this HOPS doesn't know, with what to do and
// where the reason is. The old words naming both layout version numbers are
// gone (Ruling R29: no version codes in a message); the log names the file's.
func TestImport_OtherLayoutVersionRefused(t *testing.T) {
	unknown := []string{"a HOPS this one doesn't know", "Choose another file", "Settings › Logs"}
	cases := map[string]struct {
		set  func(cfg map[string]any)
		want []string
		log  string
	}{
		"old layout (gridUnit, no layoutVersion)": {func(cfg map[string]any) {
			delete(cfg, "layoutVersion")
			cfg["gridUnit"] = 2
		}, unknown, "layoutVersion <nil>"},
		"no marker at all":        {func(cfg map[string]any) { delete(cfg, "layoutVersion") }, unknown, "layoutVersion <nil>"},
		"layout version 1 export": {func(cfg map[string]any) { cfg["layoutVersion"] = 1 }, unknown, "layoutVersion 1"},
		"newer": {func(cfg map[string]any) { cfg["layoutVersion"] = configdoc.LayoutVersion + 1 },
			[]string{"made by a newer HOPS", "Update this HOPS", "import the file again"}, fmt.Sprintf("layoutVersion %d", configdoc.LayoutVersion+1)},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r, router, db := tablesInstall(t, "v2_basic.v31.json")
			c := newClient(t, router)
			cfg := v3CfgOf(t, "v2_basic.v31.json")
			tc.set(cfg)
			before, backups := tablesDump(t, db), backupsMade(t, r)
			logs := problemLog(t)
			code, resp := c.importFile(v3ExportOf(t, cfg))
			msg, _ := resp["error"].(string)
			if code != 400 {
				t.Fatalf("import: %d %v, want 400", code, resp)
			}
			for _, w := range tc.want {
				if !strings.Contains(msg, w) {
					t.Errorf("error %q does not mention %q", msg, w)
				}
			}
			noDeveloperWords(t, name, msg)
			if !strings.Contains(logs.String(), tc.log) {
				t.Errorf("the log doesn't have %q:\n%s", tc.log, logs.String())
			}
			if tablesDump(t, db) != before || backupsMade(t, r) != backups {
				t.Error("the stored dashboards changed or a backup was kept")
			}
		})
	}
}

// The Showcase without its layoutVersion (as an older v3 build exported it)
// is refused visibly; nothing changes. On the tables (phase 3.9 b12v): as a
// layout this HOPS doesn't know, with what to do (the version number is no
// longer in the message, Ruling R29).
func TestImport_OldLayoutShowcaseRefused(t *testing.T) {
	data, err := os.ReadFile("../configdoc/testdata/v3_showcase_export.json")
	if err != nil {
		t.Fatal(err)
	}
	var env map[string]any
	if err := json.Unmarshal(data, &env); err != nil {
		t.Fatal(err)
	}
	cfg := env["config"].(map[string]any)
	if _, has := cfg["layoutVersion"]; !has {
		t.Fatal("the Showcase fixture has no layoutVersion: it must be in the current form")
	}
	delete(cfg, "layoutVersion")
	pre, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	r, router, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	before, backups := tablesDump(t, db), backupsMade(t, r)
	code, resp := c.importFile(pre)
	if msg, _ := resp["error"].(string); code != 400 || !strings.Contains(msg, "a HOPS this one doesn't know") || !strings.Contains(msg, "Choose another file") {
		t.Fatalf("import: %d %v, want 400 saying the layout is one this HOPS doesn't know, and what to do", code, resp)
	}
	if tablesDump(t, db) != before || backupsMade(t, r) != backups {
		t.Error("the stored dashboards changed or a backup was kept")
	}
}

// Every release source lands in the current form.
func TestImport_ReleaseSourcesWriteCurrentForm(t *testing.T) {
	sample, err := os.ReadFile("../configdoc/testdata/real_sample.json")
	if err != nil {
		t.Fatal(err)
	}
	weavers, err := os.ReadFile("../configdoc/testdata/real_weavers.json")
	if err != nil {
		t.Fatal(err)
	}
	sources := map[string][]byte{
		"v2 Sample":  sample,
		"v2 Weavers": weavers,
		"Homer":      []byte("title: H\nservices:\n  - name: Media\n    items:\n      - name: Plex\n        url: https://plex\n      - name: Sonarr\n        url: https://sonarr\n"),
		"Dashy":      []byte("pageInfo:\n  title: D\nsections:\n  - name: Tools\n    items:\n      - title: Grafana\n        url: https://grafana\n      - title: Loki\n        url: https://loki\n"),
		"Heimdall":   []byte(`[{"title":"Plex","url":"http://plex"},{"title":"Sonarr","url":"http://sonarr"}]`),
	}
	// On the tables (phase 3.9 b12v): the tables hold only today's form (no layout form to check: a folder's
	// contents are an ordered list by the tables' own shape); the imported dashboard is read back from an export of
	// this HOPS, and its first folder keeps the source's entry order.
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
				t.Fatalf("no dashboard came in: %d before, %d after", had, len(ds))
			}
			imp := ds[had] // the first dashboard the file brought in
			var folder map[string]any
			for _, x := range imp["tabs"].([]any)[0].(map[string]any)["items"].([]any) {
				if f, ok := x.(map[string]any)["folder"].(map[string]any); ok {
					folder = f
					break
				}
			}
			if folder == nil {
				t.Fatalf("the imported dashboard's first tab has no folder: %v", imp)
			}
			var got []string
			for _, k := range folder["items"].([]any) {
				got = append(got, fmt.Sprint(k.(map[string]any)["name"]))
			}
			if want := firstGroupNames(t, name, data); strings.Join(got, "|") != strings.Join(want, "|") {
				t.Errorf("first folder's children = %q, want the source order %q", got, want)
			}
		})
	}
}

// firstGroupNames is the entry names of the source's first group, in order:
// read from the file for a v2 export, as written for the inline sources.
func firstGroupNames(t *testing.T, source string, data []byte) []string {
	t.Helper()
	switch source {
	case "Homer", "Heimdall":
		return []string{"Plex", "Sonarr"}
	case "Dashy":
		return []string{"Grafana", "Loki"}
	}
	var v2 map[string]any
	if err := json.Unmarshal(data, &v2); err != nil {
		t.Fatal(err)
	}
	tab := v2["dashboards"].([]any)[0].(map[string]any)["tabs"].([]any)[0].(map[string]any)
	var out []string
	for _, e := range tab["groups"].([]any)[0].(map[string]any)["entries"].([]any) {
		out = append(out, e.(map[string]any)["name"].(string))
	}
	if len(out) < 2 {
		t.Fatalf("%s: first group has %d entries; the order check needs at least 2", source, len(out))
	}
	return out
}

// A new dashboard is made in the current form: one tab, empty, every item placed (none yet), read back whole.
func TestNewDashboard_IsCurrentForm(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	code, resp := c.do("POST", "/api/dashboards", map[string]interface{}{"name": "New", "path": "/new"})
	if code != 200 {
		t.Fatalf("create: %d %v", code, resp)
	}
	id, _ := resp["id"].(string)
	tree, err := store.Assemble(t.Context(), db, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CheckDashboard(tree.Dashboard); err != nil {
		t.Fatalf("the new dashboard breaks a rule of the tables: %v", err)
	}
	if len(tree.Dashboard.Tabs) != 1 || len(tree.Dashboard.Tabs[0].Items) != 0 {
		t.Fatalf("the new dashboard isn't one empty tab: %+v", tree.Dashboard.Tabs)
	}
	d := v3Body(t, c, id)
	b, _ := json.Marshal(d)
	for _, old := range []string{`"layout"`, `"groups"`, `"root"`, `"children"`, `"layoutVersion"`} {
		if strings.Contains(string(b), old) {
			t.Errorf("the new dashboard's read has the old form's %s: %s", old, b)
		}
	}
}
