package main

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"path/filepath"
	"testing"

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
