package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Task 41: a folder stored below its minimum (drawn at its saved size with an
// edit-mode note offering Fit to contents; minimums can rise between versions)
// never blocks a save that leaves it at that size. Only a save that made a
// folder too small is refused: a new folder, or a box changed to a size still
// below its minimum — in plain words, naming the folder and its tab.
// On the tables: the folder's stored box is set straight in its row, as an older version could have left it.

// seedSmallFolder seeds d1 (seed) with its folder g1 stored two cells below its minimum each way. It returns the
// router, the stored box and the minimum.
func seedSmallFolder(t *testing.T) (r *Router, h http.Handler, w, hh, mw, mh int) {
	t.Helper()
	r, h, db := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	seed(t, db)
	mw, mh = store.FolderMinCells(assembled(t, r, "d1").Tabs[0].Items[0])
	if mw < 3 || mh < 3 {
		t.Fatalf("seed folder minimum %d×%d too small to go below", mw, mh)
	}
	w, hh = mw-2, mh-2
	setStored(t, r, fmt.Sprintf(`UPDATE folders SET open_w = %d, open_h = %d WHERE item_id = 'g1'`, w, hh))
	return r, h, w, hh, mw, mh
}

// folderBox is folder id's stored box on dashboard dash (a folder on a tab).
func folderBox(t *testing.T, r *Router, dash, id string) (int, int) {
	t.Helper()
	for _, tab := range assembled(t, r, dash).Tabs {
		for _, it := range tab.Items {
			if it.ID == id {
				return it.Placement.W, it.Placement.H
			}
		}
	}
	t.Fatalf("folder %s not on a tab of %s", id, dash)
	return 0, 0
}

// tooSmallText is the tables' refusal of folder name on tab, too small for what's in it (no grid size: owner
// 2026-12-07, R4).
func tooSmallText(name, tab string) string {
	return fmt.Sprintf(`Couldn't save the dashboard, nothing was changed: the folder %q on the %q tab: it is smaller than its `+
		`contents need; make it bigger (in edit mode, drag its handles, or right-click it and choose Make this folder big `+
		`enough), then save again.`, name, tab)
}

// noIDsOrJargon fails when a refusal names an id or says box/block/item.
func noIDsOrJargon(t *testing.T, msg string) {
	t.Helper()
	for _, bad := range []string{"g1", "t1", "box", "block", "item", "Invalid dashboard", "×"} {
		if strings.Contains(msg, bad) {
			t.Errorf("refusal %q says %q", msg, bad)
		}
	}
}

// (a) An unrelated tile change on a dashboard with an untouched undersized folder is saved,
// and the folder keeps its stored size (never grown on save).
func TestKeptSmallFolder_UnrelatedTileChangeSaved(t *testing.T) {
	r, router, w, h, _, _ := seedSmallFolder(t)
	c := newClient(t, router)
	d := v3Body(t, c, "d1")
	wireFolderOf(t, d)["items"].([]any)[0].(map[string]any)["name"] = "Renamed"
	if code, resp := v3Put(c, "d1", d, d["revision"]); code != 200 {
		t.Fatalf("unrelated change refused: %d %v", code, resp)
	}
	if gw, gh := folderBox(t, r, "d1", "g1"); gw != w || gh != h {
		t.Errorf("folder box %v×%v after save, want its stored %v×%v (never grown on save)", gw, gh, w, h)
	}
	if got := itemByID(v3Body(t, c, "d1"), "e1")["name"]; got != "Renamed" {
		t.Errorf("the tile's name after save: %v", got)
	}
}

// (b) Resizing the folder to a size still below its minimum is refused in plain words;
// shrinking it further too. Nothing is changed by either.
func TestKeptSmallFolder_ResizeBelowMinimumRefused(t *testing.T) {
	r, router, w, _, mw, mh := seedSmallFolder(t)
	c := newClient(t, router)
	for _, nw := range []int{w + 1, w - 1} {
		before := tablesDump(t, r.storeDB)
		d := v3Body(t, c, "d1")
		wireItemOfKind(d, "folder")["placement"].(map[string]any)["w"] = nw
		code, resp := v3Put(c, "d1", d, d["revision"])
		if code != 400 {
			t.Fatalf("resize to width %v: %d %v, want 400", nw, code, resp)
		}
		msg, _ := resp["error"].(string)
		if want := tooSmallText("Group", "Tab"); msg != want {
			t.Errorf("refusal\n %q\nwant\n %q", msg, want)
		}
		noIDsOrJargon(t, msg)
		assertNothingChanged(t, r.storeDB, before, fmt.Sprintf("a resize to width %v", nw))
	}
	// Made big enough: saved.
	d := v3Body(t, c, "d1")
	p := wireItemOfKind(d, "folder")["placement"].(map[string]any)
	p["w"], p["h"] = mw, mh
	if code, resp := v3Put(c, "d1", d, d["revision"]); code != 200 {
		t.Fatalf("resize to the minimum: %d %v", code, resp)
	}
	if gw, gh := folderBox(t, r, "d1", "g1"); gw != mw || gh != mh {
		t.Errorf("folder box %v×%v after save, want %v×%v", gw, gh, mw, mh)
	}
}

// (b2) Task 32 (Task 41 review M1): a save that keeps the folder's id and
// stored size but gives it contents that need more room (here: the contents
// size raised to Large) made it worse, so it is refused like a resize, and
// nothing is changed. Only a minimum no larger than the stored one keeps the
// size (released 3.1's rule, configdoc keptSmall).
func TestKeptSmallFolder_RaisedMinimumRefused(t *testing.T) {
	r, router, w, h, mw, mh := seedSmallFolder(t)
	c := newClient(t, router)
	before := tablesDump(t, r.storeDB)
	d := v3Body(t, c, "d1")
	g := wireItemOfKind(d, "folder")
	f := g["folder"].(map[string]any)
	delete(f, "itemSizing")
	f["contentSize"] = "large"
	it := assembled(t, r, "d1").Tabs[0].Items[0]
	it.Folder.ItemSizing, it.Folder.ContentSize = "", "large"
	if nw, nh := store.FolderMinCells(it); nw <= mw && nh <= mh {
		t.Fatalf("Large contents need %d×%d, not more than the stored %d×%d: the test needs a bigger minimum", nw, nh, mw, mh)
	}
	p := g["placement"].(map[string]any)
	if gw, gh := p["w"], p["h"]; gw != float64(w) || gh != float64(h) {
		t.Fatalf("the save should keep the stored size %v×%v, sends %v×%v", w, h, gw, gh)
	}
	code, resp := v3Put(c, "d1", d, d["revision"])
	if code != 400 {
		t.Fatalf("raised minimum at the stored size: %d %v, want 400", code, resp)
	}
	msg, _ := resp["error"].(string)
	if want := tooSmallText("Group", "Tab"); msg != want {
		t.Errorf("refusal\n %q\nwant\n %q", msg, want)
	}
	noIDsOrJargon(t, msg)
	assertNothingChanged(t, r.storeDB, before, "a raised minimum at the stored size")
}

// (b3) A save that lowers the minimum of a folder kept small (here: its contents size made Small, so it needs less room)
// keeps it at its stored size: it didn't make it worse.
func TestKeptSmallFolder_LoweredMinimumKept(t *testing.T) {
	r, router, w, h, mw, mh := seedSmallFolder(t)
	// One cell smaller each way than seedSmallFolder leaves it, so that it is still below the lowered minimum.
	w, h = w-1, h-1
	setStored(t, r, fmt.Sprintf(`UPDATE folders SET open_w = %d, open_h = %d WHERE item_id = 'g1'`, w, h))
	c := newClient(t, router)
	d := v3Body(t, c, "d1")
	f := wireFolderOf(t, d)
	f["contentSize"] = "small"
	it := assembled(t, r, "d1").Tabs[0].Items[0]
	it.Folder.ContentSize = "small"
	if nw, nh := store.FolderMinCells(it); nw > mw || nh > mh || (nw == mw && nh == mh) {
		t.Fatalf("Small contents need %d×%d, not less than the stored %d×%d: the test needs a smaller minimum", nw, nh, mw, mh)
	} else if nw <= w && nh <= h {
		t.Fatalf("Small contents need %d×%d, which the stored %d×%d already holds: not a folder kept small", nw, nh, w, h)
	}
	if code, resp := v3Put(c, "d1", d, d["revision"]); code != 200 {
		t.Fatalf("lowered minimum at the stored size: %d %v, want 200", code, resp)
	}
	if gw, gh := folderBox(t, r, "d1", "g1"); gw != w || gh != h {
		t.Errorf("folder box %v×%v after save, want its stored %v×%v (never grown on save)", gw, gh, w, h)
	}
}

// (c) A new folder below its minimum is refused, while the stored undersized one is not named.
func TestKeptSmallFolder_NewUndersizedFolderRefused(t *testing.T) {
	r, router, w, h, _, _ := seedSmallFolder(t)
	c := newClient(t, router)
	before := tablesDump(t, r.storeDB)
	d := v3Body(t, c, "d1")
	g := wireItemOfKind(d, "folder")
	fresh := map[string]any{}
	for k, v := range g {
		fresh[k] = v
	}
	fresh["id"], fresh["name"] = "g-new", "Fresh"
	folder := map[string]any{}
	for k, v := range g["folder"].(map[string]any) {
		folder[k] = v
	}
	folder["items"] = []any{map[string]any{"id": "e-new", "kind": "link", "name": "New", "link": map[string]any{"url": "http://x", "statusCheck": false}}}
	fresh["folder"] = folder
	fresh["placement"] = map[string]any{"x": 0, "y": 40, "w": w, "h": h}
	tab := d["tabs"].([]any)[0].(map[string]any)
	tab["items"] = append(tab["items"].([]any), fresh)
	code, resp := v3Put(c, "d1", d, d["revision"])
	if code != 400 {
		t.Fatalf("new undersized folder: %d %v, want 400", code, resp)
	}
	msg, _ := resp["error"].(string)
	if want := tooSmallText("Fresh", "Tab"); msg != want {
		t.Errorf("refusal\n %q\nwant\n %q", msg, want)
	}
	if strings.Contains(msg, `"Group"`) {
		t.Errorf("the untouched stored folder is named too: %q", msg)
	}
	assertNothingChanged(t, r.storeDB, before, "a new undersized folder")
}

// (d) The owner's case: a report row's Edit… (Blocked status checks) saves the whole dashboard
// through PUT with only one tile's Status check turned Off — saved.
func TestKeptSmallFolder_ReportRowEditSaved(t *testing.T) {
	r, router, w, h, _, _ := seedSmallFolder(t)
	c := newClient(t, router)
	// The tile's status check On first (the seed leaves it Off), straight in its row.
	setStored(t, r, `UPDATE link_tiles SET status_check = 1 WHERE item_id = 'e1'`)
	if on := itemByID(v3Body(t, c, "d1"), "e1")["link"].(map[string]any)["statusCheck"]; on != true {
		t.Fatalf("the seeded tile's status check isn't On: %v", on)
	}
	d := v3Body(t, c, "d1")
	itemByID(d, "e1")["link"].(map[string]any)["statusCheck"] = false
	if code, resp := v3Put(c, "d1", d, d["revision"]); code != 200 {
		t.Fatalf("Status check Off refused: %d %v", code, resp)
	}
	if on := itemByID(v3Body(t, c, "d1"), "e1")["link"].(map[string]any)["statusCheck"]; on != false {
		t.Errorf("statusCheck not saved: %v", on)
	}
	// Report-row Delete: the tile removed from the folder, the folder left as stored — saved.
	d = v3Body(t, c, "d1")
	wireFolderOf(t, d)["items"] = []any{}
	if code, resp := v3Put(c, "d1", d, d["revision"]); code != 200 {
		t.Fatalf("report-row Delete refused: %d %v", code, resp)
	}
	if itemByID(v3Body(t, c, "d1"), "e1") != nil {
		t.Error("the deleted tile is still stored")
	}
	if gw, gh := folderBox(t, r, "d1", "g1"); gw != w || gh != h {
		t.Errorf("folder box %v×%v after saves, want its stored %v×%v", gw, gh, w, h)
	}
}

// The other save paths that verify a whole dashboard keep the stored undersized folder too:
// Duplicate here; Move to and Copy to in TestTablesTransferKeptSmallFolder.
func TestKeptSmallFolder_OtherSavePaths(t *testing.T) {
	t.Run("duplicate", func(t *testing.T) {
		_, router, _, _, _, _ := seedSmallFolder(t)
		c := newClient(t, router)
		if code, resp := c.do("POST", "/api/dashboards/d1/duplicate", nil); code != 200 {
			t.Fatalf("duplicate: %d %v", code, resp)
		}
	})
}
