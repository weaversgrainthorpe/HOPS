package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Move to, Copy to and their Undo write both dashboards' rows in ONE transaction, with today's checks: both revisions, both edit leases, the target still there.

func link(id, name string, x, y int) *store.Item {
	return &store.Item{ID: id, Kind: store.KindLink, Name: name, Placement: &store.Placement{X: x, Y: y},
		Link: &store.Link{URL: "https://" + id + ".example.com"}}
}

// seedTransfer saves "Lab" (one tab: two tiles and a folder) and "Home" (three tabs) straight into the tables, each at
// revision 1. Lab has an "Alpha" too, so a copy of Home's clashes there.
func seedTransfer(t *testing.T, r *Router) {
	t.Helper()
	// Lab's folder is exactly at its minimum, with a tile right below it: what is added to it makes it grow, and
	// pushes that tile down.
	lf := &store.Item{ID: "lf", Kind: store.KindFolder, Name: "Box", Folder: &store.Folder{Open: true, ShowTitle: true,
		Items: []*store.Item{{ID: "lf1", Kind: store.KindLink, Name: "Inner", Link: &store.Link{URL: "https://inner.example.com"}}}}}
	mw, mh := store.FolderMinCells(lf)
	lf.Placement = &store.Placement{X: 20, Y: 0, W: mw, H: mh}
	lab := &store.Dashboard{ID: "lab", Name: "Lab", Path: "/lab", Tabs: []*store.Tab{
		{ID: "lab-main", Name: "Main", Items: []*store.Item{link("l1", "Lima", 0, 0), link("l2", "Alpha", 0, 8), lf,
			link("l3", "Below", 20, mh)}},
	}}
	home := &store.Dashboard{ID: "home", Name: "Home", Path: "/home2", Tabs: []*store.Tab{
		{ID: "home-a", Name: "Apples", Items: []*store.Item{link("a", "Alpha", 0, 0), link("b", "Bravo", 4, 0),
			{ID: "hf", Kind: store.KindFolder, Name: "Tools", Placement: &store.Placement{X: 8, Y: 0, W: 14, H: 14},
				Folder: &store.Folder{Open: true, ShowTitle: true, Items: []*store.Item{
					{ID: "hf1", Kind: store.KindLink, Name: "Deep", Link: &store.Link{URL: "https://deep.example.com"}}}}},
			link("c", "Charlie", 24, 0)}},
		{ID: "home-b", Name: "Berries", Items: []*store.Item{link("d", "Delta", 0, 0)}},
		{ID: "home-c", Name: "Main", Items: []*store.Item{}},
	}}
	for _, d := range []*store.Dashboard{lab, home} {
		if _, err := store.SaveDashboard(t.Context(), r.storeDB, d, 0); err != nil {
			t.Fatalf("seed %s: %v", d.ID, err)
		}
	}
}

// wireMoveBody is a move or copy of items to Lab's Main tab (or a folder there).
func wireMoveBody(mode string, ids []string, folder string) map[string]any {
	target := map[string]any{"tabId": "lab-main", "atEnd": true}
	if folder != "" {
		target = map[string]any{"tabId": "lab-main", "folderId": folder}
	}
	return map[string]any{"format": store.ReadFormat, "mode": mode, "sourceId": "home", "sourceRevision": 1, "nodeIds": ids,
		"targetId": "lab", "targetRevision": 1, "target": target}
}

func assembled(t *testing.T, r *Router, id string) *store.Dashboard {
	t.Helper()
	tree, err := store.Assemble(t.Context(), r.storeDB, id)
	if err != nil {
		t.Fatal(err)
	}
	return tree.Dashboard
}

func itemIDs(items []*store.Item) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.ID)
	}
	return out
}

// Move: the tiles and the folder (with what it holds) leave Home and land at the end of Lab's tab, below
// everything there, in the order sent; both revisions go up by one, in one answer with the dashboards as they are
// now. The old code's copy is never written.
func TestTablesTransferMoveItems(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	session, csrf := loginTestUserWithCSRF(t, h)
	code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer", wireMoveBody("move", []string{"b", "hf"}, ""), session, csrf)
	if code != http.StatusOK || body["sourceRevision"] != float64(2) || body["targetRevision"] != float64(2) {
		t.Fatalf("move: %d %v", code, body)
	}
	if _, ok := body["layout"].(map[string]any); !ok {
		t.Fatalf("the answer has no layout: %v", body)
	}
	home, lab := assembled(t, r, "home"), assembled(t, r, "lab")
	if got := itemIDs(home.Tabs[0].Items); !slices.Equal(got, []string{"a", "c"}) {
		t.Fatalf("Home's tab after the move: %v", got)
	}
	labItems := lab.Tabs[0].Items
	if got := itemIDs(labItems); !slices.Equal(got, []string{"l1", "l2", "lf", "l3", "b", "hf"}) {
		t.Fatalf("Lab's tab after the move: %v", got)
	}
	bottom := 0
	for _, it := range labItems[:4] {
		_, hh, _ := store.TabSpan(it)
		bottom = max(bottom, it.Placement.Y+hh)
	}
	for _, it := range labItems[4:] {
		if it.Placement == nil || it.Placement.Y < bottom {
			t.Fatalf("%s isn't below everything on Lab: %+v (bottom %d)", it.ID, it.Placement, bottom)
		}
	}
	if f := labItems[5]; f.Folder == nil || len(f.Folder.Items) != 1 || f.Folder.Items[0].ID != "hf1" || f.Placement.W != 14 {
		t.Fatalf("the moved folder: %+v", f)
	}
}

// Copy: fresh ids for everything copied (the folder's contents too), a name that is taken there gets "(Copy)",
// the source isn't written (its revision stays), and the copies' ids come back in the order sent.
func TestTablesTransferCopyItems(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	session, csrf := loginTestUserWithCSRF(t, h)
	homeBefore := tablesDumpOf(t, r, "home")
	code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer", wireMoveBody("copy", []string{"a", "hf"}, ""), session, csrf)
	if code != http.StatusOK || body["sourceRevision"] != float64(1) || body["targetRevision"] != float64(2) {
		t.Fatalf("copy: %d %v", code, body)
	}
	newIDs, _ := body["newIds"].([]any)
	if len(newIDs) != 2 {
		t.Fatalf("newIds: %v", body["newIds"])
	}
	if tablesDumpOf(t, r, "home") != homeBefore {
		t.Fatal("a copy changed its source")
	}
	lab := assembled(t, r, "lab")
	items := lab.Tabs[0].Items
	if len(items) != 6 || items[4].ID != newIDs[0] || items[5].ID != newIDs[1] {
		t.Fatalf("Lab after the copy: %v, newIds %v", itemIDs(items), newIDs)
	}
	if items[4].ID == "a" || items[4].Name != "Alpha (Copy)" {
		t.Fatalf("the copied tile: id %q name %q (Lab has an Alpha)", items[4].ID, items[4].Name)
	}
	f := items[5]
	if f.ID == "hf" || f.Name != "Tools" || len(f.Folder.Items) != 1 || f.Folder.Items[0].ID == "hf1" || f.Folder.Items[0].Name != "Deep" {
		t.Fatalf("the copied folder: %+v / %+v", f, f.Folder.Items)
	}
	// Copied again: no id clash, and the name numbered.
	again := wireMoveBody("copy", []string{"a"}, "")
	again["targetRevision"] = 2
	if code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer", again, session, csrf); code != http.StatusOK {
		t.Fatalf("copy again: %d %v", code, body)
	}
	if got := assembled(t, r, "lab").Tabs[0].Items[6].Name; got != "Alpha (Copy 2)" {
		t.Fatalf("the second copy's name: %q", got)
	}
	_ = db
}

// Into a folder: the items go to the end of its list, a folder lands closed, and the folder's box grows when what
// it now holds needs more room, pushing what it overlaps below it (never refused for room).
func TestTablesTransferIntoAFolder(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	session, csrf := loginTestUserWithCSRF(t, h)
	code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer", wireMoveBody("move", []string{"hf", "a"}, "lf"), session, csrf)
	if code != http.StatusOK {
		t.Fatalf("move into a folder: %d %v", code, body)
	}
	lab := assembled(t, r, "lab")
	var box *store.Item
	for _, it := range lab.Tabs[0].Items {
		if it.ID == "lf" {
			box = it
		}
	}
	if box == nil || !slices.Equal(itemIDs(box.Folder.Items), []string{"lf1", "hf", "a"}) {
		t.Fatalf("the folder's items: %+v", box)
	}
	if in := box.Folder.Items[1]; in.Placement != nil || in.Folder.Open {
		t.Fatalf("a folder moved into a folder: placement %+v, open %v (want none, closed)", in.Placement, in.Folder.Open)
	}
	mw, mh := store.FolderMinCells(box)
	if box.Placement.W < mw || box.Placement.H < mh || box.Placement.H == 0 {
		t.Fatalf("the folder's box %dx%d is below its minimum %dx%d", box.Placement.W, box.Placement.H, mw, mh)
	}
	below := lab.Tabs[0].Items[3]
	if below.ID != "l3" || below.Placement.Y < box.Placement.Y+box.Placement.H {
		t.Fatalf("the tile below the grown folder wasn't pushed below it: %+v, folder %+v", below.Placement, box.Placement)
	}
}

// Whole tabs: moved to the end of the target's tabs (the source loses them); copied with fresh ids for the tab and
// all on it, "(Copy)" when the target has a tab by that name; moving every tab off a dashboard is refused.
func TestTablesTransferTabs(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	session, csrf := loginTestUserWithCSRF(t, h)
	tabsBody := func(mode string, tabs []string, srcRev, dstRev int) map[string]any {
		return map[string]any{"format": store.ReadFormat, "mode": mode, "sourceId": "home", "sourceRevision": srcRev, "tabIds": tabs,
			"targetId": "lab", "targetRevision": dstRev}
	}
	code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer", tabsBody("move", []string{"home-b"}, 1, 1), session, csrf)
	if code != http.StatusOK || body["sourceRevision"] != float64(2) || body["targetRevision"] != float64(2) {
		t.Fatalf("move a tab: %d %v", code, body)
	}
	lab := assembled(t, r, "lab")
	if len(lab.Tabs) != 2 || lab.Tabs[1].ID != "home-b" || lab.Tabs[1].Items[0].ID != "d" {
		t.Fatalf("Lab's tabs: %+v", lab.Tabs)
	}
	if home := assembled(t, r, "home"); len(home.Tabs) != 2 {
		t.Fatalf("Home kept the moved tab: %d tabs", len(home.Tabs))
	}
	code, body = send(t, h, http.MethodPost, "/api/dashboards/transfer", tabsBody("copy", []string{"home-a", "home-c"}, 2, 2), session, csrf)
	if code != http.StatusOK || body["sourceRevision"] != float64(2) || body["targetRevision"] != float64(3) {
		t.Fatalf("copy two tabs: %d %v", code, body)
	}
	lab = assembled(t, r, "lab")
	if len(lab.Tabs) != 4 || lab.Tabs[2].ID == "home-a" || lab.Tabs[2].Name != "Apples" || lab.Tabs[3].Name != "Main (Copy)" {
		t.Fatalf("Lab's tabs after the copy: %+v", lab.Tabs)
	}
	lab.Walk(func(tab *store.Tab, _ []*store.Item, it *store.Item) {
		if tab.ID == lab.Tabs[2].ID && slices.Contains([]string{"a", "b", "hf", "hf1", "c"}, it.ID) {
			t.Errorf("a copied tab kept the id %q", it.ID)
		}
	})
	before := tablesDump(t, db)
	code, body = send(t, h, http.MethodPost, "/api/dashboards/transfer", tabsBody("move", []string{"home-a", "home-c"}, 2, 3), session, csrf)
	if code != http.StatusBadRequest || !strings.Contains(body["error"].(string), `Can't move every tab off the dashboard "Home"`) {
		t.Fatalf("moving every tab: %d %v", code, body)
	}
	if tablesDump(t, db) != before {
		t.Fatal("a refused move changed something")
	}
}

// Refused, nothing written, said in plain words naming what: a stale target or source (the conflict, naming that
// dashboard), the target being edited in another browser, the target tab or folder gone, a ticked item gone, the
// same dashboard, a page from before HOPS was upgraded (no format), and the dashboards gone.
func TestTablesTransferRefusals(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	session, csrf := loginTestUserWithCSRF(t, h)
	before := tablesDump(t, db)
	with := func(change func(b map[string]any)) map[string]any {
		b := wireMoveBody("move", []string{"a"}, "")
		change(b)
		return b
	}
	for _, c := range []struct {
		what   string
		body   map[string]any
		status int
		want   string
	}{
		{"a stale target", with(func(b map[string]any) { b["targetRevision"] = 7 }), http.StatusConflict, "conflict"},
		{"a stale source", with(func(b map[string]any) { b["sourceRevision"] = 0 }), http.StatusConflict, "conflict"},
		{"the target tab gone", with(func(b map[string]any) { b["target"] = map[string]any{"tabId": "gone"} }), http.StatusBadRequest,
			"The tab you chose is no longer on that dashboard. Reload the page and choose again."},
		{"the target folder gone", with(func(b map[string]any) { b["target"] = map[string]any{"tabId": "lab-main", "folderId": "gone"} }),
			http.StatusBadRequest, "The folder you chose is no longer on that tab. Reload the page and choose again."},
		{"a ticked tile gone", with(func(b map[string]any) { b["nodeIds"] = []string{"a", "gone"} }), http.StatusBadRequest,
			"One of the ticked tiles or folders is no longer on that dashboard. Reload the page and try again."},
		{"a tile inside a ticked folder", with(func(b map[string]any) { b["nodeIds"] = []string{"hf", "hf1"} }), http.StatusBadRequest,
			`Some of the ticked tiles and folders are inside the ticked folder "Tools": untick them, then try again.`},
		{"the source gone", with(func(b map[string]any) { b["sourceId"] = "gone" }), http.StatusNotFound,
			"The dashboard you are moving or copying from is no longer on HOPS. Reload the page."},
		{"the target gone", with(func(b map[string]any) { b["targetId"] = "gone" }), http.StatusNotFound,
			"The dashboard you are moving or copying to is no longer on HOPS. Reload the page."},
		{"a page from before HOPS was upgraded", with(func(b map[string]any) { delete(b, "format") }), http.StatusConflict, "page_out_of_date"},
	} {
		code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer", c.body, session, csrf)
		if code != c.status || body["error"] != c.want {
			t.Errorf("%s: %d %v", c.what, code, body)
		}
		if c.status == http.StatusConflict && c.want == "conflict" {
			name := map[string]string{"lab": "Lab", "home": "Home"}[body["dashboardId"].(string)]
			if body["dashboardName"] != name || name == "" {
				t.Errorf("%s: the conflict doesn't name the dashboard: %v", c.what, body)
			}
		}
	}
	if tablesDump(t, db) != before {
		t.Fatal("a refused move changed something")
	}
	// The target being edited in another browser.
	code, lease := send(t, h, http.MethodPost, "/api/dashboards/lab/edit-lease", map[string]any{"token": ""}, session, csrf)
	if code != http.StatusOK {
		t.Fatalf("lease: %d %v", code, lease)
	}
	other, otherCSRF := loginTestUserWithCSRF(t, h)
	code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer", wireMoveBody("copy", []string{"a"}, ""), other, otherCSRF)
	if code != http.StatusConflict || body["editLease"] != true || !strings.Contains(body["error"].(string), `"Lab" is being edited in another browser`) {
		t.Fatalf("the target leased elsewhere: %d %v", code, body)
	}
	if tablesDump(t, db) != before {
		t.Fatal("a move refused by the lease changed something")
	}
	// The editor's own lease never refuses it.
	if code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer", wireMoveBody("copy", []string{"a"}, ""), session, csrf,
		editLeaseHeader, lease["token"].(string)); code != http.StatusOK {
		t.Fatalf("the editor's own move: %d %v", code, body)
	}
}

// A move that fails part-way, after the source's rows were written, changes neither dashboard, and says so in one
// plain sentence.
func TestTablesTransferFailingPartWayChangesNeither(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	session, csrf := loginTestUserWithCSRF(t, h)
	for _, s := range []string{`CREATE TABLE boom (x INTEGER)`,
		`CREATE TRIGGER boom_on_item AFTER INSERT ON items WHEN NEW.id = 'b' BEGIN INSERT INTO boom VALUES (1); END`, `DROP TABLE boom`} {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	before := tablesDump(t, db)
	code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer", wireMoveBody("move", []string{"a", "b"}, ""), session, csrf)
	if code != http.StatusInternalServerError || body["error"] != "Couldn't move or copy between the dashboards, neither dashboard was "+
		"changed. Try again; if it keeps happening, restart HOPS from Settings › Global settings." {
		t.Fatalf("%d %v", code, body)
	}
	if tablesDump(t, db) != before {
		t.Fatal("a move that failed part-way changed something")
	}
}

// wireUndoBody is the Undo of a move: each dashboard as the page held it before the move (the read's wire tree), at
// the revision the move left it.
func wireUndoBody(src, dst map[string]any, srcRev, dstRev any, kind string) map[string]any {
	b := map[string]any{"format": store.ReadFormat,
		"source": map[string]any{"id": src["id"], "revision": srcRev, "dashboard": src},
		"target": map[string]any{"id": dst["id"], "revision": dstRev, "dashboard": dst}}
	if kind != "" {
		b["kind"] = kind
	}
	return b
}

// Undo puts both dashboards back as they were, in one transaction; after the target was changed it is refused
// naming it, and nothing is half-undone; an undo that would change more than the items is refused.
func TestTablesUndoTransfer(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	session, csrf := loginTestUserWithCSRF(t, h)
	homeBefore, labBefore := wireOf(t, h, session, "home"), wireOf(t, h, session, "lab")
	homeRows, labRows := tablesDumpOf(t, r, "home"), tablesDumpOf(t, r, "lab")
	if code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer", wireMoveBody("move", []string{"b", "hf"}, ""), session, csrf); code != http.StatusOK {
		t.Fatalf("move: %d %v", code, body)
	}
	// A body changing a dashboard's own field is refused, nothing changed.
	moved := tablesDump(t, db)
	renamed := map[string]any{}
	for k, v := range homeBefore {
		renamed[k] = v
	}
	renamed["name"] = "Not Home"
	code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer/undo", wireUndoBody(renamed, labBefore, 2, 2, ""), session, csrf)
	if code != http.StatusBadRequest || !strings.Contains(body["error"].(string), "Can't undo the move") {
		t.Fatalf("an undo changing the name: %d %v", code, body)
	}
	if tablesDump(t, db) != moved {
		t.Fatal("a refused undo changed something")
	}
	code, body = send(t, h, http.MethodPost, "/api/dashboards/transfer/undo", wireUndoBody(homeBefore, labBefore, 2, 2, ""), session, csrf)
	if code != http.StatusOK || body["sourceRevision"] != float64(3) || body["targetRevision"] != float64(3) {
		t.Fatalf("undo: %d %v", code, body)
	}
	if !sameRowsBut(tablesDumpOf(t, r, "home"), homeRows) || !sameRowsBut(tablesDumpOf(t, r, "lab"), labRows) {
		t.Fatalf("after the undo:\n%s\nwant\n%s", tablesDumpOf(t, r, "home"), homeRows)
	}
	// Moved again, then Lab changed: the undo is refused naming Lab, nothing is half-undone.
	again := wireMoveBody("move", []string{"b", "hf"}, "")
	again["sourceRevision"], again["targetRevision"] = 3, 3
	if code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer", again, session, csrf); code != http.StatusOK {
		t.Fatalf("move again: %d %v", code, body)
	}
	lab := wireOf(t, h, session, "lab")
	itemByID(lab, "l1")["name"] = "Lima changed"
	if code, body := send(t, h, http.MethodPut, "/api/dashboards/lab", saveBody(lab, lab["revision"]), session, csrf); code != http.StatusOK {
		t.Fatalf("change Lab: %d %v", code, body)
	}
	changed := tablesDump(t, db)
	code, body = send(t, h, http.MethodPost, "/api/dashboards/transfer/undo", wireUndoBody(homeBefore, labBefore, 4, 4, ""), session, csrf)
	if code != http.StatusConflict || body["dashboardName"] != "Lab" || body["dashboardId"] != "lab" ||
		body["detail"] != `Can't undo the move: the dashboard "Lab" has changed since. Nothing was changed.` {
		t.Fatalf("undo after Lab changed: %d %v", code, body)
	}
	if tablesDump(t, db) != changed {
		t.Fatal("a refused undo changed something")
	}
}

// The Undo of a move of whole tabs: both put back; the tabs given back must be the tabs taken.
func TestTablesUndoTransferTabs(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	session, csrf := loginTestUserWithCSRF(t, h)
	homeBefore, labBefore := wireOf(t, h, session, "home"), wireOf(t, h, session, "lab")
	homeRows := tablesDumpOf(t, r, "home")
	body := map[string]any{"format": store.ReadFormat, "mode": "move", "sourceId": "home", "sourceRevision": 1, "tabIds": []string{"home-b"},
		"targetId": "lab", "targetRevision": 1}
	if code, resp := send(t, h, http.MethodPost, "/api/dashboards/transfer", body, session, csrf); code != http.StatusOK {
		t.Fatalf("move a tab: %d %v", code, resp)
	}
	// Without kind "tabs" the strips differ by a whole tab: refused.
	moved := tablesDump(t, db)
	if code, resp := send(t, h, http.MethodPost, "/api/dashboards/transfer/undo", wireUndoBody(homeBefore, labBefore, 2, 2, ""), session, csrf); code != http.StatusBadRequest {
		t.Fatalf("an items undo of a tab move: %d %v", code, resp)
	}
	if tablesDump(t, db) != moved {
		t.Fatal("a refused undo changed something")
	}
	if code, resp := send(t, h, http.MethodPost, "/api/dashboards/transfer/undo", wireUndoBody(homeBefore, labBefore, 2, 2, "tabs"), session, csrf); code != http.StatusOK {
		t.Fatalf("undo a tab move: %d %v", code, resp)
	}
	if !sameRowsBut(tablesDumpOf(t, r, "home"), homeRows) {
		t.Fatal("Home after the undo differs from before the move")
	}
}

// A visitor can't move, copy or undo, and is told nothing about the dashboards.
func TestTablesVisitorsCantTransfer(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	before := tablesDump(t, db)
	for _, c := range []struct {
		path string
		body any
	}{{"/api/dashboards/transfer", wireMoveBody("move", []string{"a"}, "")}, {"/api/dashboards/transfer/undo", wireUndoBody(map[string]any{"id": "home"},
		map[string]any{"id": "lab"}, 1, 1, "")}} {
		b, _ := json.Marshal(c.body)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, c.path, bytes.NewReader(b)))
		if w.Code != http.StatusUnauthorized && w.Code != http.StatusForbidden {
			t.Fatalf("visitor %s: %d %s", c.path, w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "Home") || strings.Contains(w.Body.String(), "Lab") || strings.Contains(w.Body.String(), "revision") {
			t.Fatalf("a visitor was told about the dashboards: %s", w.Body.String())
		}
	}
	if tablesDump(t, db) != before {
		t.Fatal("a visitor changed something")
	}
}

// tablesDumpOf is one dashboard as the store holds it.
func tablesDumpOf(t *testing.T, r *Router, id string) string {
	t.Helper()
	b, _ := json.Marshal(assembled(t, r, id))
	return string(b)
}

// sameRowsBut: two dumps of one dashboard are the same but for its revision.
func sameRowsBut(a, b string) bool {
	var x, y map[string]any
	if json.Unmarshal([]byte(a), &x) != nil || json.Unmarshal([]byte(b), &y) != nil {
		return false
	}
	delete(x, "revision")
	delete(y, "revision")
	ax, _ := json.Marshal(x)
	by, _ := json.Marshal(y)
	return string(ax) == string(by)
}

// Both Undo kinds keep each dashboard's own settings as stored: the page leaves them out of its copies (a move never
// changes them), and the Undo neither drops them nor is refused for them.
func TestTablesUndoKeepsSettings(t *testing.T) {
	for _, kind := range []string{"", "tabs"} {
		t.Run("kind="+kind, func(t *testing.T) {
			r, h, _ := tablesInstall(t, "v2_basic.v31.json")
			seedTransfer(t, r)
			off, idle, every, anim := false, 30, 5, true
			for _, c := range []struct {
				id string
				s  store.DashSettings
			}{{"home", store.DashSettings{StatusChecksEnabled: &off, EditIdleTimeoutMinutes: &idle}},
				{"lab", store.DashSettings{StatusCheckIntervalMinutes: &every, AnimatedFolderBackgrounds: &anim}}} {
				d := assembled(t, r, c.id)
				d.Settings = c.s
				if _, err := store.SaveDashboard(t.Context(), r.storeDB, d, d.Revision); err != nil {
					t.Fatalf("settings on %s: %v", c.id, err)
				}
			}
			session, csrf := loginTestUserWithCSRF(t, h)
			homeRows, labRows := tablesDumpOf(t, r, "home"), tablesDumpOf(t, r, "lab")
			homeBefore, labBefore := wireOf(t, h, session, "home"), wireOf(t, h, session, "lab")
			// The page's copies: settings left out (editSession.ts sideOf).
			delete(homeBefore, "settings")
			delete(labBefore, "settings")
			move := wireMoveBody("move", []string{"b", "hf"}, "")
			if kind == "tabs" {
				move = map[string]any{"format": store.ReadFormat, "mode": "move", "sourceId": "home", "tabIds": []string{"home-b"},
					"targetId": "lab"}
			}
			move["sourceRevision"], move["targetRevision"] = 2, 2
			if code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer", move, session, csrf); code != http.StatusOK {
				t.Fatalf("move: %d %v", code, body)
			}
			if code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer/undo", wireUndoBody(homeBefore, labBefore, 3, 3, kind), session, csrf); code != http.StatusOK {
				t.Fatalf("undo: %d %v", code, body)
			}
			if got := tablesDumpOf(t, r, "home"); !sameRowsBut(got, homeRows) {
				t.Fatalf("Home after the undo:\n%s\nwant\n%s", got, homeRows)
			}
			if got := tablesDumpOf(t, r, "lab"); !sameRowsBut(got, labRows) {
				t.Fatalf("Lab after the undo:\n%s\nwant\n%s", got, labRows)
			}
		})
	}
}

// Review 3.12 N1: an Undo refused because it would change a part of the dashboard or a tab names that part as its
// dialog shows it, never the field's key.
func TestUndoRefusalNamesThePartAsItsDialogDoes(t *testing.T) {
	tab := func(color string) configdoc.Obj {
		return configdoc.Obj{"id": "t1", "name": "Main", "color": color, "items": []any{}}
	}
	dash := func(size, color string) configdoc.Obj {
		return configdoc.Obj{"id": "d1", "name": "Home", "path": "/home", "newItemSize": size, "tabs": []any{tab(color)}}
	}
	for _, c := range []struct {
		name string
		ae   *apiError
		want string
	}{
		{"items, a dashboard setting", undoOnlyItemsDiffer(dash("small", "red"), dash("large", "red")),
			`Can't undo the move: it would change the setting "Size for new tiles and folders" of the dashboard "Home", which a move never changes. Nothing was changed.`},
		{"items, a tab's colour", undoOnlyItemsDiffer(dash("small", "red"), dash("small", "blue")),
			`Can't undo the move: it would change the colours of the tab "Main" of the dashboard "Home", which a move never changes. Nothing was changed.`},
	} {
		if c.ae == nil || fmt.Sprint(c.ae.body["error"]) != c.want {
			t.Errorf("%s: %+v, want %q", c.name, c.ae, c.want)
		}
	}
	_, _, ae := undoOnlyTabsDiffer(dash("small", "red"), dash("large", "red"))
	if want := `Can't undo the move: it would change the setting "Size for new tiles and folders" of the dashboard "Home", which a move of tabs never changes. Nothing was changed.`; ae == nil || fmt.Sprint(ae.body["error"]) != want {
		t.Errorf("tabs, a dashboard setting: %+v", ae)
	}
}
