package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

)

// The CSRF token is bound to its session (HMAC of the session id
// under a per-install key kept in the database).

// A token from session A, sent as both cookie and header, is refused with
// session B's cookie; B's own token works.
func TestCSRF_TokenFromAnotherSessionRefused(t *testing.T) {
	h, _ := setupTestRouter(t)
	_, csrfA := loginTestUserWithCSRF(t, h)
	sB, csrfB := loginTestUserWithCSRF(t, h)
	if csrfA == csrfB {
		t.Fatal("two sessions were given the same CSRF token")
	}
	if w := postJSON(h, "/api/auth/logout", nil, sB, csrfA); w.Code != http.StatusForbidden {
		t.Fatalf("A's token with B's session: %d %s, want 403", w.Code, w.Body.String())
	}
	if !sessionWorks(t, h, sB) {
		t.Fatal("refused request ended B's session")
	}
	// A planted cookie+header pair the attacker chose (cookie tossing) is refused too.
	if w := postJSON(h, "/api/auth/logout", nil, sB, "attacker-chosen-token"); w.Code != http.StatusForbidden {
		t.Fatalf("planted token: %d, want 403", w.Code)
	}
	if w := postJSON(h, "/api/auth/logout", nil, sB, csrfB); w.Code != http.StatusOK {
		t.Fatalf("B's own token: %d %s, want 200", w.Code, w.Body.String())
	}
}

// Login rotates the token with the session: a token from before login (the
// same browser's earlier session) does not work with the new one.
func TestCSRF_LoginRotatesToken(t *testing.T) {
	h, _ := setupTestRouter(t)
	s1, csrf1 := loginTestUserWithCSRF(t, h)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, loginReq("", nil, &http.Cookie{Name: "hops_session", Value: s1}, &http.Cookie{Name: "hops_csrf", Value: csrf1}))
	if w.Code != http.StatusOK {
		t.Fatalf("login: %d", w.Code)
	}
	s2, c2 := cookieNamed(w, "hops_session"), cookieNamed(w, "hops_csrf")
	if s2 == nil || c2 == nil || c2.Value == csrf1 || s2.Value == s1 {
		t.Fatalf("login must issue a new session and a new CSRF token, got %+v %+v", s2, c2)
	}
	if w := postJSON(h, "/api/auth/logout", nil, s2.Value, csrf1); w.Code != http.StatusForbidden {
		t.Fatalf("old token with new session: %d, want 403", w.Code)
	}
	if w := postJSON(h, "/api/auth/logout", nil, s2.Value, c2.Value); w.Code != http.StatusOK {
		t.Fatalf("new token: %d %s", w.Code, w.Body.String())
	}
}

// The auth check replaces a CSRF cookie that is not this session's (pre-binding
// or planted) with the bound one, so the SPA keeps working after the upgrade.
func TestCSRF_AuthCheckReissuesUnboundCookie(t *testing.T) {
	h, _ := setupTestRouter(t)
	s, csrf := loginTestUserWithCSRF(t, h)
	req := httptest.NewRequest("GET", "/api/auth/check", nil)
	req.AddCookie(&http.Cookie{Name: "hops_session", Value: s})
	req.AddCookie(&http.Cookie{Name: "hops_csrf", Value: "stale-random-token"})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if c := cookieNamed(w, "hops_csrf"); w.Code != 200 || c == nil || c.Value != csrf {
		t.Fatalf("auth check: %d, cookie %+v, want the session's token", w.Code, c)
	}
}

// After a restore the database has no server secrets (backups never hold
// them) and the process has restarted: a new CSRF key is made on first use,
// and sign-in and a CSRF-checked change work.
func TestCSRF_KeyMadeAfreshWhenSecretsAreGone(t *testing.T) {
	h, _ := setupTestRouter(t)
	db := signInDB(t) // the store's (hops.db), where the keys are kept (phase 3.12 b3a)
	if _, err := db.Exec("DELETE FROM server_secrets"); err != nil {
		t.Fatal(err)
	}
	s, csrf := loginTestUserWithCSRF(t, h)
	if csrf == "" {
		t.Fatal("no CSRF token issued")
	}
	var n int
	db.QueryRow("SELECT COUNT(*) FROM server_secrets WHERE name = 'csrf_hmac'").Scan(&n)
	if n != 1 {
		t.Fatalf("csrf_hmac rows = %d, want 1 (made on first use)", n)
	}
	if w := postJSON(h, "/api/auth/logout", nil, s, csrf); w.Code != http.StatusOK {
		t.Fatalf("CSRF-checked request after the key was remade: %d %s", w.Code, w.Body.String())
	}
}

// Phase 3.12 b3a: the sign-in dialog's own "HOPS 3.2 signed everyone out once" line is gone. It was the old
// copy's (once_markers), and the upgrade already says the same on its list of what it changed (store, the
// sessions not carried: "Signing in: the upgrade signed everyone out once, which is why you had to sign in
// again…"). So the signed-out auth check carries no notice, even with the old copy's marker still pending (this
// harness's old copy is an upgraded install's: its marker is armed).
func TestAuthCheckCarriesNoSignInNotice(t *testing.T) {
	h, _ := setupTestRouter(t)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/auth/check", nil))
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusOK || body["authenticated"] != false {
		t.Fatalf("signed-out auth check: %d %v", w.Code, body)
	}
	if n, has := body["signInNotice"]; has {
		t.Fatalf("the signed-out auth check carries a sign-in notice: %q", n)
	}
}

// Phase 3.12 b3a: the CSRF key is kept in the store (hops.db's server_secrets), never in the old copy, and a
// restart (a new HOPS on the same data) keeps it: a page signed in before the restart can still make changes.
func TestCSRF_KeyIsTheStoresAndSurvivesARestart(t *testing.T) {
	h, old := setupTestRouter(t)
	s, csrf := loginTestUserWithCSRF(t, h)
	var n int
	if err := signInDB(t).QueryRow("SELECT COUNT(*) FROM server_secrets WHERE name = 'csrf_hmac' AND length(value) = 32").Scan(&n); err != nil || n != 1 {
		t.Fatalf("the store's csrf_hmac rows = %d (%v), want 1", n, err)
	}
	if err := old.QueryRow("SELECT COUNT(*) FROM server_secrets").Scan(&n); err != nil || n != 0 {
		t.Fatalf("the old copy holds %d keys (%v), want none", n, err)
	}
	again := restartRouter(t, old)
	if w := postJSON(again, "/api/auth/logout", nil, s, csrf); w.Code != http.StatusOK {
		t.Fatalf("a CSRF-checked change after a restart: %d %s", w.Code, w.Body.String())
	}
}
