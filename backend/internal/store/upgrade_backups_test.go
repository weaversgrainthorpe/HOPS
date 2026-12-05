package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Phase 3.6b: the upgrade reads each old backup once: the names of its pictures written into it (from its
// release's record), its content print taken; one it can't read is listed and marked damaged, never silently.

const oldIconRow = `INSERT INTO icons (id, name, icon, category_id, color, image_url, is_preset)
VALUES ('upload-1', 'Mine', '', 'containers', '', '/icons/a.png', 0)`

// printOfFile is the print a download of the backup file at path would have when added back (scrubbed first).
func printOfFile(t *testing.T, path string) string {
	t.Helper()
	tmp := filepath.Join(t.TempDir(), "copy.db")
	if err := copyTo(path, tmp); err != nil {
		t.Fatal(err)
	}
	if _, err := scrubAnyForm(context.Background(), tmp); err != nil {
		t.Fatal(err)
	}
	p, err := printOf(context.Background(), tmp)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func pictureNamesIn(t *testing.T, path string) []string {
	t.Helper()
	db, err := openCopyReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	return rowsText(t, db, `SELECT path || ' ' || sha256 FROM `+oldPictureNamesTable+` ORDER BY path`)
}

func TestTheUpgradeNamesEachOldBackupsPicturesInsideItAndTakesItsPrint(t *testing.T) {
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v3_showcase_export.json")
	in.put("backups/"+oldStartup, anOldBackup(t, "v3.1.0", "startup", false, oldIconRow))
	const broken = "hops-backup-2026-01-03_03-04-05_startup.db"
	in.put("backups/"+broken, []byte("SQLite format 3\x00not really a database"))
	in.mustUpgrade()

	// The startup backup's record named icons/a.png's older version: written inside the backup itself.
	file := in.path("backups/" + oldStartup)
	if got := pictureNamesIn(t, file); len(got) != 1 || got[0] != "icons/a.png "+fingerprint(oldVer) {
		t.Fatalf("the names inside the backup: %v", got)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	// Its print is the one its download, added back, would have; its size is the file's now.
	wantRows(t, in.db, `SELECT content_sha256 || ' ' || bytes || ' ' || (damaged_at IS NULL) FROM backups WHERE file_name = '`+oldStartup+`'`,
		printOfFile(t, file)+" "+strconv.FormatInt(info.Size(), 10)+" 1")
	// The added backup's record named its own picture; the safety backup has no record: no names, still a print.
	if n := count(t, in.db, `SELECT count(*) FROM backups WHERE length(content_sha256) = 64`); n != 4 {
		t.Fatalf("%d of 4 backups have a print", n)
	}
	// The one that can't be read: listed as damaged, said in the listing with the cause behind Details.
	wantRows(t, in.db, `SELECT (damaged_at IS NOT NULL) || ' ' || (damage_detail <> '') FROM backups WHERE file_name = '`+broken+`'`, "1 1")
	var said bool
	for _, l := range listing(t, in.db) {
		if strings.Contains(l, broken) && strings.Contains(l, "couldn't be read") && strings.Contains(l, "it can't be restored") {
			said = true
		}
	}
	if !said {
		t.Fatalf("the unreadable backup isn't said: %q", listing(t, in.db))
	}
	if _, err := os.Stat(in.path(upgradeBackupsWork)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the work folder is left: %v", err)
	}

	// Restoring that backup: its icon is the version it used, found by the name inside it.
	ctx := context.Background()
	s := NewBackupService(in.db, in.dir, NewPictures(in.path("pictures")), func() BackupKeep { return BackupKeep{Count: 5} })
	if _, err := s.StageRestore(ctx, oldStartup, newHash); err != nil {
		t.Fatalf("StageRestore: %v", err)
	}
	applied, err := ApplyRestore(ctx, in.dir, "3.2.0", unreached)
	if err != nil || !applied.Applied() || applied.Converted == nil {
		t.Fatalf("ApplyRestore: %+v, %v", applied, err)
	}
	live := openLiveDB(t, in.dir)
	if n := count(t, live, `SELECT count(*) FROM icons WHERE picture_sha256 = ?`, fingerprint(oldVer)); n != 1 {
		t.Fatal("the restored icon isn't the version the backup used")
	}
	if n := count(t, live, `SELECT count(*) FROM removed_pictures WHERE address LIKE '%icons/a.png'`); n != 0 {
		t.Fatal("the icon the backup named is listed as removed")
	}
}

// A stop after the commit, before the copies with their names are put in place: the next start puts them in place.
func TestTheNextStartPutsInPlaceTheBackupCopiesAStoppedUpgradeLeft(t *testing.T) {
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v3_showcase_export.json")
	upgradeStepForTest = func(s string, _ querier) error {
		if s == stepCommit {
			return errors.New("stopped")
		}
		return nil
	}
	_, err := in.upgrade()
	upgradeStepForTest = nil
	if err != nil {
		t.Fatal(err)
	}
	if got := pictureNamesInOrNone(t, in.path("backups/"+oldStartup)); got != nil {
		t.Fatalf("the copy was put in place before the stop: %v", got)
	}
	if _, err := os.Stat(in.path(upgradeBackupsWork + "/" + oldStartup)); err != nil {
		t.Fatalf("no copy waiting: %v", err)
	}
	if _, err := in.upgrade(); err != nil {
		t.Fatalf("the next start: %v", err)
	}
	if got := pictureNamesIn(t, in.path("backups/"+oldStartup)); len(got) != 1 {
		t.Fatalf("the names inside the backup after the next start: %v", got)
	}
	wantRows(t, in.db, `SELECT content_sha256 FROM backups WHERE file_name = '`+oldStartup+`'`, printOfFile(t, in.path("backups/"+oldStartup)))
	if _, err := os.Stat(in.path(upgradeBackupsWork)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the work folder is left: %v", err)
	}
}

// pictureNamesInOrNone is pictureNamesIn, nil when the backup has no names table.
func pictureNamesInOrNone(t *testing.T, path string) []string {
	t.Helper()
	db, err := openCopyReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if count(t, db, `SELECT count(*) FROM sqlite_master WHERE name = ?`, oldPictureNamesTable) == 0 {
		return nil
	}
	return rowsText(t, db, `SELECT path FROM `+oldPictureNamesTable)
}
