package main

import (
	"bytes"
	"io/fs"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/selfinstall"
)

// R16-3: the line for the installed HOPS on Linux runs as HOPS's own account, which may not open every folder (somebody's
// home). Refused there, the message never gives the same line again: it copies the backup to where that account may read it.
func TestUnpackBackup_HOPSsOwnAccountMayNotOpenIt(t *testing.T) {
	const own = "HOPS's own account isn't allowed to unpack it where it is. Copy it into HOPS's backups folder, /var/lib/hops/backups, and unpack it there. Type these 2 lines:\n"
	hops := func(sudo bool) accountOps {
		return accountOps{on: selfinstall.Linux, euid: func() int { return 998 }, sudo: func() bool { return sudo },
			lookupUser: func(uid int) (string, int, error) { return map[int]string{998: "hops", 1000: "sam"}[uid], uid, nil }}
	}
	sam := hops(true)
	sam.euid = func() int { return 1000 }
	program := selfinstall.Layout{On: selfinstall.Linux}.Program()
	for name, c := range map[string]struct {
		file string
		acct accountOps
		want string
	}{
		"in a home folder": {"/home/sam/my backup.db.gz", hops(true), own +
			"  sudo install -o hops -m 600 '/home/sam/my backup.db.gz' /var/lib/hops/backups/\n" +
			"  sudo runuser -u hops -- /opt/hops/hops unpack-backup '/var/lib/hops/backups/my backup.db.gz'\n"},
		"no sudo here": {"/root/a.db.gz", hops(false), own + "  install -o hops -m 600 /root/a.db.gz /var/lib/hops/backups/\n" +
			"  runuser -u hops -- /opt/hops/hops unpack-backup /var/lib/hops/backups/a.db.gz\n"},
		"in the backups folder": {"/var/lib/hops/backups/a.db.gz", hops(true), "HOPS's own account isn't allowed to read it. To let it, type this, then type the same line again:\n" +
			"  sudo chown hops /var/lib/hops/backups/a.db.gz\n"},
		"somebody else, not yet as HOPS's account": {"/home/sam/a.db.gz", sam, "Run it with sudo:\n  sudo runuser -u hops -- /opt/hops/hops unpack-backup /home/sam/a.db.gz\n"},
	} {
		var said bytes.Buffer
		sayNotUnpacked(&said, c.file, &fs.PathError{Op: "open", Path: c.file, Err: fs.ErrPermission}, program, c.acct)
		if want := "Couldn't unpack " + c.file + " (permission denied), so nothing was changed.\n" + c.want; said.String() != want {
			t.Errorf("%s:\n got %s\nwant %s", name, said.String(), want)
		}
	}
}
