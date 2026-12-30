package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/backupname"
	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/selfinstall"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// unpackBackupCommand is `hops unpack-backup <file.db.gz>` (Task 187): backups
// are stored compressed, so putting one back by hand (when HOPS can't start,
// or to go back to an older HOPS) needs it unpacked first, on any computer,
// with nothing else to install.
const unpackBackupCommand = hopsfind.UnpackBackupCommand

// runUnpackBackup unpacks the one backup named in args beside it, as
// "unpacked-<its name>.db" (a name the backups list ignores). It returns
// the process exit code.
func runUnpackBackup(args []string, stdout, stderr io.Writer) int {
	return unpackBackup(args, stdout, stderr, programTyped(hopsfind.Default().Exe), defaultAccountOps())
}

// unpackBackup does it. program is this program, and acct who runs it, for the line that they type next.
func unpackBackup(args []string, stdout, stderr io.Writer, program string, acct accountOps) int {
	const typeThis = "Nothing was changed. Type this with that file, its folder included, in place of <backup_file>, and keep the quotes " +
		"(its name ends in .db.gz):\n  %s\n"
	if len(args) != 1 {
		hopsfind.Say(stderr, "This unpacks 1 backup, and needs its file. "+typeThis, acct.unpackLine(program))
		return 2
	}
	out, err := store.UnpackBackupFile(args[0], func(path string) error {
		return store.CheckBackupFile(context.Background(), path)
	})
	if err != nil {
		var ue *store.UnpackError
		if asUnpack(err, &ue) {
			fmt.Fprintf(stderr, "Couldn't unpack %s: the file is damaged (%v). Nothing was changed; try another backup.\n", args[0], ue.Err)
			return 1
		}
		var no *store.NotUsableBackup
		packed := strings.HasSuffix(args[0], backupname.CompressedSuffix)
		switch {
		case errors.As(err, &no):
			hopsfind.Say(stderr, "Couldn't unpack %s: %s. Nothing was changed; try another backup.\n", args[0], no.Why)
		case !packed: // it says what to do with that file
			hopsfind.Say(stderr, "Couldn't unpack %s: %v. Nothing was changed.\n", args[0], err)
		case exists(filepath.Join(filepath.Dir(args[0]), store.UnpackedPrefix+strings.TrimSuffix(filepath.Base(args[0]), ".gz"))): // it was unpacked before
			hopsfind.Say(stderr, "Couldn't unpack %s: %v. Use that file as it is, or delete it and type the same line again.\n", args[0], err)
		default:
			hopsfind.Say(stderr, "Couldn't unpack %s: %s. "+typeThis, args[0], hopsfind.ErrReason(err), acct.unpackLine(program))
		}
		return 1
	}
	fmt.Fprintf(stdout, "Unpacked it to %s.\nTo use it, stop HOPS. In its data folder, move hops.db somewhere else, with hops.db-wal and hops.db-shm if they are there. "+
		"Then move the unpacked file into that folder and rename it hops.db. It holds no admin password. When it is in place, type this to get a temporary one:\n  %s\n", out, acct.again(program))
	return 0
}

// unpackLine is the line that unpacks a backup, for a file that the reader puts in. The file it makes belongs to whoever runs
// it, and is to be HOPS's database: so for the installed HOPS on Linux it is run as HOPS's own account, as in
// installedLinuxSteps, and for a HOPS that somebody starts themselves it has no more rights than they typed it with.
func (a accountOps) unpackLine(program string) string {
	const file = " '<backup_file>'"
	if a.on == selfinstall.Windows {
		return a.on.Typed(program, unpackBackupCommand) + file
	}
	l := selfinstall.Layout{On: a.on}
	installed := program == l.Program()
	line := hopsfind.ShellQuote(program) + " " + unpackBackupCommand + file
	if installed && a.on == selfinstall.Linux {
		line = "runuser -u " + l.Account() + " -- " + line
	}
	if (installed || a.euid != nil && a.euid() == 0) && a.sudo != nil && a.sudo() {
		line = "sudo " + line
	}
	return line
}

// asUnpack is errors.As for a damaged compressed backup.
func asUnpack(err error, target **store.UnpackError) bool { return errors.As(err, target) }
