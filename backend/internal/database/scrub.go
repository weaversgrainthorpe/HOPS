package database

import (
	"database/sql"
	"fmt"
)

// Backups never hold anything that can be used to sign in (Task 61), nor an
// address from a file that HOPS hasn't checked and kept (Task 113). Every
// whole-database copy that HOPS keeps as a backup, gives out as a download,
// takes in as an upload or stages for a restore goes through scrubSignIns
// first.

// signInTables are the tables a backup never holds rows of: sessions (the
// sign-ins; stored hashed, but a row is still a sign-in's record) and
// server_secrets (the CSRF and helper-update keys, made afresh on first use).
var signInTables = []string{"sessions", "server_secrets"}

// scrubTempPrefix names the temporary copies made while a backup or a
// download is scrubbed, in the backups folder. They are never listed as
// backups, and a leftover one is swept at start (SweepStaleTempFiles).
const scrubTempPrefix = ".scrub-"

// scrubSignIns empties the sign-in tables of the database file at path, then
// VACUUMs it so the deleted rows' bytes are not left in free pages. The
// rollback journal is kept in memory, so nothing is written beside the file.
// It checks the tables are empty before it returns. Any error means the file
// may still hold sign-ins: the caller must not keep or send it. A variable so
// tests can make it fail.
var scrubSignIns = scrubSignInsFile

func scrubSignInsFile(path string) error {
	uri, err := sqliteFileURI(path, "")
	if err != nil {
		return err
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return fmt.Errorf("could not open the copy: %w", err)
	}
	defer db.Close() // #nosec G104 -- the success path closes explicitly and checks the error
	db.SetMaxOpenConns(1)

	var mode string
	if err := db.QueryRow("PRAGMA journal_mode=MEMORY").Scan(&mode); err != nil {
		return fmt.Errorf("could not open the copy: %w", err)
	}
	if mode != "memory" {
		return fmt.Errorf("could not open the copy for changes (journal mode %s)", mode)
	}
	if _, err := db.Exec("PRAGMA secure_delete=ON"); err != nil {
		return fmt.Errorf("could not open the copy for changes: %w", err)
	}
	for _, table := range signInTables {
		exists, err := tableExists(db, table)
		if err != nil {
			return err
		}
		if !exists {
			continue // an older database without that table holds none
		}
		if _, err := db.Exec("DELETE FROM " + table); err != nil { // #nosec G202 -- table is one of the fixed names in signInTables
			return fmt.Errorf("could not delete the %s: %w", table, err)
		}
	}
	if err := dropUncheckedFileNames(db); err != nil {
		return err
	}
	if _, err := db.Exec("VACUUM"); err != nil {
		return fmt.Errorf("could not compact the copy after removing the sign-ins: %w", err)
	}
	n, err := countSignIns(db)
	if err != nil {
		return err
	}
	if n != 0 {
		return fmt.Errorf("the copy still holds %d sign-in rows after removing them", n)
	}
	if n, err := countUncheckedFileNames(db); err != nil {
		return err
	} else if n != 0 {
		return fmt.Errorf("the copy still holds %d addresses from a file that were never checked", n)
	}
	if err := db.Close(); err != nil {
		return fmt.Errorf("could not finish writing the copy: %w", err)
	}
	return nil
}

// uncheckedFileWhere picks the file_sites rows a copy never holds: every
// address from an uploaded file that HOPS hasn't checked and kept
// (discovery.FileStateKept). A name not yet looked up, never looked up, whose
// lookup failed or that answered with no address may be a public site
// (someone's bookmarks): HOPS can't tell, so it isn't backed up. The live
// list keeps them, each with its reason, until a check sorts them.
const uncheckedFileWhere = `state <> 'kept'`

// dropUncheckedFileNames deletes the unchecked addresses from a copy (an
// older database without file_sites holds none).
func dropUncheckedFileNames(db *sql.DB) error {
	exists, err := tableExists(db, "file_sites")
	if err != nil || !exists {
		return err
	}
	if _, err := db.Exec("DELETE FROM file_sites WHERE " + uncheckedFileWhere); err != nil { // #nosec G202 -- a fixed list
		return fmt.Errorf("could not delete the addresses from a file that were never checked: %w", err)
	}
	return nil
}

func countUncheckedFileNames(db *sql.DB) (int, error) {
	exists, err := tableExists(db, "file_sites")
	if err != nil || !exists {
		return 0, err
	}
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM file_sites WHERE " + uncheckedFileWhere).Scan(&n); err != nil { // #nosec G202 -- a fixed list
		return 0, fmt.Errorf("could not count the addresses from a file: %w", err)
	}
	return n, nil
}

// countSignIns is how many rows the sign-in tables of db hold (a missing
// table holds none).
func countSignIns(db *sql.DB) (int, error) {
	total := 0
	for _, table := range signInTables {
		exists, err := tableExists(db, table)
		if err != nil {
			return 0, err
		}
		if !exists {
			continue
		}
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil { // #nosec G202 -- table is one of the fixed names in signInTables
			return 0, fmt.Errorf("could not count the %s: %w", table, err)
		}
		total += n
	}
	return total, nil
}

func tableExists(db *sql.DB, table string) (bool, error) {
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?", table).Scan(&n); err != nil {
		return false, fmt.Errorf("could not read the copy's tables: %w", err)
	}
	return n > 0, nil
}
