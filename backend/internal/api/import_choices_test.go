package api

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"mime/multipart"
	"os"
	"reflect"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"

	"gopkg.in/yaml.v3"
)

// newDash creates a dashboard through the API and returns its id.
func newDash(t *testing.T, c *apiClient, name, path string) string {
	t.Helper()
	code, resp := c.do("POST", "/api/dashboards", map[string]interface{}{"name": name, "path": path})
	if code != 200 {
		t.Fatalf("create %s: %d %v", name, code, resp)
	}
	return resp["id"].(string)
}

func dashByName(doc configdoc.Obj, name string) configdoc.Obj {
	for _, d := range dashList(doc) {
		if d["name"] == name {
			return d
		}
	}
	return nil
}

func idsOf(d configdoc.Obj) map[string]bool {
	return collectIDs(configdoc.Obj{"dashboards": []any{d}})
}

// choicesField sends choices with no clash targets (each ""): enough for a
// refusal test; choose sends the targets a preview gave, as the dialog does.
func choicesField(cs ...string) map[string]string {
	b, _ := json.Marshal(cs)
	ts, _ := json.Marshal(make([]string, len(cs)))
	return map[string]string{"choices": string(b), "targets": string(ts)}
}

// previewTargets previews file and returns each row's clash id ("" for none).
func previewTargets(t *testing.T, c *apiClient, file []byte) []string {
	t.Helper()
	code, resp := c.importFileWith(file, map[string]string{"preview": "true"})
	if code != 200 {
		t.Fatalf("preview: %d %v", code, resp)
	}
	var out []string
	for _, r := range resp["dashboards"].([]interface{}) {
		id := ""
		if cl, ok := r.(map[string]interface{})["clash"].(map[string]interface{}); ok {
			id = cl["id"].(string)
		}
		out = append(out, id)
	}
	return out
}

// choose previews file, then imports it with cs and the preview's targets.
func choose(t *testing.T, c *apiClient, file []byte, cs ...string) (int, map[string]interface{}) {
	t.Helper()
	b, _ := json.Marshal(cs)
	ts, _ := json.Marshal(previewTargets(t, c, file))
	return c.importFileWith(file, map[string]string{"choices": string(b), "targets": string(ts)})
}

func storedJSON(t *testing.T, db *sql.DB) string {
	t.Helper()
	b, _ := json.Marshal(storedDoc(t, db))
	return string(b)
}

// delDash deletes a dashboard at its stored revision.
func delDash(t *testing.T, c *apiClient, db *sql.DB, id string) {
	t.Helper()
	rev, _ := intRevision(storedDashboards(storedDoc(t, db))[id]["revision"])
	if code, resp := c.do("DELETE", fmt.Sprintf("/api/dashboards/%s?revision=%d", id, rev), nil); code != 200 {
		t.Fatalf("delete %s: %d %v", id, code, resp)
	}
}

func TestExport_AllDashboardsIsDashboardsOnly(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	newDash(t, c, "Second", "/second")

	var env map[string]interface{}
	if err := json.Unmarshal(c.export("?scope=dashboards"), &env); err != nil {
		t.Fatal(err)
	}
	if env["format"] != "hops-export" || env["exportType"] != "dashboards" {
		t.Fatalf("envelope: %v", env)
	}
	cfg := env["config"].(map[string]interface{})
	ds := cfg["dashboards"].([]interface{})
	if len(ds) != 2 {
		t.Fatalf("dashboards %d, want 2", len(ds))
	}
	for _, k := range []string{"theme", "settings"} {
		if _, has := cfg[k]; has {
			t.Errorf("an Export all carries %q; it is dashboards only", k)
		}
	}
	if cfg[configdoc.LayoutVersionKey] == nil {
		t.Errorf("no layout marker: %v", cfg)
	}
	code, _ := c.raw("GET", "/api/config/export?scope=everything", nil, "")
	if code != 400 {
		t.Errorf("unknown scope: %d, want 400", code)
	}
}

func TestImport_PreviewListsClashesAndWritesNothing(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	newDash(t, c, "Second", "/second")
	file := c.export("?scope=dashboards")
	delDash(t, c, db, "d1")
	before := storedJSON(t, db)

	code, resp := c.importFileWith(file, map[string]string{"preview": "true"})
	if code != 200 {
		t.Fatalf("preview: %d %v", code, resp)
	}
	rows := resp["dashboards"].([]interface{})
	if len(rows) != 2 {
		t.Fatalf("rows %v", rows)
	}
	first, second := rows[0].(map[string]interface{}), rows[1].(map[string]interface{})
	if first["name"] != "First" || first["clash"] != nil {
		t.Errorf("First should be a plain add: %v", first)
	}
	clash, _ := second["clash"].(map[string]interface{})
	if second["name"] != "Second" || clash == nil || clash["name"] != "Second" {
		t.Errorf("Second should clash with the stored Second: %v", second)
	}
	if after := storedJSON(t, db); after != before {
		t.Errorf("a preview changed the stored config")
	}
}

func TestImport_ChoicesReplaceKeepBothSkipAdd(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	newDash(t, c, "Second", "/second")
	newDash(t, c, "Third", "/third")
	fourth := newDash(t, c, "Fourth", "/fourth")
	file := c.export("?scope=dashboards")

	// After the export: Fourth goes, and First is renamed in a way the Replace must undo.
	delDash(t, c, db, fourth)
	doc := storedDoc(t, db)
	firstBefore := dashByName(doc, "First")
	secondFile := dashByName(doc, "Second")
	secondIDs := idsOf(secondFile)
	firstRev, _ := intRevision(firstBefore["revision"])
	tabs := firstBefore["tabs"].([]any)
	tab0 := tabs[0].(configdoc.Obj)
	origTab := tab0["name"]
	tab0["name"] = "Changed after export"
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}

	var fileEnv map[string]interface{}
	_ = json.Unmarshal(file, &fileEnv)
	var fileFirst configdoc.Obj
	for _, fd := range fileEnv["config"].(map[string]interface{})["dashboards"].([]interface{}) {
		if fd.(map[string]interface{})["name"] == "First" {
			fileFirst = fd.(map[string]interface{})
		}
	}
	code, resp := choose(t, c, file, "replace", "keep", "skip", "add")
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	doc = storedDoc(t, db)
	if n := len(dashList(doc)); n != 5 {
		t.Fatalf("dashboards %d, want 5 (3 kept + Second (2) + Fourth)", n)
	}
	first := dashByName(doc, "First")
	if first["id"] != "d1" || first["path"] != firstBefore["path"] {
		t.Errorf("Replace must keep the dashboard's id and path: %v %v", first["id"], first["path"])
	}
	if rev, _ := intRevision(first["revision"]); rev != firstRev+1 {
		t.Errorf("Replace revision %d, want %d", rev, firstRev+1)
	}
	if n := first["tabs"].([]any)[0].(configdoc.Obj)["name"]; n != origTab {
		t.Errorf("Replace did not bring the file's content back: tab %v", n)
	}
	// The replaced dashboard's own ids are freed, so the file's tab, folder and tile ids are kept as they are.
	if got, want := fmt.Sprint(sortedKeys(idsOf(first))), fmt.Sprint(sortedKeys(idsOf(fileFirst))); got != want {
		t.Errorf("Replace ids %s, want the file's %s", got, want)
	}
	kept := dashByName(doc, "Second (2)")
	if kept == nil {
		t.Fatalf("no Second (2): %v", resp)
	}
	for id := range idsOf(kept) {
		if secondIDs[id] {
			t.Errorf("Keep both reused id %q", id)
		}
	}
	if dashByName(doc, "Second") == nil || dashByName(doc, "Fourth") == nil {
		t.Errorf("Second kept and Fourth added expected")
	}
	if dashByName(doc, "Third") == nil {
		t.Errorf("Skip must leave the stored Third alone")
	}
	assertUniqueIDs(t, doc)

	sum := resp["summary"].(map[string]interface{})
	want := map[string]string{"added": "[Fourth]", "replaced": "[First]", "skipped": "[Third]"}
	for k, v := range want {
		if got := fmt.Sprint(sum[k]); got != v {
			t.Errorf("summary %s = %s, want %s", k, got, v)
		}
	}
	ren := sum["renamed"].([]interface{})
	if len(ren) != 1 || ren[0].(map[string]interface{})["to"] != "Second (2)" || ren[0].(map[string]interface{})["from"] != "Second" {
		t.Errorf("summary renamed = %v", ren)
	}
}

func TestImport_SingleExportKeepBothNumbersOn(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	file := c.export("?dashboardId=d1")
	for i, want := range []string{"First (2)", "First (3)"} {
		code, resp := choose(t, c, file, "keep")
		if code != 200 {
			t.Fatalf("import %d: %d %v", i, code, resp)
		}
		if dashByName(storedDoc(t, db), want) == nil {
			t.Fatalf("no %q after import %d: %v", want, i, resp)
		}
	}
	assertUniqueIDs(t, storedDoc(t, db))
}

func TestImport_ChoicesMustMatchTheClashes(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	file := c.export("?dashboardId=d1")
	before := storedJSON(t, db)
	cases := []struct {
		fields map[string]string
		code   int
		says   string
	}{
		{choicesField("add"), 409, "First"}, // a clash needs Replace, Keep both or Skip
		{choicesField(), 400, "the choices on this page don't match the file, which has 1 dashboard."},   // one choice per dashboard
		{choicesField("keep", "keep"), 400, "which has 1 dashboard. Nothing was imported. Click Cancel"}, // too many
		{choicesField("merge"), 400, "merge"}, // unknown choice
		{map[string]string{"choices": "{"}, 400, "choices"},
		{map[string]string{"choices": `["keep"]`}, 400, "targets"}, // the clash ids the admin saw are required
		// Review 3.6c list r4, R4-4: counted words from the reader's side, and what to do (never "target(s) were sent").
		{map[string]string{"choices": `["keep"]`, "targets": `[]`}, 400, "Not imported: the choices on this page don't " +
			"match the file, which has 1 dashboard. Nothing was imported. Click Cancel, then on Settings › Dashboards click " +
			"Import, choose the file and make your choices again."},
		{map[string]string{"choices": `["keep"]`, "targets": `["someone-else"]`}, 409, "check the file again"},
	}
	for _, tc := range cases {
		code, resp := c.importFileWith(file, tc.fields)
		if code != tc.code || !strings.Contains(fmt.Sprint(resp["error"]), tc.says) {
			t.Errorf("%v: %d %v, want %d naming %q", tc.fields, code, resp, tc.code, tc.says)
		}
	}
	if storedJSON(t, db) != before {
		t.Errorf("a refused import changed the stored config")
	}

	// Replace when nothing has that name any more: the file must be checked again.
	newDash(t, c, "Other", "/other")
	other := c.export("?scope=dashboards")
	delDash(t, c, db, "d1")
	code, resp := c.importFileWith(other, choicesField("replace", "skip"))
	if code != 409 {
		t.Errorf("stale Replace: %d %v, want 409", code, resp)
	}
}

func TestImport_AllSkippedWritesNothing(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	file := c.export("?dashboardId=d1")
	before := storedJSON(t, db)
	code, resp := c.importFileWith(file, choicesField("skip"))
	if code != 200 || resp["imported"] != float64(0) {
		t.Fatalf("all skipped: %d %v", code, resp)
	}
	if storedJSON(t, db) != before {
		t.Errorf("skipping everything changed the stored config")
	}
}

func TestImport_MultiWithOneInvalidImportsNothing(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	newDash(t, c, "Second", "/second")
	var env map[string]interface{}
	_ = json.Unmarshal(c.export("?scope=dashboards"), &env)
	ds := env["config"].(map[string]interface{})["dashboards"].([]interface{})
	delete(ds[1].(map[string]interface{}), "tabs")
	bad, _ := json.Marshal(env)
	before := storedJSON(t, db)
	code, resp := c.importFileWith(bad, map[string]string{"preview": "true"})
	if code != 400 || !strings.Contains(fmt.Sprint(resp["error"]), `"Second"`) {
		t.Errorf("invalid dashboard: %d %v, want 400 naming Second", code, resp)
	}

	// A list entry that is not a dashboard refuses the whole file, never a partial import.
	_ = json.Unmarshal(c.export("?scope=dashboards"), &env)
	cfg := env["config"].(map[string]interface{})
	cfg["dashboards"] = append(cfg["dashboards"].([]interface{}), "not a dashboard")
	bad, _ = json.Marshal(env)
	code, resp = c.importFileWith(bad, choicesField("keep", "keep", "keep"))
	if code != 400 || !strings.Contains(fmt.Sprint(resp["error"]), "isn't a dashboard") {
		t.Errorf("non-object entry: %d %v, want 400", code, resp)
	}

	// Name bounds as a save: too long a name names the dashboard.
	_ = json.Unmarshal(c.export("?dashboardId=d1"), &env)
	d := env["config"].(map[string]interface{})["dashboards"].([]interface{})[0].(map[string]interface{})
	d["name"] = strings.Repeat("x", MaxDashboardNameRunes+1)
	bad, _ = json.Marshal(env)
	code, resp = c.importFileWith(bad, map[string]string{"preview": "true"})
	if code != 400 || !strings.Contains(fmt.Sprint(resp["error"]), "longer than") {
		t.Errorf("long name: %d %v, want 400", code, resp)
	}
	if storedJSON(t, db) != before {
		t.Errorf("a refused import changed the stored config")
	}
}

func TestImport_RefusesWhatIsNotADashboardExport(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	sqlite := append([]byte("SQLite format 3\x00"), make([]byte, 100)...)
	code, resp := c.importFile(sqlite)
	if code != 400 || !strings.Contains(fmt.Sprint(resp["error"]), "backup") {
		t.Errorf("backup file: %d %v", code, resp)
	}
	gz := append([]byte{0x1f, 0x8b, 0x08}, make([]byte, 50)...)
	code, resp = c.importFile(gz)
	if code != 400 || !strings.Contains(fmt.Sprint(resp["error"]), "backup") {
		t.Errorf("archive file: %d %v", code, resp)
	}
	other := []byte(`{"format":"hops-export","schemaVersion":3,"exportType":"icons","config":{"dashboards":[]}}`)
	code, resp = c.importFile(other)
	if code != 400 || !strings.Contains(fmt.Sprint(resp["error"]), "icons") {
		t.Errorf("unknown export type: %d %v", code, resp)
	}
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// M1: an Add earlier in the file carrying the replaced dashboard's id must not take it.
func TestImport_ReplaceKeepsItsIDAgainstAnEarlierAdd(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	bID := newDash(t, c, "New", "/new")
	file := c.export("?scope=dashboards") // First (d1), New
	delDash(t, c, db, bID)
	doc := storedDoc(t, db)
	d1 := storedDashboards(doc)["d1"]
	firstPath := d1["path"]
	d1["name"], d1["path"] = "New", "/new"
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	// Row 0, "First" (id d1), has no clash now: Add. Row 1, "New", clashes with d1: Replace.
	code, resp := choose(t, c, file, "add", "replace")
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	doc = storedDoc(t, db)
	replaced := dashByName(doc, "New")
	if replaced["id"] != "d1" || replaced["path"] != "/new" {
		t.Errorf("Replace lost its id: %v at %v, want d1 at /new", replaced["id"], replaced["path"])
	}
	added := dashByName(doc, "First")
	if added == nil || added["id"] == "d1" || added["path"] != firstPath {
		t.Errorf("the Add must get another id: %v", added)
	}
	assertUniqueIDs(t, doc)
}

// L1: Keep both picks the next number no dashboard in the store or the file will have.
func TestImport_KeepBothNumberIgnoresFileOrder(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	newDash(t, c, "Home", "/home")
	two := newDash(t, c, "Home (2)", "/home-2")
	file := c.export("?scope=dashboards") // First, Home, Home (2)
	delDash(t, c, db, two)
	code, resp := choose(t, c, file, "skip", "keep", "add")
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	names := map[string]int{}
	for _, d := range dashList(storedDoc(t, db)) {
		names[d["name"].(string)]++
	}
	if names["Home (2)"] != 1 || names["Home (3)"] != 1 {
		t.Errorf("names %v, want one Home (2) (added) and one Home (3) (kept both)", names)
	}
}

func TestImport_TwoReplacesOfOneDashboardRefused(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	var env map[string]interface{}
	_ = json.Unmarshal(c.export("?dashboardId=d1"), &env)
	cfg := env["config"].(map[string]interface{})
	ds := cfg["dashboards"].([]interface{})
	cp, _ := json.Marshal(ds[0])
	var dup map[string]interface{}
	_ = json.Unmarshal(cp, &dup)
	cfg["dashboards"] = append(ds, dup)
	file, _ := json.Marshal(env)
	before := storedJSON(t, db)
	code, resp := choose(t, c, file, "replace", "replace")
	if code != 400 || !strings.Contains(fmt.Sprint(resp["error"]), "both replace") {
		t.Errorf("double Replace: %d %v, want 400", code, resp)
	}
	if storedJSON(t, db) != before {
		t.Errorf("a refused import changed the stored config")
	}
}

// L2: Replace is of the dashboard the admin saw, not whichever has that name now.
func TestImport_ReplaceTargetChangedIs409(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	file := c.export("?dashboardId=d1")
	targets := previewTargets(t, c, file) // ["d1"]
	delDash(t, c, db, "d1")
	newDash(t, c, "First", "/first-again")
	ts, _ := json.Marshal(targets)
	before := storedJSON(t, db)
	code, resp := c.importFileWith(file, map[string]string{"choices": `["replace"]`, "targets": string(ts)})
	if code != 409 || !strings.Contains(fmt.Sprint(resp["error"]), "check the file again") {
		t.Errorf("changed target: %d %v, want 409", code, resp)
	}
	if storedJSON(t, db) != before {
		t.Errorf("a refused import changed the stored config")
	}
}

// L3: an import refused for its choices takes no backup (none rotated away).
func TestImport_RefusedChoicesTakeNoBackup(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	long := strings.Repeat("x", MaxDashboardNameRunes-1)
	longID := newDash(t, c, long, "/long")
	longFile := c.export("?dashboardId=" + longID)
	single := c.export("?dashboardId=d1")
	var env map[string]interface{}
	_ = json.Unmarshal(single, &env)
	cfg := env["config"].(map[string]interface{})
	ds := cfg["dashboards"].([]interface{})
	cp, _ := json.Marshal(ds[0])
	var dup map[string]interface{}
	_ = json.Unmarshal(cp, &dup)
	cfg["dashboards"] = append(ds, dup)
	double, _ := json.Marshal(env)

	n := backupCount(t, c)
	for _, tc := range []struct {
		name string
		code int
		run  func() (int, map[string]interface{})
	}{
		{"add on a clash", 409, func() (int, map[string]interface{}) { return c.importFileWith(single, choicesField("add")) }},
		{"stale target", 409, func() (int, map[string]interface{}) {
			return c.importFileWith(single, map[string]string{"choices": `["replace"]`, "targets": `["gone"]`})
		}},
		{"double replace", 400, func() (int, map[string]interface{}) { return choose(t, c, double, "replace", "replace") }},
		{"keep both name too long", 400, func() (int, map[string]interface{}) { return choose(t, c, longFile, "keep") }},
	} {
		code, resp := tc.run()
		if code != tc.code {
			t.Errorf("%s: %d %v, want %d", tc.name, code, resp, tc.code)
		}
		if got := backupCount(t, c); got != n {
			t.Errorf("%s: backups %d, want %d (a refused import takes none)", tc.name, got, n)
		}
	}
}

// L4: the pictures of a skipped dashboard are not restored.
func TestImport_SkippedDashboardsPicturesAreNotRestored(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	newDash(t, c, "Second", "/second")
	var env map[string]interface{}
	_ = json.Unmarshal(c.export("?scope=dashboards"), &env)
	cfg := env["config"].(map[string]interface{})
	ds := cfg["dashboards"].([]interface{})
	ds[0].(map[string]interface{})["background"] = map[string]interface{}{"type": "image", "value": "/backgrounds/kept.png"}
	ds[1].(map[string]interface{})["background"] = map[string]interface{}{"type": "image", "value": "/backgrounds/skipped.png"}
	// Both are broken, so an attempt to restore either is listed as failed.
	cfg["assets"] = map[string]interface{}{
		"/backgrounds/kept.png":    map[string]interface{}{"contentType": "image/png", "data": "!!!not base64!!!"},
		"/backgrounds/skipped.png": map[string]interface{}{"contentType": "image/png", "data": "!!!not base64!!!"},
	}
	file, _ := json.Marshal(env)
	code, resp := choose(t, c, file, "keep", "skip")
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	failed := fmt.Sprint(resp["assetsFailed"])
	if !strings.Contains(failed, "kept.png") || strings.Contains(failed, "skipped.png") {
		t.Errorf("assetsFailed %s: want kept.png tried and skipped.png left alone", failed)
	}
}

// L5: choices work for a converted format (Homer) as for a HOPS export.
func TestImport_ChoicesWithAConvertedFormat(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	homer, err := os.ReadFile("../converters/testdata/homer-upstream.yml")
	if err != nil {
		t.Fatal(err)
	}
	if code, resp := choose(t, c, homer, "add"); code != 200 {
		t.Fatalf("first import: %d %v", code, resp)
	}
	name := dashList(storedDoc(t, db))[1]["name"].(string)
	code, resp := choose(t, c, homer, "keep")
	if code != 200 {
		t.Fatalf("second import: %d %v", code, resp)
	}
	if dashByName(storedDoc(t, db), name+" (2)") == nil {
		t.Errorf("no %q after Keep both: %v", name+" (2)", resp)
	}
	if code, resp := choose(t, c, homer, "add"); code != 409 {
		t.Errorf("Add on a clash from a converted file: %d %v, want 409", code, resp)
	}
}

// L6: a YAML export of another type is refused like a JSON one; Export all
// of a document with no dashboards writes an empty list, not null.
func TestImport_YAMLExportTypeAndEmptyExportAll(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	y := []byte("format: hops-export\nschemaVersion: 3\nexportType: icons\nconfig:\n  dashboards: []\n")
	code, resp := c.importFile(y)
	if code != 400 || !strings.Contains(fmt.Sprint(resp["error"]), "icons") {
		t.Errorf("YAML unknown export type: %d %v", code, resp)
	}

	doc := storedDoc(t, db)
	delete(doc, "dashboards")
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	var env map[string]interface{}
	if err := json.Unmarshal(c.export("?scope=dashboards"), &env); err != nil {
		t.Fatal(err)
	}
	if ds, ok := env["config"].(map[string]interface{})["dashboards"].([]interface{}); !ok || len(ds) != 0 {
		t.Errorf("empty Export all dashboards = %v, want []", env["config"].(map[string]interface{})["dashboards"])
	}
}

// A picture used by both a skipped and an imported dashboard is still
// restored; one used only by skipped dashboards is not.
func TestImport_SharedPictureOfASkippedDashboardIsRestored(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	newDash(t, c, "Second", "/second")
	newDash(t, c, "Third", "/third")
	var env map[string]interface{}
	_ = json.Unmarshal(c.export("?scope=dashboards"), &env)
	cfg := env["config"].(map[string]interface{})
	ds := cfg["dashboards"].([]interface{})
	bg := func(i int, p string) {
		ds[i].(map[string]interface{})["background"] = map[string]interface{}{"type": "image", "value": p}
	}
	bg(0, "/backgrounds/shared.png")       // imported
	bg(1, "/backgrounds/shared.png")       // skipped, same picture
	bg(2, "/backgrounds/only-skipped.png") // skipped, its own picture
	// Both are broken, so an attempt to restore either is listed as failed.
	cfg["assets"] = map[string]interface{}{
		"/backgrounds/shared.png":       map[string]interface{}{"contentType": "image/png", "data": "!!!not base64!!!"},
		"/backgrounds/only-skipped.png": map[string]interface{}{"contentType": "image/png", "data": "!!!not base64!!!"},
	}
	file, _ := json.Marshal(env)
	code, resp := choose(t, c, file, "keep", "skip", "skip")
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	failed := fmt.Sprint(resp["assetsFailed"])
	if !strings.Contains(failed, "shared.png") || strings.Contains(failed, "only-skipped.png") {
		t.Errorf("assetsFailed %s: want shared.png tried and only-skipped.png left alone", failed)
	}
}

// Review M8: HOPS's own YAML export goes through the same alias limit as the other importers: a
// 3.8 MB export whose 12 tiles' descriptions alias one 3.75 MB string (45 MB expanded) is refused
// before it is decoded, saying why, and nothing is imported.
func TestImport_YAMLExportAliasExpansionRefused(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	before := storedDoc(t, db)
	var env map[string]any
	if err := json.Unmarshal(c.export("?scope=dashboards"), &env); err != nil {
		t.Fatal(err)
	}
	d := env["config"].(map[string]any)["dashboards"].([]any)[0].(map[string]any)
	d["path"], d["name"] = "/aliased", "Aliased"
	root := d["tabs"].([]any)[0].(map[string]any)["root"].(map[string]any)
	var tiles []any
	for i := 0; i < 12; i++ {
		tiles = append(tiles, map[string]any{"kind": "tile", "id": fmt.Sprintf("aliased%d", i), "name": fmt.Sprintf("T%d", i),
			"url": "https://a.example", "description": "ALIASREF", "placement": map[string]any{"x": 0, "y": 4 * i, "w": 4, "h": 4}})
	}
	root["children"] = tiles
	y, err := yaml.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	file := strings.Replace(string(y), "ALIASREF", `&s "`+strings.Repeat("x", 3750<<10)+`"`, 1)
	file = strings.ReplaceAll(file, "ALIASREF", "*s")
	code, resp := c.importFile([]byte(file))
	if code != 400 || !strings.Contains(fmt.Sprint(resp["error"]), "aliases") {
		t.Errorf("aliased YAML export: %d %v", code, resp)
	}
	if after := storedDoc(t, db); len(dashList(after)) != len(dashList(before)) {
		t.Errorf("dashboards %d -> %d", len(dashList(before)), len(dashList(after)))
	}
}

// peakRSS is this process's peak resident memory in bytes (Linux VmHWM), or 0 when unknown.
func peakRSS() int64 {
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0
	}
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) >= 2 && f[0] == "VmHWM:" {
			var kb int64
			fmt.Sscan(f[1], &kb)
			return kb << 10
		}
	}
	return 0
}

// peakGrowth runs f and returns how much this process's peak memory grew while it ran, the peak
// reset first (/proc/self/clear_refs) as the converters' growthCheck does; it fails the test when the
// peak can't be reset or read, never passing a check that can't measure.
func peakGrowth(t *testing.T, f func()) int64 {
	t.Helper()
	runtime.GC()
	debug.FreeOSMemory()
	if err := os.WriteFile("/proc/self/clear_refs", []byte("5"), 0); err != nil {
		t.Fatalf("can't reset the peak memory to measure it: %v", err)
	}
	before := peakRSS()
	if before <= 0 {
		t.Fatal("can't read the peak memory to measure it")
	}
	f()
	after := peakRSS()
	if after <= 0 {
		t.Fatal("can't read the peak memory after the run")
	}
	return after - before
}

// Review I8: HOPS's own YAML export was written out as JSON with HTML escaping and read back, so a
// 38 MB file of '<' cost about 1 GB before it was refused. It is now used as decoded: memory is
// about what the same file as JSON takes (which reads it once, with no conversion), whatever its
// characters.
func TestImport_V3ExportOfAngleBracketsBounded(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	// The reviewer's shape, config: {junk: [n × 4,000 '<']}, at a quarter of its 38 MB (9 MB) so the
	// race detector runs it in seconds. Counting only the server's work, the escaping round trip grew
	// by 299 MB; used as decoded, 47 MB (73 MB under -race), and the JSON file 29 MB (31 MB). The
	// limit leaves room for what the rest of the package's tests leave on the heap.
	const limit = 200 << 20
	t.Run("yaml", func(t *testing.T) {
		line := "    - '" + strings.Repeat("<", 4000) + "'\n"
		var y strings.Builder
		y.WriteString("format: hops-export\nschemaVersion: 3\nlayoutVersion: 3\nexportType: dashboards\nconfig:\n  junk:\n")
		for i := 0; i < 2500; i++ {
			y.WriteString(line)
		}
		file := []byte(y.String())
		y.Reset()
		code, resp, grew := importMeasured(t, c, file)
		if code != 400 {
			t.Errorf("a YAML export with no dashboards: %d %v", code, resp)
		}
		if grew > limit {
			t.Errorf("peak memory grew by %d MB for a %d MB file (limit %d MB)", grew>>20, len(file)>>20, limit>>20)
		}
	})
	t.Run("json", func(t *testing.T) {
		junk := make([]string, 2500)
		for i := range junk {
			junk[i] = strings.Repeat("<", 4000)
		}
		var fb bytes.Buffer
		enc := json.NewEncoder(&fb)
		enc.SetEscapeHTML(false) // raw '<', one byte each, as a hostile file would have
		if err := enc.Encode(map[string]any{"format": "hops-export", "schemaVersion": 3, "layoutVersion": 3,
			"exportType": "dashboards", "config": map[string]any{"junk": junk}}); err != nil {
			t.Fatal(err)
		}
		junk = nil
		file := fb.Bytes()
		code, resp, grew := importMeasured(t, c, file)
		if code != 400 {
			t.Errorf("a JSON export with no dashboards: %d %v", code, resp)
		}
		if grew > limit {
			t.Errorf("peak memory grew by %d MB for a %d MB file (limit %d MB)", grew>>20, len(file)>>20, limit>>20)
		}
	})
}

// importMeasured imports file and returns how much the peak memory grew while HOPS handled it: the
// request is built first, outside the measurement, so only the server's work is counted.
func importMeasured(t *testing.T, c *apiClient, file []byte) (int, map[string]interface{}, int64) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "import.dat")
	fw.Write(file)
	mw.Close()
	var code int
	var body []byte
	grew := peakGrowth(t, func() { code, body = c.raw("POST", "/api/config/import", buf.Bytes(), mw.FormDataContentType()) })
	var out map[string]interface{}
	_ = json.Unmarshal(body, &out)
	return code, out, grew
}

// decodeEnvelopeConfig reads a YAML export exactly as the JSON round trip it replaced did: the same
// config for a real export (numbers as float64), and the same refusals.
func TestDecodeEnvelopeConfigYAMLAsRoundTrip(t *testing.T) {
	roundTrip := func(data []byte) (configdoc.Obj, error) {
		var generic any
		if err := yaml.Unmarshal(data, &generic); err != nil {
			return nil, err
		}
		b, err := json.Marshal(generic)
		if err != nil {
			return nil, err
		}
		var env struct {
			Config configdoc.Obj `json:"config"`
		}
		if err := json.Unmarshal(b, &env); err != nil {
			return nil, err
		}
		if env.Config == nil {
			return nil, fmt.Errorf("no config")
		}
		return env.Config, nil
	}
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	var env map[string]any
	if err := json.Unmarshal(c.export("?scope=dashboards"), &env); err != nil {
		t.Fatal(err)
	}
	cfg := env["config"].(map[string]any)
	cfg["extra"] = map[string]any{"text": "a <b> & c \u2028 é 😀", "n": []any{0, -3, 1 << 53, 1<<63 - 1, 2.5, math.Copysign(0, -1), 1e300}, "t": "2026-11-23T10:00:00Z", "b": true, "z": nil}
	good, err := yaml.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	// The list really holds a negative zero (Go's -0.0 constant is plain 0), and YAML writes it as -0.
	if !strings.Contains(string(good), "- -0\n") {
		t.Fatalf("the export's YAML has no -0: %s", good)
	}
	files := map[string]string{
		"real export":        string(good),
		"uint64":             "config:\n  n: 18446744073709551615\n",
		"timestamp":          "config:\n  t: 2026-11-23\n",
		"null config":        "config: null\n",
		"no config":          "format: hops-export\n",
		"config not a map":   "config: [1, 2]\n",
		"Config spelled":     "Config:\n  a: 1\n",
		"both spellings":     "config:\n  a: 1\nCONFIG:\n  a: 2\n",
		"NaN outside":        "schemaVersion: .nan\nconfig:\n  a: 1\n",
		"infinity inside":    "config:\n  a: .inf\n",
		"non-string keys":    "config:\n  a:\n    1: x\n",
		"binary not UTF-8":   "config:\n  a: !!binary /w==\n",
		"top level a list":   "- config: {}\n",
		"empty":              "",
		"top level a scalar": "hello\n",
	}
	for name, f := range files {
		want, wantErr := roundTrip([]byte(f))
		got, gotErr := decodeEnvelopeConfig([]byte(f))
		if (wantErr == nil) != (gotErr == nil) {
			t.Errorf("%s: error %v, the round trip's %v", name, gotErr, wantErr)
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: config\n%#v\nthe round trip's\n%#v", name, got, want)
		}
	}
	// reflect.DeepEqual takes -0 for 0, so the negative zero's sign is compared on its own: the decode reads it
	// as the round trip did (YAML's -0 is the integer 0, so both give +0).
	want, _ := roundTrip([]byte(files["real export"]))
	got, err := decodeEnvelopeConfig([]byte(files["real export"]))
	if err != nil {
		t.Fatal(err)
	}
	zero := func(c configdoc.Obj) float64 { return c["extra"].(map[string]any)["n"].([]any)[5].(float64) }
	if g, w := zero(got), zero(want); g != 0 || math.Signbit(g) != math.Signbit(w) {
		t.Errorf("the negative zero decoded as %v (sign %v), the round trip's %v (sign %v)", g, math.Signbit(g), w, math.Signbit(w))
	}
}
