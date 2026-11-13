package database

import (
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// The restore revision floor (the "restore ABA" case, configdoc/revisions.go).
//
// When a restore is staged, the highest dashboard revision of the current
// data is written next to the database (hops.db.restore-revision-floor). At
// the next start, once the restored data is in place and converted to this
// build's form, every restored dashboard's revision is raised past it
// (ApplyRevisionFloor), and the file is removed. So an editor left open on
// another device can never save over the restore because its old base
// revision happens to equal a restored one: its save is refused as "changed
// somewhere else" (and it keeps its draft).
//
// The floor is taken when the restore is staged; a write in the second
// between staging and the restart can raise a revision past it. That window
// is accepted: a restore is refused while any dashboard is being edited (the
// edit lease), and the confirmation says such writes are lost anyway.

// RevisionFloorSuffix is appended to the DB path for the restore's floor.
const RevisionFloorSuffix = ".restore-revision-floor"

func revisionFloorPath(dbPath string) string { return dbPath + RevisionFloorSuffix }

// writeRevisionFloor records the highest revision of db's current data for a
// staged restore. A current document that can't be read gives floor 0 (no
// editor can hold a revision of it), said in the log.
func writeRevisionFloor(db *sql.DB, dbPath string) error {
	floor := 0
	if db != nil {
		doc, err := configdoc.Load(db)
		if err != nil {
			slog.Warn("restore: the current dashboards can't be read, so their revisions can't be carried past the restore", "component", "backup", "error", err)
		} else {
			floor = configdoc.HighestRevision(doc)
		}
	}
	return writeFileDurable(revisionFloorPath(dbPath), []byte(strconv.Itoa(floor)))
}

// removeRevisionFloor removes the floor (fine if absent).
func removeRevisionFloor(dbPath string) error {
	if err := os.Remove(revisionFloorPath(dbPath)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// ApplyRevisionFloor raises every dashboard's revision past the floor a
// restore recorded (if one did), then removes the floor. It runs at start,
// after the stored config is in this build's form; the caller skips it when
// that conversion failed, so the floor waits for a start where it works.
// Without a floor it does nothing. It returns how many dashboards it raised.
// A failure leaves the floor in place for the next start.
func ApplyRevisionFloor(db *sql.DB, dbPath string) (int, error) {
	raw, err := os.ReadFile(revisionFloorPath(dbPath)) // #nosec G304 -- server-chosen path next to the database
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("can't read the restore's revision floor: %w", err)
	}
	floor, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || floor < 0 {
		return 0, fmt.Errorf("the restore's revision floor %s is not a number (%q)", revisionFloorPath(dbPath), string(raw))
	}
	doc, err := configdoc.Load(db)
	if err != nil {
		return 0, fmt.Errorf("can't read the restored dashboards to raise their revisions: %w", err)
	}
	n := configdoc.RaiseRevisions(doc, floor)
	if n > 0 {
		if err := configdoc.Save(db, doc); err != nil {
			return 0, fmt.Errorf("can't raise the restored dashboards' revisions: %w", err)
		}
	}
	if err := removeRevisionFloor(dbPath); err != nil {
		// Applying it again next start changes nothing (they are above it now).
		slog.Warn("restore: could not remove the revision floor; it is applied again (harmlessly) at the next start", "component", "backup", "error", err)
	}
	return n, nil
}
