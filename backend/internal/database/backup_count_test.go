package database

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Task 174: after "Add a backup from a file", the page says how the backups
// stand against Number of backups kept, from HOPS's real count and the same
// planner Clean up now uses.

func writeKeptBackups(t *testing.T, bm *BackupManager, n int) {
	t.Helper()
	if err := os.MkdirAll(bm.backupDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		name := filepath.Join(bm.backupDir, BackupPrefix+"2026-02-01_00-00-"+padZero(i)+"Z_uploaded"+BackupSuffix)
		if err := os.WriteFile(name, []byte("dummy"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func countManager(t *testing.T, number int) *BackupManager {
	t.Helper()
	bm := NewBackupManager(filepath.Join(t.TempDir(), "hops.db"))
	bm.SetRetention(func() RetentionPolicy { return RetentionPolicy{Count: number} })
	return bm
}

func TestCountAgainstNumber_Within(t *testing.T) {
	bm := countManager(t, 10)
	writeOldBackups(t, bm, 4)
	writeKeptBackups(t, bm, 1)
	c, err := bm.CountAgainstNumber()
	if err != nil {
		t.Fatal(err)
	}
	if c.Total != 5 || c.Number != 10 || c.KeptUntilDeleted != 1 || c.NextCleanupDeletes != 0 || c.Held || c.FirstCleanupFrom != "" {
		t.Fatalf("within the number: %+v", c)
	}
}

func TestCountAgainstNumber_OverWithAutomatic(t *testing.T) {
	bm := countManager(t, 5)
	writeOldBackups(t, bm, 6)
	writeKeptBackups(t, bm, 1)
	c, err := bm.CountAgainstNumber()
	if err != nil {
		t.Fatal(err)
	}
	plan, _ := bm.PlanCleanup()
	// 7 of 5: the 2 oldest automatic ones, exactly what Clean up now would list.
	if c.Total != 7 || c.Number != 5 || c.NextCleanupDeletes != 2 || len(plan) != 2 || c.KeptUntilDeleted != 1 {
		t.Fatalf("over the number: %+v (plan %d)", c, len(plan))
	}
}

func TestCountAgainstNumber_OnlyKeptLeft(t *testing.T) {
	bm := countManager(t, 3)
	writeOldBackups(t, bm, 1)
	writeKeptBackups(t, bm, 3)
	c, err := bm.CountAgainstNumber()
	if err != nil {
		t.Fatal(err)
	}
	// 4 of 3, but only the newest automatic one besides kept ones: nothing goes.
	if c.Total != 4 || c.NextCleanupDeletes != 0 || c.KeptUntilDeleted != 3 {
		t.Fatalf("only kept-until-deleted left: %+v", c)
	}
}

func TestCountAgainstNumber_FirstCleanupWait(t *testing.T) {
	bm := countManager(t, 3)
	writeOldBackups(t, bm, 5)
	until := time.Now().Add(3 * time.Hour).UTC().Truncate(time.Second)
	bm.SetCleanupWait(until)
	c, err := bm.CountAgainstNumber()
	if err != nil {
		t.Fatal(err)
	}
	if c.FirstCleanupFrom == "" || !strings.HasSuffix(c.FirstCleanupFrom, "Z") {
		t.Fatalf("the wait is sent in UTC with a Z: %+v", c)
	}
	if got, err := time.Parse(time.RFC3339, c.FirstCleanupFrom); err != nil || !got.Equal(until) {
		t.Fatalf("wait %q, want %s (%v)", c.FirstCleanupFrom, until, err)
	}
}

func TestCountAgainstNumber_HeldWhileDamaged(t *testing.T) {
	dir := t.TempDir()
	path := damagedCopy(t, dir)
	db := openPlain(t, path)
	bm := NewBackupManager(path)
	bm.SetRetention(func() RetentionPolicy { return RetentionPolicy{Count: 3} })
	writeOldBackups(t, bm, 5)
	if _, err := bm.CreateBackupWithDB(db, "manual"); err == nil {
		t.Fatal("a damaged database was backed up")
	}
	c, err := bm.CountAgainstNumber()
	if err != nil {
		t.Fatal(err)
	}
	if !c.Held || c.Total != 5 {
		t.Fatalf("while damaged, no clean-up deletes: %+v", c)
	}
}

func TestCountAgainstNumber_CantCount(t *testing.T) {
	bm := countManager(t, 3)
	writeOldBackups(t, bm, 2)
	bm.SetFailureHooks(FailureHooks{Count: func() error { return errors.New("disk said no") }})
	if _, err := bm.CountAgainstNumber(); err == nil {
		t.Fatal("a count that failed was answered as a count")
	}
	// The backups folder gone: never "0 of 3".
	bm.SetFailureHooks(FailureHooks{})
	if err := os.RemoveAll(bm.backupDir); err != nil {
		t.Fatal(err)
	}
	if _, err := bm.CountAgainstNumber(); err == nil {
		t.Fatal("a missing backups folder was counted as no backups")
	}
}
