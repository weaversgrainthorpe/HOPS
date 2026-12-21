package store

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// The backup service on the new tables (plan phase 3.6a): a backup is made with its row and its picture
// rows; a failure is said and leaves no half backup; nothing is hidden.

// backupFixture is a new-form database in its own data folder, with one icon of the admin's, and the service.
type backupFixture struct {
	db   *sql.DB
	dir  string
	p    *Pictures
	s    *BackupService
	keep int
	now  int64
	sha  string
}

func newBackupFixture(t *testing.T) *backupFixture {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "hops.db")+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := Create(ctx, db); err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, `INSERT INTO data_facts (id, last_run_version, status_tracking_since_at) VALUES (1, '3.2.0', 2)`)
	f := &backupFixture{db: db, dir: dir, p: NewPictures(filepath.Join(dir, "pictures")), keep: 3, now: 1_800_000_000_000}
	b := pngBytes("router")
	if _, err := f.p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "Router"}); err != nil {
		t.Fatal(err)
	}
	f.sha = fingerprint(b)
	f.s = NewBackupService(db, dir, f.p, func() BackupKeep { return BackupKeep{Count: f.keep} })
	f.s.now = func() int64 { f.now += 1000; return f.now }
	return f
}

func (f *backupFixture) make(t *testing.T, reason string) Backup {
	t.Helper()
	m, err := f.s.Make(context.Background(), reason, "")
	if err != nil {
		t.Fatalf("Make(%s): %v", reason, err)
	}
	return m.Backup
}

func backupFilesIn(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestABackupIsMadeWithItsRowAndItsPictureRows(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	// A sign-in and the admin's password are in the live database, and never in the backup (R17).
	mustExec(t, f.db, `INSERT INTO admin (id, username, password_hash, must_change_password) VALUES (1, 'admin', 'secret-hash', 0)`)
	b := f.make(t, backupByYou)
	if !b.Pinned || b.Reason != backupByYou || b.MadeWithoutCheck || b.Bytes <= 0 {
		t.Fatalf("the backup's facts: %+v", b)
	}
	if want := "hops-backup-2027-01-15_08-00-01Z_manual.db.gz"; b.FileName != want {
		t.Fatalf("file name %q, want %q (the UTC time it was made, from made_at)", b.FileName, want)
	}
	if got := backupFilesIn(t, f.s.Dir()); !slices.Equal(got, []string{b.FileName}) {
		t.Fatalf("the backups folder holds %v: only the backup, no temporary file", got)
	}
	info, err := os.Stat(filepath.Join(f.s.Dir(), b.FileName))
	if err != nil || info.Size() != b.Bytes || info.Mode().Perm() != 0o600 {
		t.Fatalf("file: %v size %d (row says %d) mode %v", err, info.Size(), b.Bytes, info.Mode().Perm())
	}
	pics, err := BackupPictures(ctx, f.db, b.ID)
	if err != nil || !slices.Equal(pics, []string{f.sha}) {
		t.Fatalf("the backup's pictures = %v, %v; want the icon's picture", pics, err)
	}
	// The file is a sound database in the new form, with no password and none of the carried tables' rows.
	plain := filepath.Join(t.TempDir(), "plain.db")
	if err := gunzipTo(filepath.Join(f.s.Dir(), b.FileName), plain, 0); err != nil {
		t.Fatal(err)
	}
	copyDB, err := openCopyReadOnly(plain)
	if err != nil {
		t.Fatal(err)
	}
	defer copyDB.Close()
	for _, q := range []string{`SELECT count(*) FROM admin`, `SELECT count(*) FROM backups`, `SELECT count(*) FROM sessions`} {
		if n := count(t, copyDB, q); n != 0 {
			t.Errorf("%s in the backup = %d, want 0", q, n)
		}
	}
	if n := count(t, copyDB, `SELECT count(*) FROM icons WHERE name = 'Router'`); n != 1 {
		t.Errorf("the backup holds %d Router icons, want 1", n)
	}
	// The live database still has its admin: only the copy was scrubbed.
	if n := count(t, f.db, `SELECT count(*) FROM admin`); n != 1 {
		t.Fatalf("the live admin row went: %d", n)
	}
}

func TestABackupWhoseRowCantBeWrittenLeavesNoFile(t *testing.T) {
	f := newBackupFixture(t)
	f.s.SetHooks(BackupHooks{BeforeRecord: func() error { return errors.New("disk full") }})
	_, err := f.s.Make(context.Background(), backupByYou, "")
	var fail *Failure
	if !errors.As(err, &fail) || !strings.Contains(fail.What, "couldn't record the backup's details") {
		t.Fatalf("Make = %v; want the plain refusal", err)
	}
	if got := backupFilesIn(t, f.s.Dir()); len(got) != 0 {
		t.Fatalf("a file was left with no row: %v", got)
	}
	if n := count(t, f.db, `SELECT count(*) FROM backups`); n != 0 {
		t.Fatalf("%d rows for a backup that failed", n)
	}
	fact := f.s.Facts().Backup
	if fact == nil || fact.Kind != BackupFactFailed || fact.Reason != backupByYou || fact.Why == "" {
		t.Fatalf("the failure isn't kept as a fact: %+v", fact)
	}
	// A backup that works clears it.
	f.s.SetHooks(BackupHooks{})
	f.make(t, backupStartup)
	if f.s.Facts().Backup != nil {
		t.Fatal("the fact stayed after a backup worked")
	}
}

func TestABackupThatCantBeWrittenIsSaidAndNothingIsListed(t *testing.T) {
	f := newBackupFixture(t)
	// Something that isn't a folder stands where the backups folder goes, so nothing can be written there.
	if err := os.WriteFile(f.s.Dir(), []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := f.s.Make(context.Background(), backupStartup, "")
	var fail *Failure
	if !errors.As(err, &fail) || !strings.HasPrefix(fail.What, "couldn't make the backup, and none was kept") {
		t.Fatalf("Make = %v", err)
	}
	if n := count(t, f.db, `SELECT count(*) FROM backups`); n != 0 {
		t.Fatalf("%d rows for a backup that couldn't be written", n)
	}
	// And the list says it couldn't look in the folder: never an empty list passed off as "no backups".
	if _, err := f.s.List(context.Background()); err == nil {
		t.Fatal("List of a backups folder that can't be read must fail, not answer empty")
	}
}

// backups-safety test 1 (R3.6c fix round 2): a start stopped while its backup was being made leaves that backup's
// working file; the next start's backup in the same second has the same name. In a backups folder HOPS may not
// write to, the leftover can't be removed, and the backup failed with no cause ("file is not a database" isn't one
// HOPS can name). The cause is that HOPS may not delete in the folder: said, never only the lead.
func TestABackupBlockedByALeftoverItCantRemoveSaysWhy(t *testing.T) {
	f := newBackupFixture(t)
	f.make(t, backupStartup)
	next := f.now + 1000 // the fixture's clock: the next backup's moment
	name := backupNamePrefix + hopstime.FileStamp(time.UnixMilli(next)) + "_" + backupNameWord(backupStartup, "") + backupNameSuffix
	if err := os.WriteFile(filepath.Join(f.s.Dir(), backupTempPrefix+name+".tmp"), []byte("half a copy"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(f.s.Dir(), 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(f.s.Dir(), 0o755) })
	_, err := f.s.Make(context.Background(), backupStartup, "")
	var fail *Failure
	if !errors.As(err, &fail) || !strings.HasPrefix(fail.What, "couldn't make the backup, and none was kept: HOPS isn't allowed to use a file in its data folder. ") {
		t.Fatalf("Make = %v", err)
	}
	if !strings.Contains(fail.Technical, backupTempPrefix+name+".tmp") {
		t.Fatalf("Details don't name the leftover: %q", fail.Technical)
	}
	if fact := f.s.Facts().Backup; fact == nil || fact.Why != fail.What {
		t.Fatalf("the start-up backup's fact = %+v", fact)
	}
}

// A backup that couldn't be made for a cause HOPS can name (here the disk is full): the words say why, then what
// to check.
func TestABackupThatCantBeMadeSaysWhy(t *testing.T) {
	f := newBackupFixture(t)
	f.s.SetHooks(BackupHooks{Create: func(string) error {
		return &fs.PathError{Op: "write", Path: "hops-backup.db", Err: syscall.ENOSPC}
	}})
	_, err := f.s.Make(context.Background(), backupByYou, "")
	var fail *Failure
	if !errors.As(err, &fail) || !strings.HasPrefix(fail.What, "couldn't make the backup, and none was kept: the disk is full. ") ||
		!strings.Contains(fail.What, "the disk is full. Check the disk HOPS keeps its data on has room, then try again") {
		t.Fatalf("Make = %v", err)
	}
	if _, ok := BackupMakeAdvice(err); !ok {
		t.Fatal("the advice isn't found for a failure that says its cause")
	}
}

// Dispatch 3.6e item 6: the room advice only where the cause is a full disk; a backup HOPS isn't allowed to write
// says HOPS's one data-folder sentence instead, and so does its advice for the page's warning.
func TestABackupHOPSMayNotWriteNamesTheDataFolderNotTheRoom(t *testing.T) {
	f := newBackupFixture(t)
	f.s.SetHooks(BackupHooks{Create: func(string) error {
		return &fs.PathError{Op: "open", Path: "hops-backup.db", Err: fs.ErrPermission}
	}})
	_, err := f.s.Make(context.Background(), backupByYou, "")
	var fail *Failure
	want := "Check that HOPS can use its data folder (About HOPS, ⓘ in the top bar, shows where)"
	if !errors.As(err, &fail) || !strings.Contains(fail.What, want) || strings.Contains(fail.What, "has room") {
		t.Fatalf("Make = %v", err)
	}
	if advice, ok := BackupMakeAdvice(err); !ok || advice != want {
		t.Fatalf("BackupMakeAdvice = %q, %v", advice, ok)
	}
	// A full disk keeps the room advice in both.
	f.s.SetHooks(BackupHooks{Create: func(string) error {
		return &fs.PathError{Op: "write", Path: "hops-backup.db", Err: syscall.ENOSPC}
	}})
	_, err = f.s.Make(context.Background(), backupByYou, "")
	if advice, ok := BackupMakeAdvice(err); !ok || advice != "Check the disk HOPS keeps its data on has room" {
		t.Fatalf("BackupMakeAdvice on a full disk = %q, %v", advice, ok)
	}
}

func TestADamagedDatabaseIsNeverBackedUp(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	if err := RecordDatabaseDamage(ctx, f.db, 5, "full-check", "page 7 is unreadable"); err != nil {
		t.Fatal(err)
	}
	_, err := f.s.Make(ctx, backupStartup, "")
	var damaged *DatabaseDamaged
	if !errors.As(err, &damaged) || damaged.Detail != "page 7 is unreadable" {
		t.Fatalf("Make = %v; want the damaged refusal", err)
	}
	if got := backupFilesIn(t, f.s.Dir()); len(got) != 0 {
		t.Fatalf("a damaged database was backed up: %v", got)
	}
	if fact := f.s.Facts().Backup; fact == nil || fact.Kind != BackupFactDamaged {
		t.Fatalf("fact = %+v", fact)
	}
}

func TestTheBackupBeforeASaveWaitsThenIsSkippedAndSaid(t *testing.T) {
	f := newBackupFixture(t)
	old := SaveBackupWait
	SaveBackupWait = 60 * time.Millisecond
	t.Cleanup(func() { SaveBackupWait = old })
	f.s.makeMu.Lock() // another backup is still being made
	_, err := f.s.Make(context.Background(), backupBeforeSave, "")
	f.s.makeMu.Unlock()
	var busy *BackupBusy
	if !errors.As(err, &busy) {
		t.Fatalf("Make = %v; want BackupBusy", err)
	}
	if fact := f.s.Facts().Backup; fact == nil || fact.Kind != BackupFactBusy {
		t.Fatalf("fact = %+v", fact)
	}
}

func TestAFailedUpgradeBackupStaysSaidUntilOneIsMade(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	f.s.SetHooks(BackupHooks{Create: func(reason string) error {
		if reason == backupBeforeUpgrade {
			return errors.New("no room")
		}
		return nil
	}})
	if _, err := f.s.Make(ctx, backupBeforeUpgrade, "3.2.1"); err == nil {
		t.Fatal("the upgrade backup should have failed")
	}
	f.make(t, backupStartup) // another backup working doesn't hide it
	if f.s.Facts().UpgradeBackup == nil {
		t.Fatal("a later start-up backup cleared the failed upgrade backup")
	}
	f.s.SetHooks(BackupHooks{})
	m, err := f.s.Make(ctx, backupBeforeUpgrade, "3.2.1")
	if err != nil {
		t.Fatal(err)
	}
	if !m.Backup.Pinned || m.Backup.UpgradeTo != "3.2.1" || !strings.HasSuffix(m.Backup.FileName, "_pre-upgrade-to-3.2.1.db.gz") {
		t.Fatalf("the upgrade backup: %+v", m.Backup)
	}
	if f.s.Facts().UpgradeBackup != nil {
		t.Fatal("the fact stayed after the upgrade backup was made")
	}
}

func TestTheCleanupKeepsPinnedAndTheNewestOthersAndSweepsPictures(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	pinned := f.make(t, backupByYou)
	var auto []Backup
	for i := 0; i < 3; i++ {
		auto = append(auto, f.make(t, backupStartup))
	}
	// The icon goes from the data; the four backups still need its picture.
	mustExec(t, f.db, `DELETE FROM icons`)
	if sw := f.s.Sweep(ctx); len(sw.Removed) != 0 {
		t.Fatalf("a picture a backup needs was swept: %v", sw.Removed)
	}
	f.keep = 3
	extra := f.make(t, backupStartup) // the fourth unpinned one: the oldest goes
	list, err := f.s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, b := range list.Backups {
		names = append(names, b.FileName)
	}
	want := []string{extra.FileName, auto[2].FileName, auto[1].FileName, pinned.FileName}
	if !slices.Equal(names, want) {
		t.Fatalf("after the clean-up: %v\nwant %v", names, want)
	}
	if _, err := os.Stat(filepath.Join(f.s.Dir(), auto[0].FileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the rotated backup's file is still there: %v", err)
	}
	// Delete every backup that needs the picture: the sweep then deletes its file and row.
	for _, n := range []string{pinned.FileName, auto[1].FileName, auto[2].FileName} {
		if _, err := f.s.Delete(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	if got := pictureFiles(t, f.p.Dir()); len(got) != 0 {
		t.Fatalf("pictures no backup needs are still there: %v", got)
	}
}

func TestACleanupThatCantDeleteSaysWhichAndKeepsTheRow(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	f.keep = 1
	first := f.make(t, backupStartup)
	f.s.SetHooks(BackupHooks{Remove: func(path string) error {
		if filepath.Base(path) == first.FileName {
			return os.ErrPermission
		}
		return os.Remove(path)
	}})
	m, err := f.s.Make(ctx, backupStartup, "") // the backup is made; its clean-up can't delete the old one
	if err != nil {
		t.Fatal(err)
	}
	_ = m
	fact := f.s.Facts().Rotation
	if fact == nil || len(fact.Failed) != 1 || fact.Failed[0].FileName != first.FileName ||
		fact.Failed[0].Why != "HOPS isn't allowed to change its backups folder" {
		t.Fatalf("the clean-up's failure isn't kept: %+v", fact)
	}
	if _, err := f.s.ByName(ctx, first.FileName); err != nil {
		t.Fatalf("the backup it couldn't delete must stay listed: %v", err)
	}
	// Clean up now, the admin's click, says it too.
	_, err = f.s.CleanupConfirmed(ctx, []string{first.FileName})
	var fail *Failure
	// Named by when it was made, to the second, in the HOPS time zone; never by its file name (owner 2026-12-05).
	if !errors.As(err, &fail) || !strings.Contains(fail.What, "couldn't delete the old backup made at "+hopstime.Words(time.UnixMilli(first.MadeAt))) ||
		strings.Contains(fail.What, first.FileName) || !strings.Contains(hopstime.Words(time.UnixMilli(first.MadeAt)), ":") {
		t.Fatalf("CleanupConfirmed = %v", err)
	}
	if got := fact.Failed[0]; got.MadeAt != first.MadeAt || got.Reason != first.Reason {
		t.Fatalf("the failure doesn't say which backup, as a page names it: %+v", got)
	}
	// Once it can be deleted the fact goes.
	f.s.SetHooks(BackupHooks{})
	if _, err := f.s.Rotate(ctx); err != nil {
		t.Fatal(err)
	}
	if f.s.Facts().Rotation != nil {
		t.Fatal("the fact stayed after the clean-up finished")
	}
}

func TestCleanupNowOnlyDeletesWhatIsStillPlannedAndNeverWhileDamaged(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	f.keep = 100
	a, b := f.make(t, backupStartup), f.make(t, backupStartup)
	c := f.make(t, backupStartup)
	f.keep = 1
	// Pinned since the preview: left alone.
	if err := f.s.SetPinned(ctx, a.FileName, true); err != nil {
		t.Fatal(err)
	}
	done, err := f.s.CleanupConfirmed(ctx, []string{a.FileName, b.FileName, c.FileName})
	if err != nil || !slices.Equal(done.Deleted, []string{b.FileName}) {
		t.Fatalf("CleanupConfirmed = %+v, %v; want only %s", done, err, b.FileName)
	}
	// The automatic clean-ups wait when told to; Clean up now doesn't.
	f.make(t, backupStartup)
	if err := RecordDatabaseDamage(ctx, f.db, 5, "full-check", "damaged"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.CleanupConfirmed(ctx, nil); !errors.Is(err, ErrCleanupWhileDamaged) {
		t.Fatalf("CleanupConfirmed while damaged = %v", err)
	}
}

func TestAutomaticCleanupsWaitWhenToldTo(t *testing.T) {
	f := newBackupFixture(t)
	f.keep = 1
	f.s.SetCleanupWait(f.now + 24*3600*1000)
	f.make(t, backupStartup)
	f.make(t, backupStartup)
	if n := count(t, f.db, `SELECT count(*) FROM backups`); n != 2 {
		t.Fatalf("a waiting clean-up deleted: %d backups left", n)
	}
	f.s.SetCleanupWait(0)
	if _, err := f.s.Rotate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := count(t, f.db, `SELECT count(*) FROM backups`); n != 1 {
		t.Fatalf("after the wait: %d backups, want 1", n)
	}
}

func TestLeftoversAreListedAndDeleted(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	b := f.make(t, backupByYou)
	// A backup file with no row, a row with no file, and a picture file nothing has a row for.
	stray := "hops-backup-2020-01-01_00-00-00Z_manual.db.gz"
	if err := os.WriteFile(filepath.Join(f.s.Dir(), stray), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	gone := f.make(t, backupStartup)
	if err := os.Remove(filepath.Join(f.s.Dir(), gone.FileName)); err != nil {
		t.Fatal(err)
	}
	pic := strings.Repeat("ab", 32) + ".png"
	if err := os.WriteFile(filepath.Join(f.p.Dir(), pic), []byte("left"), 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := f.s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.FilesWithNoRow) != 1 || list.FilesWithNoRow[0].Name != stray || list.FilesWithNoRow[0].Bytes != 1 {
		t.Fatalf("files with no row: %+v", list.FilesWithNoRow)
	}
	if len(list.PictureFiles) != 1 || list.PictureFiles[0].Name != pic {
		t.Fatalf("picture files with no row: %+v", list.PictureFiles)
	}
	missing := map[string]bool{}
	for _, lb := range list.Backups {
		missing[lb.FileName] = lb.FileMissing
	}
	if !missing[gone.FileName] || missing[b.FileName] {
		t.Fatalf("file-missing marks: %v", missing)
	}
	// A real backup, or a picture in use, is never deleted as a leftover.
	if err := f.s.DeleteBackupFileWithNoRow(ctx, b.FileName); !errors.Is(err, ErrNoLeftover) {
		t.Fatalf("deleting a real backup as a leftover = %v", err)
	}
	if err := f.s.DeletePictureFileWithNoRow(ctx, f.sha+".png"); !errors.Is(err, ErrNoLeftover) {
		t.Fatalf("deleting a used picture as a leftover = %v", err)
	}
	if err := f.s.DeleteBackupFileWithNoRow(ctx, "../hops.db"); !errors.Is(err, ErrNotABackupName) {
		t.Fatalf("a path that leaves the folder = %v", err)
	}
	if err := f.s.DeleteBackupFileWithNoRow(ctx, stray); err != nil {
		t.Fatal(err)
	}
	if err := f.s.DeletePictureFileWithNoRow(ctx, pic); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Delete(ctx, gone.FileName); err != nil { // a row whose file is gone: Delete removes the row
		t.Fatal(err)
	}
	list, err = f.s.List(ctx)
	if err != nil || len(list.FilesWithNoRow) != 0 || len(list.PictureFiles) != 0 || len(list.Backups) != 1 {
		t.Fatalf("after deleting the leftovers: %+v, %v", list, err)
	}
}

func TestAPictureTheSweepCantDeleteIsKeptAsAFactAndListed(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	b := f.make(t, backupByYou)
	mustExec(t, f.db, `DELETE FROM icons`)
	f.p.ops.remove = func(string) error { return os.ErrPermission }
	if _, err := f.s.Delete(ctx, b.FileName); err != nil {
		t.Fatal(err)
	}
	fact := f.s.Facts().Sweep
	if fact == nil || len(fact.NotRemoved) != 1 || fact.NotRemoved[0].File != f.sha+".png" {
		t.Fatalf("the sweep's fact: %+v", fact)
	}
	list, err := f.s.List(ctx)
	if err != nil || len(list.PictureFiles) != 1 || list.PictureFiles[0].Name != f.sha+".png" {
		t.Fatalf("the file isn't listed with Delete: %+v, %v", list, err)
	}
	if err := f.s.DeletePictureFileWithNoRow(ctx, f.sha+".png"); err != nil {
		t.Fatal(err)
	}
	if f.s.Facts().Sweep != nil {
		t.Fatal("the fact stayed after the admin deleted the file")
	}
}

func TestBackupTempsOfAStoppedBackupAreSwept(t *testing.T) {
	f := newBackupFixture(t)
	b := f.make(t, backupByYou)
	for _, n := range []string{backupTempPrefix + "x.tmp", archiveTempPrefix + "1.tmp", uploadTempPrefix + "2.tmp"} {
		if err := os.WriteFile(filepath.Join(f.s.Dir(), n), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.s.SweepBackupTemps(); err != nil {
		t.Fatal(err)
	}
	if got := backupFilesIn(t, f.s.Dir()); !slices.Equal(got, []string{b.FileName}) {
		t.Fatalf("after the sweep: %v", got)
	}
}

// Temporary files the start's sweep couldn't remove are a fact of the backups (Settings › Backups
// and a notice say it, never only the log), in plain words; the next sweep that removes them clears it.
func TestBackupTempsTheSweepCouldntRemoveAreAFact(t *testing.T) {
	f := newBackupFixture(t)
	stuck := filepath.Join(f.s.Dir(), backupTempPrefix+"stuck")
	if err := os.MkdirAll(filepath.Join(stuck, "inside"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(stuck, 0o500); err != nil { // its contents can't be removed
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(stuck, 0o700) })
	if err := f.s.SweepBackupTemps(); err == nil {
		t.Fatal("the sweep said nothing about a file it couldn't remove")
	}
	left := f.s.Facts().TempsLeft
	if left == nil || left.At == 0 || left.Why != "HOPS couldn't remove the temporary files left in its backups folder by an "+
		"interrupted backup, upload or download (HOPS isn't allowed to use a file in its data folder). They take room but change "+
		"nothing; HOPS tries again when it next starts. If this stays, "+plainerr.DataFolderCheck {
		t.Fatalf("the fact: %+v", left)
	}
	if err := os.Chmod(stuck, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SweepBackupTemps(); err != nil || f.s.Facts().TempsLeft != nil {
		t.Fatalf("a sweep that worked: %v, %+v", err, f.s.Facts().TempsLeft)
	}
}

// The safety backup before an upgrade is made once: a start that stopped after it finds it holds the data as it
// is and makes no second one; after any change to the data, or when its file can't be read, a new one is made.
func TestUpgradeBackupIsReusedWhileItHoldsTheData(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	first, reused, err := f.s.MakeUnlessCurrent(ctx, backupBeforeUpgrade, "3.3.0")
	if err != nil || reused {
		t.Fatalf("the first: %v reused=%v", err, reused)
	}
	again, reused, err := f.s.MakeUnlessCurrent(ctx, backupBeforeUpgrade, "3.3.0")
	if err != nil || !reused || again.Backup.FileName != first.Backup.FileName {
		t.Fatalf("the same data again: %v reused=%v %+v", err, reused, again)
	}
	if left := backupFilesIn(t, f.s.Dir()); len(left) != 1 {
		t.Fatalf("files: %v", left)
	}
	// Another release's backup is never this one's.
	other, reused, err := f.s.MakeUnlessCurrent(ctx, backupBeforeUpgrade, "3.4.0")
	if err != nil || reused || other.Backup.FileName == first.Backup.FileName {
		t.Fatalf("another release: %v reused=%v", err, reused)
	}
	// The data changed: a new one.
	mustExec(t, f.db, `UPDATE data_facts SET status_tracking_since_at = 3 WHERE id = 1`)
	changed, reused, err := f.s.MakeUnlessCurrent(ctx, backupBeforeUpgrade, "3.4.0")
	if err != nil || reused || changed.Backup.FileName == other.Backup.FileName {
		t.Fatalf("after a change: %v reused=%v", err, reused)
	}
	// Its file can't be read: a new one, never "the same".
	if err := os.WriteFile(filepath.Join(f.s.Dir(), changed.Backup.FileName), []byte("not gzip"), 0o600); err != nil {
		t.Fatal(err)
	}
	fresh, reused, err := f.s.MakeUnlessCurrent(ctx, backupBeforeUpgrade, "3.4.0")
	if err != nil || reused || fresh.Backup.FileName == changed.Backup.FileName {
		t.Fatalf("an unreadable earlier backup: %v reused=%v", err, reused)
	}
}

// R3.6b follow-up: the newest "Before the upgrade to <this release>" backup can be in the older form: the one the
// conversion from 3.0/3.1 made (an old backup, listed at the upgrade). New-form data with an older record then
// (a backup another 3.x made restored on a HOPS that jumped from 3.1 straight to this release, or a dev build's
// record set back by hand) is compared with it: an older-form backup never holds the data as it is now, so it
// is "not the same", said as that, never as "couldn't compare … no such table". A new one is made once, and the
// next start reuses that one (no new safety backup at every start).
func TestAnOlderFormUpgradeBackupIsNotTheDataAsItIsNow(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	name := "hops-backup-2027-01-01_00-00-00Z_pre-upgrade-to-3.3.0.db.gz"
	if err := os.MkdirAll(f.s.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.s.Dir(), name), anOldBackup(t, "v3.1.0", "before the upgrade", true), 0o600); err != nil {
		t.Fatal(err)
	}
	mustExec(t, f.db, `INSERT INTO backup_picture_sets (id) VALUES (900)`)
	mustExec(t, f.db, `INSERT INTO backups (file_name, made_at, reason, upgrade_to, pinned, bytes, content_sha256, picture_set_id)
VALUES (?, 1, 'before-upgrade', '3.3.0', 1, 10, '2222222222222222222222222222222222222222222222222222222222222222', 900)`, name)
	var logs strings.Builder
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	made, reused, err := f.s.MakeUnlessCurrent(ctx, backupBeforeUpgrade, "3.3.0")
	if err != nil || reused || made.Backup.FileName == name {
		t.Fatalf("with only the older-form backup: %v reused=%v %+v", err, reused, made)
	}
	if logs.Len() != 0 {
		t.Fatalf("an older-form backup was compared as if it were in the new form: %s", logs.String())
	}
	again, reused, err := f.s.MakeUnlessCurrent(ctx, backupBeforeUpgrade, "3.3.0")
	if err != nil || !reused || again.Backup.FileName != made.Backup.FileName {
		t.Fatalf("the next start made another: %v reused=%v %+v", err, reused, again)
	}
}

// Clean up now's preview counts the picture files only the backups it would delete need: never one a dashboard,
// the library or a kept backup still uses.
func TestPicturesOnlyForTheBackupsToDelete(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	old := f.make(t, backupBeforeSave) // needs the router icon
	if n, _, err := f.s.PicturesOnlyFor(ctx, []Backup{old}); err != nil || n != 0 {
		t.Fatalf("while the library uses it: %d %v", n, err)
	}
	mustExec(t, f.db, `DELETE FROM icons`)
	n, size, err := f.s.PicturesOnlyFor(ctx, []Backup{old})
	if err != nil || n != 1 || size <= 0 {
		t.Fatalf("only the old backup needs it: %d %d %v", n, size, err)
	}
	if n, _, err := f.s.PicturesOnlyFor(ctx, nil); err != nil || n != 0 {
		t.Fatalf("no backups: %d %v", n, err)
	}
	other := f.make(t, backupByYou) // made after the delete: doesn't need it
	if n, _, err := f.s.PicturesOnlyFor(ctx, []Backup{old, other}); err != nil || n != 1 {
		t.Fatalf("with a backup that doesn't need it: %d %v", n, err)
	}
	mustExec(t, f.db, `INSERT INTO backup_set_pictures (set_id, picture_sha256) SELECT picture_set_id, ? FROM backups WHERE id = ?`, f.sha, other.ID)
	if n, _, err := f.s.PicturesOnlyFor(ctx, []Backup{old}); err != nil || n != 0 {
		t.Fatalf("a kept backup needs it too: %d %v", n, err)
	}
}

// A backup's name is never given again within its second, even once the first is deleted: a page loaded before
// the delete must never act on a different backup under the name it showed.
func TestABackupNameIsNeverReusedWithinItsSecond(t *testing.T) {
	f := newBackupFixture(t)
	f.s.now = func() int64 { return f.now } // one second for every backup below
	first := f.make(t, backupByYou)
	if _, err := f.s.Delete(context.Background(), first.FileName); err != nil {
		t.Fatal(err)
	}
	second := f.make(t, backupByYou)
	if second.FileName == first.FileName {
		t.Fatalf("the deleted backup's name %s was given to the next one", first.FileName)
	}
}

// Deleting a leftover waits for a backup being made or added (its file stands a moment before its row), and a
// picture file an add is working on is never deleted as a leftover.
func TestALeftoverDeleteNeverTakesAFileStillBeingAdded(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	if err := os.MkdirAll(f.s.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	name := "hops-backup-2027-01-15_08-00-00Z_uploaded.db.gz"
	if err := os.WriteFile(filepath.Join(f.s.Dir(), name), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.s.makeMu.Lock() // an add, between putting its file in place and writing its row
	done := make(chan error, 1)
	go func() { done <- f.s.DeleteBackupFileWithNoRow(ctx, name) }()
	select {
	case err := <-done:
		f.s.makeMu.Unlock()
		t.Fatalf("the delete didn't wait for the add: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	if _, err := RecordBackup(ctx, f.db, NewBackup{FileName: name, MadeAt: f.now, AddedAt: f.now, Reason: backupAdded, Bytes: 1, ContentSHA256: testContent}, nil); err != nil {
		f.s.makeMu.Unlock()
		t.Fatal(err)
	}
	f.s.makeMu.Unlock()
	if err := <-done; !errors.Is(err, ErrNoLeftover) {
		t.Fatalf("deleting a backup that got its row = %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.s.Dir(), name)); err != nil {
		t.Fatalf("the added backup's file: %v", err)
	}

	pic := strings.Repeat("cd", 32) + ".png"
	path := filepath.Join(f.p.Dir(), pic)
	if err := os.WriteFile(path, []byte("arriving"), 0o600); err != nil {
		t.Fatal(err)
	}
	filesMu.Lock()
	inFlight[path]++
	filesMu.Unlock()
	err := f.s.DeletePictureFileWithNoRow(ctx, pic)
	filesMu.Lock()
	inFlight[path]--
	if inFlight[path] == 0 {
		delete(inFlight, path)
	}
	filesMu.Unlock()
	if !errors.Is(err, ErrNoLeftover) {
		t.Fatalf("deleting a picture an add is working on = %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the arriving picture: %v", err)
	}
}

// A backup made while HOPS couldn't check its database is marked, and why is kept as a fact (shown on Settings ›
// Backups and as a notice), never only the row's mark; the next checked backup clears it.
func TestABackupMadeWithoutItsCheckSaysWhy(t *testing.T) {
	f := newBackupFixture(t)
	f.s.SetHooks(BackupHooks{Check: func() error { return errors.New("database is locked") }})
	b := f.make(t, backupByYou)
	if !b.MadeWithoutCheck {
		t.Fatal("the backup isn't marked made without check")
	}
	u := f.s.Facts().Unchecked
	if u == nil || !u.FileUnchecked || !strings.Contains(u.Why, "couldn't run") || !strings.Contains(u.Detail, "database is locked") || u.At == 0 {
		t.Fatalf("the fact: %+v", u)
	}
	f.s.SetHooks(BackupHooks{})
	if b := f.make(t, backupByYou); b.MadeWithoutCheck {
		t.Fatal("a checked backup is marked")
	}
	if u := f.s.Facts().Unchecked; u != nil {
		t.Fatalf("still said after a checked backup: %+v", u)
	}
}

// A safety backup before an upgrade that the admin has unpinned since is never reused: it may be cleaned up, and
// the safety backup must never be (tenet 9), so a new, pinned one is made.
func TestAnUnpinnedUpgradeBackupIsNeverReused(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	first, _, err := f.s.MakeUnlessCurrent(ctx, backupBeforeUpgrade, "3.3.0")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetPinned(ctx, first.Backup.FileName, false); err != nil {
		t.Fatal(err)
	}
	again, reused, err := f.s.MakeUnlessCurrent(ctx, backupBeforeUpgrade, "3.3.0")
	if err != nil || reused || again.Backup.FileName == first.Backup.FileName || !again.Backup.Pinned {
		t.Fatalf("after unpinning: %v reused=%v %+v", err, reused, again)
	}
}

// Review R26-3: a backup refused because the database is damaged keeps no SQLite words in its fact (Settings › Backups
// says "HOPS's database is damaged" from it); they are in HOPS's log, from where the damage was found.
func TestARefusedBackupsFactCarriesNoCheckWords(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	if err := RecordDatabaseDamage(ctx, f.db, 5, "full-check", "row 7 missing from index sqlite_autoindex_tiles_1"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Make(ctx, backupStartup, ""); err == nil {
		t.Fatal("a damaged database was backed up")
	}
	fact := f.s.Facts().Backup
	if fact == nil || fact.Kind != BackupFactDamaged || strings.Contains(fact.Why, "row 7") {
		t.Fatalf("fact = %+v", fact)
	}
}
