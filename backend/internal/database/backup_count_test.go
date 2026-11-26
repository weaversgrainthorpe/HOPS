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
		at := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Second)
		name := filepath.Join(bm.backupDir, BackupPrefix+at.Format("2006-01-02_15-04-05")+"Z_uploaded"+BackupSuffix)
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
	if c.Total != 5 || c.Number != 10 || c.KeptUntilDeleted != 1 || c.NextCleanupDeletes != 0 || c.Held || c.FirstCleanupFrom != "" || c.AloneFill != "" {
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
	if c.AloneFill != AloneFillSentence(3, 3) || c.AloneFill == "" {
		t.Fatalf("the notice's own sentence is sent: %q", c.AloneFill)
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
	// String 5 names the real plan while the clean-ups wait: the planner doesn't wait.
	plan, err := bm.PlanCleanup()
	if err != nil {
		t.Fatal(err)
	}
	if c.Total != 5 || c.Number != 3 || c.NextCleanupDeletes != 2 || c.NextCleanupDeletes != len(plan) {
		t.Fatalf("during the wait the count is still the plan: %+v (plan %d)", c, len(plan))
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

// Review finding 2: one sentence, with the one number style, at 1,000 or more.
func TestAloneFillSentence(t *testing.T) {
	want := "Your kept-until-deleted backups alone fill Number of backups kept (1,001 of them, and the number is 1,000), so HOPS can't make room. Delete some on Settings › Backups."
	if got := AloneFillSentence(1001, 1000); got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	for n, w := range map[int]string{0: "0", 3: "3", 999: "999", 1000: "1,000", 12345: "12,345", 1234567: "1,234,567", -1000: "-1,000"} {
		if g := groupedCount(n); g != w {
			t.Errorf("groupedCount(%d) = %q, want %q", n, g, w)
		}
	}
}

// The notice says the same sentence the add's answer sends, at 1,000 too.
func TestAloneFillNoticeIsTheSentence(t *testing.T) {
	bm := countManager(t, 1000)
	writeKeptBackups(t, bm, 1000)
	bm.NoteOverNumber()
	c, err := bm.CountAgainstNumber()
	if err != nil {
		t.Fatal(err)
	}
	var notice string
	for _, p := range bm.Problems() {
		if p.Kind == ProblemOverNumber {
			notice = p.Reason
		}
	}
	if notice == "" || notice != c.AloneFill || !strings.Contains(notice, "(1,000 of them, and the number is 1,000)") {
		t.Fatalf("notice %q, sent %q", notice, c.AloneFill)
	}
}

// Review finding 3: one file is "a backup file", never "1 backup files".
func TestUnreadableBackupsErr(t *testing.T) {
	if got := unreadableBackupsErr(1).Error(); got != "the details of a backup file couldn't be read" {
		t.Fatalf("one: %q", got)
	}
	if got := unreadableBackupsErr(2).Error(); got != "the details of 2 backup files couldn't be read" {
		t.Fatalf("two: %q", got)
	}
}
