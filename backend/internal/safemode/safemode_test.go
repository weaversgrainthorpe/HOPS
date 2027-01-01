package safemode

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"html/template"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
	"golang.org/x/crypto/bcrypt"
)

// RealRefusal is the restore's swap at start run on the data folder file dbPath, answering its error: set by
// real_refusal_x_test.go, as the swap (restoreswap) imports this package and so can't be imported here.
var RealRefusal func(dbPath string) error

// unsafeState builds a real refuse-to-start error: files moved aside with no journal.
func unsafeState(t *testing.T) (*UnsafeStartError, string) {
	t.Helper()
	if RealRefusal == nil {
		t.Fatal("RealRefusal isn't set: real_refusal_x_test.go is missing")
	}
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "hops.db")
	os.WriteFile(dbPath+".pre-apply", []byte("original"), 0o644)
	err := RealRefusal(dbPath)
	var u *UnsafeStartError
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
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- ServeListener(ctx, ln, u, Options{}) }()
	defer func() { cancel(); <-done }()

	var resp *http.Response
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
	if _, _, ok := LastAddr(dir); ok {
		t.Fatal("a port remembered with none saved")
	}
	if err := RememberPort(dir, 18123); err != nil {
		t.Fatal(err)
	}
	if p, _, ok := LastAddr(dir); !ok || p != 18123 {
		t.Fatalf("not remembered: %d %v", p, ok)
	}
	os.WriteFile(filepath.Join(dir, LastPortFile), []byte("junk"), 0o644)
	if _, _, ok := LastAddr(dir); ok {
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
	u := &UnsafeStartError{
		Msg:   "there is a database elsewhere",
		Lead:  "HOPS found its data somewhere else.",
		Files: []string{"/srv/old/data/hops.db"},
		Steps: []string{"1. Start HOPS with --data /srv/old/data."},
		DB:    db,
	}
	h := Handler(u, Options{})
	// HOPS's own unavailable page, marked as HOPS's: the browser's offline copy passes it on (a proxy's has no mark).
	for _, path := range []string{"/", "/api/config"} {
		if rec := get(t, h, path, nil); rec.Code != http.StatusServiceUnavailable || rec.Header().Get(AnswerHeader) != "1" {
			t.Fatalf("%s: %d, %s = %q", path, rec.Code, AnswerHeader, rec.Header().Get(AnswerHeader))
		}
	}
	page := get(t, h, "/", signIn(t, h, "the-admin-password")).Body.String()
	if !strings.Contains(page, "HOPS found its data somewhere else.") ||
		!strings.Contains(page, "nothing has changed since it stopped.") || // true of every other refusal
		strings.Contains(page, "A restore was interrupted") || !strings.Contains(page, "--data /srv/old/data") {
		t.Errorf("page:\n%s", page)
	}
}

// Task 9.59 (7): a step's web address is a link, and no long word makes a narrow window scroll sideways.
func TestTheStepsAddressesAreLinksThatWrap(t *testing.T) {
	const guide = "https://github.com/weaversgrainthorpe/HOPS/blob/main/DEPLOY-DETAILS.md#put-a-backup-back-by-hand"
	h := Handler(&UnsafeStartError{Lead: "HOPS can't start.", DB: oldFormDB(t), Steps: []string{
		"1. The steps are at " + guide + ". Or (" + guide + "); then <b>restart</b>.",
		"2. No address here: http or https://.",
		`3. In quotes: "` + guide + `". Then start HOPS.`,
	}}, Options{})
	page := get(t, h, "/", signIn(t, h, "the-admin-password")).Body.String()
	link := `<a href="` + guide + `">` + guide + `</a>`
	for _, want := range []string{
		"<li>The steps are at " + link + ". Or (" + link + "); then &lt;b&gt;restart&lt;/b&gt;.</li>",
		"<li>No address here: http or https://.</li>",
		"<li>In quotes: &#34;" + link + "&#34;. Then start HOPS.</li>",
		"overflow-wrap:anywhere",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q:\n%s", want, page)
		}
	}
}

// An interrupted restore may have moved the database or put the restored one in its place, so its page says that
// nothing was deleted and never that nothing has changed (A20-6).
func TestAnInterruptedRestoresPageDoesntSayNothingHasChanged(t *testing.T) {
	u, _ := unsafeState(t)
	u.DB = oldFormDB(t)
	h := Handler(u, Options{})
	page := get(t, h, "/", signIn(t, h, "the-admin-password")).Body.String()
	if !strings.Contains(page, "A restore was interrupted and ") || !strings.Contains(page, "Nothing was deleted.") ||
		strings.Contains(page, "nothing has changed") {
		t.Errorf("page:\n%s", page)
	}
}

// oldFormDB is a database holding the admin's password as the old form does (the users table).
func oldFormDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hops.db")
	db, err := sqlitefile.Open(path)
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
	db, err := sqlitefile.Open(path)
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

// postSignIn sends the page's sign-in form, as a browser does: the page first (its form token cookie), then the
// form with that token.
func postSignIn(h http.Handler, password string) *httptest.ResponseRecorder {
	page := httptest.NewRecorder()
	h.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/", nil))
	token := ""
	for _, c := range page.Result().Cookies() {
		if c.Name == csrfCookie {
			token = c.Value
		}
	}
	return postForm(h, "/safe-mode/sign-in", token, token, url.Values{"password": {password}})
}

func postForm(h http.Handler, path, cookieToken, formToken string, v url.Values) *httptest.ResponseRecorder {
	v.Set(csrfField, formToken)
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(v.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if cookieToken != "" {
		req.AddCookie(&http.Cookie{Name: csrfCookie, Value: cookieToken})
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// signIn signs in and returns the sign-in's cookie.
func signIn(t *testing.T, h http.Handler, password string) *http.Cookie {
	t.Helper()
	rec := postSignIn(h, password)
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
// the lead, the files and the steps (no technical words: owner, 2026-12-08, "failure technical details should go";
// HOPS's log has them). The database file is byte-identical afterwards
// and no -wal or -shm is left. A wrong password is said; tries are limited, as the normal sign-in's are.
func TestSafeModeReadOnlySignIn(t *testing.T) {
	for _, form := range []struct {
		name string
		db   func(*testing.T) string
	}{{"old form", oldFormDB}, {"new form", newFormDB}} {
		db := form.db(t)
		before := folderState(t, filepath.Dir(db))
		u := &UnsafeStartError{Msg: "technical: row 7 of /srv/data/hops.db", Lead: "HOPS found two copies and stopped.",
			Files: []string{"/srv/data/hops.db.pre-apply"}, Steps: []string{"1. Move hops.db.pre-apply back."}, DB: db}
		h := Handler(u, Options{})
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
		if rec := postSignIn(h, "wrong"); !shows(rec, wrongSignInText) || len(rec.Result().Cookies()) != 0 {
			t.Fatalf("%s wrong password: %s", form.name, rec.Body.String())
		}
		cookie := signIn(t, h, "the-admin-password")
		admin := get(t, h, "/settings", cookie).Body.String()
		for _, want := range []string{"HOPS can't start safely", u.Lead, "/srv/data/hops.db.pre-apply", "Move hops.db.pre-apply back.", "Sign out"} {
			if !strings.Contains(admin, want) {
				t.Fatalf("%s: the admin wasn't shown %q", form.name, want)
			}
		}
		for _, never := range []string{"technical: row 7", "<details", "<pre", ">Details<"} {
			if strings.Contains(admin, never) {
				t.Fatalf("%s: the admin was shown %q (review R24-2)", form.name, never)
			}
		}
		if api := get(t, h, "/api/health", cookie).Body.String(); !strings.Contains(api, "unsafe-to-start") || strings.Contains(api, "technical") ||
			strings.Contains(api, `"reason"`) {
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
	h := Handler(&UnsafeStartError{Msg: "x", Lead: "y", DB: db}, Options{Limiter: &countLimiter{left: 2}})
	postSignIn(h, "wrong")
	postSignIn(h, "wrong")
	if rec := postSignIn(h, "the-admin-password"); !strings.Contains(rec.Body.String(), tooManySignInText) || len(rec.Result().Cookies()) != 0 {
		t.Fatalf("%s", rec.Body.String())
	}
}

// The sign-in's form must carry the page's own token (the same double-submit as HOPS): without it, or with
// another, nothing is signed in.
func TestSafeModeSignInNeedsThePagesToken(t *testing.T) {
	h := Handler(&UnsafeStartError{Msg: "x", Lead: "y", DB: oldFormDB(t)}, Options{})
	v := func() url.Values { return url.Values{"password": {"the-admin-password"}} }
	for _, c := range []struct{ cookie, form string }{{"", ""}, {strings.Repeat("a", 64), ""}, {strings.Repeat("a", 64), strings.Repeat("b", 64)}} {
		rec := postForm(h, "/safe-mode/sign-in", c.cookie, c.form, v())
		for _, k := range rec.Result().Cookies() {
			if k.Name == sessionCookie && k.Value != "" {
				t.Fatalf("%+v: signed in", c)
			}
		}
		if !strings.Contains(rec.Body.String(), "This page was out of date") {
			t.Fatalf("%+v: %s", c, rec.Body.String())
		}
	}
}

// Tries are counted by the client address the normal sign-in uses (Options.ClientIP: behind a trusted proxy,
// the caller's own), and a wrong password is refused.
func TestSafeModeSignInCountsByTheClientAddress(t *testing.T) {
	lim := &recordLimiter{}
	h := Handler(&UnsafeStartError{Msg: "x", Lead: "y", DB: oldFormDB(t)}, Options{Limiter: lim,
		ClientIP: func(*http.Request) string { return "192.0.2.7" }})
	if rec := postSignIn(h, "wrong"); !shows(rec, wrongSignInText) {
		t.Fatalf("%s", rec.Body.String())
	}
	if len(lim.clients) != 1 || lim.clients[0] != "192.0.2.7" {
		t.Fatalf("%v", lim.clients)
	}
}

type recordLimiter struct{ clients []string }

func (l *recordLimiter) Allow(c string) bool { l.clients = append(l.clients, c); return true }
func (l *recordLimiter) Refund(string)       {}

// The sign-in reads a private copy outside the data folder, removed afterwards (review 2, N1): the data folder
// is byte-identical after a sign-in, whichever of -wal and -shm are there (both, neither, -wal only), and the
// newest password (in the WAL) is the one that works. No copy is left in the temporary folder.
func TestSafeModeSignInLeavesTheDataFolderAsItWas(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	for _, c := range []struct {
		name     string
		wal, shm bool
	}{{"wal and shm", true, true}, {"neither", false, false}, {"wal only", true, false}} {
		dir := t.TempDir()
		path := walState(t, dir, c.wal, c.shm)
		before := folderState(t, dir)
		if _, has := before["hops.db-wal"]; has != c.wal {
			t.Fatalf("%s: the WAL isn't as wanted: %v", c.name, has)
		}
		h := Handler(&UnsafeStartError{Msg: "x", Lead: "y", DB: path}, Options{})
		if !c.wal {
			signIn(t, h, "the-admin-password")
		} else {
			if rec := postSignIn(h, "the-admin-password"); !shows(rec, wrongSignInText) {
				t.Fatalf("%s: the older password worked", c.name)
			}
			signIn(t, h, "the-newest-password")
		}
		after := folderState(t, dir)
		if len(after) != len(before) {
			t.Fatalf("%s: files %v → %v", c.name, keys(before), keys(after))
		}
		for name, b := range before {
			if after[name] != b {
				t.Fatalf("%s: %s changed", c.name, name)
			}
		}
		if left, _ := os.ReadDir(tmp); len(left) != 0 {
			t.Fatalf("%s: a private copy was left: %v", c.name, left)
		}
	}
}

// walState makes dir/hops.db holding the admin's password; with wal, a newer password is still only in its WAL
// (and -shm, unless shm is false), as a HOPS stopped hard leaves it.
func walState(t *testing.T, dir string, wal, shm bool) string {
	t.Helper()
	path := filepath.Join(dir, "hops.db")
	if !wal {
		src := oldFormDB(t)
		b, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	work := t.TempDir()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(work, "hops.db")+"?_pragma=journal_mode(WAL)&_pragma=wal_autocheckpoint(0)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	old, _ := bcrypt.GenerateFromPassword([]byte("the-admin-password"), bcrypt.MinCost)
	newer, _ := bcrypt.GenerateFromPassword([]byte("the-newest-password"), bcrypt.MinCost)
	if _, err := db.Exec(`CREATE TABLE users (id INTEGER PRIMARY KEY, username TEXT UNIQUE NOT NULL, password_hash TEXT NOT NULL);
INSERT INTO users (username, password_hash) VALUES ('admin', ?); PRAGMA wal_checkpoint(TRUNCATE)`, string(old)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE users SET password_hash = ? WHERE username = 'admin'`, string(newer)); err != nil {
		t.Fatal(err)
	}
	// Copied while it is open: the newer password is in the WAL only.
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if suffix == "-shm" && !shm {
			continue
		}
		b, err := os.ReadFile(filepath.Join(work, "hops.db"+suffix))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path+suffix, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	return path
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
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

// Review R26-8: the page adds no "Stop HOPS, then:" of its own above the steps (each page's own steps say when to
// stop: a fixed line contradicted or repeated them), and its closing line names what "then" was.
func TestThePageAddsNoStopOfItsOwn(t *testing.T) {
	u := &UnsafeStartError{
		Msg:   "this preview build can't start",
		Lead:  "This preview build of HOPS can't start: HOPS couldn't read your saved dashboards.",
		Files: []string{"/srv/hops/data/hops.db"},
		Steps: []string{"1. Stop this preview build. Start the HOPS you had before again: it still opens your data."},
		DB:    oldFormDB(t),
	}
	h := Handler(u, Options{})
	page := get(t, h, "/", signIn(t, h, "the-admin-password")).Body.String()
	if n := len(regexp.MustCompile(`(?i)\bstop\b`).FindAllString(page, -1)); n != 1 {
		t.Errorf("the page says stop %d times, want once (the step's own):\n%s", n, page)
	}
	if !strings.Contains(page, "Every page answers like this until the steps are done.") {
		t.Errorf("no closing line naming the steps:\n%s", page)
	}
}

// Review 3.6e F4: a Restart HOPS that moves the port, whose new start is refused (a waiting restore that fails, say),
// serves the can't-start page at the new port. The settings page checks the new port with the restart probe picture,
// so the can't-start page answers it with a picture CantStartProbeWidth wide (testdata/updating_words.json's
// cantStartProbeWidth): HOPS answers, but couldn't start safely, never "hasn't been seen". It tells no one why: the
// picture is the same for a visitor and the admin, and has nothing in it.
func TestTheCantStartPagesProbeSaysHOPSCouldntStart(t *testing.T) {
	u, _ := unsafeState(t)
	h := Handler(u, Options{})
	for _, method := range []string{"GET", "HEAD"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, "/api/restart-probe.png?not=old-boot&t=1", nil))
		if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s the probe: %d %q %q", method, rec.Code, rec.Header().Get("Content-Type"), rec.Header().Get("Cache-Control"))
		}
		if method == "HEAD" {
			continue
		}
		c, err := png.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
		if err != nil {
			t.Fatal(err)
		}
		if c.Width != CantStartProbeWidth || c.Height != 1 || CantStartProbeWidth == UpdatingProbeWidth || CantStartProbeWidth == 1 {
			t.Fatalf("the probe: %d×%d (ready is 1 wide, updating %d)", c.Width, c.Height, UpdatingProbeWidth)
		}
	}
	// Every other /api/ address still says only that HOPS isn't available.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/restart-probe.png.bak", nil))
	if rec.Code != 503 || !strings.Contains(rec.Body.String(), `"unavailable"`) {
		t.Fatalf("another address: %d %s", rec.Code, rec.Body.String())
	}
	// POST is not the probe.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/restart-probe.png", nil))
	if rec.Code != 503 {
		t.Fatalf("POST: %d", rec.Code)
	}
	raw, err := os.ReadFile(filepath.Join("testdata", "updating_words.json"))
	if err != nil {
		t.Fatal(err)
	}
	var w struct {
		CantStartProbeWidth int `json:"cantStartProbeWidth"`
	}
	if err := json.Unmarshal(raw, &w); err != nil || w.CantStartProbeWidth != CantStartProbeWidth {
		t.Fatalf("the shared cases say %d (%v); the page is %d wide", w.CantStartProbeWidth, err, CantStartProbeWidth)
	}
}

// shows says whether the page shows words as the page writes them (escaped as HTML: "aren't" is "aren&#39;t").
func shows(rec *httptest.ResponseRecorder, words string) bool {
	return strings.Contains(rec.Body.String(), template.HTMLEscapeString(words))
}
