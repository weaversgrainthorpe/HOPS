package database

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"strconv"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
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
// The floor is taken when the restore is staged, and raised again at the next
// start from the outgoing database itself, just before the restore replaces
// it (RaiseFloorFromOutgoing), so a write in the second between staging and
// the restart is covered too.
//
// When neither the current dashboards at staging nor the outgoing database
// at start can be read, the floor is "unknown": the restore is applied
// without it, and that is said in the restore notice (ErrFloorUnknown).

// RevisionFloorSuffix is appended to the DB path for the restore's floor.
const RevisionFloorSuffix = ".restore-revision-floor"

// floorUnknown is the floor file's content when no revisions could be read.
const floorUnknown = "unknown"

// ErrFloorUnknown: the restore was applied, but the revisions from before it
// couldn't be read, so they couldn't be carried past it.
var ErrFloorUnknown = errors.New("the dashboards from before the restore couldn't be read, so their revisions couldn't be carried past it")

func revisionFloorPath(dbPath string) string { return dbPath + RevisionFloorSuffix }

// writeRevisionFloor records the highest revision of db's current data for a
// staged restore. A current document that can't be read gives "unknown"
// (RaiseFloorFromOutgoing may still read it at start; if not, the restore
// notice says so).
func writeRevisionFloor(db *sql.DB, dbPath string) error {
	content := floorUnknown
	if db != nil {
		doc, err := configdoc.Load(db)
		if err != nil {
			slog.Warn("restore: the current dashboards can't be read, so their revisions can't be carried past the restore", "component", "backup", "error", err)
		} else {
			content = strconv.Itoa(configdoc.HighestRevision(doc))
		}
	}
	return writeFileDurable(revisionFloorPath(dbPath), []byte(content))
}

// readFloor reads the floor file: (floor, known, present, error).
func readFloor(dbPath string) (int, bool, bool, error) {
	raw, err := os.ReadFile(revisionFloorPath(dbPath)) // #nosec G304 -- server-chosen path next to the database
	if os.IsNotExist(err) {
		return 0, false, false, nil
	}
	if err != nil {
		return 0, false, true, fmt.Errorf("can't read the restore's revision floor: %w", err)
	}
	text := strings.TrimSpace(string(raw))
	if text == floorUnknown {
		return 0, false, true, nil
	}
	floor, err := strconv.Atoi(text)
	if err != nil || floor < 0 {
		return 0, false, true, fmt.Errorf("the restore's revision floor %s is not a number (%q)", revisionFloorPath(dbPath), string(raw))
	}
	return floor, true, true, nil
}

// RaiseFloorFromOutgoing runs at start, before RecoverAndApplyRestore, when
// a restore is staged: the floor becomes max(floor, the outgoing database's
// highest revision), covering writes made after the restore was staged. The
// outgoing database is opened normally (its WAL holds those writes) and
// closed before the restore moves it aside. Anything it can't read keeps the
// floor as it is (logged; an unknown floor is said in the restore notice).
//
// It never creates or touches a database the restore's crash recovery has to
// judge: with a restore journal present (an apply was interrupted) or no
// hops.db (moved aside), it does nothing, and it opens hops.db with mode=rw,
// so SQLite never creates an empty one (that would turn a recovery that
// undoes itself into a refusal to start).
func RaiseFloorFromOutgoing(dbPath string) {
	if _, err := lstatFile(restoreswap.PendingRestorePath(dbPath)); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			// The staged restore can't be looked at: keep the floor taken when it was staged. The
			// apply that follows reads the same file, and its failure is shown as a notice.
			slog.Warn("restore: can't check the staged restore, so its revision floor is kept as staged", "component", "backup", "error", err)
		}
		return
	}
	if _, err := os.Lstat(restoreswap.RestoreJournalPath(dbPath)); err == nil {
		return // an interrupted apply: recoverInterrupted decides, untouched
	}
	if fi, err := os.Lstat(dbPath); err != nil || !fi.Mode().IsRegular() {
		return
	}
	floor, known, present, err := readFloor(dbPath)
	if err != nil || !present {
		return // ApplyRevisionFloor says what is wrong; no floor = a restore staged by an older build
	}
	uri, err := sqliteFileURI(dbPath, "mode=rw")
	if err != nil {
		slog.Warn("restore: can't open the outgoing database to read its revisions", "component", "backup", "error", err)
		return
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		slog.Warn("restore: can't open the outgoing database to read its revisions", "component", "backup", "error", err)
		return
	}
	db.SetMaxOpenConns(1)
	doc, lerr := configdoc.Load(db)
	if cerr := db.Close(); cerr != nil {
		slog.Warn("restore: closing the outgoing database", "component", "backup", "error", cerr)
	}
	if lerr != nil {
		slog.Warn("restore: the outgoing dashboards can't be read; keeping the floor taken when the restore was staged", "component", "backup", "error", lerr)
		return
	}
	high := configdoc.HighestRevision(doc)
	if known && high <= floor {
		return
	}
	if err := writeFileDurable(revisionFloorPath(dbPath), []byte(strconv.Itoa(high))); err != nil {
		slog.Warn("restore: can't raise the revision floor", "component", "backup", "error", err)
	}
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
	floor, known, present, err := readFloor(dbPath)
	if err != nil || !present {
		return 0, err
	}
	if !known {
		// Nothing to carry past: say so once (the notice), and don't retry.
		if rerr := removeRevisionFloor(dbPath); rerr != nil {
			slog.Warn("restore: could not remove the revision floor", "component", "backup", "error", rerr)
		}
		return 0, ErrFloorUnknown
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
