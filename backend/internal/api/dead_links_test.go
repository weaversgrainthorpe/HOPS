package api

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The Dead links report reads the tables (phase 3.10 b4b): each checked tile and its place from the dashboards
// (store.CheckedTiles), its failure from tile_status (failing_since_at, checked_at, outcome), when tracking began
// from data_facts, and its "Last error" words from the result's fact (status.Fact.DeadLinksWords).

// deadLinksFixture: "nas" and "fresh" are checked (On), "quiet" isn't (Off).
const deadLinksFixture = `{"dashboards":[{"id":"dl","name":"Home","path":"/home","tabs":[{"id":"t1","name":"Main","groups":[
	{"id":"g1","name":"Servers","entries":[
		{"id":"nas","name":"Old NAS","url":"http://192.0.2.10","statusCheck":{"enabled":true}},
		{"id":"fresh","name":"Router","url":"http://192.0.2.1","statusCheck":{"enabled":true}},
		{"id":"quiet","name":"Unchecked","url":"http://192.0.2.2"}
	]}]}]}]}`

// trackingSince is when the test data's status tracking began (data_facts), 2026-09-01 00:00:00 UTC.
var trackingSince = time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)

// deadLinksRouter is a HOPS whose tables hold fixture, with tiles on set On and the rest Off, status checks On in
// Global settings (and rows), and status tracking begun at trackingSince.
func deadLinksRouter(t *testing.T, fixture string, on []string, rows map[string]string) (http.Handler, *sql.DB) {
	t.Helper()
	return deadLinksRouterCfg(t, fixture, on, rows, nil)
}

// deadLinksRouterCfg is deadLinksRouter with tweak applied to the HOPS's start-up settings (the look-only preview's
// switchCopy, in a dev build).
func deadLinksRouterCfg(t *testing.T, fixture string, on []string, rows map[string]string, tweak func(*config.Config)) (http.Handler, *sql.DB) {
	t.Helper()
	all := map[string]string{settings.KeyStatusChecksEnabled: "true"}
	for k, v := range rows {
		all[k] = v
	}
	r, h, _ := setupTestRouterCfg(t, fixture, nil, all, t.TempDir(), tweak, nil)
	storeDB := settingsDBOf(t, r)
	seedScanFixture(t, storeDB, fixture)
	mustExecSQL(t, storeDB, `UPDATE link_tiles SET status_check = 0`)
	for _, id := range on {
		mustExecSQL(t, storeDB, `UPDATE link_tiles SET status_check = 1 WHERE item_id = ?`, id)
	}
	mustExecSQL(t, storeDB, `INSERT OR REPLACE INTO data_facts (id, last_run_version, status_tracking_since_at) VALUES (1, 'v3.2.0', ?)`,
		trackingSince.UnixMilli())
	r.storeDB = storeDB // as start-up's SetStore, without its backups
	return h, storeDB
}

// putFailing keeps a failed result for tile id: checked at checked, failing since since (zero: none kept).
func putFailing(t *testing.T, storeDB *sql.DB, id, outcome string, code int, since, checked time.Time) {
	t.Helper()
	var c, s any
	if code != 0 {
		c = code
	}
	if !since.IsZero() {
		s = since.UnixMilli()
	}
	mustExecSQL(t, storeDB, `INSERT OR REPLACE INTO tile_status (item_id, checked_at, outcome, http_code, failing_since_at)
VALUES (?, ?, ?, ?, ?)`, id, checked.UnixMilli(), outcome, c, s)
}

type deadLinksResp struct {
	ChecksEnabled    bool    `json:"checksEnabled"`
	ThresholdHours   int     `json:"thresholdHours"`
	HistoryStartedAt string  `json:"historyStartedAt"`
	CheckedTiles     int     `json:"checkedTiles"`
	ChecksNotRunning *string `json:"checksNotRunning"`
	Links            []struct {
		ID            string   `json:"id"`
		Name          string   `json:"name"`
		URL           string   `json:"url"`
		DashboardID   string   `json:"dashboardId"`
		DashboardPath string   `json:"dashboardPath"`
		DashboardName string   `json:"dashboardName"`
		TabID         string   `json:"tabId"`
		FolderIDs     []string `json:"folderIds"`
		Path          []string `json:"path"`
		FailingSince  string   `json:"failingSince"`
		LastChecked   string   `json:"lastChecked"`
		LastError     string   `json:"lastError"`
	} `json:"links"`
}

func getDeadLinks(t *testing.T, router http.Handler) deadLinksResp {
	t.Helper()
	code, body := getDeadLinksRaw(t, router)
	if code != http.StatusOK {
		t.Fatalf("GET /api/dead-links: %d %s", code, body)
	}
	var out deadLinksResp
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func getDeadLinksRaw(t *testing.T, router http.Handler) (int, string) {
	t.Helper()
	tok := loginTestUser(t, router)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, authedRequest("GET", "/api/dead-links", nil, tok, ""))
	return w.Code, w.Body.String()
}

func TestDeadLinks_ThresholdFilterAndPath(t *testing.T) {
	for _, tc := range []struct {
		name      string
		rows      map[string]string
		wantIDs   []string
		threshold int
	}{
		{"default 7 days lists only the long failure", nil, []string{"nas"}, 168},
		{"1 hour lists both", map[string]string{settings.KeyStatusDeadAfterHours: "1"}, []string{"nas", "fresh"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			router, storeDB := deadLinksRouter(t, deadLinksFixture, []string{"nas", "fresh"}, tc.rows)
			now := time.Now().UTC()
			checked := now.Add(-time.Minute).Truncate(time.Millisecond)
			putFailing(t, storeDB, "nas", store.OutcomeCode, 502, now.Add(-10*24*time.Hour), checked)
			putFailing(t, storeDB, "fresh", store.OutcomeCode, 502, now.Add(-2*time.Hour), checked)
			// A tile whose check is now Off keeps its last result until the checker's next pass: never listed.
			putFailing(t, storeDB, "quiet", store.OutcomeRefused, 0, now.Add(-30*24*time.Hour), checked)
			out := getDeadLinks(t, router)
			if !out.ChecksEnabled || out.ThresholdHours != tc.threshold || out.CheckedTiles != 2 {
				t.Fatalf("header: %+v", out)
			}
			if out.HistoryStartedAt != "2026-09-01T00:00:00.000Z" {
				t.Errorf("historyStartedAt = %q, want data_facts' moment in UTC with a Z", out.HistoryStartedAt)
			}
			if len(out.Links) != len(tc.wantIDs) {
				t.Fatalf("links = %+v, want ids %v", out.Links, tc.wantIDs)
			}
			for i, id := range tc.wantIDs {
				if out.Links[i].ID != id {
					t.Errorf("link %d = %s, want %s (oldest first)", i, out.Links[i].ID, id)
				}
			}
			nas := out.Links[0]
			if nas.Name != "Old NAS" || nas.URL != "http://192.0.2.10" ||
				nas.LastError != "Offline: the service behind it isn't answering (502)" ||
				nas.DashboardID != "dl" || nas.DashboardPath != "/home" || nas.DashboardName != "Home" ||
				nas.TabID != "t1" || len(nas.FolderIDs) != 1 || nas.FolderIDs[0] != "g1" {
				t.Errorf("row: %+v", nas)
			}
			if want := []string{"Home", "Main", "Servers"}; len(nas.Path) != 3 || nas.Path[0] != want[0] || nas.Path[1] != want[1] || nas.Path[2] != want[2] {
				t.Errorf("path = %v, want %v", nas.Path, want)
			}
		})
	}
}

// Tenet 13: every moment is sent as UTC with a Z, to the millisecond the table keeps.
func TestDeadLinks_TimesAreUTCWithZ(t *testing.T) {
	router, storeDB := deadLinksRouter(t, deadLinksFixture, []string{"nas", "fresh"}, nil)
	since := time.Date(2026, 10, 1, 8, 30, 0, 250_000_000, time.UTC)
	checked := time.Date(2026, 11, 1, 10, 0, 0, 123_000_000, time.UTC)
	putFailing(t, storeDB, "nas", store.OutcomeTimeout, 0, since, checked)
	out := getDeadLinks(t, router)
	if len(out.Links) != 1 {
		t.Fatalf("links = %+v", out.Links)
	}
	l := out.Links[0]
	if l.FailingSince != "2026-10-01T08:30:00.250Z" || l.LastChecked != "2026-11-01T10:00:00.123Z" {
		t.Errorf("failingSince %q, lastChecked %q: want UTC with a Z", l.FailingSince, l.LastChecked)
	}
}

// A tile that is up, or has no result yet, isn't dead; only checked tiles count.
func TestDeadLinks_UpAndUncheckedAreNotDead(t *testing.T) {
	router, storeDB := deadLinksRouter(t, deadLinksFixture, []string{"nas", "fresh"}, nil)
	mustExecSQL(t, storeDB, `INSERT INTO tile_status (item_id, checked_at, outcome, http_code) VALUES ('nas', ?, 'ok', 200)`,
		time.Now().UnixMilli())
	out := getDeadLinks(t, router)
	if out.CheckedTiles != 2 || len(out.Links) != 0 || out.Links == nil {
		t.Fatalf("report: %+v", out)
	}
}

func TestDeadLinks_ChecksOffGlobally(t *testing.T) {
	router, _ := deadLinksRouter(t, deadLinksFixture, []string{"nas", "fresh"}, map[string]string{settings.KeyStatusChecksEnabled: "false"})
	out := getDeadLinks(t, router)
	if out.ChecksEnabled || out.CheckedTiles != 0 {
		t.Fatalf("checksEnabled or checked tiles with the global switch off: %+v", out)
	}
	if out.Links == nil {
		t.Error("links must be an empty list, not null")
	}
}

func TestDeadLinks_AdminOnly(t *testing.T) {
	router, _ := deadLinksRouter(t, deadLinksFixture, []string{"nas"}, nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/api/dead-links", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous GET: %d, want 401", w.Code)
	}
}

// The report is the signed-in admin's: a tile on an Admin only dashboard is listed like any other.
func TestDeadLinks_AdminOnlyDashboardsTilesAreListed(t *testing.T) {
	router, storeDB := deadLinksRouter(t, badgeFixture, []string{"e1", "secret"}, nil)
	putFailing(t, storeDB, "secret", store.OutcomeRefused, 0, time.Now().Add(-10*24*time.Hour), time.Now())
	out := getDeadLinks(t, router)
	if out.CheckedTiles != 2 || len(out.Links) != 1 || out.Links[0].ID != "secret" || out.Links[0].DashboardName != "Admin" {
		t.Fatalf("report: %+v", out)
	}
}

// Task 162, L8: a failing tile whose start isn't kept stays in the report, its start unknown (""), listed first;
// it is never quietly dropped.
func TestDeadLinks_UnknownStartIsKept(t *testing.T) {
	router, storeDB := deadLinksRouter(t, deadLinksFixture, []string{"nas", "fresh"}, nil)
	now := time.Now().UTC()
	putFailing(t, storeDB, "nas", store.OutcomeCode, 502, now.Add(-10*24*time.Hour), now)
	putFailing(t, storeDB, "fresh", store.OutcomeRefused, 0, time.Time{}, now)
	out := getDeadLinks(t, router)
	if len(out.Links) != 2 || out.Links[0].ID != "fresh" || out.Links[0].FailingSince != "" || out.Links[1].ID != "nas" {
		t.Fatalf("links = %+v", out.Links)
	}
}

// R3: with no record of when tracking began, the report refuses (never a report whose history is undated).
func TestDeadLinks_NoTrackingRecordIsAFailure(t *testing.T) {
	router, storeDB := deadLinksRouter(t, deadLinksFixture, []string{"nas"}, nil)
	mustExecSQL(t, storeDB, `DELETE FROM data_facts`)
	code, body := getDeadLinksRaw(t, router)
	if code != http.StatusInternalServerError {
		t.Fatalf("GET /api/dead-links with no data_facts: %d %s", code, body)
	}
	var e struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &e); err != nil || e.Error != deadLinksHistoryUnreadable {
		t.Fatalf("error %q (%v), want %q", e.Error, err, deadLinksHistoryUnreadable)
	}
}

// Review 3.10 N3: outside the look-only preview (a dev build's) the status checks run, so the report has no words
// saying they don't: the field is there, and empty.
func TestDeadLinks_ChecksRunSoNoNotRunningWords(t *testing.T) {
	router, _ := deadLinksRouter(t, deadLinksFixture, []string{"nas", "fresh"}, nil)
	out := getDeadLinks(t, router)
	if out.ChecksNotRunning == nil || *out.ChecksNotRunning != "" {
		t.Fatalf("checksNotRunning = %v, want \"\"", out.ChecksNotRunning)
	}
}
