package database

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// The backgrounds list in a backup (Task 187, owner 2026-11-27: "Yes, include
// them"). The list of backgrounds and their categories is kept in a file
// beside the database (BackgroundsFile), not in it. Every backup carries a
// copy of that file in a table of its own (backgroundsTable), so downloads
// and uploads carry it too, and a restore puts it back at the next start
// (ApplyRestoredBackgrounds). A backup from before Task 187 has no such table:
// restoring it leaves the current list as it is, and a notice says so (R22).

// BackgroundsFile is the backgrounds list beside the database.
const BackgroundsFile = "backgrounds.json"

// backgroundsTable holds a backup's copy of the backgrounds list: present 0
// when there was no list file (only the built-in backgrounds).
const backgroundsTable = "hops_backup_backgrounds"

// ProblemRestoreBackgrounds: a restore didn't put the backgrounds list back
// (an older backup without one, or it couldn't be written). Dismissible.
const ProblemRestoreBackgrounds = "restore-backgrounds"

// RestoredBackgrounds is what a restore did with the backgrounds list.
type RestoredBackgrounds int

const (
	// BackgroundsRestored: the backup's list was put back.
	BackgroundsRestored RestoredBackgrounds = iota
	// BackgroundsKept: the backup holds no list, so the current one stayed.
	BackgroundsKept
)

func (bm *BackupManager) backgroundsPath() string {
	return filepath.Join(filepath.Dir(bm.dbPath), BackgroundsFile)
}

// addBackgroundsToCopy writes the current backgrounds list into the database
// copy at path. A list that is there but can't be read fails the backup.
func (bm *BackupManager) addBackgroundsToCopy(path string) error {
	present, data := 1, ""
	raw, err := os.ReadFile(bm.backgroundsPath())
	switch {
	case errors.Is(err, os.ErrNotExist):
		present = 0
	case err != nil:
		return fmt.Errorf("couldn't read the backgrounds list: %w", err)
	default:
		data = string(raw)
	}
	uri, err := sqliteFileURI(path, "")
	if err != nil {
		return err
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return fmt.Errorf("couldn't add the backgrounds list: %w", err)
	}
	defer db.Close() // #nosec G104 -- the success path closes explicitly and checks the error
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("CREATE TABLE IF NOT EXISTS " + backgroundsTable + " (id INTEGER PRIMARY KEY CHECK (id = 1), present INTEGER NOT NULL, data TEXT NOT NULL)"); err != nil {
		return fmt.Errorf("couldn't add the backgrounds list: %w", err)
	}
	if _, err := db.Exec("INSERT OR REPLACE INTO "+backgroundsTable+" (id, present, data) VALUES (1, ?, ?)", present, data); err != nil {
		return fmt.Errorf("couldn't add the backgrounds list: %w", err)
	}
	if err := db.Close(); err != nil {
		return fmt.Errorf("couldn't add the backgrounds list: %w", err)
	}
	return nil
}

// ApplyRestoredBackgrounds puts a just-restored backup's backgrounds list back
// (call it once, after a restore was applied, with the restored database
// open, before the server reads the list). The carried copy is then taken
// out of the live database. An older backup without one leaves the current
// list as it is; that, and a list that couldn't be written, is a notice.
func (bm *BackupManager) ApplyRestoredBackgrounds(db *sql.DB) (RestoredBackgrounds, error) {
	ok, err := tableExists(db, backgroundsTable)
	if err != nil {
		bm.recordRestoreBackgrounds("After the restore, HOPS couldn't read the backgrounds list from the restored data (" + plainerr.Reason(err) +
			"), so the list on Settings › Backgrounds stayed as it was")
		return BackgroundsKept, err
	}
	if !ok {
		bm.recordRestoreBackgrounds("The backup you restored was made before backups held the backgrounds list, so the list on Settings › Backgrounds " +
			"(your backgrounds and their categories) stayed as it was")
		return BackgroundsKept, nil
	}
	var present int
	var data string
	if err := db.QueryRow("SELECT present, data FROM " + backgroundsTable + " WHERE id = 1").Scan(&present, &data); err != nil {
		bm.recordRestoreBackgrounds("After the restore, HOPS couldn't read the backgrounds list from the restored data (" + plainerr.Reason(err) +
			"), so the list on Settings › Backgrounds stayed as it was")
		return BackgroundsKept, err
	}
	live := bm.backgroundsPath()
	if present == 0 {
		if err := os.Remove(live); err != nil && !os.IsNotExist(err) {
			bm.recordRestoreBackgrounds("After the restore, HOPS couldn't put the backgrounds list back (" + plainerr.Reason(err) +
				"), so the list on Settings › Backgrounds is still the one from before the restore")
			return BackgroundsKept, err
		}
	} else if err := writeFileDurable(live, []byte(data)); err != nil {
		bm.recordRestoreBackgrounds("After the restore, HOPS couldn't put the backgrounds list back (" + plainerr.Reason(err) +
			"), so the list on Settings › Backgrounds is still the one from before the restore")
		return BackgroundsKept, err
	}
	if _, err := db.Exec("DROP TABLE " + backgroundsTable); err != nil {
		// The list is back; the copy left in the live database is replaced by
		// the next backup's own, so it changes nothing.
		slog.Warn("restore: couldn't remove the carried backgrounds list from the live database", "component", "backup", "error", err)
	}
	slog.Info("restore: the backgrounds list was put back", "component", "backup", "present", present == 1)
	return BackgroundsRestored, nil
}

func (bm *BackupManager) recordRestoreBackgrounds(reason string) {
	slog.Warn("restore: the backgrounds list wasn't put back", "component", "backup", "reason", reason)
	bm.mu.Lock()
	defer bm.mu.Unlock()
	bm.restoreBackgrounds = &BackupProblem{Kind: ProblemRestoreBackgrounds, At: time.Now(), Reason: reason}
	bm.saveNoticesLocked()
}
