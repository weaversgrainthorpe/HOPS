package api

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// HOPS 3.2 serves its helper page at /helper. A dashboard already stored there (3.1 and
// earlier allowed it) is moved, at start, to the first free /helper-N, and an admin notice
// says so. It is idempotent (a second start moves nothing and adds no notice) and never silent.

const helperMovedText = "Your dashboard 'First' was at /helper, which HOPS 3.2 uses for its helper page. It's now at /helper-2."

// setStoredPaths sets the stored dashboards' paths (in order) and returns their ids.
func setStoredPaths(t *testing.T, doc configdoc.Obj, paths ...string) {
	t.Helper()
	ds := dashList(doc)
	for i, p := range paths {
		ds[i]["path"] = p
	}
}

func helperNotices(t *testing.T, c *apiClient) []map[string]interface{} {
	t.Helper()
	var out []map[string]interface{}
	for _, n := range noticesOf(t, getView(t, c)) {
		if strings.Contains(n["text"].(string), "HOPS 3.2 uses for its helper page") || strings.Contains(n["text"].(string), "/helper") {
			out = append(out, n)
		}
	}
	return out
}

func TestHelperPath_StoredDashboardMovedWithNotice_Idempotent(t *testing.T) {
	_, db := setupTestRouter(t)
	seed(t, db)
	doc := storedDoc(t, db)
	setStoredPaths(t, doc, "/helper")
	rev := dashList(doc)[0]["revision"].(float64)
	id := dashList(doc)[0]["id"]
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}

	c := newClient(t, restartRouter(t, db))
	d := dashList(storedDoc(t, db))[0]
	if d["path"] != "/helper-2" || d["id"] != id {
		t.Fatalf("after start: path %v id %v, want /helper-2 and the same id %v", d["path"], d["id"], id)
	}
	if got := d["revision"].(float64); got != rev+1 {
		t.Errorf("revision %v, want %v (a moved dashboard is a change open editors must see)", got, rev+1)
	}
	ns := helperNotices(t, c)
	if len(ns) != 1 || ns[0]["text"] != helperMovedText {
		t.Fatalf("notices: %v", ns)
	}
	if sticky, _ := ns[0]["sticky"].(bool); sticky {
		t.Errorf("the move notice is dismissable once read: %v", ns[0])
	}

	// A second start: nothing to move, the same one notice, the document unchanged.
	before := storedDocJSON(t, db)
	c = newClient(t, restartRouter(t, db))
	if after := storedDocJSON(t, db); after != before {
		t.Errorf("a second start changed the document")
	}
	ns2 := helperNotices(t, c)
	if len(ns2) != 1 || ns2[0]["id"] != ns[0]["id"] {
		t.Fatalf("after a second start: %v", ns2)
	}

	// Dismissed, it stays gone after a restart.
	if code, resp := c.do("POST", "/api/notices/"+ns[0]["id"].(string)+"/dismiss", nil); code != 200 {
		t.Fatalf("dismiss: %d %v", code, resp)
	}
	if ns := helperNotices(t, newClient(t, restartRouter(t, db))); len(ns) != 0 {
		t.Fatalf("after dismissing and restarting: %v", ns)
	}
}

// /helper-2 is taken by another dashboard, so the move goes to /helper-3; case and leading
// slashes don't matter ("//Helper" is the same address); other paths are left alone.
func TestHelperPath_MovesPastTakenPaths(t *testing.T) {
	_, db := setupTestRouter(t)
	seed(t, db)
	addD2(t, db)
	doc := storedDoc(t, db)
	ds := dashList(doc)
	third := configdoc.Obj{}
	b, _ := json.Marshal(ds[1])
	_ = json.Unmarshal(b, &third)
	third["id"], third["name"] = "d3", "Third"
	doc["dashboards"] = append(doc["dashboards"].([]any), third)
	setStoredPaths(t, doc, "//Helper", "/helper-2", "/helpers")
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	c := newClient(t, restartRouter(t, db))
	got := dashList(storedDoc(t, db))
	if got[0]["path"] != "/helper-3" || got[1]["path"] != "/helper-2" || got[2]["path"] != "/helpers" {
		t.Fatalf("paths: %v %v %v", got[0]["path"], got[1]["path"], got[2]["path"])
	}
	ns := helperNotices(t, c)
	want := "Your dashboard 'First' was at /helper, which HOPS 3.2 uses for its helper page. It's now at /helper-3."
	if len(ns) != 1 || ns[0]["text"] != want {
		t.Fatalf("notices: %v", ns)
	}
}

// HOPS 2 data converted at start: the converted dashboard at /helper is moved the same way.
func TestHelperPath_V2ConvertedAtStartIsMoved(t *testing.T) {
	v2 := `{"dashboards":[{"id":"h","name":"Helper board","path":"/helper","order":0,"tabs":[]}]}`
	router, db := setupTestRouterSeeded(t, v2)
	c := newClient(t, router)
	d := dashList(storedDoc(t, db))[0]
	if d["path"] != "/helper-2" || d["id"] != "h" {
		t.Fatalf("after conversion: %v", d)
	}
	ns := helperNotices(t, c)
	want := "Your dashboard 'Helper board' was at /helper, which HOPS 3.2 uses for its helper page. It's now at /helper-2."
	if len(ns) != 1 || ns[0]["text"] != want {
		t.Fatalf("notices: %v", ns)
	}
}

// A HOPS 2 export imported later: the import's own rule moves it and says so in the result.
func TestHelperPath_V2ImportIsMoved(t *testing.T) {
	data, err := os.ReadFile("../configdoc/testdata/real_sample.json")
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]interface{}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	cfg["dashboards"].([]interface{})[0].(map[string]interface{})["path"] = "/helper"
	data, _ = json.Marshal(cfg)
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	code, resp := c.importFile(data)
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	if msg, _ := resp["message"].(string); !strings.Contains(msg, "moved to /helper-2 because /helper is a HOPS page") {
		t.Errorf("message: %q", msg)
	}
	for _, d := range dashList(storedDoc(t, db)) {
		if strings.EqualFold(d["path"].(string), "/helper") {
			t.Errorf("stored at /helper: %v", d["id"])
		}
	}
}

// The move and its notice are one transaction: if the notice can't be saved, nothing moves,
// and a warning notice says the dashboard is still at /helper (and why). The next start tries again.
func TestHelperPath_FailureIsVisibleAndChangesNothing(t *testing.T) {
	_, db := setupTestRouter(t)
	seed(t, db)
	doc := storedDoc(t, db)
	setStoredPaths(t, doc, "/helper")
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`ALTER TABLE armed_notices RENAME TO armed_notices_gone`); err != nil {
		t.Fatal(err)
	}
	c := newClient(t, restartRouter(t, db))
	if p := dashList(storedDoc(t, db))[0]["path"]; p != "/helper" {
		t.Fatalf("path %v: a failed move must change nothing", p)
	}
	var warn map[string]interface{}
	for _, n := range noticesOf(t, getView(t, c)) {
		if n["id"] == noticeHelperMoveFailed {
			warn = n
		}
	}
	if warn == nil || warn["level"] != "warning" || warn["sticky"] != true ||
		!strings.Contains(warn["text"].(string), "'First' is still at /helper") ||
		!strings.Contains(warn["text"].(string), "armed_notices") {
		t.Fatalf("warning notice: %v", warn)
	}

	// Fixed: the next start moves it.
	if _, err := db.Exec(`ALTER TABLE armed_notices_gone RENAME TO armed_notices`); err != nil {
		t.Fatal(err)
	}
	c = newClient(t, restartRouter(t, db))
	if p := dashList(storedDoc(t, db))[0]["path"]; p != "/helper-2" {
		t.Fatalf("path after the retry: %v", p)
	}
	if ns := helperNotices(t, c); len(ns) != 1 || ns[0]["text"] != helperMovedText {
		t.Fatalf("notices after the retry: %v", ns)
	}
}

// A fresh install (no stored config yet) has nothing to move and no notice.
func TestHelperPath_FreshInstallNothingToDo(t *testing.T) {
	router, _ := setupTestRouter(t)
	if ns := helperNotices(t, newClient(t, router)); len(ns) != 0 {
		t.Fatalf("notices: %v", ns)
	}
}

// A document HOPS can't read (a start whose migration didn't fail, e.g. damaged later): the warning
// says HOPS couldn't check for a dashboard at /helper, never that one is there.
func TestHelperPath_UnreadableDocumentSaysItCouldNotCheck(t *testing.T) {
	_, db := setupTestRouter(t)
	seed(t, db)
	if _, err := db.Exec(`UPDATE config SET data = '{not json' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	// (GET /api/config then fails on its own, with its own 500: the warning is for the start's log and notices.)
	moves, still, err := moveStoredHelperPaths(db)
	if err == nil || moves != nil || still != nil {
		t.Fatalf("moves %v still %v err %v: want an error naming no dashboard", moves, still, err)
	}
	if w := helperMoveWarning(still, err); !strings.HasPrefix(w, "HOPS couldn't check whether a dashboard is at /helper") {
		t.Fatalf("warning: %q", w)
	}
	r := helperMoveWarning(nil, errors.New("configdoc: stored config is not valid JSON"))
	if !strings.HasPrefix(r, "HOPS couldn't check whether a dashboard is at /helper, which HOPS 3.2 uses for its helper page: configdoc: stored config is not valid JSON.") ||
		strings.Contains(r, "is still at /helper") {
		t.Fatalf("warning: %q", r)
	}
	if r := helperMoveWarning([]string{"First"}, errors.New("disk full")); r != "Your dashboard 'First' is still at /helper, which HOPS 3.2 uses for its helper page, so it can't be opened there. HOPS couldn't move it: disk full. It will try again at the next start." {
		t.Fatalf("warning: %q", r)
	}
}
