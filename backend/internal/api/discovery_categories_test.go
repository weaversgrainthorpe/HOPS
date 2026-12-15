package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The Discovery categories on the tables (phase 3.7b step b13): the list with each category's icon (a pointer, with
// its entry) and what uses it, Add category, Edit… and Delete, each change backed up first (D1 "a").

const dcPath = "/api/discovery/categories"

// dcItem is the address of the category ref (path-escaped).
func dcItem(ref string) string { return dcPath + "/" + url.PathEscape(ref) }

// listedCategory is the category ref in the list, or nil.
func listedCategory(t *testing.T, c *apiClient, ref string) map[string]any {
	t.Helper()
	code, out := c.do(http.MethodGet, dcPath, nil)
	if code != http.StatusOK {
		t.Fatalf("the list: %d %v", code, out)
	}
	for _, x := range listOf(out, "categories") {
		if x["ref"] == ref {
			return x
		}
	}
	return nil
}

// addCategory adds a category of yours and answers its ref.
func addCategory(t *testing.T, c *apiClient, name, icon string) string {
	t.Helper()
	code, out := c.do(http.MethodPost, dcPath, map[string]any{"name": name, "icon": icon})
	ref, _ := out["ref"].(string)
	if code != http.StatusCreated || !strings.HasPrefix(ref, "yours:") {
		t.Fatalf("Add category %q: %d %v", name, code, out)
	}
	return ref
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

// The list: HOPS's built-ins (each with its icon's entry), then yours; what uses each is counted.
func TestTheDiscoveryCategoriesAreReadFromTheTables(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	code, out := c.do(http.MethodGet, dcPath, nil)
	if code != http.StatusOK {
		t.Fatalf("the list: %d %v", code, out)
	}
	if _, has := out["usesError"]; has {
		t.Fatalf("usesError on a sound database: %v", out["usesError"])
	}
	media := listedCategory(t, c, "media")
	icon, _ := media["icon"].(map[string]any)
	uses, _ := media["uses"].(map[string]any)
	if media == nil || media["name"] != "Media" || media["builtIn"] != true || icon["ref"] != "mdi:play-circle" ||
		uses == nil || uses["detectors"].(float64) < 1 || uses["results"] != float64(0) {
		t.Fatalf("Media = %v", media)
	}
	if code, out := c.do(http.MethodPut, dcPath, nil); code != http.StatusMethodNotAllowed {
		t.Errorf("PUT on the list: %d %v", code, out)
	}
	for _, p := range []string{dcPath + "/", dcPath + "/a/b"} {
		if code, out := c.do(http.MethodDelete, p, nil); code != http.StatusNotFound {
			t.Errorf("DELETE %s: %d %v", p, code, out)
		}
	}
	if code, out := c.do(http.MethodGet, dcItem("media"), nil); code != http.StatusMethodNotAllowed {
		t.Errorf("GET one category: %d %v", code, out)
	}
}

// Add category, Edit… and Delete, each with a backup first; the icon is a pointer (a built-in icon's key, a
// packaged app icon, No icon, none chosen), checked as the Icons and Backgrounds categories' are.
func TestADiscoveryCategoryIsAddedEditedAndDeletedWithABackupFirst(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	before := backupsMade(t, r)
	lab := addCategory(t, c, "Lab", "mdi:flask")
	rack := addCategory(t, c, "Rack", "app:proxmox")
	plain := addCategory(t, c, "Plain", "")
	for ref, want := range map[string][3]string{lab: {"Lab", "mdi:flask", ""}, rack: {"Rack", "app:proxmox", "/api/icons/dashboard/proxmox.svg"},
		plain: {"Plain", "", ""}} {
		got := listedCategory(t, c, ref)
		icon, _ := got["icon"].(map[string]any)
		if got == nil || got["name"] != want[0] || got["builtIn"] != false || icon["ref"] != want[1] || fmt_(icon["address"]) != want[2] {
			t.Errorf("%s listed as %v, want %v", ref, got, want)
		}
	}
	// Edit…: the name and the icon, either alone; "none" is No icon, "" none chosen.
	if code, out := c.do(http.MethodPatch, dcItem(lab), map[string]any{"name": "Home lab", "icon": "mdi:test-tube"}); code != http.StatusOK || out["ok"] != true {
		t.Fatalf("Edit…: %d %v", code, out)
	}
	if got := listedCategory(t, c, lab); got["name"] != "Home lab" || fmt.Sprint(got["icon"]) != "map[ref:mdi:test-tube]" {
		t.Fatalf("after Edit…: %v", got)
	}
	if code, out := c.do(http.MethodPatch, dcItem(lab), map[string]any{"icon": "none"}); code != http.StatusOK {
		t.Fatalf("No icon: %d %v", code, out)
	}
	if got := listedCategory(t, c, lab); got["name"] != "Home lab" || got["noIcon"] != true {
		t.Fatalf("after No icon: %v", got)
	}
	if code, out := c.do(http.MethodPatch, dcItem(lab), map[string]any{"name": "Bench"}); code != http.StatusOK {
		t.Fatalf("a new name alone: %d %v", code, out)
	}
	if got := listedCategory(t, c, lab); got["name"] != "Bench" || got["noIcon"] != true {
		t.Fatalf("a name alone changed the icon: %v", got)
	}
	if code, out := c.do(http.MethodPatch, dcItem(lab), map[string]any{"icon": ""}); code != http.StatusOK {
		t.Fatalf("no icon chosen: %d %v", code, out)
	}
	if got := listedCategory(t, c, lab); got["noIcon"] != nil || fmt.Sprint(got["icon"]) != "map[ref:]" {
		t.Fatalf("after clearing the icon: %v", got)
	}
	if code, out := c.do(http.MethodDelete, dcItem(rack), nil); code != http.StatusOK || out["moved"] != float64(0) {
		t.Fatalf("Delete: %d %v", code, out)
	}
	if listedCategory(t, c, rack) != nil {
		t.Fatal("the deleted category is still listed")
	}
	// 3 adds, 4 edits, 1 delete: 8 backups (owner, 2026-12-11, D1 "a": a category is yours).
	if n := backupsMade(t, r) - before; n != 8 {
		t.Errorf("%d backups made by 8 category changes, want 8", n)
	}
	for _, p := range []struct {
		method string
		body   any
	}{{http.MethodPatch, map[string]any{"name": "Gone"}}, {http.MethodDelete, nil}} {
		if code, out := c.do(p.method, dcItem(rack), p.body); code != http.StatusBadRequest || !strings.Contains(errText(out), "that category isn't there any more. Reload the page") {
			t.Errorf("%s of a deleted category: %d %v", p.method, code, out)
		}
	}
	// A refused change keeps no backup.
	if n := backupsMade(t, r) - before; n != 8 {
		t.Errorf("refused changes kept backups: %d", n-8)
	}
	if code, out := c.do(http.MethodPatch, dcItem(lab), map[string]any{}); code != http.StatusBadRequest {
		t.Errorf("Edit… with nothing to change: %d %v", code, out)
	}
	if code, out := c.do(http.MethodPost, dcPath, map[string]any{"icon": "mdi:flask"}); code != http.StatusBadRequest {
		t.Errorf("Add category with no name: %d %v", code, out)
	}
}

// A refusal says what to change in plain words and writes nothing: never a raw error, a table or a code.
func TestADiscoveryCategoryChangeIsRefusedInPlainWords(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	lab := addCategory(t, c, "Lab", "")
	before := tableCount(t, r.storeDB, `SELECT count(*) FROM discovery_categories`)
	for _, tc := range []struct {
		name, method, path string
		body               map[string]any
		want               string
	}{
		{"an icon HOPS doesn't have", http.MethodPost, dcPath, map[string]any{"name": "Rack", "icon": "mdi:nope-not-an-icon"}, "the icon you chose isn't one HOPS has or one of yours"},
		// R3.3 Q3's rule for a category: an icon in the old library is no icon HOPS has.
		{"an old library picture", http.MethodPost, dcPath, map[string]any{"name": "Rack", "icon": "/icons/old1.png"}, "the icon you chose isn't one HOPS has or one of yours"},
		{"not an icon", http.MethodPost, dcPath, map[string]any{"name": "Rack", "icon": "javascript:alert(1)"}, "the icon you chose isn't one HOPS has or one of yours"},
		{"an icon of yours that isn't there", http.MethodPost, dcPath, map[string]any{"name": "Rack", "icon": "yours:999"}, "the icon you chose isn't one HOPS has or one of yours"},
		{"a built-in's name", http.MethodPost, dcPath, map[string]any{"name": "media"}, `there is already a category called "media"`},
		{"a name of yours", http.MethodPost, dcPath, map[string]any{"name": "LAB"}, `there is already a category called "LAB"`},
		{"no name", http.MethodPost, dcPath, map[string]any{"name": "  "}, "Couldn't"},
		{"a name too long", http.MethodPost, dcPath, map[string]any{"name": strings.Repeat("x", 101)}, "Couldn't"},
		{"a built-in's Edit…", http.MethodPatch, dcItem("media"), map[string]any{"name": "Films"}, "it is one of HOPS's built-in categories, which can't be renamed, changed or deleted"},
		{"a built-in's Delete", http.MethodDelete, dcItem("media") + "?moveTo=other", nil, "it is one of HOPS's built-in categories"},
		{"an icon HOPS doesn't have, on Edit…", http.MethodPatch, dcItem(lab), map[string]any{"icon": "/icons/old1.png"}, "the icon you chose isn't one HOPS has or one of yours"},
	} {
		code, out := c.do(tc.method, tc.path, tc.body)
		msg := errText(out)
		if code != http.StatusBadRequest || !strings.HasPrefix(msg, "Couldn't ") || !strings.Contains(msg, tc.want) {
			t.Errorf("%s: %d %q, want 400 saying %q", tc.name, code, msg, tc.want)
		}
		for _, raw := range []string{"constraint", "discovery_categories", "sql", "unique", "yours:"} {
			if strings.Contains(strings.ToLower(msg), raw) {
				t.Errorf("%s: the refusal shows %q: %q", tc.name, raw, msg)
			}
		}
	}
	if n := tableCount(t, r.storeDB, `SELECT count(*) FROM discovery_categories`); n != before {
		t.Errorf("refused changes wrote %d categories", n-before)
	}
	if got := listedCategory(t, c, lab); got["name"] != "Lab" || fmt.Sprint(got["icon"]) != "map[ref:]" {
		t.Errorf("a refused Edit… changed it: %v", got)
	}
}

// What uses a category of yours (a detector given it on the Detectors page, b12's owed case, and the latest scan's
// results) is counted; Delete asks where they go, then moves them all.
func TestADiscoveryCategoryInUseIsCountedAndItsUsesMovedOnDelete(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	lab := addCategory(t, c, "Lab", "mdi:flask")
	// A detector of yours saved in a category of yours (b12: refused while the list still sent old names).
	code, out := c.do(http.MethodPost, detectorsPath, detectorBody("Lab thing", func(b map[string]any) { b["category"] = lab }))
	if code != http.StatusCreated {
		t.Fatalf("a detector in Lab: %d %v", code, out)
	}
	det := out["ref"].(string)
	if d := listedDetector(t, c, det); d["category"] != lab {
		t.Fatalf("the detector's category: %v", d)
	}
	latestRows(t, r, store.NewResult{Name: "One", URL: "http://192.0.2.5/", Category: lab},
		store.NewResult{Name: "Two", URL: "http://192.0.2.6/", Category: lab}, store.NewResult{Name: "Other one", URL: "http://192.0.2.7/"})
	if uses, _ := listedCategory(t, c, lab)["uses"].(map[string]any); fmt.Sprint(uses) != "map[detectors:1 results:2]" {
		t.Fatalf("Lab's uses: %v", uses)
	}
	code, out = c.do(http.MethodDelete, dcItem(lab), nil)
	if code != http.StatusBadRequest || !strings.Contains(errText(out), "it has 1 detector and 2 scan results. Choose where they go, then delete the category") {
		t.Fatalf("Delete in use: %d %v", code, out)
	}
	if code, out := c.do(http.MethodDelete, dcItem(lab)+"?moveTo="+url.QueryEscape(lab), nil); code != http.StatusBadRequest ||
		!strings.Contains(errText(out), "not the one you are deleting") {
		t.Errorf("moved to itself: %d %v", code, out)
	}
	if code, out := c.do(http.MethodDelete, dcItem(lab)+"?moveTo=media", nil); code != http.StatusOK || out["moved"] != float64(3) {
		t.Fatalf("Delete into Media: %d %v", code, out)
	}
	if d := listedDetector(t, c, det); d["category"] != "media" {
		t.Errorf("the detector after the delete: %v", d)
	}
	if uses, _ := listedCategory(t, c, "media")["uses"].(map[string]any); uses["results"] != float64(2) {
		t.Errorf("Media's uses after the move: %v", uses)
	}
}

// A category is never deleted while a scan runs: the scan keeps filing results in the categories its detectors had
// when it started. The refusal says what holds Discovery: a scan, a file's check, or (nothing running in the
// tables: a start or another change in between) HOPS busy for a moment (N9, review 3.7b).
func TestADiscoveryCategoryIsNotDeletedWhileAScanRuns(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	lab := addCategory(t, c, "Lab", "")
	if !r.discoveryOrch.Reserve() {
		t.Fatal("reserve")
	}
	tables := store.ScanSink{DB: r.storeDB}
	for _, tc := range []struct {
		what  string
		setUp func()
		want  string
	}{
		{"nothing running in the tables", func() {}, "HOPS is busy with Discovery for a moment. Try again."},
		{"a scan", func() { startedInTables(t, tables) }, "A scan is running. Delete this category when it finishes."},
		{"a file's check", func() { fileCheckInTables(t, tables) },
			"HOPS is checking the addresses in a file. Delete this category when that check finishes."},
	} {
		tc.setUp()
		code, out := c.do(http.MethodDelete, dcItem(lab), nil)
		if code != http.StatusConflict || errText(out) != tc.want {
			t.Errorf("delete while busy, %s: %d %v, want %q", tc.what, code, out, tc.want)
		}
	}
	if err := tables.Clear(context.Background()); err != nil {
		t.Fatal(err)
	}
	r.discoveryOrch.Release()
	if code, out := c.do(http.MethodDelete, dcItem(lab), nil); code != http.StatusOK {
		t.Fatalf("delete after the scan: %d %v", code, out)
	}
	if !r.discoveryOrch.Reserve() {
		t.Fatal("the delete kept the scan slot")
	}
	r.discoveryOrch.Release()
}

// A category given one of your icons by its pointer draws it from the list's entry, and that icon is in use by it
// (Settings › Icons says so, and its Delete asks).
func TestADiscoveryCategorysIconOfYoursIsDrawnAndInUse(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	added, err := store.NewPictures(filepath.Join(r.config.DataDir, "pictures")).AddIcon(context.Background(), r.storeDB,
		store.NewPicture{AddedBy: store.AddedByUpload, Bytes: pngBytes(t), Name: "Lab pic"})
	if err != nil {
		t.Fatal(err)
	}
	lab := addCategory(t, c, "Lab", added.Ref)
	icon, _ := listedCategory(t, c, lab)["icon"].(map[string]any)
	if icon["ref"] != added.Ref || !strings.HasPrefix(fmt_(icon["address"]), "/pictures/") || icon["name"] != "Lab pic" {
		t.Fatalf("the category's icon: %v", icon)
	}
	_, usage := c.do(http.MethodGet, "/api/icons/usage", nil)
	if s := fmt.Sprint(usage["uses"]); !strings.Contains(s, "kind:detector-category name:Lab") || !strings.Contains(s, "ref:"+added.Ref) {
		t.Errorf("the icon's uses don't name the category: %v", usage)
	}
	if code, out := c.do(http.MethodDelete, "/api/icons/"+url.PathEscape(added.Ref), nil); code != http.StatusConflict ||
		!strings.Contains(errText(out), `is used by the Discovery category "Lab"`) {
		t.Errorf("deleting the category's icon: %d %v", code, out)
	}
}

// What uses each category couldn't be counted (a damaged detector): the list still comes, for every Category
// drop-down, with the uses unknown (absent, never 0) and said in plain words.
func TestDiscoveryCategoryUsesThatCantBeCountedAreSaidNeverZero(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	if _, err := r.storeDB.Exec(`INSERT INTO detectors (builtin_key, created_at, updated_at) VALUES ('core/plex', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.storeDB.Exec(`INSERT INTO detector_ports (detector_id, port) SELECT id, 80 FROM detectors WHERE builtin_key = 'core/plex'`); err != nil {
		t.Fatal(err)
	}
	code, out := c.do(http.MethodGet, dcPath, nil)
	if code != http.StatusOK || len(listOf(out, "categories")) == 0 {
		t.Fatalf("the list: %d %v", code, out)
	}
	if msg, _ := out["usesError"].(string); !strings.HasPrefix(msg, "Couldn't count what uses each category.") || strings.Contains(msg, "port") {
		t.Errorf("usesError = %q", msg)
	}
	for _, x := range listOf(out, "categories") {
		if _, has := x["uses"]; has {
			t.Errorf("%v: uses sent though they couldn't be counted", x["ref"])
		}
	}
}

// The list unreadable is the can't-load answer in plain words, never fewer categories.
func TestDiscoveryCategoriesThatCantBeReadAreSaid(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	if _, err := r.storeDB.Exec(`ALTER TABLE discovery_categories RENAME TO dc_gone`); err != nil {
		t.Fatal(err)
	}
	code, out := c.do(http.MethodGet, dcPath, nil)
	msg := errText(out)
	if code != http.StatusInternalServerError || !strings.HasPrefix(msg, "Couldn't read the Discovery categories. Reload the page") || out["categories"] != nil {
		t.Fatalf("an unreadable list: %d %v", code, out)
	}
	if strings.Contains(msg, "discovery_categories") || strings.Contains(msg, "dc_gone") {
		t.Errorf("the words name a table: %q", msg)
	}
}

// Without the tables (a router built without them) every route says so, never an empty list.
func TestDiscoveryCategoriesWithoutTheTablesAreSaid(t *testing.T) {
	h, _ := setupOldHarnessForB5e(t)
	c := newClient(t, h)
	for _, p := range []struct{ method, path string }{{http.MethodGet, dcPath}, {http.MethodPost, dcPath}, {http.MethodPatch, dcItem("yours:1")}} {
		code, out := c.do(p.method, p.path, map[string]any{"name": "Lab"})
		if code != http.StatusInternalServerError || !strings.HasPrefix(errText(out), "Couldn't ") || out["categories"] != nil {
			t.Errorf("%s %s: %d %v", p.method, p.path, code, out)
		}
	}
}
