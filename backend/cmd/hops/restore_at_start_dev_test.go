//go:build dev

package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Phase 3.6b: a restore staged on Settings › Backups is applied at the next start, before the switch opens
// hops.db, and the old code's copy follows it (sign-in still reads it until phase 3.12).

const restoredHash = "$2a$10$restoredrestoredrestoredrestoredrestoredrestored12"

// switchedInstall is a data folder the switch has converted, with its store closed again (as at a stop).
func switchedInstall(t *testing.T) string {
	t.Helper()
	dir := filepath.Dir(olderData(t, fixtureDoc(t, "v2_basic.v31.json")))
	sw := runSwitch(t, dir, "3.2.0")
	if sw.Unsafe != nil || sw.Outcome.Failed {
		t.Fatalf("%+v %+v", sw.Unsafe, sw.Outcome)
	}
	return dir
}

// stageIn stages the restore of the backup chosen by pick, on the store of dir, and closes it again.
func stageIn(t *testing.T, dir string, pick func(s *store.BackupService) string) {
	t.Helper()
	db, err := database.Open(store.LiveDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := store.NewBackupService(db, dir, store.NewPictures(filepath.Join(dir, "pictures")), nil)
	if _, err := s.StageRestore(context.Background(), pick(s), restoredHash); err != nil {
		t.Fatalf("StageRestore: %v", err)
	}
}

func oldCopyRow(t *testing.T, dir, q string) string {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, oldDBName)+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v sql.NullString
	if err := db.QueryRow(q).Scan(&v); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return v.String
}

// An older backup (the upgrade's own safety backup, old form): converted into hops.db; the old code's copy
// becomes that backup's own old data, with the new admin password and no sign-ins; the next start goes on.
func TestARestoreOfAnOlderBackupGivesTheOldCodesCopyItsOldData(t *testing.T) {
	dir := switchedInstall(t)
	stageIn(t, dir, func(*store.BackupService) string { return filepath.Base(safetyBackups(t, dir)[0]) })
	r, unsafe := applyRestoreAtStart(context.Background(), dir, "3.2.0", noFetch)
	if unsafe != nil || r.Err != nil || !r.applied() || r.Applied.Converted == nil {
		t.Fatalf("%+v %v %+v", r, r.Err, unsafe)
	}
	if len(r.Notes) != 0 {
		t.Fatalf("notes: %v", r.Notes)
	}
	if got := oldCopyRow(t, dir, `SELECT password_hash FROM users ORDER BY id LIMIT 1`); got != restoredHash {
		t.Fatalf("the old copy's admin password: %q", got)
	}
	if exists(filepath.Join(dir, oldDBName+restoredOldSuffix)) {
		t.Fatal("the waiting copy is left")
	}
	if formOf(t, filepath.Join(dir, oldDBName)) == store.FormNew || formOf(t, store.LiveDBPath(dir)) != store.FormNew {
		t.Fatal("the forms are wrong after the restore")
	}
	// The next start: the switch finds the new form and the old code's copy, and goes on.
	sw := runSwitch(t, dir, "3.2.0")
	if sw.Unsafe != nil || sw.Outcome.Failed {
		t.Fatalf("the next start: %+v %+v", sw.Unsafe, sw.Outcome)
	}
}

// A backup in this HOPS's form: the old code's copy keeps its data, takes the new admin password, and
// loses its sign-ins.
func TestARestoreOfANewBackupGivesTheOldCodesCopyTheNewPassword(t *testing.T) {
	dir := switchedInstall(t)
	odb, err := database.Open(filepath.Join(dir, oldDBName))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := odb.Exec(`INSERT INTO sessions (id, user_id, expires_at) VALUES ('t1', (SELECT min(id) FROM users), '2999-01-01')`); err != nil {
		t.Fatal(err)
	}
	odb.Close()
	stageIn(t, dir, func(s *store.BackupService) string {
		m, err := s.Make(context.Background(), store.BackupByYou, "")
		if err != nil {
			t.Fatal(err)
		}
		return m.Backup.FileName
	})
	r, unsafe := applyRestoreAtStart(context.Background(), dir, "3.2.0", noFetch)
	if unsafe != nil || r.Err != nil || !r.applied() || r.Applied.Converted != nil {
		t.Fatalf("%+v %v %+v", r, r.Err, unsafe)
	}
	// Only signing in reads the old copy, and it takes the new password: nothing of the admin's is stale, so
	// nothing is said (R29; phase 3.10 b5c).
	if len(r.Notes) != 0 {
		t.Fatalf("notes: %+v", r.Notes)
	}
	if got := oldCopyRow(t, dir, `SELECT password_hash FROM users ORDER BY id LIMIT 1`); got != restoredHash {
		t.Fatalf("the old copy's admin password: %q", got)
	}
	if got := oldCopyRow(t, dir, `SELECT count(*) FROM sessions`); got != "0" {
		t.Fatalf("%s sign-ins left in the old copy", got)
	}
}

// Nothing staged: nothing happens, and nothing is said.
func TestAStartWithNoRestoreStagedDoesNothing(t *testing.T) {
	dir := switchedInstall(t)
	r, unsafe := applyRestoreAtStart(context.Background(), dir, "3.2.0", noFetch)
	if unsafe != nil || r.Err != nil || r.applied() || len(r.Notes) != 0 {
		t.Fatalf("%+v %v %+v", r, r.Err, unsafe)
	}
}

// `hops unpack-backup` (putting a backup back by hand) unpacks a backup in this HOPS's form: it is checked as Settings ›
// Backups checks one, never refused for lacking the old form's tables.
func TestUnpackBackupTakesABackupInThisHOPSsForm(t *testing.T) {
	dir := switchedInstall(t)
	db, err := database.Open(store.LiveDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	s := store.NewBackupService(db, dir, store.NewPictures(filepath.Join(dir, "pictures")), nil)
	m, err := s.Make(context.Background(), store.BackupByYou, "")
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	var out, errOut strings.Builder
	if code := runUnpackBackup([]string{filepath.Join(s.Dir(), m.Backup.FileName)}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	plain := filepath.Join(s.Dir(), database.UnpackedPrefix+strings.TrimSuffix(m.Backup.FileName, ".gz"))
	if formOf(t, plain) != store.FormNew {
		t.Fatal("the unpacked file isn't the backup's database")
	}
}

// Phase 3.6c: what the start did with a staged restore is the store's notices, never the old manager's: a restore
// whose staged file is spoilt is a restore-failed notice kept by its cause, with its unpacked copy's fact and the
// technical cause behind Details; nothing is left unsaved.
func TestAFailedRestoreAtStartIsTheStoresNotice(t *testing.T) {
	dir := switchedInstall(t)
	stageIn(t, dir, func(s *store.BackupService) string {
		m, err := s.Make(context.Background(), store.BackupByYou, "")
		if err != nil {
			t.Fatal(err)
		}
		return m.Backup.FileName
	})
	if err := os.WriteFile(database.PendingRestorePath(store.LiveDBPath(dir)), []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, unsafe := applyRestoreAtStart(context.Background(), dir, "3.2.0", noFetch)
	if unsafe != nil || r.Err == nil {
		t.Fatalf("%+v %v %+v", r, r.Err, unsafe)
	}
	// The staged file's form couldn't be read, but the restore didn't happen: signing in is as it was, so the old
	// copy has nothing to say (R29; phase 3.10 b5c).
	if len(r.Notes) != 0 {
		t.Fatalf("notes: %+v", r.Notes)
	}
	db, err := database.Open(store.LiveDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	unsaved, journal := reportRestore(db, r)
	if len(unsaved) != 0 || journal != "" {
		t.Fatalf("unsaved %+v, journal %q", unsaved, journal)
	}
	ns, err := store.ListNotices(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	var failed *store.ShownNotice
	for i := range ns {
		if ns[i].Kind == "restore-failed" {
			failed = &ns[i]
		}
	}
	if failed == nil || failed.BackupWhen == "" || failed.When == "" ||
		!strings.HasPrefix(failed.Words, "Couldn't restore the backup from "+failed.BackupWhen+" when HOPS restarted ("+failed.When+"): ") ||
		!strings.Contains(failed.Words, "HOPS is still running on the data it had before") ||
		!strings.Contains(failed.Words, `as "Restore that failed", with the down-arrow button (Download) and the bin button (Delete)`) {
		t.Fatalf("%+v", ns)
	}
}

// An older backup whose old data couldn't be kept for the old code's copy: the copy keeps its data from before, takes
// the restored admin password and loses its sign-ins, so signing in is right and nothing is said (R29; phase 3.10
// b5c). Something left where the kept data goes is never used as the copy.
func TestARestoreWhoseOldDataCouldntBeKeptStillGivesTheNewPassword(t *testing.T) {
	dir := switchedInstall(t)
	stageIn(t, dir, func(*store.BackupService) string { return filepath.Base(safetyBackups(t, dir)[0]) })
	waiting := filepath.Join(dir, oldDBName+restoredOldSuffix)
	if err := os.MkdirAll(filepath.Join(waiting, "in-the-way"), 0o700); err != nil {
		t.Fatal(err)
	}
	r, unsafe := applyRestoreAtStart(context.Background(), dir, "3.2.0", noFetch)
	if unsafe != nil || r.Err != nil || !r.applied() {
		t.Fatalf("%+v %v %+v", r, r.Err, unsafe)
	}
	if len(r.Notes) != 0 {
		t.Fatalf("notes: %+v", r.Notes)
	}
	if got := oldCopyRow(t, dir, `SELECT password_hash FROM users ORDER BY id LIMIT 1`); got != restoredHash {
		t.Fatalf("the old copy's admin password: %q", got)
	}
	if got := oldCopyRow(t, dir, `SELECT count(*) FROM sessions`); got != "0" {
		t.Fatalf("%s sign-ins left in the old copy", got)
	}
}
