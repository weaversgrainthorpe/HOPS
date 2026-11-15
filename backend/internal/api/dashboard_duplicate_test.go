package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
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

// withoutIDs is d as JSON with every id, the name, path, order and revision taken out: what a
// deep copy must keep exactly.
func withoutIDs(t *testing.T, d configdoc.Obj) string {
	t.Helper()
	c, err := deepCopyObj(d)
	if err != nil {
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
	for _, k := range []string{"name", "path", "order", "revision"} {
		delete(c, k)
	}
	b, _ := json.Marshal(c)
	return string(b)
}

func TestDuplicateDashboard_DeepCopyFreshIDsNameAndPathAfterOriginal(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addD2(t, db)
	// d1 gets its own settings too, so there is more to copy.
	if code, r := c.do("PUT", "/api/dashboards/d1/settings", map[string]interface{}{
		"overrides": map[string]interface{}{"statusChecksEnabled": false}, "revision": 1}); code != 200 {
		t.Fatalf("settings: %d %v", code, r)
	}
	n := backupCount(t, c)
	code, resp := c.do("POST", "/api/dashboards/d1/duplicate", nil)
	if code != 200 {
		t.Fatalf("duplicate: %d %v", code, resp)
	}
	if backupCount(t, c) != n+1 {
		t.Fatal("duplicate took no pre-update backup")
	}
	if resp["name"] != "First (Copy)" || resp["path"] != "/first-copy" || resp["revision"] != float64(1) || resp["layout"] == nil {
		t.Fatalf("response: %v", resp)
	}
	id := resp["id"].(string)
	s := storedDashboards(storedDoc(t, db))
	src, cp := s["d1"], s[id]
	if cp == nil {
		t.Fatal("copy not stored")
	}
	assertCurrentDashboard(t, cp)
	if withoutIDs(t, src) != withoutIDs(t, cp) {
		t.Fatalf("not a deep copy:\nsrc %s\ncopy %s", withoutIDs(t, src), withoutIDs(t, cp))
	}
	if cp["settings"].(configdoc.Obj)["statusChecksEnabled"] != false {
		t.Fatalf("own settings not copied: %v", cp["settings"])
	}
	// Fresh ids everywhere: none of the copy's ids is used anywhere else in the document.
	others := map[string]bool{}
	for oid, d := range s {
		if oid != id {
			idsIn(d, others)
		}
	}
	for cid := range idsIn(cp, map[string]bool{}) {
		if others[cid] {
			t.Fatalf("copy reuses id %s", cid)
		}
	}
	// Right after the original; the others renumbered after it; no revision bumped on them.
	if src["order"] != float64(0) || cp["order"] != float64(1) || s["d2"]["order"] != float64(2) {
		t.Fatalf("orders: d1=%v copy=%v d2=%v", src["order"], cp["order"], s["d2"]["order"])
	}
	if src["revision"] != float64(2) {
		t.Fatalf("original changed revision: %v", src["revision"])
	}
	// Changing the copy leaves the original alone (no shared structure).
	tile := rootOf(cp)["children"].([]any)[0].(configdoc.Obj)["content"].(configdoc.Obj)["children"].([]any)[0].(configdoc.Obj)
	if tile["id"] == "e1" || tile["url"] != "https://example.com" {
		t.Fatalf("copied tile: %v", tile)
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
	s = storedDashboards(storedDoc(t, db))
	if s[r3["id"].(string)]["order"] != float64(1) || s[id]["order"] != float64(2) || s[r2["id"].(string)]["order"] != float64(3) {
		t.Fatal("a copy is not right after its original")
	}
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
	long := strings.Repeat("n", maxDashboardNameRunes)
	got := copyNameFitting(long, taken)
	if utf8.RuneCountInString(got) > maxDashboardNameRunes || !strings.HasSuffix(got, " (Copy)") {
		t.Fatalf("got %q (%d)", got, utf8.RuneCountInString(got))
	}
	taken[got] = true
	got2 := copyNameFitting(got, taken)
	// A copy of that: still within the limit, still a "(Copy…)" name, and not the name already used.
	if utf8.RuneCountInString(got2) > maxDashboardNameRunes || taken[got2] || !copyEnding.MatchString(got2) {
		t.Fatalf("got %q", got2)
	}
}

func TestDuplicateDashboard_RefusalsSayWhyAndWriteNothing(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	n := backupCount(t, c)
	if code, r := c.do("POST", "/api/dashboards/ghost/duplicate", nil); code != 404 || !strings.Contains(r["error"].(string), "Not duplicated") {
		t.Fatalf("missing: %d %v", code, r)
	}
	if code, _ := c.do("GET", "/api/dashboards/d1/duplicate", nil); code != 405 {
		t.Fatalf("GET: %d", code)
	}
	// Over a limit (an original stored before the limit, e.g. imported long ago): said plainly.
	doc := storedDoc(t, db)
	d1 := storedDashboards(doc)["d1"]
	tabs := d1["tabs"].([]any)
	for i := len(tabs); i <= configdoc.MaxTabs; i++ {
		tabs = append(tabs, newTab(fmt.Sprintf("tab-x%d", i), "T"))
	}
	d1["tabs"] = tabs
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	code, r := c.do("POST", "/api/dashboards/d1/duplicate", nil)
	if code != 400 || !strings.HasPrefix(r["error"].(string), "Not duplicated: the copy would break a HOPS limit or rule:") {
		t.Fatalf("over the limit: %d %v", code, r)
	}
	if len(storedDashboards(storedDoc(t, db))) != 1 || backupCount(t, c) != n {
		t.Fatal("a refused duplicate wrote something")
	}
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
