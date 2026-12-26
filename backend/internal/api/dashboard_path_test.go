package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Paths that WHATWG URL parsing could turn into an off-origin URL, or that
// are invisible/ambiguous, are refused on every write that sets one.
var badDashboardPaths = []string{
	`\evil.test`, `/a\b`, "\t/evil.test", "\n//evil.test", "/x\r", "/x\x00", "/x\x7f",
	" /x", "/x ", "/x ",
}

func TestDashboardPathProblem(t *testing.T) {
	for _, p := range badDashboardPaths {
		if store.DashboardAddressProblem(p) == "" {
			t.Errorf("%q accepted", p)
		}
	}
	for _, p := range []string{"/home", "home", "/my dash", "/café", "/a%2Fb", "//x"} {
		if why := store.DashboardAddressProblem(p); why != "" {
			t.Errorf("%q refused: %s", p, why)
		}
	}
}

func TestCreateDashboard_RejectsUnsafePath(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	before := tablesDump(t, db)
	for _, p := range badDashboardPaths {
		code, resp := c.do("POST", "/api/dashboards", map[string]interface{}{"name": "Bad Dash", "path": p})
		if code != 400 || !strings.Contains(resp["error"].(string), "address") {
			t.Errorf("%q: %d %v", p, code, resp)
		}
	}
	assertNothingChanged(t, db, before, "rejected creates")
}

func TestPutDashboard_RejectsUnsafePath(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	before := tablesDump(t, db)
	for _, p := range badDashboardPaths {
		d := v3Body(t, c, "d1")
		d["name"] = "Bad Dash"
		d["path"] = p
		code, resp := v3Put(c, "d1", d, d["revision"])
		if code != 400 || !strings.Contains(resp["error"].(string), "Bad Dash") {
			t.Errorf("%q: %d %v", p, code, resp)
		}
	}
	if got := getView(t, c)["dashboards"].([]interface{})[0].(map[string]interface{})["path"]; got != "/d1" {
		t.Errorf("stored path changed to %v", got)
	}
	assertNothingChanged(t, db, before, "refused saves")
	// A safe path still saves.
	d := v3Body(t, c, "d1")
	d["name"] = "Fine"
	d["path"] = "/my dash"
	if code, resp := v3Put(c, "d1", d, d["revision"]); code != 200 {
		t.Fatalf("safe path: %d %v", code, resp)
	}
}

// badPathFiles are the two files whose last dashboard, "Bad Import", is at address p: an older HOPS 3 export (3.1's) and
// an export of this HOPS (Task 3.12 b9c: no release wrote an older-form file in this HOPS's layout).
func badPathFiles(t *testing.T, p string) map[string][]byte {
	t.Helper()
	cfg := v31CfgOf(t, "v2_basic.v31.json")
	ds := cfg["dashboards"].([]interface{})
	d := ds[len(ds)-1].(map[string]interface{})
	d["path"], d["name"] = p, "Bad Import"
	own := ownFileOf(t, v3CfgOf(t, "v2_basic.v31.json"))
	od := fileDashboards(own)
	last := od[len(od)-1].(map[string]any)
	last["path"], last["name"] = p, "Bad Import"
	return map[string][]byte{"3.1 export": v3ExportOf(t, cfg), "this HOPS's export": fileBytes(t, own)}
}

// The preview refuses an unsafe dashboard address in the import's own words (phase 3.9 b12w), and nothing changes.
func TestImportPreview_RejectsUnsafePathInTheImportsWords(t *testing.T) {
	r, router, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	before, backups := tablesDump(t, db), backupsMade(t, r)
	for _, p := range []string{`\evil.test`, "\n//evil.test", " /x"} {
		for form, data := range badPathFiles(t, p) {
			pcode, presp := c.importFileWith(data, map[string]string{"preview": "true"})
			code, resp := c.importFile(data)
			pmsg, _ := presp["error"].(string)
			msg, _ := resp["error"].(string)
			if pcode != 400 || code != 400 || pmsg == "" || pmsg != msg ||
				!strings.Contains(pmsg, `the address of the dashboard "Bad Import" can't be used`) {
				t.Errorf("%s, %q: preview %d %q, import %d %q: want both 400 in the same words", form, p, pcode, pmsg, code, msg)
			}
		}
	}
	if tablesDump(t, db) != before || backupsMade(t, r) != backups {
		t.Fatal("a refused preview or import changed the stored dashboards or kept a backup")
	}
}

// On the tables (phase 3.9 b12v): an older HOPS 3 export, refused naming the dashboard; nothing changed.
func TestImport_RejectsUnsafePath(t *testing.T) {
	r, router, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	before, backups := tablesDump(t, db), backupsMade(t, r)
	for _, p := range []string{`\evil.test`, "\n//evil.test", " /x"} {
		for form, data := range badPathFiles(t, p) {
			code, resp := c.importFile(data)
			if msg, _ := resp["error"].(string); code != 400 || !strings.Contains(msg, "Bad Import") {
				t.Errorf("%s, %q: %d %v", form, p, code, resp)
			}
		}
	}
	if tablesDump(t, db) != before || backupsMade(t, r) != backups {
		t.Fatal("a refused import changed the stored dashboards or kept a backup")
	}
}

// A dashboard path whose first segment is one of HOPS's own pages or server routes would be
// unreachable (the page or route wins), so it is refused, case-insensitively.
func TestDashboardPathProblem_ReservedSegments(t *testing.T) {
	for _, p := range []string{"/add", "add", "/Settings", "/settings/x", "/admin", "/api", "/icons", "/backgrounds", "/presets", "/_app/x"} {
		if why := store.DashboardAddressProblem(p); !strings.Contains(why, "one of HOPS's own pages") {
			t.Errorf("%q: got %q, want a reserved-path refusal", p, why)
		}
	}
	for _, p := range []string{"/added", "/my-settings", "/apiary", "/home-add", "/helpers", "/home-helper", "/helper"} {
		if why := store.DashboardAddressProblem(p); why != "" {
			t.Errorf("%q refused: %s", p, why)
		}
	}
}

// Review B, M2: the next free address for Discovery's new dashboard and for Duplicate is as released 3.1.0 made
// it: the address itself (made from the name, or typed) when it is free, else -2, -3 … on its end; one of HOPS's own
// pages counts as taken ("Settings" → /settings-2). (A typed address under one of HOPS's pages is refused.)
func TestTheNextFreeAddressIsAsReleased(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	t.Cleanup(r.discoveryOrch.Stop)
	session, csrf := loginTestUserWithCSRF(t, h)
	add := func(newDashboard map[string]any, want string) {
		t.Helper()
		ids := latestRows(t, r, store.NewResult{Name: "Thing " + want, URL: "http://192.0.2.5" + want + "/"})
		code, body := send(t, h, http.MethodPost, scanAddPath, scanAddBody(map[string]any{"newDashboard": newDashboard,
			"newTab": map[string]any{"name": "Found"}}, ids[0]), session, csrf)
		if code != http.StatusOK || body["dashboardPath"] != want {
			t.Fatalf("a new dashboard %v: %d %v, want %s", newDashboard, code, body, want)
		}
	}
	add(map[string]any{"name": "Lab"}, "/lab")
	add(map[string]any{"name": "Lab"}, "/lab-2")
	add(map[string]any{"name": "Lab"}, "/lab-3")
	add(map[string]any{"name": "Settings"}, "/settings-2")
	add(map[string]any{"name": "Admin"}, "/admin-2")
	add(map[string]any{"name": "Admin"}, "/admin-3")
	add(map[string]any{"name": "Kit", "path": "/kit"}, "/kit")
	add(map[string]any{"name": "Kit", "path": "/kit"}, "/kit-2")

	for _, made := range []map[string]any{{"name": "Taken", "path": "/home-copy"}, {"name": "Taken too", "path": "/home-copy-2"}} {
		if code, body := send(t, h, http.MethodPost, "/api/dashboards", made, session, csrf); code != http.StatusOK {
			t.Fatalf("create %v: %d %v", made, code, body)
		}
	}
	code, body := send(t, h, http.MethodPost, "/api/dashboards/d1/duplicate", nil, session, csrf)
	if code != http.StatusOK || body["name"] != "Home (Copy)" || body["path"] != "/home-copy-3" {
		t.Fatalf("duplicate: %d %v, want \"Home (Copy)\" at /home-copy-3", code, body)
	}
}

// The owner's ruling on f2: the next free address compares addresses exactly, letter case included, as released
// 3.1.0 did and as the save's clash check does. Beside /Lab, Discovery's new dashboard "Lab" is at /lab; beside
// /lab, the next is /lab-2. Duplicate beside /Home-Copy makes /home-copy.
func TestTheNextFreeAddressIsCaseExact(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	t.Cleanup(r.discoveryOrch.Stop)
	session, csrf := loginTestUserWithCSRF(t, h)
	for _, made := range []map[string]any{{"name": "Lab upper", "path": "/Lab"}, {"name": "Copy upper", "path": "/Home-Copy"}} {
		if code, body := send(t, h, http.MethodPost, "/api/dashboards", made, session, csrf); code != http.StatusOK {
			t.Fatalf("create %v: %d %v", made, code, body)
		}
	}
	if paths := storedPaths(t, r); !paths["/Lab"] || !paths["/Home-Copy"] {
		t.Fatalf("stored paths %v, want /Lab and /Home-Copy kept as typed", paths)
	}
	add := func(want string) {
		t.Helper()
		ids := latestRows(t, r, store.NewResult{Name: "Thing " + want, URL: "http://192.0.2.5" + want + "/"})
		code, body := send(t, h, http.MethodPost, scanAddPath, scanAddBody(map[string]any{"newDashboard": map[string]any{"name": "Lab"},
			"newTab": map[string]any{"name": "Found"}}, ids[0]), session, csrf)
		if code != http.StatusOK || body["dashboardPath"] != want {
			t.Fatalf("a new dashboard \"Lab\": %d %v, want %s", code, body, want)
		}
	}
	add("/lab")
	add("/lab-2")
	code, body := send(t, h, http.MethodPost, "/api/dashboards/d1/duplicate", nil, session, csrf)
	if code != http.StatusOK || body["path"] != "/home-copy" {
		t.Fatalf("duplicate beside /Home-Copy: %d %v, want /home-copy", code, body)
	}
}

// Importing a dashboard whose path is a HOPS page renames it to the next free path and says so;
// the same path written directly (PUT) is still refused. On the tables (phase 3.9 b12w).
func TestImport_ReservedPathIsRenamedAndReported(t *testing.T) {
	check := func(t *testing.T, resp map[string]interface{}, want string) {
		t.Helper()
		msg, _ := resp["message"].(string)
		if !strings.Contains(msg, "(at "+want+", because ") || !strings.Contains(msg, "is one of HOPS's own pages; its name has the same number)") {
			t.Errorf("message does not report the rename to %s: %q", want, msg)
		}
		if n := pathMoves(resp); n != 1 {
			t.Errorf("addresses said %d times: %q", n, msg)
		}
	}
	t.Run("v2 export", func(t *testing.T) {
		data, err := os.ReadFile("../configdoc/testdata/real_sample.json")
		if err != nil {
			t.Fatal(err)
		}
		var cfg map[string]interface{}
		if err := json.Unmarshal(data, &cfg); err != nil {
			t.Fatal(err)
		}
		cfg["dashboards"].([]interface{})[0].(map[string]interface{})["path"] = "/settings"
		data, _ = json.Marshal(cfg)
		r, router, _ := tablesInstall(t, "v2_basic.v31.json")
		c := newClient(t, router)
		code, resp := c.importFile(data)
		if code != 200 {
			t.Fatalf("import: %d %v", code, resp)
		}
		check(t, resp, "/settings-2")
		if paths := storedPaths(t, r); !paths["/settings-2"] || paths["/settings"] {
			t.Errorf("stored paths %v", paths)
		}
	})

	t.Run("HOPS export", func(t *testing.T) {
		r, router, _ := tablesInstall(t, "v2_basic.v31.json")
		c := newClient(t, router)
		cfg := v31CfgOf(t, "v2_basic.v31.json") // an older HOPS 3 export (3.1's)
		ds := cfg["dashboards"].([]interface{})
		d := ds[len(ds)-1].(map[string]interface{})
		d["path"] = "/Admin"
		d["name"] = "Admin Board"
		pcode, prev := c.importFileWith(v3ExportOf(t, cfg), map[string]string{"preview": "true"})
		if rows, _ := prev["dashboards"].([]any); pcode != 200 || len(rows) == 0 ||
			rows[len(rows)-1].(map[string]any)["addsAs"] != `/admin is one of HOPS's own pages, so it will be "Admin Board (2)" at /Admin-2.` {
			t.Errorf("preview: %d %v, want the last dashboard to move to /Admin-2", pcode, prev)
		}
		code, resp := c.importFile(v3ExportOf(t, cfg))
		if code != 200 {
			t.Fatalf("import: %d %v", code, resp)
		}
		msg := resp["message"].(string)
		if !strings.Contains(msg, "\"Admin Board (2)\" (at /Admin-2, because /admin is one of HOPS's own pages; its name has the same number)") {
			t.Errorf("message: %q", msg)
		}
		if pathMoves(resp) != 1 {
			t.Errorf("addresses said: %q", msg)
		}
		if paths := storedPaths(t, r); !paths["/Admin-2"] || paths["/Admin"] {
			t.Errorf("stored paths %v", paths)
		}
	})

	// An address of several parts can't be opened (the route opens one part): the import gives the dashboard the same
	// address in one part, and says why (Task 5.A3c, owner 2026-12-20). Under a HOPS page, that one part is free.
	for _, c := range []struct{ name, path, now string }{{"several parts", "/home/media", "/home-media"},
		{"several parts under a HOPS page", "/Admin/x", "/Admin-x"}} {
		t.Run(c.name, func(t *testing.T) {
			r, router, _ := tablesInstall(t, "v2_basic.v31.json")
			cl := newClient(t, router)
			cfg := v31CfgOf(t, "v2_basic.v31.json")
			ds := cfg["dashboards"].([]interface{})
			d := ds[len(ds)-1].(map[string]interface{})
			d["path"] = c.path
			d["name"] = "Board"
			why := c.path + ` has a "/" in the middle, which HOPS can't open`
			pcode, prev := cl.importFileWith(v3ExportOf(t, cfg), map[string]string{"preview": "true"})
			if rows, _ := prev["dashboards"].([]any); pcode != 200 || len(rows) == 0 ||
				rows[len(rows)-1].(map[string]any)["addsAs"] != why+`, so it will be "Board" at `+c.now+`.` {
				t.Errorf("preview: %d %v, want the last dashboard to move to %s", pcode, prev, c.now)
			}
			code, resp := cl.importFile(v3ExportOf(t, cfg))
			if code != 200 {
				t.Fatalf("import: %d %v", code, resp)
			}
			msg := resp["message"].(string)
			if !strings.Contains(msg, `"Board" (at `+c.now+`, because `+why+`)`) {
				t.Errorf("message: %q", msg)
			}
			if pathMoves(resp) != 1 {
				t.Errorf("addresses said: %q", msg)
			}
			if paths := storedPaths(t, r); !paths[c.now] || paths[c.path] {
				t.Errorf("stored paths %v", paths)
			}
		})
	}

	// A Homer or Dashy dashboard's address is made from its name (Task 5.A6b, O1), so a Homer file titled "Settings"
	// would be at a HOPS page: the clash rule moves it to the next free name and address, and the result says why. No
	// reserved address is ever stored.
	t.Run("converter (Homer) named like a HOPS page is moved and said", func(t *testing.T) {
		r, router, _ := tablesInstall(t, "v2_basic.v31.json")
		c := newClient(t, router)
		homer := []byte("title: Settings\nservices:\n  - name: Media\n    items:\n      - name: Plex\n        url: https://plex.example\n")
		code, resp := c.importFile(homer)
		if code != 200 {
			t.Fatalf("import: %d %v", code, resp)
		}
		for p := range storedPaths(t, r) {
			if store.DashboardAddressProblem(p) != "" {
				t.Errorf("stored a reserved path %q", p)
			}
		}
		if paths := storedPaths(t, r); !paths["/settings-2"] {
			t.Errorf("stored paths %v, want /settings-2", paths)
		}
		msg := resp["message"].(string)
		if pathMoves(resp) != 1 || !strings.Contains(msg, `"Settings (2)" (at /settings-2, because /settings is one of HOPS's own pages`) {
			t.Errorf("message: %q, want the move to /settings-2 said, and why", msg)
		}
	})

	t.Run("direct PUT still refuses", func(t *testing.T) {
		router, db := setupTestRouter(t)
		c := newClient(t, router)
		seed(t, db)
		d := v3Body(t, c, "d1")
		d["path"] = "/settings"
		code, resp := v3Put(c, "d1", d, d["revision"])
		if code != 400 || !strings.Contains(resp["error"].(string), "one of HOPS's own pages") {
			t.Errorf("%d %v", code, resp)
		}
	})
}

// storedPaths is every dashboard address the tables on r hold, read from an export of them all.
func storedPaths(t *testing.T, r *Router) map[string]bool {
	t.Helper()
	paths := map[string]bool{}
	for _, d := range fileDashboards(exportAllOf(t, r)) {
		paths[fmt.Sprint(d.(map[string]any)["path"])] = true
	}
	return paths
}

// pathMoves counts the dashboards the import result says are at another address than their own (the address in
// brackets after the name; review 3.6c list r10, R10-1).
func pathMoves(resp map[string]interface{}) int {
	msg, _ := resp["message"].(string)
	return strings.Count(msg, " (at /")
}

// Review 3.12 W14: when the address and every numbered one after it are taken, the refusal names the two ends it
// tried, never "every address like".
func TestEveryNumberedAddressTakenNamesBothEnds(t *testing.T) {
	index := []store.IndexEntry{{ID: "d1", Name: "Full", Path: "/full"}}
	for i := 2; i <= 50; i++ {
		index = append(index, store.IndexEntry{ID: fmt.Sprintf("d%d", i), Name: fmt.Sprintf("Full %d", i), Path: fmt.Sprintf("/full-%d", i)})
	}
	_, ae := freeAddressFor(index, "/full")
	if ae == nil || ae.status != http.StatusBadRequest {
		t.Fatalf("every address taken: %+v", ae)
	}
	want := "Not saved: the address /full and the numbered ones after it, /full-2 to /full-50, are all taken. Change the " +
		"address of some of those dashboards on Settings › Dashboards, or delete some there, then try again."
	if got := fmt.Sprint(ae.body["error"]); got != want {
		t.Errorf("words %q, want %q", got, want)
	}
}
