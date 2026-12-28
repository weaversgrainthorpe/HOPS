package api

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// idsIn is every "id" anywhere under v.
func idsIn(v any, out map[string]bool) map[string]bool {
	switch x := v.(type) {
	case map[string]any:
		if id, ok := x["id"].(string); ok {
			out[id] = true
		}
		for _, c := range x {
			idsIn(c, out)
		}
	case []any:
		for _, c := range x {
			idsIn(c, out)
		}
	}
	return out
}

// withoutIDs is dashboard d as the tables hold it, as JSON with every id, the name, path, position and revision
// taken out: what a deep copy must keep exactly.
func withoutIDs(t *testing.T, d *store.Dashboard) string {
	t.Helper()
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var c map[string]any
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	var strip func(v any)
	strip = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			delete(x, "id")
			for _, k := range x {
				strip(k)
			}
		case []any:
			for _, k := range x {
				strip(k)
			}
		}
	}
	strip(c)
	for _, k := range []string{"name", "path", "position", "revision"} {
		delete(c, k)
	}
	out, _ := json.Marshal(c)
	return string(out)
}

// storedByID is every dashboard the tables hold, by id.
func storedByID(t *testing.T, db *sql.DB) map[string]*store.Dashboard {
	t.Helper()
	out := map[string]*store.Dashboard{}
	for _, tr := range tablesTrees(t, db) {
		out[tr.Dashboard.ID] = tr.Dashboard
	}
	return out
}

func TestDuplicateDashboard_DeepCopyFreshIDsNameAndPathAfterOriginal(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addD2(t, db)
	// d1 gets its own settings too, so there is more to copy.
	if code, r := putSettings(t, c, "d1", map[string]interface{}{"statusChecksEnabled": false}, currentRev(t, c, "d1")); code != 200 {
		t.Fatalf("settings: %d %v", code, r)
	}
	srcRev := currentRev(t, c, "d1")
	code, resp := c.do("POST", "/api/dashboards/d1/duplicate", nil)
	if code != 200 {
		t.Fatalf("duplicate: %d %v", code, resp)
	}
	if resp["name"] != "First (Copy)" || resp["path"] != "/first-copy" || resp["revision"] != float64(1) || resp["layout"] == nil {
		t.Fatalf("response: %v", resp)
	}
	id := resp["id"].(string)
	s := storedByID(t, db)
	src, cp := s["d1"], s[id]
	if cp == nil {
		t.Fatal("copy not stored")
	}
	if withoutIDs(t, src) != withoutIDs(t, cp) {
		t.Fatalf("not a deep copy:\nsrc %s\ncopy %s", withoutIDs(t, src), withoutIDs(t, cp))
	}
	if cs, _ := v3Body(t, c, id)["settings"].(map[string]any); cs["statusChecksEnabled"] != false {
		t.Fatalf("own settings not copied: %v", cs)
	}
	// Fresh ids everywhere: none of the copy's ids is used anywhere else.
	others := map[string]bool{}
	for oid, d := range s {
		if oid != id {
			idsIn(asJSONTree(t, d), others)
		}
	}
	for cid := range idsIn(asJSONTree(t, cp), map[string]bool{}) {
		if others[cid] {
			t.Fatalf("copy reuses id %s", cid)
		}
	}
	// Right after the original; the others renumbered after it; no revision bumped on them.
	if src.Position != 0 || cp.Position != 1 || s["d2"].Position != 2 {
		t.Fatalf("positions: d1=%v copy=%v d2=%v", src.Position, cp.Position, s["d2"].Position)
	}
	if src.Revision != int64(srcRev) {
		t.Fatalf("original changed revision: %v, was %v", src.Revision, srcRev)
	}
	// The copy's tile is a tile of its own with the same address.
	tile := cp.Tabs[0].Items[0].Folder.Items[0]
	if tile.ID == "e1" || tile.Link == nil || tile.Link.URL != "https://example.com" {
		t.Fatalf("copied tile: %+v", tile)
	}

	// A copy of the copy, and a second copy of the original, are numbered; paths never clash.
	code, r2 := c.do("POST", "/api/dashboards/"+id+"/duplicate", nil)
	if code != 200 || r2["name"] != "First (Copy 2)" || r2["path"] != "/first-copy-2" {
		t.Fatalf("copy of copy: %d %v", code, r2)
	}
	code, r3 := c.do("POST", "/api/dashboards/d1/duplicate", nil)
	if code != 200 || r3["name"] != "First (Copy 3)" || r3["path"] != "/first-copy-3" {
		t.Fatalf("third copy: %d %v", code, r3)
	}
	s = storedByID(t, db)
	if s[r3["id"].(string)].Position != 1 || s[id].Position != 2 || s[r2["id"].(string)].Position != 3 {
		t.Fatal("a copy is not right after its original")
	}
}

// asJSONTree is v as plain decoded JSON (maps and lists), for idsIn.
func asJSONTree(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestDuplicateDashboard_PathAvoidsTakenAndReserved(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	if code, r := c.do("POST", "/api/dashboards", map[string]interface{}{"name": "Squatter", "path": "/first-copy"}); code != 200 {
		t.Fatalf("create: %d %v", code, r)
	}
	code, resp := c.do("POST", "/api/dashboards/d1/duplicate", nil)
	if code != 200 || resp["name"] != "First (Copy)" || resp["path"] != "/first-copy-2" {
		t.Fatalf("duplicate: %d %v", code, resp)
	}
}

func TestDuplicateDashboard_LongNameKeepsTheCopyEnding(t *testing.T) {
	taken := map[string]bool{}
	long := strings.Repeat("n", MaxDashboardNameRunes)
	got := copyNameFitting(long, taken, true)
	if utf8.RuneCountInString(got) > MaxDashboardNameRunes || !strings.HasSuffix(got, " (Copy)") {
		t.Fatalf("got %q (%d)", got, utf8.RuneCountInString(got))
	}
	taken[got] = true
	got2 := copyNameFitting(got, taken, true)
	// A copy of that: still within the limit, still a "(Copy…)" name, and not the name already used.
	if utf8.RuneCountInString(got2) > MaxDashboardNameRunes || taken[got2] || !copyEnding.MatchString(got2) {
		t.Fatalf("got %q", got2)
	}
}

func TestDuplicateDashboard_RefusalsSayWhyAndWriteNothing(t *testing.T) {
	r, router, db := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	c := newClient(t, router)
	seed(t, db)
	// One pattern for every refused Duplicate (b4w B4, R7): "Couldn't duplicate …", what is wrong, and what to do.
	if code, r := c.do("POST", "/api/dashboards/ghost/duplicate", nil); code != 404 || r["error"] != "Couldn't duplicate the "+
		"dashboard: it isn't there any more (it was deleted somewhere else). Reload Settings › Dashboards." {
		t.Fatalf("missing: %d %v", code, r)
	}
	if code, _ := c.do("GET", "/api/dashboards/d1/duplicate", nil); code != 405 {
		t.Fatalf("GET: %d", code)
	}
	// Over a limit (an original stored before the limit, e.g. imported long ago): said plainly. On the tables the
	// extra tabs are put straight in their rows.
	for i := 1; i <= store.MaxTabs; i++ {
		setStored(t, r, fmt.Sprintf(`INSERT INTO tabs (id, dashboard_id, position, name) VALUES ('tab-x%d', 'd1', %d, 'T')`, i, i))
	}
	before := tablesDump(t, db)
	logs := problemLog(t)
	code, resp := c.do("POST", "/api/dashboards/d1/duplicate", nil)
	// It says Duplicate, names the dashboard duplicated (never the copy that wasn't made), and what to do (b4w B4; they
	// said "Couldn't save the dashboard" and "the dashboard "First (Copy)"", reported in 3.12 b5f part 9).
	refusedOnTables(t, "over the limit", code, resp, logs, "d1", `Couldn't duplicate the dashboard "First", nothing was `+
		`changed: it has more than 200 tabs, the most one dashboard can have. `+duplicateFixWords("First"),
		"a dashboard change was refused", "detail=tabs: at most 200 on one dashboard (given 201)")
	if len(storedByID(t, db)) != 1 {
		t.Fatal("a refused duplicate wrote something")
	}
	assertNothingChanged(t, db, before, "a refused duplicate")
}

// duplicateFixWords is a refused Duplicate's what to do: fix the dashboard duplicated, then duplicate it again.
func duplicateFixWords(name string) string {
	return `To fix it: open "` + name + `", click the pencil in the top bar, make that change and click Save; then ` +
		`duplicate it again.`
}

func TestDuplicateDashboard_WhileBeingEditedElsewhereCopiesTheSavedVersion(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	if code, r := c.do("POST", "/api/dashboards/d1/edit-lease", map[string]interface{}{}); code != 200 {
		t.Fatalf("lease: %d %v", code, r)
	}
	other := newClient(t, router)
	code, resp := other.do("POST", "/api/dashboards/d1/duplicate", nil)
	if code != 200 || resp["name"] != "First (Copy)" {
		t.Fatalf("duplicate while edited: %d %v", code, resp)
	}
}
