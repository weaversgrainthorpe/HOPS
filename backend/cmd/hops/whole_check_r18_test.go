package main

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"syscall"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/selfinstall"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The review of Task 9.18 (R18-1 to R18-6): what the "can't start" page, its log lines and `hops unpack-backup` say.

// newFormData is this HOPS's own data in a new folder, last used by lastRun.
func newFormData(t *testing.T, lastRun string) string {
	t.Helper()
	dir := t.TempDir()
	first := runStart(t, dir, "3.2.0")
	if _, err := first.Store.Exec(`UPDATE data_facts SET last_run_version = ?`, lastRun); err != nil {
		t.Fatal(err)
	}
	if err := first.Store.Close(); err != nil {
		t.Fatal(err)
	}
	return dir
}

// R18-1: a damaged database is never backed up, so an upgrade of one is refused each time. The page says that it is damaged and
// has the steps to put a backup back, never "check the data folder and the disk, then start HOPS again", which helps nobody.
func TestADamagedDatabaseBeforeAnUpgradeIsSaidSo(t *testing.T) {
	for name, c := range map[string]struct{ lastRun, lead string }{
		"an older release's": {"3.1.9", "HOPS can't start: This HOPS (3.2.0) is newer than the HOPS that last used this data (3.1.9), so it makes " +
			"a safety backup before using it, and that backup couldn't be made: HOPS's database is damaged. HOPS didn't change your data."},
		"HOPS can't tell whose": {"nonsense", "HOPS can't start: HOPS couldn't tell which HOPS last used this data, so it makes a safety backup " +
			"before using it, and that backup couldn't be made: HOPS's database is damaged. HOPS didn't change your data."},
	} {
		t.Run(name, func(t *testing.T) {
			dir := newFormData(t, c.lastRun)
			overwriteTable(t, store.LiveDBPath(dir), "tabs")
			sw := runStart(t, dir, "3.2.0")
			if sw.Unsafe == nil {
				t.Fatalf("not refused: %+v", sw.Outcome)
			}
			if sw.Unsafe.Lead != c.lead {
				t.Errorf("lead:\n got %q\nwant %q", sw.Unsafe.Lead, c.lead)
			}
			program, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			if want := settingsUnreadableAtStart(dir, program).Steps; !slices.Equal(sw.Unsafe.Steps, want) {
				t.Errorf("steps:\n got %q\nwant %q", sw.Unsafe.Steps, want)
			}
		})
	}
}

// R18-3: a backup is called damaged, or no sound HOPS database, only when it is. A disk that can't take the unpacked file, a check
// that couldn't run, and a file that whoever types may not read are said as that, each with a step that helps.
func TestUnpackBackup_SaysWhatReallyStoppedIt(t *testing.T) {
	const file = "/srv/hops data/backups/hops-backup-2026-12-20_09-00-00Z_startup.db.gz"
	id := func(uid int) func() int { return func() int { return uid } }
	yes, limited := func() bool { return true }, func() bool { return true }
	own := accountOps{on: selfinstall.Linux, euid: id(1000), sudo: yes}
	noSudo := accountOps{on: selfinstall.Linux, euid: id(1000), sudo: func() bool { return false }}
	disk := func(op string, err error) error {
		return &store.UnpackError{Err: &fs.PathError{Op: op, Path: file, Err: err}}
	}
	notAllowed := &fs.PathError{Op: "open", Path: file, Err: fs.ErrPermission}
	unsound := func(err error) error { return fmt.Errorf("the unpacked file isn't a sound HOPS database: %w", err) }
	installed := func(on selfinstall.System) string { return selfinstall.Layout{On: on}.Program() }
	for name, c := range map[string]struct {
		err     error
		acct    accountOps
		program string
		want    string
	}{
		"no room":        {disk("write", syscall.ENOSPC), own, "/srv/hops", "Couldn't unpack " + file + ": the disk is full. Nothing was changed. Check that the disk it is on has room and is working, then type the same line again.\n"},
		"a disk's limit": {disk("write", errors.New("file too large")), own, "/srv/hops", "Couldn't unpack " + file + ": file too large. Nothing was changed. Check that the disk it is on has room and is working, then type the same line again.\n"},
		"damaged":        {&store.UnpackError{Err: gzip.ErrHeader}, own, "/srv/hops", "Couldn't unpack " + file + ": the file is damaged (gzip: invalid header). Nothing was changed; try another backup.\n"},
		"couldn't check": {unsound(&store.BackupUnchecked{Err: errors.New("database is locked")}), own, "/srv/hops",
			"Couldn't check " + file + " (HOPS's database was busy), so nothing was changed. Type the same line again.\n"},
		"couldn't open it to check": {unsound(&store.Failure{What: "couldn't add the file", Err: errors.New("disk I/O error")}), own, "/srv/hops",
			"Couldn't check " + file + " (disk I/O error), so nothing was changed. Type the same line again.\n"},
		"not allowed, somebody's own HOPS": {notAllowed, own, "/srv/hops", "Couldn't unpack " + file + " (permission denied), so nothing was changed.\n" +
			"Run it with sudo:\n  sudo /srv/hops unpack-backup '" + file + "'\n"},
		"not allowed, no sudo here": {notAllowed, noSudo, "/srv/hops", "Couldn't unpack " + file + " (permission denied), so nothing was changed.\n" +
			"Run it as root:\n  /srv/hops unpack-backup '" + file + "'\n"},
		"not allowed, the installed HOPS, no sudo here": {notAllowed, noSudo, installed(selfinstall.Linux), "Couldn't unpack " + file + " (permission denied), so nothing was changed.\n" +
			"Run it as root:\n  /opt/hops/hops unpack-backup '" + file + "'\n"},
		"not allowed, the installed HOPS": {notAllowed, own, installed(selfinstall.Linux), "Couldn't unpack " + file + " (permission denied), so nothing was changed.\n" +
			"Run it with sudo:\n  sudo /opt/hops/hops unpack-backup '" + file + "'\n"},
		"not allowed, a Mac": {notAllowed, accountOps{on: selfinstall.Mac, euid: id(501), sudo: yes}, installed(selfinstall.Mac), "Couldn't unpack " + file +
			" (permission denied), so nothing was changed.\nRun it with sudo:\n  sudo '/Library/Application Support/HOPS/hops' unpack-backup '" + file + "'\n"},
		"not allowed, Windows": {notAllowed, accountOps{on: selfinstall.Windows, euid: id(-1), limited: limited}, installed(selfinstall.Windows), "Couldn't unpack " + file +
			" (permission denied), so nothing was changed.\n" + selfinstall.Windows.OpenWindow() + " and type:\n  & 'C:\\Program Files\\HOPS\\hops.exe' unpack-backup '" + file + "'\n"},
	} {
		var said bytes.Buffer
		sayNotUnpacked(&said, file, c.err, c.program, c.acct)
		if said.String() != c.want {
			t.Errorf("%s:\n got %s\nwant %s", name, said.String(), c.want)
		}
	}
}
