package api

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Task 41: a folder stored below its minimum (drawn at its saved size with an
// edit-mode note offering Fit to contents; minimums can rise between versions)
// never blocks a save that leaves it at that size. Only a save that made a
// folder too small is refused: a new folder, or a box changed to a size still
// below its minimum — in plain words, naming the folder and its tab.

// seedSmallFolder seeds d1 (seed) with its folder g1 stored below its
// minimum, written straight to the stored document as an older version could
// have left it. It returns the stored box and the minimum.
func seedSmallFolder(t *testing.T, db *sql.DB) (w, h float64, mw, mh int) {
	t.Helper()
	seed(t, db)
	doc := storedDoc(t, db)
	g := findNode(storedDashboards(doc)["d1"], "g1")[0]
	mw, mh = configdoc.FolderMinCellsOf(g)
	if mw < 3 || mh < 3 {
		t.Fatalf("seed folder minimum %d×%d too small to go below", mw, mh)
	}
	w, h = float64(mw-2), float64(mh-2)
	p := g["placement"].(configdoc.Obj)
	p["w"], p["h"] = w, h
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	return w, h, mw, mh
}

func folderBox(t *testing.T, db *sql.DB, dash, id string) (float64, float64) {
	t.Helper()
	n := findNode(storedDashboards(storedDoc(t, db))[dash], id)
	if len(n) == 0 {
		t.Fatalf("folder %s not on %s", id, dash)
	}
	_, _, w, h, _ := rect(n[0]["placement"])
	return w, h
}

func tooSmallText(name, tab string, w, h float64, mw, mh int) string {
	return fmt.Sprintf("the folder %q on the %q tab is too small for what's in it (%v×%v; it needs at least %d×%d). Make it bigger, or open the dashboard, click the pencil (top right), then right-click the folder's title and choose Fit to contents.", name, tab, w, h, mw, mh)
}

// noIDsOrJargon fails when a refusal names an id or says box/block/item.
func noIDsOrJargon(t *testing.T, msg string) {
	t.Helper()
	for _, bad := range []string{"g1", "t1", "box", "block", "item", "Invalid dashboard"} {
		if strings.Contains(msg, bad) {
			t.Errorf("refusal %q says %q", msg, bad)
		}
	}
}

// (a) An unrelated tile change on a dashboard with an untouched undersized folder is saved,
// and the folder keeps its stored size (never grown on save).
func TestKeptSmallFolder_UnrelatedTileChangeSaved(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	w, h, _, _ := seedSmallFolder(t, db)
	d := v3Body(t, c, "d1")
	g := rootOf(d)["children"].([]interface{})[0].(map[string]interface{})
	tile := g["content"].(map[string]interface{})["children"].([]interface{})[0].(map[string]interface{})
	tile["name"] = "Renamed"
	if code, resp := v3Put(c, "d1", d, 1); code != 200 {
		t.Fatalf("unrelated change refused: %d %v", code, resp)
	}
	if gw, gh := folderBox(t, db, "d1", "g1"); gw != w || gh != h {
		t.Errorf("folder box %v×%v after save, want its stored %v×%v (never grown on save)", gw, gh, w, h)
	}
}

// (b) Resizing the folder to a size still below its minimum is refused in plain words;
// shrinking it further too.
func TestKeptSmallFolder_ResizeBelowMinimumRefused(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	w, h, mw, mh := seedSmallFolder(t, db)
	for _, nw := range []float64{w + 1, w - 1} {
		d := v3Body(t, c, "d1")
		g := rootOf(d)["children"].([]interface{})[0].(map[string]interface{})
		g["placement"].(map[string]interface{})["w"] = nw
		code, resp := v3Put(c, "d1", d, 1)
		if code != 400 {
			t.Fatalf("resize to %v×%v: %d %v, want 400", nw, h, code, resp)
		}
		msg, _ := resp["error"].(string)
		if want := tooSmallText("Group", "Tab", nw, h, mw, mh); msg != want {
			t.Errorf("refusal\n %q\nwant\n %q", msg, want)
		}
		noIDsOrJargon(t, msg)
	}
	// Made big enough: saved.
	d := v3Body(t, c, "d1")
	g := rootOf(d)["children"].([]interface{})[0].(map[string]interface{})
	g["placement"].(map[string]interface{})["w"] = float64(mw)
	g["placement"].(map[string]interface{})["h"] = float64(mh)
	if code, resp := v3Put(c, "d1", d, 1); code != 200 {
		t.Fatalf("resize to the minimum: %d %v", code, resp)
	}
}

// (b2) Task 32 (Task 41 review M1): a save that keeps the folder's id and
// stored size but gives it contents that need more room (here: the contents
// size raised to Large) made it worse, so it is refused like a resize. Only
// a minimum no larger than the stored one keeps the size.
func TestKeptSmallFolder_RaisedMinimumRefused(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	w, h, mw, mh := seedSmallFolder(t, db)
	d := v3Body(t, c, "d1")
	g := rootOf(d)["children"].([]interface{})[0].(map[string]interface{})
	delete(g, "itemSizing")
	g["contentSize"] = "large"
	nw, nh := configdoc.FolderMinCellsOf(g)
	if nw <= mw && nh <= mh {
		t.Fatalf("Large contents need %d×%d, not more than the stored %d×%d: the test needs a bigger minimum", nw, nh, mw, mh)
	}
	if gw, _ := g["placement"].(map[string]interface{})["w"].(float64); gw != w {
		t.Fatalf("the save should keep the stored size %v×%v", w, h)
	}
	code, resp := v3Put(c, "d1", d, 1)
	if code != 400 {
		t.Fatalf("raised minimum at the stored size: %d %v, want 400", code, resp)
	}
	msg, _ := resp["error"].(string)
	if want := tooSmallText("Group", "Tab", w, h, nw, nh); msg != want {
		t.Errorf("refusal\n %q\nwant\n %q", msg, want)
	}
	noIDsOrJargon(t, msg)
}

// (c) A new folder below its minimum is refused, while the stored undersized one is not named.
func TestKeptSmallFolder_NewUndersizedFolderRefused(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	w, h, mw, mh := seedSmallFolder(t, db)
	d := v3Body(t, c, "d1")
	g := rootOf(d)["children"].([]interface{})[0].(map[string]interface{})
	fresh := map[string]interface{}{}
	for k, v := range g {
		fresh[k] = v
	}
	fresh["id"], fresh["name"] = "g-new", "Fresh"
	inner := tileJSON("e-new", 0, 0)
	delete(inner, "placement")
	fresh["content"] = map[string]interface{}{"children": []interface{}{inner}}
	fresh["placement"] = map[string]interface{}{"x": 0, "y": 40, "w": w, "h": h}
	root := rootOf(d)
	root["children"] = append(root["children"].([]interface{}), fresh)
	code, resp := v3Put(c, "d1", d, 1)
	if code != 400 {
		t.Fatalf("new undersized folder: %d %v, want 400", code, resp)
	}
	msg, _ := resp["error"].(string)
	if want := tooSmallText("Fresh", "Tab", w, h, mw, mh); msg != want {
		t.Errorf("refusal\n %q\nwant\n %q", msg, want)
	}
	if strings.Contains(msg, `"Group"`) {
		t.Errorf("the untouched stored folder is named too: %q", msg)
	}
}

// (d) The owner's case: a report row's Edit… (Blocked status checks) saves the whole dashboard
// through PUT with only one tile's Status check turned Off — saved.
func TestKeptSmallFolder_ReportRowEditSaved(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seedSmallFolder(t, db)
	d := v3Body(t, c, "d1")
	g := rootOf(d)["children"].([]interface{})[0].(map[string]interface{})
	tile := g["content"].(map[string]interface{})["children"].([]interface{})[0].(map[string]interface{})
	tile["statusCheck"] = map[string]interface{}{"enabled": false}
	if code, resp := v3Put(c, "d1", d, 1); code != 200 {
		t.Fatalf("Status check Off refused: %d %v", code, resp)
	}
	n := findNode(storedDashboards(storedDoc(t, db))["d1"], "e1")[0]
	if sc, _ := n["statusCheck"].(configdoc.Obj); sc == nil || sc["enabled"] != false {
		t.Errorf("statusCheck not saved: %v", n["statusCheck"])
	}
	// Report-row Delete: the tile removed from the folder, the folder left as stored — saved.
	d = v3Body(t, c, "d1")
	g = rootOf(d)["children"].([]interface{})[0].(map[string]interface{})
	g["content"].(map[string]interface{})["children"] = []interface{}{}
	if code, resp := v3Put(c, "d1", d, 2); code != 200 {
		t.Fatalf("report-row Delete refused: %d %v", code, resp)
	}
}

// The other save paths that verify a whole dashboard keep the stored undersized folder too:
// Duplicate, moving and copying the folder or its tab to another dashboard, a transfer onto a
// dashboard holding one, and Remove unrecognised settings.
func TestKeptSmallFolder_OtherSavePaths(t *testing.T) {
	t.Run("duplicate", func(t *testing.T) {
		router, db := setupTestRouter(t)
		c := newClient(t, router)
		seedSmallFolder(t, db)
		if code, resp := c.do("POST", "/api/dashboards/d1/duplicate", nil); code != 200 {
			t.Fatalf("duplicate: %d %v", code, resp)
		}
	})
	for _, mode := range []string{"move", "copy"} {
		t.Run(mode+" folder", func(t *testing.T) {
			router, db := setupTestRouter(t)
			c := newClient(t, router)
			w, h, _, _ := seedSmallFolder(t, db)
			addD2(t, db)
			tabID := v3Body(t, c, "d2")["tabs"].([]interface{})[0].(map[string]interface{})["id"].(string)
			code, resp := c.do("POST", "/api/dashboards/transfer", transferBody(map[string]interface{}{
				"mode": mode, "nodeIds": []string{"g1"}, "target": map[string]interface{}{"tabId": tabID}}))
			if code != 200 {
				t.Fatalf("%s: %d %v", mode, code, resp)
			}
			if mode == "move" {
				if gw, gh := folderBox(t, db, "d2", "g1"); gw != w || gh != h {
					t.Errorf("moved folder %v×%v, want %v×%v", gw, gh, w, h)
				}
			}
		})
		t.Run(mode+" tab", func(t *testing.T) {
			router, db := setupTestRouter(t)
			c := newClient(t, router)
			seedSmallFolder(t, db)
			doc := storedDoc(t, db) // a move keeps one tab on d1
			d1 := storedDashboards(doc)["d1"]
			d1["tabs"] = append(d1["tabs"].([]any), configdoc.Obj(newTab("t-other", "Other")))
			if err := configdoc.Save(db, doc); err != nil {
				t.Fatal(err)
			}
			addD2(t, db)
			body := transferBody(map[string]interface{}{"mode": mode, "tabIds": []string{"t1"}, "target": map[string]interface{}{}})
			delete(body, "nodeIds")
			if code, resp := c.do("POST", "/api/dashboards/transfer", body); code != 200 {
				t.Fatalf("%s tab: %d %v", mode, code, resp)
			}
		})
	}
	t.Run("transfer onto it", func(t *testing.T) {
		router, db := setupTestRouter(t)
		c := newClient(t, router)
		seedSmallFolder(t, db)
		addD2(t, db)
		// d2's tile copied onto d1, which holds the undersized folder.
		d2 := v3Body(t, c, "d2")
		var tileID string
		for _, f := range rootOf(d2)["children"].([]interface{}) {
			kids := f.(map[string]interface{})["content"].(map[string]interface{})["children"].([]interface{})
			tileID = kids[0].(map[string]interface{})["id"].(string)
		}
		code, resp := c.do("POST", "/api/dashboards/transfer", transferBody(map[string]interface{}{
			"sourceId": "d2", "targetId": "d1", "nodeIds": []string{tileID}, "target": map[string]interface{}{"tabId": "t1"}}))
		if code != 200 {
			t.Fatalf("copy onto d1: %d %v", code, resp)
		}
	})
}
