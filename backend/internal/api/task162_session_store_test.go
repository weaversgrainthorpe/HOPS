package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Task 162, H2: when HOPS can't read its sign-ins, every caller says so (503, plain words), never
// "signed out" (401, authenticated:false) and never a quietly reduced signed-out view.
func TestSessionStoreFailureIsNeverSignedOut(t *testing.T) {
	router, db := setupTestRouter(t)
	token := loginTestUser(t, router)
	if _, err := db.Exec("ALTER TABLE sessions RENAME TO sessions_gone"); err != nil {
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

// A users table that can't be read while checking a forced password change: not "owes none".
func TestAuthCheckMustChangeReadFailure(t *testing.T) {
	router, db := setupTestRouter(t)
	token := loginTestUser(t, router)
	if _, err := db.Exec("ALTER TABLE users RENAME TO users_gone"); err != nil {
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
	router, db := setupTestRouter(t)
	token, csrf := loginTestUserWithCSRF(t, router)
	for _, trig := range []string{"INSERT", "UPDATE"} {
		if _, err := db.Exec("CREATE TRIGGER no_" + trig + " BEFORE " + trig + " ON app_settings BEGIN SELECT RAISE(ABORT, 'database is locked'); END"); err != nil {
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
	if body.Error != "HOPS couldn't write the setting to its database. Try again; if it keeps happening, see Settings › Logs." {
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

// Task 162, M2: the version answer the top-bar dot polls says when HOPS can't read its database.
func TestVersionSaysWhenTheDatabaseCantBeRead(t *testing.T) {
	router, db := setupTestRouter(t)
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
	db.Close()
	if ok, _ := read(); ok {
		t.Fatal("a closed database: want connected false")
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
		`To fix it: in Settings › Dashboards, click Edit dashboard beside "Home", open its Settings tab and save a new value.`
	if found != want {
		t.Fatalf("notice:\n got %q\nwant %q", found, want)
	}
}
