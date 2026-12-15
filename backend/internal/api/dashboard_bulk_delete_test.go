package api

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// storedIDs is the stored dashboards' ids, in order (tablesTrees).
func storedIDs(t *testing.T, db *sql.DB) []string {
	t.Helper()
	var out []string
	for _, tr := range tablesTrees(t, db) {
		out = append(out, tr.Dashboard.ID)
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

// seededRev is the revision each dashboard is stored at by seed, addD2 and addDash (as an upgrade stores it).
const seededRev = 2

// d1, d2 and d3 stored, each at seededRev; a signed-in client.
func bulkSetup(t *testing.T) (http.Handler, *sql.DB, *apiClient) {
	t.Helper()
	h, db := setupTestRouter(t)
	seed(t, db)
	addD2(t, db)
	addDash(t, db, "d3", "Third")
	c := newClient(t, h)
	for _, id := range []string{"d1", "d2", "d3"} {
		if n := currentRev(t, c, id); n != seededRev {
			t.Fatalf("%s is stored at revision %d, the tests expect %d", id, n, seededRev)
		}
	}
	return h, db, c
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
	if d := v3Body(t, c, "d2"); d["name"] != "Second" || d["revision"] != float64(seededRev) {
		t.Fatalf("d2 changed: %v", d)
	}
}

// Every dashboard may go (as with the single Delete, which has no last-dashboard rule).
func TestBulkDelete_AllOfThem(t *testing.T) {
	_, db, c := bulkSetup(t)
	code, resp := bulkDelete(c, bulkItem{"d1", seededRev}, bulkItem{"d2", seededRev}, bulkItem{"d3", seededRev})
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
		{"one stale revision", []bulkItem{{"d1", seededRev}, {"d2", 7}}, http.StatusConflict},
		{"one already gone", []bulkItem{{"d1", seededRev}, {"gone", seededRev}}, http.StatusNotFound},
		{"no revision", []bulkItem{{"d1", seededRev}, {"d2", nil}}, http.StatusBadRequest},
		{"a non-integer revision", []bulkItem{{"d1", seededRev}, {"d2", "two"}}, http.StatusBadRequest},
		{"a fractional revision", []bulkItem{{"d1", seededRev}, {"d2", 2.5}}, http.StatusBadRequest},
		{"listed twice", []bulkItem{{"d1", seededRev}, {"d1", seededRev}}, http.StatusBadRequest},
		{"an empty id", []bulkItem{{"d1", seededRev}, {"", seededRev}}, http.StatusBadRequest},
		{"none named", []bulkItem{}, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, db, c := bulkSetup(t)
			before := tablesDump(t, db)
			code, resp := bulkDelete(c, tc.items...)
			if code != tc.code {
				t.Fatalf("want %d, got %d %v", tc.code, code, resp)
			}
			assertNothingChanged(t, db, before, "a refused bulk delete")
			if msg, _ := resp["error"].(string); msg == "" {
				t.Fatalf("no reason given: %v", resp)
			}
		})
	}
	t.Run("not JSON", func(t *testing.T) {
		h, db, c := bulkSetup(t)
		before := tablesDump(t, db)
		req := authedRequest("POST", "/api/dashboards/delete", strings.NewReader("{nope"), c.token, c.csrf)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		assertNothingChanged(t, db, before, "a bulk delete that isn't JSON")
	})
	t.Run("gone names nothing deleted", func(t *testing.T) {
		_, _, c := bulkSetup(t)
		_, resp := bulkDelete(c, bulkItem{"d1", seededRev}, bulkItem{"gone", seededRev})
		if !strings.HasPrefix(resp["error"].(string), "Nothing was deleted") {
			t.Fatalf("%v", resp)
		}
	})
}

// Admin-only and CSRF-checked, like every dashboard write.
func TestBulkDelete_AdminOnlyAndCSRF(t *testing.T) {
	h, db, c := bulkSetup(t)
	before := tablesDump(t, db)
	body := `{"dashboards":[{"id":"d1","revision":2}]}`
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
	assertNothingChanged(t, db, before, "a refused request")
}

// The edit-lease rule of the single Delete: refused while another sign-in edits any one of them
// (nothing deleted, said as a whole), allowed under the holder's own token and after a release.
func TestBulkDelete_EditLease(t *testing.T) {
	r, _, a, b, _ := leaseSetupTables(t)
	take(t, a, "d1", true)
	before := tablesDump(t, r.storeDB)
	items := []bulkItem{{"d2", currentRev(t, b, "d2")}, {"d1", currentRev(t, b, "d1")}}

	code, resp := bulkDelete(b, items...)
	assertLeaseRefusal(t, "bulk delete", code, resp, "Nothing was deleted: "+wantRefusal)
	assertNothingChanged(t, r.storeDB, before, "a refused bulk delete")
	b.lease = a.lease
	if code, resp := bulkDelete(b, items...); code != 200 {
		t.Fatalf("under the holder's token: %d %v", code, resp)
	}
}

func TestBulkDelete_AfterRelease(t *testing.T) {
	r, _, a, b, _ := leaseSetupTables(t)
	take(t, a, "d1", true)
	release(t, a, "d1")
	if code, resp := bulkDelete(b, bulkItem{"d1", currentRev(t, b, "d1")}, bulkItem{"d2", currentRev(t, b, "d2")}); code != 200 {
		t.Fatalf("after release: %d %v", code, resp)
	}
	if got := storedIDs(t, r.storeDB); len(got) != 1 || got[0] != "d3" {
		t.Fatalf("stored after: %v", got)
	}
}

// A dashboard whose id is "delete" keeps its own routes: only POST is the bulk delete.
func TestBulkDelete_DashboardCalledDeleteKeepsItsRoutes(t *testing.T) {
	h, db := setupTestRouter(t)
	seed(t, db)
	addDash(t, db, "delete", "Called delete")
	c := newClient(t, h)
	if code, resp := c.do("DELETE", fmt.Sprintf("/api/dashboards/delete?revision=%d", currentRev(t, c, "delete")), nil); code != 200 {
		t.Fatalf("single delete of id \"delete\": %d %v", code, resp)
	}
	if got := storedIDs(t, db); len(got) != 1 || got[0] != "d1" {
		t.Fatalf("stored after: %v", got)
	}
	if code, _ := c.do("GET", "/api/dashboards/delete", nil); code != http.StatusMethodNotAllowed {
		t.Fatalf("GET: %d", code)
	}
}
