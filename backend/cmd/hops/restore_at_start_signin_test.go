package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Phase 3.6b: a restore staged on Settings › Backups is applied at the next start, before the start opens
// hops.db. Signing in reads hops.db's admin row, so the password chosen for the restore comes
// with the restored data, and nothing else follows it.

// restoredPassword is the admin password chosen for a restore (Settings › Backups asks for a new one: R17).
const restoredPassword = "the-restored-password"

// restoredHash is restoredPassword's hash, as the Backups page stages it.
var restoredHash = func() string {
	h, err := bcrypt.GenerateFromPassword([]byte(restoredPassword), bcrypt.MinCost)
	if err != nil {
		panic(err)
	}
	return string(h)
}()

// startedInstall is a data folder the start has converted, with its store closed again (as at a stop).
func startedInstall(t *testing.T) string {
	t.Helper()
	dir := filepath.Dir(olderData(t, fixtureDoc(t, "v2_basic.v31.json")))
	sw := runStart(t, dir, "3.2.0")
	if sw.Unsafe != nil || sw.Outcome.Failed {
		t.Fatalf("%+v %+v", sw.Unsafe, sw.Outcome)
	}
	if err := sw.Store.Close(); err != nil { // Windows never moves a file that is still open
		t.Fatal(err)
	}
	return dir
}

// stageIn stages the restore of the backup chosen by pick, on the store of dir, and closes it again.
func stageIn(t *testing.T, dir string, pick func(s *store.BackupService) string) {
	t.Helper()
	db, err := sqlitefile.Open(store.LiveDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := store.NewBackupService(db, dir, store.NewPictures(filepath.Join(dir, "pictures")), nil)
	if _, err := s.StageRestore(context.Background(), pick(s), restoredHash); err != nil {
		t.Fatalf("StageRestore: %v", err)
	}
}

// signInAt signs in with password on dir's hops.db, through the sign-in HOPS runs (newSignIns), and says
// whether it was let in.
func signInAt(t *testing.T, dir, password string) (session string, ok bool) {
	t.Helper()
	db, err := sqlitefile.Open(store.LiveDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	res, err := newSignIns(db).LoginReplacing(password, 24, "")
	if errors.Is(err, auth.ErrInvalidCredentials) {
		return "", false
	}
	if err != nil {
		t.Fatal(err)
	}
	return res.SessionID, true
}

// sessionAt: session is still signed in on dir's hops.db.
func sessionAt(t *testing.T, dir, session string) bool {
	t.Helper()
	db, err := sqlitefile.Open(store.LiveDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = newSignIns(db).ValidateSession(session)
	return err == nil
}

// setPasswordAt gives dir's admin password (as Change password does).
func setPasswordAt(t *testing.T, dir, password string) {
	t.Helper()
	db, err := sqlitefile.Open(store.LiveDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h, _ := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err := store.SetAdmin(context.Background(), db, store.Admin{Username: "admin", PasswordHash: string(h)}); err != nil {
		t.Fatal(err)
	}
}

// An older backup (the upgrade's own safety backup, old form): converted into hops.db, and the password chosen for
// the restore signs in, the one before it doesn't, and no sign-in from before the restore lasts; the next start
// goes on.
func TestARestoreOfAnOlderBackupSignsInWithTheRestoredPassword(t *testing.T) {
	dir := startedInstall(t)
	setPasswordAt(t, dir, "the-password-before")
	before, ok := signInAt(t, dir, "the-password-before")
	if !ok {
		t.Fatal("couldn't sign in before the restore")
	}
	stageIn(t, dir, func(*store.BackupService) string { return filepath.Base(safetyBackups(t, dir)[0]) })
	if formOf(t, store.LiveDBPath(dir)+restoreswap.PendingRestoreSuffix) == store.FormNew {
		t.Fatal("the staged backup isn't in an older form")
	}
	r, unsafe := applyRestoreAtStart(context.Background(), dir, "3.2.0", noFetch)
	if unsafe != nil || r.Err != nil || !r.applied() {
		t.Fatalf("%+v %v %+v", r, r.Err, unsafe)
	}
	if formOf(t, store.LiveDBPath(dir)) != store.FormNew {
		t.Fatal("hops.db isn't in the new form after the restore")
	}
	if _, ok := signInAt(t, dir, restoredPassword); !ok {
		t.Fatal("the restored password doesn't sign in")
	}
	if _, ok := signInAt(t, dir, "the-password-before"); ok {
		t.Fatal("the password from before the restore still signs in")
	}
	if sessionAt(t, dir, before) {
		t.Fatal("a sign-in from before the restore lasted")
	}
	// The next start: it finds the new form and goes on, and the restored password still signs in.
	sw := runStart(t, dir, "3.2.0")
	if sw.Unsafe != nil || sw.Outcome.Failed {
		t.Fatalf("the next start: %+v %+v", sw.Unsafe, sw.Outcome)
	}
	_ = sw.Store.Close()
	if _, ok := signInAt(t, dir, restoredPassword); !ok {
		t.Fatal("the restored password doesn't sign in after the next start")
	}
}

// A backup in this HOPS's form: the password chosen for the restore signs in, the one before it doesn't, and no
// sign-in from before the restore lasts.
func TestARestoreOfANewBackupSignsInWithTheRestoredPassword(t *testing.T) {
	dir := startedInstall(t)
	setPasswordAt(t, dir, "the-password-before")
	before, ok := signInAt(t, dir, "the-password-before")
	if !ok {
		t.Fatal("couldn't sign in before the restore")
	}
	stageIn(t, dir, func(s *store.BackupService) string {
		m, err := s.Make(context.Background(), store.BackupByYou, "")
		if err != nil {
			t.Fatal(err)
		}
		return m.Backup.FileName
	})
	r, unsafe := applyRestoreAtStart(context.Background(), dir, "3.2.0", noFetch)
	if unsafe != nil || r.Err != nil || !r.applied() {
		t.Fatalf("%+v %v %+v", r, r.Err, unsafe)
	}
	if _, ok := signInAt(t, dir, restoredPassword); !ok {
		t.Fatal("the restored password doesn't sign in")
	}
	if _, ok := signInAt(t, dir, "the-password-before"); ok {
		t.Fatal("the password from before the restore still signs in")
	}
	if sessionAt(t, dir, before) {
		t.Fatal("a sign-in from before the restore lasted")
	}
}

// Signing in lasts across a restart: the session made on one start's hops.db still signs in on the next.
func TestASignInLastsAcrossARestart(t *testing.T) {
	dir := startedInstall(t)
	setPasswordAt(t, dir, "the-password")
	session, ok := signInAt(t, dir, "the-password")
	if !ok {
		t.Fatal("couldn't sign in")
	}
	sw := runStart(t, dir, "3.2.0") // the restart
	if sw.Unsafe != nil || sw.Outcome.Failed {
		t.Fatalf("the restart: %+v %+v", sw.Unsafe, sw.Outcome)
	}
	if _, err := newSignIns(sw.Store).ValidateSession(session); err != nil {
		t.Fatalf("the sign-in didn't last across the restart: %v", err)
	}
}

// Nothing staged: nothing happens, and nothing is said.
func TestAStartWithNoRestoreStagedDoesNothing(t *testing.T) {
	dir := startedInstall(t)
	r, unsafe := applyRestoreAtStart(context.Background(), dir, "3.2.0", noFetch)
	if unsafe != nil || r.Err != nil || r.applied() {
		t.Fatalf("%+v %v %+v", r, r.Err, unsafe)
	}
}

// `hops unpack-backup` (putting a backup back by hand) unpacks a backup in this HOPS's form: it is checked as Settings ›
// Backups checks one, never refused for lacking the old form's tables.
func TestUnpackBackupTakesABackupInThisHOPSsForm(t *testing.T) {
	dir := startedInstall(t)
	db, err := sqlitefile.Open(store.LiveDBPath(dir))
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
	plain := filepath.Join(s.Dir(), store.UnpackedPrefix+strings.TrimSuffix(m.Backup.FileName, ".gz"))
	if formOf(t, plain) != store.FormNew {
		t.Fatal("the unpacked file isn't the backup's database")
	}
}

// Phase 3.6c: what the start did with a staged restore is the store's notices, never the old manager's: a restore
// whose staged file is spoilt is a restore-failed notice kept by its cause, with its unpacked copy's fact and the
// technical cause behind Details; nothing is left unsaved.
func TestAFailedRestoreAtStartIsTheStoresNotice(t *testing.T) {
	dir := startedInstall(t)
	stageIn(t, dir, func(s *store.BackupService) string {
		m, err := s.Make(context.Background(), store.BackupByYou, "")
		if err != nil {
			t.Fatal(err)
		}
		return m.Backup.FileName
	})
	if err := os.WriteFile(restoreswap.PendingRestorePath(store.LiveDBPath(dir)), []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, unsafe := applyRestoreAtStart(context.Background(), dir, "3.2.0", noFetch)
	if unsafe != nil || r.Err == nil {
		t.Fatalf("%+v %v %+v", r, r.Err, unsafe)
	}
	db, err := sqlitefile.Open(store.LiveDBPath(dir))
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
