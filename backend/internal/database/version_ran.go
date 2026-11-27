package database

import (
	"database/sql"
	"errors"
	"fmt"
)

// Which HOPS last ran on this data (Task 199): the last_run_version table's
// one row. Data an older HOPS left has no table (or no row) at all: that is
// "not recorded", which a start of this HOPS treats as an upgrade.

// ReadVersionRan is the version recorded in the database. found is false when
// none is recorded (no table, or no row); a record that can't be read is an
// error, never "not recorded".
func ReadVersionRan(db *sql.DB) (version string, found bool, err error) {
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'last_run_version'`).Scan(&n); err != nil {
		return "", false, fmt.Errorf("reading the database's tables: %w", err)
	}
	if n == 0 {
		return "", false, nil
	}
	err = db.QueryRow(`SELECT version FROM last_run_version WHERE id = 1`).Scan(&version)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", false, nil
	case err != nil:
		return "", false, fmt.Errorf("reading which HOPS last ran: %w", err)
	}
	return version, true, nil
}

// RecordVersionRan records version as the HOPS that last ran on this data.
func RecordVersionRan(db *sql.DB, version string) error {
	if _, err := db.Exec(`INSERT INTO last_run_version (id, version) VALUES (1, ?)
		ON CONFLICT (id) DO UPDATE SET version = excluded.version`, version); err != nil {
		return fmt.Errorf("recording which HOPS ran: %w", err)
	}
	return nil
}

// HasData reports whether the database holds data a HOPS made (its config
// table): false for a file just created by Open, so a fresh install takes no
// safety backup.
func HasData(db *sql.DB) (bool, error) {
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'config'`).Scan(&n); err != nil {
		return false, fmt.Errorf("reading the database's tables: %w", err)
	}
	return n > 0, nil
}
