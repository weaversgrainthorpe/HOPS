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
// may still hold something it mustn't, and the caller must not keep or send it. Wired since phase
// 3.6a: every backup the store makes or gives out goes through it (database/scrub.go is the old code's, on its
// copy, until phase 3.12). Discovery's tables (phase 1.7) are data and kept, but a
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
	"backups": scrubEmpty, "backup_pictures": scrubEmpty, "backup_picture_names": scrubEmpty, "db_health": scrubEmpty,
	"notices": scrubInstallNotices, "notice_items": scrubWithParent, "upgrade_changes": scrubWithParent,
	"upgrade_change_moved": scrubWithParent, "once_done": scrubKeep,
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

// The keep (growth) rules (direction item 5b; owner: "Everything stored has a limit").
const (
	keepOneRow       = "one row (id 1), never more"
	keepUntilDeleted = "one row per thing the admin makes, until the admin deletes it"
	keepWithParent   = "one row per entry of its parent row, and goes with it (ON DELETE CASCADE)"
	keepLatestScan   = "only the latest scan or file check: a new one, or Clear, deletes every row first (ClearScan), so each list is bounded by what one scan finds"
)

// keepRules is every table's keep rule in a sentence, beside its scrub rule (TestEveryTableHasItsKeepRule
// fails for a table without one).
var keepRules = map[string]string{
	"dashboards":            keepUntilDeleted,
	"tabs":                  "one row per tab of a dashboard, until the admin deletes it; goes with its dashboard",
	"items":                 "one row per tile, note or folder on a tab, until the admin deletes it; goes with its tab or folder",
	"folders":               "one row per folder item, and goes with it",
	"link_tiles":            "one row per link tile item, and goes with it",
	"link_tile_up_codes":    keepWithParent,
	"note_tiles":            "one row per note item, and goes with it",
	"script_tiles":          "one row per script tile item, and goes with it",
	"picture_files":         "one row per picture file, kept only while an icon, background or backup uses it (the picture sweep)",
	"icons":                 "your icons until the admin deletes them; a built-in's thin row only while something uses it or it was changed",
	"backgrounds":           "your backgrounds until the admin deletes them; a built-in's thin row only while something uses it",
	"icon_categories":       "yours capped at MaxCategories; a built-in's thin row only while something of yours is in it",
	"background_categories": "yours capped at MaxCategories; a built-in's thin row only while something of yours is in it",
	"discovery_categories":  "yours capped at MaxCategories; a built-in's thin row only while something of yours is in it",
	"background_choices":    "at most one per dashboard, tab and folder, and goes with it",
	"slideshow_pictures":    keepWithParent,
	"tile_status":           "at most one row per link tile, the latest check only, and goes with its tile",
	"settings":              keepOneRow,
	"trusted_proxies":       "the list the admin sets, replaced whole each time, as the setting's own check allows",
	"syslog_certificates":   "one row per certificate the admin adds, until removed; cleared with the syslog server",
	"backups":               "one row per backup file; the rotation deletes the older unpinned ones",
	"backup_pictures":       keepWithParent,
	"backup_picture_names":  keepWithParent,
	"db_health":             keepOneRow,
	"notices":               "at most one per kind and subject, until the admin dismisses it",
	"notice_items":          "the list the notice's latest raise gave (replaced, never appended), and goes with the notice",
	"upgrade_changes":       "one row per line of the upgrade's listing (bounded by what one upgrade found, plus what couldn't be tidied after it), and goes with its notice when it is dismissed",
	"upgrade_change_moved":  "one row per item a folder made bigger at the upgrade pushed down, and goes with its listing line",
	"once_done":             "one row per one-time event HOPS's code names, so bounded by the code",
	"data_facts":            keepOneRow,
	"admin":                 keepOneRow,
	"sessions":              "one row per sign-in, until it expires (PruneSessions) or is signed out",
	"server_secrets":        "one row per name HOPS's code names, so bounded by the code",
	"version_check":         keepOneRow,
	"helpers":               "one row per paired computer, until the admin removes it (or its own remove after a failed install)",
	"helper_codes":          "pairing codes of the last hour: each mint deletes those past their hour",
	"helper_move_keys":      "at most one per helper, and goes with it",
	"picture_removals":      "one row per pass that removed something, until the admin deletes it; bounded by what the old data held",
	"removed_pictures":      keepWithParent,
	"removed_picture_uses":  keepWithParent,
	"detectors":             "yours capped at maxDetectorsOfYours; changed built-ins bounded by HOPS's own list; a thin row only while something uses it or it is switched off (bounded by HOPS's own list)",
	"detector_ports":        keepWithParent,
	"detector_rules":        keepWithParent,
	"scan":                  keepLatestScan,
	"scan_hosts":            keepLatestScan,
	"scan_results":          keepLatestScan,
	"scan_result_paths":     keepLatestScan,
	"scan_result_behind":    keepLatestScan,
	"scan_result_up_codes":  keepLatestScan,
	"scan_left_out":         keepLatestScan,
	"scan_gateway":          keepLatestScan,
	"scan_gateway_ports":    keepLatestScan,
	"scan_slow_hosts":       keepLatestScan,
	"scan_slow_host_ports":  keepLatestScan,
	"scan_file_entries":     keepLatestScan,
	"scan_warnings":         keepLatestScan,
}

// privateEntries picks the file-check entries a backup never holds.
var privateEntries = `file_group IN (` + sqlList(PrivateFileGroups) + `)`

// scrubEmptyOrder: children before parents, so no delete waits on a key.
var scrubEmptyOrder = []string{"removed_picture_uses", "removed_pictures", "picture_removals", "backup_picture_names", "backup_pictures",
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
