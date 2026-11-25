package main

import (
	"database/sql"
	"log/slog"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// openBackupManager is the one backup manager for dbPath (shared with the
// router), with every clean-up held until the settings have been read
// (Number of backups kept, and the day's wait after the move to it, Task
// 172): the backups taken before an upgrade's conversion come before
// settings.New, and a clean-up then would plan with the built-in 100, not
// the admin's number. api.NewRouter sets the real wait.
func openBackupManager(dbPath string) *database.BackupManager {
	bm := database.SharedBackupManager(dbPath)
	bm.SetCleanupWait(time.Now().AddDate(100, 0, 0))
	return bm
}

// preMigrationBackupFunc is the backup taken before the stored config is
// converted (configdoc.MigrateWithBackup): "pre-v3-migration" for HOPS 2
// data, "pre-3.2-upgrade" for a 3.0/3.1 layout; rotation never deletes
// either. An identical existing copy is reused rather than taken again.
func preMigrationBackupFunc(bm *database.BackupManager, db *sql.DB) func(reason string) error {
	return func(reason string) error {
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
