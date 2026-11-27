package api

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// addDash stores one more dashboard (id, name) after the others.
func addDash(t *testing.T, db *sql.DB, id, name string) {
	t.Helper()
	conv, err := configdoc.ConvertDashboardV2(legacyDashWithID(id, name))
	if err != nil {
		t.Fatal(err)
	}
	doc := storedDoc(t, db)
	doc["dashboards"] = append(doc["dashboards"].([]any), conv)
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
}

// storedIDs is the stored dashboards' ids, in stored order.
func storedIDs(t *testing.T, db *sql.DB) []string {
	t.Helper()
	var out []string
	for _, d := range storedDoc(t, db)["dashboards"].([]any) {
		out = append(out, d.(configdoc.Obj)["id"].(string))
	}
	return out
}

type bulkItem struct {
	ID       string `json:"id"`
	Revision any    `json:"revision"`
}

func bulkDelete(c *apiClient, items ...bulkItem) (int, map[string]interface{}) {
	return c.do("POST", "/api/dashboards/delete", map[string]interface{}{"dashboards": items})
}

// d1, d2 and d3 stored; a signed-in client.
func bulkSetup(t *testing.T) (http.Handler, *sql.DB, *apiClient) {
	t.Helper()
	h, db := setupTestRouter(t)
	seed(t, db)
	addD2(t, db)
	addDash(t, db, "d3", "Third")
	return h, db, newClient(t, h)
}

func TestBulkDelete_DeletesEveryNamedDashboardAndKeepsTheRest(t *testing.T) {
	_, db, c := bulkSetup(t)
	code, resp := bulkDelete(c, bulkItem{"d1", currentRev(t, c, "d1")}, bulkItem{"d3", currentRev(t, c, "d3")})
	if code != 200 || resp["deleted"] != float64(2) {
		t.Fatalf("bulk delete: %d %v", code, resp)
	}
	if got := storedIDs(t, db); len(got) != 1 || got[0] != "d2" {
		t.Fatalf("stored after: %v", got)
	}
	// The answer carries the fresh layout, as every dashboard write does.
	sameAsStored(t, "POST /api/dashboards/delete", resp, c)
	// The other dashboard is untouched (its revision and content).
	if d := v3Body(t, c, "d2"); d["name"] != "Second" || d["revision"] != float64(1) {
		t.Fatalf("d2 changed: %v", d)
	}
}

// Every dashboard may go (as with the single Delete, which has no last-dashboard rule).
func TestBulkDelete_AllOfThem(t *testing.T) {
	_, db, c := bulkSetup(t)
	code, resp := bulkDelete(c, bulkItem{"d1", 1}, bulkItem{"d2", 1}, bulkItem{"d3", 1})
	if code != 200 {
		t.Fatalf("%d %v", code, resp)
	}
	if got := storedIDs(t, db); len(got) != 0 {
		t.Fatalf("stored after: %v", got)
	}
}

// One refusal and nothing is deleted: a stale revision, a dashboard already gone, a bad request.
func TestBulkDelete_AllOrNothing(t *testing.T) {
	cases := []struct {
		name  string
		items []bulkItem
		code  int
	}{
		{"one stale revision", []bulkItem{{"d1", 1}, {"d2", 7}}, http.StatusConflict},
		{"one already gone", []bulkItem{{"d1", 1}, {"gone", 1}}, http.StatusNotFound},
		{"no revision", []bulkItem{{"d1", 1}, {"d2", nil}}, http.StatusBadRequest},
		{"a non-integer revision", []bulkItem{{"d1", 1}, {"d2", "two"}}, http.StatusBadRequest},
		{"a fractional revision", []bulkItem{{"d1", 1}, {"d2", 1.5}}, http.StatusBadRequest},
		{"listed twice", []bulkItem{{"d1", 1}, {"d1", 1}}, http.StatusBadRequest},
		{"an empty id", []bulkItem{{"d1", 1}, {"", 1}}, http.StatusBadRequest},
		{"none named", []bulkItem{}, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, db, c := bulkSetup(t)
			before := storedRaw(db)
			code, resp := bulkDelete(c, tc.items...)
			if code != tc.code {
				t.Fatalf("want %d, got %d %v", tc.code, code, resp)
			}
			if storedRaw(db) != before {
				t.Fatal("a refused bulk delete changed the stored document")
			}
			if msg, _ := resp["error"].(string); msg == "" {
				t.Fatalf("no reason given: %v", resp)
			}
		})
	}
	t.Run("not JSON", func(t *testing.T) {
		h, db, c := bulkSetup(t)
		before := storedRaw(db)
		req := authedRequest("POST", "/api/dashboards/delete", strings.NewReader("{nope"), c.token, c.csrf)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest || storedRaw(db) != before {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	})
	t.Run("gone names nothing deleted", func(t *testing.T) {
		_, _, c := bulkSetup(t)
		_, resp := bulkDelete(c, bulkItem{"d1", 1}, bulkItem{"gone", 1})
		if !strings.HasPrefix(resp["error"].(string), "Nothing was deleted") {
			t.Fatalf("%v", resp)
		}
	})
}

// Admin-only and CSRF-checked, like every dashboard write.
func TestBulkDelete_AdminOnlyAndCSRF(t *testing.T) {
	h, db, c := bulkSetup(t)
	before := storedRaw(db)
	body := `{"dashboards":[{"id":"d1","revision":1}]}`
	req := httptest.NewRequest("POST", "/api/dashboards/delete", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("signed out: %d", w.Code)
	}
	req = httptest.NewRequest("POST", "/api/dashboards/delete", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Errorf("without CSRF: %d", w.Code)
	}
	if storedRaw(db) != before {
		t.Fatal("a refused request changed the stored document")
	}
}

// The edit-lease rule of the single Delete: refused while another sign-in edits any one of them
// (nothing deleted, said as a whole), allowed under the holder's own token and after a release.
func TestBulkDelete_EditLease(t *testing.T) {
	r, _, a, b, _ := leaseSetup(t)
	take(t, a, "d1", true)
	before := storedRaw(r.db)
	items := []bulkItem{{"d2", currentRev(t, b, "d2")}, {"d1", currentRev(t, b, "d1")}}

	code, resp := bulkDelete(b, items...)
	assertLeaseRefusal(t, "bulk delete", code, resp, "Nothing was deleted: "+wantRefusal)
	if storedRaw(r.db) != before {
		t.Fatal("a refused bulk delete changed the stored document")
	}
	b.lease = a.lease
	if code, resp := bulkDelete(b, items...); code != 200 {
		t.Fatalf("under the holder's token: %d %v", code, resp)
	}
}

func TestBulkDelete_AfterRelease(t *testing.T) {
	r, _, a, b, _ := leaseSetup(t)
	take(t, a, "d1", true)
	release(t, a, "d1")
	if code, resp := bulkDelete(b, bulkItem{"d1", currentRev(t, b, "d1")}, bulkItem{"d2", currentRev(t, b, "d2")}); code != 200 {
		t.Fatalf("after release: %d %v", code, resp)
	}
	if got := storedIDs(t, r.db); len(got) != 0 {
		t.Fatalf("stored after: %v", got)
	}
}

// A dashboard whose id is "delete" keeps its own routes: only POST is the bulk delete.
func TestBulkDelete_DashboardCalledDeleteKeepsItsRoutes(t *testing.T) {
	h, db := setupTestRouter(t)
	seed(t, db)
	addDash(t, db, "delete", "Called delete")
	c := newClient(t, h)
	if code, resp := c.do("DELETE", "/api/dashboards/delete?revision=1", nil); code != 200 {
		t.Fatalf("single delete of id \"delete\": %d %v", code, resp)
	}
	if got := storedIDs(t, db); len(got) != 1 || got[0] != "d1" {
		t.Fatalf("stored after: %v", got)
	}
	if code, _ := c.do("GET", "/api/dashboards/delete", nil); code != http.StatusMethodNotAllowed {
		t.Fatalf("GET: %d", code)
	}
}

// A refused bulk delete takes no pre-update backup (the checks run in a dry run first).
func TestBulkDelete_RefusalTakesNoBackup(t *testing.T) {
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	seed(t, db)
	addD2(t, db)
	c := newClient(t, h)
	dir, _, _ := backupsOf(t, c)
	count := func() int {
		es, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, e := range es {
			if strings.HasSuffix(e.Name(), ".db") || strings.HasSuffix(e.Name(), ".db.gz") {
				n++
			}
		}
		return n
	}
	before := count()
	if code, resp := bulkDelete(c, bulkItem{"d1", 1}, bulkItem{"d2", 9}); code != http.StatusConflict {
		t.Fatalf("stale: %d %v", code, resp)
	}
	if code, resp := bulkDelete(c, bulkItem{"d1", 1}, bulkItem{"gone", 1}); code != http.StatusNotFound {
		t.Fatalf("gone: %d %v", code, resp)
	}
	if n := count(); n != before {
		t.Fatalf("a refused bulk delete took a backup: %d files, was %d", n, before)
	}
	// One that goes through takes exactly one.
	if code, resp := bulkDelete(c, bulkItem{"d1", 1}, bulkItem{"d2", 1}); code != 200 {
		t.Fatalf("%d %v", code, resp)
	}
	if n := count(); n != before+1 {
		t.Fatalf("want one backup for the bulk delete, got %d new", n-before)
	}
}
