package api

import (
	"fmt"
	"image/color"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Phase 3.3 (controller's ruling, 2026-12-03): what the old Add's tests checked that the live Add (promoteInTables)
// does too, checked on the tables; and that the running app never reaches the old Add.

var labTab = map[string]any{"dashboardId": "lab", "tabId": "lab-main"}

// With the tables, an Add never reaches the old code: the old document is untouched, no mark is written in the
// old copy, and the tiles are on the tables.
func TestTablesDiscoveryAddNeverReachesTheOldPath(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	path := addScan(t, r, &discovery.Result{SuggestedName: "Thing", SuggestedURL: "http://10.0.0.5"})
	session, csrf := loginTestUserWithCSRF(t, h)
	oldDoc := storedDocJSON(t, r.db)
	var marksBefore int
	if err := r.db.QueryRow(`SELECT count(*) FROM scan_results WHERE curate_state = ?`, discovery.CuratePromoted).Scan(&marksBefore); err != nil {
		t.Fatal(err)
	}
	if code, body := send(t, h, http.MethodPost, path, addBody(labTab, "result-1"), session, csrf); code != http.StatusOK {
		t.Fatalf("add: %d %v", code, body)
	}
	if storedDocJSON(t, r.db) != oldDoc {
		t.Fatal("the Add wrote the old document")
	}
	var marks int
	if err := r.db.QueryRow(`SELECT count(*) FROM scan_results WHERE curate_state = ?`, discovery.CuratePromoted).Scan(&marks); err != nil || marks != marksBefore {
		t.Fatalf("the Add wrote %d marks (%v)", marks-marksBefore, err)
	}
	if len(newTiles(assembled(t, r, "lab"), &store.Dashboard{})) == 0 {
		t.Fatal("no tile on the tables")
	}
}

// Every Edit… change the row holds is the tile's: name, address, description, open mode, size, icon (a built-in
// picked over the found picture), icon background, away address, the status check with its rules, colour, the
// opacities and text colour; No icon stays No icon.
func TestTablesDiscoveryAddAppliesEachOverride(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	path := addScan(t, r,
		&discovery.Result{SuggestedName: "pve", SuggestedURL: "http://10.0.0.5", SuggestedIcon: "proxmox", CurateOverrides: map[string]interface{}{
			"edited": true, "name": "Hypervisor", "url": "https://pve.example.lan:8006/",
			"description": "The cluster", "openMode": "iframe", "size": "large",
			"icon": "mdi:server", "iconUrl": "", "iconBgColor": "#112233",
			"awayUrl":     "https://pve.example.invalid/",
			"statusCheck": map[string]interface{}{"enabled": true, "timeoutSeconds": float64(7), "upCodes": "200-399", "mustContain": "Proxmox"},
			"color":       "#336699", "opacity": 0.8, "textOpacity": 0.9, "iconOpacity": 0.7, "textColor": "light",
		}},
		&discovery.Result{SuggestedName: "Bare", SuggestedURL: "http://10.0.0.6", SuggestedIcon: "proxmox", CurateOverrides: map[string]interface{}{"noIcon": true}})
	session, csrf := loginTestUserWithCSRF(t, h)
	before := assembled(t, r, "lab")
	if code, body := send(t, h, http.MethodPost, path, addBody(labTab, "result-1", "result-2"), session, csrf); code != http.StatusOK {
		t.Fatalf("add: %d %v", code, body)
	}
	tiles := newTiles(assembled(t, r, "lab"), before)
	if len(tiles) != 2 {
		t.Fatalf("tiles: %+v", tiles)
	}
	it, l := tiles[0], tiles[0].Link
	f := func(p *float64) float64 {
		if p == nil {
			return -1
		}
		return *p
	}
	if it.Name != "Hypervisor" || l.URL != "https://pve.example.lan:8006/" || it.Description != "The cluster" || l.OpenMode != "iframe" ||
		it.Size != "large" || it.Icon != "mdi:server" || it.IconBgColor != "#112233" || l.AwayURL != "https://pve.example.invalid/" ||
		it.Color != "#336699" || f(it.Opacity) != 0.8 || f(it.TextOpacity) != 0.9 || f(it.IconOpacity) != 0.7 || it.TextColor != "light" {
		t.Fatalf("the tile: %+v %+v", it, l)
	}
	if !l.StatusCheck || l.TimeoutSeconds == nil || *l.TimeoutSeconds != 7 || l.MustContain != "Proxmox" ||
		!slices.Equal(l.UpCodes, []store.CodeRange{{From: 200, To: 399}}) {
		t.Fatalf("the status check: %+v", l)
	}
	if tiles[1].Icon != "none" {
		t.Fatalf("No icon became %q", tiles[1].Icon)
	}
}

// A row an older page stored with a setting HOPS doesn't know, or one of the wrong kind, is refused at Add,
// naming the row and the dialog's label; nothing is added.
func TestTablesDiscoveryAddRefusesABadOverride(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	path := addScan(t, r,
		&discovery.Result{SuggestedName: "Odd", SuggestedURL: "http://10.0.0.5", CurateOverrides: map[string]interface{}{"mystery": "x"}},
		&discovery.Result{SuggestedName: "Wrong", SuggestedURL: "http://10.0.0.6", CurateOverrides: map[string]interface{}{"size": float64(3)}},
		&discovery.Result{SuggestedName: "Bad check", SuggestedURL: "http://10.0.0.7", CurateOverrides: map[string]interface{}{
			"statusCheck": map[string]interface{}{"enabled": true, "upCodes": "nonsense"}}})
	session, csrf := loginTestUserWithCSRF(t, h)
	before := tablesDump(t, db)
	for id, want := range map[string]string{"result-1": `"Odd" at http://10.0.0.5`, "result-2": `"Wrong" at http://10.0.0.6`, "result-3": `"Bad check" at http://10.0.0.7`} {
		code, body := send(t, h, http.MethodPost, path, addBody(labTab, id), session, csrf)
		if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(body["error"]), want) {
			t.Errorf("%s: %d %v", id, code, body)
		}
	}
	if tablesDump(t, db) != before {
		t.Fatal("a refused Add changed something")
	}
}

// With no folder picked: one folder per category, named and iconned from your category (a built-in icon as its key,
// a packaged one as app:<name>), the AI category's own, and a category that no longer exists files under Other;
// a category with no icon makes a folder with no icon. A second Add appends to the same folder.
func TestTablesDiscoveryAddFoldersPerCategory(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	session, csrf := loginTestUserWithCSRF(t, h)
	for _, c := range []map[string]any{{"name": "Home lab", "icon": "mdi:flask"}, {"name": "Rack", "icon": "/api/icons/dashboard/proxmox.svg"},
		{"name": "Plain", "icon": ""}} {
		if code, out := send(t, h, http.MethodPost, dcPath, c, session, csrf); code != http.StatusCreated {
			t.Fatalf("category %v: %d %v", c, code, out)
		}
	}
	path := addScan(t, r,
		&discovery.Result{SuggestedName: "A", SuggestedURL: "http://10.0.0.5", Category: "home-lab"},
		&discovery.Result{SuggestedName: "B", SuggestedURL: "http://10.0.0.6", Category: "rack"},
		&discovery.Result{SuggestedName: "C", SuggestedURL: "http://10.0.0.7", Category: "old-gone"},
		&discovery.Result{SuggestedName: "D", SuggestedURL: "http://10.0.0.8", Category: discovery.CategoryAI},
		&discovery.Result{SuggestedName: "E", SuggestedURL: "http://10.0.0.9", Category: "plain"},
		&discovery.Result{SuggestedName: "F", SuggestedURL: "http://10.0.0.10", Category: "home-lab"})
	if code, body := send(t, h, http.MethodPost, path, addBody(labTab, "result-1", "result-2", "result-3", "result-4", "result-5"), session, csrf); code != http.StatusOK {
		t.Fatalf("add: %d %v", code, body)
	}
	folders := func() map[string]*store.Item {
		out := map[string]*store.Item{}
		for _, it := range assembled(t, r, "lab").Tabs[0].Items {
			if it.Folder != nil && it.ID != "lf" {
				out[it.Name] = it
			}
		}
		return out
	}
	got := folders()
	for name, want := range map[string]struct{ icon, tile string }{"Home lab": {"mdi:flask", "A"}, "Rack": {"app:proxmox", "B"},
		"Other": {"mdi:application", "C"}, "AI": {"mdi:robot", "D"}, "Plain": {"", "E"}} {
		f := got[name]
		if f == nil || f.Icon != want.icon || len(f.Folder.Items) != 1 || f.Folder.Items[0].Name != want.tile {
			t.Errorf("the folder %q: %+v", name, f)
		}
	}
	if len(got) != 5 {
		t.Fatalf("folders: %v", got)
	}
	if code, body := send(t, h, http.MethodPost, path, addBody(labTab, "result-6"), session, csrf); code != http.StatusOK {
		t.Fatalf("a second add: %d %v", code, body)
	}
	again := folders()
	if len(again) != 5 || len(again["Home lab"].Folder.Items) != 2 || again["Home lab"].Folder.Items[1].Name != "F" {
		t.Fatalf("a second Add made another folder or didn't append: %v", again["Home lab"].Folder.Items)
	}
}

// A folder Add makes is made in HOPS: Flat, its items each at their own size (so no one contents size), open, its
// title shown; it and its tiles are at the dashboard's New item size; it is placed where there is room.
func TestTablesDiscoveryAddFolderLookAndNewItemSize(t *testing.T) {
	for _, size := range []string{"", "large", "small"} {
		t.Run("size="+size, func(t *testing.T) {
			r, h, _ := tablesInstall(t, "v2_basic.v31.json")
			seedTransfer(t, r)
			lab := assembled(t, r, "lab")
			lab.NewItemSize = size
			if _, err := store.SaveDashboard(t.Context(), r.storeDB, lab, 1); err != nil {
				t.Fatal(err)
			}
			path := addScan(t, r, &discovery.Result{SuggestedName: "Thing", SuggestedURL: "http://10.0.0.5"})
			session, csrf := loginTestUserWithCSRF(t, h)
			if code, body := send(t, h, http.MethodPost, path, addBody(labTab, "result-1"), session, csrf); code != http.StatusOK {
				t.Fatalf("add: %d %v", code, body)
			}
			items := assembled(t, r, "lab").Tabs[0].Items
			f := items[len(items)-1]
			if f.Name != "Other" || f.Size != size || f.Folder.Shape != "folder-flat" || f.Folder.ItemSizing != "own" || f.Folder.ContentSize != "" ||
				!f.Folder.Open || !f.Folder.ShowTitle || f.Folder.Items[0].Size != size {
				t.Fatalf("the folder: %+v %+v; its tile's size %q", f, f.Folder, f.Folder.Items[0].Size)
			}
			if mw, mh := store.FolderMinCells(f); f.Placement.W < mw || f.Placement.H < mh {
				t.Fatalf("its box %+v is below its minimum %d×%d", f.Placement, mw, mh)
			}
		})
	}
}

// Into a folder two levels down: the tiles are appended there in result order; the tab-level folder holding it
// grows when its minimum went up, pushing the tile below it down (never refused for room); the other dashboard is
// untouched and the target's revision goes up by one.
func TestTablesDiscoveryAddIntoAFolderTwoLevelsDown(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	lab := assembled(t, r, "lab")
	lf := tabItem(lab, "lf")
	lf.Folder.Items = append(lf.Folder.Items, &store.Item{ID: "deep", Kind: store.KindFolder, Name: "Deep", Folder: &store.Folder{ShowTitle: true,
		Items: []*store.Item{}}})
	mw, mh := store.FolderMinCells(lf)
	lf.Placement.W, lf.Placement.H = max(lf.Placement.W, mw), max(lf.Placement.H, mh)
	tabItem(lab, "l3").Placement.Y = lf.Placement.Y + lf.Placement.H
	if _, err := store.SaveDashboard(t.Context(), r.storeDB, lab, 1); err != nil {
		t.Fatal(err)
	}
	path := addScan(t, r, &discovery.Result{SuggestedName: "One", SuggestedURL: "http://10.0.0.5", CurateOverrides: map[string]interface{}{"size": "large"}},
		&discovery.Result{SuggestedName: "Two", SuggestedURL: "http://10.0.0.6", CurateOverrides: map[string]interface{}{"size": "large"}})
	session, csrf := loginTestUserWithCSRF(t, h)
	homeRows := tablesDumpOf(t, r, "home")
	if code, body := send(t, h, http.MethodPost, path, addBody(map[string]any{"dashboardId": "lab", "tabId": "lab-main", "folderId": "deep"},
		"result-2", "result-1"), session, csrf); code != http.StatusOK {
		t.Fatalf("add: %d %v", code, body)
	}
	after := assembled(t, r, "lab")
	deep := tabItem(after, "deep")
	if len(deep.Folder.Items) != 2 || deep.Folder.Items[0].Name != "Two" || deep.Folder.Items[1].Name != "One" || deep.Folder.Items[0].Placement != nil {
		t.Fatalf("the folder two levels down: %+v", deep.Folder.Items)
	}
	holder, below := tabItem(after, "lf"), tabItem(after, "l3")
	if nw, nh := store.FolderMinCells(holder); holder.Placement.W < nw || holder.Placement.H < nh {
		t.Fatalf("the tab-level folder %+v is below its new minimum %d×%d", holder.Placement, nw, nh)
	}
	if below.Placement.Y < holder.Placement.Y+holder.Placement.H {
		t.Fatalf("the tile below wasn't pushed: %+v, folder %+v", below.Placement, holder.Placement)
	}
	if after.Revision != 3 || tablesDumpOf(t, r, "home") != homeRows {
		t.Fatalf("revision %d; Home changed: %v", after.Revision, tablesDumpOf(t, r, "home") != homeRows)
	}
}

// The checks before anything is read: a new dashboard's address that can't be used, a name too long, too many
// results, a result gone from the scan (named, never by id); each refused, nothing added. And the answer carries
// the dashboards as they are now.
func TestTablesDiscoveryAddRequestChecksAndAnswer(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	path := addScan(t, r, &discovery.Result{SuggestedName: "Thing", SuggestedURL: "http://10.0.0.5"})
	session, csrf := loginTestUserWithCSRF(t, h)
	before := tablesDump(t, db)
	many := make([]string, store.MaxDashboardNodes+1)
	for i := range many {
		many[i] = "result-1"
	}
	for _, c := range []struct {
		what   string
		body   map[string]any
		status int
		want   string
	}{
		{"an address that can't be used", addBody(map[string]any{"newDashboard": map[string]any{"name": "X", "path": "/api/x"}, "newTab": map[string]any{"name": "T"}}, "result-1"),
			http.StatusBadRequest, `the address for the new dashboard "X" can't be used`},
		{"a name too long", addBody(map[string]any{"newDashboard": map[string]any{"name": strings.Repeat("n", MaxDashboardNameRunes+1)}, "newTab": map[string]any{"name": "T"}}, "result-1"),
			http.StatusBadRequest, "name"},
		{"too many", map[string]any{"target": labTab, "resultIds": many}, http.StatusBadRequest, "Untick some"},
		{"a result gone", addBody(labTab, "result-1", "result-9"), http.StatusConflict, "Nothing was added"},
	} {
		code, body := send(t, h, http.MethodPost, path, c.body, session, csrf)
		if code != c.status || !strings.Contains(fmt.Sprint(body["error"]), c.want) || strings.Contains(fmt.Sprint(body["error"]), "result-9") {
			t.Errorf("%s: %d %.300v", c.what, code, body)
		}
	}
	if tablesDump(t, db) != before {
		t.Fatal("a refused Add changed something")
	}
	code, body := send(t, h, http.MethodPost, path, addBody(labTab, "result-1"), session, csrf)
	if _, ok := body["layout"].(map[string]any); code != http.StatusOK || !ok {
		t.Fatalf("the answer carries no layout: %d %v", code, body)
	}
}

// Another browser's edit lease on the target refuses the Add; once it runs out, the Add goes through.
func TestTablesDiscoveryAddAfterTheLeaseRunsOut(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	clk := &fakeClock{t: time.Date(2026, 11, 13, 10, 42, 0, 0, time.Local)}
	r.leases.now = clk.now
	path := addScan(t, r, &discovery.Result{SuggestedName: "Thing", SuggestedURL: "http://10.0.0.5"})
	session, csrf := loginTestUserWithCSRF(t, h)
	if code, lease := send(t, h, http.MethodPost, "/api/dashboards/lab/edit-lease", map[string]any{"token": ""}, session, csrf); code != http.StatusOK {
		t.Fatalf("lease: %d %v", code, lease)
	}
	other, otherCSRF := loginTestUserWithCSRF(t, h)
	if code, body := send(t, h, http.MethodPost, path, addBody(labTab, "result-1"), other, otherCSRF); code != http.StatusConflict {
		t.Fatalf("under the lease: %d %v", code, body)
	}
	clk.add(editLeaseRenewWindow)
	if code, body := send(t, h, http.MethodPost, path, addBody(labTab, "result-1"), other, otherCSRF); code != http.StatusOK {
		t.Fatalf("after it ran out: %d %v", code, body)
	}
}

// A page's own picture: a refused Add leaves none behind (it comes in with the tiles, in one transaction); the
// same picture found again is the same one of yours.
func TestTablesDiscoveryAddFoundPictures(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	fav := map[string]interface{}{"favicon_data_url": discovery.FaviconDataURL("image/png", solidPNG(t, color.Black))}
	path := addScan(t, r,
		&discovery.Result{SuggestedName: "Own", SuggestedURL: "http://10.0.0.5", RawFingerprint: fav},
		&discovery.Result{SuggestedName: "Deep again", SuggestedURL: "https://deep.example.com"},
		&discovery.Result{SuggestedName: "Own too", SuggestedURL: "http://10.0.0.6", RawFingerprint: fav})
	session, csrf := loginTestUserWithCSRF(t, h)
	count := func() int {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM icons WHERE added_by = ?`, store.AddedByDiscovery).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	icons := count()
	if code, body := send(t, h, http.MethodPost, path, addBody(labTab, "result-1", "result-2"), session, csrf); code != http.StatusConflict {
		t.Fatalf("an Add with a site already a tile: %d %v", code, body)
	}
	if count() != icons {
		t.Fatal("a refused Add left a picture behind")
	}
	for _, id := range []string{"result-1", "result-3"} {
		if code, body := send(t, h, http.MethodPost, path, addBody(labTab, id), session, csrf); code != http.StatusOK {
			t.Fatalf("add %s: %d %v", id, code, body)
		}
	}
	refs := map[string]string{}
	assembled(t, r, "lab").Walk(func(_ *store.Tab, _ []*store.Item, it *store.Item) { refs[it.Name] = it.Icon })
	if !strings.HasPrefix(refs["Own"], "yours:") || refs["Own"] != refs["Own too"] || count() != icons+1 {
		t.Fatalf("the found pictures: %v, %d new", refs, count()-icons)
	}
}
