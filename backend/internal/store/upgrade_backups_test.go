package store

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Phase 3.6b: the upgrade reads each old backup once, from a work copy: which picture each of its names was (its
// release's record) kept in HOPS's own record, its content print taken; no names are written into the user's file
// (which, since the owner's "Yes, clean them" of 2026-12-17, loses only its sign-ins: upgrade_clean_backups_test.go).
// One it can't read is listed and marked damaged, never silently.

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

func TestTheUpgradeWritesNoNamesIntoAnOldBackupAndKeepsWhichPictureEachNameWasInItsOwnRecord(t *testing.T) {
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v3_showcase_export.json")
	in.put("backups/"+oldStartup, anOldBackup(t, "v3.1.0", "startup", false, oldIconRow))
	const broken = "hops-backup-2026-01-03_03-04-05_startup.db"
	in.put("backups/"+broken, []byte("SQLite format 3\x00not really a database"))
	before, _, _, _ := backupFileDump(t, in.path("backups/"+oldStartup))
	in.mustUpgrade()

	// The user's file holds what it held (only its sign-ins go: the owner's "Yes, clean them"), and no names are
	// written into it (the controller's ruling on S9).
	file := in.path("backups/" + oldStartup)
	if after, _, _, _ := backupFileDump(t, file); after != before {
		t.Fatalf("the upgrade changed what the user's backup file holds:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	cleaned := mustRead(t, in.dir, "backups/"+oldStartup)
	if got := pictureNamesInOrNone(t, file); got != nil {
		t.Fatalf("names were written into the user's backup file: %v", got)
	}
	// The startup backup's record named icons/a.png's older version: kept in HOPS's own record of the backup.
	wantRows(t, in.db, `SELECT n.path || ' ' || n.picture_sha256 FROM backup_picture_names n JOIN backups b ON b.id = n.backup_id
WHERE b.file_name = '`+oldStartup+`'`, "icons/a.png "+fingerprint(oldVer))
	// Its size is its file's; its print is the one its download, added back, has.
	ctx := context.Background()
	s := NewBackupService(in.db, in.dir, NewPictures(in.path("pictures")), func() BackupKeep { return BackupKeep{Count: 5} })
	path, _, done, err := s.BuildArchive(ctx, oldStartup)
	if err != nil {
		t.Fatalf("BuildArchive: %v", err)
	}
	raw, err := os.ReadFile(path)
	done()
	if err != nil {
		t.Fatal(err)
	}
	downloaded := filepath.Join(t.TempDir(), "hops.db")
	if err := os.WriteFile(downloaded, zipEntries(t, raw)[archiveDBName], 0o600); err != nil {
		t.Fatal(err)
	}
	if got := pictureNamesIn(t, downloaded); len(got) != 1 || got[0] != "icons/a.png "+fingerprint(oldVer) {
		t.Fatalf("the names in the download: %v", got)
	}
	wantRows(t, in.db, `SELECT content_sha256 || ' ' || bytes || ' ' || (damaged_at IS NULL) FROM backups WHERE file_name = '`+oldStartup+`'`,
		printOfFile(t, downloaded)+" "+strconv.FormatInt(info.Size(), 10)+" 1")
	// The added backup's record named its own picture; the safety backup has no record: no names, still a print.
	if n := count(t, in.db, `SELECT count(*) FROM backups WHERE length(content_sha256) = 64`); n != 4 {
		t.Fatalf("%d of 4 backups have a print", n)
	}
	// The one that can't be read: listed as damaged, said in the listing; its file and cause are the line's technical
	// side (HOPS's log), never on screen (fix round 22).
	wantRows(t, in.db, `SELECT (damaged_at IS NOT NULL) || ' ' || (damage_detail <> '') FROM backups WHERE file_name = '`+broken+`'`, "1 1")
	if !listedWith(t, in.db, "Backups: your backup from {backup made} couldn't be read, so it is marked damaged and can't be restored", broken) {
		t.Fatalf("the unreadable backup isn't said: %q", listing(t, in.db))
	}
	if _, err := os.Stat(in.path("backups/" + upgradePrintWork)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the work copy is left: %v", err)
	}

	// Restoring that backup: its icon is the version it used, found by the name HOPS kept for it.
	if _, err := s.StageRestore(ctx, oldStartup, newHash); err != nil {
		t.Fatalf("StageRestore: %v", err)
	}
	applied, err := ApplyRestore(ctx, in.stopped(), "3.2.0", unreached)
	if err != nil || !applied.Applied() {
		t.Fatalf("ApplyRestore: %+v, %v", applied, err)
	}
	wantConverted(t, in.dir)
	live := openLiveDB(t, in.dir)
	if n := count(t, live, `SELECT count(*) FROM icons WHERE picture_sha256 = ?`, fingerprint(oldVer)); n != 1 {
		t.Fatal("the restored icon isn't the version the backup used")
	}
	if n := count(t, live, `SELECT count(*) FROM removed_pictures WHERE address LIKE '%icons/a.png'`); n != 0 {
		t.Fatal("the icon the backup named is listed as removed")
	}
	if !bytes.Equal(cleaned, mustRead(t, in.dir, "backups/"+oldStartup)) {
		t.Fatal("the restore rewrote the user's backup file")
	}
}

// A work copy a stopped try left in the backups folder is removed by the next try, never listed as a stray file.
func TestTheUpgradeRemovesTheWorkCopyAStoppedTryLeft(t *testing.T) {
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v3_showcase_export.json")
	in.put("backups/"+upgradePrintWork, []byte("an earlier try's copy"))
	in.mustUpgrade()
	if _, err := os.Stat(in.path("backups/" + upgradePrintWork)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the earlier try's work copy is left: %v", err)
	}
	for _, l := range listing(t, in.db) {
		if strings.Contains(l, "upgrade-print") {
			t.Fatalf("the work copy is listed: %q", l)
		}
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

// "Couldn't check" is not "damaged" (3.6b review S11): a backup whose check couldn't run at the upgrade is listed
// as usual, said in the listing, and never marked damaged; a restore whose check couldn't run is refused without
// marking the backup either.
func TestABackupHOPSCouldntCheckIsNeverMarkedDamaged(t *testing.T) {
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v3_showcase_export.json")
	in.put("backups/"+oldStartup, anOldBackup(t, "v3.1.0", "startup", false, oldIconRow))
	busy := errors.New("database is locked")
	uploadedCheckFails = func() error { return busy }
	in.mustUpgrade()
	uploadedCheckFails = nil
	wantRows(t, in.db, `SELECT (damaged_at IS NULL) || ' ' || length(content_sha256) FROM backups WHERE file_name = '`+oldStartup+`'`, "1 64")
	if !listedWith(t, in.db, "HOPS couldn't check your backup from {backup made} during the upgrade, so it is listed as usual, not marked damaged", oldStartup) {
		t.Fatalf("the unchecked backup isn't said: %q", listing(t, in.db))
	}

	// Its restore: the check can't run again, so it is refused, said, and still not marked.
	ctx := context.Background()
	s := NewBackupService(in.db, in.dir, NewPictures(in.path("pictures")), func() BackupKeep { return BackupKeep{Count: 5} })
	uploadedCheckFails = func() error { return busy }
	_, err := s.StageRestore(ctx, oldStartup, newHash)
	uploadedCheckFails = nil
	var p interface{ Plain() string }
	if err == nil || !errors.As(err, &p) || !strings.Contains(p.Plain(), "couldn't check the backup") {
		t.Fatalf("StageRestore: %v", err)
	}
	wantRows(t, in.db, `SELECT damaged_at IS NULL FROM backups WHERE file_name = '`+oldStartup+`'`, "1")
	if s.PendingRestore() {
		t.Fatal("a restore was staged")
	}
}

// Task 9.01 (A01-3): a backup file copied into the backups folder by hand, its name with a space and brackets, is listed
// by the upgrade like the others, and every button on its row works on it.
func TestABackupWithASpaceInItsNameWorksLikeTheOthersAfterTheUpgrade(t *testing.T) {
	ctx := context.Background()
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v3_showcase_export.json")
	const name = "hops-backup-2026-01-02_03-04-05_startup (1), été.db"
	in.put("backups/"+name, anOldBackup(t, "v3.1.0", "startup", false, oldIconRow))
	in.mustUpgrade()
	s := NewBackupService(in.db, in.dir, NewPictures(in.path("pictures")), func() BackupKeep { return BackupKeep{Count: 5} })
	if n := count(t, in.db, `SELECT count(*) FROM backups WHERE file_name = ?`, name); n != 1 {
		t.Fatal("the upgrade didn't list the backup")
	}
	if err := s.SetPinned(ctx, name, false); err != nil {
		t.Errorf("the pin: %v", err)
	}
	if _, _, done, err := s.BuildArchive(ctx, name); err != nil {
		t.Errorf("Download: %v", err)
	} else {
		done()
	}
	if _, err := s.StageRestore(ctx, name, "$2a$10$x"); err != nil {
		t.Errorf("Restore: %v", err)
	}
	if _, err := s.Delete(ctx, name); err != nil {
		t.Errorf("Delete: %v", err)
	}
	for _, bad := range []string{"../" + oldStartup, `..\hops-backup-x.db`, "hops.db", ""} {
		if _, err := s.ByName(ctx, bad); !errors.Is(err, ErrNotABackupName) {
			t.Errorf("ByName(%q) = %v, want it refused", bad, err)
		}
	}
}
