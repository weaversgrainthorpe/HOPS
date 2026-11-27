package database

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Task 187: any backup can be pinned or unpinned. The kinds HOPS kept until
// you deleted them start pinned; the automatic ones start unpinned.

func listed(t *testing.T, bm *BackupManager) map[string]BackupInfo {
	t.Helper()
	list, err := bm.ListBackups()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]BackupInfo{}
	for _, b := range list {
		out[b.Name] = b
	}
	return out
}

func TestPinnedStartsByKind(t *testing.T) {
	bm := countManager(t, 3)
	writeOldBackups(t, bm, 1)
	writeKeptBackups(t, bm, 1)
	for name, b := range listed(t, bm) {
		if b.Pinned != IsProtectedBackup(name) {
			t.Errorf("%s: pinned %v, want %v", name, b.Pinned, IsProtectedBackup(name))
		}
		if b.Kind == "" {
			t.Errorf("%s: no kind", name)
		}
	}
}

func TestSetPinnedBothWays(t *testing.T) {
	bm := countManager(t, 3)
	writeOldBackups(t, bm, 1)
	writeKeptBackups(t, bm, 1)
	for name, b := range listed(t, bm) {
		if err := bm.SetPinned(name, !b.Pinned); err != nil {
			t.Fatalf("SetPinned(%s): %v", name, err)
		}
	}
	for name, b := range listed(t, bm) {
		if b.Pinned == IsProtectedBackup(name) {
			t.Errorf("%s: pin not changed", name)
		}
	}
	// And back again: only one mark is ever left beside a backup.
	for name, b := range listed(t, bm) {
		if err := bm.SetPinned(name, !b.Pinned); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(bm.backupDir, name)
		if isRegular(p+pinnedSuffix) && isRegular(p+unpinnedSuffix) {
			t.Errorf("%s has both marks", name)
		}
	}
	for name, b := range listed(t, bm) {
		if b.Pinned != IsProtectedBackup(name) {
			t.Errorf("%s: pin not changed back", name)
		}
	}
}

func TestSetPinnedRefusesAMissingBackup(t *testing.T) {
	bm := countManager(t, 3)
	writeOldBackups(t, bm, 1)
	if err := bm.SetPinned("hops-backup-2099-01-01_00-00-00Z_manual.db", true); !errors.Is(err, ErrBackupNotFound) {
		t.Fatalf("err = %v, want ErrBackupNotFound", err)
	}
	if err := bm.SetPinned("../x.db", true); !errors.Is(err, ErrInvalidBackupName) {
		t.Fatalf("err = %v, want ErrInvalidBackupName", err)
	}
}

// Deleting a backup takes its pin mark with it; a mark left by a backup
// deleted by hand is swept at the next start.
func TestPinMarksGoWithTheBackup(t *testing.T) {
	bm := countManager(t, 3)
	writeOldBackups(t, bm, 2)
	var names []string
	for name := range listed(t, bm) {
		names = append(names, name)
		if err := bm.SetPinned(name, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := bm.DeleteBackup(names[0]); err != nil {
		t.Fatal(err)
	}
	if isRegular(filepath.Join(bm.backupDir, names[0]+pinnedSuffix)) {
		t.Error("the pin mark outlived its backup")
	}
	if err := os.Remove(filepath.Join(bm.backupDir, names[1])); err != nil {
		t.Fatal(err)
	}
	if err := SweepStaleTempFiles(bm.dbPath); err != nil {
		t.Fatal(err)
	}
	if isRegular(filepath.Join(bm.backupDir, names[1]+pinnedSuffix)) {
		t.Error("an orphan pin mark wasn't swept")
	}
}

// The clean-up after a backup keeps every pinned one and the newest N others:
// an unpinned backup you made takes its turn.
func TestCleanupKeepsPinnedPlusNewestN(t *testing.T) {
	dbPath, db := initDB(t)
	bm := NewBackupManager(dbPath)
	bm.SetRetention(func() RetentionPolicy { return RetentionPolicy{Count: 3} })
	writeOldBackups(t, bm, 4) // start-up backups, an hour old
	writeKeptBackups(t, bm, 2)
	kept := listed(t, bm)
	var mine string
	for name, b := range kept {
		if b.Pinned {
			mine = name
			break
		}
	}
	if err := bm.SetPinned(mine, false); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Join(bm.backupDir, mine), old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := bm.CreateBackupWithDB(db, "startup"); err != nil {
		t.Fatal(err)
	}
	after := listed(t, bm)
	pinned, others := 0, 0
	for _, b := range after {
		if b.Pinned {
			pinned++
		} else {
			others++
		}
	}
	if pinned != 1 || others != 3 {
		t.Fatalf("after the clean-up: %d pinned, %d others; want 1 and 3", pinned, others)
	}
	if _, ok := after[mine]; ok {
		t.Error("the unpinned backup you made (older than the others) wasn't deleted in turn")
	}
}

// Clean up now's preview names the deleted pictures that go with the backups
// it deletes: those no other backup (nor the dashboards) uses (Task 187).
func TestPicturesFreedByTheCleanup(t *testing.T) {
	bm, dbPath := setupBackupTest(t)
	db := openDB(t, dbPath)
	bm.SetLiveDB(db)
	writeFile(t, bm.liveImagePath("icons", "kept.png"), "KEPT")
	setConfig(t, db, "/icons/kept.png")
	p, err := bm.CreateBackupWithDB(db, "startup")
	if err != nil {
		t.Fatal(err)
	}
	setConfig(t, db, "/icons/live.png")
	toAttic(t, bm, "icons", "kept.png", "KEPT")
	toAttic(t, bm, "icons", "live.png", "LIVE")
	none, err := bm.PicturesFreedBy(nil)
	if err != nil || len(none) != 0 {
		t.Fatalf("with nothing deleted, nothing goes: %+v %v", none, err)
	}
	got, err := bm.PicturesFreedBy([]string{filepath.Base(p)})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Kind != "icons" || len(got[0].Names) != 1 || got[0].Names[0] != "kept.png" || got[0].Size != 4 {
		t.Fatalf("freed %+v, want only kept.png", got)
	}
}

// Review F9: a backup pinned after a clean-up planned to delete it, but
// before the delete, is never deleted (the clean-up checks the pin again).
func TestPinWhileACleanupRunsKeepsTheBackup(t *testing.T) {
	dbPath, _ := initDB(t)
	bm := NewBackupManager(dbPath)
	bm.SetRetention(func() RetentionPolicy { return RetentionPolicy{Count: 3} })
	writeOldBackups(t, bm, 5)
	plan, err := bm.PlanCleanup()
	if err != nil || len(plan) == 0 {
		t.Fatalf("plan %v, %v", plan, err)
	}
	victim := plan[0].Name
	if err := bm.SetPinned(victim, true); err != nil {
		t.Fatal(err)
	}
	deleted, err := bm.deletePlanned(plan)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range deleted {
		if d == victim {
			t.Fatal("a backup pinned while the clean-up ran was deleted")
		}
	}
	if _, ok := listed(t, bm)[victim]; !ok {
		t.Fatal("the pinned backup is gone")
	}
}

// Review F10: a pin mark HOPS can't read keeps the backup as pinned (never
// deleted by HOPS), and the list says so (PinUnreadable), not only the log.
func TestUnreadablePinIsSaid(t *testing.T) {
	dbPath, _ := initDB(t)
	bm := NewBackupManager(dbPath)
	bm.SetRetention(func() RetentionPolicy { return RetentionPolicy{Count: 3} })
	writeOldBackups(t, bm, 5)
	old := lstatPinMark
	lstatPinMark = func(string) (os.FileInfo, error) { return nil, os.ErrPermission }
	t.Cleanup(func() { lstatPinMark = old })
	for name, b := range listed(t, bm) {
		if !b.Pinned || !b.PinUnreadable {
			t.Fatalf("%s: pinned %v, unreadable %v; want both", name, b.Pinned, b.PinUnreadable)
		}
	}
	if plan, _ := bm.PlanCleanup(); len(plan) != 0 {
		t.Fatalf("a backup whose pin can't be read would be deleted: %v", plan)
	}
}
