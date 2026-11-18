package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

const dcPath = "/api/discovery/categories"

// catBySlug finds a category in GET /api/discovery/categories.
func catBySlug(t *testing.T, out map[string]interface{}, slug string) map[string]interface{} {
	t.Helper()
	list, _ := out["categories"].([]interface{})
	for _, x := range list {
		if m := x.(map[string]interface{}); m["slug"] == slug {
			return m
		}
	}
	return nil
}

func TestDiscoveryCategoriesAdminOnly(t *testing.T) {
	h, _ := setupTestRouter(t)
	for _, tc := range [][2]string{{"GET", dcPath}, {"POST", dcPath}, {"PATCH", dcPath + "/lab"}, {"DELETE", dcPath + "/lab"}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc[0], tc[1], strings.NewReader("{}")))
		if w.Code != http.StatusUnauthorized {
			t.Errorf("signed out %s %s: %d", tc[0], tc[1], w.Code)
		}
	}
	tok, _ := loginTestUserWithCSRF(t, h)
	for _, tc := range [][2]string{{"POST", dcPath}, {"PATCH", dcPath + "/lab"}, {"DELETE", dcPath + "/lab"}} {
		req := httptest.NewRequest(tc[0], tc[1], strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Errorf("no csrf %s %s: %d", tc[0], tc[1], w.Code)
		}
	}
}

func TestDiscoveryCategoriesCreateRenameDelete(t *testing.T) {
	h, db := setupTestRouter(t)
	c := newClient(t, h)

	code, out := c.do("GET", dcPath, nil)
	if code != 200 || catBySlug(t, out, "media")["builtin"] != true || catBySlug(t, out, "media")["name"] != "Media" {
		t.Fatalf("list: %d %v", code, out)
	}
	if _, has := out["usesError"]; has {
		t.Fatalf("usesError on a healthy database: %v", out["usesError"])
	}

	// Create: a name and an icon, both checked.
	for _, bad := range []map[string]interface{}{
		{"name": "Lab", "icon": "javascript:alert(1)"},      // not an icon
		{"name": "Lab", "icon": "/icons/../secret"},         // not an icon
		{"name": "media", "icon": "mdi:flask"},              // a built-in's name
		{"name": "", "icon": "mdi:flask"},                   // empty
		{"name": strings.Repeat("x", 101), "icon": "mdi:x"}, // too long
	} {
		if code, out := c.do("POST", dcPath, bad); code != 400 || errText(out) == "" {
			t.Errorf("create %v: %d %v", bad, code, out)
		}
	}
	// Task 74 (owner): no icon is asked for; your categories all show the one icon.
	code, out = c.do("POST", dcPath, map[string]interface{}{"name": "Lab"})
	if code != 201 || out["slug"] != "lab" || out["name"] != "Lab" || out["builtin"] != false || out["icon"] != "mdi:folder" {
		t.Fatalf("create: %d %v", code, out)
	}
	if code, out := c.do("POST", dcPath, map[string]interface{}{"name": "LAB", "icon": "mdi:flask"}); code != 400 || !strings.Contains(errText(out), "already a category") {
		t.Errorf("duplicate: %d %v", code, out)
	}
	if code, _ := c.do("POST", dcPath, map[string]interface{}{"name": "Rack", "icon": "/api/icons/dashboard/proxmox.svg"}); code != 201 {
		t.Errorf("a packaged icon: %d", code)
	}

	// Validation accepts your own category everywhere one is set.
	if code, out := c.do("POST", fpPath, map[string]interface{}{"hash": 4242, "name": "Lab thing", "category": "lab"}); code != 201 {
		t.Fatalf("fingerprint in Lab: %d %v", code, out)
	}
	scanID, rid := seedScan(t, db)
	if code, out := c.do("PATCH", "/api/discovery/scans/"+scanID+"/results/"+rid, map[string]interface{}{"category": "lab"}); code != 200 {
		t.Fatalf("result into Lab: %d %v", code, out)
	}
	if code, out := c.do("PATCH", "/api/discovery/scans/"+scanID+"/results/"+rid, map[string]interface{}{"category": "nope"}); code != 400 || !strings.Contains(errText(out), "unknown category") {
		t.Errorf("result into an unknown category: %d %v", code, out)
	}

	// Rename: yours only. An icon sent by an old client is still accepted (kept), never shown (Task 74).
	if code, out := c.do("PATCH", dcPath+"/lab", map[string]interface{}{"name": "Home lab", "icon": "mdi:test-tube"}); code != 200 || out["name"] != "Home lab" || out["icon"] != "mdi:folder" {
		t.Fatalf("rename: %d %v", code, out)
	}
	if code, _ := c.do("PATCH", dcPath+"/media", map[string]interface{}{"name": "Films"}); code != 403 {
		t.Errorf("rename a built-in: %d", code)
	}
	if code, _ := c.do("PATCH", dcPath+"/gone", map[string]interface{}{"name": "X"}); code != 404 {
		t.Errorf("rename a missing one: %d", code)
	}

	// The uses are counted.
	_, out = c.do("GET", dcPath, nil)
	uses, _ := catBySlug(t, out, "lab")["uses"].(map[string]interface{})
	if uses["fingerprints"] != float64(1) || uses["results"] != float64(1) || uses["latestResults"] != float64(1) {
		t.Errorf("uses of Lab: %v", uses)
	}

	// Delete: refused while used, unless told where the uses go.
	code, out = c.do("DELETE", dcPath+"/lab", nil)
	if code != 409 || out["useCount"] != float64(2) || !strings.Contains(errText(out), "1 icon fingerprint and 1 scan result") {
		t.Fatalf("delete in use: %d %v", code, out)
	}
	if code, _ := c.do("DELETE", dcPath+"/media?moveTo=other", nil); code != 403 {
		t.Errorf("delete a built-in: %d", code)
	}
	if code, out := c.do("DELETE", dcPath+"/lab?moveTo=other", nil); code != 200 || out["movedTo"] != "other" {
		t.Fatalf("delete into Other: %d %v", code, out)
	}
	var cat string
	if err := db.QueryRow(`SELECT category FROM favicon_fingerprints WHERE hash = 4242`).Scan(&cat); err != nil || cat != "other" {
		t.Errorf("fingerprint after delete: %q %v", cat, err)
	}
	if err := db.QueryRow(`SELECT category FROM scan_results WHERE id = ?`, rid).Scan(&cat); err != nil || cat != "other" {
		t.Errorf("result after delete: %q %v", cat, err)
	}
	if code, _ := c.do("DELETE", dcPath+"/lab", nil); code != 404 {
		t.Errorf("delete again: %d", code)
	}
}

// Add to dashboard makes the folder from your category's name and icon; a
// result whose category no longer exists shows (and is added) as Other, with a
// note on its row.
func TestPromoteUsesYourCategoryAndNotesUnknown(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	scanID, rid := seedScan(t, db)
	st := discovery.NewStore(db)
	if code, out := c.do("POST", dcPath, map[string]interface{}{"name": "Home lab", "icon": "mdi:flask"}); code != 201 {
		t.Fatalf("create: %d %v", code, out)
	}
	if code, out := c.do("POST", dcPath, map[string]interface{}{"name": "Rack", "icon": "/api/icons/dashboard/proxmox.svg"}); code != 201 {
		t.Fatalf("create: %d %v", code, out)
	}
	insertResults(t, st, scanID, "result-0010", "result-0011")
	if _, err := db.Exec(`UPDATE scan_results SET category = 'home-lab' WHERE id = ?`, rid); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE scan_results SET category = 'rack' WHERE id = 'result-0010'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE scan_results SET category = 'old-gone' WHERE id = 'result-0011'`); err != nil {
		t.Fatal(err)
	}

	code, out := c.do("GET", "/api/discovery/scans/"+scanID, nil)
	if code != 200 {
		t.Fatalf("results: %d %v", code, out)
	}
	notes := map[string]string{}
	for _, x := range out["results"].([]interface{}) {
		m := x.(map[string]interface{})
		n, _ := m["categoryNote"].(string)
		notes[m["id"].(string)] = n
		if m["id"] == "result-0011" && m["category"] != "old-gone" {
			t.Errorf("the stored category was re-filed: %v", m["category"])
		}
	}
	if notes[rid] != "" || notes["result-0010"] != "" || !strings.Contains(notes["result-0011"], `Its category no longer exists, so it is in Other`) {
		t.Errorf("notes: %v", notes)
	}

	code, resp := c.do("POST", "/api/discovery/scans/"+scanID+"/promote", map[string]interface{}{
		"target": map[string]interface{}{"dashboardId": "d1", "tabId": "t1"}, "resultIds": []string{rid, "result-0010", "result-0011"}})
	if code != 200 {
		t.Fatalf("promote: %d %v", code, resp)
	}
	d := storedDash(t, db, "d1")
	assertCurrentDashboard(t, d)
	folders := map[string]configdoc.Obj{}
	for _, k := range d["tabs"].([]any)[0].(configdoc.Obj)["root"].(configdoc.Obj)["children"].([]any) {
		if m := k.(configdoc.Obj); m["kind"] == "folder" {
			folders[m["name"].(string)] = m
		}
	}
	// Your categories show the one icon (Task 74), whatever icon was stored for them before.
	if f := folders["Home lab"]; f == nil || f["icon"] != "mdi:folder" || len(contentKids(f)) != 1 {
		t.Errorf("Home lab folder: %v", f)
	}
	if f := folders["Rack"]; f == nil || f["icon"] != "mdi:folder" {
		t.Errorf("Rack folder: %v", f)
	}
	if f := folders["Other"]; f == nil || len(contentKids(f)) != 1 {
		t.Errorf("Other folder (the unknown category): %v", f)
	}
}

// A category is never deleted while a scan runs: the scan keeps saving results in the categories
// its detectors had when it started.
func TestDiscoveryCategoryDeleteRefusedWhileScanning(t *testing.T) {
	r, router, db := setupTestRouterInDir(t, t.TempDir())
	c := newClient(t, router)
	seed(t, db)
	if code, out := c.do("POST", dcPath, map[string]interface{}{"name": "Lab", "icon": "mdi:flask"}); code != 201 {
		t.Fatalf("create: %d %v", code, out)
	}
	if !r.discoveryOrch.Reserve() {
		t.Fatal("reserve")
	}
	code, out := c.do("DELETE", dcPath+"/lab", nil)
	if code != 409 || errText(out) != "A scan is running. Delete this category when it finishes." {
		t.Errorf("delete during a scan: %d %v", code, out)
	}
	r.discoveryOrch.Release()
	if code, out := c.do("DELETE", dcPath+"/lab", nil); code != 200 {
		t.Fatalf("delete after the scan: %d %v", code, out)
	}
	// The slot is free again: a scan can start after a delete.
	if !r.discoveryOrch.Reserve() {
		t.Fatal("the delete kept the scan slot")
	}
	r.discoveryOrch.Release()
}

// Task 74 fix round 1 (review RT10): an empty icon from an older client changes nothing (no icon to choose).
func TestDiscoveryCategoryEmptyIconIsNoChange(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	if code, out := c.do("POST", dcPath, map[string]interface{}{"name": "Lab"}); code != 201 {
		t.Fatalf("create: %d %v", code, out)
	}
	if code, out := c.do("PATCH", dcPath+"/lab", map[string]interface{}{"icon": ""}); code != 400 || !strings.Contains(errText(out), "send a new name") {
		t.Errorf("empty icon alone: %d %v", code, out)
	}
	if code, out := c.do("PATCH", dcPath+"/lab", map[string]interface{}{"name": "Bench", "icon": ""}); code != 200 || out["name"] != "Bench" || out["icon"] != "mdi:folder" {
		t.Errorf("rename with an empty icon: %d %v", code, out)
	}
}
