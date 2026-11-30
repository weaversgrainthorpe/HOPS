package safemode

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"golang.org/x/crypto/bcrypt"
)

// unsafeState builds a real refuse-to-start error: files moved aside with no journal.
func unsafeState(t *testing.T) (*database.UnsafeStartError, string) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "hops.db")
	os.WriteFile(dbPath+".pre-apply", []byte("original"), 0o644)
	_, err := database.RecoverAndApplyRestore(dbPath)
	var u *database.UnsafeStartError
	if !errors.As(err, &u) {
		t.Fatalf("want UnsafeStartError, got %v", err)
	}
	return u, dir
}

// With no database there (a restore moved it aside), no one can sign in: every route 503, and anyone sees
// only that HOPS isn't available and that its log says why; nothing about why, no file names, no JSON reason
// (owner, 2026-11-30, "Read-only sign-in"). No database is created.
func TestSafeModeServerAnswers503WithTheMessage(t *testing.T) {
	u, dir := unsafeState(t)
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, addr, u, nil) }()
	defer func() { cancel(); <-done }()

	var resp *http.Response
	var err error
	for i := 0; i < 50; i++ {
		if resp, err = http.Get("http://" + addr + "/"); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 503 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	page := string(body)
	for _, want := range []string{"HOPS isn't available right now.", "If you run this HOPS, its log says why."} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	for _, never := range []string{"can't start safely", "Nothing was deleted", dir, "<form", "restore"} {
		if strings.Contains(page, never) {
			t.Errorf("a visitor was shown %q", never)
		}
	}
	if strings.Contains(page, "http://") || strings.Contains(page, "https://") || strings.Contains(page, "<script") || strings.Contains(page, "<link") {
		t.Error("the page loads external assets or script")
	}
	// Any route: 503 too.
	for _, p := range []string{"/settings", "/some/dashboard", "/api/config"} {
		r, err := http.Get("http://" + addr + p)
		if err != nil || r.StatusCode != 503 {
			t.Fatalf("%s: %v %v", p, r, err)
		}
		r.Body.Close()
	}
	// Health: 503 JSON, no reason.
	r, err := http.Get("http://" + addr + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	var h map[string]interface{}
	json.NewDecoder(r.Body).Decode(&h)
	r.Body.Close()
	if r.StatusCode != 503 || len(h) != 1 || h["status"] != "unavailable" {
		t.Fatalf("health: %d %v", r.StatusCode, h)
	}
	// The database was never created.
	if _, err := os.Stat(filepath.Join(dir, "hops.db")); !os.IsNotExist(err) {
		t.Fatal("safe mode created a database")
	}
}

func TestPortRemembered(t *testing.T) {
	dir := t.TempDir()
	if Port(dir) != DefaultPort {
		t.Fatal("default")
	}
	if err := RememberPort(dir, 18123); err != nil {
		t.Fatal(err)
	}
	if Port(dir) != 18123 {
		t.Fatal("not remembered")
	}
	os.WriteFile(filepath.Join(dir, LastPortFile), []byte("junk"), 0o644)
	if Port(dir) != DefaultPort {
		t.Fatal("junk accepted")
	}
}

// The address HOPS last listened on: port and "Listen on" choice, kept in
// two files so .last-port stays a bare number (install.sh reads it).
func TestAddrRemembered(t *testing.T) {
	dir := t.TempDir()
	if _, _, ok := LastAddr(dir); ok {
		t.Fatal("nothing remembered yet")
	}
	if err := RememberAddr(dir, 18124, "local"); err != nil {
		t.Fatal(err)
	}
	if p, l, ok := LastAddr(dir); !ok || p != 18124 || l != "local" {
		t.Fatalf("LastAddr = %d %q %v", p, l, ok)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, LastPortFile)); string(raw) != "18124\n" {
		t.Fatalf(".last-port = %q, want the bare number", raw)
	}
	os.Remove(filepath.Join(dir, LastListenFile))
	if _, l, _ := LastAddr(dir); l != "all" {
		t.Fatalf("no choice kept reads as %q, want all", l)
	}
}

// A refusal that isn't about a restore says so in its own words, not "A restore was interrupted" (to the
// signed-in admin).
func TestHandlerUsesTheLeadWhenGiven(t *testing.T) {
	db := oldFormDB(t)
	u := &database.UnsafeStartError{
		Msg:   "there is a database elsewhere",
		Lead:  "HOPS found its data somewhere else.",
		Files: []string{"/srv/old/data/hops.db"},
		Steps: []string{"1. Start HOPS with --data /srv/old/data."},
		DB:    db,
	}
	h := Handler(u, nil)
	page := get(t, h, "/", signIn(t, h, "admin", "the-admin-password")).Body.String()
	if !strings.Contains(page, "HOPS found its data somewhere else.") ||
		strings.Contains(page, "A restore was interrupted") || !strings.Contains(page, "--data /srv/old/data") {
		t.Errorf("page:\n%s", page)
	}
}

// oldFormDB is a database holding the admin's password as the old form does (the users table).
func oldFormDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hops.db")
	db, err := database.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("the-admin-password"), bcrypt.MinCost)
	if _, err := db.Exec(`CREATE TABLE users (id INTEGER PRIMARY KEY, username TEXT UNIQUE NOT NULL, password_hash TEXT NOT NULL,
must_change_password INTEGER NOT NULL DEFAULT 0); INSERT INTO users (username, password_hash) VALUES ('admin', ?)`, string(hash)); err != nil {
		t.Fatal(err)
	}
	db.Close()
	return path
}

// newFormDB is a database holding it as the new form does (the one admin row).
func newFormDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hops.db")
	db, err := database.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("the-admin-password"), bcrypt.MinCost)
	if _, err := db.Exec(`CREATE TABLE admin (id INTEGER PRIMARY KEY CHECK (id = 1), username TEXT NOT NULL, password_hash TEXT NOT NULL,
must_change_password INTEGER NOT NULL); INSERT INTO admin VALUES (1, 'admin', ?, 0)`, string(hash)); err != nil {
		t.Fatal(err)
	}
	db.Close()
	return path
}

func get(t *testing.T, h http.Handler, path string, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func postSignIn(h http.Handler, user, password string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/safe-mode/sign-in", strings.NewReader(url.Values{"username": {user}, "password": {password}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// signIn signs in and returns the sign-in's cookie.
func signIn(t *testing.T, h http.Handler, user, password string) *http.Cookie {
	t.Helper()
	rec := postSignIn(h, user, password)
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookie && c.Value != "" {
			if rec.Code != http.StatusSeeOther || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
				t.Fatalf("%d %+v", rec.Code, c)
			}
			return c
		}
	}
	t.Fatalf("not signed in: %d %s", rec.Code, rec.Body.String())
	return nil
}

// folderState is every file in dir with its bytes: the database file, and any -wal or -shm made.
func folderState(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = string(b)
	}
	return out
}

// Read-only sign-in (owner, 2026-11-30): a visitor sees only that HOPS isn't available, and a Sign in; the
// admin signs in against the saved password (old form or new), read from the database read-only, and then sees
// everything: the lead, the files, the steps and the Details. The database file is byte-identical afterwards
// and no -wal or -shm is left. A wrong password is said; tries are limited, as the normal sign-in's are.
func TestSafeModeReadOnlySignIn(t *testing.T) {
	for _, form := range []struct {
		name string
		db   func(*testing.T) string
	}{{"old form", oldFormDB}, {"new form", newFormDB}} {
		db := form.db(t)
		before := folderState(t, filepath.Dir(db))
		u := &database.UnsafeStartError{Msg: "technical: row 7 of /srv/data/hops.db", Lead: "HOPS found two copies and stopped.",
			Files: []string{"/srv/data/hops.db.pre-apply"}, Steps: []string{"1. Move hops.db.pre-apply back."}, DB: db}
		h := Handler(u, nil)
		visitor := get(t, h, "/", nil)
		page := visitor.Body.String()
		if visitor.Code != 503 || !strings.Contains(page, "HOPS isn't available right now.") || !strings.Contains(page, `action="/safe-mode/sign-in"`) ||
			!strings.Contains(page, ">Sign in<") {
			t.Fatalf("%s visitor: %d %s", form.name, visitor.Code, page)
		}
		for _, never := range []string{u.Lead, "/srv/data", "Move hops.db.pre-apply", "technical", "its log says why"} {
			if strings.Contains(page, never) {
				t.Fatalf("%s: a visitor was shown %q", form.name, never)
			}
		}
		if api := get(t, h, "/api/health", nil).Body.String(); strings.Contains(api, "srv") || !strings.Contains(api, `"unavailable"`) {
			t.Fatalf("%s visitor JSON: %s", form.name, api)
		}
		if rec := postSignIn(h, "admin", "wrong"); !strings.Contains(rec.Body.String(), wrongSignInText) || len(rec.Result().Cookies()) != 0 {
			t.Fatalf("%s wrong password: %s", form.name, rec.Body.String())
		}
		cookie := signIn(t, h, "admin", "the-admin-password")
		admin := get(t, h, "/settings", cookie).Body.String()
		for _, want := range []string{"HOPS can't start safely", u.Lead, "/srv/data/hops.db.pre-apply", "Move hops.db.pre-apply back.", "technical: row 7", "Sign out"} {
			if !strings.Contains(admin, want) {
				t.Fatalf("%s: the admin wasn't shown %q", form.name, want)
			}
		}
		if api := get(t, h, "/api/health", cookie).Body.String(); !strings.Contains(api, "unsafe-to-start") || !strings.Contains(api, "technical") {
			t.Fatalf("%s admin JSON: %s", form.name, api)
		}
		after := folderState(t, filepath.Dir(db))
		if len(after) != len(before) {
			t.Fatalf("%s: files changed: %d → %d", form.name, len(before), len(after))
		}
		for name, b := range before {
			if after[name] != b {
				t.Fatalf("%s: %s changed", form.name, name)
			}
		}
	}
}

// Tries are limited by the normal sign-in's limiter: past the limit, even the right password is refused, saying so.
func TestSafeModeSignInIsLimited(t *testing.T) {
	db := oldFormDB(t)
	h := Handler(&database.UnsafeStartError{Msg: "x", Lead: "y", DB: db}, &countLimiter{left: 2})
	postSignIn(h, "admin", "wrong")
	postSignIn(h, "admin", "wrong")
	if rec := postSignIn(h, "admin", "the-admin-password"); !strings.Contains(rec.Body.String(), tooManySignInText) || len(rec.Result().Cookies()) != 0 {
		t.Fatalf("%s", rec.Body.String())
	}
}

type countLimiter struct{ left int }

func (l *countLimiter) Allow(string) bool {
	l.left--
	return l.left >= 0
}
func (l *countLimiter) Refund(string) { l.left++ }

// Restart HOPS marks its restart, so that start takes no start-up backup; the
// mark counts once, and only when fresh.
func TestRestartMark(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	if TakeRestartMark(dir, now) {
		t.Fatal("no mark: a normal start")
	}
	if err := MarkRestart(dir, now); err != nil {
		t.Fatal(err)
	}
	if !TakeRestartMark(dir, now.Add(5*time.Second)) {
		t.Fatal("a fresh mark: the restart from Settings")
	}
	if TakeRestartMark(dir, now.Add(6*time.Second)) {
		t.Fatal("the mark counts once")
	}
	MarkRestart(dir, now)
	if TakeRestartMark(dir, now.Add(10*time.Minute)) {
		t.Fatal("a stale mark (a failed restart, started by hand later) must not skip the backup")
	}
	if _, err := os.Stat(filepath.Join(dir, RestartMarkFile)); !os.IsNotExist(err) {
		t.Fatal("a stale mark is removed too")
	}
}

// Task 170 (R3): the mark is read by the one reader, so a mark in another form HOPS has written (an
// offset, or no zone: UTC) still counts.
func TestRestartMarkReadInEveryForm(t *testing.T) {
	now := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	for _, mark := range []string{"2026-11-15T23:00:00+11:00\n", "2026-11-15 12:00:00", "2026-11-15T12:00:00Z"} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, RestartMarkFile), []byte(mark), 0o600); err != nil {
			t.Fatal(err)
		}
		if !TakeRestartMark(dir, now.Add(5*time.Second)) {
			t.Errorf("mark %q: not read as a fresh restart", mark)
		}
	}
}
