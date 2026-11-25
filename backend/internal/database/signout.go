package database

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// The 3.2 upgrade signs everyone out once (owner decision, 2026-11-17).
//
// Before 3.2 a session row's id was the raw cookie token, and every backup
// held the sessions and server secrets. Converting those rows would keep
// working exactly the sign-ins that sit in old backups, on the HOPS computer
// and already downloaded. So the raw rows are deleted instead, and the server
// secrets (the CSRF and helper-update keys, also in old backups) are deleted
// once, the first time sessions.token_hashed is added. Both are made afresh
// on first use. The sign-in dialog says why, until the first sign-in after it.

// SignInNoticeText is what the sign-in dialog says after the 3.2 upgrade
// signed everyone out, until someone signs in.
const SignInNoticeText = "HOPS 3.2 signed everyone out once, so sign-ins kept in older backups can't be used. Sign in again."

// signInNoticeMarker is the once_markers row for that notice: "pending"
// until the first sign-in after the upgrade, then "done".
const signInNoticeMarker = "signed-out-for-3.2"

// signOutRawSessions, in one transaction: if sessions.token_hashed doesn't
// exist yet (the first 3.2 start on older data), adds it, deletes every
// server secret and arms the sign-in notice; then, on every start, deletes
// any session row that isn't hashed (token_hashed = 0: raw rows from before,
// or rows a downgraded older HOPS wrote). A second start deletes nothing new.
// Nothing is logged but counts.
func signOutRawSessions(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("failed to start the sign-in upgrade: %w", err)
	}
	defer tx.Rollback() // #nosec G104 -- no-op after Commit; on an error path the primary error is returned
	var has int
	if err := tx.QueryRow("SELECT COUNT(*) FROM pragma_table_info('sessions') WHERE name = 'token_hashed'").Scan(&has); err != nil {
		return fmt.Errorf("failed to read the sessions table: %w", err)
	}
	first := has == 0
	var secrets int64
	if first {
		if _, err := tx.Exec("ALTER TABLE sessions ADD COLUMN token_hashed INTEGER NOT NULL DEFAULT 0"); err != nil {
			return fmt.Errorf("failed to add sessions.token_hashed column: %w", err)
		}
		res, err := tx.Exec("DELETE FROM server_secrets")
		if err != nil {
			return fmt.Errorf("failed to renew the server secrets: %w", err)
		}
		secrets, _ = res.RowsAffected()
		if _, err := tx.Exec("INSERT OR REPLACE INTO once_markers (name, state, updated_at) VALUES (?, 'pending', "+hopstime.SQLNow+")", signInNoticeMarker); err != nil {
			return fmt.Errorf("failed to record the sign-in notice: %w", err)
		}
	}
	res, err := tx.Exec("DELETE FROM sessions WHERE token_hashed = 0")
	if err != nil {
		return fmt.Errorf("failed to end the sign-ins from before 3.2: %w", err)
	}
	ended, _ := res.RowsAffected()
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to save the sign-in upgrade: %w", err)
	}
	if first {
		slog.Warn("upgrade to 3.2: everyone is signed out once (sign-ins in older backups can no longer be used) and the server secrets are made afresh",
			"component", "auth", "sessions_ended", ended, "secrets_renewed", secrets)
	} else if ended > 0 {
		slog.Warn("ended sign-ins stored the old way (written by an older HOPS)", "component", "auth", "sessions_ended", ended)
	}
	return nil
}

// SignInNoticePending reports whether the sign-in dialog must still say why
// the 3.2 upgrade signed everyone out.
func SignInNoticePending(db *sql.DB) (bool, error) {
	var state string
	err := db.QueryRow("SELECT state FROM once_markers WHERE name = ?", signInNoticeMarker).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return state == "pending", nil
}

// ClearSignInNotice records that someone has signed in since the upgrade, so
// the notice is never shown again.
func ClearSignInNotice(db *sql.DB) error {
	_, err := db.Exec("UPDATE once_markers SET state = 'done', updated_at = "+hopstime.SQLNow+" WHERE name = ? AND state = 'pending'", signInNoticeMarker)
	return err
}

// ScrubLiveSignIns deletes every session and server secret from the open
// database. Run at start after a restore was applied: a restore staged by an
// older HOPS was not scrubbed when it was staged.
func ScrubLiveSignIns(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() // #nosec G104 -- no-op after Commit; on an error path the primary error is returned
	for _, table := range signInTables {
		if _, err := tx.Exec("DELETE FROM " + table); err != nil { // #nosec G202 -- table is one of the fixed names in signInTables
			return fmt.Errorf("could not delete the %s: %w", table, err)
		}
	}
	return tx.Commit()
}
