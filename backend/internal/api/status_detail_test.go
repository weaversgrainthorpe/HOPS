package api

import (
	"encoding/json"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/status"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGetStatus_ReturnsDetail(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	setTileCheck(t, db, "e1", true)
	if _, err := db.Exec(`INSERT INTO status_cache (entry_id, status, detail) VALUES ('e1','down',?)`, status.ShownMustContainMiss); err != nil {
		t.Fatal(err)
	}
	code, resp := c.do("GET", "/api/status/e1", nil)
	if code != 200 || resp["detail"] != status.ShownMustContainMiss {
		t.Fatalf("%d %v", code, resp)
	}
}

func TestGetStatus_OldRowHasNoDetailKey(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	setTileCheck(t, db, "e1", true)
	if _, err := db.Exec(`INSERT INTO status_cache (entry_id, status) VALUES ('e1','up')`); err != nil {
		t.Fatal(err)
	}
	code, resp := c.do("GET", "/api/status/e1", nil)
	if _, has := resp["detail"]; code != 200 || has {
		t.Fatalf("%d %v", code, resp)
	}
}

// statusAs fetches /api/status/e1; signedOut sends no session.
func statusAs(t *testing.T, router http.Handler, c *apiClient, signedOut bool) map[string]interface{} {
	t.Helper()
	if !signedOut {
		_, resp := c.do("GET", "/api/status/e1", nil)
		return resp
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/api/status/e1", nil))
	var out map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return out
}

func TestGetStatus_DetailIsTrimmedForSignedOutViewers(t *testing.T) {
	raw := `Get "http://10.0.0.5:8080/login": dial tcp 10.0.0.5:8080: connect: connection refused`
	for _, tc := range []struct{ detail, anon string }{
		{raw, "couldn't connect"},
		{"Refused: address 10.1.2.3 is not allowed", "couldn't connect"},
		{"couldn't read the page: read tcp 10.0.0.5:80: reset", "couldn't connect"},
		{"no answer in 5 s", "no answer in 5 s"},
		{`it answered 418, which isn't in this tile's "Only these answer codes" list`, `it answered 418, which isn't in this tile's "Only these answer codes" list`},
		{status.ShownMustContainMiss, ""}, // a plain "down": no detail at all
		{"the service says it's unavailable (503)", "the service says it's unavailable (503)"},
		{"asks for a sign-in (401)", "asks for a sign-in (401)"},
		{"page not found (404)", "page not found (404)"},
		{"the site didn't answer, as nothing is listening at that address", "the site didn't answer, as nothing is listening at that address"},
		{"the name couldn't be found", "the name couldn't be found"},
		{"Not checked: HOPS never contacts this kind of address, for safety.", "couldn't connect"},
		{"couldn't connect. Details in Settings › Logs", "couldn't connect"}, // a row saved before review R24-10
		{"couldn't connect. Settings › Logs has the technical reason, until HOPS next restarts", "couldn't connect"},
		{"timed out after 5 s", "couldn't connect"}, // an old row's raw wording
		{"HTTP 404 at http://10.0.0.5/x", "couldn't connect"},
	} {
		router, db := setupTestRouter(t)
		c := newClient(t, router)
		seed(t, db)
		setTileCheck(t, db, "e1", true)
		if _, err := db.Exec(`INSERT INTO status_cache (entry_id, status, detail) VALUES ('e1','down',?)`, tc.detail); err != nil {
			t.Fatal(err)
		}
		if got := statusAs(t, router, c, false)["detail"]; got != tc.detail {
			t.Errorf("admin %q: got %v", tc.detail, got)
		}
		got, has := statusAs(t, router, c, true)["detail"]
		if tc.anon == "" && has {
			t.Errorf("signed out %q: got %v, want no detail", tc.detail, got)
		}
		if tc.anon != "" && got != tc.anon {
			t.Errorf("signed out %q: got %v, want %q", tc.detail, got, tc.anon)
		}
	}
}

// Task 34 fix round 1: many tiles' status in ONE request, the config read once;
// each answer is exactly the single read's, signed-out trimming included.
func TestGetStatusBatch_SameAnswersAsOneByOne(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	setTileCheck(t, db, "e1", true)
	if _, err := db.Exec(`INSERT INTO status_cache (entry_id, status, detail) VALUES ('e1','down','HTTP 404 at http://10.0.0.5/x')`); err != nil {
		t.Fatal(err)
	}
	code, resp := c.do("GET", "/api/status?id=e1&id=nope&id=e1", nil)
	if code != 200 {
		t.Fatalf("%d %v", code, resp)
	}
	st := resp["statuses"].(map[string]interface{})
	if len(st) != 2 {
		t.Fatalf("want e1 and nope once each: %v", st)
	}
	_, one := c.do("GET", "/api/status/e1", nil)
	if got := st["e1"].(map[string]interface{}); got["status"] != one["status"] || got["detail"] != one["detail"] {
		t.Fatalf("batch %v vs single %v", got, one)
	}
	if got := st["nope"].(map[string]interface{}); got["status"] != "unknown" {
		t.Fatalf("an unknown id: %v", got)
	}
	// Signed out: the detail is trimmed exactly as for one tile.
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/api/status?id=e1", nil))
	var anon map[string]map[string]map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &anon); err != nil || w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if d := anon["statuses"]["e1"]["detail"]; d != "couldn't connect" {
		t.Fatalf("signed out detail: %v", d)
	}
}

func TestGetStatusBatch_RefusesNoneTooManyAndWrites(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	if code, _ := c.do("GET", "/api/status?id=", nil); code != 400 {
		t.Fatalf("no ids: %d", code)
	}
	many := make([]string, MaxStatusBatch+1)
	for i := range many {
		many[i] = fmt.Sprintf("t%d", i)
	}
	if code, _ := c.do("GET", "/api/status?id="+strings.Join(many, "&id="), nil); code != 400 {
		t.Fatalf("too many: %d", code)
	}
	if code, _ := c.do("POST", "/api/status?id=e1", nil); code != 405 && code != 403 {
		t.Fatalf("POST: %d", code)
	}
}

// Final review M7: the public batch route is held to statusBatchesPerMinute per
// client, refused in words the page shows on its status dots; another client
// is not affected.
func TestGetStatusBatch_RateLimitedPerClientInWords(t *testing.T) {
	router, db := setupTestRouter(t)
	seed(t, db)
	get := func(ip string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api/status?id=e1", nil)
		req.RemoteAddr = ip + ":40000"
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	for i := 0; i < statusBatchesPerMinute; i++ {
		if w := get("192.0.2.10"); w.Code != 200 {
			t.Fatalf("read %d: %d %s", i, w.Code, w.Body)
		}
	}
	w := get("192.0.2.10")
	var body map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusTooManyRequests {
		t.Fatalf("over the limit: %d %s", w.Code, w.Body)
	}
	if body["error"] != statusBatchRefused || w.Header().Get("Retry-After") == "" {
		t.Fatalf("refusal: %q, Retry-After %q", body["error"], w.Header().Get("Retry-After"))
	}
	if w := get("192.0.2.11"); w.Code != 200 {
		t.Fatalf("another client: %d %s", w.Code, w.Body)
	}
}
