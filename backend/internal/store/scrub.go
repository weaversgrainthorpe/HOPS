package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// The scrub (design §4.5; R17; decision 10; plan phase 1.6): what a backup copy never holds. Every
// whole-database copy HOPS keeps as a backup or gives out goes through Scrub first; an error means the copy
// may still hold something it mustn't, and the caller must not keep or send it. Unwired: today's
// database/scrub.go keeps running until phase 3.6. Discovery's tables (phase 1.7) are data and kept, but a
// file check's entries in the groups that may name a public site are deleted, as today (Task 142; review 1,
// ruling 2), and the check is marked so its page says so; TestEveryTableHasItsScrubRule fails for a table with
// no rule.

// The scrub's rules.
const (
	scrubKeep           = "kept: the data, rolled back by a restore"
	scrubEmpty          = "emptied"
	scrubInstallNotices = "notices about the install left out (carried instead); notices about the data and kinds this HOPS doesn't know kept"
	scrubUsedPictures   = "only the rows of the pictures the copy's own data uses (its icons and backgrounds need them)"
	scrubWithParent     = "kept with its parent row, and goes with it"
	scrubPrivateEntries = "kept, but the entries of the groups that may name a public site are deleted, as today (Task 142); the check is marked, so its page says those groups aren't in it"
)

// scrubRules is every table's rule. Emptied: sign-ins, secrets, pairing codes and the admin row (R17: backups
// hold nothing that can sign in or pair, not even the admin password; a restore asks for a new one), the status results
// (decision 10: a restored dashboard shows "not checked yet"), and the carried tables (they would be stale
// copies, and a restore replaces them).
var scrubRules = map[string]string{
	"dashboards": scrubKeep, "tabs": scrubKeep, "items": scrubKeep, "folders": scrubKeep, "link_tiles": scrubKeep,
	"link_tile_up_codes": scrubKeep, "note_tiles": scrubKeep, "script_tiles": scrubKeep,
	"picture_files": scrubUsedPictures, "icons": scrubKeep, "backgrounds": scrubKeep,
	"icon_categories": scrubKeep, "background_categories": scrubKeep, "discovery_categories": scrubKeep,
	"background_choices": scrubKeep, "slideshow_pictures": scrubKeep,
	"tile_status": scrubEmpty,
	"settings":    scrubKeep, "trusted_proxies": scrubKeep, "syslog_certificates": scrubKeep,
	"backups": scrubEmpty, "backup_pictures": scrubEmpty, "db_health": scrubEmpty,
	"notices": scrubInstallNotices, "notice_items": scrubWithParent, "once_done": scrubKeep,
	"data_facts": scrubKeep, "admin": scrubEmpty, "sessions": scrubEmpty, "server_secrets": scrubEmpty,
	"version_check": scrubEmpty,
	"helpers":       scrubKeep, "helper_codes": scrubEmpty, "helper_move_keys": scrubKeep,
	"picture_removals": scrubEmpty, "removed_pictures": scrubEmpty, "removed_picture_uses": scrubEmpty,
	"detectors": scrubKeep, "detector_ports": scrubKeep, "detector_rules": scrubKeep,
	"scan": scrubKeep, "scan_hosts": scrubKeep, "scan_results": scrubKeep, "scan_result_paths": scrubKeep,
	"scan_result_behind": scrubKeep, "scan_result_up_codes": scrubKeep,
	"scan_left_out": scrubKeep, "scan_gateway": scrubKeep, "scan_gateway_ports": scrubKeep, "scan_slow_hosts": scrubKeep,
	"scan_slow_host_ports": scrubKeep, "scan_file_entries": scrubPrivateEntries, "scan_warnings": scrubKeep,
}

// privateEntries picks the file-check entries a backup never holds.
var privateEntries = `grp IN (` + sqlList(PrivateFileGroups) + `)`

// scrubEmptyOrder: children before parents, so no delete waits on a key.
var scrubEmptyOrder = []string{"removed_picture_uses", "removed_pictures", "picture_removals", "backup_pictures",
	"backups", "db_health", "tile_status", "sessions", "server_secrets", "admin", "version_check", "helper_codes"}

const scrubFailed = "couldn't make the backup safe to keep (HOPS removes sign-ins and secrets from every backup), " +
	"so it wasn't kept. Try again; if it keeps happening, restart HOPS from Settings › Global settings"

// Scrub removes from the database copy at path what a backup never holds, then compacts it so the removed
// rows' bytes aren't left in free pages, and checks that they are gone.
func Scrub(ctx context.Context, path string) error {
	if _, err := os.Stat(path); err != nil {
		return failure(scrubFailed, "finding the copy", err) // never open (and so make) an empty file in its place
	}
	uri, err := database.SQLiteFileURI(path, "mode=rw&_pragma=foreign_keys(1)") // a "?" or "#" in a folder name stays a name
	if err != nil {
		return failure(scrubFailed, "naming the copy", err)
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return failure(scrubFailed, "opening the copy", err)
	}
	defer func() { _ = db.Close() }() // the success path closes it and checks the error
	db.SetMaxOpenConns(1)
	var mode string
	if err := db.QueryRowContext(ctx, `PRAGMA journal_mode=MEMORY`).Scan(&mode); err != nil {
		return failure(scrubFailed, "opening the copy", err)
	}
	if mode != "memory" {
		return failure(scrubFailed, "opening the copy", fmt.Errorf("journal mode %s", mode))
	}
	if _, err := db.ExecContext(ctx, `PRAGMA secure_delete=ON`); err != nil {
		return failure(scrubFailed, "opening the copy", err)
	}
	for _, t := range scrubEmptyOrder {
		if scrubRules[t] != scrubEmpty {
			return failure(scrubFailed, "emptying "+t, errors.New("not a table the scrub empties"))
		}
	}
	err = inTxAs(ctx, db, scrubFailed, func(q querier) error {
		for _, t := range scrubEmptyOrder {
			if _, err := q.ExecContext(ctx, `DELETE FROM `+t); err != nil {
				return failure(scrubFailed, "emptying "+t, err)
			}
		}
		if _, err := q.ExecContext(ctx, `DELETE FROM notices WHERE kind IN (`+sqlList(installKinds())+`)`); err != nil {
			return failure(scrubFailed, "removing the notices about the install", err)
		}
		if _, err := q.ExecContext(ctx, `DELETE FROM picture_files WHERE sha256 NOT IN (SELECT picture_sha256 FROM icons
  WHERE picture_sha256 IS NOT NULL UNION SELECT picture_sha256 FROM backgrounds WHERE picture_sha256 IS NOT NULL)`); err != nil {
			return failure(scrubFailed, "removing the pictures the copy doesn't use", err)
		}
		r, err := q.ExecContext(ctx, `DELETE FROM scan_file_entries WHERE `+privateEntries)
		if err != nil {
			return failure(scrubFailed, "removing the addresses from a file that may be public sites", err)
		}
		if n, err := r.RowsAffected(); err != nil {
			return failure(scrubFailed, "counting the addresses from a file removed", err)
		} else if n > 0 {
			if _, err := q.ExecContext(ctx, `UPDATE scan SET private_entries_left_out = 1 WHERE source = 'file'`); err != nil {
				return failure(scrubFailed, "marking the check's addresses as left out", err)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `VACUUM`); err != nil {
		return failure(scrubFailed, "compacting the copy", err)
	}
	// Checked after, so a rule that quietly removed nothing can't pass.
	checks := map[string]string{
		"the notices about the install": `SELECT count(*) FROM notices WHERE kind IN (` + sqlList(installKinds()) + `)`,
		"the pictures the copy doesn't use": `SELECT count(*) FROM picture_files WHERE sha256 NOT IN (SELECT picture_sha256 FROM icons
  WHERE picture_sha256 IS NOT NULL UNION SELECT picture_sha256 FROM backgrounds WHERE picture_sha256 IS NOT NULL)`,
		"the addresses from a file that may be public sites": `SELECT count(*) FROM scan_file_entries WHERE ` + privateEntries,
	}
	for _, t := range scrubEmptyOrder {
		checks[t] = `SELECT count(*) FROM ` + t
	}
	for what, q := range checks {
		var n int
		if err := db.QueryRowContext(ctx, q).Scan(&n); err != nil {
			return failure(scrubFailed, "checking "+what+" are gone", err)
		}
		if n != 0 {
			return failure(scrubFailed, "checking "+what+" are gone", fmt.Errorf("%d rows still there", n))
		}
	}
	if err := db.Close(); err != nil {
		return failure(scrubFailed, "finishing the copy", err)
	}
	return nil
}
