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
		{"name": "Lab", "icon": "javascript:alert(1)"},             // not an icon
		{"name": "Lab", "icon": "/icons/../secret"},                // not an icon
		{"name": "Lab", "icon": "/icons/missing.png"},              // not in the icon library: it would not draw
		{"name": "Lab", "icon": "not-a-packaged-icon"},             // no such packaged icon
		{"name": "Lab", "icon": "mdi:nope-not-an-icon"},            // well formed, but no such icon: it would draw nothing
		{"name": "Lab", "icon": "mdi:" + strings.Repeat("a", 101)}, // longer than any icon name
		{"name": "media", "icon": "mdi:flask"},                     // a built-in's name
		{"name": "", "icon": "mdi:flask"},                          // empty
		{"name": strings.Repeat("x", 101), "icon": "mdi:x"},        // too long
	} {
		if code, out := c.do("POST", dcPath, bad); code != 400 || errText(out) == "" {
			t.Errorf("create %v: %d %v", bad, code, out)
		}
	}
	// Owner ruling AI3: your categories have icons again; the one chosen is kept and shown.
	code, out = c.do("POST", dcPath, map[string]interface{}{"name": "Lab", "icon": "MDI:Flask"})
	if code != 201 || out["slug"] != "lab" || out["name"] != "Lab" || out["builtin"] != false || out["icon"] != "mdi:flask" {
		t.Fatalf("create: %d %v", code, out)
	}
	// None chosen, or "": no icon (Task 87: a category's icon is optional).
	if code, out := c.do("POST", dcPath, map[string]interface{}{"name": "Plain"}); code != 201 || out["icon"] != "" {
		t.Errorf("create without an icon: %d %v", code, out)
	}
	if code, out := c.do("POST", dcPath, map[string]interface{}{"name": "Bare", "icon": ""}); code != 201 || out["icon"] != "" {
		t.Errorf("create with an empty icon: %d %v", code, out)
	}
	if code, out := c.do("POST", dcPath, map[string]interface{}{"name": "Slug", "icon": "proxmox"}); code != 201 || out["icon"] != "/api/icons/dashboard/proxmox.svg" {
		t.Errorf("a packaged slug becomes its picture: %d %v", code, out)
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

	// Edit (name and icon): yours only, and the icon is checked as on create.
	if code, out := c.do("PATCH", dcPath+"/lab", map[string]interface{}{"name": "Home lab", "icon": "mdi:test-tube"}); code != 200 || out["name"] != "Home lab" || out["icon"] != "mdi:test-tube" {
		t.Fatalf("edit: %d %v", code, out)
	}
	if code, out := c.do("PATCH", dcPath+"/lab", map[string]interface{}{"icon": "javascript:alert(1)"}); code != 400 || !strings.Contains(errText(out), "can't be used for a category") {
		t.Errorf("edit with a bad icon: %d %v", code, out)
	}
	if code, out := c.do("PATCH", dcPath+"/lab", map[string]interface{}{"icon": "mdi:flask"}); code != 200 || out["name"] != "Home lab" || out["icon"] != "mdi:flask" {
		t.Errorf("icon only: %d %v", code, out)
	}
	_, out = c.do("GET", dcPath, nil)
	if got := catBySlug(t, out, "lab")["icon"]; got != "mdi:flask" {
		t.Errorf("the list shows the stored icon: %v", got)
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
	// The folder has your category's icon (an image is the folder's iconUrl).
	if f := folders["Home lab"]; f == nil || f["icon"] != "mdi:flask" || len(contentKids(f)) != 1 {
		t.Errorf("Home lab folder: %v", f)
	}
	if f := folders["Rack"]; f == nil || f["iconUrl"] != "/api/icons/dashboard/proxmox.svg" || f["icon"] != nil {
		t.Errorf("Rack folder: %v", f)
	}
	if f := folders["Other"]; f == nil || len(contentKids(f)) != 1 {
		t.Errorf("Other folder (the unknown category): %v", f)
	}
}

// Task 87: Add to dashboard from a category with no icon makes a folder with no icon (no icon and no
// iconUrl: never a folder icon put in its place), and the dashboard is still a valid one.
func TestPromoteFromCategoryWithNoIconMakesFolderWithNoIcon(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	scanID, rid := seedScan(t, db)
	if code, out := c.do("POST", dcPath, map[string]interface{}{"name": "Plain", "icon": ""}); code != 201 || out["icon"] != "" {
		t.Fatalf("create: %d %v", code, out)
	}
	if _, err := db.Exec(`UPDATE scan_results SET category = 'plain' WHERE id = ?`, rid); err != nil {
		t.Fatal(err)
	}
	code, resp := c.do("POST", "/api/discovery/scans/"+scanID+"/promote", map[string]interface{}{
		"target": map[string]interface{}{"dashboardId": "d1", "tabId": "t1"}, "resultIds": []string{rid}})
	if code != 200 {
		t.Fatalf("promote: %d %v", code, resp)
	}
	d := storedDash(t, db, "d1")
	assertCurrentDashboard(t, d)
	var f configdoc.Obj
	for _, k := range d["tabs"].([]any)[0].(configdoc.Obj)["root"].(configdoc.Obj)["children"].([]any) {
		if m := k.(configdoc.Obj); m["kind"] == "folder" && m["name"] == "Plain" {
			f = m
		}
	}
	if f == nil || len(contentKids(f)) != 1 {
		t.Fatalf("Plain folder: %v", f)
	}
	if _, has := f["icon"]; has {
		t.Errorf("the folder has an icon: %v", f["icon"])
	}
	if _, has := f["iconUrl"]; has {
		t.Errorf("the folder has an iconUrl: %v", f["iconUrl"])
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

// Task 87: a category's icon is optional. On edit a missing icon changes nothing and "" clears it.
func TestDiscoveryCategoryIconIsOptional(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	if code, out := c.do("POST", dcPath, map[string]interface{}{"name": "Lab", "icon": "mdi:flask"}); code != 201 {
		t.Fatalf("create: %d %v", code, out)
	}
	if code, out := c.do("PATCH", dcPath+"/lab", map[string]interface{}{"name": "Bench"}); code != 200 || out["name"] != "Bench" || out["icon"] != "mdi:flask" {
		t.Errorf("rename without an icon: %d %v", code, out)
	}
	if code, out := c.do("PATCH", dcPath+"/lab", map[string]interface{}{"icon": ""}); code != 200 || out["icon"] != "" {
		t.Errorf("clear the icon: %d %v", code, out)
	}
	_, out := c.do("GET", dcPath, nil)
	if got := catBySlug(t, out, "lab")["icon"]; got != "" {
		t.Errorf("cleared icon listed as %v", got)
	}
	if code, out := c.do("PATCH", dcPath+"/lab", map[string]interface{}{"icon": "mdi:flask"}); code != 200 || out["icon"] != "mdi:flask" {
		t.Errorf("give it an icon again: %d %v", code, out)
	}
}

// A category stored with no icon is listed with none: never a folder put in its place.
func TestDiscoveryCategoryWithoutStoredIconHasNone(t *testing.T) {
	h, db := setupTestRouter(t)
	c := newClient(t, h)
	if _, err := db.Exec(`INSERT INTO discovery_categories (slug, name, icon, created_at) VALUES ('bare', 'Bare', '', '2026-11-18T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	_, out := c.do("GET", dcPath, nil)
	if got := catBySlug(t, out, "bare")["icon"]; got != "" {
		t.Errorf("no stored icon: %v", got)
	}
	if code, out := c.do("PATCH", dcPath+"/bare", map[string]interface{}{"icon": "mdi:flask"}); code != 200 || out["icon"] != "mdi:flask" {
		t.Errorf("edited: %d %v", code, out)
	}
}

// A very long icon name is refused without being echoed back in full.
func TestDiscoveryCategoryLongIconNotEchoed(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	long := "a" + strings.Repeat("-a", 20000) + ":b"
	code, out := c.do("POST", dcPath, map[string]interface{}{"name": "Lab", "icon": long})
	if code != 400 || len(errText(out)) > 300 || !strings.Contains(errText(out), "…") {
		t.Errorf("long icon: %d %d chars", code, len(errText(out)))
	}
}

// Deleting an icon-library picture that a detector category, a detector or an icon fingerprint shows asks first, listing
// them (Task 80 fix round 1, C6); the usage list says so too.
func TestIconInUseByDiscoveryIsListed(t *testing.T) {
	h, db := setupTestRouter(t)
	c := newClient(t, h)
	if _, err := db.Exec(`INSERT INTO icons (id, name, icon, category_id, image_url) VALUES ('lab-pic','Lab pic','', 'uploads','/icons/lab-pic.png')`); err != nil {
		t.Fatal(err)
	}
	if code, out := c.do("POST", dcPath, map[string]interface{}{"name": "Lab", "icon": "/icons/lab-pic.png"}); code != 201 {
		t.Fatalf("category: %d %v", code, out)
	}
	if code, out := c.do("POST", "/api/discovery/detectors", map[string]interface{}{"name": "Lab app", "ports": []int{8123}, "titleContains": []string{"Lab"}, "icon": "/icons/lab-pic.png"}); code != 201 {
		t.Fatalf("detector: %d %v", code, out)
	}
	if code, out := c.do("POST", fpPath, map[string]interface{}{"hash": 4243, "name": "Lab print", "category": "other", "icon": "/icons/lab-pic.png"}); code != 201 {
		t.Fatalf("fingerprint: %d %v", code, out)
	}
	code, out := c.do("DELETE", "/api/icons/lab-pic", nil)
	if code != 409 {
		t.Fatalf("delete: %d %v", code, out)
	}
	kinds := map[string]string{}
	for _, u := range out["usage"].([]interface{}) {
		m := u.(map[string]interface{})
		kinds[m["kind"].(string)] = m["name"].(string)
	}
	if kinds["detector-category"] != "Lab" || kinds["detector"] != "Lab app" || kinds["fingerprint"] != "Lab print" {
		t.Errorf("usage: %v", out["usage"])
	}
	_, out = c.do("GET", "/api/icons/usage", nil)
	if uses, _ := out["icons"].(map[string]interface{})["lab-pic"].([]interface{}); len(uses) != 3 {
		t.Errorf("usage list: %v", out["icons"])
	}
}
