package main

import (
	"context"
	"crypto/tls"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// newFormDB is a database in the new form (the one settings row and the trusted proxies' own table), in a
// file, closed again: the recovery page reads a private copy of the file.
func newFormDB(t *testing.T, change func(db *sql.DB)) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hops.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Create(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	change(db)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// allowed counts how many sign-in tries from one address the recovery page lets through in its minute.
func allowed(o interface{ Allow(string) bool }) int {
	n := 0
	for n < 100 && o.Allow("198.51.100.7") {
		n++
	}
	return n
}

// The recovery page's sign-in on data in the new form uses the saved limit on tries a minute and the saved
// trusted proxies.
func TestSafeModeSignIn_NewFormReadsTheLimitAndTheProxies(t *testing.T) {
	ctx := context.Background()
	path := newFormDB(t, func(db *sql.DB) {
		if err := store.SetSetting(ctx, db, settings.KeyAuthLoginRateLimitPerMin, "3"); err != nil {
			t.Fatal(err)
		}
		if err := store.SetTrustedProxies(ctx, db, []string{"192.0.2.0/24"}); err != nil {
			t.Fatal(err)
		}
	})
	o := safeModeSignIn(path)
	if n := allowed(o.Limiter); n != 3 {
		t.Fatalf("tries allowed a minute: %d, want the saved 3", n)
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "192.0.2.10:4000"
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	if ip := o.ClientIP(req); ip != "203.0.113.9" {
		t.Fatalf("behind the saved trusted proxy the visitor is %q, want 203.0.113.9", ip)
	}
}

// A settings row that can't be read (here: it isn't there) is the default limit with no proxy trusted,
// never a start that fails or a limit of none.
func TestSafeModeSignIn_NewFormWithNoSettingsRowUsesTheDefaults(t *testing.T) {
	path := newFormDB(t, func(db *sql.DB) {
		if err := store.SetTrustedProxies(context.Background(), db, []string{"192.0.2.0/24"}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`DELETE FROM settings`); err != nil {
			t.Fatal(err)
		}
	})
	o := safeModeSignIn(path)
	if n := allowed(o.Limiter); n != signInDefaultLimit {
		t.Fatalf("tries allowed a minute: %d, want the default %d", n, signInDefaultLimit)
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "192.0.2.10:4000"
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	if ip := o.ClientIP(req); ip != "192.0.2.10" {
		t.Fatalf("with the settings unread no proxy is trusted, but the visitor is %q", ip)
	}
}

// Task 5.A4b §0.1: the recovery page's cookies are Secure by HOPS's own rule (api.SecureBehind, the main app's):
// over plain HTTP no, over TLS yes, and when a saved trusted proxy says X-Forwarded-Proto: https yes; the same
// header from an address that isn't a trusted proxy is ignored. Shown on the page's real cookies, both of them.
func TestSafeModeSignIn_CookiesSecureByTheMainAppsRule(t *testing.T) {
	ctx := context.Background()
	path := newFormDB(t, func(db *sql.DB) {
		if err := store.SetTrustedProxies(ctx, db, []string{"192.0.2.0/24"}); err != nil {
			t.Fatal(err)
		}
		hash, _ := bcrypt.GenerateFromPassword([]byte("the-admin-password"), bcrypt.MinCost)
		if _, err := db.Exec(`DELETE FROM admin`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO admin (id, username, password_hash, must_change_password) VALUES (1, 'admin', ?, 0)`, string(hash)); err != nil {
			t.Fatal(err)
		}
	})
	h := safemode.Handler(&safemode.UnsafeStartError{Msg: "x", Lead: "y", DB: path}, safeModeSignIn(path))
	for _, c := range []struct {
		name   string
		from   string
		proto  string
		tls    bool
		secure bool
	}{
		{"plain HTTP", "198.51.100.7:4000", "", false, false},
		{"direct TLS", "198.51.100.7:4000", "", true, true},
		{"https from the trusted proxy", "192.0.2.10:4000", "https", false, true},
		{"http from the trusted proxy", "192.0.2.10:4000", "http", false, false},
		{"https said by an address that isn't a trusted proxy", "198.51.100.7:4000", "https", false, false},
	} {
		send := func(req *http.Request, cookies ...*http.Cookie) *httptest.ResponseRecorder {
			req.RemoteAddr = c.from
			if c.proto != "" {
				req.Header.Set("X-Forwarded-Proto", c.proto)
			}
			if c.tls {
				req.TLS = &tls.ConnectionState{}
			}
			for _, k := range cookies {
				req.AddCookie(k)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			return rec
		}
		named := func(rec *httptest.ResponseRecorder, name string) *http.Cookie {
			for _, k := range rec.Result().Cookies() {
				if k.Name == name {
					return k
				}
			}
			t.Fatalf("%s: no %s cookie: %d %s", c.name, name, rec.Code, rec.Body.String())
			return nil
		}
		token := named(send(httptest.NewRequest(http.MethodGet, "/", nil)), "hops_csrf")
		form := url.Values{"password": {"the-admin-password"}, "csrf": {token.Value}}
		req := httptest.NewRequest(http.MethodPost, "/safe-mode/sign-in", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		session := named(send(req, token), "hops_safe_session")
		if token.Secure != c.secure || session.Secure != c.secure || !token.HttpOnly || !session.HttpOnly || session.Value == "" {
			t.Fatalf("%s: form token %+v, sign-in %+v; want both HttpOnly and Secure %v", c.name, token, session, c.secure)
		}
	}
}
