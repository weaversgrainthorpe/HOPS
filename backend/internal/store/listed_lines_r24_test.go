package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
)

// Fix round 24 (review r23, R23-1): the restored data itself says what is still to be logged (a mark the carry writes
// in its own transaction), so a start that stops at any moment after the carry's commit (before the swap, or after
// the swap began) still logs a restore's lines once, when the restore is in place, and still says a backup made
// before the backgrounds list kept today's list.

const missingIconName = "Gone after the conversion"

// stageConvertedWithMissing stages a 3.1 backup, converts it in place (as a start does before its carry), and gives
// the converted data an icon of the reader's whose picture file isn't in the pictures folder, so the carry lists it
// as missing.
func stageConvertedWithMissing(t *testing.T) *backupFixture {
	t.Helper()
	f := stageOldBackup(t)
	ctx := context.Background()
	if err := ConvertRestored(ctx, f.s.PendingRestorePath(), f.dir, "3.2.0", unreached, 1_700_000_000_000); err != nil {
		t.Fatal(err)
	}
	staged := openFile(t, f.s.PendingRestorePath(), "_pragma=foreign_keys(1)")
	mustExec(t, staged, `
INSERT INTO picture_files (sha256, media_type, bytes, added_at) VALUES ('`+sha3+`', 'image/png', 30, 1);
INSERT INTO icon_categories (name, position) VALUES ('Missing test', 99);
INSERT INTO icons (picture_sha256, name, category_id, added_by, added_at)
  VALUES ('`+sha3+`', '`+missingIconName+`', (SELECT id FROM icon_categories WHERE name = 'Missing test'), 'upload', 1);`)
	_ = staged.Close()
	return f
}

// wantRestoreToldOnce: the restore's list is logged once a line, the missing icon once, the backgrounds-list notice
// is in the restored data, and no mark of what was still to be logged is left.
func wantRestoreToldOnce(t *testing.T, f *backupFixture, records []map[string]any) {
	t.Helper()
	wantEachLoggedOnce(t, listedLogged(t, records, "restore", restoreListName), restoreListed(t, f.dir))
	if n := missingLogged(t, records); n != 1 {
		t.Errorf("the missing picture is logged %d times, want once", n)
	}
	live := openLiveDB(t, f.dir)
	// Round 29: said once, as a line of the restore's one report (never a notice of its own).
	if n := count(t, live, reportLinesCount+`'restore-backgrounds-kept'`); n != 1 {
		t.Errorf("%d report lines say the backup was made before the backgrounds list, want 1", n)
	}
	if n := count(t, live, `SELECT count(*) FROM notices WHERE kind = 'restore-backgrounds-kept'`); n != 0 {
		t.Errorf("%d notices of their own say the backup was made before the backgrounds list, want none", n)
	}
	if n := count(t, live, `SELECT count(*) FROM once_done WHERE name LIKE 'restore-%'`); n != 0 {
		t.Errorf("%d restore marks outlived the restore", n)
	}
}

// (b) A start that stops after the carry's commit, before the swap: the next start carries again (the conversion's
// own mark is gone) and still logs the conversion's list and the missing picture once, and says the backgrounds list.
func TestAConvertedRestoreStoppedAfterItsCarryIsLoggedOnce(t *testing.T) {
	records := logRecords(t)
	f := stageConvertedWithMissing(t)
	ctx := context.Background()
	if _, err := Carry(ctx, f.s.PendingRestorePath(), LiveDBPath(f.dir), filepath.Join(f.dir, newPicturesDir)); err != nil {
		t.Fatalf("Carry: %v (%s)", err, detailOf(err))
	}
	for _, r := range records() {
		if r["msg"] == listedLineLog || r["component"] == "restore" {
			t.Fatalf("logged before the restore is in place: %v", r)
		}
	}
	applied, err := ApplyRestore(ctx, f.stopped(), "3.2.0", unreached)
	if err != nil || applied.Outcome != restoreswap.OutcomeApplied {
		t.Fatalf("ApplyRestore: %+v, %v", applied, err)
	}
	wantRestoreToldOnce(t, f, records())
}

// (a) A start that stops after the swap began (the journal written, the restored file renamed in): the next start
// completes it without carrying again, and still logs each line and the missing picture once, over both starts.
func TestAConvertedRestoreStoppedDuringItsSwapIsLoggedOnce(t *testing.T) {
	records := logRecords(t)
	f := stageConvertedWithMissing(t)
	ctx := context.Background()
	restoreswap.SetRestoreCrashAfter(func(step string) bool { return step == "rename-in" })
	t.Cleanup(func() { restoreswap.SetRestoreCrashAfter(nil) })
	if applied, err := ApplyRestore(ctx, f.stopped(), "3.2.0", unreached); err == nil || applied.Applied() {
		t.Fatalf("the swap didn't stop: %+v", applied)
	}
	for _, r := range records() {
		if r["msg"] == listedLineLog || r["component"] == "restore" {
			t.Fatalf("logged before the restore is in place: %v", r)
		}
	}
	restoreswap.SetRestoreCrashAfter(nil)
	applied, err := ApplyRestore(ctx, f.stopped(), "3.2.0", unreached)
	if err != nil || applied.Outcome != restoreswap.OutcomeRecoveredApplied {
		t.Fatalf("ApplyRestore: %+v, %v", applied, err)
	}
	wantRestoreToldOnce(t, f, records())
}

// (c) A start that stops while it tidies up after the swap (the journal says "applied"; the replaced files, or only the
// journal, still there): the next start has no news of the restore, but still logs its lines and the missing picture
// once, and leaves no mark that would date a later restore's report wrongly (R20-3).
func TestAConvertedRestoreStoppedWhileTidyingUpIsLoggedOnce(t *testing.T) {
	for _, step := range []string{"mark-applied", "cleanup"} {
		t.Run(step, func(t *testing.T) {
			records := logRecords(t)
			f := stageConvertedWithMissing(t)
			ctx := context.Background()
			restoreswap.SetRestoreCrashAfter(func(s string) bool { return s == step })
			t.Cleanup(func() { restoreswap.SetRestoreCrashAfter(nil) })
			if applied, err := ApplyRestore(ctx, f.stopped(), "3.2.0", unreached); err == nil || applied.Applied() {
				t.Fatalf("the start didn't stop: %+v", applied)
			}
			restoreswap.SetRestoreCrashAfter(nil)
			applied, err := ApplyRestore(ctx, f.stopped(), "3.2.0", unreached)
			if err != nil || applied.Outcome != restoreswap.OutcomeNone {
				t.Fatalf("ApplyRestore: %+v, %v", applied, err)
			}
			wantRestoreToldOnce(t, f, records())
		})
	}
}

// A backup in this HOPS's form, not converted, that holds its own upgrade list (made after an upgrade to this
// release): restoring it logs none of that list, which tells of an upgrade long done, not of this restore.
func TestARestoreOfABackupWithItsOwnUpgradeListLogsNoneOfIt(t *testing.T) {
	records := logRecords(t)
	dir := t.TempDir()
	f := newCarryFilesIn(t, dir)
	staged := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	if _, err := raiseListing(context.Background(), staged, upgradeNoticeKind, ReleaseOf("3.2.0"), 1_600_000_000_000,
		[]Change{{Kind: ChangeBackupPictureGone, Old: "hops-backup-a.db", New: "router"}}); err != nil {
		t.Fatal(err)
	}
	_ = staged.Close()
	applied, err := ApplyRestore(context.Background(), dir, "3.2.0", unreached)
	if err != nil || !applied.Applied() {
		t.Fatalf("ApplyRestore: %+v, %v", applied, err)
	}
	// Round 30: the restore's own listing (the icon it removed) is logged; the backup's upgrade list never is.
	own := Change{Kind: ChangeBackupPictureGone, Old: "hops-backup-a.db", New: "router"}.Words()
	logged := 0
	for _, r := range records() {
		if r["msg"] != listedLineLog {
			continue
		}
		logged++
		if r["line"] == own {
			t.Errorf("a line of the backup's own upgrade list is logged as the restore's: %v", r["line"])
		}
	}
	if logged == 0 {
		t.Error("nothing of the restore's own listing is logged: the check would pass on anything")
	}
	live := openLiveDB(t, dir)
	if n := count(t, live, `SELECT count(*) FROM once_done WHERE name LIKE 'restore-%'`); n != 0 {
		t.Errorf("%d restore marks outlived the restore", n)
	}
}
