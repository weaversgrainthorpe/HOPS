package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
)

// Phase 3.6b: a restore is staged with its new admin password and a pinned safety backup, then applied at the next
// start: an older backup converted in its staged file, today's backups list and pins carried, the files swapped.

const newHash = "$2a$10$restoredrestoredrestoredrestoredrestoredrestored12"

// unreached is a fetch that can't reach any site (the tests never go out).
func unreached(ctx context.Context, address string, w io.Writer) error {
	return &FetchFailed{Reason: removalUnreached, Detail: "the tests don't go out"}
}

// openLiveDB opens the data folder's hops.db afresh (after a swap the old connection holds the replaced file).
func openLiveDB(t *testing.T, dir string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "hops.db")+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestARestoreIsStagedWithItsPasswordAndASafetyBackupThenAppliedKeepingTodaysBackups(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	mustExec(t, f.db, `INSERT INTO admin (id, username, password_hash, must_change_password) VALUES (1, 'boss', '$2a$10$today', 0)`)
	mustExec(t, f.db, `INSERT INTO dashboards (id, name, path, position, revision) VALUES ('d1', 'Home', '/home', 0, 7)`)
	target := f.make(t, BackupByYou)
	// After the backup: another dashboard (rolled back by the restore) and a pin on today's backup list.
	mustExec(t, f.db, `INSERT INTO dashboards (id, name, path, position, revision) VALUES ('d2', 'Later', '/later', 1, 9)`)
	later := f.make(t, BackupStartup)
	if err := f.s.SetPinned(ctx, later.FileName, true); err != nil {
		t.Fatal(err)
	}

	st, err := f.s.StageRestore(ctx, target.FileName, newHash)
	if err != nil {
		t.Fatalf("StageRestore: %v", err)
	}
	if st.SafetyBackup == "" || !f.s.PendingRestore() {
		t.Fatalf("staged %+v, pending %v", st, f.s.PendingRestore())
	}
	safety, err := f.s.ByName(ctx, st.SafetyBackup)
	if err != nil || safety.Reason != BackupBeforeRestore || !safety.Pinned {
		t.Fatalf("the safety backup: %+v, %v", safety, err)
	}
	pdb, err := openCopyReadOnly(f.s.PendingRestorePath())
	if err != nil {
		t.Fatal(err)
	}
	if n := count(t, pdb, `SELECT count(*) FROM admin WHERE username = 'boss' AND password_hash = ? AND must_change_password = 0`, newHash); n != 1 {
		t.Fatalf("the staged admin: %d rows with today's name and the new password", n)
	}
	_ = pdb.Close()

	applied, err := ApplyRestore(ctx, f.stopped(), "3.2.0", unreached)
	if err != nil || !applied.Applied() {
		t.Fatalf("ApplyRestore: %+v, %v", applied, err)
	}
	live := openLiveDB(t, f.dir)
	if n := count(t, live, `SELECT count(*) FROM dashboards WHERE id = 'd2'`); n != 0 {
		t.Fatal("the dashboard made after the backup is still there: the data wasn't restored")
	}
	if n := count(t, live, `SELECT count(*) FROM dashboards WHERE id = 'd1' AND revision > 9`); n != 1 {
		t.Fatal("the restored dashboard's revision wasn't raised past today's highest")
	}
	for _, b := range []Backup{target, later, *safety} {
		if n := count(t, live, `SELECT count(*) FROM backups WHERE file_name = ?`, b.FileName); n != 1 {
			t.Errorf("today's backup %s isn't listed after the restore", b.FileName)
		}
	}
	if n := count(t, live, `SELECT count(*) FROM backups WHERE file_name = ? AND pinned = 1`, later.FileName); n != 1 {
		t.Error("today's pin didn't survive the restore")
	}
	if n := count(t, live, `SELECT count(*) FROM admin WHERE password_hash = ?`, newHash); n != 1 {
		t.Error("the restored HOPS doesn't take the new admin password")
	}
	if _, err := os.Lstat(f.s.PendingRestorePath()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the staged file is still there: %v", err)
	}
}

func TestARestoreIsRefusedWithNothingChangedWhenItCantGoAhead(t *testing.T) {
	ctx := context.Background()
	t.Run("no new password", func(t *testing.T) {
		f := newBackupFixture(t)
		b := f.make(t, BackupByYou)
		if _, err := f.s.StageRestore(ctx, b.FileName, ""); !errors.Is(err, ErrRestoreNeedsPassword) {
			t.Fatalf("err = %v", err)
		}
		if f.s.PendingRestore() {
			t.Fatal("staged without a password")
		}
	})
	t.Run("no such backup", func(t *testing.T) {
		f := newBackupFixture(t)
		if _, err := f.s.StageRestore(ctx, "hops-backup-2026-01-01_00-00-00Z_manual.db.gz", newHash); !errors.Is(err, ErrNoBackup) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("a damaged file is refused and marked", func(t *testing.T) {
		f := newBackupFixture(t)
		b := f.make(t, BackupByYou)
		if err := os.WriteFile(filepath.Join(f.s.Dir(), b.FileName), []byte("not gzip at all"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := f.s.StageRestore(ctx, b.FileName, newHash)
		var d *DamagedBackup
		if !errors.As(err, &d) {
			t.Fatalf("err = %v", err)
		}
		if got, _ := f.s.ByName(ctx, b.FileName); got == nil || got.DamagedAt == 0 {
			t.Fatal("the damaged backup isn't marked in the list")
		}
		if f.s.PendingRestore() {
			t.Fatal("a damaged backup was staged")
		}
	})
	t.Run("the safety backup fails", func(t *testing.T) {
		f := newBackupFixture(t)
		b := f.make(t, BackupByYou)
		f.s.SetHooks(BackupHooks{Create: func(reason string) error {
			if reason == BackupBeforeRestore {
				return errors.New("disk full")
			}
			return nil
		}})
		_, err := f.s.StageRestore(ctx, b.FileName, newHash)
		var sb *SafetyBackupFailed
		if !errors.As(err, &sb) {
			t.Fatalf("err = %v", err)
		}
		if f.s.PendingRestore() {
			t.Fatal("staged without a safety backup")
		}
		if _, err := os.Lstat(f.s.PendingRestorePath() + ".tmp"); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("the unpacked copy was left behind")
		}
	})
}

// An apply whose carry can't go on keeps today's data, sets the staged file aside WITH its journal, and says which
// step failed.
func TestAFailedApplyKeepsTodaysDataAndSetsTheStageAsideWithItsJournal(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	b := f.make(t, BackupByYou)
	if _, err := f.s.StageRestore(ctx, b.FileName, newHash); err != nil {
		t.Fatal(err)
	}
	pending := f.s.PendingRestorePath()
	// The staged copy loses its admin row (as a hand-edited file might): the carry refuses it.
	pdb := openRW(t, pending)
	mustExec(t, pdb, `DELETE FROM admin`)
	_ = pdb.Close()
	if err := os.WriteFile(pending+"-journal", nil, 0o600); err != nil { // an empty journal SQLite would ignore
		t.Fatal(err)
	}
	before := fileSum(t, filepath.Join(f.dir, "hops.db"))
	applied, err := ApplyRestore(ctx, f.stopped(), "3.2.0", unreached)
	var step *RestoreStepFailed
	var nu *restoreswap.StagedNotUsable
	if !errors.As(err, &step) || step.Step != RestoreStepCarry || !errors.As(err, &nu) || nu.KeptAs == "" {
		t.Fatalf("err = %v (%+v)", err, applied)
	}
	if applied.Applied() {
		t.Fatal("said applied")
	}
	if fileSum(t, filepath.Join(f.dir, "hops.db")) != before {
		t.Fatal("today's database changed")
	}
	failed := filepath.Join(f.dir, "hops.db"+restoreswap.FailedRestoreSuffix)
	for _, p := range []string{failed, failed + "-journal"} {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("%s wasn't set aside with the staged file: %v", filepath.Base(p), err)
		}
	}
	if _, err := os.Lstat(pending + "-journal"); !errors.Is(err, os.ErrNotExist) {
		t.Error("the staged file's journal was left behind, apart from it")
	}
	// The admin's words: which step's refusal, that nothing changed, and where the file was kept.
	// The admin's words lead with the step (3.6b review S6), then why, that HOPS runs on its data, and where the
	// copy is; the technical cause is for the log (S5; fix round 25: never shown); the backup is named by its time.
	// Phase 3.6c (owner's ruling): the notice keeps the cause as a fact worded from code.
	if n := restoreFailedShown(t, openLiveDB(t, f.dir), err, b.MadeAt); n.Subject != causeNoAdmin || !strings.HasPrefix(n.Words,
		"Couldn't restore the backup from "+n.BackupWhen+" when HOPS restarted ("+n.When+"): the backup's file has no admin "+
			"account. HOPS is still running on the data it had before. To try again: on Settings › Backups, click the "+
			"circular-arrow button (Restore) on the backup's row; HOPS then asks for a new password. ") || n.BackupWhen == "" || n.When == "" ||
		!strings.HasSuffix(n.Words, "The backup's unpacked copy is kept in the list on Settings › Backups as \"Restore that failed\", with the down-arrow button (Download) and the bin button (Delete)") ||
		strings.Contains(n.Words, "nothing was restored") || n.AboutAt != b.MadeAt || strings.Contains(n.Words, "carry: ") {
		t.Fatalf("notice: %+v", n)
	}
	if d := RestoreFailedDetail(err); !strings.HasPrefix(d, "carry: ") || len(d) <= len("carry: ") {
		t.Fatalf("detail: %q", d)
	}
	if applied.BackupMadeAt != b.MadeAt || b.MadeAt == 0 {
		t.Fatalf("the backup restored was made at %d, said %d", b.MadeAt, applied.BackupMadeAt)
	}
}

func openRW(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	return db
}

// A backup from HOPS 3.1 (added from its own archive) restores: converted in its staged file by the upgrade's
// converter, its icon found by the name its copy carries, its admin the Restore dialog's (never admin/admin), and
// today's backups carried.
func TestA31BackupIsConvertedAtItsRestoreWithItsPicturesAndTheNewPassword(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v3_showcase_export.json")
	mustExec(t, in.db, `UPDATE config SET data = json_set(data, '$.dashboards[0].tabs[0].root.children[0].iconUrl', '/icons/a.png')`)
	// A 3.1 backup holds HOPS's secret keys (3.1 scrubbed only sign-ins it knew of); the restore never brings them.
	mustExec(t, in.db, `INSERT OR REPLACE INTO server_secrets (name, value, created_at) VALUES ('csrf_hmac', x'0b0b', '2026-01-02 03:04:05'), ('helper_update_hmac', x'0c0c', '2026-01-02 03:04:05')`)
	_ = in.db.Close()
	dbRaw, err := os.ReadFile(in.path("hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	man := ArchiveManifest{Format: archiveFormat, FormatVersion: 1, HOPSVersion: "3.1.0", CreatedAt: "2026-10-01T10:00:00Z",
		Backup: "hops-backup-2026-10-01_09-00-00Z_manual.db", BackupCreatedAt: "2026-10-01T09:00:00Z", Missing: []string{},
		Files: []ArchiveFile{{Path: "hops.db", Size: int64(len(dbRaw)), SHA256: fingerprint(dbRaw)},
			{Path: "icons/a.png", Size: int64(len(mineIcon)), SHA256: fingerprint(mineIcon)}}}
	manRaw, _ := json.Marshal(man)
	added, err := f.s.AddFromFile(ctx, bytes.NewReader(rezip(t, map[string][]byte{"hops.db": dbRaw, "icons/a.png": mineIcon,
		"manifest.json": manRaw})), testLimits)
	if err != nil {
		t.Fatalf("AddFromFile: %v", err)
	}
	// HOPS 3.1 had no helpers, so a computer paired now isn't in its backup (Task 9.64).
	mustExec(t, f.db, `INSERT INTO helpers (id, name, secret_hash, added_at, paired_at) VALUES ('a', 'Media', x'01', 1, 1)`)
	st, err := f.s.StageRestore(ctx, added.Backup.FileName, newHash)
	if err != nil || st.OldForm != string(OldHOPS3) {
		t.Fatalf("StageRestore: %+v, %v", st, err)
	}
	applied, err := ApplyRestore(ctx, f.stopped(), "3.2.0", unreached)
	if err != nil || !applied.Applied() {
		t.Fatalf("ApplyRestore: %+v, %v", applied, err)
	}
	wantConverted(t, f.dir)
	live := openLiveDB(t, f.dir)
	if got := reportLineWords(t, live, ItemComputerDropped); got != `"Media"`+goneWords {
		t.Errorf("the computer the backup doesn't have: %q", got)
	}
	if n := count(t, live, `SELECT count(*) FROM admin WHERE username = 'admin' AND password_hash = ? AND must_change_password = 0`, newHash); n != 1 {
		t.Fatal("the restored admin isn't the Restore dialog's password")
	}
	if n := count(t, live, `SELECT count(*) FROM admin WHERE password_hash = ?`, auth.FreshAdminHash); n != 0 {
		t.Fatal("a restore of an old backup made admin/admin (C5)")
	}
	if n := count(t, live, `SELECT count(*) FROM server_secrets WHERE value IN (x'0b0b', x'0c0c')`); n != 0 {
		t.Fatal("a restore of an old backup brought its secret keys (owner, 2026-11-17)")
	}
	if n := count(t, live, `SELECT count(*) FROM icons WHERE picture_sha256 = ?`, fingerprint(mineIcon)); n != 1 {
		t.Fatal("the backup's own icon wasn't found by the name its copy carries")
	}
	if n := count(t, live, `SELECT count(*) FROM link_tiles l JOIN items i ON i.id = l.item_id JOIN icons c ON c.id = i.icon_id
WHERE c.picture_sha256 = ?`, fingerprint(mineIcon)); n == 0 {
		t.Fatal("the tile that used /icons/a.png doesn't point at that picture")
	}
	for _, name := range []string{added.Backup.FileName, st.SafetyBackup} {
		if n := count(t, live, `SELECT count(*) FROM backups WHERE file_name = ?`, name); n != 1 {
			t.Errorf("today's backup %s isn't listed after the restore", name)
		}
	}
	// The install's outside icon (unreachable in the tests) is the only picture the restore removed.
	if got := rowsText(t, live, `SELECT r.address FROM removed_pictures r JOIN picture_removals p ON p.id = r.removal_id
WHERE p.event = 'restore'`); len(got) != 1 || got[0] != "https://ok.example.com/o.png" {
		t.Errorf("the restore's removed pictures: %v", got)
	}
}

// An old backup whose copy names no picture (its record couldn't tell): its pictures are removed and listed, with
// the event "restore", never silently.
func TestAnOldBackupWithNoPictureNamesListsItsPicturesAsRemoved(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v3_showcase_export.json")
	mustExec(t, in.db, `UPDATE config SET data = json_set(data, '$.dashboards[0].tabs[0].root.children[0].iconUrl', '/icons/a.png')`)
	_ = in.db.Close()
	raw, err := os.ReadFile(in.path("hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	added, err := f.s.AddFromFile(ctx, bytes.NewReader(raw), testLimits) // a bare database: no pictures, no names
	if err != nil {
		t.Fatalf("AddFromFile: %v", err)
	}
	if _, err := f.s.StageRestore(ctx, added.Backup.FileName, newHash); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyRestore(ctx, f.stopped(), "3.2.0", unreached); err != nil {
		t.Fatal(err)
	}
	live := openLiveDB(t, f.dir)
	if n := count(t, live, `SELECT count(*) FROM removed_pictures r JOIN picture_removals p ON p.id = r.removal_id
WHERE p.event = 'restore' AND r.address LIKE '%icons/a.png'`); n != 1 {
		t.Fatal("the picture the copy couldn't name isn't listed as removed by the restore")
	}
	// Fix round 30 (R29-10): the conversion's own lines name the picture (below), so the report doesn't repeat it in a
	// "Some pictures couldn't be kept" line; nor is it a notice of its own.
	if w := reportLineWords(t, live, "pictures-removed"); w != "" {
		t.Fatalf("the restore's report repeats that pictures were removed: %q", w)
	}
	if strings.Contains(strings.Join(rowsText(t, live, `SELECT kind FROM notices`), ","), "pictures-removed") {
		t.Fatal("a notice of its own says pictures were removed")
	}
	// Said to the admin after the restart by the restore's one report (round 29): the conversion's list, which says
	// the reader's icon lost its picture (R29: the file's name is in HOPS's log only), and the picture removed.
	if w := shownLines(t, live, RestoreReportKind); !strings.Contains(w, `Icons: your icon "Mine" had lost its picture, so it was removed`) ||
		strings.Contains(w, "a.png") {
		t.Fatalf("the conversion's list doesn't name the picture: %q", w)
	}
	// A bare database holds no backgrounds list (3.1 kept it beside the database): the restore's report says so.
	if reportLineWords(t, live, "restore-backgrounds-kept") == "" {
		t.Fatal("the restore's report doesn't say the backgrounds list was kept")
	}
}

// A stop after the conversion committed and before the carry did (a power cut): the next start finds the staged
// file already converted, says so, and the carry still keeps the conversion's list of removed pictures.
func TestARestoreStoppedAfterItsConversionKeepsTheConversionsListAtTheNextStart(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v3_showcase_export.json")
	_ = in.db.Close()
	raw, err := os.ReadFile(in.path("hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	added, err := f.s.AddFromFile(ctx, bytes.NewReader(raw), testLimits)
	if err != nil {
		t.Fatalf("AddFromFile: %v", err)
	}
	if _, err := f.s.StageRestore(ctx, added.Backup.FileName, newHash); err != nil {
		t.Fatal(err)
	}
	if err := ConvertRestored(ctx, f.s.PendingRestorePath(), f.dir, "3.2.0", unreached, 1_700_000_000_000); err != nil {
		t.Fatalf("the first try's conversion: %v", err)
	}
	applied, err := ApplyRestore(ctx, f.stopped(), "3.2.0", unreached)
	if err != nil || !applied.Applied() {
		t.Fatalf("ApplyRestore: %+v, %v", applied, err)
	}
	wantConverted(t, f.dir)
	live := openLiveDB(t, f.dir)
	// The missing backgrounds list is still said after the stop (3.6b review S8), and its mark goes with the carry.
	if reportLineWords(t, live, "restore-backgrounds-kept") == "" {
		t.Fatal("the restore's report doesn't say the backgrounds list was kept, after the stop")
	}
	if n := count(t, live, `SELECT count(*) FROM once_done WHERE name LIKE 'restore-%'`); n != 0 {
		t.Fatalf("%d restore marks outlived the restore", n)
	}
	if n := count(t, live, `SELECT count(*) FROM removed_pictures r JOIN picture_removals p ON p.id = r.removal_id
WHERE p.event = 'restore' AND p.happened_at = 1700000000000 AND r.address LIKE '%icons/a.png'`); n != 1 {
		t.Fatal("the conversion's list of removed pictures didn't survive the carry at the next start")
	}
	// Fix round 30 (R29-10): the conversion's own lines name each picture it couldn't keep, so the report doesn't
	// repeat them in a "Some pictures couldn't be kept" line, nor in a notice of its own.
	if n := count(t, live, reportLinesCount+`'pictures-removed' AND i.subject = 'restore'`); n != 0 {
		t.Fatalf("%d lines of the restore's report repeat that it removed pictures, want none", n)
	}
	if n := count(t, live, `SELECT count(*) FROM notices WHERE kind = 'pictures-removed'`); n != 0 {
		t.Fatalf("%d removed-pictures notices of their own beside the report", n)
	}
	if n := count(t, live, `SELECT count(*) FROM upgrade_changes c JOIN notices n ON n.id = c.notice_id
WHERE n.kind = ? AND c.kind IN (?, ?)`, RestoreReportKind, ChangePictureMissing, ChangeListPictureMissing); n == 0 {
		t.Fatal("the restore's report doesn't name the pictures its conversion couldn't keep")
	}
	if n := count(t, live, `SELECT count(*) FROM once_done WHERE name = ?`, onceRestoreConverted); n != 0 {
		t.Fatal("the conversion's mark outlived the restore")
	}
}

// A journal, log or index left at the staged name (by anything earlier) never pairs with a new stage: SQLite
// would "roll back" the new file with another file's pages when it is first opened (3.6b review S1).
func TestAStageNeverPairsWithAnOrphanLeftAtItsName(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	b := f.make(t, BackupByYou)
	pending := f.s.PendingRestorePath()
	for _, suf := range []string{"-journal", "-wal", "-shm"} {
		if err := os.WriteFile(pending+suf, []byte("an orphan"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.s.StageRestore(ctx, b.FileName, newHash); err != nil {
		t.Fatalf("StageRestore: %v", err)
	}
	for _, suf := range []string{"-journal", "-wal", "-shm"} {
		if _, err := os.Stat(pending + suf); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s is still beside the new stage: %v", pending+suf, err)
		}
	}
}

// A restore keeps today's icons and backgrounds of yours that the backup doesn't have, each in its category, so
// they are still listed; the backup's own come back as they were (owner, 2026-12-05: "Keep them, as 3.1 did").
func TestARestoreKeepsTodaysIconsAndBackgroundsTheBackupDoesntHave(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	b := f.make(t, BackupByYou) // holds the fixture's icon "Router" only
	// After the backup: an icon in a category of yours (with that category's own icon), and a background.
	mustExec(t, f.db, `INSERT INTO icon_categories (id, name, position) VALUES (50, 'Mine', 5)`)
	later, err := f.p.AddIcon(ctx, f.db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("switch"), Name: "Switch", Category: "yours:50"})
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, f.db, `UPDATE icon_categories SET icon_choice = 'icon', icon_id = ? WHERE id = 50`, later.ID)
	if _, err := f.p.AddBackground(ctx, f.db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("wall"), Name: "Wall"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.StageRestore(ctx, b.FileName, newHash); err != nil {
		t.Fatalf("StageRestore: %v", err)
	}
	applied, err := ApplyRestore(ctx, f.stopped(), "3.2.0", unreached)
	if err != nil || !applied.Applied() {
		t.Fatalf("ApplyRestore: %+v, %v", applied, err)
	}
	live := openLiveDB(t, f.dir)
	if w := shownLines(t, live, RestoreReportKind); w != "" {
		t.Fatalf("the restore's report has something to say: %s", w)
	}
	wantRows(t, live, `SELECT i.name || ' in ' || c.name FROM icons i JOIN icon_categories c ON c.id = i.category_id
WHERE i.name = 'Switch'`, "Switch in Mine")
	wantRows(t, live, `SELECT count(*) FROM icon_categories c JOIN icons i ON i.id = c.icon_id WHERE c.name = 'Mine' AND i.name = 'Switch'`, "1")
	wantRows(t, live, `SELECT count(*) FROM icons WHERE name = 'Router'`, "1")
	wantRows(t, live, `SELECT count(*) FROM backgrounds WHERE name = 'Wall' AND picture_sha256 = '`+fingerprint(pngBytes("wall"))+`'`, "1")
}

// Today's admin row that can't be read never blocks a restore (3.6b review S4): the backup's admin gets the new
// password under HOPS's first admin name (sign-in asks only for the password).
func TestARestoreGoesAheadWhenTodaysAdminCantBeRead(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	b := f.make(t, BackupByYou)
	// The database is damaged (the case a restore mends): the admin table among what can't be read.
	if err := RecordDatabaseDamage(ctx, f.db, f.now, "start-check", "page 3: the admin table"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, f.db, `ALTER TABLE admin RENAME TO admin_unreadable`)
	if _, err := f.s.StageRestore(ctx, b.FileName, newHash); err != nil {
		t.Fatalf("StageRestore: %v", err)
	}
	pdb, err := openCopyReadOnly(f.s.PendingRestorePath())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pdb.Close() }()
	if n := count(t, pdb, `SELECT count(*) FROM admin WHERE username = ? AND password_hash = ?`, auth.FreshAdminName, newHash); n != 1 {
		t.Fatalf("the staged admin: %d rows with the first admin name and the new password", n)
	}
}

// A restore that couldn't be got ready names the disk only when the disk is the cause (3.6b review S12).
func TestARestoreThatCouldntBeGotReadyNamesTheDiskOnlyWhenItIsTheCause(t *testing.T) {
	full := stageFailed("unpacking", &fs.PathError{Op: "write", Path: "x", Err: syscall.ENOSPC})
	if !strings.HasPrefix(full.Plain(), "HOPS couldn't get the backup ready to restore: the disk is full. Check the disk HOPS keeps its data on has room, then try again") {
		t.Fatalf("disk full: %q", full.Plain())
	}
	other := stageFailed("unpacking", errors.New("something else"))
	if strings.Contains(other.Plain(), "disk") || other.Plain() != restoreStageFailed {
		t.Fatalf("not the disk: %q", other.Plain())
	}
}

// A restore a start undid and couldn't set aside (its journal is kept beside it: restoreswap) isn't one that waits: the
// next start sets it aside, never applies it, so Settings › Backups doesn't offer to restart HOPS to finish it.
func TestAnUndoneRestoreStillThereIsntSaidToWait(t *testing.T) {
	f := newBackupFixture(t)
	writeFiles(t, f.s.PendingRestorePath())
	if !f.s.PendingRestore() {
		t.Fatal("a staged restore isn't said to wait")
	}
	writeFiles(t, restoreswap.RestoreJournalPath(LiveDBPath(f.dir)))
	if f.s.PendingRestore() {
		t.Fatal("an undone restore is said to wait for HOPS to restart")
	}
}

// An older backup whose conversion fails at the start: today's data is kept, the stage is set aside, and the
// words lead with the conversion and say where to report it, with the technical cause kept for Details (3.6b
// review S14 (a), S5, S6).
func TestARestoreWhoseConversionFailsKeepsTodaysDataAndSaysSo(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v3_showcase_export.json")
	_ = in.db.Close()
	raw, err := os.ReadFile(in.path("hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	added, err := f.s.AddFromFile(ctx, bytes.NewReader(raw), testLimits)
	if err != nil {
		t.Fatalf("AddFromFile: %v", err)
	}
	if _, err := f.s.StageRestore(ctx, added.Backup.FileName, newHash); err != nil {
		t.Fatal(err)
	}
	pdb := openRW(t, f.s.PendingRestorePath())
	mustExec(t, pdb, `UPDATE config SET data = '{"dashboards": "not a list"}'`)
	_ = pdb.Close()
	before := fileSum(t, filepath.Join(f.dir, "hops.db"))
	_, err = ApplyRestore(ctx, f.stopped(), "3.2.0", unreached)
	var step *RestoreStepFailed
	var nu *restoreswap.StagedNotUsable
	if !errors.As(err, &step) || step.Step != RestoreStepConvert || !errors.As(err, &nu) || nu.KeptAs == "" {
		t.Fatalf("err = %v", err)
	}
	if fileSum(t, filepath.Join(f.dir, "hops.db")) != before {
		t.Fatal("today's database changed")
	}
	if _, err := os.Lstat(filepath.Join(f.dir, "hops.db"+restoreswap.FailedRestoreSuffix)); err != nil {
		t.Fatalf("the stage wasn't set aside: %v", err)
	}
	w := RestoreFailedReason(Shown(RestoreFailedNotice(err, 0, 1)))
	if !strings.HasPrefix(w, "HOPS couldn't convert it from the older HOPS that made it to the form HOPS uses now. "+
		"HOPS is still running on the data it had before. Choose another backup on Settings › Backups, and please report this one in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts)") ||
		strings.Contains(w, "nothing was restored") {
		t.Fatalf("words: %q", w)
	}
	if d := RestoreFailedDetail(err); !strings.HasPrefix(d, "convert: ") || len(d) < len("convert: ")+5 {
		t.Fatalf("detail: %q", d)
	}
}

// A restore whose swap fails after its file was set aside (the database package's own tests make the rename
// fail; its error is not a step's): the words lead with the swap and say what to do (3.6b review S14 (c)).
func TestARestoreWhoseSwapFailsSaysSo(t *testing.T) {
	err := &restoreswap.StagedNotUsable{Err: errors.New("cannot put the restored database in place: rename: permission denied"),
		KeptAs: "hops.db" + restoreswap.FailedRestoreSuffix}
	w := RestoreFailedReason(Shown(RestoreFailedNotice(err, 0, 1)))
	if w != "HOPS couldn't put it in place of today's data. HOPS is still running on the data it had before. Restart HOPS "+
		"from Settings › Global settings, then on Settings › Backups click the circular-arrow button (Restore) on the backup's row again. The backup's unpacked copy is kept in the "+
		"list on Settings › Backups as \"Restore that failed\", with the down-arrow button (Download) and the bin button (Delete)" {
		t.Fatalf("words: %q", w)
	}
	if d := RestoreFailedDetail(err); !strings.HasPrefix(d, "swap: ") || !strings.Contains(d, "cannot put the restored database in place") {
		t.Fatalf("detail: %q", d)
	}
}

// A restore while today's list of backups can't be read: the restored data has no list, which the notes say
// truly, with what to do; the backup files are then listed as files that aren't in the list (3.6b review S3, S14 (d)).
func TestARestoreThatCouldntReadTodaysBackupsSaysSoTruly(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	b := f.make(t, BackupByYou)
	if _, err := f.s.StageRestore(ctx, b.FileName, newHash); err != nil {
		t.Fatal(err)
	}
	mustExec(t, f.db, `ALTER TABLE backups RENAME TO backups_unreadable`)
	applied, err := ApplyRestore(ctx, f.stopped(), "3.2.0", unreached)
	if err != nil {
		t.Fatal(err)
	}
	// Said by the restore's report (round 29; phase 3.6c: the notes that repeated it are gone), with what to do.
	_ = applied
	if w := reportLineWords(t, openLiveDB(t, f.dir), "restore-facts-lost"); !strings.Contains(w, "Your list of backups, their "+
		"pins and which pictures they need couldn't be read from the database HOPS had before the restore") ||
		!strings.Contains(w, "Settings › Backups lists each one under the list, as a file that isn't in it. To use one again, "+
			"click the down-arrow button (Download) on its row, then add the file with Add a backup from a file") {
		t.Fatalf("notice: %q", w)
	}
}

// reportLineWords is the words of the lines of kind in db's restore report, joined (round 29).
func reportLineWords(t *testing.T, db *sql.DB, kind string) string {
	t.Helper()
	ns, err := ListNotices(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, n := range ns {
		if n.Kind != RestoreReportKind {
			continue
		}
		for _, it := range n.Items {
			if it.Kind == kind {
				out = append(out, it.Words)
			}
		}
	}
	return strings.Join(out, " | ")
}

// wantConverted: the restore applied in dir converted an older backup, as its report's own fact says (the release the
// backup came from; upgraded_from_test.go).
func wantConverted(t *testing.T, dir string) {
	t.Helper()
	db := openLiveDB(t, dir)
	if n := count(t, db, `SELECT count(*) FROM notice_items i JOIN notices n ON n.id = i.notice_id WHERE n.kind = ? AND i.kind = ?`,
		RestoreReportKind, ItemUpgradedFrom); n != 1 {
		t.Fatalf("%d facts that the restore converted an older backup, want 1", n)
	}
}

// shownLines is the words of the list lines of db's notices of kind, joined.
func shownLines(t *testing.T, db *sql.DB, kind string) string {
	t.Helper()
	ns, err := ListNotices(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, n := range ns {
		if n.Kind == kind {
			for _, it := range n.Items {
				out = append(out, it.Words)
			}
		}
	}
	return strings.Join(out, " | ")
}

// restoreFailedShown raises err's restore-failed notice in db and reads it back.
func restoreFailedShown(t *testing.T, db *sql.DB, err error, madeAt int64) ShownNotice {
	t.Helper()
	if e := RaiseRestoreFailed(context.Background(), db, err, madeAt, 1_700_000_000_000); e != nil {
		t.Fatal(e)
	}
	ns, e := ListNotices(context.Background(), db)
	if e != nil {
		t.Fatal(e)
	}
	for _, n := range ns {
		if n.Kind == "restore-failed" {
			return n
		}
	}
	t.Fatal("no restore-failed notice")
	return ShownNotice{}
}

// Review 3.6c list r7, R7-7: every restore instruction names the row's icon-only Restore button the way HOPS names
// the pencil: by its look, with its name in brackets.
func TestRestoreInstructionsNameTheRestoreButton(t *testing.T) {
	// Round 9, item 3: the two causes that said "Restore it again on Settings › Backups" (the file gone, no admin
	// account), and the converted backup with no admin account, name the button the same way.
	for _, cause := range []string{RestoreStepCarry, RestoreStepSwap, causeOlderHOPS, causePicturesUnseen, causeFileGone, causeNoAdmin, causeConvertNoAdmin} {
		why, todo := restoreCauseWords(cause)
		if all := why + " " + todo; !strings.Contains(all, "the circular-arrow button (Restore)") || strings.Contains(all, "click Restore") ||
			strings.Contains(all, "Restore it again") {
			t.Errorf("%s: %q", cause, all)
		}
	}
	if w := shownLine(Change{Kind: ChangeNoDashboards}); !strings.Contains(w, "click the circular-arrow button (Restore) on the row of the backup you want") {
		t.Errorf("no dashboards: %q", w)
	}
}

// Review 3.6c list r9, R9-7 (R29 7, what next last): a converted backup whose admin account couldn't be kept says why,
// then that HOPS is still running on its data, then what to do, as every other cause.
func TestAConvertedBackupWithNoAdminSaysWhatToDoLast(t *testing.T) {
	w := RestoreFailedReason(ShownNotice{Kind: "restore-failed", Subject: causeConvertNoAdmin})
	t.Logf("RESTORE failed (a converted backup whose admin account couldn't be kept): %s", w)
	want := "HOPS couldn't convert it from the older HOPS that made it to the form HOPS uses now: the backup's admin " +
		"account couldn't be kept. HOPS is still running on the data it had before. To try again: on Settings › Backups, " +
		"click the circular-arrow button (Restore) on the backup's row; HOPS then asks for a new password"
	if w != want {
		t.Fatalf("words:\n got %q\nwant %q", w, want)
	}
}

// Review 3.6c list r9, R9-8 (R5, tenet 12; owner O2, 2026-12-07: the row's buttons stay icon-only): the Delete beside the
// circular-arrow button shows only its icon, a bin, so every instruction names it the way the Restore button is named,
// by its look with its name in brackets, from one constant (dbcheck.DeleteButton).
func TestDeleteInstructionsNameTheBinButton(t *testing.T) {
	if dbcheck.DeleteButton != "the bin button (Delete)" {
		t.Fatalf("DeleteButton = %q", dbcheck.DeleteButton)
	}
	one, two := some{n: 1}, some{n: 2}
	for name, text := range map[string]string{
		"a restore whose file is gone":   restoreFileGone,
		"a download whose file is gone":  archiveFileGone,
		"old files, one":                 oldFilesListed(one),
		"old files, several":             oldFilesListed(two),
		"a copy not removed":             shownLine(Change{Kind: ChangeCopyNotRemoved, Old: ".outside-copy-1", Reason: reasonThisStart}),
		"a backup that couldn't be read": shownLine(Change{Kind: ChangeBackupUnreadable, Old: "hops-backup-x.db", At: 1}),
		"a file that isn't a backup":     shownLine(Change{Kind: ChangeBackupNotRecorded, Old: "hops-backup-x.db", Reason: reasonEmptyFile}),
		"a failed restore's copy kept":   Shown(NewNotice{Kind: "restore-failed", Subject: causeDamaged, At: 1, Items: []NoticeItem{{Subject: "x", Kind: itemCopyKept}}}).Words,
	} {
		if !strings.Contains(text, dbcheck.DeleteButton) || regexp.MustCompile(`(its|with|click) Delete\b|Delete (beside|takes)`).MatchString(text) {
			t.Errorf("%s: %q", name, text)
		}
	}
}

// Phase 3.9 b14 (1): restoring an older backup converts it with the upgrade's own code, so a damaged picture from
// another website gets the import's picture check too: removed, with its old address on Removed pictures.
func TestARestoreOfAnOlderBackupRemovesADamagedPictureFromAWebsite(t *testing.T) {
	const damaged = "https://damaged.example.com/d.png"
	f := newBackupFixture(t)
	ctx := context.Background()
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json", `INSERT INTO icons (id, name, icon, category_id, color, image_url, is_preset)
VALUES ('upload-3', 'Broken', '', 'containers', '', '`+damaged+`', 0)`)
	_ = in.db.Close()
	raw, err := os.ReadFile(in.path("hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	added, err := f.s.AddFromFile(ctx, bytes.NewReader(raw), testLimits)
	if err != nil {
		t.Fatalf("AddFromFile: %v", err)
	}
	if _, err := f.s.StageRestore(ctx, added.Backup.FileName, newHash); err != nil {
		t.Fatal(err)
	}
	fetch := &fakeFetch{}
	applied, err := ApplyRestore(ctx, f.stopped(), "3.2.0", fetch.fetch)
	if err != nil || !applied.Applied() {
		t.Fatalf("ApplyRestore: %+v, %v", applied, err)
	}
	live := openLiveDB(t, f.dir)
	if n := count(t, live, `SELECT count(*) FROM icons WHERE name = 'Broken'`); n != 0 {
		t.Fatalf("the damaged picture was kept as %d icons", n)
	}
	wantRows(t, live, `SELECT r.kind || ' ' || r.reason FROM removed_pictures r JOIN picture_removals p ON p.id = r.removal_id
WHERE p.event = 'restore' AND r.address = '`+damaged+`'`, "icon not-picture")
}
