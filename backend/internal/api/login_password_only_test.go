package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// postPasswordOnly sends a sign-in with just the password, as the sign-in box does.
func postPasswordOnly(router http.Handler, password string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]string{"password": password})
	req := httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

// The sign-in takes only the password and signs in the one admin, whatever its name (an upgrader may have kept
// another name than "admin"; owner, 2026-12-13).
func TestLoginPasswordOnlySignsInTheAdminNotNamedAdmin(t *testing.T) {
	router, _ := setupTestRouter(t)
	if _, err := signInDB(t).Exec("UPDATE admin SET username = 'keeper'"); err != nil {
		t.Fatal(err)
	}
	w := postPasswordOnly(router, "admin")
	if w.Code != http.StatusOK {
		t.Fatalf("the admin's password: %d %s, want 200", w.Code, w.Body.String())
	}
	var session string
	for _, c := range w.Result().Cookies() {
		if c.Name == "hops_session" {
			session = c.Value
		}
	}
	if session == "" || !sessionWorks(t, router, session) {
		t.Fatal("no working sign-in after the admin's password")
	}
}

// A wrong password is refused in words that say nothing about names, and still counts toward the limit on
// tries: 20 wrong passwords, and the 21st try is refused even with the right one.
func TestLoginPasswordOnlyWrongPasswordCountsTowardTheLimit(t *testing.T) {
	router, _ := setupTestRouter(t)
	for i := 0; i < 20; i++ {
		w := postPasswordOnly(router, "wrong")
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("wrong password %d: %d, want 401", i+1, w.Code)
		}
		if msg := strings.ToLower(w.Body.String()); strings.Contains(msg, "user") || strings.Contains(msg, "name") ||
			!strings.Contains(msg, "password is wrong") {
			t.Fatalf("wrong password answer: %s", w.Body.String())
		}
	}
	if w := postPasswordOnly(router, "admin"); w.Code != http.StatusTooManyRequests {
		t.Fatalf("after 20 wrong passwords: %d, want 429", w.Code)
	}
}
