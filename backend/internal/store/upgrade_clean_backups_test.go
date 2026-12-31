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
	"time"
)

// Task 3.12 f5 (owner, 2026-12-17: "Yes, clean them"; by R17, every released HOPS's own backups): at the upgrade, the
// backups a released HOPS made in backups/ (2.2.1's, 3.0.x's and 3.1.0's plain .db files) lose the admin password and
// every sign-in, by the one older-form scrub; everything else in them stays, and they stay in their release's form. A
// backup HOPS couldn't clean is left as it was and named in the upgrade's list with what to do; the upgrade carries on.

// withSignIns are the rows a released HOPS's backup held that can sign in: the admin's password and a live sign-in.
var withSignIns = []string{
	`INSERT INTO users (id, username, password_hash, must_change_password) VALUES (1, 'admin', '$2a$10$abcdefghijklmnopqrstuv', 0)`,
	`INSERT INTO sessions (id, user_id, expires_at) VALUES ('still-live', 1, '2099-01-01 00:00:00')`,
}

// aMonthAgo is the saved date the backups' files are given, so the test sees it kept.
var aMonthAgo = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

// putOldBackupWithSignIns writes the backup file name, in release's form, holding withSignIns, saved a month ago.
func (in *oldInst) putOldBackupWithSignIns(release, name, note string) {
	in.t.Helper()
	in.put("backups/"+name, anOldBackup(in.t, release, note, false, withSignIns...))
	if err := os.Chtimes(in.path("backups/"+name), aMonthAgo, aMonthAgo); err != nil {
		in.t.Fatal(err)
	}
}

// backupFileDump reads the backup file at path, read-only: its tables but the sign-in rows, how many passwords and
// sign-ins it holds, and its form.
func backupFileDump(t *testing.T, path string) (dump string, hashes, sessions int, form string) {
	t.Helper()
	db, err := openCopyReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	dump = withoutSignIns(dumpDB(t, db))
	hashes = count(t, db, `SELECT count(*) FROM users WHERE password_hash <> ''`)
	sessions = count(t, db, `SELECT count(*) FROM sessions`)
	f, err := FindForm(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	return dump, hashes, sessions, f
}

func TestTheUpgradeCleansEachReleasesOwnBackups(t *testing.T) {
	for _, rel := range upgradeReleases {
		t.Run(rel.file, func(t *testing.T) {
			testClock(t)
			in := oldInstall(t, rel.file, rel.doc)
			in.putOldBackupWithSignIns(rel.file, oldStartup, "startup")
			in.putOldBackupWithSignIns(rel.file, oldAdded, "added")
			type was struct {
				dump string
				form string
			}
			before := map[string]was{}
			for _, name := range []string{oldStartup, oldAdded} {
				d, hashes, sessions, f := backupFileDump(t, in.path("backups/"+name))
				if hashes != 1 || sessions != 1 {
					t.Fatalf("the fixture: %d passwords, %d sign-ins", hashes, sessions)
				}
				before[name] = was{d, f}
			}
			in.mustUpgrade()

			for _, name := range []string{oldStartup, oldAdded} {
				path := in.path("backups/" + name)
				d, hashes, sessions, f := backupFileDump(t, path)
				if hashes != 0 || sessions != 0 {
					t.Errorf("%s still holds %d passwords and %d sign-ins", name, hashes, sessions)
				}
				if d != before[name].dump {
					t.Errorf("%s: something besides the password and sign-ins changed:\nbefore:\n%s\nafter:\n%s", name, before[name].dump, d)
				}
				if f != before[name].form {
					t.Errorf("%s is now in the form %q, was %q", name, f, before[name].form)
				}
				info, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				if !info.ModTime().Equal(aMonthAgo) {
					t.Errorf("%s: its saved date is now %v, was %v", name, info.ModTime().UTC(), aMonthAgo)
				}
				// Settings › Backups shows the file's size as it is now.
				wantRows(t, in.db, `SELECT bytes FROM backups WHERE file_name = '`+name+`'`, strconv.FormatInt(info.Size(), 10))
				// Names are still never written into it (S9): HOPS's own record keeps them.
				if got := pictureNamesInOrNone(t, path); got != nil {
					t.Errorf("names were written into %s: %v", name, got)
				}
			}
			want := "Backups: HOPS removed your old admin password and every sign-in from the 2 backups your older HOPS made, " +
				"as it does for every backup it keeps. Everything else in them is kept, and restoring one asks you for a new " +
				"password. Nothing to do"
			if !listed(t, in.db, want) {
				t.Fatalf("the list doesn't say the backups were cleaned: %q", listing(t, in.db))
			}
			if _, err := os.Stat(in.path("backups/" + upgradeCleanWork)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("the clean's copy is left: %v", err)
			}
		})
	}
}

// A backup cleaned at the upgrade still restores here: its print is the one its download, added back, has, and the
// Restore dialog's password signs in.
func TestACleanedBackupStillRestores(t *testing.T) {
	testClock(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v3_showcase_export.json")
	in.putOldBackupWithSignIns("v3.1.0", oldStartup, "startup")
	in.mustUpgrade()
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
	wantRows(t, in.db, `SELECT content_sha256 FROM backups WHERE file_name = '`+oldStartup+`'`, printOfFile(t, downloaded))
	if _, err := s.StageRestore(ctx, oldStartup, newHash); err != nil {
		t.Fatalf("StageRestore: %v", err)
	}
	applied, err := ApplyRestore(ctx, in.stopped(), "3.2.0", unreached)
	if err != nil || !applied.Applied() {
		t.Fatalf("ApplyRestore: %+v, %v", applied, err)
	}
	a, err := ReadAdmin(ctx, openLiveDB(t, in.dir))
	if err != nil || a.PasswordHash != newHash {
		t.Fatalf("the restored admin: %+v %v", a, err)
	}
}

// A clean that fails leaves the backup as it was and names it in the list, with what to do; the upgrade carries on,
// and the others are cleaned. A damaged backup can't be cleaned either: said the same way.
func TestABackupHOPSCouldntCleanIsLeftAsItWasAndSaid(t *testing.T) {
	testClock(t)
	in := oldInstall(t, "v2.2.1", "configdoc/testdata/v2_basic.json")
	in.putOldBackupWithSignIns("v2.2.1", oldStartup, "fail-this-one")
	in.putOldBackupWithSignIns("v2.2.1", oldAdded, "added")
	const broken = "hops-backup-2026-01-03_03-04-05_startup.db"
	in.put("backups/"+broken, []byte("SQLite format 3\x00not really a database"))
	cleanBackupScrub = func(ctx context.Context, path string) (string, error) {
		if b, _ := os.ReadFile(path); bytes.Contains(b, []byte("fail-this-one")) {
			return "", errors.New("the disk said no")
		}
		return scrubAnyForm(ctx, path)
	}
	t.Cleanup(func() { cleanBackupScrub = scrubAnyForm })
	keep := map[string][]byte{}
	for _, name := range []string{oldStartup, broken} {
		b, err := os.ReadFile(in.path("backups/" + name))
		if err != nil {
			t.Fatal(err)
		}
		keep[name] = b
	}

	res := in.mustUpgrade()
	if !res.Converted || res.NotRecorded != nil {
		t.Fatalf("%+v", res)
	}
	for name, b := range keep {
		after, err := os.ReadFile(in.path("backups/" + name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(after, b) {
			t.Errorf("%s was changed by a clean that failed", name)
		}
	}
	if _, hashes, sessions, _ := backupFileDump(t, in.path("backups/"+oldAdded)); hashes != 0 || sessions != 0 {
		t.Error("the backup that could be cleaned wasn't")
	}
	const notCleaned = "Backups: HOPS couldn't remove your old admin password and sign-ins from your backup from {backup made}, " +
		"made by your older HOPS, so it may still hold them: putting it back by hand under that HOPS would let your old " +
		"password sign in. To delete it: on Settings › Backups, click the bin button (Delete) on its row"
	for _, name := range []string{oldStartup, broken} {
		if !listedWith(t, in.db, notCleaned, name) {
			t.Errorf("%s isn't named as not cleaned: %q", name, listing(t, in.db))
		}
	}
	for _, l := range listingLines(t, in.db) {
		if strings.HasPrefix(l.Words, "Backups: HOPS couldn't remove your old admin password") && !l.LookAt {
			t.Errorf("a backup still holding the old password is a line to look at: %+v", l)
		}
	}
	if !listed(t, in.db, "Backups: HOPS removed your old admin password and every sign-in from the backup your older HOPS made") {
		t.Fatalf("the one cleaned isn't said: %q", listing(t, in.db))
	}
}

// Older data whose backups folder holds none of its release's own backups: nothing is said about cleaning.
func TestAnUpgradeWithNoOlderBackupsSaysNothingOfCleaning(t *testing.T) {
	testClock(t)
	in := oldInstall(t, "v3.0.1", "configdoc/testdata/v2_basic.v31.json")
	for _, rel := range []string{oldStartup, oldStartup + ".images.json", oldAdded, oldAdded + ".images.json", ".images"} {
		if err := os.RemoveAll(in.path("backups/" + rel)); err != nil {
			t.Fatal(err)
		}
	}
	in.mustUpgrade()
	for _, c := range storedChanges(t, in.db) {
		if c.Kind == ChangeBackupsCleaned || c.Kind == ChangeBackupNotCleaned {
			t.Errorf("said: %q", c.Words())
		}
	}
}

// A start that stopped after the commit, before the clean: the next start cleans them, as it finishes the tidy.
func TestAResumedTidyCleansTheOlderBackups(t *testing.T) {
	testClock(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	in.putOldBackupWithSignIns("v3.1.0", oldStartup, "startup")
	upgradeStepForTest = func(s string, _ querier) error {
		if s == stepCommit {
			return errors.New("stopped")
		}
		return nil
	}
	t.Cleanup(func() { upgradeStepForTest = nil })
	in.mustUpgrade()
	upgradeStepForTest = nil
	if _, hashes, _, _ := backupFileDump(t, in.path("backups/"+oldStartup)); hashes != 1 {
		t.Fatal("the stop came after the clean: the test proves nothing")
	}
	in.mustUpgrade()
	path := in.path("backups/" + oldStartup)
	if _, hashes, sessions, _ := backupFileDump(t, path); hashes != 0 || sessions != 0 {
		t.Fatalf("the resumed tidy didn't clean it: %d passwords, %d sign-ins", hashes, sessions)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	wantRows(t, in.db, `SELECT bytes FROM backups WHERE file_name = '`+oldStartup+`'`, strconv.FormatInt(info.Size(), 10))
}
