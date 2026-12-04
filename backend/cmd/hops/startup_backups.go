package main

import (
	"database/sql"
	"fmt"
	"log/slog"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/version"
)

// openBackupManager is the one backup manager for dbPath (shared with the
// router), with every automatic clean-up held until the settings have been
// read (Number of backups kept): the backups taken before an upgrade's
// conversion come before the settings are opened, and a clean-up then would
// plan with the built-in 100, not the admin's number. api.NewRouter releases
// the hold on a normal start (the look-only preview keeps its own).
func openBackupManager(dbPath string) *database.BackupManager {
	bm := database.SharedBackupManager(dbPath)
	bm.SetCleanupWait(time.Now().AddDate(100, 0, 0))
	return bm
}

// upgradeBackup is what the start did about the safety backup before an
// upgrade (Task 199).
type upgradeBackup struct {
	// Reason is the backup's reason when one was due ("" when none was: a
	// fresh install, the same HOPS again, or an older one).
	Reason string
	// Taken: the backup was made (or an identical one was already there).
	Taken bool
	// Err: it was due and couldn't be made. Nothing is recorded, so the next
	// start tries again, and the conversions that need it are refused.
	Err error
	// Made: a new backup was made at this start (not an existing copy reused),
	// so it is this start's backup and the start-up backup is skipped.
	Made bool
}

// takeUpgradeBackup takes the pinned safety backup before an upgrade (owner,
// 2026-11-27: "change hops so it does do a safety backup before an upgrade"),
// on the database as Open left it, before anything is migrated or converted:
// when the data was last run by an older release than running's (owner,
// 2026-11-28: "Release number changes only": dev and test builds of one
// release are the same release), by a HOPS from before the record (none
// recorded), or by one HOPS can't tell (the record can't be read: a backup
// is taken, and a notice says why). A fresh install, the same release again,
// or an older one (a downgrade) takes none. Its one name (owner, 2026-11-28:
// "One name") is "pre-upgrade-to-<release number>"; when the data also needs
// a conversion it stands for that conversion's backup, so one upgrade makes
// one backup. A failure is said by the backup manager (a sticky notice for
// the whole run).
func takeUpgradeBackup(bm *database.BackupManager, db *sql.DB, running string) upgradeBackup {
	has, err := database.HasData(db)
	if err != nil {
		// Can't tell whether there is data: take the backup rather than skip
		// it (it fails, and says why, if the database can't be read).
		slog.Warn("couldn't tell whether there is data to protect before the upgrade; taking the safety backup", "component", "backup", "error", err)
		has = true
	}
	if !has {
		return upgradeBackup{} // a fresh install: nothing to protect
	}
	unknown := "" // what HOPS couldn't read or tell, as a clause (review 1, N2: it names which value)
	last, found, err := database.ReadVersionRan(db)
	switch {
	case version.Release(running) == "":
		unknown = fmt.Sprintf("couldn't tell whether this start is an upgrade: its own version, %q, isn't a HOPS version", running)
	case err != nil:
		unknown = "couldn't read which HOPS last used this data (" + plainerr.Reason(err) + ")"
	case !found:
		// Data from a HOPS before the record (3.2 and older): an upgrade.
	default:
		c, cerr := version.CompareRelease(running, last)
		if cerr != nil {
			unknown = fmt.Sprintf("couldn't tell which HOPS last used this data: the version it recorded, %q, isn't a HOPS version", last)
		} else if c <= 0 {
			return upgradeBackup{} // the same release again (any build of it), or an older one
		}
	}
	reason := upgradeReason(running)
	up := upgradeBackup{Reason: reason}
	path, existing, err := bm.CreateBackupUnlessCurrent(db, reason)
	switch {
	case err != nil:
		up.Err = err
		slog.Error("the safety backup before the upgrade failed; the conversions that need it are refused, and the next start tries again", "component", "backup", "reason", reason, "error", err)
	case existing:
		up.Taken = true
		slog.Info("the safety backup before the upgrade is already there and holds the same data; not taking another", "component", "backup", "reason", reason, "path", path)
	default:
		up.Taken, up.Made = true, true
		slog.Info("safety backup before the upgrade created (pinned)", "component", "backup", "reason", reason, "path", path, "from", last, "to", running)
	}
	if unknown != "" {
		what := "made a safety backup first, pinned in Settings › Backups"
		if up.Err != nil {
			what = "tried to make a safety backup first, but couldn't: another notice says why"
		}
		bm.RecordVersionNote(fmt.Sprintf("HOPS %s, so it treated this start as an upgrade and %s", unknown, what))
	}
	return up
}

// Both notes are whole sentences without the full stop: the notice adds when.

// recordVersionRan records running as the HOPS that last ran on the data,
// once the start's safety backup is made (or wasn't due). After a failed one
// nothing is recorded, so the next start tries again. A record that can't be
// written is said: the next start takes another backup.
func recordVersionRan(bm *database.BackupManager, db *sql.DB, up upgradeBackup, running string) {
	if up.Err != nil {
		return
	}
	if last, found, err := database.ReadVersionRan(db); err == nil && found && last == running {
		return // nothing changed (a restart of the same HOPS writes nothing)
	}
	if err := database.RecordVersionRan(db, running); err != nil {
		slog.Error("couldn't record which HOPS ran on this data; the next start takes another safety backup", "component", "backup", "error", err)
		bm.RecordVersionNote(fmt.Sprintf("HOPS couldn't note that version %s now uses this data (%s), so it makes another safety backup when it next starts", running, plainerr.Reason(err)))
	}
}

// upgradeReason is the safety backup's reason before the upgrade to running:
// its release number ("pre-upgrade-to-3.2.0" for 3.2.0-dev.12.…).
func upgradeReason(running string) string {
	if r := version.Release(running); r != "" {
		return database.UpgradeReason(r)
	}
	return database.UpgradeReason(running)
}

// preMigrationBackupFunc is the backup taken before the stored config is
// converted (configdoc.MigrateWithBackup: the move from HOPS 2, or a 3.0/3.1
// layout); rotation never deletes it. The safety backup this start took
// before the upgrade (up) stands for it: its failure refuses the conversion,
// as tenet 9 says. Otherwise (a conversion owed with no upgrade due, as after
// a conversion that failed once the start was recorded) one is taken under
// the same one name, an identical existing copy reused rather than taken again.
func preMigrationBackupFunc(bm *database.BackupManager, db *sql.DB, up upgradeBackup, running string) func(conversion string) error {
	return func(conversion string) error {
		reason := upgradeReason(running)
		if up.Reason != "" {
			if up.Err != nil {
				return up.Err
			}
			slog.Info("the safety backup before the upgrade, taken before anything changed, is the backup before the conversion", "component", "backup", "reason", up.Reason, "conversion", conversion)
			return nil
		}
		path, existing, err := bm.CreateBackupUnlessCurrent(db, reason)
		if err != nil {
			return err
		}
		if existing {
			slog.Info("backup before converting the stored config already exists and holds the same data; not taking another", "component", "backup", "reason", reason, "path", path)
			return nil
		}
		slog.Info("backup before converting the stored config created (kept by rotation)", "component", "backup", "reason", reason, "path", path)
		return nil
	}
}
