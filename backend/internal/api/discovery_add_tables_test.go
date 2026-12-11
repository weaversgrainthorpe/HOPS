package api

import (
	"fmt"
	"image/color"
	"net/http"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Phase 3.3: Discovery's Add writes the tables, in one save; "Added" is worked out live (design §2.11, R15).

// addScan makes a finished scan in the old copy (the scans are the old code's until phase 3.7) holding results,
// each a result of Category Other unless set.
func addScan(t *testing.T, r *Router, results ...*discovery.Result) string {
	t.Helper()
	st := discovery.NewStore(r.db)
	if _, err := st.CreateScan("scan-0001", "10.0.0.0/24", "passive", "t", 1); err != nil {
		t.Fatal(err)
	}
	for i, res := range results {
		res.ID, res.ScanID, res.Host, res.Port, res.DetectorID, res.Confidence = fmt.Sprintf("result-%d", i+1), "scan-0001",
			fmt.Sprintf("10.0.0.%d", i+5), 80, "x", "high"
		if res.Category == "" {
			res.Category = discovery.CategoryOther
		}
		res.CurateState = discovery.CuratePending
		if err := seedOldResult(r.db, res); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SetScanState("scan-0001", discovery.StateComplete, ""); err != nil {
		t.Fatal(err)
	}
	return "/api/discovery/scans/scan-0001/promote"
}

func addBody(target map[string]any, ids ...string) map[string]any {
	return map[string]any{"target": target, "resultIds": ids}
}

// tabItem finds the item id on dashboard d at any depth.
func tabItem(d *store.Dashboard, id string) *store.Item {
	var out *store.Item
	d.Walk(func(_ *store.Tab, _ []*store.Item, it *store.Item) {
		if it.ID == id {
			out = it
		}
	})
	return out
}

// newTiles is every link tile on d whose id isn't in before.
func newTiles(d *store.Dashboard, before *store.Dashboard) []*store.Item {
	var out []*store.Item
	d.Walk(func(_ *store.Tab, _ []*store.Item, it *store.Item) {
		if it.Link != nil && tabItem(before, it.ID) == nil {
			out = append(out, it)
		}
	})
	return out
}

// Onto a tab: the found sites land in a new folder per category, placed where there is room, in one save of the
// dashboard (its revision goes up by one); no "added" mark is written anywhere.
func TestTablesDiscoveryAddOntoATab(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	path := addScan(t, r, &discovery.Result{SuggestedName: "Thing", SuggestedURL: "http://10.0.0.5"},
		&discovery.Result{SuggestedName: "Other thing", SuggestedURL: "http://10.0.0.6"})
	session, csrf := loginTestUserWithCSRF(t, h)
	before := assembled(t, r, "lab")
	code, body := send(t, h, http.MethodPost, path, addBody(map[string]any{"dashboardId": "lab", "tabId": "lab-main"}, "result-1", "result-2"), session, csrf)
	if code != http.StatusOK || body["promoted"] != float64(2) || body["dashboardId"] != "lab" {
		t.Fatalf("add: %d %v", code, body)
	}
	lab := assembled(t, r, "lab")
	if lab.Revision != 2 {
		t.Fatalf("Lab's revision: %d", lab.Revision)
	}
	tiles := newTiles(lab, before)
	if len(tiles) != 2 || tiles[0].Name != "Thing" || tiles[0].Link.URL != "http://10.0.0.5" || tiles[1].Name != "Other thing" {
		t.Fatalf("the new tiles: %+v", tiles)
	}
	folder := lab.Tabs[0].Items[len(lab.Tabs[0].Items)-1]
	if folder.Folder == nil || len(folder.Folder.Items) != 2 || folder.Placement == nil || folder.Placement.W == 0 {
		t.Fatalf("the category folder: %+v", folder)
	}
	res, err := discovery.NewStore(r.db).GetResult("scan-0001", "result-1")
	if err != nil || res.CurateState == discovery.CuratePromoted {
		t.Fatalf("a mark was written: %v %v", res.CurateState, err)
	}
}

// Into a chosen folder: at the end of its list; it grows when what it holds needs more room. Onto a new dashboard
// with a new tab: made, at a free address.
func TestTablesDiscoveryAddIntoAFolderAndANewDashboard(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	path := addScan(t, r, &discovery.Result{SuggestedName: "Thing", SuggestedURL: "http://10.0.0.5"},
		&discovery.Result{SuggestedName: "Big", SuggestedURL: "http://10.0.0.6", CurateOverrides: map[string]interface{}{"size": "large"}})
	session, csrf := loginTestUserWithCSRF(t, h)
	code, body := send(t, h, http.MethodPost, path, addBody(map[string]any{"dashboardId": "lab", "tabId": "lab-main", "folderId": "lf"}, "result-2"), session, csrf)
	if code != http.StatusOK {
		t.Fatalf("into a folder: %d %v", code, body)
	}
	lf := tabItem(assembled(t, r, "lab"), "lf")
	if n := len(lf.Folder.Items); n != 2 || lf.Folder.Items[1].Name != "Big" {
		t.Fatalf("the folder's items: %+v", lf.Folder.Items)
	}
	if mw, mh := store.FolderMinCells(lf); lf.Placement.W < mw || lf.Placement.H < mh {
		t.Fatalf("the folder's box %+v is below its minimum %d×%d", lf.Placement, mw, mh)
	}
	code, body = send(t, h, http.MethodPost, path, addBody(map[string]any{"newDashboard": map[string]any{"name": "Lab"},
		"newTab": map[string]any{"name": "Found"}}, "result-1"), session, csrf)
	if code != http.StatusOK || body["dashboardPath"] != "/lab-2" {
		t.Fatalf("onto a new dashboard: %d %v", code, body)
	}
	made := assembled(t, r, body["dashboardId"].(string))
	if made.Name != "Lab" || len(made.Tabs) != 1 || made.Tabs[0].Name != "Found" || len(newTiles(made, &store.Dashboard{})) != 1 {
		t.Fatalf("the new dashboard: %+v", made)
	}
}

// Refused, each said, nothing added: a site already a tile (on any dashboard), a refused address, the dashboard,
// tab or folder gone, the dashboard being edited in another browser.
func TestTablesDiscoveryAddRefusals(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	path := addScan(t, r, &discovery.Result{SuggestedName: "Thing", SuggestedURL: "http://10.0.0.5"},
		&discovery.Result{SuggestedName: "Deep again", SuggestedURL: "https://deep.example.com"}, // Home's folder holds it
		&discovery.Result{SuggestedName: "Bad", SuggestedURL: "http://10.0.0.7", CurateOverrides: map[string]interface{}{"url": "javascript:alert(1)"}},
		// Renamed and readdressed in Edit… to an address already a tile: the refusal names what was checked.
		&discovery.Result{SuggestedName: "Found name", SuggestedURL: "http://10.0.0.8", CurateOverrides: map[string]interface{}{
			"name": "Edited name", "url": "https://deep.example.com"}})
	session, csrf := loginTestUserWithCSRF(t, h)
	lab := map[string]any{"dashboardId": "lab", "tabId": "lab-main"}
	before := tablesDump(t, db)
	for _, c := range []struct {
		what   string
		body   map[string]any
		status int
		want   string
	}{
		{"a site already a tile", addBody(lab, "result-1", "result-2"), http.StatusConflict,
			`"Deep again" at https://deep.example.com has already been added (it is a tile on a dashboard). Untick it and try again.`},
		{"an edited row already a tile", addBody(lab, "result-4"), http.StatusConflict,
			`"Edited name" at https://deep.example.com has already been added (it is a tile on a dashboard). Untick it and try again.`},
		{"a refused address", addBody(lab, "result-1", "result-3"), http.StatusBadRequest, `"Bad"`},
		{"the dashboard gone", addBody(map[string]any{"dashboardId": "gone", "tabId": "lab-main"}, "result-1"), http.StatusBadRequest,
			"The dashboard you chose is no longer on HOPS. Reload the page and choose again."},
		{"the tab gone", addBody(map[string]any{"dashboardId": "lab", "tabId": "gone"}, "result-1"), http.StatusBadRequest,
			`The tab you chose is no longer on the dashboard "Lab". Reload the page and choose again.`},
		{"the folder gone", addBody(map[string]any{"dashboardId": "lab", "tabId": "lab-main", "folderId": "gone"}, "result-1"), http.StatusBadRequest,
			"The folder you chose is no longer on that tab. Reload the page and choose again."},
	} {
		code, body := send(t, h, http.MethodPost, path, c.body, session, csrf)
		if code != c.status || !strings.Contains(fmt.Sprint(body["error"]), c.want) {
			t.Errorf("%s: %d %v", c.what, code, body)
		}
	}
	if tablesDump(t, db) != before {
		t.Fatal("a refused Add changed something")
	}
	if code, lease := send(t, h, http.MethodPost, "/api/dashboards/lab/edit-lease", map[string]any{"token": ""}, session, csrf); code != http.StatusOK {
		t.Fatalf("lease: %d %v", code, lease)
	}
	other, otherCSRF := loginTestUserWithCSRF(t, h)
	if code, body := send(t, h, http.MethodPost, path, addBody(lab, "result-1"), other, otherCSRF); code != http.StatusConflict || body["editLease"] != true {
		t.Fatalf("Lab leased in another browser: %d %v", code, body)
	}
	if tablesDump(t, db) != before {
		t.Fatal("an Add refused by the lease changed something")
	}
}

// The tile's icon: a page's own picture becomes one of yours (added by Discovery); a packaged Dashboard Icon is the
// built-in app:<name>; one HOPS doesn't have is refused, naming the tile; a picture from the old icon library is
// left off, and the answer says so, naming the tile.
func TestTablesDiscoveryAddIcons(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	path := addScan(t, r,
		&discovery.Result{SuggestedName: "Own", SuggestedURL: "http://10.0.0.5",
			RawFingerprint: map[string]interface{}{"favicon_data_url": discovery.FaviconDataURL("image/png", solidPNG(t, color.Black))}},
		&discovery.Result{SuggestedName: "Packaged", SuggestedURL: "http://10.0.0.6", CurateOverrides: map[string]interface{}{"iconUrl": "/api/icons/dashboard/plex.svg"}},
		&discovery.Result{SuggestedName: "Unknown", SuggestedURL: "http://10.0.0.7", CurateOverrides: map[string]interface{}{"iconUrl": "/api/icons/dashboard/no-such-icon-here.svg"}},
		&discovery.Result{SuggestedName: "Old picture", SuggestedURL: "http://10.0.0.8", CurateOverrides: map[string]interface{}{"iconUrl": "/icons/upload-1.png"}},
		// Edit… gave a built-in name and an old-library picture (the one shown): left off and said, never swapped
		// for the built-in.
		&discovery.Result{SuggestedName: "Both", SuggestedURL: "http://10.0.0.9", CurateOverrides: map[string]interface{}{
			"icon": "mdi:flask", "iconUrl": "/icons/upload-2.png"}},
		// Renamed and readdressed in Edit…: the refusal names what was checked.
		&discovery.Result{SuggestedName: "Found name", SuggestedURL: "http://10.0.0.10", CurateOverrides: map[string]interface{}{
			"name": "Edited name", "url": "http://10.0.0.11", "iconUrl": "data:image/png;base64,aGVsbG8="}}) // not a picture: the store refuses it
	session, csrf := loginTestUserWithCSRF(t, h)
	lab := map[string]any{"dashboardId": "lab", "tabId": "lab-main", "folderId": "lf"}
	before := tablesDump(t, db)
	code, body := send(t, h, http.MethodPost, path, addBody(lab, "result-2", "result-3"), session, csrf)
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(body["error"]), `"Unknown"`) {
		t.Fatalf("an unknown packaged icon: %d %v", code, body)
	}
	if tablesDump(t, db) != before {
		t.Fatal("a refused Add changed something")
	}
	code, body = send(t, h, http.MethodPost, path, addBody(lab, "result-6"), session, csrf)
	if e := fmt.Sprint(body["error"]); code != http.StatusBadRequest || !strings.Contains(e, `"Edited name"`) || !strings.Contains(e, "http://10.0.0.11") ||
		strings.Contains(e, "Found name") || strings.Contains(e, "http://10.0.0.10") {
		t.Fatalf("an icon refused for an edited row: %d %v", code, body)
	}
	if tablesDump(t, db) != before {
		t.Fatal("a refused Add changed something")
	}
	code, body = send(t, h, http.MethodPost, path, addBody(lab, "result-1", "result-2", "result-4", "result-5"), session, csrf)
	if code != http.StatusOK {
		t.Fatalf("add: %d %v", code, body)
	}
	if w := fmt.Sprint(body["warning"]); !strings.Contains(w, `Added without its icon: the tile "Old picture" (its picture is from before HOPS moved to its new storage)`) {
		t.Fatalf("the warning: %q", w)
	}
	items := tabItem(assembled(t, r, "lab"), "lf").Folder.Items
	icons := map[string]string{}
	for _, it := range items {
		icons[it.Name] = it.Icon
	}
	if w := fmt.Sprint(body["warning"]); !strings.Contains(w, `Added without its icon: the tile "Both"`) {
		t.Fatalf("the warning for a built-in name with an old picture: %q", w)
	}
	if !strings.HasPrefix(icons["Own"], "yours:") || icons["Packaged"] != "app:plex" || icons["Old picture"] != "" || icons["Both"] != "" {
		t.Fatalf("the icons: %v", icons)
	}
	var addedBy string
	if err := db.QueryRow(`SELECT added_by FROM icons WHERE id = ?`, strings.TrimPrefix(icons["Own"], "yours:")).Scan(&addedBy); err != nil ||
		addedBy != store.AddedByDiscovery {
		t.Fatalf("the page's own icon came in as %q (%v)", addedBy, err)
	}
}
