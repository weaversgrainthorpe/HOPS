package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// SignIns is the admin's sign-in on the new form: the one admin row and the sessions table (design §2.10), with
// auth's errors and words (ErrInvalidCredentials, ErrSessionStore, ErrSessionIdle, the password policy). It
// lives here, not in auth, because the store uses auth's password rules (auth can't use the store back). Every moment is whole milliseconds, UTC, from
// HOPS's clock (tenet 13); SQL never makes one. The sign-in limit (failed sign-ins per minute) is the server's,
// in front of Login, and doesn't change here.
type SignIns struct {
	db  *sql.DB
	now func() int64
	// idleLimit is the idle sign-out limit (auth.session_idle_hours); 0 or less means off.
	idleLimit func() time.Duration
	// rowHook replaces validate's read (tests only; nil in HOPS).
	rowHook func(query string, args ...any) rowScanner
}

// AdminID is the one admin's id: the admin row's, and what ValidateSession hands back for MustChangePassword
// and ChangePassword (the callers' shape from the old form's users table).
const AdminID = 1

// signInTouchEvery bounds how often an activity request rewrites last_used_at: at most once a minute per
// session, never on every request.
const signInTouchEvery = int64(time.Minute / time.Millisecond)

// NewSignIns is the sign-in service on db (the new form). Idle sign-out is off until SetIdleLimit.
func NewSignIns(db *sql.DB) *SignIns {
	return &SignIns{db: db, now: hopstime.NowMillis, idleLimit: func() time.Duration { return 0 }}
}

// SetClock replaces the clock (tests).
func (s *SignIns) SetClock(now func() time.Time) { s.now = func() int64 { return now().UnixMilli() } }

// SetIdleLimit sets where the idle sign-out limit is read from (read on every check, so a change applies at once).
func (s *SignIns) SetIdleLimit(f func() time.Duration) { s.idleLimit = f }

// idleMs is the idle limit in milliseconds; 0 when off.
func (s *SignIns) idleMs() int64 {
	if d := s.idleLimit(); d > 0 {
		return d.Milliseconds()
	}
	return 0
}

// Login signs in the one admin with its password and makes a session. See LoginReplacing.
func (s *SignIns) Login(password string, lifetimeHours int) (auth.LoginResult, error) {
	return s.LoginReplacing(password, lifetimeHours, "")
}

// LoginReplacing signs in HOPS's one admin (whatever its name) with its password and makes a session with a
// fresh random token. The token is always new, and priorSessionID, the session presented with the sign-in if
// any, is deleted in the same transaction, so no token from before a sign-in survives it (no session fixation).
// lifetimeHours must match the cookie's MaxAge (the auth.session_lifetime_hours setting); 0 or less is 24.
func (s *SignIns) LoginReplacing(password string, lifetimeHours int, priorSessionID string) (auth.LoginResult, error) {
	ctx := context.Background()
	a, err := ReadAdmin(ctx, s.db)
	if errors.Is(err, ErrNoAdmin) {
		return auth.LoginResult{}, auth.ErrInvalidCredentials
	}
	if err != nil {
		return auth.LoginResult{}, fmt.Errorf("database error: %w", err)
	}
	if bcrypt.CompareHashAndPassword([]byte(a.PasswordHash), []byte(password)) != nil {
		return auth.LoginResult{}, auth.ErrInvalidCredentials
	}
	var token string
	err = inTxAs(ctx, s.db, factsWriteFailed, func(q querier) error {
		if priorSessionID != "" {
			if err := DeleteSession(ctx, q, auth.SessionTokenSum(priorSessionID)); err != nil {
				return err
			}
		}
		var err error
		token, err = s.addSession(ctx, q, lifetimeHours)
		return err
	})
	if err != nil {
		return auth.LoginResult{}, fmt.Errorf("failed to create session: %w", err)
	}
	return auth.LoginResult{SessionID: token, MustChangePassword: a.MustChangePassword}, nil
}

// NoPasswordYet says whether HOPS's admin has no password of their own yet: the fresh install's admin still has
// the password every install starts with ("admin", which everyone knows: auth.FreshAdminHash, the same in every
// release), or there is no admin at all. Then nothing may be changed by a sign-in from a page HOPS doesn't know
// the name of (the page for a name HOPS doesn't know: api's host_add_name.go), or a page from another website
// could sign in with it.
func NoPasswordYet(ctx context.Context, q querier) (bool, error) {
	a, err := ReadAdmin(ctx, q)
	if errors.Is(err, ErrNoAdmin) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return a.MustChangePassword && a.PasswordHash == auth.FreshAdminHash, nil
}

// addSession records a new sign-in with a fresh random token, used from now, expiring lifetimeHours on.
func (s *SignIns) addSession(ctx context.Context, q querier, lifetimeHours int) (string, error) {
	token, err := auth.NewSessionToken()
	if err != nil {
		return "", fmt.Errorf("failed to generate session: %w", err)
	}
	// A caller passing 0 or less still gets a usable session, never one refused on its next request.
	if lifetimeHours <= 0 {
		lifetimeHours = 24
	}
	now := s.now()
	expires := now + int64(lifetimeHours)*int64(time.Hour/time.Millisecond)
	if err := AddSession(ctx, q, auth.SessionTokenSum(token), now, expires); err != nil {
		return "", err
	}
	return token, nil
}

// MustChangePassword says whether the admin must choose a new password (the fresh admin, or after a reset).
// A database that doesn't answer is auth.ErrSessionStore.
func (s *SignIns) MustChangePassword(userID int) (bool, error) {
	if userID != AdminID {
		return false, fmt.Errorf("user %d not found", userID)
	}
	a, err := ReadAdmin(context.Background(), s.db)
	if errors.Is(err, ErrNoAdmin) {
		return false, fmt.Errorf("user %d not found", userID)
	}
	if err != nil {
		return false, fmt.Errorf("%w: %w", auth.ErrSessionStore, err)
	}
	return a.MustChangePassword, nil
}

// ValidateSession checks that a session exists, is within its lifetime and, when idle sign-out is on, was used
// recently enough. It does NOT count as activity: background reads (polling, the sign-in check, the admin
// notices) use it, so they never keep a session alive.
func (s *SignIns) ValidateSession(sessionID string) (int, error) { return s.validate(sessionID, false) }

// ValidateSessionActivity is ValidateSession for a request that counts as the admin using HOPS: it also records
// the use, at most once a minute.
func (s *SignIns) ValidateSessionActivity(sessionID string) (int, error) {
	return s.validate(sessionID, true)
}

func (s *SignIns) validate(sessionID string, activity bool) (int, error) {
	ctx := context.Background()
	stored := auth.SessionTokenSum(sessionID)
	// The table takes only whole numbers for its times (no damaged value can be stored), so every error from
	// the read is the database's (ErrSessionStore) and never ends a session.
	var expires, used int64
	err := s.readRow(`SELECT expires_at, last_used_at FROM sessions WHERE token_hash = ?`, stored).Scan(&expires, &used)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errors.New("invalid session")
	}
	if err != nil {
		return 0, fmt.Errorf("%w: %w", auth.ErrSessionStore, err)
	}
	now := s.now()
	if expires <= now { // the keep rule (SessionValid, PruneSessions): valid while expires_at > now
		s.endSession(ctx, stored, "expired")
		return 0, errors.New("session expired")
	}
	if idle := s.idleMs(); idle > 0 && now-used > idle {
		s.endSession(ctx, stored, "idle")
		return 0, auth.ErrSessionIdle
	}
	if activity && now-used >= signInTouchEvery {
		if err := TouchSession(ctx, s.db, stored, now); err != nil {
			// The request itself is fine; the cost is an earlier idle sign-out.
			slog.Warn("failed to record session use", "component", "auth", "error", err)
		}
	}
	return AdminID, nil
}

// readRow runs a one-row query (a seam so a test can make the first read fail).
func (s *SignIns) readRow(query string, args ...any) rowScanner {
	if s.rowHook != nil {
		return s.rowHook(query, args...)
	}
	return s.db.QueryRow(query, args...)
}

// endSession deletes the session whose token hash is stored. The session is refused either way.
func (s *SignIns) endSession(ctx context.Context, stored []byte, why string) {
	if err := DeleteSession(ctx, s.db, stored); err != nil {
		// Never log the token or its hash.
		slog.Warn("failed to delete session", "component", "auth", "reason", why, "error", err)
	}
}

// Logout ends a session.
func (s *SignIns) Logout(sessionID string) error {
	return DeleteSession(context.Background(), s.db, auth.SessionTokenSum(sessionID))
}

// ChangePassword checks the current password, applies the password policy and stores the new hash, clearing
// "must change". In the same transaction it ends EVERY session, the caller's included, and makes one fresh
// session, whose token it returns: a session stolen before the change stops working, and the caller's own is
// rotated (the caller sets the new cookie). A refused change changes nothing.
func (s *SignIns) ChangePassword(userID int, oldPassword, newPassword string, lifetimeHours int) (string, error) {
	ctx := context.Background()
	if userID != AdminID {
		return "", fmt.Errorf("user not found: user %d", userID)
	}
	a, err := ReadAdmin(ctx, s.db)
	if err != nil {
		return "", fmt.Errorf("user not found: %w", err)
	}
	if bcrypt.CompareHashAndPassword([]byte(a.PasswordHash), []byte(oldPassword)) != nil {
		return "", auth.ErrInvalidCurrentPassword
	}
	if err := auth.ValidateNewPassword(newPassword); err != nil {
		return "", err
	}
	if newPassword == oldPassword {
		return "", auth.ErrPasswordUnchanged
	}
	hash, err := auth.HashNewPassword(newPassword)
	if err != nil {
		return "", err
	}
	var token string
	err = inTxAs(ctx, s.db, factsWriteFailed, func(q querier) error {
		if err := SetAdmin(ctx, q, Admin{Username: a.Username, PasswordHash: hash}); err != nil {
			return err
		}
		if err := DeleteAllSessions(ctx, q); err != nil {
			return err
		}
		var err error
		token, err = s.addSession(ctx, q, lifetimeHours)
		return err
	})
	if err != nil {
		return "", fmt.Errorf("failed to update password: %w", err)
	}
	return token, nil
}

// CleanupExpiredSessions deletes the sessions past their lifetime and, when idle sign-out is on, those unused
// for longer than the limit.
func (s *SignIns) CleanupExpiredSessions() error {
	ctx := context.Background()
	now := s.now()
	if _, err := PruneSessions(ctx, s.db, now); err != nil {
		return err
	}
	if idle := s.idleMs(); idle > 0 {
		if _, err := PruneIdleSessions(ctx, s.db, now-idle); err != nil {
			return err
		}
	}
	return nil
}

// StartCleanupRoutine runs CleanupExpiredSessions at once and then every interval, until stop is closed. The
// caller MUST call the wait function it returns after closing stop and before closing the database, so a prune
// in flight never runs against a closed database.
func (s *SignIns) StartCleanupRoutine(interval time.Duration, stop <-chan struct{}) (wait func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		if err := s.CleanupExpiredSessions(); err != nil {
			// A failed prune only leaves ended sessions in the table: validate refuses them all the same.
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

// OtherSignIns is when each other live sign-in (not sessionID's) was last used, in UTC, most recent first: for
// "Also affected" before a restart, a restore or a factory reset. A sign-in past its lifetime or its idle limit
// is not counted (it is signed out on its next request).
func (s *SignIns) OtherSignIns(sessionID string) ([]time.Time, error) {
	rows, err := s.db.QueryContext(context.Background(), `SELECT expires_at, last_used_at FROM sessions WHERE token_hash <> ?`,
		auth.SessionTokenSum(sessionID))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }() // read-only; a read error is returned by rows.Err below
	now, idle := s.now(), s.idleMs()
	out := []time.Time{}
	for rows.Next() {
		var expires, used int64
		if err := rows.Scan(&expires, &used); err != nil {
			return nil, err
		}
		if expires <= now || (idle > 0 && now-used > idle) {
			continue
		}
		out = append(out, time.UnixMilli(used).UTC())
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b time.Time) int { return b.Compare(a) })
	return out, nil
}

// PasswordReset is what `hops reset-password` did: the temporary password, and, for data a released older HOPS left
// (OldForm set), the user name that HOPS's sign-in asks for (this HOPS's sign-in asks for the password only).
type PasswordReset struct {
	Temp     string
	Username string
	OldForm  OldForm
}

// ResetAdminPassword is the forgotten-password recovery (`hops reset-password`): it gives the admin a new random
// temporary password (hashed like any password), requires a new one at the next sign-in, and ends every session, in
// one transaction. It touches only the database, so it also works while HOPS runs.
//
// On the new form, new-form data with no admin row is a backup put back by hand (a backup holds no admin: Scrub),
// the steps of which end with this reset (DEPLOY.md › Database problems): the admin is made, named "admin" (as a
// restore names one).
//
// On data a released older HOPS left (2.x, 3.0, 3.1: an OldForm), it does what those releases' own command did
// (v3.0.1 and v3.1.0 internal/auth ResetPassword; owner, 2026-12-17, "3.2 sets the password"): the admin's users row
// takes the password, with must_change_password set, and the sessions go; nothing else is touched and nothing is
// converted, so the older HOPS can still use the data, and this one upgrades it at its next start. The admin is the
// first user (auth.TheAdmin), the one rule for every reader of old data.
//
// An empty database, or older data with no user, is auth.ErrNoUser; a form HOPS doesn't know (one no release made)
// is FindForm's *UpgradeFailure. Nothing is changed unless it returns the password.
func ResetAdminPassword(ctx context.Context, db *sql.DB) (PasswordReset, error) {
	form, err := FindForm(ctx, db)
	if err != nil {
		return PasswordReset{}, err
	}
	if form == FormEmpty {
		return PasswordReset{}, auth.ErrNoUser
	}
	temp, err := auth.NewTempPassword()
	if err != nil {
		return PasswordReset{}, err
	}
	hash, err := auth.HashNewPassword(temp)
	if err != nil {
		return PasswordReset{}, err
	}
	if form != FormNew {
		return resetOldAdmin(ctx, db, OldForm(form), temp, hash)
	}
	err = inTxAs(ctx, db, factsWriteFailed, func(q querier) error {
		name := auth.FreshAdminName
		a, err := ReadAdmin(ctx, q)
		switch {
		case err == nil:
			name = a.Username
		case !errors.Is(err, ErrNoAdmin):
			return err
		}
		if err := SetAdmin(ctx, q, Admin{Username: name, PasswordHash: hash, MustChangePassword: true}); err != nil {
			return err
		}
		return DeleteAllSessions(ctx, q)
	})
	if err != nil {
		return PasswordReset{}, err
	}
	return PasswordReset{Temp: temp}, nil
}

// resetOldAdmin is the reset on data in the older form form: the first user's password and must-change mark, and
// every sign-in ended, as the older release's own command did, in one transaction.
func resetOldAdmin(ctx context.Context, db *sql.DB, form OldForm, temp, hash string) (PasswordReset, error) {
	var name string
	err := inTxAs(ctx, db, factsWriteFailed, func(q querier) error {
		var id int64
		err := q.QueryRowContext(ctx, `SELECT id, username `+auth.TheAdmin).Scan(&id, &name)
		if errors.Is(err, sql.ErrNoRows) {
			return auth.ErrNoUser
		}
		if err != nil {
			return failure(factsWriteFailed, "reading the admin of the older data", err)
		}
		if _, err := q.ExecContext(ctx, `UPDATE users SET password_hash = ?, must_change_password = 1 WHERE id = ?`, hash, id); err != nil {
			return failure(factsWriteFailed, "setting the temporary password", err)
		}
		if _, err := q.ExecContext(ctx, `DELETE FROM sessions`); err != nil {
			return failure(factsWriteFailed, "ending every sign-in", err)
		}
		return nil
	})
	if err != nil {
		return PasswordReset{}, err
	}
	return PasswordReset{Temp: temp, Username: name, OldForm: form}, nil
}

// serverSecretSize is the length of each of HOPS's own keys; a shorter stored one is refused, never used.
const serverSecretSize = 32

// ServerSecret is HOPS's own key called name (the CSRF key, the helper-update key), kept in this database's
// server_secrets table: made at random the first time it is asked for, then the same one, across restarts too.
// The keys live with the sign-ins because renewing them signs everyone out with them (RenewSecretsAndSignOut). A
// key that can't be read or made is an error, never a stand-in key.
func (s *SignIns) ServerSecret(name string) ([]byte, error) {
	fresh := make([]byte, serverSecretSize)
	if _, err := rand.Read(fresh); err != nil {
		return nil, failure(factsWriteFailed, "making the server secret "+name, err)
	}
	key, err := ServerSecret(context.Background(), s.db, name, fresh, s.now())
	if err != nil {
		return nil, err
	}
	if len(key) < serverSecretSize {
		return nil, failure(factsReadFailed, "reading the server secret "+name,
			fmt.Errorf("it is %d bytes, want %d", len(key), serverSecretSize))
	}
	return key, nil
}

// RenewSecretsAndSignOut deletes every one of HOPS's own keys and every sign-in, together (see the store's
// RenewSecretsAndSignOut); each key is made afresh when next asked for.
func (s *SignIns) RenewSecretsAndSignOut() error {
	return RenewSecretsAndSignOut(context.Background(), s.db)
}
