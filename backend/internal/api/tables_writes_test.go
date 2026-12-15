package api

import (
	"net/http"
	"testing"
)

// Phase 3.12 b4a: the backup before each change (tablesChange) is at least what released 3.1.0 backed up first, and
// takes none where 3.1.0 took none. 3.1.0 took its "pre-config-update" backup (updateDocWithBackup, preUpdateBackup)
// before creating, saving, deleting and reordering dashboards, Move to / Copy to, Discovery's add of found services
// (then POST /api/discovery/scans/{id}/promote) and an import; a factory reset and a restore made their own safety
// backup ("pre-factory-reset", "pre-restore"), as the store's do now (never a second one here). It took none for a
// setting, a dashboard's own settings, a backup's own change, or Check database.
func TestBackupBeforeChangeMatchesRelease310(t *testing.T) {
	backedUp := [][2]string{
		{http.MethodPost, "/api/dashboards"},                // create
		{http.MethodPut, "/api/dashboards/home"},            // Save
		{http.MethodDelete, "/api/dashboards/home"},         // delete
		{http.MethodPut, "/api/dashboards/order"},           // reorder
		{http.MethodPost, "/api/dashboards/transfer"},       // Move to / Copy to
		{http.MethodPost, "/api/discovery/scan/add"},        // Discovery's add (3.1.0: …/scans/{id}/promote)
		{http.MethodPost, "/api/config/import"},             // import
		{http.MethodPost, "/api/dashboards/delete"},         // since 3.1.0: delete several
		{http.MethodPost, "/api/dashboards/home/duplicate"}, // since 3.1.0: duplicate
		{http.MethodPost, "/api/dashboards/transfer/undo"},  // since 3.1.0: Undo of Move to / Copy to
	}
	for _, mp := range backedUp {
		if !tablesChange(mp[0], mp[1]) {
			t.Errorf("%s %s: 3.1.0 (or the change it grew into) backed up first; it must still", mp[0], mp[1])
		}
	}
	notHere := [][2]string{
		{http.MethodPost, "/api/config/reset"},                                       // its own pinned safety backup (store.FactoryReset)
		{http.MethodPost, "/api/backups/hops-backup-2026-01-01_00-00-00_startup.db"}, // restore: its own "pre-restore"
		{http.MethodPut, "/api/settings/backup.count"},                               // a setting
		{http.MethodDelete, "/api/settings/backup.count"},
		{http.MethodPost, "/api/syslog/test"},
		{http.MethodPut, "/api/helpers/address"},
		{http.MethodPatch, "/api/helpers/abc123"}, // HOPS helpers (not in 3.1.0)
		{http.MethodDelete, "/api/helpers/abc123"},
		{http.MethodPost, "/api/backups"}, // Create backup
		{http.MethodPatch, "/api/backups/hops-backup-2026-01-01_00-00-00_startup.db"},
		{http.MethodDelete, "/api/backups/hops-backup-2026-01-01_00-00-00_startup.db"},
		{http.MethodPost, "/api/backups/check"},              // Check database
		{http.MethodPost, "/api/dashboards/home/edit-lease"}, // a mark in memory
		{http.MethodPost, "/api/discovery/scan"},             // the scan's own working data (owner, 2026-12-11, D1 "a")
		{http.MethodPost, "/api/auth/change-password"},
		{http.MethodPut, "/api/dashboards/home/settings"}, // a dashboard's own settings
	}
	for _, mp := range notHere {
		if tablesChange(mp[0], mp[1]) {
			t.Errorf("%s %s: 3.1.0 took no backup before it here; neither does this HOPS", mp[0], mp[1])
		}
	}
}
