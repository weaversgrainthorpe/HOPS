package api

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/status"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The status badges read the tables (phase 3.10 b4): the tile's gates and place from the dashboards, its last result
// from tile_status, its words from the result's fact for the reader.

// badgeFixture: a dashboard "Home" with tile e1 (status check On, with its own wait of 5 s) and e2 (Off), and an
// Admin only dashboard with tile secret (On).
const badgeFixture = `{"dashboards":[
	{"id":"dh","name":"Home","path":"/home","tabs":[{"id":"th","name":"Main","groups":[{"id":"g1","name":"Servers","entries":[
		{"id":"e1","name":"NAS","url":"http://nas.example.lan/","statusCheck":{"type":"http","enabled":true}},
		{"id":"e2","name":"Router","url":"http://router.example.lan/"}]}]}]},
	{"id":"da","name":"Admin","path":"/admin","adminOnly":true,"tabs":[{"id":"ta","name":"Main","groups":[{"id":"g2","name":"Tools","entries":[
		{"id":"secret","name":"Vault","url":"http://vault.example.lan/","statusCheck":{"type":"http","enabled":true}}]}]}]}]}`

// statusRouter is a HOPS whose tables hold badgeFixture, with status checks On in Global settings.
func statusRouter(t *testing.T) (*Router, http.Handler, *sql.DB) {
	t.Helper()
	return statusRouterWith(t, nil)
}

// statusRouterWith is statusRouter with the bootstrap config changed by tweak first (when not nil).
func statusRouterWith(t *testing.T, tweak func(*config.Config)) (*Router, http.Handler, *sql.DB) {
	t.Helper()
	r, h, _ := setupTestRouterCfg(t, badgeFixture, nil, map[string]string{settings.KeyStatusChecksEnabled: "true"},
		t.TempDir(), tweak, nil)
	storeDB := settingsDBOf(t, r)
	mustExecSQL(t, storeDB, `UPDATE link_tiles SET status_check = (item_id IN ('e1', 'secret'))`)
	mustExecSQL(t, storeDB, `UPDATE link_tiles SET check_timeout_seconds = 5 WHERE item_id = 'e1'`)
	return r, h, storeDB
}

func mustExecSQL(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// putResult keeps a result for tile id, checked at 2026-11-01 10:00:00.123 UTC.
func putResult(t *testing.T, storeDB *sql.DB, id, outcome string, code int, responseMS any) {
	t.Helper()
	var c any
	if code != 0 {
		c = code
	}
	mustExecSQL(t, storeDB, `INSERT OR REPLACE INTO tile_status (item_id, checked_at, response_ms, outcome, http_code)
VALUES (?, 1793527200123, ?, ?, ?)`, id, responseMS, outcome, c)
}

// statusAs fetches /api/status/<id>; signedOut sends no session.
func statusAs(t *testing.T, h http.Handler, id string, signedOut bool) map[string]any {
	t.Helper()
	req := httptest.NewRequest("GET", "/api/status/"+id, nil)
	if !signedOut {
		req = authedRequest("GET", "/api/status/"+id, nil, loginTestUser(t, h), "")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 {
		t.Fatalf("GET /api/status/%s: %d %s", id, w.Code, w.Body)
	}
	return out
}

func TestGetStatus_ResultFromTheTables(t *testing.T) {
	_, h, storeDB := statusRouter(t)
	putResult(t, storeDB, "e1", store.OutcomeOK, 200, 12)
	got := statusAs(t, h, "e1", false)
	if got["status"] != "up" || got["lastChecked"] != "2026-11-01T10:00:00.123Z" || got["responseTime"] != float64(12) ||
		got["source"] != "tile" || got["sourceId"] != "e1" {
		t.Fatalf("%v", got)
	}
	if _, has := got["detail"]; has {
		t.Fatalf("an up tile with nothing to say has words: %v", got)
	}
}

// A tile with no result yet is "not checked yet" (unknown), never up.
func TestGetStatus_NoResultYetIsNotCheckedYet(t *testing.T) {
	_, h, _ := statusRouter(t)
	for _, signedOut := range []bool{false, true} {
		got := statusAs(t, h, "e1", signedOut)
		if got["status"] != "unknown" || got["lastChecked"] != nil || got["intervalMinutes"] == nil {
			t.Fatalf("signed out %v: %v", signedOut, got)
		}
	}
}

// A tile whose check is off says so, with what decided, whatever result is kept for it.
func TestGetStatus_OffSaysWhatDecided(t *testing.T) {
	_, h, storeDB := statusRouter(t)
	putResult(t, storeDB, "e2", store.OutcomeOK, 200, nil)
	if got := statusAs(t, h, "e2", false); got["status"] != "disabled" || got["source"] != "tile" || got["sourceId"] != "e2" {
		t.Fatalf("tile off: %v", got)
	}
	mustExecSQL(t, storeDB, `UPDATE tabs SET stops_status_checks = 1 WHERE id = 'th'`)
	if got := statusAs(t, h, "e1", true); got["status"] != "disabled" || got["source"] != "tab" || got["sourceId"] != "th" {
		t.Fatalf("tab off: %v", got)
	}
}

// Each reader's words from the fact: the admin's in full, with what to check or do (b4w B2), a signed-out viewer's
// the cause alone, without any address or rule; the wait in the admin's words is the tile's own (5 s), which a viewer
// isn't told.
func TestGetStatus_WordsForEachReader(t *testing.T) {
	for _, tc := range []struct {
		outcome       string
		code          int
		status        string
		admin, viewer string
	}{
		{store.OutcomeTimeout, 0, "down", "no answer within 5 seconds; check that the service is running, or give it longer (edit the tile › " +
			"Status check › Wait for an answer for)", "no answer in time"},
		{store.OutcomeCode, 404, "error", "page not found (404); edit the tile and check its address", "page not found (404)"},
		{store.OutcomeCode, 503, "down", "the service says it's unavailable (503); check that the service is working",
			"the service says it's unavailable (503)"},
		{store.OutcomeOK, 401, "up", "asks for a sign-in (401)", "asks for a sign-in (401)"},
		{store.OutcomeRefused, 0, "down", "the site didn't answer, as nothing is listening at that address; check that the " +
			"service is running, and the port in the tile's address",
			"the site didn't answer, as nothing is listening at that address"},
		{store.OutcomeTextMissing, 0, "down", status.ShownMustContainMiss, ""},
		{store.OutcomeBlocked, 0, "error", "Not checked: HOPS never contacts this kind of address, for safety. Edit the tile and " +
			"change its address, or turn its status check Off.", "Not checked: HOPS doesn't check this tile's address."},
		// HOPS connected (phase 3.10 b4b): a viewer sees the cause, which carries no address; what to do is the admin's
		// (b4w B2).
		{store.OutcomeRedirectBlocked, 0, "down", "it sent HOPS on to an address HOPS never checks; edit the tile and check its address",
			"it sent HOPS on to an address HOPS never checks"},
		{store.OutcomeReadFailed, 0, "down", "the page started to load, then the connection broke; check that the service is running",
			"the page started to load, then the connection broke"},
		{store.OutcomeUnknown, 0, "down", "couldn't connect. Settings › Logs has the technical reason, until HOPS next restarts",
			"couldn't connect"},
	} {
		_, h, storeDB := statusRouter(t)
		putResult(t, storeDB, "e1", tc.outcome, tc.code, nil)
		admin := statusAs(t, h, "e1", false)
		if admin["status"] != tc.status || admin["detail"] != tc.admin {
			t.Errorf("%s %d admin: %v", tc.outcome, tc.code, admin)
		}
		viewer := statusAs(t, h, "e1", true)
		got, has := viewer["detail"]
		if viewer["status"] != tc.status || (tc.viewer == "" && has) || (tc.viewer != "" && got != tc.viewer) {
			t.Errorf("%s %d signed out: %v, want %q", tc.outcome, tc.code, viewer, tc.viewer)
		}
	}
}

// Task 7.27: someone who isn't signed in can't tell that a tile has status rules of its own. For the same check result,
// a tile with its own wait and its own list of codes gives them the words a tile with neither gives; where only the
// tile's list makes the answer a failure, there are no words (as for a page without the text it must contain). The
// admin's words still name the wait and the list.
func TestGetStatus_SignedOutNeverToldTheTilesOwnRules(t *testing.T) {
	const list = `, which isn't in this tile's "Only these answer codes" list`
	for _, tc := range []struct {
		outcome       string
		code          int
		status        string
		admin, viewer any
	}{
		{store.OutcomeCode, 404, "error", "it answered 404" + list, "page not found (404)"},
		{store.OutcomeCode, 503, "down", "it answered 503" + list, "the service says it's unavailable (503)"},
		{store.OutcomeCode, 200, "down", "it answered 200" + list, nil},
		{store.OutcomeCode, 401, "error", "it answered 401" + list, nil},
		{store.OutcomeTimeout, 0, "down", "no answer within 5 seconds; check that the service is running, or give it longer (edit the tile › " +
			"Status check › Wait for an answer for)", "no answer in time"},
	} {
		_, h, storeDB := statusRouter(t) // e1 has its own wait, 5 s
		mustExecSQL(t, storeDB, `INSERT INTO link_tile_up_codes (item_id, from_code, to_code) VALUES ('e1', 204, 204)`)
		putResult(t, storeDB, "e1", tc.outcome, tc.code, nil)
		if got := statusAs(t, h, "e1", false); got["status"] != tc.status || got["detail"] != tc.admin {
			t.Errorf("%s %d admin: %v, want %q", tc.outcome, tc.code, got, tc.admin)
		}
		got := statusAs(t, h, "e1", true)
		if got["status"] != tc.status || got["detail"] != tc.viewer {
			t.Errorf("%s %d signed out: %v, want %v", tc.outcome, tc.code, got, tc.viewer)
		}
		if tc.viewer == nil {
			continue
		}
		mustExecSQL(t, storeDB, `DELETE FROM link_tile_up_codes`)
		mustExecSQL(t, storeDB, `UPDATE link_tiles SET check_timeout_seconds = NULL`)
		if plain := statusAs(t, h, "e1", true); fmt.Sprint(plain) != fmt.Sprint(got) {
			t.Errorf("%s %d: signed out, %v with its own rules but %v without", tc.outcome, tc.code, got, plain)
		}
	}
}

// Task 8.47: the checks leave a password or key in a tile's address out. When such a tile isn't up, the signed-in admin's
// words end by saying so, on the badge and in Dead links; someone who isn't signed in is told what they were told
// without it, never that the address holds a key. The tile's own address is still what Dead links lists.
func TestStatusWords_ThePasswordOrKeyLeftOutIsTheAdminsAlone(t *testing.T) {
	const address = "http://nas.example.lan/admin?apikey=abc123"
	const sentence = ". HOPS leaves a password or key in a tile's address out of its checks, so the site may have asked it to sign in."
	for _, tc := range []struct {
		outcome       string
		code          int
		admin, viewer any
		dead          string
	}{
		{store.OutcomeCode, 404, "page not found (404); edit the tile and check its address" + sentence, "page not found (404)",
			"Answering with an error: page not found (404); edit the tile and check its address" + sentence},
		{store.OutcomeTextMissing, 0, status.ShownMustContainMiss + sentence, nil, "Offline: " + status.ShownMustContainMiss + sentence},
		{store.OutcomeOK, 401, "asks for a sign-in (401)", "asks for a sign-in (401)", ""},
	} {
		_, h, storeDB := statusRouter(t)
		mustExecSQL(t, storeDB, `UPDATE link_tiles SET url = ? WHERE item_id = 'e1'`, address)
		putFailing(t, storeDB, "e1", tc.outcome, tc.code, time.Time{}, time.Now())
		if got := statusAs(t, h, "e1", false); got["detail"] != tc.admin {
			t.Errorf("%s %d admin: %v, want %q", tc.outcome, tc.code, got, tc.admin)
		}
		if got := statusAs(t, h, "e1", true); got["detail"] != tc.viewer {
			t.Errorf("%s %d signed out: %v, want %v", tc.outcome, tc.code, got, tc.viewer)
		}
		links := getDeadLinks(t, h).Links
		if tc.dead == "" {
			if len(links) != 0 {
				t.Errorf("%s %d: an up tile is in Dead links: %+v", tc.outcome, tc.code, links)
			}
			continue
		}
		if len(links) != 1 || links[0].LastError != tc.dead || links[0].URL != address {
			t.Errorf("%s %d Dead links: %+v, want %q at %s", tc.outcome, tc.code, links, tc.dead, address)
		}
	}
}

// An Admin only dashboard's tile answers a viewer as a made-up id does; the admin sees its result.
func TestGetStatus_AdminOnlyFromTheTables(t *testing.T) {
	_, h, storeDB := statusRouter(t)
	putResult(t, storeDB, "secret", store.OutcomeCode, 503, nil)
	if got := statusAs(t, h, "secret", false); got["status"] != "down" {
		t.Fatalf("admin: %v", got)
	}
	hidden, madeUp := statusAs(t, h, "secret", true), statusAs(t, h, "made-up", true)
	if fmt.Sprint(hidden) != fmt.Sprint(madeUp) || hidden["status"] != "unknown" {
		t.Fatalf("signed out: %v, a made-up id: %v", hidden, madeUp)
	}
}

// Task 34 fix round 1: many tiles' status in ONE request; each answer is exactly the single read's, signed-out
// words included.
func TestGetStatusBatch_SameAnswersAsOneByOne(t *testing.T) {
	_, h, storeDB := statusRouter(t)
	putResult(t, storeDB, "e1", store.OutcomeBlocked, 0, nil)
	tok := loginTestUser(t, h)
	batch := func(signedIn bool) map[string]any {
		req := httptest.NewRequest("GET", "/api/status?id=e1&id=nope&id=e1&id=e2", nil)
		if signedIn {
			req = authedRequest("GET", "/api/status?id=e1&id=nope&id=e1&id=e2", nil, tok, "")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		var out map[string]map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return out["statuses"]
	}
	for _, signedIn := range []bool{true, false} {
		st := batch(signedIn)
		if len(st) != 3 {
			t.Fatalf("want e1, nope and e2 once each: %v", st)
		}
		for _, id := range []string{"e1", "nope", "e2"} {
			if one := statusAs(t, h, id, !signedIn); fmt.Sprint(st[id]) != fmt.Sprint(one) {
				t.Errorf("signed in %v, %s: batch %v vs single %v", signedIn, id, st[id], one)
			}
		}
	}
}

// The tables can't be read: the badge says so, never "not checked yet" or up.
func TestGetStatus_TablesUnreadableSaySo(t *testing.T) {
	_, h, storeDB := statusRouter(t)
	mustExecSQL(t, storeDB, `DROP TABLE tile_status`)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/status?id=e1", nil))
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "couldn't read the last status check") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	mustExecSQL(t, storeDB, `DROP TABLE link_tile_up_codes`)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/status/e1", nil))
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "can't read its dashboards") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

func TestGetStatusBatch_RefusesNoneTooManyAndWrites(t *testing.T) {
	_, h, _ := statusRouter(t)
	c := newClient(t, h)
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
	_, h, _ := statusRouter(t)
	get := func(ip string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api/status?id=e1", nil)
		req.RemoteAddr = ip + ":40000"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	for i := 0; i < statusBatchesPerMinute; i++ {
		if w := get("192.0.2.10"); w.Code != 200 {
			t.Fatalf("read %d: %d %s", i, w.Code, w.Body)
		}
	}
	w := get("192.0.2.10")
	var body map[string]any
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

// A tile On under a dashboard whose checks are off is off, named by the dashboard; its kept result isn't shown.
func TestGetStatus_DisabledPerDashboard(t *testing.T) {
	_, h, storeDB := statusRouter(t)
	putResult(t, storeDB, "e1", store.OutcomeOK, 200, nil)
	if got := statusAs(t, h, "e1", false); got["status"] != "up" || got["lastChecked"] == nil {
		t.Fatalf("enabled: %v", got)
	}
	mustExecSQL(t, storeDB, `UPDATE dashboards SET status_checks_enabled = 0 WHERE id = 'dh'`)
	got := statusAs(t, h, "e1", false)
	if got["status"] != "disabled" || got["source"] != "dashboard" || got["sourceId"] != "dh" || got["lastChecked"] != nil {
		t.Fatalf("disabled: %v", got)
	}
}

// I3: the answer carries the check interval in effect for the tile: the global one, else its dashboard's.
func TestGetStatus_ReportsResolvedInterval(t *testing.T) {
	_, h, storeDB := statusRouter(t)
	putResult(t, storeDB, "e1", store.OutcomeOK, 200, nil)
	if got := statusAs(t, h, "e1", false); got["intervalMinutes"] != float64(5) {
		t.Fatalf("global interval: %v", got)
	}
	mustExecSQL(t, storeDB, `UPDATE dashboards SET status_interval_minutes = 60 WHERE id = 'dh'`)
	if got := statusAs(t, h, "e1", false); got["intervalMinutes"] != float64(60) {
		t.Fatalf("per-dashboard interval: %v", got)
	}
}
