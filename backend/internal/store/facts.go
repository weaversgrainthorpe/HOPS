package store

import (
	"context"
	"database/sql"
	"errors"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"strings"
)

// One-row facts, the admin, sign-ins, secrets and the version check (design §2.10; plan phase 1.6).
// In use since phase 3.12 (b2, b3): signing in (the admin and sessions: SignIns), HOPS's secret keys (server_secrets:
// the CSRF key and the helper-update key) and the GitHub version check (version_check) are these tables' alone;
// no reader of the old form's users, sessions, server_secrets, version_check or last_run_version is left for them.
// An upgrade never carries a released HOPS's secret keys (oldtables.go; owner, 2026-11-17): the first start makes
// new ones.
//
// What a restore does with each (decision 10, R17): data_facts rolls back with the data (restoring an
// older HOPS's data means it is old, and it is converted); admin, sessions and server_secrets are never
// in a backup (scrub.go) — a restore writes the admin row from the new password it asks for; the version
// check's last answer is carried (carry.go).
//
// Keep rules: data_facts, admin and version_check are one row each (id 1); a session row goes when it
// expires (PruneSessions) or is signed out; server_secrets holds one row per name HOPS's code names.

// ErrNoDataFacts: the database has no data_facts row (it isn't converted, or is damaged).
var ErrNoDataFacts = errors.New("HOPS couldn't find which release last ran on this data")

// ErrNoAdmin: there is no admin row (a restore always writes one; its absence is a fault, never "no password").
var ErrNoAdmin = errors.New("HOPS has no admin account on this data")

const (
	factsReadFailed  = "couldn't read HOPS's own records. Restart HOPS from Settings › Global settings"
	factsWriteFailed = "couldn't write HOPS's own records. Restart HOPS from Settings › Global settings; if it " +
		"keeps happening, " + plainerr.DataFolderCheck
)

// DataFacts is the data_facts row.
type DataFacts struct {
	LastRunVersion        string // the release that last ran on this data (Task 199)
	StatusTrackingSinceAt int64  // when status tracking started
}

// ReadDataFacts is the data's facts; ErrNoDataFacts when there is no row.
func ReadDataFacts(ctx context.Context, q querier) (*DataFacts, error) {
	var f DataFacts
	err := q.QueryRowContext(ctx, `SELECT last_run_version, status_tracking_since_at FROM data_facts WHERE id = 1`).
		Scan(&f.LastRunVersion, &f.StatusTrackingSinceAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoDataFacts
	}
	if err != nil {
		return nil, failure(factsReadFailed, "reading data_facts", err)
	}
	return &f, nil
}

// WriteDataFacts writes the one data_facts row.
func WriteDataFacts(ctx context.Context, q querier, f DataFacts) error {
	if _, err := q.ExecContext(ctx, `INSERT INTO data_facts (id, last_run_version, status_tracking_since_at) VALUES (1, ?, ?)
ON CONFLICT (id) DO UPDATE SET last_run_version = excluded.last_run_version,
  status_tracking_since_at = excluded.status_tracking_since_at`, f.LastRunVersion, f.StatusTrackingSinceAt); err != nil {
		return failure(factsWriteFailed, "writing data_facts", err)
	}
	return nil
}

// RestartStatusTracking records that status tracking starts again at now: every tile's result was just emptied (a
// restore, a factory reset), so the Dead links page never claims failure history from before (R3). It runs in the
// transaction that empties them; a database with no data_facts row is a failure, never a quietly undated history.
func RestartStatusTracking(ctx context.Context, q querier, now int64) error {
	r, err := q.ExecContext(ctx, `UPDATE data_facts SET status_tracking_since_at = ? WHERE id = 1`, now)
	if err != nil {
		return failure(factsWriteFailed, "restarting status tracking", err)
	}
	if n, err := r.RowsAffected(); err != nil || n != 1 {
		return failure(factsWriteFailed, "restarting status tracking", errors.Join(ErrNoDataFacts, err))
	}
	return nil
}

// Admin is the one admin (R13).
type Admin struct {
	Username           string
	PasswordHash       string
	MustChangePassword bool
}

// ReadAdmin is the admin; ErrNoAdmin when there is no row.
func ReadAdmin(ctx context.Context, q querier) (*Admin, error) {
	var a Admin
	var must int
	err := q.QueryRowContext(ctx, `SELECT username, password_hash, must_change_password FROM admin WHERE id = 1`).
		Scan(&a.Username, &a.PasswordHash, &must)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoAdmin
	}
	if err != nil {
		return nil, failure(factsReadFailed, "reading the admin", err)
	}
	a.MustChangePassword = must == 1
	return &a, nil
}

// SetAdmin writes the one admin row. A password is required: "no password" is never an empty text.
func SetAdmin(ctx context.Context, q querier, a Admin) error {
	if _, err := q.ExecContext(ctx, `INSERT INTO admin (id, username, password_hash, must_change_password) VALUES (1, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET username = excluded.username, password_hash = excluded.password_hash,
  must_change_password = excluded.must_change_password`, a.Username, a.PasswordHash, boolInt(a.MustChangePassword)); err != nil {
		return failure(factsWriteFailed, "writing the admin", err)
	}
	return nil
}

// AddSession records a sign-in by its token's hash (never the token itself).
func AddSession(ctx context.Context, q querier, tokenHash []byte, at, expiresAt int64) error {
	if _, err := q.ExecContext(ctx, `INSERT INTO sessions (token_hash, created_at, last_used_at, expires_at) VALUES (?, ?, ?, ?)`,
		tokenHash, at, at, expiresAt); err != nil {
		return failure(factsWriteFailed, "recording a sign-in", err)
	}
	return nil
}

// SessionValid says whether the sign-in is there and hasn't expired at now.
func SessionValid(ctx context.Context, q querier, tokenHash []byte, now int64) (bool, error) {
	var n int
	if err := q.QueryRowContext(ctx, `SELECT count(*) FROM sessions WHERE token_hash = ? AND expires_at > ?`, tokenHash, now).
		Scan(&n); err != nil {
		return false, failure(factsReadFailed, "reading a sign-in", err)
	}
	return n == 1, nil
}

// TouchSession records that the sign-in was used at at.
func TouchSession(ctx context.Context, q querier, tokenHash []byte, at int64) error {
	if _, err := q.ExecContext(ctx, `UPDATE sessions SET last_used_at = ? WHERE token_hash = ?`, at, tokenHash); err != nil {
		return failure(factsWriteFailed, "recording a sign-in's use", err)
	}
	return nil
}

// DeleteSession signs one sign-in out.
func DeleteSession(ctx context.Context, q querier, tokenHash []byte) error {
	if _, err := q.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash); err != nil {
		return failure(factsWriteFailed, "signing out", err)
	}
	return nil
}

// DeleteAllSessions signs every browser out (a password change or a reset).
func DeleteAllSessions(ctx context.Context, q querier) error {
	if _, err := q.ExecContext(ctx, `DELETE FROM sessions`); err != nil {
		return failure(factsWriteFailed, "signing every browser out", err)
	}
	return nil
}

// PruneIdleSessions deletes the sign-ins last used before usedBefore (the idle sign-out), and says how many.
func PruneIdleSessions(ctx context.Context, q querier, usedBefore int64) (int64, error) {
	r, err := q.ExecContext(ctx, `DELETE FROM sessions WHERE last_used_at < ?`, usedBefore)
	if err != nil {
		return 0, failure(factsWriteFailed, "deleting unused sign-ins", err)
	}
	n, err := r.RowsAffected()
	if err != nil {
		return 0, failure(factsWriteFailed, "deleting unused sign-ins: reading how many went", err)
	}
	return n, nil
}

// PruneSessions deletes the sign-ins that expired by now (the keep rule), and says how many.
func PruneSessions(ctx context.Context, q querier, now int64) (int64, error) {
	r, err := q.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, now)
	if err != nil {
		return 0, failure(factsWriteFailed, "deleting expired sign-ins", err)
	}
	n, err := r.RowsAffected()
	if err != nil {
		return 0, failure(factsWriteFailed, "deleting expired sign-ins: reading how many went", err)
	}
	return n, nil
}

// ServerSecret is the secret called name, made from fresh the first time (the first one made is kept).
func ServerSecret(ctx context.Context, db *sql.DB, name string, fresh []byte, at int64) ([]byte, error) {
	if strings.TrimSpace(name) == "" || len(fresh) == 0 {
		return nil, failure(factsWriteFailed, "making a server secret", errors.New("no name or an empty secret"))
	}
	var out []byte
	err := inTxAs(ctx, db, factsWriteFailed, func(q querier) error {
		if _, err := q.ExecContext(ctx, `INSERT INTO server_secrets (name, value, created_at) VALUES (?, ?, ?) ON CONFLICT (name) DO NOTHING`,
			name, fresh, at); err != nil {
			return failure(factsWriteFailed, "making the server secret "+name, err)
		}
		if err := q.QueryRowContext(ctx, `SELECT value FROM server_secrets WHERE name = ?`, name).Scan(&out); err != nil {
			return failure(factsReadFailed, "reading the server secret "+name, err)
		}
		return nil
	})
	return out, err
}

// RenewSecretsAndSignOut deletes every server secret and every sign-in, in one transaction (a factory reset over
// damaged data: the damaged copy kept aside then holds only keys and sign-ins that no longer work). Each key is
// made afresh the next time it is asked for (ServerSecret). A failure changes nothing.
func RenewSecretsAndSignOut(ctx context.Context, db *sql.DB) error {
	return inTxAs(ctx, db, factsWriteFailed, func(q querier) error {
		if _, err := q.ExecContext(ctx, `DELETE FROM server_secrets`); err != nil {
			return failure(factsWriteFailed, "deleting the server secrets", err)
		}
		return DeleteAllSessions(ctx, q)
	})
}

// VersionCheck is the version check's last answer; the zero value is "never checked".
type VersionCheck struct {
	LastTryAt     int64
	LastTry       string // ok or failed
	FailureDetail string // the plain words the update check shows for the last try's failure
	LatestVersion string // from the last check that worked
	LatestURL     string
	LatestKnownAt int64
}

// ReadVersionCheck is the version check's last answer.
func ReadVersionCheck(ctx context.Context, q querier) (*VersionCheck, error) {
	var v VersionCheck
	err := q.QueryRowContext(ctx, `SELECT last_try_at, last_try, coalesce(failure_detail, ''), coalesce(latest_version, ''),
  coalesce(latest_url, ''), coalesce(latest_known_at, 0) FROM version_check WHERE id = 1`).
		Scan(&v.LastTryAt, &v.LastTry, &v.FailureDetail, &v.LatestVersion, &v.LatestURL, &v.LatestKnownAt)
	if errors.Is(err, sql.ErrNoRows) {
		return &VersionCheck{}, nil
	}
	if err != nil {
		return nil, failure(factsReadFailed, "reading the version check", err)
	}
	return &v, nil
}

// RecordVersionOK records a check that worked, and the latest release it found.
func RecordVersionOK(ctx context.Context, q querier, at int64, latest, url string) error {
	if _, err := q.ExecContext(ctx, `INSERT INTO version_check (id, last_try_at, last_try, latest_version, latest_url, latest_known_at)
VALUES (1, ?, 'ok', ?, ?, ?) ON CONFLICT (id) DO UPDATE SET last_try_at = excluded.last_try_at, last_try = 'ok',
  failure_detail = NULL, latest_version = excluded.latest_version, latest_url = excluded.latest_url,
  latest_known_at = excluded.latest_known_at`, at, latest, url, at); err != nil {
		return failure(factsWriteFailed, "recording the version check", err)
	}
	return nil
}

// RecordVersionFailed records a check that failed; the latest release from the last check that worked
// is kept, with when it was known, so the page can say how old it is.
func RecordVersionFailed(ctx context.Context, q querier, at int64, detail string) error {
	if strings.TrimSpace(detail) == "" {
		return failure(factsWriteFailed, "recording the version check", errors.New("a failure with no detail"))
	}
	if _, err := q.ExecContext(ctx, `INSERT INTO version_check (id, last_try_at, last_try, failure_detail) VALUES (1, ?, 'failed', ?)
ON CONFLICT (id) DO UPDATE SET last_try_at = excluded.last_try_at, last_try = 'failed',
  failure_detail = excluded.failure_detail`, at, detail); err != nil {
		return failure(factsWriteFailed, "recording the version check", err)
	}
	return nil
}
