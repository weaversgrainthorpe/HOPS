package database

import (
	"database/sql"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// Task 195: the one-time copy of outside pictures runs when old data arrives. Its once_markers row
// says whether it has run on this data ("done") or must run at this start because a backup was
// restored ("restore"); no row means data from before it (an upgrade).
const (
	OutsidePicturesMarker  = "outside-pictures-pass"
	OutsidePicturesDone    = "done"
	OutsidePicturesRestore = "restore"
)

// MarkOutsidePicturesAfterRestore marks the restored data as needing the pass (main.go, right after a
// restore is applied, before anything else runs): a restored backup's own row never counts, and a stop
// before the pass runs leaves it still to do.
func MarkOutsidePicturesAfterRestore(db *sql.DB) error {
	_, err := db.Exec("INSERT OR REPLACE INTO once_markers (name, state, updated_at) VALUES (?, ?, "+hopstime.SQLNow+")",
		OutsidePicturesMarker, OutsidePicturesRestore)
	return err
}

// RestoreAppliedThisStart reports whether a restore was applied at this start (AfterRestore).
func (bm *BackupManager) RestoreAppliedThisStart() bool {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	return bm.restoreApplied
}
