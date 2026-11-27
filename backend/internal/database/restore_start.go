package database

import (
	"database/sql"
	"log/slog"
)

// FinishRestoreAtStart is what a start does to the database it just opened when it applied a restore
// (main.go, after the migrations; Task 199 W7 made it one function, so a test runs the same steps):
// no sign-in or server secret may come back with it; the restored data goes through the one-time copy
// of outside pictures (Task 195), whatever its own marker says; and the backup's backgrounds list goes
// back (Task 187). Each failure is said (a notice), never only logged, except the marker's: should
// that write fail, the router still runs the pass at this start (RestoreAppliedThisStart).
func (bm *BackupManager) FinishRestoreAtStart(db *sql.DB) {
	// A restore staged by this HOPS was scrubbed when it was staged; one staged by an older HOPS
	// wasn't, so the live database is scrubbed here too.
	if err := ScrubLiveSignIns(db); err != nil {
		slog.Error("restore: could not remove the sign-ins that came with the restored data", "component", "backup", "error", err)
		bm.RecordSignInScrubFailure(err)
	}
	if err := MarkOutsidePicturesAfterRestore(db); err != nil {
		slog.Error("restore: could not mark the restored data for the one-time copy of outside pictures; it runs at this start only", "component", "backup", "error", err)
	}
	// An older backup without a backgrounds list leaves the current list, and a notice says so.
	if _, err := bm.ApplyRestoredBackgrounds(db); err != nil {
		slog.Error("restore: the backgrounds list wasn't put back", "component", "backup", "error", err)
	}
}
