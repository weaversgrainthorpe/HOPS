package store

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// Twins of internal/auth's tests (phase 3.12 b2a): the same inputs, outcomes and words, on the new form's admin
// row and sessions table. A test of the old form with no new-form case says so beside its twin.

// The store's SignIns is the server's sign-in service (auth.SignInService), as the old auth.Service was.
var _ auth.SignInService = (*SignIns)(nil)

// signInDB is the new form with the admin "admin", password "testpass".
func signInDB(t *testing.T) *sql.DB {
	t.Helper()
	db := created(t)
	ctx := context.Background()
	hash, err := bcrypt.GenerateFromPassword([]byte("testpass"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := SetAdmin(ctx, db, Admin{Username: "admin", PasswordHash: string(hash)}); err != nil {
		t.Fatal(err)
	}
	if err := WriteDataFacts(ctx, db, DataFacts{LastRunVersion: "3.2.0", StatusTrackingSinceAt: 1}); err != nil {
		t.Fatal(err)
	}
	return db
}

func tokenHash(tok string) []byte { return auth.SessionTokenSum(tok) }

func sessionRows(t *testing.T, db *sql.DB, tok string) int {
	t.Helper()
	return count(t, db, `SELECT count(*) FROM sessions WHERE token_hash = ?`, tokenHash(tok))
}

func addRawSession(t *testing.T, db *sql.DB, tok string, expires, used int64) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO sessions (token_hash, created_at, last_used_at, expires_at) VALUES (?, ?, ?, ?)`,
		tokenHash(tok), time.Now().UnixMilli(), used, expires); err != nil {
		t.Fatal(err)
	}
}

func TestSignIns_LoginSuccess(t *testing.T) {
	svc := NewSignIns(signInDB(t))
	result, err := svc.Login("testpass", 24)
	if err != nil {
		t.Fatalf("expected successful login, got: %v", err)
	}
	if result.SessionID == "" {
		t.Fatal("expected non-empty session ID")
	}
	if result.MustChangePassword {
		t.Fatal("test user should not require password change")
	}
}

func TestSignIns_LoginWrongPassword(t *testing.T) {
	if _, err := NewSignIns(signInDB(t)).Login("wrong", 24); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("err = %v, want ErrInvalidCredentials", err)
	}
}

// With no admin row, a sign-in is refused like a wrong password.
func TestSignIns_LoginNoAdmin(t *testing.T) {
	db := signInDB(t)
	if _, err := db.Exec("DELETE FROM admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := NewSignIns(db).Login("testpass", 24); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("err = %v, want ErrInvalidCredentials", err)
	}
}

func TestSignIns_ValidateSession(t *testing.T) {
	svc := NewSignIns(signInDB(t))
	result, _ := svc.Login("testpass", 24)
	userID, err := svc.ValidateSession(result.SessionID)
	if err != nil {
		t.Fatalf("expected valid session, got: %v", err)
	}
	if userID != 1 {
		t.Fatalf("expected userID 1, got %d", userID)
	}
}

func TestSignIns_ValidateInvalidSession(t *testing.T) {
	if _, err := NewSignIns(signInDB(t)).ValidateSession("nonexistent"); err == nil {
		t.Fatal("expected error for invalid session")
	}
}

// A database that doesn't answer is ErrSessionStore, never the same error as a bad session.
func TestSignIns_ValidateSessionStoreErrorIsDistinct(t *testing.T) {
	db := signInDB(t)
	svc := NewSignIns(db)
	result, _ := svc.Login("testpass", 24)

	if _, err := svc.ValidateSession("nonexistent"); errors.Is(err, auth.ErrSessionStore) {
		t.Fatalf("an unknown session must not read as a database failure: %v", err)
	}
	if _, err := svc.MustChangePassword(99); err == nil || errors.Is(err, auth.ErrSessionStore) {
		t.Fatalf("a missing user must not read as a database failure: %v", err)
	}
	if _, err := db.Exec("DROP TABLE admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.MustChangePassword(1); !errors.Is(err, auth.ErrSessionStore) {
		t.Fatalf("an unreadable admin table: want ErrSessionStore, got %v", err)
	}
	if _, err := db.Exec("DROP TABLE sessions"); err != nil {
		t.Fatal(err)
	}
	for _, validate := range []func(string) (int, error){svc.ValidateSession, svc.ValidateSessionActivity} {
		if _, err := validate(result.SessionID); !errors.Is(err, auth.ErrSessionStore) {
			t.Fatalf("an unreadable sessions table: want ErrSessionStore, got %v", err)
		}
	}
}

// Twin of TestValidateDamagedSessionRowIsInvalid and TestValidateDamagedLastUsedIsInvalid: the old form could
// hold a time that isn't one (its sessions were ended as invalid); the new table refuses one, so no sign-in can
// hold a damaged time, and the session is untouched.
func TestSignIns_NoSessionWithADamagedTime(t *testing.T) {
	db := signInDB(t)
	svc := NewSignIns(db)
	result, _ := svc.Login("testpass", 24)
	for _, col := range []string{"expires_at", "last_used_at", "created_at"} {
		if _, err := db.Exec("UPDATE sessions SET " + col + " = 'not a time'"); err == nil {
			t.Fatalf("the sessions table took text in %s", col)
		}
	}
	if _, err := svc.ValidateSession(result.SessionID); err != nil {
		t.Fatalf("the session: %v", err)
	}
}

func TestSignIns_ValidateExpiredSession(t *testing.T) {
	db := signInDB(t)
	addRawSession(t, db, "expired-token", time.Now().Add(-time.Hour).UnixMilli(), time.Now().Add(-2*time.Hour).UnixMilli())
	if _, err := NewSignIns(db).ValidateSession("expired-token"); err == nil {
		t.Fatal("expected error for expired session")
	}
}

func TestSignIns_Logout(t *testing.T) {
	svc := NewSignIns(signInDB(t))
	result, _ := svc.Login("testpass", 24)
	if err := svc.Logout(result.SessionID); err != nil {
		t.Fatalf("logout failed: %v", err)
	}
	if _, err := svc.ValidateSession(result.SessionID); err == nil {
		t.Fatal("expected error after logout")
	}
}

func TestSignIns_ChangePassword(t *testing.T) {
	svc := NewSignIns(signInDB(t))
	if _, err := svc.ChangePassword(1, "testpass", "newpass1", 24); err != nil {
		t.Fatalf("change password failed: %v", err)
	}
	if _, err := svc.Login("testpass", 24); err == nil {
		t.Fatal("expected old password to fail")
	}
	if _, err := svc.Login("newpass1", 24); err != nil {
		t.Fatalf("expected new password to work, got: %v", err)
	}
}

func TestSignIns_ChangePasswordWrongOld(t *testing.T) {
	_, err := NewSignIns(signInDB(t)).ChangePassword(1, "wrong", "newpass1", 24)
	if !errors.Is(err, auth.ErrInvalidCurrentPassword) {
		t.Fatalf("expected error for wrong old password, got %v", err)
	}
	if err.Error() != "The current password is wrong. Nothing was changed." {
		t.Fatalf("words: %q", err.Error())
	}
}

func TestSignIns_LoginReturnsMustChangePasswordFlag(t *testing.T) {
	db := signInDB(t)
	if _, err := db.Exec("UPDATE admin SET must_change_password = 1"); err != nil {
		t.Fatal(err)
	}
	result, err := NewSignIns(db).Login("testpass", 24)
	if err != nil {
		t.Fatalf("login failed: %v", err)
	}
	if !result.MustChangePassword {
		t.Fatal("expected MustChangePassword to be true")
	}
}

// The fresh admin a fresh install makes must change its password at the first sign-in; the change clears it.
func TestSignIns_FreshAdminMustChangeThenClears(t *testing.T) {
	db := signInDB(t)
	if _, err := db.Exec("UPDATE admin SET must_change_password = 1"); err != nil {
		t.Fatal(err)
	}
	svc := NewSignIns(db)
	if _, err := svc.ChangePassword(1, "testpass", "newpass1", 24); err != nil {
		t.Fatalf("change password failed: %v", err)
	}
	mustChange, err := svc.MustChangePassword(1)
	if err != nil {
		t.Fatalf("MustChangePassword failed: %v", err)
	}
	if mustChange {
		t.Fatal("expected must_change_password to be cleared after change")
	}
	result, _ := svc.Login("newpass1", 24)
	if result.MustChangePassword {
		t.Fatal("expected fresh login to not require password change")
	}
	a, err := ReadAdmin(context.Background(), db)
	if err != nil || a.Username != "admin" {
		t.Fatalf("the change renamed the admin: %+v %v", a, err)
	}
}

func TestSignIns_MustChangePasswordDefault(t *testing.T) {
	mustChange, err := NewSignIns(signInDB(t)).MustChangePassword(1)
	if err != nil {
		t.Fatalf("MustChangePassword failed: %v", err)
	}
	if mustChange {
		t.Fatal("default test user should not require password change")
	}
}

// The hourly prune deletes expired sign-ins, and (with idle sign-out on) unused ones; live ones stay.
func TestSignIns_CleanupExpiredSessions(t *testing.T) {
	db := signInDB(t)
	svc := NewSignIns(db)
	valid, _ := svc.Login("testpass", 24)
	now := time.Now()
	addRawSession(t, db, "old-session", now.Add(-time.Hour).UnixMilli(), now.Add(-2*time.Hour).UnixMilli())
	addRawSession(t, db, "unused", now.Add(5*time.Hour).UnixMilli(), now.Add(-3*time.Hour).UnixMilli())

	if err := svc.CleanupExpiredSessions(); err != nil {
		t.Fatalf("cleanup failed: %v", err)
	}
	if _, err := svc.ValidateSession(valid.SessionID); err != nil {
		t.Fatal("valid session should survive cleanup")
	}
	if sessionRows(t, db, "old-session") != 0 {
		t.Fatal("expired session should have been cleaned up")
	}
	if sessionRows(t, db, "unused") != 1 {
		t.Fatal("idle sign-out is off: an unused, unexpired session must stay")
	}
	svc.SetIdleLimit(func() time.Duration { return 2 * time.Hour })
	if err := svc.CleanupExpiredSessions(); err != nil {
		t.Fatal(err)
	}
	if sessionRows(t, db, "unused") != 0 {
		t.Fatal("a session unused past the idle limit should have been cleaned up")
	}
	if _, err := svc.ValidateSession(valid.SessionID); err != nil {
		t.Fatal("a just-used session should survive the idle prune")
	}
}

// The background prune runs at once, then on its interval, and stops when told.
func TestSignIns_CleanupRoutineRunsAtOnceAndStops(t *testing.T) {
	db := signInDB(t)
	addRawSession(t, db, "old-session", time.Now().Add(-time.Hour).UnixMilli(), time.Now().Add(-2*time.Hour).UnixMilli())
	stop := make(chan struct{})
	wait := NewSignIns(db).StartCleanupRoutine(time.Hour, stop)
	close(stop)
	wait()
	if sessionRows(t, db, "old-session") != 0 {
		t.Fatal("the routine's first prune didn't run")
	}
}

// A password change ends every session, the caller's too, and hands back one fresh session that works.
func TestSignIns_ChangePasswordEndsAllSessionsAndRotates(t *testing.T) {
	db := signInDB(t)
	svc := NewSignIns(db)
	a, _ := svc.Login("testpass", 24)
	b, _ := svc.Login("testpass", 24)
	fresh, err := svc.ChangePassword(1, "testpass", "newpass1", 24)
	if err != nil {
		t.Fatal(err)
	}
	if fresh == "" || fresh == a.SessionID || fresh == b.SessionID {
		t.Fatalf("expected a new session id, got %q", fresh)
	}
	for _, old := range []string{a.SessionID, b.SessionID} {
		if _, err := svc.ValidateSession(old); err == nil {
			t.Error("a session from before the password change still works")
		}
	}
	if _, err := svc.ValidateSessionActivity(fresh); err != nil {
		t.Errorf("the rotated session does not work: %v", err)
	}
	if n := count(t, db, "SELECT count(*) FROM sessions"); n != 1 {
		t.Fatalf("%d sessions after the change, want the one fresh session", n)
	}
}

// A refused change leaves the password and every session as they were, with the same words.
func TestSignIns_ChangePasswordPolicy(t *testing.T) {
	svc := NewSignIns(signInDB(t))
	a, _ := svc.Login("testpass", 24)
	cases := []struct {
		old, new string
		want     error
	}{
		{"wrong", "newpass1", auth.ErrInvalidCurrentPassword},
		{"", "newpass1", auth.ErrInvalidCurrentPassword},
		{"testpass", "short7c", auth.ErrPasswordTooShort},
		{"testpass", "", auth.ErrPasswordTooShort},
		{"testpass", strings.Repeat("x", auth.MaxPasswordBytes+1), auth.ErrPasswordTooLong},
		{"testpass", "testpass", auth.ErrPasswordUnchanged},
	}
	for _, c := range cases {
		if _, err := svc.ChangePassword(1, c.old, c.new, 24); !errors.Is(err, c.want) || err.Error() != c.want.Error() {
			t.Errorf("ChangePassword(%q, %q) = %v, want %v", c.old, c.new, err, c.want)
		}
	}
	if _, err := svc.ValidateSession(a.SessionID); err != nil {
		t.Error("a refused password change ended the session")
	}
	if _, err := svc.Login("testpass", 24); err != nil {
		t.Error("a refused password change altered the password")
	}
}

// bcrypt cost: stored hashes use the library default (10), never MinCost.
func TestSignIns_PasswordHashCost(t *testing.T) {
	db := signInDB(t)
	if _, err := NewSignIns(db).ChangePassword(1, "testpass", "newpass1", 24); err != nil {
		t.Fatal(err)
	}
	a, err := ReadAdmin(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	cost, err := bcrypt.Cost([]byte(a.PasswordHash))
	if err != nil || cost < 10 {
		t.Fatalf("bcrypt cost = %d (%v), want >= 10", cost, err)
	}
}

// Login always mints a new id and ends the session presented with it (no fixation).
func TestSignIns_LoginReplacingEndsPriorSession(t *testing.T) {
	svc := NewSignIns(signInDB(t))
	prior, _ := svc.Login("testpass", 24)
	next, err := svc.LoginReplacing("testpass", 24, prior.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if next.SessionID == prior.SessionID {
		t.Fatal("login reused the presented session id")
	}
	if _, err := svc.ValidateSession(prior.SessionID); err == nil {
		t.Error("the session presented at login survived it")
	}
	if _, err := svc.LoginReplacing("wrong", 24, next.SessionID); err == nil {
		t.Fatal("wrong password accepted")
	}
	if _, err := svc.ValidateSession(next.SessionID); err != nil {
		t.Error("a failed login ended the presented session")
	}
}

// Absolute expiry: expires_at is login time + lifetime (ms, UTC), and a session past it is refused and deleted.
func TestSignIns_AbsoluteExpiry(t *testing.T) {
	db := signInDB(t)
	svc := NewSignIns(db)
	r, _ := svc.Login("testpass", 3)
	var exp, created, used int64
	if err := db.QueryRow("SELECT expires_at, created_at, last_used_at FROM sessions WHERE token_hash = ?", tokenHash(r.SessionID)).
		Scan(&exp, &created, &used); err != nil {
		t.Fatal(err)
	}
	if d := time.Until(time.UnixMilli(exp)); d < 3*time.Hour-time.Minute || d > 3*time.Hour+time.Minute {
		t.Fatalf("expires in %v, want ~3h", d)
	}
	if created != used || exp-created != 3*3600*1000 {
		t.Fatalf("created %d, used %d, expires %d: want used = created and expiry 3 hours on", created, used, exp)
	}
	if _, err := db.Exec("UPDATE sessions SET expires_at = ? WHERE token_hash = ?", time.Now().Add(-time.Second).UnixMilli(), tokenHash(r.SessionID)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ValidateSession(r.SessionID); err == nil {
		t.Fatal("expired session accepted")
	}
	if sessionRows(t, db, r.SessionID) != 0 {
		t.Error("expired session row was not deleted")
	}
}

// A lifetime of 0 or less still makes a usable 24-hour session (as the old service).
func TestSignIns_NoLifetimeIs24Hours(t *testing.T) {
	db := signInDB(t)
	r, err := NewSignIns(db).Login("testpass", 0)
	if err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, "SELECT count(*) FROM sessions WHERE expires_at - created_at = ?", 24*3600*1000); n != 1 || r.SessionID == "" {
		t.Fatalf("a 0-hour lifetime: %d 24-hour sessions", n)
	}
}

type signInClock struct{ t time.Time }

func (c *signInClock) now() time.Time          { return c.t }
func (c *signInClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func idleSignIns(t *testing.T, idle time.Duration) (*SignIns, *signInClock, *sql.DB) {
	db := signInDB(t)
	svc := NewSignIns(db)
	clk := &signInClock{t: time.Now()}
	svc.SetClock(clk.now)
	svc.SetIdleLimit(func() time.Duration { return idle })
	return svc, clk, db
}

func TestSignIns_IdleExpiry(t *testing.T) {
	svc, clk, db := idleSignIns(t, 2*time.Hour)
	r, _ := svc.Login("testpass", 24)
	clk.advance(2*time.Hour - time.Minute)
	if _, err := svc.ValidateSession(r.SessionID); err != nil {
		t.Fatalf("session refused before the idle limit: %v", err)
	}
	clk.advance(2 * time.Minute)
	if _, err := svc.ValidateSession(r.SessionID); !errors.Is(err, auth.ErrSessionIdle) {
		t.Fatalf("idle session: err = %v, want ErrSessionIdle", err)
	}
	if sessionRows(t, db, r.SessionID) != 0 {
		t.Error("idle session row was not deleted")
	}
}

func TestSignIns_IdleActivityVersusPolling(t *testing.T) {
	svc, clk, _ := idleSignIns(t, time.Hour)
	r, _ := svc.Login("testpass", 24)
	for i := 0; i < 118; i++ {
		clk.advance(30 * time.Second)
		if _, err := svc.ValidateSession(r.SessionID); err != nil {
			t.Fatalf("poll %d refused: %v", i, err)
		}
	}
	if _, err := svc.ValidateSessionActivity(r.SessionID); err != nil {
		t.Fatal(err)
	}
	clk.advance(59 * time.Minute)
	if _, err := svc.ValidateSession(r.SessionID); err != nil {
		t.Fatalf("activity did not extend the session: %v", err)
	}
	var err error
	for i := 0; i < 4 && err == nil; i++ {
		clk.advance(30 * time.Second)
		_, err = svc.ValidateSession(r.SessionID)
	}
	if !errors.Is(err, auth.ErrSessionIdle) {
		t.Fatalf("polling kept the session alive: err = %v", err)
	}
}

// last_used_at is written at most once a minute per session.
func TestSignIns_IdleTouchThrottled(t *testing.T) {
	svc, clk, db := idleSignIns(t, time.Hour)
	r, _ := svc.Login("testpass", 24)
	read := func() int64 {
		var ms int64
		if err := db.QueryRow("SELECT last_used_at FROM sessions WHERE token_hash = ?", tokenHash(r.SessionID)).Scan(&ms); err != nil {
			t.Fatal(err)
		}
		return ms
	}
	first := read()
	clk.advance(30 * time.Second)
	if _, err := svc.ValidateSessionActivity(r.SessionID); err != nil {
		t.Fatal(err)
	}
	if read() != first {
		t.Error("last_used_at rewritten within a minute")
	}
	clk.advance(31 * time.Second)
	if _, err := svc.ValidateSessionActivity(r.SessionID); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != clk.t.UnixMilli() {
		t.Errorf("last_used_at = %d after a minute, want the clock's %d", got, clk.t.UnixMilli())
	}
}

func TestSignIns_IdleOff(t *testing.T) {
	svc, clk, _ := idleSignIns(t, 0)
	r, _ := svc.Login("testpass", 24)
	clk.advance(23 * time.Hour)
	if _, err := svc.ValidateSession(r.SessionID); err != nil {
		t.Fatalf("idle off: session refused: %v", err)
	}
	clk.advance(2 * time.Hour)
	if _, err := svc.ValidateSession(r.SessionID); err == nil {
		t.Fatal("absolute expiry not applied")
	}
}

// Twin of TestIdleLegacyRow: the old form could hold a sign-in with no last use (from before last_used_at
// existed); the new form can't (the table refuses one), so every sign-in has a last use from its start.
func TestSignIns_NoSessionWithoutALastUse(t *testing.T) {
	db := signInDB(t)
	if _, err := db.Exec(`INSERT INTO sessions (token_hash, created_at, last_used_at, expires_at) VALUES (?, 1, NULL, 2)`,
		tokenHash("legacy")); err == nil {
		t.Fatal("the sessions table took a sign-in with no last use")
	}
}

func TestSignIns_ResetAdminPassword(t *testing.T) {
	db := signInDB(t)
	svc := NewSignIns(db)
	old, err := svc.Login("testpass", 24)
	if err != nil {
		t.Fatal(err)
	}
	temp, err := ResetAdminPassword(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if len(temp) != auth.TempPasswordLength {
		t.Fatalf("temp=%q", temp)
	}
	for _, c := range temp {
		if !strings.ContainsRune(auth.TempPasswordAlphabet, c) {
			t.Fatalf("temp password has %q outside the alphabet", c)
		}
	}
	a, err := ReadAdmin(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if bcrypt.CompareHashAndPassword([]byte(a.PasswordHash), []byte(temp)) != nil {
		t.Error("temporary password does not verify")
	}
	if cost, _ := bcrypt.Cost([]byte(a.PasswordHash)); cost != bcrypt.DefaultCost {
		t.Errorf("cost = %d, want %d", cost, bcrypt.DefaultCost)
	}
	if !a.MustChangePassword {
		t.Error("must_change_password not set")
	}
	// Twin of TestResetPasswordPicksAdminAmongSeveral: the new form has one admin row, and the reset keeps its name.
	if a.Username != "admin" {
		t.Errorf("the reset renamed the admin to %q", a.Username)
	}
	if _, err := svc.ValidateSession(old.SessionID); err == nil {
		t.Error("old session still valid")
	}
	if n := count(t, db, "SELECT count(*) FROM sessions"); n != 0 {
		t.Errorf("%d sessions left after the reset", n)
	}
	res, err := svc.Login(temp, 24)
	if err != nil || !res.MustChangePassword {
		t.Errorf("login with temp password: %+v, %v", res, err)
	}
	if _, err := svc.Login("testpass", 24); err == nil {
		t.Error("old password still works")
	}
}

// Twin of TestResetPasswordNoUser: an empty database has no admin to reset: ErrNoUser, and nothing changes.
func TestSignIns_ResetNoAdmin(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	if _, err := ResetAdminPassword(ctx, db); !errors.Is(err, auth.ErrNoUser) {
		t.Fatalf("an empty database: err = %v, want ErrNoUser", err)
	}
	if n := count(t, db, "SELECT count(*) FROM sqlite_master"); n != 0 {
		t.Fatalf("the reset made %d things in an empty database", n)
	}
}

// New-form data with no admin row is a backup put back by hand (a backup holds no admin: Scrub; DEPLOY.md ›
// Database problems ends with hops reset-password): the reset makes the admin, named "admin", whose temporary
// password signs in and asks for a new one.
func TestSignIns_ResetMakesTheAdminOfABackupPutBackByHand(t *testing.T) {
	ctx := context.Background()
	db := signInDB(t)
	if _, err := db.Exec("DELETE FROM admin"); err != nil {
		t.Fatal(err)
	}
	temp, err := ResetAdminPassword(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	a, err := ReadAdmin(ctx, db)
	if err != nil || a.Username != database.FreshAdminName || !a.MustChangePassword {
		t.Fatalf("the admin made: %+v %v", a, err)
	}
	res, err := NewSignIns(db).Login(temp, 24)
	if err != nil || !res.MustChangePassword {
		t.Fatalf("the temporary password: %+v %v", res, err)
	}
}

// Old-form data (an upgrade not yet run) is refused in plain words, unchanged: the upgrade carries the old
// password to the admin row, so the reset is run after HOPS has started once on it.
func TestSignIns_ResetRefusesOldFormData(t *testing.T) {
	db := oldDB(t, "v3.1.0", `INSERT INTO users (id, username, password_hash) VALUES (1, 'keeper', 'h1')`,
		`INSERT INTO config (id, data) VALUES (1, '{"schemaVersion":3,"layoutVersion":2,"dashboards":[]}')`)
	_, err := ResetAdminPassword(context.Background(), db)
	var old *ResetNeedsUpgrade
	if !errors.As(err, &old) {
		t.Fatalf("err = %v, want ResetNeedsUpgrade", err)
	}
	const want = "this data folder is from an older HOPS and hasn't been upgraded yet, so nothing was changed. " +
		"Start HOPS once on this data folder so it can upgrade it (your admin password comes with it), then run " +
		"hops reset-password again"
	if err.Error() != want {
		t.Fatalf("words:\n%s\nwant:\n%s", err.Error(), want)
	}
	var hash string
	if err := db.QueryRow(`SELECT password_hash FROM users WHERE id = 1`).Scan(&hash); err != nil || hash != "h1" {
		t.Fatalf("the old password was changed: %q %v", hash, err)
	}
}

// The session token is stored hashed: the row's token_hash is SHA-256(token), never the cookie value.
func TestSignIns_SessionTokenHashedAtRest(t *testing.T) {
	db := signInDB(t)
	svc := NewSignIns(db)
	r, err := svc.Login("testpass", 24)
	if err != nil {
		t.Fatal(err)
	}
	var stored []byte
	if err := db.QueryRow("SELECT token_hash FROM sessions").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if string(stored) == r.SessionID || strings.Contains(string(stored), r.SessionID) {
		t.Fatal("the session row holds the cookie value")
	}
	if string(stored) != string(auth.SessionTokenSum(r.SessionID)) || len(stored) != 32 {
		t.Fatal("token_hash is not the SHA-256 of the token")
	}
	if _, err := svc.ValidateSessionActivity(r.SessionID); err != nil {
		t.Fatalf("the hashed session is refused: %v", err)
	}
	if _, err := svc.ValidateSession(string(stored)); err == nil {
		t.Fatal("the stored hash works as a token")
	}
	fresh, err := svc.ChangePassword(1, "testpass", "newpassword1", 24)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT token_hash FROM sessions").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if string(stored) != string(auth.SessionTokenSum(fresh)) {
		t.Fatal("the session made by a password change is not stored hashed")
	}
	if err := svc.Logout(fresh); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, "SELECT count(*) FROM sessions"); n != 0 {
		t.Fatal("logout did not delete the hashed row")
	}
}

// Twin of TestHashSessionToken: the stored sum is the standard SHA-256 test vector, and the old form's hex is it.
func TestSignIns_SessionTokenSum(t *testing.T) {
	const abc = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if got := auth.HashSessionToken("abc"); got != abc {
		t.Fatalf("HashSessionToken(abc) = %s", got)
	}
	if got := auth.SessionTokenSum("abc"); len(got) != 32 || got[0] != 0xba || got[31] != 0xad {
		t.Fatalf("SessionTokenSum(abc) = %x", got)
	}
}

func TestSignIns_OtherSignIns(t *testing.T) {
	setMs := func(db *sql.DB, col string, tok string, at time.Time) {
		if _, err := db.Exec("UPDATE sessions SET "+col+" = ? WHERE token_hash = ?", at.UnixMilli(), tokenHash(tok)); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name string
		idle time.Duration
		set  func(db *sql.DB, other string)
		want int
	}{
		{"another live sign-in is counted", 0, func(*sql.DB, string) {}, 1},
		{"an expired one is not", 0, func(db *sql.DB, other string) { setMs(db, "expires_at", other, time.Now().Add(-time.Hour)) }, 0},
		{"one idle past the limit is not", time.Hour, func(db *sql.DB, other string) {
			setMs(db, "last_used_at", other, time.Now().Add(-2*time.Hour))
		}, 0},
		{"one idle within the limit is", time.Hour, func(db *sql.DB, other string) {
			setMs(db, "last_used_at", other, time.Now().Add(-30*time.Minute))
		}, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc, _, db := idleSignIns(t, c.idle)
			me, _ := svc.Login("testpass", 24)
			other, _ := svc.Login("testpass", 24)
			c.set(db, other.SessionID)
			got, err := svc.OtherSignIns(me.SessionID)
			if err != nil || len(got) != c.want {
				t.Fatalf("got %v, %v; want %d", got, err, c.want)
			}
		})
	}
	t.Run("most recently used first, the caller left out, in UTC", func(t *testing.T) {
		svc, _, db := idleSignIns(t, 0)
		me, _ := svc.Login("testpass", 24)
		a, _ := svc.Login("testpass", 24)
		b, _ := svc.Login("testpass", 24)
		setMs(db, "last_used_at", a.SessionID, time.Now().Add(-time.Hour))
		bUsed := time.Now().Add(-time.Minute)
		setMs(db, "last_used_at", b.SessionID, bUsed)
		got, err := svc.OtherSignIns(me.SessionID)
		if err != nil || len(got) != 2 || !got[0].After(got[1]) {
			t.Fatalf("got %v, %v", got, err)
		}
		if got[0].Location() != time.UTC || got[0].UnixMilli() != bUsed.UnixMilli() {
			t.Fatalf("got %v, want %v in UTC", got[0], bUsed)
		}
	})
}

type failingSignInRow struct{ err error }

func (f failingSignInRow) Scan(...any) error { return f.err }

// A read that fails (the database's fault) is ErrSessionStore and never ends the session.
func TestSignIns_ValidateTransientReadFailureKeepsTheSession(t *testing.T) {
	db := signInDB(t)
	svc := NewSignIns(db)
	result, _ := svc.Login("testpass", 24)
	failOnce := true
	svc.rowHook = func(query string, args ...any) rowScanner {
		if failOnce {
			failOnce = false
			return failingSignInRow{errors.New("database is locked (5) (SQLITE_BUSY)")}
		}
		return db.QueryRow(query, args...)
	}
	if _, err := svc.ValidateSession(result.SessionID); !errors.Is(err, auth.ErrSessionStore) {
		t.Fatalf("a failed read: want ErrSessionStore, got %v", err)
	}
	if n := count(t, db, "SELECT count(*) FROM sessions"); n != 1 {
		t.Fatalf("the session row must stay: %d", n)
	}
	if _, err := svc.ValidateSession(result.SessionID); err != nil {
		t.Fatalf("the next read works: want the session valid, got %v", err)
	}
}

// The sign-in takes only the password and signs in the one admin, whatever its name.
func TestSignIns_LoginSignsInTheOneAdminWhateverItsName(t *testing.T) {
	db := signInDB(t)
	if _, err := db.Exec("UPDATE admin SET username = 'keeper'"); err != nil {
		t.Fatal(err)
	}
	svc := NewSignIns(db)
	res, err := svc.Login("testpass", 24)
	if err != nil {
		t.Fatalf("the admin's password didn't sign in: %v", err)
	}
	if _, err := svc.ValidateSession(res.SessionID); err != nil {
		t.Fatalf("the new sign-in doesn't work: %v", err)
	}
	if _, err := svc.Login("wrong", 24); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("a wrong password: %v, want ErrInvalidCredentials", err)
	}
}

// The temporary password the reset prints always signs in, and asks for a new one.
func TestSignIns_ResetPasswordSignsInWithTheTemporaryPassword(t *testing.T) {
	db := signInDB(t)
	temp, err := ResetAdminPassword(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	res, err := NewSignIns(db).Login(temp, 24)
	if err != nil || !res.MustChangePassword {
		t.Fatalf("the temporary password: %+v, %v", res, err)
	}
}

// Twin of TestSessionTimesInEveryStoredForm: the new form stores one form (whole milliseconds, UTC, the table
// takes no other: TestSignIns_NoSessionWithADamagedTime), compared as numbers. Live, expired and idle rows are
// kept, listed or pruned as moments.
func TestSignIns_SessionTimesAsMoments(t *testing.T) {
	db := signInDB(t)
	svc := NewSignIns(db)
	now := time.Date(2026, 11, 25, 4, 20, 0, 0, time.UTC)
	svc.SetClock(func() time.Time { return now })
	svc.SetIdleLimit(func() time.Duration { return 2 * time.Hour })
	rows := []struct {
		token          string
		expires, used  int64
		keep, inOthers bool
	}{
		{"live", now.Add(3 * time.Hour).UnixMilli(), now.Add(-30 * time.Minute).UnixMilli(), true, true},
		{"expired", now.Add(-10 * time.Minute).UnixMilli(), now.Add(-20 * time.Minute).UnixMilli(), false, false},
		{"idle", now.Add(5 * time.Hour).UnixMilli(), now.Add(-3 * time.Hour).UnixMilli(), false, false},
	}
	for _, r := range rows {
		addRawSession(t, db, r.token, r.expires, r.used)
	}
	others, err := svc.OtherSignIns("not-a-session")
	if err != nil {
		t.Fatal(err)
	}
	if len(others) != 1 || !others[0].Equal(now.Add(-30*time.Minute)) || others[0].Location() != time.UTC {
		t.Fatalf("OtherSignIns = %v, want the one live sign-in at %v", others, now.Add(-30*time.Minute))
	}
	if !sort.SliceIsSorted(others, func(i, j int) bool { return others[i].After(others[j]) }) {
		t.Fatalf("OtherSignIns not most recent first: %v", others)
	}
	if err := svc.CleanupExpiredSessions(); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if (sessionRows(t, db, r.token) == 1) != r.keep {
			t.Errorf("%s: kept=%v after cleanup, want %v", r.token, sessionRows(t, db, r.token) == 1, r.keep)
		}
	}
	if _, err := svc.ValidateSession("live"); err != nil {
		t.Errorf("a live session was refused: %v", err)
	}
}

// HOPS's own keys (the CSRF key, the helper-update key) are the sign-in's database's server_secrets rows (phase
// 3.12 b3a): made at random the first time, 32 bytes, the same one from then on, and still the same after a
// restart (a new SignIns on the same database).
func TestSignIns_ServerSecretMadeOnceAndKeptAcrossRestart(t *testing.T) {
	db := signInDB(t)
	first, err := NewSignIns(db).ServerSecret("csrf_hmac")
	if err != nil || len(first) != 32 {
		t.Fatalf("first: %d bytes, %v", len(first), err)
	}
	again, err := NewSignIns(db).ServerSecret("csrf_hmac")
	if err != nil || string(again) != string(first) {
		t.Fatalf("after a restart the key changed (%v)", err)
	}
	other, err := NewSignIns(db).ServerSecret("helper_update_hmac")
	if err != nil || len(other) != 32 || string(other) == string(first) {
		t.Fatalf("a second name: %d bytes, %v", len(other), err)
	}
	if c := count(t, db, `SELECT count(*) FROM server_secrets`); c != 2 {
		t.Fatalf("%d rows, want 2", c)
	}
}

// A key row shorter than 32 bytes is refused, never used.
func TestSignIns_ServerSecretTooShortIsRefused(t *testing.T) {
	db := signInDB(t)
	if _, err := db.Exec(`INSERT INTO server_secrets (name, value, created_at) VALUES ('csrf_hmac', x'0102', 1)`); err != nil {
		t.Fatal(err)
	}
	if k, err := NewSignIns(db).ServerSecret("csrf_hmac"); err == nil {
		t.Fatalf("a 2-byte key was used: %x", k)
	}
}

// RenewSecretsAndSignOut deletes every key and every sign-in together; the next key asked for is a new one.
func TestSignIns_RenewSecretsAndSignOut(t *testing.T) {
	db := signInDB(t)
	s := NewSignIns(db)
	old, err := s.ServerSecret("csrf_hmac")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Login("testpass", 24); err != nil {
		t.Fatal(err)
	}
	if err := s.RenewSecretsAndSignOut(); err != nil {
		t.Fatal(err)
	}
	if c := count(t, db, `SELECT (SELECT count(*) FROM server_secrets) + (SELECT count(*) FROM sessions)`); c != 0 {
		t.Fatalf("%d keys and sign-ins left", c)
	}
	fresh, err := s.ServerSecret("csrf_hmac")
	if err != nil || string(fresh) == string(old) {
		t.Fatalf("the key wasn't renewed (%v)", err)
	}
}

// A renewal that can't finish changes nothing: the keys and sign-ins are all kept.
func TestSignIns_RenewSecretsAndSignOutIsAllOrNothing(t *testing.T) {
	db := signInDB(t)
	s := NewSignIns(db)
	if _, err := s.ServerSecret("csrf_hmac"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Login("testpass", 24); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER no_sign_out BEFORE DELETE ON sessions BEGIN SELECT RAISE(ABORT, 'refused'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.RenewSecretsAndSignOut(); err == nil {
		t.Fatal("a renewal that failed partway said it worked")
	}
	if c := count(t, db, `SELECT (SELECT count(*) FROM server_secrets) + (SELECT count(*) FROM sessions)`); c != 2 {
		t.Fatalf("%d keys and sign-ins left, want both kept", c)
	}
}
