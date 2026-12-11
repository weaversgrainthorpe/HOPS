package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

func setupTestRouter(t *testing.T) (http.Handler, *sql.DB) {
	t.Helper()
	return setupTestRouterWithMigration(t, nil)
}

// setupTestRouterWithMigration is setupTestRouter, optionally replacing the
// startup migration outcome (to exercise the migration-failed state).
func setupTestRouterWithMigration(t *testing.T, override *configdoc.MigrationResult) (http.Handler, *sql.DB) {
	t.Helper()
	return setupTestRouterFull(t, "", override)
}

// setupTestRouterSeeded is setupTestRouter with the stored config replaced by
// storedConfig (e.g. a v2 document) before the startup migration runs.
func setupTestRouterSeeded(t *testing.T, storedConfig string) (http.Handler, *sql.DB) {
	t.Helper()
	return setupTestRouterFull(t, storedConfig, nil)
}

func setupTestRouterFull(t *testing.T, storedConfig string, override *configdoc.MigrationResult) (http.Handler, *sql.DB) {
	t.Helper()
	return setupTestRouterWithSettingsRows(t, storedConfig, override, nil)
}

// setupTestRouterWithSettingsRows also stores settingsRows in app_settings
// before the settings service loads (e.g. a value saved under older bounds).
func setupTestRouterWithSettingsRows(t *testing.T, storedConfig string, override *configdoc.MigrationResult, settingsRows map[string]string) (http.Handler, *sql.DB) {
	t.Helper()
	_, h, db := setupTestRouterCore(t, storedConfig, override, settingsRows, t.TempDir())
	return h, db
}

// setupTestRouterInDir is setupTestRouter with a given data directory (prepared
// before the router starts), also returning the *Router.
func setupTestRouterInDir(t *testing.T, dataDir string) (*Router, http.Handler, *sql.DB) {
	t.Helper()
	return setupTestRouterCore(t, "", nil, nil, dataDir)
}

func setupTestRouterCore(t *testing.T, storedConfig string, override *configdoc.MigrationResult, settingsRows map[string]string, dataDir string) (*Router, http.Handler, *sql.DB) {
	t.Helper()
	return setupTestRouterCfg(t, storedConfig, override, settingsRows, dataDir, nil, nil)
}

// setupTestRouterCfg is setupTestRouterCore with the bootstrap config changed by tweak first (when not nil).
func setupTestRouterCfg(t *testing.T, storedConfig string, override *configdoc.MigrationResult, settingsRows map[string]string, dataDir string, tweak func(*config.Config), storeDB *sql.DB) (*Router, http.Handler, *sql.DB) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	// Pin to a single connection. With an in-memory SQLite the
	// connection pool can hand a goroutine a fresh empty DB because
	// each new `:memory:` connection opens its own database. The
	// discovery orchestrator fires a background goroutine on Submit
	// that hits a different pooled connection — without this cap it
	// sees "no such table: scans" intermittently. Production uses a
	// file path so the pool is safe; tests are the only place this
	// matters.
	db.SetMaxOpenConns(1)

	// Enable foreign keys
	db.Exec("PRAGMA foreign_keys=ON")

	schema := []string{
		`CREATE TABLE users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT UNIQUE NOT NULL,
			password_hash TEXT NOT NULL,
			must_change_password INTEGER NOT NULL DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE sessions (
			id TEXT PRIMARY KEY,
			user_id INTEGER NOT NULL,
			expires_at DATETIME NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE config (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			data TEXT NOT NULL,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE status_cache (
			entry_id TEXT PRIMARY KEY,
			status TEXT NOT NULL,
			response_time INTEGER,
			last_checked DATETIME DEFAULT CURRENT_TIMESTAMP,
			detail TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE TABLE icon_categories (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			icon TEXT NOT NULL,
			order_num INTEGER NOT NULL,
			is_preset BOOLEAN NOT NULL DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE icons (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			icon TEXT NOT NULL,
			category_id TEXT NOT NULL,
			color TEXT,
			image_url TEXT,
			is_preset BOOLEAN NOT NULL DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (category_id) REFERENCES icon_categories(id) ON DELETE CASCADE
		)`,
		// The built-in Uploads category, as database.seedIconData makes it.
		`INSERT INTO icon_categories (id, name, icon, order_num, is_preset) VALUES ('uploads', 'Uploads', 'mdi:cloud-upload-outline', -1, 1)`,
		`CREATE TABLE app_settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
	}
	for _, s := range schema {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}

	// Run the production migrations on top of the hand-rolled minimal
	// schema. CREATE TABLE IF NOT EXISTS is idempotent so this is
	// safe; the migrations add discovery tables (scans, scan_results,
	// user_detectors) that the hand-rolled list above doesn't cover.
	// Without this, smoke tests against discovery routes would 500
	// because the tables don't exist.
	//
	// Migrations also seed a default `admin` user with
	// must_change_password=1 — we override that here so test logins
	// don't have to go through the password-change flow first.
	if err := database.RunMigrations(db); err != nil {
		t.Fatalf("database.RunMigrations: %v", err)
	}
	// The migrations made status_failing and status_history; pin when
	// failure tracking began, so the dead-link report's note is the same on
	// every run.
	if _, err := db.Exec(`UPDATE status_history SET started_at = '2026-09-01T00:00:00Z' WHERE id = 1`); err != nil {
		t.Fatalf("pin status_history: %v", err)
	}

	// Replace the migration-seeded admin's bcrypt hash with one we
	// know the password for ("admin") and clear must_change_password
	// so login succeeds without the password-change ceremony.
	hash, _ := bcrypt.GenerateFromPassword([]byte("admin"), bcrypt.MinCost)
	if _, err := db.Exec(
		"UPDATE users SET password_hash = ?, must_change_password = 0 WHERE username = ?",
		string(hash), "admin",
	); err != nil {
		t.Fatalf("update test admin: %v", err)
	}

	// Create default config
	db.Exec(`INSERT INTO config (id, data) VALUES (1, '{"dashboards":[],"theme":{"mode":"dark"}}')`)
	if storedConfig != "" {
		if _, err := db.Exec(`INSERT OR REPLACE INTO config (id, data) VALUES (1, ?)`, storedConfig); err != nil {
			t.Fatalf("seed stored config: %v", err)
		}
	}

	migration, err := configdoc.MigrateOnStartup(db)
	if err != nil {
		t.Fatalf("configdoc.MigrateOnStartup: %v", err)
	}
	if override != nil {
		migration = *override
	}

	cfg := &config.Config{
		DataDir: dataDir,
	}
	if tweak != nil {
		tweak(cfg)
	}

	settingsSvc := testLiveSettings(t, storeDB, settingsRows)

	authService := auth.NewService(db)
	discoveryStore := discovery.NewStore(db)
	discoveryOrch := discovery.NewOrchestrator(discoveryStore, testScanSink(t, settingsSvc), settingsSvc)
	discoveryOrch.LookUpGatewayWith(discovery.NoGateway) // a test scan never contacts the real router
	r, router := NewRouter(db, authService, cfg, settingsSvc, time.Now(), discoveryStore, discoveryOrch, migration)

	return r, router, db
}

// loginTestUser logs in the default test user and returns just the session token.
// Use loginTestUserWithCSRF if you also need the CSRF token (for mutations).
func loginTestUser(t *testing.T, router http.Handler) string {
	t.Helper()
	token, _ := loginTestUserWithCSRF(t, router)
	return token
}

// loginTestUserWithCSRF logs in and returns the (session token, CSRF token).
// Both must be sent on protected mutation requests.
func loginTestUserWithCSRF(t *testing.T, router http.Handler) (string, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "admin"})
	req := httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("login failed with status %d: %s", w.Code, w.Body.String())
	}

	// The session id is only in the HttpOnly cookie, never the body.
	var sessionID, csrfToken string
	for _, c := range w.Result().Cookies() {
		switch c.Name {
		case "hops_csrf":
			csrfToken = c.Value
		case "hops_session":
			sessionID = c.Value
		}
	}

	return sessionID, csrfToken
}

// authedRequest creates an authenticated, CSRF-protected request for tests.
// For mutation methods (POST/PUT/DELETE/PATCH), it adds both the Authorization
// header and X-CSRF-Token header.
func authedRequest(method, path string, body io.Reader, sessionToken, csrfToken string) *http.Request {
	req := httptest.NewRequest(method, path, body)
	req.Header.Set("Authorization", "Bearer "+sessionToken)
	if method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions {
		req.Header.Set("X-CSRF-Token", csrfToken)
		// Also send the cookie so the CSRF middleware can compare against it
		req.AddCookie(&http.Cookie{Name: "hops_csrf", Value: csrfToken})
	}
	return req
}

func TestHealthEndpoint(t *testing.T) {
	router, _ := setupTestRouter(t)

	req := httptest.NewRequest("GET", "/api/health", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	// A boot id: the same while this start runs, different for the next start.
	var body map[string]any
	json.Unmarshal(w.Body.Bytes(), &body)
	id, _ := body["bootId"].(string)
	if len(id) != 16 {
		t.Fatalf("bootId %q", body["bootId"])
	}
	w2 := httptest.NewRecorder()
	router.ServeHTTP(w2, httptest.NewRequest("GET", "/api/health", nil))
	var again map[string]any
	json.Unmarshal(w2.Body.Bytes(), &again)
	if again["bootId"] != id {
		t.Errorf("bootId changed within one start: %v then %v", id, again["bootId"])
	}
	other, _ := setupTestRouter(t)
	w3 := httptest.NewRecorder()
	other.ServeHTTP(w3, httptest.NewRequest("GET", "/api/health", nil))
	var next map[string]any
	json.Unmarshal(w3.Body.Bytes(), &next)
	if next["bootId"] == id {
		t.Errorf("a new start kept the boot id %v", id)
	}
}

func TestVersionEndpoint(t *testing.T) {
	router, _ := setupTestRouter(t)

	req := httptest.NewRequest("GET", "/api/version", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var resp map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &resp)
	if _, ok := resp["version"]; !ok {
		t.Fatal("expected version field in response")
	}
}

func TestGetConfig(t *testing.T) {
	router, _ := setupTestRouter(t)

	req := httptest.NewRequest("GET", "/api/config", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

func TestLoginSuccess(t *testing.T) {
	router, _ := setupTestRouter(t)

	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "admin"})
	req := httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var resp map[string]any
	json.Unmarshal(w.Body.Bytes(), &resp)
	if _, leaked := resp["sessionId"]; leaked {
		t.Fatal("the session id must not be in the response body (it is HttpOnly-cookie only)")
	}
	if _, ok := resp["mustChangePassword"]; !ok {
		t.Fatal("expected mustChangePassword in response")
	}
}

func TestLoginSetsCookie(t *testing.T) {
	router, _ := setupTestRouter(t)

	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "admin"})
	req := httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	cookies := w.Result().Cookies()
	var sessionCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == "hops_session" {
			sessionCookie = c
			break
		}
	}
	if sessionCookie == nil {
		t.Fatal("expected hops_session cookie to be set")
	}
	if !sessionCookie.HttpOnly {
		t.Fatal("expected cookie to be HttpOnly")
	}
	if sessionCookie.Value == "" {
		t.Fatal("expected cookie to have a value")
	}
}

func TestProtectedRouteWithCookie(t *testing.T) {
	router, _ := setupTestRouter(t)

	// Login and get cookies (session + csrf)
	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "admin"})
	loginReq := httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(body))
	loginReq.Header.Set("Content-Type", "application/json")
	loginW := httptest.NewRecorder()
	router.ServeHTTP(loginW, loginReq)

	cookies := loginW.Result().Cookies()
	var csrfToken string
	for _, c := range cookies {
		if c.Name == "hops_csrf" {
			csrfToken = c.Value
		}
	}

	// Use cookie + CSRF header to access protected route
	req := httptest.NewRequest("POST", "/api/auth/logout", nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	req.Header.Set("X-CSRF-Token", csrfToken)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 with cookie auth, got %d", w.Code)
	}
}

func TestAuthCheckAuthenticated(t *testing.T) {
	router, _ := setupTestRouter(t)

	// Login and get cookie
	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "admin"})
	loginReq := httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(body))
	loginReq.Header.Set("Content-Type", "application/json")
	loginW := httptest.NewRecorder()
	router.ServeHTTP(loginW, loginReq)

	cookies := loginW.Result().Cookies()

	// Check auth with cookie
	req := httptest.NewRequest("GET", "/api/auth/check", nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var resp map[string]bool
	json.Unmarshal(w.Body.Bytes(), &resp)
	if !resp["authenticated"] {
		t.Fatal("expected authenticated: true")
	}
}

func TestAuthCheckUnauthenticated(t *testing.T) {
	router, _ := setupTestRouter(t)

	req := httptest.NewRequest("GET", "/api/auth/check", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var resp map[string]bool
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["authenticated"] {
		t.Fatal("expected authenticated: false")
	}
}

func TestLogoutClearsCookie(t *testing.T) {
	router, _ := setupTestRouter(t)

	// Login and get cookies (session + csrf)
	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "admin"})
	loginReq := httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(body))
	loginReq.Header.Set("Content-Type", "application/json")
	loginW := httptest.NewRecorder()
	router.ServeHTTP(loginW, loginReq)

	cookies := loginW.Result().Cookies()
	var csrfToken string
	for _, c := range cookies {
		if c.Name == "hops_csrf" {
			csrfToken = c.Value
		}
	}

	// Logout with cookie + CSRF header
	req := httptest.NewRequest("POST", "/api/auth/logout", nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	req.Header.Set("X-CSRF-Token", csrfToken)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	// Check that the response clears the cookie
	logoutCookies := w.Result().Cookies()
	var cleared bool
	for _, c := range logoutCookies {
		if c.Name == "hops_session" && c.MaxAge < 0 {
			cleared = true
			break
		}
	}
	if !cleared {
		t.Fatal("expected logout to clear hops_session cookie")
	}
}

func TestLoginWrongPassword(t *testing.T) {
	router, _ := setupTestRouter(t)

	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "wrong"})
	req := httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}

func TestProtectedRouteWithoutAuth(t *testing.T) {
	router, _ := setupTestRouter(t)

	req := httptest.NewRequest("POST", "/api/auth/logout", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}

func TestProtectedRouteWithAuth(t *testing.T) {
	router, _ := setupTestRouter(t)

	token, csrf := loginTestUserWithCSRF(t, router)

	req := authedRequest("POST", "/api/auth/logout", nil, token, csrf)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

func TestLoginRateLimit(t *testing.T) {
	router, _ := setupTestRouter(t)

	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "wrong"})

	// Exhaust rate limit (20 attempts)
	for i := 0; i < 20; i++ {
		req := httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
	}

	// 21st attempt should be rate limited
	req := httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d", w.Code)
	}
}

// Only failed sign-ins count toward the limit: many good sign-ins from one
// device never lock it out, and the failures still do.
func TestLoginRateLimitCountsOnlyFailures(t *testing.T) {
	router, _ := setupTestRouter(t)
	login := func(password string) int {
		body, _ := json.Marshal(map[string]string{"username": "admin", "password": password})
		req := httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w.Code
	}
	for i := 0; i < 30; i++ {
		if code := login("admin"); code != http.StatusOK {
			t.Fatalf("good sign-in %d: got %d, want 200 (successful sign-ins must not count)", i+1, code)
		}
	}
	for i := 0; i < 19; i++ {
		if code := login("wrong"); code != http.StatusUnauthorized {
			t.Fatalf("failed sign-in %d: got %d, want 401", i+1, code)
		}
	}
	// 19 failures: one place left, and a good sign-in in between gives its place back.
	if code := login("admin"); code != http.StatusOK {
		t.Fatalf("good sign-in after 19 failures: got %d, want 200", code)
	}
	if code := login("wrong"); code != http.StatusUnauthorized {
		t.Fatalf("20th failure: got %d, want 401", code)
	}
	if code := login("admin"); code != http.StatusTooManyRequests {
		t.Fatalf("after 20 failures: got %d, want 429", code)
	}
}

// --- Config Export/Reset Tests ---

func TestExportConfig(t *testing.T) {
	router, _ := setupTestRouter(t)
	token := loginTestUser(t, router)

	req := httptest.NewRequest("GET", "/api/config/export", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// Export should return valid JSON
	var result map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("export response is not valid JSON: %v", err)
	}
	// Named by the one namer, dated in the HOPS time zone (owner 2026-12-05), as the browser names it.
	want := `attachment; filename="hops-config-` + time.Now().In(hopstime.Zone()).Format("2006-01-02") + `.json"`
	if cd := w.Header().Get("Content-Disposition"); cd != want {
		t.Fatalf("Content-Disposition %q, want %q", cd, want)
	}
	for scope, name := range map[string]string{"?scope=dashboards": "hops-all-dashboards-", "?scope=dashboards&format=yaml": "hops-all-dashboards-"} {
		req := httptest.NewRequest("GET", "/api/config/export"+scope, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if cd := w.Header().Get("Content-Disposition"); w.Code != http.StatusOK || !strings.HasPrefix(cd, `attachment; filename="`+name+time.Now().In(hopstime.Zone()).Format("2006-01-02")) {
			t.Fatalf("%s: %d %q", scope, w.Code, cd)
		}
	}
}

func TestExportConfigRequiresAuth(t *testing.T) {
	router, _ := setupTestRouter(t)

	req := httptest.NewRequest("GET", "/api/config/export", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}

func TestResetConfig(t *testing.T) {
	router, _ := setupTestRouter(t)
	token, csrf := loginTestUserWithCSRF(t, router)

	req := authedRequest("POST", "/api/config/reset", nil, token, csrf)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestResetConfigRequiresAuth(t *testing.T) {
	router, _ := setupTestRouter(t)

	req := httptest.NewRequest("POST", "/api/config/reset", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}

// --- Change Password Tests ---

func TestChangePassword(t *testing.T) {
	router, _ := setupTestRouter(t)
	token, csrf := loginTestUserWithCSRF(t, router)

	body, _ := json.Marshal(map[string]string{
		"oldPassword": "admin",
		"newPassword": "newpassword123",
	})
	req := authedRequest("POST", "/api/auth/change-password", bytes.NewReader(body), token, csrf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// Verify new password works
	loginBody, _ := json.Marshal(map[string]string{"username": "admin", "password": "newpassword123"})
	loginReq := httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(loginBody))
	loginReq.Header.Set("Content-Type", "application/json")
	loginW := httptest.NewRecorder()
	router.ServeHTTP(loginW, loginReq)

	if loginW.Code != http.StatusOK {
		t.Fatalf("login with new password failed: expected 200, got %d", loginW.Code)
	}
}

func TestChangePasswordWrongOld(t *testing.T) {
	router, _ := setupTestRouter(t)
	token, csrf := loginTestUserWithCSRF(t, router)

	body, _ := json.Marshal(map[string]string{
		"oldPassword": "wrongpassword",
		"newPassword": "newpassword123",
	})
	req := authedRequest("POST", "/api/auth/change-password", bytes.NewReader(body), token, csrf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for wrong old password, got %d", w.Code)
	}
}

func TestLoginReturnsMustChangePasswordFlag(t *testing.T) {
	router, db := setupTestRouter(t)

	// Mark user as needing password change
	db.Exec("UPDATE users SET must_change_password = 1 WHERE id = 1")

	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "admin"})
	req := httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var resp map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["mustChangePassword"] != true {
		t.Errorf("expected mustChangePassword: true, got %v", resp["mustChangePassword"])
	}
}

func TestAuthCheckReturnsMustChangePasswordFlag(t *testing.T) {
	router, db := setupTestRouter(t)
	token := loginTestUser(t, router)

	// Mark user as needing password change after login
	db.Exec("UPDATE users SET must_change_password = 1 WHERE id = 1")

	req := httptest.NewRequest("GET", "/api/auth/check", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var resp map[string]bool
	json.Unmarshal(w.Body.Bytes(), &resp)
	if !resp["authenticated"] {
		t.Fatal("expected authenticated: true")
	}
	if !resp["mustChangePassword"] {
		t.Fatal("expected mustChangePassword: true")
	}
}

func TestChangePasswordClearsMustChangeFlag(t *testing.T) {
	router, db := setupTestRouter(t)

	// Set must_change_password before login
	db.Exec("UPDATE users SET must_change_password = 1 WHERE id = 1")

	token, csrf := loginTestUserWithCSRF(t, router)

	body, _ := json.Marshal(map[string]string{
		"oldPassword": "admin",
		"newPassword": "newpassword123",
	})
	req := authedRequest("POST", "/api/auth/change-password", bytes.NewReader(body), token, csrf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// Verify flag is cleared
	var mustChange int
	db.QueryRow("SELECT must_change_password FROM users WHERE id = 1").Scan(&mustChange)
	if mustChange != 0 {
		t.Errorf("expected must_change_password=0 after change, got %d", mustChange)
	}
}

func TestChangePasswordRequiresAuth(t *testing.T) {
	router, _ := setupTestRouter(t)

	body, _ := json.Marshal(map[string]string{
		"oldPassword": "admin",
		"newPassword": "newpassword123",
	})
	req := httptest.NewRequest("POST", "/api/auth/change-password", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}

// --- Icon Category CRUD Tests ---

func TestCreateAndGetIconCategory(t *testing.T) {
	router, _ := setupTestRouter(t)
	token, csrf := loginTestUserWithCSRF(t, router)

	// Create category
	body, _ := json.Marshal(map[string]interface{}{
		"id":    "test-cat",
		"name":  "Test Category",
		"icon":  "mdi:test-tube",
		"order": 0,
	})
	req := authedRequest("POST", "/api/icon-categories", bytes.NewReader(body), token, csrf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("create category: expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// List categories
	// Admin-only since Task 93 (an icon's name can be a tile's).
	req = authedRequest("GET", "/api/icon-categories", nil, token, csrf)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("list categories: expected 200, got %d", w.Code)
	}

	var categories []map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &categories)
	if len(categories) == 0 {
		t.Fatal("expected at least one category")
	}
}

func TestDeleteIconCategory(t *testing.T) {
	router, db := setupTestRouter(t)
	token, csrf := loginTestUserWithCSRF(t, router)

	// Insert a category directly
	db.Exec("INSERT INTO icon_categories (id, name, icon, order_num, is_preset) VALUES (?, ?, ?, ?, ?)",
		"del-cat", "Delete Me", "mdi:trash", 0, false)

	req := authedRequest("DELETE", "/api/icon-categories/del-cat", nil, token, csrf)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("delete category: expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// Verify deleted
	var count int
	db.QueryRow("SELECT COUNT(*) FROM icon_categories WHERE id = 'del-cat'").Scan(&count)
	if count != 0 {
		t.Fatal("category was not deleted")
	}
}

func TestDeleteIconCategoryRequiresAuth(t *testing.T) {
	router, db := setupTestRouter(t)
	db.Exec("INSERT INTO icon_categories (id, name, icon, order_num, is_preset) VALUES (?, ?, ?, ?, ?)",
		"auth-cat", "Auth Test", "mdi:lock", 0, false)

	req := httptest.NewRequest("DELETE", "/api/icon-categories/auth-cat", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}

// --- Icon CRUD Tests ---

func TestListIcons(t *testing.T) {
	router, db := setupTestRouter(t)
	token, csrf := loginTestUserWithCSRF(t, router)

	// Create category first
	db.Exec("INSERT INTO icon_categories (id, name, icon, order_num) VALUES (?, ?, ?, ?)",
		"icons-cat", "Icons", "mdi:icon", 0)

	// An icon in the library (added by upload, from an address or from
	// what Discovery found; the old JSON create address is gone).
	if _, err := db.Exec("INSERT INTO icons (id, name, icon, category_id, is_preset) VALUES (?, ?, ?, ?, 0)",
		"test-icon", "Test Icon", "mdi:test", "icons-cat"); err != nil {
		t.Fatal(err)
	}

	// List icons
	// Admin-only since Task 93 (an icon's name can be a tile's).
	req := authedRequest("GET", "/api/icons", nil, token, csrf)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("list icons: expected 200, got %d", w.Code)
	}

	var icons []map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &icons); err != nil {
		t.Fatalf("list icons: %v", err)
	}
	found := false
	for _, ic := range icons {
		found = found || ic["id"] == "test-icon"
	}
	if !found {
		t.Fatalf("test-icon is not in the list of %d icons", len(icons))
	}
}

func TestDeleteIcon(t *testing.T) {
	router, db := setupTestRouter(t)
	token, csrf := loginTestUserWithCSRF(t, router)

	db.Exec("INSERT INTO icon_categories (id, name, icon, order_num) VALUES (?, ?, ?, ?)",
		"del-icon-cat", "Cat", "mdi:cat", 0)
	db.Exec("INSERT INTO icons (id, name, icon, category_id) VALUES (?, ?, ?, ?)",
		"del-icon", "Delete Me", "mdi:trash", "del-icon-cat")

	req := authedRequest("DELETE", "/api/icons/del-icon", nil, token, csrf)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("delete icon: expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var count int
	db.QueryRow("SELECT COUNT(*) FROM icons WHERE id = 'del-icon'").Scan(&count)
	if count != 0 {
		t.Fatal("icon was not deleted")
	}
}

func TestDeleteIconRequiresAuth(t *testing.T) {
	router, db := setupTestRouter(t)
	db.Exec("INSERT INTO icon_categories (id, name, icon, order_num) VALUES (?, ?, ?, ?)",
		"auth-icon-cat", "Cat", "mdi:cat", 0)
	db.Exec("INSERT INTO icons (id, name, icon, category_id) VALUES (?, ?, ?, ?)",
		"auth-icon", "Auth Test", "mdi:lock", "auth-icon-cat")

	req := httptest.NewRequest("DELETE", "/api/icons/auth-icon", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}

// --- Foreign Key Cascade Tests ---

// Deleting a category never deletes its icons (Settings › Icons): without a
// destination for them it is refused with 409 and both icons stay.
func TestCategoryDeleteNeverCascadesIcons(t *testing.T) {
	router, db := setupTestRouter(t)
	token, csrf := loginTestUserWithCSRF(t, router)

	db.Exec("INSERT INTO icon_categories (id, name, icon, order_num) VALUES (?, ?, ?, ?)",
		"cascade-cat", "Cascade", "mdi:cascade", 0)
	db.Exec("INSERT INTO icons (id, name, icon, category_id) VALUES (?, ?, ?, ?)",
		"cascade-icon-1", "Icon 1", "mdi:one", "cascade-cat")
	db.Exec("INSERT INTO icons (id, name, icon, category_id) VALUES (?, ?, ?, ?)",
		"cascade-icon-2", "Icon 2", "mdi:two", "cascade-cat")

	req := authedRequest("DELETE", "/api/icon-categories/cascade-cat", nil, token, csrf)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusConflict {
		t.Fatalf("delete non-empty category: expected 409, got %d", w.Code)
	}
	var count int
	db.QueryRow("SELECT COUNT(*) FROM icons WHERE category_id = 'cascade-cat'").Scan(&count)
	if count != 2 {
		t.Fatalf("expected both icons kept, %d remain", count)
	}
}

// --- Icon Matching Tests ---

func TestMatchIconInMemoryExact(t *testing.T) {
	icons := []iconRecord{
		{Name: "proxmox", ID: "proxmox", Normalized: "proxmox", Icon: "mdi:proxmox", HasImage: false},
		{Name: "google", ID: "google", Normalized: "google", Icon: "mdi:google", ImageURL: "/icons/google.svg", HasImage: true},
	}

	m, found := matchIconInMemory("Google", icons)
	if !found {
		t.Fatal("expected to find match for 'Google'")
	}
	if m.ImageURL != "/icons/google.svg" {
		t.Fatalf("expected image_url match, got icon=%q imageURL=%q", m.Icon, m.ImageURL)
	}
}

func TestMatchIconInMemoryNormalized(t *testing.T) {
	icons := []iconRecord{
		{Name: "home assistant", ID: "home-assistant", Normalized: "homeassistant", Icon: "mdi:home-assistant", HasImage: true, ImageURL: "/icons/ha.svg"},
	}

	m, found := matchIconInMemory("HomeAssistant", icons)
	if !found {
		t.Fatal("expected to find match for 'HomeAssistant'")
	}
	if m.ImageURL != "/icons/ha.svg" {
		t.Fatalf("expected normalized match, got %+v", m)
	}
}

func TestMatchIconInMemoryBrandAlias(t *testing.T) {
	icons := []iconRecord{
		{Name: "home-assistant", ID: "home-assistant", Normalized: "homeassistant", Icon: "mdi:home-assistant", HasImage: true, ImageURL: "/icons/ha.svg"},
	}

	// "hass" is an alias for "home-assistant"
	m, found := matchIconInMemory("hass", icons)
	if !found {
		t.Fatal("expected to find match for alias 'hass'")
	}
	if m.ImageURL != "/icons/ha.svg" {
		t.Fatalf("expected alias match, got %+v", m)
	}
}

func TestMatchIconInMemoryNoMatch(t *testing.T) {
	icons := []iconRecord{
		{Name: "proxmox", ID: "proxmox", Normalized: "proxmox", Icon: "mdi:proxmox"},
	}

	_, found := matchIconInMemory("nonexistent-service-xyz", icons)
	if found {
		t.Fatal("expected no match for unknown service")
	}
}

func TestMatchIconInMemoryEmpty(t *testing.T) {
	_, found := matchIconInMemory("", nil)
	if found {
		t.Fatal("expected no match for empty name")
	}
}

func TestMatchIconInMemoryPrefersImage(t *testing.T) {
	icons := []iconRecord{
		{Name: "nginx", ID: "nginx", Normalized: "nginx", Icon: "mdi:nginx", HasImage: false},
		{Name: "nginx", ID: "nginx-svg", Normalized: "nginx", Icon: "", ImageURL: "/icons/nginx.svg", HasImage: true},
	}

	m, found := matchIconInMemory("nginx", icons)
	if !found {
		t.Fatal("expected to find match")
	}
	if m.ImageURL != "/icons/nginx.svg" {
		t.Fatalf("expected image match to be preferred, got %+v", m)
	}
}

// --- Rate Limiter Cleanup Test ---

func TestRateLimiterCleanup(t *testing.T) {
	rl := NewRateLimiter(5, 50*time.Millisecond)
	defer rl.Stop()

	// Add some attempts
	rl.Allow("192.168.1.1")
	rl.Allow("192.168.1.2")

	// Wait for entries to expire
	time.Sleep(100 * time.Millisecond)

	// Run cleanup
	rl.cleanup()

	rl.mu.Lock()
	count := len(rl.attempts)
	rl.mu.Unlock()

	if count != 0 {
		t.Fatalf("expected cleanup to remove expired entries, got %d remaining", count)
	}
}

// --- Method Not Allowed Tests ---

// The dashboard write routes (which replaced the whole-config PUT) are
// protected.
func TestDashboardWritesRequireAuth(t *testing.T) {
	router, _ := setupTestRouter(t)

	for _, tc := range []struct{ method, path, body string }{
		{"POST", "/api/dashboards", `{"name":"x","path":"/x"}`},
		{"PUT", "/api/dashboards/order", `{"order":[]}`},
		{"PUT", "/api/dashboards/d1", `{"schema":3,"dashboard":{"id":"d1"},"revision":1}`},
		{"DELETE", "/api/dashboards/d1?revision=1", ``},
		{"POST", "/api/dashboards/transfer", `{}`},
	} {
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewReader([]byte(tc.body)))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s: expected 401, got %d", tc.method, tc.path, w.Code)
		}
	}
}

// --- CSRF Protection Tests ---

func TestLoginIssuesCSRFCookie(t *testing.T) {
	router, _ := setupTestRouter(t)

	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "admin"})
	req := httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	var csrfCookie *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == "hops_csrf" {
			csrfCookie = c
			break
		}
	}

	if csrfCookie == nil {
		t.Fatal("expected hops_csrf cookie to be set on login")
	}
	if csrfCookie.Value == "" {
		t.Fatal("expected hops_csrf cookie to have a value")
	}
	if csrfCookie.HttpOnly {
		t.Fatal("hops_csrf cookie must NOT be HttpOnly (JS needs to read it)")
	}
	if csrfCookie.SameSite != http.SameSiteStrictMode {
		t.Errorf("expected SameSite=Strict, got %v", csrfCookie.SameSite)
	}
	if len(csrfCookie.Value) < 32 {
		t.Errorf("expected token length >= 32 chars, got %d", len(csrfCookie.Value))
	}
}

func TestProtectedMutationWithoutCSRFFails(t *testing.T) {
	router, _ := setupTestRouter(t)
	token := loginTestUser(t, router)

	// Try to logout without sending CSRF token
	req := httptest.NewRequest("POST", "/api/auth/logout", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without CSRF token, got %d", w.Code)
	}
}

func TestProtectedMutationWithMismatchedCSRFFails(t *testing.T) {
	router, _ := setupTestRouter(t)
	token, csrf := loginTestUserWithCSRF(t, router)

	req := httptest.NewRequest("POST", "/api/auth/logout", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	// Cookie has the real token, header has a different one
	req.AddCookie(&http.Cookie{Name: "hops_csrf", Value: csrf})
	req.Header.Set("X-CSRF-Token", "this-is-not-the-right-token")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for mismatched CSRF, got %d", w.Code)
	}
}

func TestProtectedMutationWithMissingCookieFails(t *testing.T) {
	router, _ := setupTestRouter(t)
	token, csrf := loginTestUserWithCSRF(t, router)

	// Send header but no cookie
	req := httptest.NewRequest("POST", "/api/auth/logout", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-CSRF-Token", csrf)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 with missing CSRF cookie, got %d", w.Code)
	}
}

func TestGETRequestSkipsCSRFCheck(t *testing.T) {
	router, _ := setupTestRouter(t)
	token := loginTestUser(t, router)

	// GET requests should NOT require a CSRF token
	req := httptest.NewRequest("GET", "/api/auth/check", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected GET to bypass CSRF check, got %d", w.Code)
	}
}

func TestLogoutClearsCSRFCookie(t *testing.T) {
	router, _ := setupTestRouter(t)
	token, csrf := loginTestUserWithCSRF(t, router)

	req := authedRequest("POST", "/api/auth/logout", nil, token, csrf)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	var csrfCleared bool
	for _, c := range w.Result().Cookies() {
		if c.Name == "hops_csrf" && c.MaxAge < 0 {
			csrfCleared = true
			break
		}
	}
	if !csrfCleared {
		t.Fatal("expected logout to clear hops_csrf cookie")
	}
}

func TestAuthCheckIssuesCSRFIfMissing(t *testing.T) {
	router, _ := setupTestRouter(t)

	// Login to establish a session
	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "admin"})
	loginReq := httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(body))
	loginReq.Header.Set("Content-Type", "application/json")
	loginW := httptest.NewRecorder()
	router.ServeHTTP(loginW, loginReq)

	// Find the session cookie
	var sessionCookie *http.Cookie
	for _, c := range loginW.Result().Cookies() {
		if c.Name == "hops_session" {
			sessionCookie = c
			break
		}
	}
	if sessionCookie == nil {
		t.Fatal("login did not set session cookie")
	}

	// Call auth-check with ONLY the session cookie (no CSRF cookie)
	req := httptest.NewRequest("GET", "/api/auth/check", nil)
	req.AddCookie(sessionCookie)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	// Auth-check should have issued a fresh CSRF cookie
	var csrfCookie *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == "hops_csrf" {
			csrfCookie = c
			break
		}
	}
	if csrfCookie == nil {
		t.Fatal("expected auth-check to issue CSRF cookie when missing")
	}
	if csrfCookie.Value == "" {
		t.Fatal("expected CSRF cookie to have a value")
	}
}

func TestAllMutationMethodsRequireCSRF(t *testing.T) {
	router, db := setupTestRouter(t)
	token := loginTestUser(t, router)

	// Seed an icon to test PUT/DELETE
	db.Exec("INSERT INTO icon_categories (id, name, icon, order_num) VALUES (?, ?, ?, ?)",
		"csrf-cat", "Cat", "mdi:cat", 0)
	db.Exec("INSERT INTO icons (id, name, icon, category_id) VALUES (?, ?, ?, ?)",
		"csrf-icon", "Test", "mdi:test", "csrf-cat")

	tests := []struct {
		method string
		path   string
		body   io.Reader
	}{
		{"POST", "/api/auth/logout", nil},
		{"POST", "/api/config/reset", nil},
		{"POST", "/api/dashboards", bytes.NewReader([]byte(`{"name":"x","path":"/x"}`))},
		{"PUT", "/api/dashboards/order", bytes.NewReader([]byte(`{"order":[]}`))},
		{"PUT", "/api/dashboards/d1", bytes.NewReader([]byte(`{"schema":3,"dashboard":{"id":"d1"},"revision":1}`))},
		{"PUT", "/api/icons/csrf-icon", bytes.NewReader([]byte(`{"name":"x"}`))},
		{"DELETE", "/api/icons/csrf-icon", nil},
	}

	for _, tt := range tests {
		req := httptest.NewRequest(tt.method, tt.path, tt.body)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusForbidden {
			t.Errorf("%s %s: expected 403 without CSRF, got %d", tt.method, tt.path, w.Code)
		}
	}
}

func TestMethodNotAllowed(t *testing.T) {
	router, _ := setupTestRouter(t)

	tests := []struct {
		method string
		path   string
	}{
		{"DELETE", "/api/health"},
		{"POST", "/api/version"},
		{"DELETE", "/api/config"},
		{"PUT", "/api/config"}, // no whole-config write
		{"POST", "/api/config"},
	}

	for _, tt := range tests {
		req := httptest.NewRequest(tt.method, tt.path, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s %s: expected 405, got %d", tt.method, tt.path, w.Code)
		}
	}
}

// testOrchestrator is a discovery orchestrator whose scans never contact the
// real router (Task 116: no gateway found).
func testOrchestrator(t *testing.T, store *discovery.Store, svc settings.Reader) *discovery.Orchestrator {
	o := discovery.NewOrchestrator(store, testScanSink(t, svc), svc)
	o.LookUpGatewayWith(discovery.NoGateway)
	return o
}

// testLiveSettings is the settings service a test's HOPS runs on: on storeDB (the new tables a test upgraded
// to), or with none on a new, empty store database of its own (every setting at its default). Each of rows is
// then saved as the Settings page saves it (the trusted proxies as their JSON list, as the old table held
// them, so the many tests that seed them read the same). A value the service refuses fails the test: a value
// HOPS can't use is seeded as "raw:<column>" (rawSetting), which writes it straight into the row.
func testLiveSettings(t *testing.T, storeDB *sql.DB, rows map[string]string) *store.LiveSettings {
	t.Helper()
	ctx := context.Background()
	if storeDB == nil {
		var err error
		// In memory, one connection (a test's name can hold characters a file address can't).
		storeDB, err = sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
		if err != nil {
			t.Fatal(err)
		}
		storeDB.SetMaxOpenConns(1)
		t.Cleanup(func() { storeDB.Close() })
		if err := store.Create(ctx, storeDB); err != nil {
			t.Fatalf("store.Create: %v", err)
		}
	}
	for k, v := range rows {
		var err error
		if col, raw := strings.CutPrefix(k, rawSettingPrefix); raw {
			rawSetting(t, storeDB, col, v)
			continue
		}
		if k == settings.KeyProxyTrustedCIDRs {
			var list []string
			if jerr := json.Unmarshal([]byte(v), &list); jerr != nil {
				t.Fatalf("seed %s: %q isn't a JSON list: %v", k, v, jerr)
			}
			err = store.SetTrustedProxies(ctx, storeDB, list)
		} else {
			err = store.SetSetting(ctx, storeDB, k, v)
		}
		if err != nil {
			t.Fatalf("seed setting %s=%q: %v", k, v, err)
		}
	}
	svc, err := store.OpenSettings(ctx, storeDB)
	if err != nil {
		t.Fatalf("store.OpenSettings: %v", err)
	}
	liveStoreDBs.Store(svc, storeDB)
	return svc
}

// testScanSink is where a test's scans write what they find: the latest-scan tables of the store database
// svc's settings are in (testLiveSettings), or of a new, empty one.
func testScanSink(t *testing.T, svc settings.Reader) store.ScanSink {
	t.Helper()
	if db, ok := liveStoreDBs.Load(svc); ok {
		return store.ScanSink{DB: db.(*sql.DB)}
	}
	return store.ScanSink{DB: testLiveSettingsDB(t)}
}

// testLiveSettingsDB is a new, empty store database.
func testLiveSettingsDB(t *testing.T) *sql.DB {
	t.Helper()
	db, ok := liveStoreDBs.Load(testLiveSettings(t, nil, nil))
	if !ok {
		t.Fatal("testLiveSettings kept no database")
	}
	return db.(*sql.DB)
}

// liveStoreDBs: each test settings service's database, for a test that writes the settings row itself.
var liveStoreDBs sync.Map

// settingsDBOf is the store database r's settings are in.
func settingsDBOf(t *testing.T, r *Router) *sql.DB {
	t.Helper()
	db, ok := liveStoreDBs.Load(r.settings)
	if !ok {
		t.Fatal("this router's settings weren't made by testLiveSettings")
	}
	return db.(*sql.DB)
}

// setSetting saves one setting as the Settings page does.
func setSetting(t *testing.T, r *Router, key, value string) {
	t.Helper()
	if _, err := r.settings.Set(context.Background(), key, value); err != nil {
		t.Fatalf("set %s=%q: %v", key, value, err)
	}
}

// rawSettingPrefix marks a seeded row written straight into the settings row's column (or, as
// "raw:trusted_proxies", into that list), past the service's check and the database's own rules: a saved value
// this HOPS can't use (one another release wrote, or another program).
const rawSettingPrefix = "raw:"

func rawSetting(t *testing.T, storeDB *sql.DB, col, value string) {
	t.Helper()
	exec := func(q string, args ...any) {
		if _, err := storeDB.Exec(q, args...); err != nil {
			t.Fatalf("raw setting %s=%q: %s: %v", col, value, q, err)
		}
	}
	exec(`PRAGMA ignore_check_constraints = ON`) // one connection (testLiveSettings), so it holds for the write
	defer exec(`PRAGMA ignore_check_constraints = OFF`)
	if col == "trusted_proxies" {
		exec(`INSERT INTO trusted_proxies (cidr) VALUES (?)`, value)
		return
	}
	var arg any = value
	if n, err := strconv.Atoi(value); err == nil {
		arg = n
	}
	exec(`UPDATE settings SET `+col+` = ? WHERE id = 1`, arg)
}
