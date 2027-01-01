package api

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image/color"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// POST /api/discovery/scan/add (phase 3.7b step b9): Add from the latest scan in the tables (these are the ports of
// the old Add's tests, which went with its route in b18). Made-up addresses only; a page's icon is fetched only from
// a test server on this computer.

const scanAddPath = "/api/discovery/scan/add"

func scanAddBody(target map[string]any, ids ...int64) map[string]any {
	return map[string]any{"target": target, "ids": ids}
}

// latestRows puts a finished network scan in r's tables holding one row for each of rows (each at 192.0.2.<5+i>,
// port 80, found by the Plex detector unless it says otherwise) and answers their ids, in order.
func latestRows(t *testing.T, r *Router, rows ...store.NewResult) []int64 {
	t.Helper()
	ctx := context.Background()
	sink := store.ScanSink{DB: r.storeDB}
	run := startedInTables(t, sink)
	ids := make([]int64, len(rows))
	for i, n := range rows {
		if n.Host == "" {
			n.Host = fmt.Sprintf("192.0.2.%d", i+5)
		}
		if n.Port == 0 {
			n.Port = 80
		}
		if n.Detector == "" {
			n.Detector = "core/plex"
		}
		if n.Confidence == "" {
			n.Confidence = "high"
		}
		id, err := store.AddResult(ctx, sink.DB, run, n)
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = id
	}
	if _, err := sink.Finish(ctx, run, scanfacts.ScanEnd{State: discovery.StateComplete, At: 2}); err != nil {
		t.Fatal(err)
	}
	return ids
}

// editRow gives the row id its Edit… changes.
func editRow(t *testing.T, r *Router, id int64, e store.Edits) {
	t.Helper()
	if _, err := store.ChangeResult(context.Background(), r.storeDB, id, store.ResultChange{Edits: &e}, func(store.ShownResult) error { return nil }); err != nil {
		t.Fatal(err)
	}
}

// addedRows is which of the latest scan's rows read as Added, by name.
func addedRows(t *testing.T, r *Router) map[string]bool {
	t.Helper()
	scan, err := store.ReadScan(context.Background(), r.storeDB)
	if err != nil || scan == nil {
		t.Fatalf("the latest scan: %v %v", scan, err)
	}
	out := map[string]bool{}
	for _, res := range scan.Results {
		out[res.Name] = res.Added
	}
	return out
}

// Onto a tab: the rows land in a new folder per category, placed where there is room, in one save of the dashboard
// (its revision goes up by one), with the backup HOPS makes before each change (it changes what you made); the rows read as Added
// because a tile has their address now (R15), and not once the tile is gone.
func TestAddFromTheLatestScanOntoATab(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	t.Cleanup(r.discoveryOrch.Stop)
	seedTransfer(t, r)
	ids := latestRows(t, r, store.NewResult{Name: "Thing", URL: "http://192.0.2.5/"}, store.NewResult{Name: "Other thing", URL: "http://192.0.2.6/"})
	session, csrf := loginTestUserWithCSRF(t, h)
	before := assembled(t, r, "lab")
	backups := tableCount(t, db, `SELECT count(*) FROM backups WHERE reason <> 'before-upgrade'`)
	code, body := send(t, h, http.MethodPost, scanAddPath, scanAddBody(labTab, ids...), session, csrf)
	if code != http.StatusOK || body["promoted"] != float64(2) || body["dashboardId"] != "lab" || body["warning"] != nil {
		t.Fatalf("add: %d %v", code, body)
	}
	if _, ok := body["layout"].(map[string]any); !ok {
		t.Fatalf("the answer carries no layout: %v", body)
	}
	lab := assembled(t, r, "lab")
	if lab.Revision != 2 {
		t.Fatalf("Lab's revision: %d", lab.Revision)
	}
	tiles := newTiles(lab, before)
	if len(tiles) != 2 || tiles[0].Name != "Thing" || tiles[0].Link.URL != "http://192.0.2.5/" || tiles[1].Name != "Other thing" {
		t.Fatalf("the new tiles: %+v", tiles)
	}
	folder := lab.Tabs[0].Items[len(lab.Tabs[0].Items)-1]
	if folder.Folder == nil || folder.Name != "Other" || len(folder.Folder.Items) != 2 || folder.Placement == nil || folder.Placement.W == 0 {
		t.Fatalf("the category folder: %+v", folder)
	}
	if n := tableCount(t, db, `SELECT count(*) FROM backups WHERE reason <> 'before-upgrade'`); n != backups+1 {
		t.Fatalf("%d backups made before the Add, want 1", n-backups)
	}
	if got := addedRows(t, r); !got["Thing"] || !got["Other thing"] {
		t.Fatalf("Added after the Add: %v", got)
	}
	folder.Folder.Items = folder.Folder.Items[1:] // the tile "Thing" deleted from its dashboard
	if _, err := store.SaveDashboard(t.Context(), r.storeDB, lab, lab.Revision); err != nil {
		t.Fatal(err)
	}
	if got := addedRows(t, r); got["Thing"] || !got["Other thing"] {
		t.Fatalf("Added after its tile was deleted: %v", got)
	}
}

// Into a chosen folder: at the end of its list; it grows when what it holds needs more room. Onto a new dashboard
// with a new tab: made, at a free address.
func TestAddFromTheLatestScanIntoAFolderAndANewDashboard(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	t.Cleanup(r.discoveryOrch.Stop)
	seedTransfer(t, r)
	ids := latestRows(t, r, store.NewResult{Name: "Thing", URL: "http://192.0.2.5/"}, store.NewResult{Name: "Big", URL: "http://192.0.2.6/"})
	editRow(t, r, ids[1], store.Edits{Size: "large"})
	session, csrf := loginTestUserWithCSRF(t, h)
	code, body := send(t, h, http.MethodPost, scanAddPath, scanAddBody(map[string]any{"dashboardId": "lab", "tabId": "lab-main", "folderId": "lf"}, ids[1]), session, csrf)
	if code != http.StatusOK {
		t.Fatalf("into a folder: %d %v", code, body)
	}
	lf := tabItem(assembled(t, r, "lab"), "lf")
	if n := len(lf.Folder.Items); n != 2 || lf.Folder.Items[1].Name != "Big" || lf.Folder.Items[1].Size != "large" {
		t.Fatalf("the folder's items: %+v", lf.Folder.Items)
	}
	if mw, mh := store.FolderMinCells(lf); lf.Placement.W < mw || lf.Placement.H < mh {
		t.Fatalf("the folder's box %+v is below its minimum %d×%d", lf.Placement, mw, mh)
	}
	code, body = send(t, h, http.MethodPost, scanAddPath, scanAddBody(map[string]any{"newDashboard": map[string]any{"name": "Lab"},
		"newTab": map[string]any{"name": "Found"}}, ids[0]), session, csrf)
	if code != http.StatusOK || body["dashboardPath"] != "/lab-2" {
		t.Fatalf("onto a new dashboard: %d %v", code, body)
	}
	made := assembled(t, r, body["dashboardId"].(string))
	if made.Name != "Lab" || len(made.Tabs) != 1 || made.Tabs[0].Name != "Found" || len(newTiles(made, &store.Dashboard{})) != 1 {
		t.Fatalf("the new dashboard: %+v", made)
	}
}

// Refused, each said, nothing added: a site already a tile (on any dashboard), named as it was checked (Edit…'s
// name and address); an address a tile can't have (HOPS's own); two rows at one address; the dashboard, tab or
// folder gone; the dashboard being edited in another browser.
func TestAddFromTheLatestScanRefusals(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	t.Cleanup(r.discoveryOrch.Stop)
	seedTransfer(t, r)
	ids := latestRows(t, r, store.NewResult{Name: "Thing", URL: "http://192.0.2.5/"},
		store.NewResult{Name: "Deep again", URL: "https://deep.example.com"}, // Home's folder holds it
		store.NewResult{Name: "Bad", URL: "data:text/html,x"},
		store.NewResult{Name: "Found name", URL: "http://192.0.2.8/"},
		store.NewResult{Name: `Twin "B"`, URL: "http://192.0.2.9/"},
		// The same addresses written differently (the one rule, linkkey.Key; 3.7c review S3).
		store.NewResult{Name: "Thing again", URL: "HTTP://192.0.2.5:80"},
		store.NewResult{Name: "Deep shouted", URL: "HTTPS://DEEP.example.com/?from=scan"})
	// Renamed and readdressed in Edit… to an address already a tile: the row stays changeable (Already a tile, not
	// Added), and Add's refusal names what was checked.
	editRow(t, r, ids[3], store.Edits{Name: "Edited name", URL: "https://deep.example.com"})
	// Readdressed in Edit… to the first row's address.
	editRow(t, r, ids[4], store.Edits{URL: "http://192.0.2.5/"})
	session, csrf := loginTestUserWithCSRF(t, h)
	before := tablesDump(t, db)
	for _, c := range []struct {
		what   string
		body   map[string]any
		status int
		want   string
	}{
		{"a site already a tile", scanAddBody(labTab, ids[0], ids[1]), http.StatusConflict,
			`"Deep again" at https://deep.example.com is already a tile on a dashboard, so nothing was added. Untick it, or give it another address in its Edit…, then click Add again.`},
		{"an edited row already a tile", scanAddBody(labTab, ids[3]), http.StatusConflict,
			`"Edited name" at https://deep.example.com is already a tile on a dashboard, so nothing was added. Untick it, or give it another address in its Edit…, then click Add again.`},
		{"an address a tile can't have", scanAddBody(labTab, ids[0], ids[2]), http.StatusBadRequest,
			`The settings for "Bad" at data:text/html,x were refused: its address must start with`},
		{"two rows at one address", scanAddBody(labTab, ids[0], ids[4]), http.StatusBadRequest,
			`"Thing" and "Twin "B"" are both at "http://192.0.2.5/", so nothing was added: Add makes one tile for each ` +
				`address. Untick one of them, or give it another address in its Edit…, then click Add again.`},
		{"a site already a tile, its address written differently", scanAddBody(labTab, ids[6]), http.StatusConflict,
			`"Deep shouted" at HTTPS://DEEP.example.com/?from=scan is already a tile on a dashboard, so nothing was added.`},
		{"two rows at one address, written differently", scanAddBody(labTab, ids[0], ids[5]), http.StatusBadRequest,
			`"Thing" and "Thing again" are both at "HTTP://192.0.2.5:80", so nothing was added`},
		{"the dashboard gone", scanAddBody(map[string]any{"dashboardId": "gone", "tabId": "lab-main"}, ids[0]), http.StatusBadRequest,
			"The dashboard you chose is no longer on HOPS. Reload the page and choose again."},
		{"the tab gone", scanAddBody(map[string]any{"dashboardId": "lab", "tabId": "gone"}, ids[0]), http.StatusBadRequest,
			`The tab you chose is no longer on the dashboard "Lab". Reload the page and choose again.`},
		{"the folder gone", scanAddBody(map[string]any{"dashboardId": "lab", "tabId": "lab-main", "folderId": "gone"}, ids[0]), http.StatusBadRequest,
			"The folder you chose is no longer on that tab. Reload the page and choose again."},
	} {
		code, body := send(t, h, http.MethodPost, scanAddPath, c.body, session, csrf)
		if code != c.status || !strings.Contains(fmt.Sprint(body["error"]), c.want) {
			t.Errorf("%s: %d %v", c.what, code, body)
		}
	}
	if tablesDump(t, db) != before {
		t.Fatal("a refused Add changed something")
	}
	if n := tableCount(t, db, `SELECT count(*) FROM backups WHERE reason <> 'before-upgrade'`); n != 0 {
		t.Fatalf("a refused Add left %d backups", n)
	}
	if code, lease := send(t, h, http.MethodPost, "/api/dashboards/lab/edit-lease", map[string]any{"token": ""}, session, csrf); code != http.StatusOK {
		t.Fatalf("lease: %d %v", code, lease)
	}
	other, otherCSRF := loginTestUserWithCSRF(t, h)
	if code, body := send(t, h, http.MethodPost, scanAddPath, scanAddBody(labTab, ids[0]), other, otherCSRF); code != http.StatusConflict || body["editLease"] != true {
		t.Fatalf("Lab leased in another browser: %d %v", code, body)
	}
	if tablesDump(t, db) != before {
		t.Fatal("an Add refused by the lease changed something")
	}
}

// Every Edit… change the row holds is the tile's: name, address, description, open mode, size, icon (a built-in
// picked over the row's own), icon background, away address, the status check with its wait (up to 120 seconds),
// must contain and codes, colour, the opacities and text colour; No icon stays No icon; a check switched off keeps
// no rules.
func TestAddFromTheLatestScanAppliesEveryEdit(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	t.Cleanup(r.discoveryOrch.Stop)
	seedTransfer(t, r)
	ids := latestRows(t, r, store.NewResult{Name: "pve", URL: "http://192.0.2.5/", Icon: "app:proxmox"},
		store.NewResult{Name: "Bare", URL: "http://192.0.2.6/", Icon: "app:proxmox"},
		store.NewResult{Name: "Quiet", URL: "http://192.0.2.7/", Icon: "app:proxmox"})
	on, off := true, false
	f8, f9, f7 := 0.8, 0.9, 0.7
	cluster := "The cluster"
	editRow(t, r, ids[0], store.Edits{Name: "Hypervisor", URL: "https://pve.example.lan:8006/", Description: &cluster,
		OpenMode: "iframe", Size: "large", Icon: "mdi:server", IconBacking: "#112233", AwayURL: "https://pve.example.invalid/",
		StatusCheck: &on, CheckTimeoutSeconds: 120, CheckMustContain: "Proxmox", UpCodes: []store.CodeRange{{From: 200, To: 399}},
		Colour: "#336699", Opacity: &f8, TextOpacity: &f9, IconOpacity: &f7, TextColour: "light", Edited: true})
	editRow(t, r, ids[1], store.Edits{Icon: "none"})
	editRow(t, r, ids[2], store.Edits{StatusCheck: &off, OpenMode: "newtab"}) // automatic text: stored empty; a new tab as chosen
	session, csrf := loginTestUserWithCSRF(t, h)
	before := assembled(t, r, "lab")
	if code, body := send(t, h, http.MethodPost, scanAddPath, scanAddBody(labTab, ids...), session, csrf); code != http.StatusOK {
		t.Fatalf("add: %d %v", code, body)
	}
	tiles := newTiles(assembled(t, r, "lab"), before)
	if len(tiles) != 3 {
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
	if !l.StatusCheck || l.TimeoutSeconds == nil || *l.TimeoutSeconds != 120 || l.MustContain != "Proxmox" ||
		!slices.Equal(l.UpCodes, []store.CodeRange{{From: 200, To: 399}}) {
		t.Fatalf("the status check: %+v", l)
	}
	if tiles[1].Icon != "none" || tiles[1].Name != "Bare" {
		t.Fatalf("No icon became %q", tiles[1].Icon)
	}
	if q := tiles[2]; q.Icon != "app:proxmox" || q.Link.StatusCheck || q.Link.OpenMode != "newtab" || q.TextColor != "" {
		t.Fatalf("the row's own icon, check off, the defaults stored empty: %+v %+v", q, q.Link)
	}
}

// A description emptied in Edit… stays empty: on the row, read again, and on the tile Add makes. One left alone is
// what HOPS found.
func TestADescriptionEmptiedInEditStaysEmpty(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	t.Cleanup(r.discoveryOrch.Stop)
	seedTransfer(t, r)
	const found = "Network-wide ad blocker"
	ids := latestRows(t, r, store.NewResult{Name: "Emptied", URL: "http://192.0.2.5/", Description: found},
		store.NewResult{Name: "Left alone", URL: "http://192.0.2.6/", Description: found})
	session, csrf := loginTestUserWithCSRF(t, h)
	for i, edits := range []map[string]any{{"description": "", "edited": true}, {"colour": "#336699", "edited": true}} {
		if code, body := send(t, h, http.MethodPatch, resultPath(ids[i]), map[string]any{"edits": edits}, session, csrf); code != http.StatusOK {
			t.Fatalf("Edit… %v: %d %v", edits, code, body)
		}
	}
	_, scan, _ := getJSON(t, h, "/api/discovery/scan", session)
	latest, _ := scan["scan"].(map[string]any)
	rows, _ := latest["results"].([]any)
	if len(rows) != 2 {
		t.Fatalf("the rows: %v", scan)
	}
	for i, want := range []any{"", nil} {
		if got := rows[i].(map[string]any)["edits"].(map[string]any)["description"]; got != want {
			t.Errorf("row %d reads back a changed description of %#v, want %#v", i, got, want)
		}
	}
	before := assembled(t, r, "lab")
	if code, body := send(t, h, http.MethodPost, scanAddPath, scanAddBody(labTab, ids...), session, csrf); code != http.StatusOK {
		t.Fatalf("add: %d %v", code, body)
	}
	tiles := newTiles(assembled(t, r, "lab"), before)
	if len(tiles) != 2 {
		t.Fatalf("tiles: %+v", tiles)
	}
	if tiles[0].Description != "" || tiles[1].Description != found {
		t.Errorf("the tiles' descriptions: %q (want none) and %q (want %q)", tiles[0].Description, tiles[1].Description, found)
	}
}

// With no folder picked: one folder per category, named and iconned from the Discovery categories in the tables
// (yours with a built-in icon, a Dashboard Icon or none; a built-in, AI), and a row whose category was deleted while
// the scan ran files under Other with Other's icon. A second Add appends to the same folder.
func TestAddFromTheLatestScanFoldersPerCategory(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	t.Cleanup(r.discoveryOrch.Stop)
	seedTransfer(t, r)
	ctx := context.Background()
	refs := map[string]string{}
	for name, icon := range map[string]string{"Home lab": "mdi:flask", "Rack": "app:proxmox", "Plain": ""} {
		c, err := store.AddCategory(ctx, db, store.DiscoveryCategories, name, icon)
		if err != nil {
			t.Fatal(err)
		}
		refs[name] = c.Ref
	}
	ids := latestRows(t, r,
		store.NewResult{Name: "A", URL: "http://192.0.2.5/", Category: refs["Home lab"]},
		store.NewResult{Name: "B", URL: "http://192.0.2.6/", Category: refs["Rack"]},
		store.NewResult{Name: "C", URL: "http://192.0.2.7/", Category: discovery.CategoryMedia},
		store.NewResult{Name: "D", URL: "http://192.0.2.8/", Category: discovery.CategoryAI},
		store.NewResult{Name: "E", URL: "http://192.0.2.9/", Category: refs["Plain"]},
		store.NewResult{Name: "F", URL: "http://192.0.2.10/", Category: refs["Home lab"]})
	// C's category was deleted while the scan ran: the tables hold it in Other, saying so.
	if _, err := db.Exec(`UPDATE scan_results SET category_id = NULL, category_gone = 1 WHERE id = ?`, ids[2]); err != nil {
		t.Fatal(err)
	}
	session, csrf := loginTestUserWithCSRF(t, h)
	if code, body := send(t, h, http.MethodPost, scanAddPath, scanAddBody(labTab, ids[:5]...), session, csrf); code != http.StatusOK {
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
	if code, body := send(t, h, http.MethodPost, scanAddPath, scanAddBody(labTab, ids[5]), session, csrf); code != http.StatusOK {
		t.Fatalf("a second add: %d %v", code, body)
	}
	again := folders()
	if len(again) != 5 || len(again["Home lab"].Folder.Items) != 2 || again["Home lab"].Folder.Items[1].Name != "F" {
		t.Fatalf("a second Add made another folder or didn't append: %v", again["Home lab"].Folder.Items)
	}
}

// A folder Add makes is made in HOPS: Flat, its items each at their own size (so no one contents size), open, its
// title shown; it and its tiles are at the dashboard's New item size; it is placed where there is room.
func TestAddFromTheLatestScanFolderLookAndNewItemSize(t *testing.T) {
	for _, size := range []string{"", "large", "small"} {
		t.Run("size="+size, func(t *testing.T) {
			r, h, _ := tablesInstall(t, "v2_basic.v31.json")
			t.Cleanup(r.discoveryOrch.Stop)
			seedTransfer(t, r)
			lab := assembled(t, r, "lab")
			lab.NewItemSize = size
			if _, err := store.SaveDashboard(t.Context(), r.storeDB, lab, 1); err != nil {
				t.Fatal(err)
			}
			ids := latestRows(t, r, store.NewResult{Name: "Thing", URL: "http://192.0.2.5/"})
			session, csrf := loginTestUserWithCSRF(t, h)
			if code, body := send(t, h, http.MethodPost, scanAddPath, scanAddBody(labTab, ids...), session, csrf); code != http.StatusOK {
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

// Into a folder two levels down: the tiles are appended there in the order ticked; the tab-level folder holding it
// grows when its minimum went up, pushing the tile below it down (never refused for room); the other dashboard is
// untouched and the target's revision goes up by one.
func TestAddFromTheLatestScanIntoAFolderTwoLevelsDown(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	t.Cleanup(r.discoveryOrch.Stop)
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
	ids := latestRows(t, r, store.NewResult{Name: "One", URL: "http://192.0.2.5/"}, store.NewResult{Name: "Two", URL: "http://192.0.2.6/"})
	for _, id := range ids {
		editRow(t, r, id, store.Edits{Size: "large"})
	}
	session, csrf := loginTestUserWithCSRF(t, h)
	homeRows := tablesDumpOf(t, r, "home")
	if code, body := send(t, h, http.MethodPost, scanAddPath, scanAddBody(map[string]any{"dashboardId": "lab", "tabId": "lab-main", "folderId": "deep"},
		ids[1], ids[0]), session, csrf); code != http.StatusOK {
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

// The checks before anything is added: a new dashboard's address that can't be used, a name too long, too many
// results, results gone from the latest scan (counted, never an id), no scan any more (cleared); each refused,
// nothing added. The same id twice is one tile.
func TestAddFromTheLatestScanRequestChecks(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	t.Cleanup(r.discoveryOrch.Stop)
	seedTransfer(t, r)
	ids := latestRows(t, r, store.NewResult{Name: "Thing", URL: "http://192.0.2.5/"})
	session, csrf := loginTestUserWithCSRF(t, h)
	before := tablesDump(t, db)
	many := make([]int64, store.MaxDashboardNodes+1)
	for i := range many {
		many[i] = ids[0]
	}
	for _, c := range []struct {
		what   string
		body   map[string]any
		status int
		want   string
	}{
		{"an address that can't be used", scanAddBody(map[string]any{"newDashboard": map[string]any{"name": "X", "path": "/api/x"}, "newTab": map[string]any{"name": "T"}}, ids[0]),
			http.StatusBadRequest, `the address for the new dashboard "X" can't be used`},
		// Port of TestPromoteNewDashboard_RejectsUnsafePath: an address with a backslash, a line break or a leading space.
		{"a backslash address", scanAddBody(map[string]any{"newDashboard": map[string]any{"name": "Promo", "path": `\evil.test`}, "newTab": map[string]any{"name": "T"}}, ids[0]),
			http.StatusBadRequest, `the address for the new dashboard "Promo" can't be used`},
		{"a line break in the address", scanAddBody(map[string]any{"newDashboard": map[string]any{"name": "Promo", "path": "/x\n"}, "newTab": map[string]any{"name": "T"}}, ids[0]),
			http.StatusBadRequest, `the address for the new dashboard "Promo" can't be used`},
		{"a leading space in the address", scanAddBody(map[string]any{"newDashboard": map[string]any{"name": "Promo", "path": " /x"}, "newTab": map[string]any{"name": "T"}}, ids[0]),
			http.StatusBadRequest, `the address for the new dashboard "Promo" can't be used`},
		// Phase 3.9 b13d: HOPS's one refusal for a name too long, naming it, the limit and what to do.
		{"a name too long", scanAddBody(map[string]any{"newDashboard": map[string]any{"name": strings.Repeat("n", MaxDashboardNameRunes+1)}, "newTab": map[string]any{"name": "T"}}, ids[0]),
			http.StatusBadRequest, `Dashboard "` + strings.Repeat("n", 57) + `…": its name is longer than 200 characters, the most HOPS allows; shorten it to 200 characters or fewer, then try again.`},
		{"a new tab's name too long, on a new dashboard", scanAddBody(map[string]any{"newDashboard": map[string]any{"name": "Lab 2"}, "newTab": map[string]any{"name": strings.Repeat("t", MaxDashboardNameRunes+1)}}, ids[0]),
			http.StatusBadRequest, `Dashboard "Lab 2", tab "` + strings.Repeat("t", 57) + `…": its name is longer than 200 characters, the most HOPS allows; shorten it to 200 characters or fewer, then try again.`},
		{"a new tab's name too long", scanAddBody(map[string]any{"dashboardId": "lab", "newTab": map[string]any{"name": strings.Repeat("t", MaxDashboardNameRunes+1)}}, ids[0]),
			http.StatusBadRequest, `Tab "` + strings.Repeat("t", 57) + `…": its name is longer than 200 characters, the most HOPS allows; shorten it to 200 characters or fewer, then try again.`},
		{"too many", map[string]any{"target": labTab, "ids": many}, http.StatusBadRequest, "Untick some"},
		{"one gone of two", scanAddBody(labTab, ids[0], 99999), http.StatusConflict,
			"1 of the results you ticked is no longer in the latest scan (a new scan or Clear replaced it), so nothing was added. " +
				"Reload the page, tick what you want again, and click Add."},
		{"all gone", scanAddBody(labTab, 99998, 99999), http.StatusConflict, "The results you ticked are no longer in the latest scan"},
		{"no id", scanAddBody(labTab), http.StatusBadRequest, ""},
	} {
		code, body := send(t, h, http.MethodPost, scanAddPath, c.body, session, csrf)
		if code != c.status || !strings.Contains(fmt.Sprint(body["error"]), c.want) || strings.Contains(fmt.Sprint(body["error"]), "9999") {
			t.Errorf("%s: %d %.300v", c.what, code, body)
		}
	}
	if tablesDump(t, db) != before {
		t.Fatal("a refused Add changed something")
	}
	lab := assembled(t, r, "lab")
	if code, body := send(t, h, http.MethodPost, scanAddPath, scanAddBody(labTab, ids[0], ids[0]), session, csrf); code != http.StatusOK ||
		body["promoted"] != float64(1) || len(newTiles(assembled(t, r, "lab"), lab)) != 1 {
		t.Fatalf("the same id twice: %d %v", code, body)
	}
	if code, resp := send(t, h, http.MethodDelete, "/api/discovery/scan", nil, session, csrf); code != http.StatusOK {
		t.Fatalf("clear: %d %v", code, resp)
	}
	if code, body := send(t, h, http.MethodPost, scanAddPath, scanAddBody(labTab, ids[0]), session, csrf); code != http.StatusConflict ||
		body["error"] != addNoScanText {
		t.Fatalf("after Clear: %d %v", code, body)
	}
}

// While the latest scan (or file check) is running, Add is refused, saying which: nothing added.
func TestAddFromTheLatestScanWaitsForTheScan(t *testing.T) {
	withOwnNetworks(t, "192.0.2.1/24")
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	t.Cleanup(r.discoveryOrch.Stop)
	seedTransfer(t, r)
	session, csrf := loginTestUserWithCSRF(t, h)
	asked, release := holdMDNS(t)
	if code, resp := send(t, h, http.MethodPost, "/api/discovery/scan", map[string]any{"ranges": "192.0.2.0/30", "intensity": "passive"}, session, csrf); code != http.StatusCreated {
		close(release)
		t.Fatalf("start: %d %v", code, resp)
	}
	<-asked
	before := tablesDump(t, db)
	code, body := send(t, h, http.MethodPost, scanAddPath, scanAddBody(labTab, 1), session, csrf)
	close(release)
	waitIdle(t, r)
	if code != http.StatusBadRequest || body["error"] != "Wait for the scan to finish (or cancel it), then add its results. Nothing was added." {
		t.Fatalf("while it runs: %d %v", code, body)
	}
	if tablesDump(t, db) != before {
		t.Fatal("an Add refused while the scan runs changed something")
	}
}

// Another browser's edit lease on the target refuses the Add; once it runs out, the Add goes through.
func TestAddFromTheLatestScanAfterTheLeaseRunsOut(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	t.Cleanup(r.discoveryOrch.Stop)
	seedTransfer(t, r)
	clk := &fakeClock{t: time.Date(2026, 11, 13, 10, 42, 0, 0, time.Local)}
	r.leases.now = clk.now
	ids := latestRows(t, r, store.NewResult{Name: "Thing", URL: "http://192.0.2.5/"})
	session, csrf := loginTestUserWithCSRF(t, h)
	if code, lease := send(t, h, http.MethodPost, "/api/dashboards/lab/edit-lease", map[string]any{"token": ""}, session, csrf); code != http.StatusOK {
		t.Fatalf("lease: %d %v", code, lease)
	}
	other, otherCSRF := loginTestUserWithCSRF(t, h)
	if code, body := send(t, h, http.MethodPost, scanAddPath, scanAddBody(labTab, ids...), other, otherCSRF); code != http.StatusConflict {
		t.Fatalf("under the lease: %d %v", code, body)
	}
	clk.add(editLeaseRenewWindow)
	if code, body := send(t, h, http.MethodPost, scanAddPath, scanAddBody(labTab, ids...), other, otherCSRF); code != http.StatusOK {
		t.Fatalf("after it ran out: %d %v", code, body)
	}
}

// iconSite is a test site on this computer serving a page icon at /favicon.ico (a picture), /page.ico (a web page)
// and nothing else (404), counting what it was asked.
type iconSite struct {
	*httptest.Server
	mu    sync.Mutex
	asked map[string]int
}

func newIconSite(t *testing.T) *iconSite {
	t.Helper()
	png := solidPNG(t, color.Black)
	s := &iconSite{asked: map[string]int{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		s.mu.Lock()
		s.asked[req.URL.Path]++
		s.mu.Unlock()
		switch req.URL.Path {
		case "/favicon.ico":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(png)
		case "/page.ico":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<!doctype html><html><body>not a picture</body></html>"))
		default:
			http.NotFound(w, req)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *iconSite) count(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.asked[path]
}

// A page's own icon: the picture HOPS held from the scan becomes one of yours (added by Discovery) in the Add's
// own save, never fetched; one not held is fetched again from the row's page icon address (once for two rows
// with the same address: the same picture is one icon of yours); Edit…'s "page" choice is the page's own too. One
// HOPS can't get (the site says it isn't there, it isn't a picture, the site can't be reached) adds the tile
// without its icon, and the answer names each and says why and what to do. A refused Add leaves no picture.
func TestAddFromTheLatestScanPageIcons(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	t.Cleanup(r.discoveryOrch.Stop)
	seedTransfer(t, r)
	site := newIconSite(t)
	held := solidPNG(t, color.White)
	ids := latestRows(t, r,
		store.NewResult{Name: "Held", URL: "http://192.0.2.5/", PageIconURL: site.URL + "/held.ico"},
		store.NewResult{Name: "Fetched", URL: "http://192.0.2.6/", PageIconURL: site.URL + "/favicon.ico"},
		store.NewResult{Name: "Fetched too", URL: "http://192.0.2.7/", PageIconURL: site.URL + "/favicon.ico"},
		store.NewResult{Name: "Chosen", URL: "http://192.0.2.8/", Icon: "app:proxmox", PageIconURL: site.URL + "/favicon.ico"},
		store.NewResult{Name: "Missing", URL: "http://192.0.2.9/", PageIconURL: site.URL + "/gone.ico"},
		store.NewResult{Name: "A page", URL: "http://192.0.2.10/", PageIconURL: site.URL + "/page.ico"},
		store.NewResult{Name: "Unreachable", URL: "http://192.0.2.11/", PageIconURL: "http://127.0.0.1:9/favicon.ico"},
		store.NewResult{Name: "Deep again", URL: "https://deep.example.com", PageIconURL: site.URL + "/favicon.ico"})
	editRow(t, r, ids[3], store.Edits{Icon: store.PageIcon}) // the row's suggestion was a built-in; Edit… chose the page's own
	was := heldPageIcon
	heldPageIcon = func(id int64) (discovery.FoundIcon, bool) {
		if id == ids[0] {
			return discovery.FoundIcon{URL: site.URL + "/held.ico", ContentType: "image/png", Body: held}, true
		}
		return discovery.FoundIcon{}, false
	}
	t.Cleanup(func() { heldPageIcon = was })
	session, csrf := loginTestUserWithCSRF(t, h)
	discovered := func() int {
		return tableCount(t, db, `SELECT count(*) FROM icons WHERE added_by = ?`, store.AddedByDiscovery)
	}
	// Refused (a site already a tile): no picture left behind.
	if code, body := send(t, h, http.MethodPost, scanAddPath, scanAddBody(labTab, ids[0], ids[1], ids[7]), session, csrf); code != http.StatusConflict {
		t.Fatalf("an Add with a site already a tile: %d %v", code, body)
	}
	if n := discovered(); n != 0 {
		t.Fatalf("a refused Add left %d pictures", n)
	}
	site.mu.Lock()
	site.asked = map[string]int{}
	site.mu.Unlock()
	before := assembled(t, r, "lab")
	code, body := send(t, h, http.MethodPost, scanAddPath, scanAddBody(labTab, ids[:7]...), session, csrf)
	if code != http.StatusOK || body["promoted"] != float64(7) {
		t.Fatalf("add: %d %v", code, body)
	}
	icons := map[string]string{}
	for _, it := range newTiles(assembled(t, r, "lab"), before) {
		icons[it.Name] = it.Icon
	}
	if !strings.HasPrefix(icons["Held"], "yours:") || !strings.HasPrefix(icons["Fetched"], "yours:") || icons["Fetched too"] != icons["Fetched"] ||
		icons["Chosen"] != icons["Fetched"] || icons["Held"] == icons["Fetched"] {
		t.Fatalf("the pages' own icons: %v", icons)
	}
	for _, name := range []string{"Missing", "A page", "Unreachable"} {
		if icons[name] != "" {
			t.Errorf("%q has the icon %q, want none", name, icons[name])
		}
	}
	if n := discovered(); n != 2 {
		t.Fatalf("%d pictures added by Discovery, want 2 (the held one, the fetched one)", n)
	}
	if site.count("/held.ico") != 0 || site.count("/favicon.ico") != 1 {
		t.Fatalf("fetched: %v", site.asked)
	}
	warning := fmt.Sprint(body["warning"])
	for _, want := range []string{
		`Added "Missing" without its icon: HOPS couldn't get the picture from its page again (the site said this picture isn't there). ` +
			`To give it one, edit the tile on its dashboard and choose an icon in its Edit….`,
		`Added "A page" without its icon: HOPS couldn't get the picture from its page again (that address isn't a picture: it is a web page, not a picture).`,
		`Added "Unreachable" without its icon: HOPS couldn't get the picture from its page again (couldn't reach the site`,
	} {
		if !strings.Contains(warning, want) {
			t.Errorf("the warning %q doesn't say %q", warning, want)
		}
	}
	for _, name := range []string{"Held", "Fetched", "Chosen"} {
		if strings.Contains(warning, `"`+name+`"`) {
			t.Errorf("the warning names %q, which has its icon: %q", name, warning)
		}
	}
}

// An internet site's page icon (a file check's row of one) that HOPS no longer holds is fetched again only from
// the internet (3.7c review S1): one whose address is on your home network isn't fetched, and its tile is added
// without it, said; a home row's is fetched as before.
func TestAddFetchesAnInternetSitesPageIconOnlyFromTheInternet(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	t.Cleanup(r.discoveryOrch.Stop)
	seedTransfer(t, r)
	site := newIconSite(t) // on this computer: your home network
	ids := latestRows(t, r,
		store.NewResult{Name: "Cloud", URL: "http://cloud.example.com/", PageIconURL: site.URL + "/favicon.ico?cloud", Internet: true},
		store.NewResult{Name: "Home", URL: "http://192.0.2.6/", PageIconURL: site.URL + "/favicon.ico"})
	session, csrf := loginTestUserWithCSRF(t, h)
	before := assembled(t, r, "lab")
	code, body := send(t, h, http.MethodPost, scanAddPath, scanAddBody(labTab, ids...), session, csrf)
	if code != http.StatusOK || body["promoted"] != float64(2) {
		t.Fatalf("add: %d %v", code, body)
	}
	icons := map[string]string{}
	for _, it := range newTiles(assembled(t, r, "lab"), before) {
		icons[it.Name] = it.Icon
	}
	if icons["Cloud"] != "" || !strings.HasPrefix(icons["Home"], "yours:") {
		t.Errorf("icons: %v", icons)
	}
	if n := site.count("/favicon.ico"); n != 1 {
		t.Errorf("your home network was asked %d times, want once (the home row's icon only)", n)
	}
	want := `Added "Cloud" without its icon: HOPS couldn't get the picture from its page again (its address leads into ` +
		`your home network, and HOPS gets an internet site's icon only from the internet). To give it one, edit the ` +
		`tile on its dashboard and choose an icon in its Edit….`
	if w := fmt.Sprint(body["warning"]); !strings.Contains(w, want) || strings.Contains(w, `"Home"`) {
		t.Errorf("the warning %q, want %q", w, want)
	}
}

// More tiles without their icons than the answer lists: the first ten are named, then how many more (R2: a capped
// list says so).
func TestAddFromTheLatestScanCountsTheIconsItCouldntGetPastTen(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	t.Cleanup(r.discoveryOrch.Stop)
	seedTransfer(t, r)
	site := newIconSite(t)
	var rows []store.NewResult
	for i := range 12 {
		rows = append(rows, store.NewResult{Name: fmt.Sprintf("Site %d", i+1), URL: fmt.Sprintf("http://192.0.2.%d/", i+5),
			PageIconURL: fmt.Sprintf("%s/gone-%d.ico", site.URL, i)})
	}
	ids := latestRows(t, r, rows...)
	session, csrf := loginTestUserWithCSRF(t, h)
	code, body := send(t, h, http.MethodPost, scanAddPath, scanAddBody(labTab, ids...), session, csrf)
	warning := fmt.Sprint(body["warning"])
	if code != http.StatusOK || !strings.Contains(warning, `Added "Site 10" without its icon`) || strings.Contains(warning, `"Site 11"`) ||
		!strings.Contains(warning, "2 more tiles were added without their icons for the same kinds of reasons: edit each one on its dashboard") {
		t.Fatalf("%d %q", code, warning)
	}
}

// The latest scan can't be read: refused in plain words saying nothing was added and what to do, never a table
// name; nothing added, no backup kept. (The Discovery categories are read by the same read, so they fail with it;
// their own read failing is store's TestDiscoveryCategoryFoldersNameEveryCategory.)
func TestAddFromTheLatestScanThatCantReadAddsNothing(t *testing.T) {
	for _, c := range []struct{ table, want string }{
		{"scan_results", "Couldn't read the latest scan, so nothing was added"},
	} {
		t.Run(c.table, func(t *testing.T) {
			r, h, db := tablesInstall(t, "v2_basic.v31.json")
			t.Cleanup(r.discoveryOrch.Stop)
			seedTransfer(t, r)
			ids := latestRows(t, r, store.NewResult{Name: "Thing", URL: "http://192.0.2.5/"})
			session, csrf := loginTestUserWithCSRF(t, h)
			before := tablesDump(t, db)
			if _, err := db.Exec(`ALTER TABLE ` + c.table + ` RENAME TO gone_for_the_test`); err != nil {
				t.Fatal(err)
			}
			code, body := send(t, h, http.MethodPost, scanAddPath, scanAddBody(labTab, ids...), session, csrf)
			msg := fmt.Sprint(body["error"])
			if code != http.StatusInternalServerError || !strings.HasPrefix(msg, c.want) || !strings.Contains(msg, "Reload the page") ||
				strings.Contains(msg, c.table) || strings.Contains(msg, "gone_for_the_test") {
				t.Fatalf("%d %q", code, msg)
			}
			if tablesDump(t, db) != before {
				t.Fatal("an Add that couldn't read changed something")
			}
			if n := tableCount(t, db, `SELECT count(*) FROM backups WHERE reason <> 'before-upgrade'`); n != 0 {
				t.Fatalf("a refused Add left %d backups", n)
			}
		})
	}
}

// labTab is the Lab dashboard's Main tab of the v2_basic fixture, as Add's target.
var labTab = map[string]any{"dashboardId": "lab", "tabId": "lab-main"}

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

// A page's own icon HOPS can't use as an icon (owner's controller, b15b fix round: a BMP, say, held or fetched
// again) never refuses the whole Add: its tile is added without its icon, said per tile as a picture HOPS
// couldn't get is. One HOPS can use is made ready as every found icon is (an ICO becomes a PNG of it) and added.
func TestAddFromTheLatestScanLeavesOutAPageIconItCantUse(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	t.Cleanup(r.discoveryOrch.Stop)
	seedTransfer(t, r)
	bmp := append([]byte("BM"), make([]byte, 64)...)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "image/bmp")
		_, _ = w.Write(bmp)
	}))
	t.Cleanup(site.Close)
	inner := solidPNG(t, color.RGBA{0, 0, 255, 255})
	var ico bytes.Buffer
	_ = binary.Write(&ico, binary.LittleEndian, []uint16{0, 1, 1})
	ico.Write([]byte{16, 16, 0, 0})
	_ = binary.Write(&ico, binary.LittleEndian, []uint16{1, 32})
	_ = binary.Write(&ico, binary.LittleEndian, []uint32{uint32(len(inner)), 22})
	ico.Write(inner)
	ids := latestRows(t, r,
		store.NewResult{Name: "Held ICO", URL: "http://192.0.2.5/", PageIconURL: site.URL + "/a.ico"},
		store.NewResult{Name: "Held BMP", URL: "http://192.0.2.6/", PageIconURL: site.URL + "/b.ico"},
		store.NewResult{Name: "Fetched BMP", URL: "http://192.0.2.7/", PageIconURL: site.URL + "/c.ico"},
		store.NewResult{Name: "Held damaged SVG", URL: "http://192.0.2.8/", PageIconURL: site.URL + "/d.svg"})
	held := map[int64][]byte{ids[0]: ico.Bytes(), ids[1]: bmp, ids[3]: []byte(`<svg xmlns="http://www.w3.org/2000/svg"><g>`)}
	was := heldPageIcon
	heldPageIcon = func(id int64) (discovery.FoundIcon, bool) {
		if b, ok := held[id]; ok {
			return discovery.FoundIcon{URL: "held", ContentType: "image/x-icon", Body: b}, true
		}
		return discovery.FoundIcon{}, false
	}
	t.Cleanup(func() { heldPageIcon = was })
	session, csrf := loginTestUserWithCSRF(t, h)
	before := assembled(t, r, "lab")
	code, body := send(t, h, http.MethodPost, scanAddPath, scanAddBody(labTab, ids...), session, csrf)
	if code != http.StatusOK || body["promoted"] != float64(4) {
		t.Fatalf("add: %d %v", code, body)
	}
	icons := map[string]string{}
	for _, it := range newTiles(assembled(t, r, "lab"), before) {
		icons[it.Name] = it.Icon
	}
	if !strings.HasPrefix(icons["Held ICO"], "yours:") {
		t.Errorf("the held ICO wasn't added as an icon: %v", icons)
	}
	var media string
	if err := db.QueryRow(`SELECT f.media_type FROM icons i JOIN picture_files f ON f.sha256 = i.picture_sha256 WHERE i.added_by = ?`,
		store.AddedByDiscovery).Scan(&media); err != nil || media != "image/png" {
		t.Errorf("the held ICO is kept as %q (%v), want a PNG of it", media, err)
	}
	warning := fmt.Sprint(body["warning"])
	for _, name := range []string{"Held BMP", "Fetched BMP", "Held damaged SVG"} {
		if icons[name] != "" {
			t.Errorf("%q has the icon %q, want none", name, icons[name])
		}
		want := fmt.Sprintf(`Added %q without its icon: its page's icon isn't a picture HOPS can read (PNG, JPEG, GIF, WebP, `+
			`SVG or ICO). To give it one, edit the tile on its dashboard and choose an icon in its Edit….`, name)
		if name == "Fetched BMP" { // the fetch itself refuses it, in the shared fetch's words
			want = `Added "Fetched BMP" without its icon: HOPS couldn't get the picture from its page again (that address ` +
				`isn't a picture: it is a picture of a type HOPS can't use (image/bmp)).`
		}
		if !strings.Contains(warning, want) {
			t.Errorf("the warning %q doesn't say %q", warning, want)
		}
	}
	if strings.Contains(warning, `"Held ICO"`) {
		t.Errorf("the warning names the tile that has its icon: %q", warning)
	}
}

// N2 (review 3.7b): a scan left running with nothing working on it that HOPS couldn't mark as stopped will never
// finish, so Add is refused in those words (never "wait for the scan to finish"), and nothing is added.
func TestAddAfterASettleThatFailedSaysSo(t *testing.T) {
	var reads atomic.Int32
	_, c, sink := latestScanRouter(t, func(s store.ScanSink) scanfacts.Sink {
		return countingSink{ScanSink: s, reads: &reads, failSettle: true}
	})
	startedInTables(t, sink)
	code, resp := c.do(http.MethodPost, scanAddPath, scanAddBody(labTab, 1))
	if want := tablesNotStoppedWords + " Nothing was added."; code != http.StatusInternalServerError || resp["error"] != want {
		t.Fatalf("Add after a settle that failed: %d %v, want 500 %q", code, resp, want)
	}
}
