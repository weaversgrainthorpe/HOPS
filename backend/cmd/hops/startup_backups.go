package main

import (
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/version"
)

// openBackupManager is the one backup manager for dbPath (shared with the
// router), with every automatic clean-up held until the settings have been
// read (Number of backups kept): the backups taken before an upgrade's
// conversion come before the settings are opened, and a clean-up then would
// plan with the built-in 100, not the admin's number. api.NewRouter releases
// the hold, and SetStore holds it for good once the tables hold the backups.
func openBackupManager(dbPath string) *database.BackupManager {
	bm := database.SharedBackupManager(dbPath)
	bm.SetCleanupWait(time.Now().AddDate(100, 0, 0))
	return bm
}

// upgradeReason is the safety backup's reason before the upgrade to running:
// its release number ("pre-upgrade-to-3.2.0" for 3.2.0-dev.12.…).
func upgradeReason(running string) string {
	if r := version.Release(running); r != "" {
		return database.UpgradeReason(r)
	}
	return database.UpgradeReason(running)
}
