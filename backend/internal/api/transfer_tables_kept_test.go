package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Phase 3.3: what the old code's Move to, Copy to and Undo tests checked, on the tables (the old handlers are gone).

// A move never renames, and its answer has no new ids: the moved tile is the same tile.
func TestTablesTransferMoveNeverRenames(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	session, csrf := loginTestUserWithCSRF(t, h)
	code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer", wireMoveBody("move", []string{"a"}, ""), session, csrf)
	if code != http.StatusOK {
		t.Fatalf("move: %d %v", code, body)
	}
	if _, has := body["newIds"]; has {
		t.Fatalf("a move answered new ids: %v", body)
	}
	items := assembled(t, r, "lab").Tabs[0].Items
	if moved := items[len(items)-1]; moved.ID != "a" || moved.Name != "Alpha" {
		t.Fatalf("the moved tile (Lab has an Alpha too): %+v", moved)
	}
}

// setStored stores a value HOPS no longer takes (as an older version could), straight in the rows.
func setStored(t *testing.T, r *Router, stmt string) {
	t.Helper()
	if _, err := r.storeDB.Exec(stmt); err != nil {
		t.Fatal(err)
	}
}

// A tile's stored address HOPS refuses today stays while it is the same tile: a move keeps it; a copy is a new
// tile, so its address is checked as new and the copy is refused, naming the tile, with nothing written.
func TestTablesTransferStoredAddress(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	setStored(t, r, `UPDATE link_tiles SET url = 'rdp://old-host' WHERE item_id = 'a'`)
	session, csrf := loginTestUserWithCSRF(t, h)
	before := tablesDump(t, db)
	code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer", wireMoveBody("copy", []string{"a"}, ""), session, csrf)
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(body["error"]), "Alpha") {
		t.Fatalf("a copy of a tile with a stored address HOPS refuses: %d %v", code, body)
	}
	if tablesDump(t, db) != before {
		t.Fatal("a refused copy changed something")
	}
	if code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer", wireMoveBody("move", []string{"a"}, ""), session, csrf); code != http.StatusOK {
		t.Fatalf("a move of it: %d %v", code, body)
	}
	items := assembled(t, r, "lab").Tabs[0].Items
	if moved := items[len(items)-1]; moved.ID != "a" || moved.Link.URL != "rdp://old-host" {
		t.Fatalf("the moved tile's address: %+v", moved.Link)
	}
}

// A folder stored below its minimum (as an older version kept it) moves and copies as it is, alone or on its
// tab, and a copy onto the dashboard holding it isn't refused for it (Task 41).
func TestTablesTransferKeptSmallFolder(t *testing.T) {
	for _, c := range []struct {
		what string
		body func() map[string]any
	}{
		{"move it", func() map[string]any { return wireMoveBody("move", []string{"hf"}, "") }},
		{"copy it", func() map[string]any { return wireMoveBody("copy", []string{"hf"}, "") }},
		{"move its tab", func() map[string]any {
			return map[string]any{"format": store.ReadFormat, "mode": "move", "sourceId": "home", "sourceRevision": 1,
				"tabIds": []string{"home-a"}, "targetId": "lab", "targetRevision": 1}
		}},
		{"copy its tab", func() map[string]any {
			return map[string]any{"format": store.ReadFormat, "mode": "copy", "sourceId": "home", "sourceRevision": 1,
				"tabIds": []string{"home-a"}, "targetId": "lab", "targetRevision": 1}
		}},
		{"copy onto its dashboard", func() map[string]any {
			return map[string]any{"format": store.ReadFormat, "mode": "copy", "sourceId": "lab", "sourceRevision": 1,
				"nodeIds": []string{"l1"}, "targetId": "home", "targetRevision": 1, "target": map[string]any{"tabId": "home-a"}}
		}},
	} {
		t.Run(c.what, func(t *testing.T) {
			r, h, _ := tablesInstall(t, "v2_basic.v31.json")
			seedTransfer(t, r)
			setStored(t, r, `UPDATE folders SET open_w = 3, open_h = 3 WHERE item_id = 'hf'`)
			session, csrf := loginTestUserWithCSRF(t, h)
			if code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer", c.body(), session, csrf); code != http.StatusOK {
				t.Fatalf("%d %v", code, body)
			}
			if c.what == "move it" {
				items := assembled(t, r, "lab").Tabs[0].Items
				if f := items[len(items)-1]; f.ID != "hf" || f.Placement.W != 3 || f.Placement.H != 3 {
					t.Fatalf("the moved folder's box: %+v", f.Placement)
				}
			}
		})
	}
}

// A folder coming out of a folder onto a tab gets its open box: its size × 3 by × 2, raised to its minimum.
func TestTablesTransferFolderOutOfAFolderGetsItsBox(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	home := assembled(t, r, "home")
	inner := &store.Item{ID: "nf", Kind: store.KindFolder, Name: "Inner", Size: "small", Folder: &store.Folder{ContentSize: "large",
		ShowTitle: true, Items: []*store.Item{}}}
	hf := home.Tabs[0].Items[2]
	hf.Folder.Items = append(hf.Folder.Items, inner)
	mw, mh := store.FolderMinCells(hf)
	hf.Placement.W, hf.Placement.H = max(hf.Placement.W, mw), max(hf.Placement.H, mh)
	if _, err := store.SaveDashboard(t.Context(), r.storeDB, home, 1); err != nil {
		t.Fatal(err)
	}
	session, csrf := loginTestUserWithCSRF(t, h)
	body := wireMoveBody("move", []string{"nf"}, "")
	body["sourceRevision"] = 2
	if code, resp := send(t, h, http.MethodPost, "/api/dashboards/transfer", body, session, csrf); code != http.StatusOK {
		t.Fatalf("move: %d %v", code, resp)
	}
	items := assembled(t, r, "lab").Tabs[0].Items
	got := items[len(items)-1]
	want := *got
	want.Placement = nil
	w, hh, _ := store.TabSpan(&want)
	if got.ID != "nf" || got.Placement.W != w || got.Placement.H != hh || w <= 6 {
		t.Fatalf("the folder out of a folder: %+v, want %d×%d (Small × 3 is only 6 wide)", got.Placement, w, hh)
	}
}

// Onto a target already holding the most tabs a dashboard may have: refused naming the tabs, nothing written.
func TestTablesTransferTooManyTabs(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	lab := assembled(t, r, "lab")
	for i := len(lab.Tabs); i < store.MaxTabs; i++ {
		lab.Tabs = append(lab.Tabs, &store.Tab{ID: fmt.Sprintf("fill-%d", i), Name: "Fill", Items: []*store.Item{}})
	}
	if _, err := store.SaveDashboard(t.Context(), r.storeDB, lab, 1); err != nil {
		t.Fatal(err)
	}
	session, csrf := loginTestUserWithCSRF(t, h)
	before := tablesDump(t, db)
	code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer", map[string]any{"format": store.ReadFormat, "mode": "copy",
		"sourceId": "home", "sourceRevision": 1, "tabIds": []string{"home-b"}, "targetId": "lab", "targetRevision": 2}, session, csrf)
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(body["error"]), "tabs") {
		t.Fatalf("one tab too many: %d %v", code, body)
	}
	if tablesDump(t, db) != before {
		t.Fatal("a refused copy changed something")
	}
}

// A big move onto a full tab stays quick (the free-cell search has a budget).
func TestTablesTransferBigMoveIsBounded(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	grid := func(prefix string, n int) []*store.Item {
		out := make([]*store.Item, n)
		for i := range out {
			out[i] = &store.Item{ID: fmt.Sprintf("%s%d", prefix, i), Kind: store.KindLink, Name: "T", Size: "small",
				Placement: &store.Placement{X: (i % 12) * 2, Y: (i / 12) * 2}, Link: &store.Link{URL: "https://x.example.com"}}
		}
		return out
	}
	home, lab := assembled(t, r, "home"), assembled(t, r, "lab")
	home.Tabs[1].Items = grid("s", 2000)
	lab.Tabs[0].Items = grid("u", 2400)
	for _, d := range []*store.Dashboard{home, lab} {
		if _, err := store.SaveDashboard(t.Context(), r.storeDB, d, 1); err != nil {
			t.Fatal(err)
		}
	}
	ids := make([]string, 2000)
	for i := range ids {
		ids[i] = fmt.Sprintf("s%d", i)
	}
	session, csrf := loginTestUserWithCSRF(t, h)
	body := wireMoveBody("move", ids, "")
	body["sourceRevision"], body["targetRevision"] = 2, 2
	body["target"] = map[string]any{"tabId": "lab-main"}
	start := time.Now()
	code, resp := send(t, h, http.MethodPost, "/api/dashboards/transfer", body, session, csrf)
	if code != http.StatusOK && code != http.StatusBadRequest { // 400 only if a dashboard's bounds trip
		t.Fatalf("%d %.300v", code, resp)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Fatalf("the move took %v", took)
	}
}

// What the Undo refuses before anything is written, each said: a body that isn't an undo, the same dashboard
// twice, a dashboard whose id doesn't match, one that is gone, a page from before HOPS was updated, an address
// planted on a new tile, a stored address changed, a tile on both dashboards, a field the wire form doesn't have;
// and a second Undo of the same move.
func TestTablesUndoRefusals(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	setStored(t, r, `UPDATE link_tiles SET url = 'rdp://old-host' WHERE item_id = 'b'`)
	session, csrf := loginTestUserWithCSRF(t, h)
	home, lab := wireOf(t, h, session, "home"), wireOf(t, h, session, "lab")
	if code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer", wireMoveBody("move", []string{"b", "hf"}, ""), session, csrf); code != http.StatusOK {
		t.Fatalf("move: %d %v", code, body)
	}
	labMoved := wireOf(t, h, session, "lab")
	copyOf := func(m map[string]any) map[string]any { return clone(t, m) }
	withTile := func(d map[string]any, tile map[string]any) map[string]any {
		c := copyOf(d)
		tab := c["tabs"].([]any)[0].(map[string]any)
		tab["items"] = append(tab["items"].([]any), tile)
		return c
	}
	plantedAt := withTile(home, map[string]any{"id": "planted", "kind": "link", "name": "Planted", "size": "small",
		"placement": map[string]any{"x": 0, "y": 30}, "link": map[string]any{"url": "rdp://old-host"}})
	changed := copyOf(home)
	itemByID(changed, "b")["link"].(map[string]any)["url"] = "rdp://old-hosx"
	extra := copyOf(home)
	extra["tabs"].([]any)[0].(map[string]any)["mystery"] = 1
	before := tablesDump(t, db)
	for _, c := range []struct {
		what   string
		body   map[string]any
		status int
		want   string
	}{
		{"no ids", map[string]any{"format": store.ReadFormat}, http.StatusBadRequest, "required"},
		{"the same dashboard", wireUndoBody(home, home, 2, 2, ""), http.StatusBadRequest, "same dashboard"},
		{"an id that doesn't match", func() map[string]any {
			b := wireUndoBody(home, lab, 2, 2, "")
			b["target"].(map[string]any)["dashboard"] = home
			return b
		}(), http.StatusBadRequest, "does not match"},
		{"no dashboard", func() map[string]any {
			b := wireUndoBody(home, lab, 2, 2, "")
			delete(b["target"].(map[string]any), "dashboard")
			return b
		}(), http.StatusBadRequest, "required"},
		{"a dashboard that is gone", func() map[string]any {
			g := copyOf(lab)
			g["id"] = "gone"
			return wireUndoBody(home, g, 2, 2, "")
		}(), http.StatusNotFound, undoGone},
		{"a page from before HOPS was updated", func() map[string]any {
			b := wireUndoBody(home, lab, 2, 2, "")
			delete(b, "format")
			return b
		}(), http.StatusConflict, "layout_version_mismatch"},
		{"an address planted on a new tile", wireUndoBody(plantedAt, lab, 2, 2, ""), http.StatusBadRequest, "Planted"},
		{"a stored address changed", wireUndoBody(changed, lab, 2, 2, ""), http.StatusBadRequest, "Bravo"},
		{"a tile left on both", wireUndoBody(home, labMoved, 2, 2, ""), http.StatusBadRequest, "neither dashboard was changed"},
		{"a field the wire form doesn't have", wireUndoBody(extra, lab, 2, 2, ""), http.StatusBadRequest, "mystery"},
	} {
		code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer/undo", c.body, session, csrf)
		if code != c.status || !strings.Contains(fmt.Sprint(body["error"]), c.want) {
			t.Errorf("%s: %d %v", c.what, code, body)
		}
	}
	if tablesDump(t, db) != before {
		t.Fatal("a refused undo changed something")
	}
	// Undone once; the same Undo again is the conflict, nothing changed.
	if code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer/undo", wireUndoBody(home, lab, 2, 2, ""), session, csrf); code != http.StatusOK {
		t.Fatalf("undo: %d %v", code, body)
	}
	if b := assembled(t, r, "home").Tabs[0].Items[1]; b.ID != "b" || b.Link.URL != "rdp://old-host" {
		t.Fatalf("the undone tile's stored address: %+v", b.Link)
	}
	undone := tablesDump(t, db)
	if code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer/undo", wireUndoBody(home, lab, 2, 2, ""), session, csrf); code != http.StatusConflict {
		t.Fatalf("a second undo: %d %v", code, body)
	}
	if tablesDump(t, db) != undone {
		t.Fatal("a second undo changed something")
	}
}

// The Undo of a move into a folder puts the folder back as it was (what it holds, its grown box) and the tile
// its growth pushed down.
func TestTablesUndoMoveIntoAFolder(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	session, csrf := loginTestUserWithCSRF(t, h)
	home, lab := wireOf(t, h, session, "home"), wireOf(t, h, session, "lab")
	homeRows, labRows := tablesDumpOf(t, r, "home"), tablesDumpOf(t, r, "lab")
	if code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer", wireMoveBody("move", []string{"hf", "a"}, "lf"), session, csrf); code != http.StatusOK {
		t.Fatalf("move: %d %v", code, body)
	}
	if code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer/undo", wireUndoBody(home, lab, 2, 2, ""), session, csrf); code != http.StatusOK {
		t.Fatalf("undo: %d %v", code, body)
	}
	if !sameRowsBut(tablesDumpOf(t, r, "home"), homeRows) || !sameRowsBut(tablesDumpOf(t, r, "lab"), labRows) {
		t.Fatal("the undo didn't put both dashboards back as they were")
	}
}

// Both routes need a signed-in admin's page (the CSRF token) and refuse a body too big to be a real one.
func TestTablesTransferCSRFAndBodyLimit(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	session, csrf := loginTestUserWithCSRF(t, h)
	before := tablesDump(t, db)
	huge := strings.Repeat("a", 2*maxDashboardBodyBytes+1)
	for _, path := range []string{"/api/dashboards/transfer", "/api/dashboards/transfer/undo"} {
		if code, body := send(t, h, http.MethodPost, path, map[string]any{}, session, ""); code != http.StatusForbidden {
			t.Errorf("%s without the CSRF token: %d %v", path, code, body)
		}
		if code, _ := send(t, h, http.MethodPost, path, map[string]any{"mode": huge}, session, csrf); code != http.StatusRequestEntityTooLarge {
			t.Errorf("%s oversized: %d", path, code)
		}
		if code, _ := send(t, h, http.MethodGet, path, nil, session, csrf); code != http.StatusMethodNotAllowed && code != http.StatusNotFound {
			t.Errorf("GET %s: %d", path, code)
		}
	}
	if tablesDump(t, db) != before {
		t.Fatal("a refused request changed something")
	}
}

// A Move to or Copy to refused by another browser's edit lease on the target goes through once that lease ends:
// released there, or left to run out.
func TestTablesTransferAfterTheLeaseEnds(t *testing.T) {
	for _, then := range []string{"release", "expiry"} {
		t.Run(then, func(t *testing.T) {
			r, h, _ := tablesInstall(t, "v2_basic.v31.json")
			seedTransfer(t, r)
			clk := &fakeClock{t: time.Date(2026, 11, 13, 10, 42, 0, 0, time.Local)}
			r.leases.now = clk.now
			session, csrf := loginTestUserWithCSRF(t, h)
			code, lease := send(t, h, http.MethodPost, "/api/dashboards/lab/edit-lease", map[string]any{"token": ""}, session, csrf)
			if code != http.StatusOK {
				t.Fatalf("lease: %d %v", code, lease)
			}
			other, otherCSRF := loginTestUserWithCSRF(t, h)
			if code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer", wireMoveBody("move", []string{"a"}, ""), other, otherCSRF); code != http.StatusConflict {
				t.Fatalf("under the lease: %d %v", code, body)
			}
			switch then {
			case "release":
				if code, body := send(t, h, http.MethodDelete, "/api/dashboards/lab/edit-lease", map[string]any{"token": lease["token"]}, session, csrf); code != http.StatusOK {
					t.Fatalf("release: %d %v", code, body)
				}
			case "expiry":
				clk.add(editLeaseRenewWindow)
			}
			if code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer", wireMoveBody("move", []string{"a"}, ""), other, otherCSRF); code != http.StatusOK {
				t.Fatalf("after the lease's %s: %d %v", then, code, body)
			}
		})
	}
}

// Without the tables (never while HOPS serves: start-up stops first) Move to, Copy to and Undo have no old code
// to fall back on: each is said to have failed, nothing changed, never a quiet 404.
func TestTransferWithoutTheTablesIsSaid(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	before := storedRawOldForB5e(db)
	for _, path := range []string{"/api/dashboards/transfer", "/api/dashboards/transfer/undo"} {
		code, resp := c.do("POST", path, map[string]interface{}{})
		if code != http.StatusServiceUnavailable || resp["error"] != "Couldn't move or copy between the dashboards, neither dashboard was "+
			"changed. Try again; if it keeps happening, restart HOPS from Settings › Global settings." {
			t.Errorf("%s: %d %v", path, code, resp)
		}
	}
	if storedRawOldForB5e(db) != before {
		t.Fatal("it changed something")
	}
}
