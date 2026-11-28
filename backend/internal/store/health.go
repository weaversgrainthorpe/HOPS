package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// The database's health (design §2.8): one row, db_health, carried across a restore. Today it is
// backups/.notices.json, beside the database so it never rolls back; carrying the row does the same.
// "Found by" is one choice (DamageFoundBy). A damaged database is a condition, worked out from this row
// each time it is shown, never stored as a notice (design §2.9).
//
// Keep rule: one row (id 1).

// Health is the one db_health row; the zero value is "never checked, not known to be damaged".
type Health struct {
	LastFullCheckAt int64  // 0: Check database has never run
	LastFullCheck   string // one of HealthChecks; "" with LastFullCheckAt 0
	DamagedAt       int64  // 0: not known to be damaged
	DamagedFoundBy  string // one of DamageFoundBy
	DamageDetail    string
}

const healthFailed = "couldn't record the database's health. Restart HOPS from Settings › Global settings; " +
	"if it keeps happening, restore a backup on Settings › Backups"

// ReadHealth is the database's health; a database with no row yet has never been checked.
func ReadHealth(ctx context.Context, q querier) (*Health, error) {
	var h Health
	err := q.QueryRowContext(ctx, `SELECT coalesce(last_full_check_at, 0), coalesce(last_full_check, ''),
  coalesce(damaged_at, 0), coalesce(damaged_found_by, ''), coalesce(damage_detail, '') FROM db_health WHERE id = 1`).
		Scan(&h.LastFullCheckAt, &h.LastFullCheck, &h.DamagedAt, &h.DamagedFoundBy, &h.DamageDetail)
	if errors.Is(err, sql.ErrNoRows) {
		return &Health{}, nil
	}
	if err != nil {
		return nil, failure("couldn't read the database's health. Reload the page; if it keeps happening, restart "+
			"HOPS from Settings › Global settings", "reading db_health", err)
	}
	return &h, nil
}

// RecordFullCheck records when Check database (the full check) last ran and how it went.
func RecordFullCheck(ctx context.Context, db *sql.DB, at int64, outcome string) error {
	return execHealth(ctx, db, "recording the full check", `INSERT INTO db_health (id, last_full_check_at, last_full_check)
VALUES (1, ?, ?) ON CONFLICT (id) DO UPDATE SET last_full_check_at = excluded.last_full_check_at,
  last_full_check = excluded.last_full_check`, at, outcome)
}

// RecordDatabaseDamage records that a check found the database damaged. Found again, the first time and
// the check that first found it stay (so "since" stays true; a full-check finding still makes the next
// start run the full check), and the latest detail is kept. A detail is required.
func RecordDatabaseDamage(ctx context.Context, db *sql.DB, at int64, foundBy, detail string) error {
	if strings.TrimSpace(detail) == "" || at <= 0 {
		return failure(healthFailed, "recording damage", errors.New("no time or no detail"))
	}
	return execHealth(ctx, db, "recording damage", `INSERT INTO db_health (id, damaged_at, damaged_found_by, damage_detail)
VALUES (1, ?, ?, ?) ON CONFLICT (id) DO UPDATE SET damaged_at = coalesce(damaged_at, excluded.damaged_at),
  damaged_found_by = coalesce(damaged_found_by, excluded.damaged_found_by), damage_detail = excluded.damage_detail`,
		at, foundBy, detail)
}

// ClearDatabaseDamage records that the database is no longer known to be damaged (a check found it sound).
func ClearDatabaseDamage(ctx context.Context, db *sql.DB) error {
	return execHealth(ctx, db, "clearing damage",
		`UPDATE db_health SET damaged_at = NULL, damaged_found_by = NULL, damage_detail = NULL WHERE id = 1`)
}

func execHealth(ctx context.Context, db *sql.DB, step, q string, args ...any) error {
	if _, err := db.ExecContext(ctx, q, args...); err != nil {
		return failure(healthFailed, step, err)
	}
	return nil
}
