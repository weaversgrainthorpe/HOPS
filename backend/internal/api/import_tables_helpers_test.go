package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The import and export tests' shared helpers (moved from import_export_v3_test.go in phase 3.9 b12b2, so they outlive
// the old copy's tests).

func (c *apiClient) raw(method, path string, body []byte, contentType string) (int, []byte) {
	c.t.Helper()
	req := authedRequest(method, path, bytes.NewReader(body), c.token, c.csrf)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	c.headers(req)
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, req)
	return w.Code, w.Body.Bytes()
}

func (c *apiClient) importFile(data []byte) (int, map[string]interface{}) {
	c.t.Helper()
	return c.importFileWith(data, nil)
}

func (c *apiClient) importFileWith(data []byte, fields map[string]string) (int, map[string]interface{}) {
	c.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	fw, _ := mw.CreateFormFile("file", "import.dat")
	fw.Write(data)
	mw.Close()
	code, body := c.raw("POST", "/api/config/import", buf.Bytes(), mw.FormDataContentType())
	var out map[string]interface{}
	_ = json.Unmarshal(body, &out)
	return code, out
}

func (c *apiClient) export(query string) []byte {
	c.t.Helper()
	code, body := c.raw("GET", "/api/config/export"+query, nil, "")
	if code != 200 {
		c.t.Fatalf("export%s: %d %s", query, code, body)
	}
	return body
}

func storedDoc(t *testing.T, db *sql.DB) configdoc.Obj {
	t.Helper()
	doc, err := configdoc.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func dashList(doc configdoc.Obj) []configdoc.Obj {
	var out []configdoc.Obj
	l, _ := doc["dashboards"].([]any)
	for _, d := range l {
		out = append(out, d.(configdoc.Obj))
	}
	return out
}

// assertUniqueIDs fails on any duplicate id across dashboards, tabs, folders
// and tiles, and runs the structural verifier.
func assertUniqueIDs(t *testing.T, doc configdoc.Obj) {
	t.Helper()
	seen := map[string]bool{}
	add := func(v any) {
		id, _ := v.(string)
		if id == "" || seen[id] {
			t.Errorf("empty or duplicate id %q", id)
		}
		seen[id] = true
	}
	for _, d := range dashList(doc) {
		add(d["id"])
		for _, tb := range d["tabs"].([]any) {
			add(tb.(configdoc.Obj)["id"])
		}
	}
	configdoc.Walk(doc, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		add(n["id"])
		return true
	})
	if err := configdoc.VerifyIDs(doc); err != nil {
		t.Errorf("Verify: %v", err)
	}
}

func counts(d configdoc.Obj) (tabs, folders, tiles int) {
	tabs = len(d["tabs"].([]any))
	configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if n["kind"] == "folder" {
			folders++
		} else if n["kind"] == "tile" {
			tiles++
		}
		return true
	})
	return
}

// v3ExportOf wraps a v3 config in an export envelope.
func v3ExportOf(t *testing.T, cfg map[string]interface{}) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]interface{}{
		"format": "hops-export", "schemaVersion": 3, "exportType": "full", "config": cfg})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func dashOf(cfg map[string]interface{}) map[string]interface{} {
	return cfg["dashboards"].([]interface{})[0].(map[string]interface{})
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Review 3.6c list r10 (R10-1, R10-2, R10-4, R10-5, R10-6, R10-7, R10-8): the import's result names each dashboard
// once, with its new address in brackets when its own was taken; HOPS 2 settings that need nothing are under Nothing
// to do; the summary follows the box's order; a tile line reads like its neighbours; what came in with the dashboards
// is its own sentences, the pictures said once; a picture that couldn't be added is a plain line of its own; and the
// refusal for a file with no dashboards says what to do.

// importWith imports file with every dashboard added (or kept beside one of the same name), as the dialog does.
func importWith(t *testing.T, c *apiClient, file []byte) map[string]interface{} {
	t.Helper()
	code, prev := c.importFileWith(file, map[string]string{"preview": "true"})
	if code != 200 {
		t.Fatalf("preview: %d %v", code, prev)
	}
	n := len(prev["dashboards"].([]any))
	picks, targets := make([]string, n), make([]string, n)
	for i, r := range prev["dashboards"].([]any) {
		picks[i] = "add"
		if cl, _ := r.(map[string]any)["clash"].(map[string]any); cl != nil {
			picks[i], targets[i] = "keep", cl["id"].(string)
		}
	}
	choices, _ := json.Marshal(picks)
	tj, _ := json.Marshal(targets)
	code, res := c.importFileWith(file, map[string]string{"choices": string(choices), "targets": string(tj)})
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	return res
}

// tablesV3FileOf is a HOPS 3 export of the one dashboard seed stores ("First" at /first, a folder "Group" holding the
// tile "Example"), after change has altered its config, for a HOPS on the tables (tablesInstall, which holds /d1, so
// nothing is renamed). The config is the stored document in today's form, as a 3.x export held it.
func tablesV3FileOf(t *testing.T, change func(cfg map[string]interface{}, tile map[string]interface{})) []byte {
	t.Helper()
	doc, err := configdoc.MigrateV2(configdoc.Obj{"dashboards": []any{legacyDash("First")}})
	if err != nil {
		t.Fatal(err)
	}
	cur, _, err := store.CurrentForm(doc)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(cur)
	var cfg map[string]interface{}
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	dash := cfg["dashboards"].([]interface{})[0].(map[string]interface{})
	dash["path"] = "/first"
	folder := rootOf(dash)["children"].([]interface{})[0].(map[string]interface{})
	tile := folder["content"].(map[string]interface{})["children"].([]interface{})[0].(map[string]interface{})
	change(cfg, tile)
	return v3ExportOf(t, cfg)
}

// tablesPreviewOf is the preview's "What it will leave out" for file, on a HOPS on the tables (tablesInstall).
func tablesPreviewOf(t *testing.T, file []byte) []string {
	t.Helper()
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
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

// distinctPNG is a small valid PNG, n by n pixels, so pictures of different n are different pictures (the import keeps
// one entry for the same picture twice).
func distinctPNG(t *testing.T, n int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, n, n))
	img.Set(0, 0, color.RGBA{0, 128, 255, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// tablesImportOf imports file into a HOPS on the tables (tablesInstall); it fails the test unless the import answers
// 200.
func tablesImportOf(t *testing.T, file []byte) map[string]interface{} {
	t.Helper()
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	code, res := newClient(t, router).importFile(file)
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	return res
}

// v2Dash is a synthetic v2 dashboard: one tab of two groups (a header group
// and a collapsed, folder-style half-width one), ids prefixed with p.
func v2Dash(p, name, path string) map[string]interface{} {
	entry := func(id, n string) map[string]interface{} {
		return map[string]interface{}{"id": id, "name": n, "url": "https://" + id + ".example.com", "icon": "mdi:web", "openMode": "newtab", "size": "medium", "order": 0}
	}
	checked := entry(p+"-e1", "Checked")
	checked["statusCheck"] = map[string]interface{}{"type": "http", "enabled": true, "interval": 60}
	return map[string]interface{}{
		"id": p, "name": name, "path": path, "order": 0,
		"tabs": []interface{}{map[string]interface{}{
			"id": p + "-t1", "name": "Main", "order": 0,
			"groups": []interface{}{
				map[string]interface{}{"id": p + "-g1", "name": "Apps", "order": 0, "collapsed": false,
					"entries": []interface{}{checked, entry(p+"-e2", "Plain")}},
				map[string]interface{}{"id": p + "-g2", "name": "Tools", "order": 1, "collapsed": true,
					"displayStyle": "folder", "width": "half", "entries": []interface{}{entry(p+"-e3", "Tool")}},
			},
		}},
	}
}

func v2File(dashes ...map[string]interface{}) []byte {
	l := make([]interface{}, len(dashes))
	for i, d := range dashes {
		l[i] = d
	}
	b, _ := json.Marshal(map[string]interface{}{"dashboards": l})
	return b
}

// fileDash returns the dashboard called name in an export envelope.
func fileDash(t *testing.T, env map[string]interface{}, name string) configdoc.Obj {
	t.Helper()
	for _, d := range env["config"].(map[string]interface{})["dashboards"].([]interface{}) {
		if dm := d.(map[string]interface{}); dm["name"] == name {
			return dm
		}
	}
	t.Fatalf("no dashboard %q in the file", name)
	return nil
}

// stringsOf is v's items as text (a list in an answer).
func stringsOf(v interface{}) []string {
	l, _ := v.([]interface{})
	out := make([]string, 0, len(l))
	for _, x := range l {
		out = append(out, fmt.Sprint(x))
	}
	return out
}

// loadTestdata is the JSON file at path, read as a document.
func loadTestdata(t *testing.T, path string) configdoc.Obj {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var o configdoc.Obj
	if err := json.Unmarshal(b, &o); err != nil {
		t.Fatal(err)
	}
	return o
}

// exportedDashboards is every dashboard of an export of this HOPS (all dashboards), decoded.
func exportedDashboards(t *testing.T, c *apiClient) []map[string]any {
	t.Helper()
	var file map[string]any
	if err := json.Unmarshal(c.export("?scope=dashboards"), &file); err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	for _, d := range exportListsOf(t, file)["dashboards"].([]any) {
		out = append(out, d.(map[string]any))
	}
	return out
}

// linkTileDepths is every link tile of an exported dashboard d, in order, as "depth:name" (1 for a tile in a tab's
// folder, 0 for one on the tab itself).
func linkTileDepths(d map[string]any) []string {
	var out []string
	var walk func(items []any, depth int)
	walk = func(items []any, depth int) {
		for _, x := range items {
			it, _ := x.(map[string]any)
			if it == nil {
				continue
			}
			if _, ok := it["link"].(map[string]any); ok {
				out = append(out, fmt.Sprintf("%d:%v", depth, it["name"]))
			}
			if f, ok := it["folder"].(map[string]any); ok {
				items, _ := f["items"].([]any)
				walk(items, depth+1)
			}
		}
	}
	tabs, _ := d["tabs"].([]any)
	for _, tb := range tabs {
		items, _ := tb.(map[string]any)["items"].([]any)
		walk(items, 0)
	}
	return out
}

// blockedNameFetch is the import's own fetch (fetchOutsidePicture) with a stub resolver that answers every host name
// with a cloud-metadata address, so netguard refuses it at the dial: nothing is looked up or dialled for real.
func blockedNameFetch() store.Fetch {
	lookup := func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("169.254.169.254")}, nil
	}
	return func(ctx context.Context, address string, w io.Writer) error {
		return fetchOutsidePicture(ctx, address, w, lookup)
	}
}

// leaseSetupTables is leaseSetup on the tables (phase 3.9 b12u): the dashboards "First" (d1, renamed in the tables)
// and two more (d2, d3), a fake clock at 10:42, and two sign-ins, a on Chrome on Windows and b on Firefox on Linux.
func leaseSetupTables(t *testing.T) (*Router, http.Handler, *apiClient, *apiClient, *fakeClock) {
	t.Helper()
	r, h, _ := tablesInstall(t, "v2_messy.v31.json")
	if _, err := r.storeDB.Exec(`UPDATE dashboards SET name = 'First' WHERE id = 'd1'`); err != nil {
		t.Fatal(err)
	}
	clk := &fakeClock{t: time.Date(2026, 11, 13, 10, 42, 0, 0, time.Local)}
	r.leases.now = clk.now
	a := newClient(t, h)
	a.ua = chromeOnWindows
	b := newClient(t, h)
	b.ua = "Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0"
	return r, h, a, b, clk
}

// damagedResetRigTables is damagedResetRig on the tables (phase 3.9 b12u): the database marked damaged by a full check
// (as TestResetTablesOverDamagedRenewsKeysAndSaysSo marks it), a helper key, a sign-in; it returns the router, its
// handler, HOPS's database, the store's, and the sign-in.
func damagedResetRigTables(t *testing.T) (*Router, http.Handler, *sql.DB, *sql.DB, string, string) {
	t.Helper()
	r, h, storeDB := tablesInstall(t, "v2_basic.v31.json")
	if _, err := storeDB.Exec(`INSERT INTO db_health (id, last_full_check_at, last_full_check, damaged_at, damaged_found_by, damage_detail)
  VALUES (1, 50, 'damaged', 55, 'full-check', 'page 7')
  ON CONFLICT (id) DO UPDATE SET last_full_check = 'damaged', damaged_at = 55, damaged_found_by = 'full-check', damage_detail = 'page 7'`); err != nil {
		t.Fatal(err)
	}
	session, csrf := loginTestUserWithCSRF(t, h)
	if _, err := r.db.Exec(`CREATE TABLE IF NOT EXISTS server_secrets (name TEXT PRIMARY KEY, value BLOB NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.db.Exec(`INSERT OR REPLACE INTO server_secrets (name, value) VALUES ('helper_update_hmac', randomblob(32))`); err != nil {
		t.Fatal(err)
	}
	return r, h, r.db, storeDB, session, csrf
}

// wireItemOfKind is the first item of the kind ("folder", "link", "note", "script") on a dashboard d as the tables
// send it (tabs in order, a folder before what it holds), or nil.
func wireItemOfKind(d map[string]any, kind string) map[string]any {
	var found map[string]any
	var walk func(items []any)
	walk = func(items []any) {
		for _, x := range items {
			it, _ := x.(map[string]any)
			if found == nil && it["kind"] == kind {
				found = it
			}
			if f, ok := it["folder"].(map[string]any); ok {
				ff, _ := f["items"].([]any)
				walk(ff)
			}
		}
	}
	tabs, _ := d["tabs"].([]any)
	for _, t := range tabs {
		tm, _ := t.(map[string]any)
		items, _ := tm["items"].([]any)
		walk(items)
	}
	return found
}

// saveWire saves the dashboard d (as wireOf read it) through the tables' save, failing the test if it is refused.
func saveWire(t *testing.T, h http.Handler, session, csrf string, d map[string]any) {
	t.Helper()
	if code, resp := send(t, h, http.MethodPut, "/api/dashboards/"+fmt.Sprint(d["id"]), saveBody(d, d["revision"]), session, csrf); code != http.StatusOK {
		t.Fatalf("save: %d %v", code, resp)
	}
}

// wireFolders is every folder on a dashboard d as the tables send it, each with whether it is inside another folder.
func wireFolders(d map[string]any) (folders []map[string]any, nested []bool) {
	var walk func(items []any, in bool)
	walk = func(items []any, in bool) {
		for _, x := range items {
			it, _ := x.(map[string]any)
			if f, ok := it["folder"].(map[string]any); ok {
				folders, nested = append(folders, f), append(nested, in)
				ff, _ := f["items"].([]any)
				walk(ff, true)
			}
		}
	}
	tabs, _ := d["tabs"].([]any)
	for _, t := range tabs {
		tm, _ := t.(map[string]any)
		items, _ := tm["items"].([]any)
		walk(items, false)
	}
	return folders, nested
}

// wireItemNamed is the first item called name on a dashboard d as the tables send it, or nil.
func wireItemNamed(d map[string]any, name string) map[string]any {
	var found map[string]any
	var walk func(items []any)
	walk = func(items []any) {
		for _, x := range items {
			it, _ := x.(map[string]any)
			if found == nil && it["name"] == name {
				found = it
			}
			if f, ok := it["folder"].(map[string]any); ok {
				ff, _ := f["items"].([]any)
				walk(ff)
			}
		}
	}
	tabs, _ := d["tabs"].([]any)
	for _, t := range tabs {
		tm, _ := t.(map[string]any)
		items, _ := tm["items"].([]any)
		walk(items)
	}
	return found
}

// roundTripFirstTile is the save-then-export-then-import check on the tables (phase 3.9 b12w): change sets the first
// tile of d1's first folder (the wire's shape), the save must answer 200, then the export is imported as Keep both;
// it returns that tile as stored after the save and as the imported copy holds it, both read from an export.
func roundTripFirstTile(t *testing.T, change func(tile map[string]any)) (saved, imported map[string]any) {
	t.Helper()
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	session, csrf := loginTestUserWithCSRF(t, router)
	first := func(d map[string]any) map[string]any {
		f := d["tabs"].([]any)[0].(map[string]any)["items"].([]any)[0].(map[string]any)
		return f["folder"].(map[string]any)["items"].([]any)[0].(map[string]any)
	}
	d := wireOf(t, router, session, "d1")
	change(first(d))
	if code, resp := send(t, router, http.MethodPut, "/api/dashboards/d1", saveBody(d, d["revision"]), session, csrf); code != 200 {
		t.Fatalf("save: %d %v", code, resp)
	}
	if code, resp := chooseTables(t, c, c.export("?scope=dashboards"), "keep"); code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	got := exportedDashboards(t, c)
	if len(got) != 2 {
		t.Fatalf("want the dashboard and its imported copy, got %d", len(got))
	}
	return first(got[0]), first(got[1])
}
