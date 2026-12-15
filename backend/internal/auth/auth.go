package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// Service handles authentication operations
type Service struct {
	db  *sql.DB
	now func() time.Time
	// idleLimit returns the idle sign-out limit (auth.session_idle_hours);
	// 0 or less means off.
	idleLimit func() time.Duration
	// rowHook replaces validate's read (tests only; nil in HOPS).
	rowHook func(query string, args ...any) rowScanner
}

// NewService creates a new auth service
func NewService(db *sql.DB) *Service {
	return &Service{db: db, now: time.Now, idleLimit: func() time.Duration { return 0 }}
}

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// SetIdleLimit sets where the idle sign-out limit is read from (the router
// passes the auth.session_idle_hours setting, read on every validation so a
// change applies at once).
func (s *Service) SetIdleLimit(f func() time.Duration) { s.idleLimit = f }

// touchEvery bounds how often an activity request rewrites last_used_at: at
// most once a minute per session, never on every request.
const touchEvery = time.Minute

// ErrSessionIdle: the session was not used for longer than the idle limit.
var ErrSessionIdle = errors.New("session idle too long")

// ErrSessionStore: HOPS couldn't read its sign-ins (the sessions or users table didn't answer). It says
// nothing about the session itself, so a caller must never treat it as "not signed in" (Task 162, H2).
var ErrSessionStore = errors.New("couldn't read the sign-ins from the database")

// LoginResult holds the result of a successful login
type LoginResult struct {
	SessionID          string
	MustChangePassword bool
}

// Password policy for a new password. The minimum is a length floor, not a
// complexity rule: HOPS has one admin and is meant for a LAN or behind an
// auth-aware proxy. The maximum
// is bcrypt's: it ignores (and x/crypto rejects) input past 72 bytes.
const (
	MinPasswordLength   = 8
	MaxPasswordBytes    = 72
	passwordHashingCost = bcrypt.DefaultCost // 10; checked by TestPasswordHashCost
)

// WrongPasswordText is what the admin is told when the password given at a sign-in is wrong: HOPS's sign-in
// box and the safe-mode page's sign-in alike. HOPS has one admin, so it says nothing about names.
const WrongPasswordText = "That password is wrong, so you aren't signed in. Check it and try again."

// Errors a caller may show the user as-is; any other error is internal.
var (
	ErrInvalidCredentials     = errors.New("invalid credentials")
	ErrInvalidCurrentPassword = errors.New("The current password is wrong. Nothing was changed.")
	ErrPasswordTooShort       = fmt.Errorf("The new password needs at least %d characters. Nothing was changed.", MinPasswordLength)
	ErrPasswordTooLong        = fmt.Errorf("The new password is too long: use at most %d characters (fewer if it has accents or emoji). Nothing was changed.", MaxPasswordBytes)
	ErrPasswordUnchanged      = errors.New("The new password must be different from the current one. Nothing was changed.")
)

// ValidateNewPassword applies the password policy: 8 to 72 characters, the
// maximum counted in bytes as bcrypt counts them. Twin of the browser's
// validateNewPassword (frontend/src/lib/utils/validation.ts); shared cases:
// backend/internal/auth/testdata/new_password_cases.json.
func ValidateNewPassword(newPassword string) error {
	if utf8.RuneCountInString(newPassword) < MinPasswordLength {
		return ErrPasswordTooShort
	}
	if len(newPassword) > MaxPasswordBytes {
		return ErrPasswordTooLong
	}
	return nil
}

// HashNewPassword applies the password policy to a new password and returns
// its hash, as Change password stores it: for a restore's new admin password
// (Task 187), set in the restored copy before it is put in place.
func HashNewPassword(newPassword string) (string, error) {
	if err := ValidateNewPassword(newPassword); err != nil {
		return "", err
	}
	h, err := bcrypt.GenerateFromPassword([]byte(newPassword), passwordHashingCost)
	if err != nil {
		return "", fmt.Errorf("failed to hash password: %w", err)
	}
	return string(h), nil
}

// TheAdmin picks HOPS's one admin from an older form's users table (R13: one admin, no way to add or rename
// one): the first user (the lowest id), whatever its name. That is the one the upgrade keeps (store's oldConv
// admin, which drops every other user), so it is the one rule for "the admin" of old data (tenet 12): the
// sign-in, the safe-mode page's sign-in, the forgotten-password reset and a restore's new password all use it,
// so a password set before the upgrade still signs in after it. The new form keeps its one admin row instead.
const TheAdmin = "FROM users ORDER BY id LIMIT 1"

// Login signs in the one admin with its password and creates a session. See LoginReplacing.
func (s *Service) Login(password string, lifetimeHours int) (LoginResult, error) {
	return s.LoginReplacing(password, lifetimeHours, "")
}

// LoginReplacing signs in HOPS's one admin (TheAdmin, whatever its name: an
// upgrader may have kept another name than "admin") with its password and
// creates a session with a fresh random id. The id is always new (never one
// the client supplied), and priorSessionID, the session the client presented
// with the login request if any, is deleted in the same transaction, so no
// pre-login session id survives a login (no session fixation).
//
// lifetimeHours controls how long the session row stays valid in the DB —
// it must match the cookie MaxAge the caller sets, otherwise a long-lived
// cookie can outlive its DB row (or vice versa) and the user gets kicked
// out at the shorter of the two. The caller derives this from the
// auth.session_lifetime_hours admin setting.
func (s *Service) LoginReplacing(password string, lifetimeHours int, priorSessionID string) (LoginResult, error) {
	var userID int
	var passwordHash string
	var mustChange int

	err := s.db.QueryRow(
		"SELECT id, password_hash, must_change_password "+TheAdmin,
	).Scan(&userID, &passwordHash, &mustChange)

	if err == sql.ErrNoRows {
		return LoginResult{}, ErrInvalidCredentials
	}
	if err != nil {
		return LoginResult{}, fmt.Errorf("database error: %w", err)
	}

	// Verify password
	if err := bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(password)); err != nil {
		return LoginResult{}, ErrInvalidCredentials
	}

	tx, err := s.db.Begin()
	if err != nil {
		return LoginResult{}, fmt.Errorf("failed to create session: %w", err)
	}
	defer tx.Rollback()
	if priorSessionID != "" {
		if _, err := tx.Exec("DELETE FROM sessions WHERE id = ?", HashSessionToken(priorSessionID)); err != nil {
			return LoginResult{}, fmt.Errorf("failed to end the previous session: %w", err)
		}
	}
	sessionID, err := insertSession(tx, userID, lifetimeHours, s.now())
	if err != nil {
		return LoginResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return LoginResult{}, fmt.Errorf("failed to create session: %w", err)
	}

	return LoginResult{
		SessionID:          sessionID,
		MustChangePassword: mustChange == 1,
	}, nil
}

// insertSession creates a session row with a fresh random id.
func insertSession(tx *sql.Tx, userID, lifetimeHours int, now time.Time) (string, error) {
	sessionID, err := NewSessionToken()
	if err != nil {
		return "", fmt.Errorf("failed to generate session: %w", err)
	}
	// Belt-and-braces: if a caller passes 0 or negative we still produce
	// a sane non-immediate-expiry row rather than handing back a session
	// the DB will reject on the very next request.
	if lifetimeHours <= 0 {
		lifetimeHours = 24
	}
	expiresAt := now.Add(time.Duration(lifetimeHours) * time.Hour)
	if _, err := tx.Exec(
		"INSERT INTO sessions (id, user_id, expires_at, last_used_at, token_hashed) VALUES (?, ?, ?, ?, 1)",
		HashSessionToken(sessionID), userID, dbTime(expiresAt), dbTime(now),
	); err != nil {
		return "", fmt.Errorf("failed to create session: %w", err)
	}
	return sessionID, nil
}

// MustChangePassword returns true if the user is required to change their password
func (s *Service) MustChangePassword(userID int) (bool, error) {
	var mustChange int
	err := s.db.QueryRow(
		"SELECT must_change_password FROM users WHERE id = ?",
		userID,
	).Scan(&mustChange)
	if err == sql.ErrNoRows {
		return false, fmt.Errorf("user %d not found", userID)
	}
	if err != nil {
		return false, fmt.Errorf("%w: %w", ErrSessionStore, err)
	}
	return mustChange == 1, nil
}

// ValidateSession checks that a session exists, is within its absolute
// lifetime and, when idle sign-out is on, was used recently enough. It does
// NOT count as activity: background reads (polling, the auth check, the
// public config's admin notices) use it, so they never keep a session alive.
func (s *Service) ValidateSession(sessionID string) (int, error) {
	return s.validate(sessionID, false)
}

// ValidateSessionActivity is ValidateSession for a request that counts as
// the admin using HOPS (see Router.authMiddleware): it also records the use,
// at most once a minute.
func (s *Service) ValidateSessionActivity(sessionID string) (int, error) {
	return s.validate(sessionID, true)
}

func (s *Service) validate(sessionID string, activity bool) (int, error) {
	stored := HashSessionToken(sessionID)
	// The values are read as they are stored and converted here, so a value
	// that won't convert is known to be the row's own damage; every error
	// from the query itself is the database's (ErrSessionStore) and never
	// ends a session (Task 162 follow-up, R1).
	var rawUser, rawExpires, rawLastUsed any
	err := s.readRow(
		"SELECT user_id, expires_at, last_used_at FROM sessions WHERE id = ?",
		stored,
	).Scan(&rawUser, &rawExpires, &rawLastUsed)

	if err == sql.ErrNoRows {
		return 0, fmt.Errorf("invalid session")
	}
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrSessionStore, err)
	}
	userID, uok := sessionInt(rawUser)
	expiresAt, eok := sessionTime(rawExpires)
	var lastUsed sql.NullTime
	lok := true
	if rawLastUsed != nil {
		lastUsed.Time, lok = sessionTime(rawLastUsed)
		lastUsed.Valid = lok
	}
	if !uok || !eok || !lok {
		// The database answered; the row's own values are damaged: end it.
		slog.Warn("a sign-in's stored values can't be read; ending it", "component", "auth")
		s.deleteSession(stored, "unreadable")
		return 0, fmt.Errorf("invalid session")
	}

	now := s.now()
	if now.After(expiresAt) {
		s.deleteSession(stored, "expired")
		return 0, fmt.Errorf("session expired")
	}
	if idle := s.idleLimit(); idle > 0 && lastUsed.Valid && now.Sub(lastUsed.Time) > idle {
		s.deleteSession(stored, "idle")
		return 0, ErrSessionIdle
	}

	// A row from before last_used_at existed counts from its first use; an
	// activity request refreshes the time at most once a minute.
	if !lastUsed.Valid || (activity && now.Sub(lastUsed.Time) >= touchEvery) {
		if _, err := s.db.Exec("UPDATE sessions SET last_used_at = ? WHERE id = ?", dbTime(now), stored); err != nil {
			// The request itself is fine; the cost is an earlier idle sign-out.
			slog.Warn("failed to record session use", "component", "auth", "error", err)
		}
	}

	return userID, nil
}

// rowScanner is what validate reads a session through (a *sql.Row; tests wrap it).
type rowScanner interface{ Scan(dest ...any) error }

// readRow runs a one-row query (a seam so a test can make the first read fail).
func (s *Service) readRow(query string, args ...any) rowScanner {
	if s.rowHook != nil {
		return s.rowHook(query, args...)
	}
	return s.db.QueryRow(query, args...)
}

// sessionInt converts a stored user id; false when it isn't a whole number.
func sessionInt(v any) (int, bool) {
	switch n := v.(type) {
	case int64:
		return int(n), true
	case int:
		return n, true
	case float64:
		if n == float64(int(n)) {
			return int(n), true
		}
	case string:
		if i, err := strconv.Atoi(n); err == nil {
			return i, true
		}
	case []byte:
		if i, err := strconv.Atoi(string(n)); err == nil {
			return i, true
		}
	}
	return 0, false
}

// sessionTime converts a stored session time, in any form HOPS has written (the driver's own, RFC 3339,
// SQLite's unmarked UTC), through the one reader (hopstime.Parse); false when it won't convert.
func sessionTime(v any) (time.Time, bool) {
	switch t := v.(type) {
	case time.Time:
		return t, true
	case string:
		return hopstime.Parse(t)
	case []byte:
		return hopstime.Parse(string(t))
	}
	return time.Time{}, false
}

// deleteSession deletes the row whose id is stored (the token's hash).
func (s *Service) deleteSession(stored, why string) {
	if _, err := s.db.Exec("DELETE FROM sessions WHERE id = ?", stored); err != nil {
		// Never log the session id or its hash. The session is refused
		// either way.
		slog.Warn("failed to delete session", "component", "auth", "reason", why, "error", err)
	}
}

// Logout removes a session
func (s *Service) Logout(sessionID string) error {
	_, err := s.db.Exec("DELETE FROM sessions WHERE id = ?", HashSessionToken(sessionID))
	return err
}

// ChangePassword verifies the current password, applies the password policy
// and stores the new hash. In the same transaction it ends EVERY session of
// the user, the caller's included, and creates one fresh session, whose id it
// returns: a session stolen before the change stops working, and the caller's
// own session id is rotated rather than kept (the caller sets the new cookie).
func (s *Service) ChangePassword(userID int, oldPassword, newPassword string, lifetimeHours int) (string, error) {
	var currentHash string
	err := s.db.QueryRow(
		"SELECT password_hash FROM users WHERE id = ?",
		userID,
	).Scan(&currentHash)

	if err != nil {
		return "", fmt.Errorf("user not found: %w", err)
	}

	// Verify old password
	if err := bcrypt.CompareHashAndPassword([]byte(currentHash), []byte(oldPassword)); err != nil {
		return "", ErrInvalidCurrentPassword
	}
	if err := ValidateNewPassword(newPassword); err != nil {
		return "", err
	}
	if newPassword == oldPassword {
		return "", ErrPasswordUnchanged
	}

	newHash, err := bcrypt.GenerateFromPassword([]byte(newPassword), passwordHashingCost)
	if err != nil {
		return "", fmt.Errorf("failed to hash password: %w", err)
	}

	tx, err := s.db.Begin()
	if err != nil {
		return "", fmt.Errorf("failed to update password: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(
		"UPDATE users SET password_hash = ?, must_change_password = 0 WHERE id = ?",
		newHash, userID,
	); err != nil {
		return "", fmt.Errorf("failed to update password: %w", err)
	}
	if _, err := tx.Exec("DELETE FROM sessions WHERE user_id = ?", userID); err != nil {
		return "", fmt.Errorf("failed to end sessions: %w", err)
	}
	sessionID, err := insertSession(tx, userID, lifetimeHours, s.now())
	if err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("failed to update password: %w", err)
	}
	return sessionID, nil
}

// HashSessionToken is how a session token is stored: the hex SHA-256 of the
// token. The cookie keeps the random token; the sessions table holds only
// this hash (and token_hashed = 1), so a copy of the database (a backup, a
// stolen file) holds nothing that signs in. Every lookup, update and delete
// hashes the presented token first. The token is 32 random bytes, so a plain
// SHA-256 is enough (no salt or slow hash needed), and a lookup by the hashed
// primary key leaks nothing useful through timing.
func HashSessionToken(token string) string {
	return hex.EncodeToString(SessionTokenSum(token))
}

// SessionTokenSum is the SHA-256 of a session token, as the new form's sessions table keeps it (token_hash, a
// BLOB): the one hash rule, of which HashSessionToken is the old form's hex text.
func SessionTokenSum(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// NewSessionToken makes a fresh random session token (32 random bytes, in hex): the cookie's value.
func NewSessionToken() (string, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes), nil
}

// dbTime is a session time as it is stored: UTC, RFC 3339 with a Z (tenet 13).
func dbTime(t time.Time) string { return hopstime.StampNano(t) }

// CleanupExpiredSessions removes all expired sessions: past their lifetime, or unused for longer than
// the idle limit. The times are compared as moments, never as text: rows from older HOPS versions
// are in another form (the server's own clock, with its offset), which a text comparison would misread.
// A row whose times can't be read is left for validate, which ends it (and says so) on its next use.
func (s *Service) CleanupExpiredSessions() error {
	rows, err := s.db.Query("SELECT id, expires_at, last_used_at FROM sessions")
	if err != nil {
		return err
	}
	now, idle := s.now(), s.idleLimit()
	var gone []string
	for rows.Next() {
		var id string
		var rawExpires, rawLastUsed any
		if err := rows.Scan(&id, &rawExpires, &rawLastUsed); err != nil {
			rows.Close()
			return err
		}
		expires, eok := sessionTime(rawExpires)
		if eok && now.After(expires) {
			gone = append(gone, id)
			continue
		}
		if idle > 0 && rawLastUsed != nil {
			if used, ok := sessionTime(rawLastUsed); ok && now.Sub(used) > idle {
				gone = append(gone, id)
			}
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range gone {
		if _, err := s.db.Exec("DELETE FROM sessions WHERE id = ?", id); err != nil {
			return err
		}
	}
	return nil
}

// StartCleanupRoutine starts a background goroutine that periodically cleans up expired sessions
// StartCleanupRoutine launches the session-expiry sweeper and returns
// a wait function the caller MUST invoke after closing `stop` and
// before closing the database. Without that wait, a cleanup tick
// in-flight when the process exits would issue a DELETE against an
// already-closed db.
func (s *Service) StartCleanupRoutine(interval time.Duration, stop <-chan struct{}) (wait func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		// Run cleanup immediately on start
		if err := s.CleanupExpiredSessions(); err != nil {
			// Log error but don't fail
			slog.Error("session cleanup error", "component", "auth", "error", err)
		}

		for {
			select {
			case <-ticker.C:
				if err := s.CleanupExpiredSessions(); err != nil {
					slog.Error("session cleanup error", "component", "auth", "error", err)
				}
			case <-stop:
				return
			}
		}
	}()
	return func() { <-done }
}

// ErrNoUser means the database has no admin to reset.
var ErrNoUser = errors.New("there is no user in the database")

// TempPasswordAlphabet leaves out characters that are easy to misread
// (0/O, 1/l/I) so a password read off a screen can be typed back.
const (
	TempPasswordAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789"
	TempPasswordLength   = 16
)

// NewTempPassword is a random temporary password from TempPasswordAlphabet, TempPasswordLength long: the one
// the forgotten-password reset prints.
func NewTempPassword() (string, error) {
	n := len(TempPasswordAlphabet)
	// Reject bytes past the largest multiple of n so every character is equally likely.
	limit := 256 - 256%n
	out := make([]byte, 0, TempPasswordLength)
	buf := make([]byte, 32)
	for len(out) < TempPasswordLength {
		if _, err := rand.Read(buf); err != nil {
			return "", fmt.Errorf("failed to generate a password: %w", err)
		}
		for _, b := range buf {
			if int(b) >= limit {
				continue
			}
			out = append(out, TempPasswordAlphabet[int(b)%n])
			if len(out) == TempPasswordLength {
				break
			}
		}
	}
	return string(out), nil
}

// ResetPassword is the forgotten-password recovery: it gives the admin (TheAdmin, the one the sign-in signs in)
// a new random temporary password (hashed like any password), requires a new one at the next sign-in, and
// ends every session. It touches only the database, so it also works while the server runs: sessions are
// checked against the database on every request, so none survives the delete.
func ResetPassword(db *sql.DB) (temp string, err error) {
	tx, err := db.Begin()
	if err != nil {
		return "", fmt.Errorf("failed to start the reset: %w", err)
	}
	defer tx.Rollback() // #nosec G104 -- no-op after Commit; on an error path the primary error is returned

	var id int
	err = tx.QueryRow("SELECT id " + TheAdmin).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoUser
	}
	if err != nil {
		return "", fmt.Errorf("failed to read the admin: %w", err)
	}

	temp, err = NewTempPassword()
	if err != nil {
		return "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(temp), passwordHashingCost)
	if err != nil {
		return "", fmt.Errorf("failed to hash the password: %w", err)
	}
	if _, err := tx.Exec(
		"UPDATE users SET password_hash = ?, must_change_password = 1 WHERE id = ?",
		string(hash), id,
	); err != nil {
		return "", fmt.Errorf("failed to set the password: %w", err)
	}
	if _, err := tx.Exec("DELETE FROM sessions"); err != nil {
		return "", fmt.Errorf("failed to end the sessions: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("failed to save the reset: %w", err)
	}
	return temp, nil
}

// OtherSignIns returns when each other live sign-in (not sessionID's) was
// last used, most recent first: for "Also affected" before a restart, a
// restore or a factory reset. Only what HOPS already keeps (last_used_at) is
// read; nothing new is recorded. A sign-in past its lifetime or its idle
// limit is not counted (it is signed out on its next request).
func (s *Service) OtherSignIns(sessionID string) ([]time.Time, error) {
	now := s.now()
	// Compared as moments in Go, never as text (rows from older versions are in another form).
	rows, err := s.db.Query("SELECT expires_at, last_used_at FROM sessions WHERE id <> ?", HashSessionToken(sessionID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	idle := s.idleLimit()
	out := []time.Time{}
	for rows.Next() {
		var rawExpires, rawLastUsed any
		if err := rows.Scan(&rawExpires, &rawLastUsed); err != nil {
			return nil, err
		}
		if expires, ok := sessionTime(rawExpires); !ok || !now.Before(expires) {
			continue // past its lifetime, or unreadable: ended on its next request
		}
		if rawLastUsed == nil {
			continue // never used since last_used_at existed: nothing to say about it
		}
		used, ok := sessionTime(rawLastUsed)
		if !ok {
			continue
		}
		if idle > 0 && now.Sub(used) > idle {
			continue
		}
		out = append(out, used.UTC())
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b time.Time) int { return b.Compare(a) })
	return out, nil
}
