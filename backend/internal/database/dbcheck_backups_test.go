package database

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
)

// Task 187: Check database checks every backup file as a fifth part, marks a
// damaged one in the list, and never deletes it.

func runButtonCheck(t *testing.T, bm *BackupManager, db *sql.DB) dbcheck.CheckResult {
	t.Helper()
	started, done := bm.StartCheck(db, true, dbcheck.CheckByButton)
	if !started {
		t.Fatal("not started")
	}
	<-done
	return *bm.CheckStatus().Last
}

func backupsPart(t *testing.T, res dbcheck.CheckResult) dbcheck.CheckPart {
	t.Helper()
	for _, p := range res.Parts {
		if p.Part == dbcheck.PartBackups {
			return p
		}
	}
	t.Fatalf("no backups part in %+v", res.Parts)
	return dbcheck.CheckPart{}
}

func TestCheckDatabaseChecksEveryBackup(t *testing.T) {
	dbPath, db := initDB(t)
	bm := NewBackupManager(dbPath)
	good, err := bm.CreateBackupWithDB(db, "manual")
	if err != nil {
		t.Fatal(err)
	}
	bad, err := bm.CreateBackupWithDB(db, "startup")
	if err != nil {
		t.Fatal(err)
	}
	plainName := BackupPrefix + "2026-01-01_00-00-00_manual" + BackupSuffix
	seedSignIns(t, db)
	writeOldBackup(t, bm, db, plainName) // an old, plain one: checked too
	raw, _ := os.ReadFile(bad)
	if err := os.WriteFile(bad, raw[:len(raw)/3], 0o600); err != nil {
		t.Fatal(err)
	}
	res := runButtonCheck(t, bm, db)
	p := backupsPart(t, res)
	if p.State != dbcheck.PartProblems || p.BackupsChecked == nil || *p.BackupsChecked != 3 || p.Problems != 1 {
		t.Fatalf("backups part: %+v (checked %v)", p, p.BackupsChecked)
	}
	l := listed(t, bm)
	if !l[filepath.Base(bad)].Damaged || l[filepath.Base(good)].Damaged || l[plainName].Damaged {
		t.Fatalf("damaged marks: bad %v good %v plain %v", l[filepath.Base(bad)].Damaged, l[filepath.Base(good)].Damaged, l[plainName].Damaged)
	}
	// A damaged backup doesn't make the live database's check fail.
	if res.Outcome == dbcheck.CheckDamaged || res.Physical != "sound" {
		t.Fatalf("the live database's outcome changed: %s %s", res.Outcome, res.Physical)
	}
	// Never deleted by HOPS, even by Clean up now.
	bm.SetRetention(func() RetentionPolicy { return RetentionPolicy{Count: 3} })
	plan, _ := bm.PlanCleanup()
	for _, d := range plan {
		if d.Name == filepath.Base(bad) {
			t.Fatal("a damaged backup is planned for deletion")
		}
	}
	// Mended (replaced by a sound file): the next check clears the mark.
	if err := os.WriteFile(bad, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	res = runButtonCheck(t, bm, db)
	if p := backupsPart(t, res); p.State != dbcheck.PartOK || p.Problems != 0 {
		t.Fatalf("after mending: %+v", p)
	}
	if listed(t, bm)[filepath.Base(bad)].Damaged {
		t.Fatal("the mark outlived the damage")
	}
	left, _ := filepath.Glob(filepath.Join(bm.backupDir, scrubTempPrefix+"*"))
	if len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}
}

// The start check doesn't check the backups (it would slow every start).
func TestStartCheckLeavesTheBackupsAlone(t *testing.T) {
	dbPath, db := initDB(t)
	bm := NewBackupManager(dbPath)
	_, done := bm.StartCheck(db, false, dbcheck.CheckAtStart)
	<-done
	for _, p := range bm.CheckStatus().Last.Parts {
		if p.Part == dbcheck.PartBackups {
			t.Fatal("the start check checked the backups")
		}
	}
}

// Review F11: a backup that can't be read is "couldn't check", never
// "damaged" (no mark); the reason names it by its date, not its file name; and
// the damaged count of the others is kept.
func TestCheckSaysCouldntCheckApartFromDamaged(t *testing.T) {
	dbPath, db := initDB(t)
	bm := NewBackupManager(dbPath)
	unreadable, err := bm.CreateBackupWithDB(db, "manual")
	if err != nil {
		t.Fatal(err)
	}
	bad, err := bm.CreateBackupWithDB(db, "startup")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(bad)
	if err := os.WriteFile(bad, raw[:len(raw)/3], 0o600); err != nil {
		t.Fatal(err)
	}
	old := checkBackupPlain
	checkBackupPlain = func(plain string) error {
		return &InvalidBackupError{Reason: "this file can't be read", Err: os.ErrPermission}
	}
	t.Cleanup(func() { checkBackupPlain = old })
	res := runButtonCheck(t, bm, db)
	p := backupsPart(t, res)
	if p.State != dbcheck.PartCouldnt || p.Problems != 1 {
		t.Fatalf("backups part: %+v; want couldn't check with 1 damaged", p)
	}
	// Review 2 (R2-1): the backups it couldn't check are sent as data (when, in
	// UTC with a Z, what made it, and why), for the page to word with its one
	// date formatter; the reason itself holds no date and no file name.
	if strings.Contains(p.Reason, "hops-backup-") || strings.Contains(p.Reason, "2026") || strings.Contains(p.Reason, "the backup from") {
		t.Fatalf("reason holds a file name or a date: %q", p.Reason)
	}
	if len(p.UncheckedBackups) != 1 {
		t.Fatalf("unchecked backups: %+v", p.UncheckedBackups)
	}
	u := p.UncheckedBackups[0]
	if !strings.HasSuffix(u.CreatedAt, "Z") || u.Kind != "manual" || u.Why == "" {
		t.Fatalf("unchecked backup: %+v", u)
	}
	if listed(t, bm)[filepath.Base(unreadable)].Damaged {
		t.Fatal("a backup that couldn't be read was marked damaged")
	}
	if !listed(t, bm)[filepath.Base(bad)].Damaged {
		t.Fatal("the damaged backup lost its mark")
	}
}
