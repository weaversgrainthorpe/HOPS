package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Task 162, H2: when HOPS can't read its sign-ins, every caller says so (503, plain words), never
// "signed out" (401, authenticated:false) and never a quietly reduced signed-out view.
func TestSessionStoreFailureIsNeverSignedOut(t *testing.T) {
	router, _ := setupTestRouter(t)
	token := loginTestUser(t, router)
	if _, err := signInDB(t).Exec("ALTER TABLE sessions RENAME TO sessions_gone"); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{"/api/auth/check", "/api/config", "/api/settings", "/api/status/some-tile", "/api/status?id=some-tile"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s: want 503, got %d: %s", path, w.Code, w.Body.String())
		}
		var body struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: not HOPS's error body: %s", path, w.Body.String())
		}
		if !strings.HasPrefix(body.Error, "HOPS couldn't check your sign-in because it couldn't read its database") ||
			!strings.Contains(body.Error, "Reload the page") {
			t.Fatalf("%s: wrong words: %q", path, body.Error)
		}
	}

	// Signed out (no session at all): still the public view, as before.
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/config", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("a signed-out read needs no sign-in check: want 200, got %d", w.Code)
	}
}

// An admin row that can't be read while checking a forced password change: not "owes none".
func TestAuthCheckMustChangeReadFailure(t *testing.T) {
	router, _ := setupTestRouter(t)
	token := loginTestUser(t, router)
	if _, err := signInDB(t).Exec("ALTER TABLE admin RENAME TO admin_gone"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/auth/check", "/api/settings", "/api/config"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s: want 503, got %d: %s", path, w.Code, w.Body.String())
		}
	}
}

// Task 162, M1: a valid setting the database won't take is HOPS's failure (500, plain words), never
// a 400 that frames it as the user's value, and never the raw database text.
func TestSettingPersistFailureIsNotAnInvalidValue(t *testing.T) {
	r, router, _ := setupTestRouterInDir(t, t.TempDir())
	db := settingsDBOf(t, r)
	token, csrf := loginTestUserWithCSRF(t, router)
	for _, trig := range []string{"INSERT", "UPDATE"} {
		if _, err := db.Exec("CREATE TRIGGER no_" + trig + " BEFORE " + trig + " ON settings BEGIN SELECT RAISE(ABORT, 'database is locked'); END"); err != nil {
			t.Fatal(err)
		}
	}
	req := authedRequest(http.MethodPut, "/api/settings/status.check_interval_minutes", strings.NewReader(`{"value":"7"}`), token, csrf)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("want 500, got %d: %s", w.Code, w.Body.String())
	}
	var body struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if body.Error != "Couldn't save the setting, nothing was changed. Try again; if it keeps happening, restart HOPS from Settings › Global settings." {
		t.Fatalf("wrong words: %q", body.Error)
	}
	// A bad value is still the user's: 400 with the reason.
	req = authedRequest(http.MethodPut, "/api/settings/status.check_interval_minutes", strings.NewReader(`{"value":"-1"}`), token, csrf)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("an invalid value: want 400, got %d", w.Code)
	}
}

// Task 162, M2: the version answer the top-bar dot polls says when HOPS can't read its database: hops.db, the
// store (phase 3.12 b3a). The old copy is irrelevant: closed, the answer is still "connected".
func TestVersionSaysWhenTheDatabaseCantBeRead(t *testing.T) {
	r, router, db := tablesInstall(t, "v2_basic.v31.json")
	read := func() (bool, bool) {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/version", nil))
		var resp struct {
			Version  string `json:"version"`
			Database *struct {
				Connected bool `json:"connected"`
			} `json:"database"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || resp.Database == nil || resp.Version == "" {
			t.Fatalf("no database field: %s", w.Body.String())
		}
		return resp.Database.Connected, true
	}
	if ok, _ := read(); !ok {
		t.Fatal("a readable database: want connected true")
	}
	r.db.Close()
	if ok, _ := read(); !ok {
		t.Fatal("the old copy closed: want connected true (it isn't HOPS's database)")
	}
	db.Close()
	if ok, _ := read(); ok {
		t.Fatal("a closed database: want connected false")
	}
}

// M2 fix round: a read that runs out of time because the one connection is busy (a backup, a
// save) says busy, not unreadable.
func TestVersionSaysBusyWhenTheConnectionIsHeld(t *testing.T) {
	prev := databaseReadTimeout
	databaseReadTimeout = 50 * time.Millisecond
	t.Cleanup(func() { databaseReadTimeout = prev })
	_, router, db := tablesInstall(t, "v2_basic.v31.json") // hops.db, one connection, as in production
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/version", nil))
	var resp struct {
		Database map[string]bool `json:"database"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Database["connected"] || !resp.Database["busy"] {
		t.Fatalf("a held connection: want busy, got %v", resp.Database)
	}
	// /api/health: never "ok" unless the read worked.
	hw := httptest.NewRecorder()
	router.ServeHTTP(hw, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if !strings.Contains(hw.Body.String(), `"status":"busy"`) {
		t.Fatalf("health with a held connection: want busy, got %s", hw.Body.String())
	}
	tx.Rollback()
	hw = httptest.NewRecorder()
	router.ServeHTTP(hw, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if !strings.Contains(hw.Body.String(), `"status":"ok"`) {
		t.Fatalf("health with the connection free: want ok, got %s", hw.Body.String())
	}
	db.Close()
	hw = httptest.NewRecorder()
	router.ServeHTTP(hw, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if !strings.Contains(hw.Body.String(), `"status":"degraded"`) {
		t.Fatalf("health with the database closed: want degraded, got %s", hw.Body.String())
	}
}

// Task 162, M4: a dashboard's stored setting that isn't allowed any more is told to the admin, with
// where to fix it, never only logged while the global value quietly applies.
func TestDashboardOverrideNoLongerAllowedIsNoticed(t *testing.T) {
	router, db := setupTestRouterSeeded(t, `{"dashboards":[{"id":"home","name":"Home","path":"/home","order":0,"tabs":[]}]}`)
	if _, err := db.Exec(`UPDATE config SET data = json_set(data, '$.dashboards[0].settings', json('{"statusCheckIntervalMinutes":0}'))`); err != nil {
		t.Fatal(err)
	}
	c := newClient(t, router)
	var found string
	list, _ := getView(t, c)["notices"].([]interface{})
	for _, raw := range list {
		n, _ := raw.(map[string]interface{})
		if text, _ := n["text"].(string); strings.HasPrefix(text, `Dashboard "Home":`) {
			found = text
			if n["sticky"] != true || n["level"] != "warning" {
				t.Errorf("want a sticky warning: %v", n)
			}
		}
	}
	want := `Dashboard "Home": its "Check every" setting (0 minutes) isn't allowed any more, so HOPS uses the global value (5 minutes). ` +
		`To fix it: in Settings › Dashboards, click the pencil (Edit dashboard) on its row, open its Settings tab and save a new value.`
	if found != want {
		t.Fatalf("notice:\n got %q\nwant %q", found, want)
	}
}

// Task 162, L1/L2: backup files left out of the list are named; an empty list is said to be suspect,
// unless a failed backup already explains it.
func TestListingProblems(t *testing.T) {
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	one := []database.BackupInfo{{Name: "hops-backup-a.db"}}
	if got := listingProblems(one, database.BackupListing{}, nil, false, now); len(got) != 0 {
		t.Fatalf("a normal list: %+v", got)
	}
	got := listingProblems(one, database.BackupListing{Unreadable: []string{"hops-backup-b.db", "hops-backup-c.db"}}, nil, false, now)
	if len(got) != 1 || got[0].Kind != ProblemBackupsUnreadable || !strings.HasPrefix(got[0].Reason, "2 backup files couldn't be read, so they aren't listed: hops-backup-b.db, hops-backup-c.db.") {
		t.Fatalf("unreadable files: %+v", got)
	}
	// HOPS's one data-folder sentence (tenet 12; schema batch leftovers).
	if !strings.HasSuffix(got[0].Reason, ". "+plainerr.DataFolderCheckSentence+".") {
		t.Errorf("unreadable files don't end with the one data-folder sentence: %q", got[0].Reason)
	}
	got = listingProblems(nil, database.BackupListing{}, nil, false, now)
	if len(got) != 1 || got[0].Kind != ProblemNoBackups || !strings.HasPrefix(got[0].Reason, "There are no backups, though HOPS takes one every time it starts") {
		t.Fatalf("an empty list: %+v", got)
	}
	got = listingProblems(nil, database.BackupListing{FolderMissing: true}, nil, false, now)
	if len(got) != 1 || !strings.HasPrefix(got[0].Reason, "HOPS's backups folder is missing from its data folder") {
		t.Fatalf("a missing folder: %+v", got)
	}
	failed := []database.BackupProblem{{Kind: database.ProblemBackupFailed}}
	if got := listingProblems(nil, database.BackupListing{}, failed, false, now); len(got) != 0 {
		t.Fatalf("a failed backup already explains an empty list: %+v", got)
	}
	// Q2: while the start-up backup is still being made, never "There are no backups".
	if got := listingProblems(nil, database.BackupListing{}, nil, true, now); len(got) != 0 {
		t.Fatalf("start-up backup pending: %+v", got)
	}
}

// Q2: the start-up backup's pending mark is set before it runs and ends when it finishes, and the
// Backups list says so.
func TestStartupBackupPendingIsListed(t *testing.T) {
	r, router, _ := setupTestRouterInDir(t, t.TempDir())
	r.backupManager.MarkStartupBackupPending()
	token := loginTestUser(t, router)
	read := func() map[string]interface{} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, authedRequest(http.MethodGet, "/api/backups", nil, token, ""))
		var out map[string]interface{}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		return out
	}
	out := read()
	if since, _ := out["startupPendingSince"].(string); !strings.HasSuffix(since, "Z") {
		t.Fatalf("pending: want since when, in UTC: %v", out["startupPendingSince"])
	}
	if out["startupPending"] != true || strings.Contains(fmt.Sprint(out["problems"]), "There are no backups") {
		t.Fatalf("pending: %v", out)
	}
	// Task 170: whether it is late is the server's to say (its own start, its own now).
	if _, late := out["startupPendingLate"]; late {
		t.Fatalf("a start-up backup that has just begun is said to be late: %v", out)
	}
	at := time.Date(2026, 11, 25, 4, 20, 0, 0, time.UTC)
	if startupBackupLate(at, at.Add(5*time.Minute)) || !startupBackupLate(at, at.Add(5*time.Minute+time.Second)) {
		t.Fatal("late is after five minutes, by HOPS's own clock")
	}
	if _, err := r.backupManager.CreateBackupWithDB(r.db, "startup"); err != nil {
		t.Fatal(err)
	}
	if out := read(); out["startupPending"] != false {
		t.Fatalf("after the start-up backup: %v", out["startupPending"])
	}
}

func TestListBackupsCheckedFolderMissing(t *testing.T) {
	bm := database.NewBackupManager(t.TempDir() + "/hops.db") // no backups folder beside it
	list, listing, err := bm.ListBackupsChecked()
	if err != nil || len(list) != 0 || !listing.FolderMissing {
		t.Fatalf("got %v %+v %v", list, listing, err)
	}
}

// Task 162 fix round, H2: the other sign-in checks say the same, never "signed out" nor a reduced
// view: /api/config/dashboard/{id}, script runs (their own code), the helper download (plain
// text), change-password, and the migration guard. Every answer carries the one fixed restart
// sentence (Q1).
func TestSessionStoreFailureOtherCallers(t *testing.T) {
	rt, router, _ := setupTestRouterCore(t, `{"dashboards":[{"id":"home","name":"Home","path":"/home","order":0,"tabs":[]}]}`, nil, nil, t.TempDir())
	token, csrf := loginTestUserWithCSRF(t, router)
	if _, err := signInDB(t).Exec("ALTER TABLE sessions RENAME TO sessions_gone"); err != nil {
		t.Fatal(err)
	}
	const restart = "restart HOPS on the computer it runs on (if it was installed as a service: sudo systemctl restart hops)."
	check := func(what string, w *httptest.ResponseRecorder, field string) {
		t.Helper()
		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s: want 503, got %d: %s", what, w.Code, w.Body.String())
		}
		text := w.Body.String()
		if field != "" {
			var body map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatalf("%s: not JSON: %s", what, text)
			}
			text, _ = body[field].(string)
		}
		if !strings.HasPrefix(text, "HOPS couldn't check your sign-in because it couldn't read its database") || !strings.Contains(text, restart) {
			t.Fatalf("%s: wrong words: %q", what, text)
		}
	}
	serve := func(req *http.Request) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	check("config/dashboard", serve(authedRequest(http.MethodGet, "/api/config/dashboard/home", nil, token, "")), "error")
	w := serve(authedRequest(http.MethodGet, "/api/runs?dashboardId=home", nil, token, ""))
	check("runs", w, "message")
	if !strings.Contains(w.Body.String(), `"error":"sign-in-unreadable"`) {
		t.Fatalf("runs: want the sign-in-unreadable code: %s", w.Body.String())
	}
	check("helper download", serve(authedRequest(http.MethodGet, helperDownloadPrefix+"hops-helper-linux-amd64", nil, token, "")), "")
	check("change-password", serve(authedRequest(http.MethodPost, "/api/auth/change-password", strings.NewReader(`{"oldPassword":"admin","newPassword":"something-new"}`), token, csrf)), "error")

	// The migration guard (a failed migration): the same 503, never the viewer's text.
	rt.migration = configdoc.MigrationResult{Failed: true, Kind: "unreadable"}
	gw := httptest.NewRecorder()
	gr := authedRequest(http.MethodGet, "/api/config", nil, token, "")
	if rt.migrationGuard(gw, gr) {
		t.Fatal("migration guard: want refused")
	}
	check("migration guard", gw, "error")
}

// M-b: a session whose admin is gone is signed out at the auth check, as everywhere else, never the
// "couldn't read its database" 503.
func TestAuthCheckSessionUserGoneIsSignedOut(t *testing.T) {
	router, _ := setupTestRouter(t)
	token := loginTestUser(t, router)
	if _, err := signInDB(t).Exec("DELETE FROM admin"); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/auth/check", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"authenticated":false`) {
		t.Fatalf("want 200 authenticated:false, got %d %s", w.Code, w.Body.String())
	}
}

// I5: status times reach the page as RFC 3339 UTC ("…Z"), whatever the server's own zone, so a
// browser never reads SQLite's zone-less form as local time.
func TestStatusLastCheckedIsUTCWithZone(t *testing.T) {
	sydney, err := time.LoadLocation("Australia/Sydney")
	if err != nil {
		t.Skip("no zone data:", err)
	}
	prev := time.Local
	time.Local = sydney
	t.Cleanup(func() { time.Local = prev })

	_, router, storeDB := statusRouter(t)
	mustExecSQL(t, storeDB, `INSERT INTO tile_status (item_id, checked_at, outcome) VALUES ('e1', ?, 'refused')`,
		time.Date(2026, 11, 25, 4, 20, 57, 0, time.UTC).UnixMilli())
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/status/e1", nil))
	var out struct {
		LastChecked string `json:"lastChecked"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if out.LastChecked != "2026-11-25T04:20:57.000Z" {
		t.Fatalf("lastChecked = %q, want 2026-11-25T04:20:57.000Z", out.LastChecked)
	}
	for in, want := range map[string]string{
		"2026-11-25 04:20:57":       "2026-11-25T04:20:57Z",
		"2026-11-25T15:20:57+11:00": "2026-11-25T04:20:57Z",
		"not a time":                "not a time",
	} {
		if got := hopstime.SentText(in); got != want {
			t.Errorf("hopstime.SentText(%q) = %q, want %q", in, got, want)
		}
	}
}
