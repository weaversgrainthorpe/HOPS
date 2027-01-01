package main

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
	"github.com/weaversgrainthorpe/HOPS/internal/selfinstall"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// R16-5, R16-6 and R16-3: whoever may not unpack a backup is given the plain line with sudo, and never the refused line again.
// Its file is named whole, as the line can be typed in another folder (a new window on Windows).
func TestUnpackBackup_TheLineNamesTheWholeFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	whole := filepath.Join(dir, "a.db.gz")
	for _, c := range []struct {
		acct accountOps
		want string
	}{
		{accountOps{on: selfinstall.Linux, euid: func() int { return 1000 }, sudo: func() bool { return true }}, "Run it with sudo:\n  sudo /opt/hops/hops unpack-backup " + whole + "\n"},
		{accountOps{on: selfinstall.Windows, euid: func() int { return -1 }, limited: func() bool { return true }},
			selfinstall.Windows.OpenWindow() + " and type:\n  & 'C:\\Program Files\\HOPS\\hops.exe' unpack-backup " + whole + "\n"},
	} {
		var said bytes.Buffer
		sayNotUnpacked(&said, "a.db.gz", &fs.PathError{Op: "open", Path: "a.db.gz", Err: fs.ErrPermission}, selfinstall.Layout{On: c.acct.on}.Program(), c.acct)
		if want := "Couldn't unpack a.db.gz (permission denied), so nothing was changed.\n" + c.want; said.String() != want {
			t.Errorf("got %s\nwant %s", said.String(), want)
		}
	}
	// On Windows, somebody who is administrator already isn't told to become one.
	var said bytes.Buffer
	admin := accountOps{on: selfinstall.Windows, euid: func() int { return -1 }, limited: func() bool { return false }}
	sayNotUnpacked(&said, "a.db.gz", &fs.PathError{Op: "open", Path: "a.db.gz", Err: fs.ErrPermission}, selfinstall.Layout{On: selfinstall.Windows}.Program(), admin)
	if strings.Contains(said.String(), "administrator") {
		t.Errorf("an administrator is told: %s", said.String())
	}
}

// Run as root, the file it makes is given to HOPS's own account where HOPS is installed, else to the owner of the backup's
// folder: on the open file it just made, and no other file. Anybody else's files are their own already.
func TestUnpackBackup_GivesTheFileToHOPSsAccount(t *testing.T) {
	installed := selfinstall.Layout{On: selfinstall.Linux}
	for name, c := range map[string]struct {
		program string
		euid    int
		sudo    bool
		data    bool // the installed HOPS's data folder is there
		want    int  // the account it is given to; 0 is nobody
	}{
		"the installed HOPS":              {installed.Program(), 0, true, true, 998},
		"somebody's own HOPS":             {"/srv/hops", 0, true, true, 1001},
		"no sudo, as in a container":      {"/srv/hops", 0, false, false, 1001},
		"the installed HOPS without data": {installed.Program(), 0, true, false, 1001},
		"not root":                        {"/srv/hops", 1001, true, true, 0},
	} {
		p := packedBackup(t)
		unpacked := filepath.Join(filepath.Dir(p), "unpacked-"+strings.TrimSuffix(filepath.Base(p), ".gz"))
		given := 0
		acct := accountOps{on: selfinstall.Linux, euid: func() int { return c.euid }, sudo: func() bool { return c.sudo },
			stat: func(path string, _ bool) (fileInfo, error) {
				if path == installed.Data() && c.data {
					return fileInfo{uid: 998, gid: 999}, nil
				}
				return fileInfo{}, fs.ErrNotExist
			},
			owner: func(is fs.FileInfo) fileInfo {
				folder, err := os.Stat(filepath.Dir(p))
				backup, berr := os.Stat(p)
				if err != nil || berr != nil || !os.SameFile(is, folder) && !os.SameFile(is, backup) {
					t.Errorf("%s: asked whose %s is, want the backup or its folder (%v, %v)", name, is.Name(), err, berr)
				}
				if os.SameFile(is, backup) {
					return fileInfo{uid: 1003, gid: 1004} // asked for, and never whom the file is given to
				}
				return fileInfo{uid: 1001, gid: 1002}
			},
			give: func(f *os.File, uid, gid int) error {
				open, err := f.Stat()
				now, nerr := os.Lstat(unpacked + ".unpack-tmp")
				if err != nil || nerr != nil || !os.SameFile(open, now) || gid != uid+1 || given != 0 {
					t.Errorf("%s: gave %s to %d:%d (%v, %v), want the open file it made, once", name, f.Name(), uid, gid, err, nerr)
				}
				given = uid
				return nil
			}}
		var out, said bytes.Buffer
		if code := unpackBackup("", []string{p}, &out, &said, c.program, acct); code != 0 || given != c.want {
			t.Errorf("%s: exit %d, given to %d, want %d: %s", name, code, given, c.want, said.String())
		}
		if err := store.CheckBackupFile(t.Context(), unpacked); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A disk that keeps no owners (a USB stick): said, and nothing left behind.
	p := packedBackup(t)
	acct := accountOps{on: selfinstall.Linux, euid: func() int { return 0 }, owner: func(fs.FileInfo) fileInfo { return fileInfo{uid: 1001} },
		give: func(f *os.File, _, _ int) error {
			return &fs.PathError{Op: "chown", Path: f.Name(), Err: errors.New("operation not permitted")}
		}}
	var out, said bytes.Buffer
	code := unpackBackup("", []string{p}, &out, &said, "/srv/hops", acct)
	if want := "Couldn't unpack " + p + ": the disk it is on can't give the unpacked file to the account HOPS runs as (operation not permitted). Nothing was changed. " +
		"Copy the backup into a folder on this computer's own disk, then type the same line with the copy's name.\n"; code == 0 || said.String() != want {
		t.Errorf("exit %d\n got %s\nwant %s", code, said.String(), want)
	}
	if left, _ := os.ReadDir(filepath.Dir(p)); len(left) != 1 {
		t.Errorf("it left %v", left)
	}
}

// R16-9: with data of a newer HOPS, the page never gives the line that starts the service again, as that is this older HOPS.
func TestStopForANewerHOPSNeverStartsThisOne(t *testing.T) {
	for system, want := range map[string]string{
		"linux":   "for a service on Linux: sudo systemctl stop hops)",
		"darwin":  "and type " + macStopLine + "; if a line asks for a password",
		"windows": "and type Stop-Service " + serviceName + ")",
	} {
		if got := stopForANewerHOPS(howByHand(system)); !strings.Contains(got, want) || strings.Contains(got, "to start that service") {
			t.Errorf("%s: %s", system, got)
		}
	}
}

// R16-10: the page for settings that couldn't be read says that a restored database is in place, when this start put one there.
func TestSettingsUnreadablePageKnowsOfTheRestore(t *testing.T) {
	for r, want := range map[restoreAtStart]bool{
		{}: false,
		{Applied: &store.RestoreApplied{Outcome: restoreswap.OutcomeApplied}}: true,
		{Applied: &store.RestoreApplied{Outcome: restoreswap.OutcomeUndone}}:  false,
	} {
		if u := r.onPage(settingsUnreadableAtStart("/app/data", "/app/hops")); u.Restored != want {
			t.Errorf("after %+v the page says restored = %v, want %v", r.Applied, u.Restored, want)
		}
	}
}

// packedBackup is a backup of a HOPS database, in a folder of its own.
func packedBackup(t *testing.T) string {
	t.Helper()
	db := t.TempDir()
	makeResetDB(t, db, true)
	raw, err := os.ReadFile(filepath.Join(db, "hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	var packed bytes.Buffer
	zw := gzip.NewWriter(&packed)
	zw.Write(raw)
	zw.Close()
	p := filepath.Join(t.TempDir(), "hops-backup-2026-01-01_00-00-00Z_startup.db.gz")
	if err := os.WriteFile(p, packed.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}
