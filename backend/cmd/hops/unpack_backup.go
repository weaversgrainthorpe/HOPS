package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/backupname"
	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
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
	if len(args) != 1 {
		hopsfind.Say(stderr, "This unpacks 1 backup, and needs its file. "+typeThis, acct.unpackLine(program))
		return 2
	}
	out, err := store.UnpackBackupFile(args[0], func(path string) error {
		return store.CheckBackupFile(context.Background(), path)
	})
	if err != nil {
		sayNotUnpacked(stderr, args[0], err, program, acct)
		return 1
	}
	fmt.Fprintf(stdout, "Unpacked it to %s.\nTo use it, stop HOPS. In its data folder, move hops.db somewhere else, with hops.db-wal and hops.db-shm if they are there. "+
		"Then move the unpacked file into that folder and rename it hops.db. It holds no admin password. When it is in place, type this to get a temporary one:\n  %s\n", out, acct.again(program))
	return 0
}

// typeThis is what to type after a mistake with the file.
const typeThis = "Nothing was changed. Type this with that file, its folder included, in place of <backup_file>, and keep the quotes " +
	"(its name ends in .db.gz):\n  %s\n"

// sayNotUnpacked says that the backup file couldn't be unpacked, for err, and what to do about it.
func sayNotUnpacked(stderr io.Writer, file string, err error, program string, acct accountOps) {
	var ue *store.UnpackError
	var disk *fs.PathError // what the system refused: never the backup's own damage
	refused := errors.As(err, &disk)
	if asUnpack(err, &ue) && !refused {
		fmt.Fprintf(stderr, "Couldn't unpack %s: the file is damaged (%v). Nothing was changed; try another backup.\n", file, ue.Err)
		return
	}
	var no *store.NotUsableBackup
	var unchecked *store.BackupUnchecked
	var unopened *store.Failure
	packed := strings.HasSuffix(file, backupname.CompressedSuffix)
	switch {
	case errors.As(err, &no):
		hopsfind.Say(stderr, "Couldn't unpack %s: %s. Nothing was changed; try another backup.\n", file, no.Why)
	case !packed: // it says what to do with that file
		hopsfind.Say(stderr, "Couldn't unpack %s: %v. Nothing was changed.\n", file, err)
	case exists(filepath.Join(filepath.Dir(file), store.UnpackedPrefix+strings.TrimSuffix(filepath.Base(file), ".gz"))): // it was unpacked before
		hopsfind.Say(stderr, "Couldn't unpack %s: %v. Use that file as it is, or delete it and type the same line again.\n", file, err)
	case errors.As(err, &unchecked):
		hopsfind.Say(stderr, couldntCheck, file, causeOr(unchecked.Err))
	case errors.As(err, &unopened) && unopened.Err != nil:
		hopsfind.Say(stderr, couldntCheck, file, causeOr(unopened.Err))
	case errors.Is(err, fs.ErrPermission) && (acct.euid == nil || acct.euid() != 0):
		hopsfind.Say(stderr, "Couldn't unpack %s (%s), so nothing was changed.\n", file, hopsfind.ErrReason(err))
		if acct.isHOPSsOwn(program) {
			fmt.Fprint(stderr, acct.unpackInBackupsFolder(program, file))
			return
		}
		fmt.Fprint(stderr, acct.withRights(acct.unpackLineWithRights(program, file)))
	case refused && disk.Op != "open": // reading or writing stopped partway
		hopsfind.Say(stderr, "Couldn't unpack %s: %s. Nothing was changed. Check that the disk it is on has room and is working, "+
			"then type the same line again.\n", file, causeOr(disk.Err))
	default:
		hopsfind.Say(stderr, "Couldn't unpack %s: %s. "+typeThis, file, hopsfind.ErrReason(err), acct.unpackLine(program))
	}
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

// unpackLineWithRights is the line that unpacks file for somebody who wasn't allowed to: unpackLine's, with sudo. For a HOPS that
// somebody starts themselves it is run as the account whose folder the backup is in, so that HOPS can use what it unpacks.
func (a accountOps) unpackLineWithRights(program, file string) string {
	if a.on == selfinstall.Windows {
		return a.on.Typed(program, unpackBackupCommand, file)
	}
	line := strings.Replace(a.unpackLine(program), "'<backup_file>'", hopsfind.ShellQuote(file), 1)
	if strings.HasPrefix(line, "sudo ") {
		return line
	}
	if a.stat != nil && a.lookupUser != nil {
		if fi, err := a.stat(filepath.Dir(file), true); err == nil {
			if name, _, err := a.lookupUser(fi.uid); err == nil && name != "" {
				return "sudo -u " + hopsfind.ShellQuote(name) + " " + line
			}
		}
	}
	return "sudo " + line
}

// isHOPSsOwn is whether this is the installed HOPS on Linux, run as HOPS's own account: as unpackLine's line runs it.
func (a accountOps) isHOPSsOwn(program string) bool {
	l := selfinstall.Layout{On: a.on}
	if a.on != selfinstall.Linux || program != l.Program() || a.euid == nil || a.lookupUser == nil {
		return false
	}
	name, _, err := a.lookupUser(a.euid())
	return err == nil && name == l.Account()
}

// unpackInBackupsFolder is what to do about a backup that HOPS's own account may not unpack where it is (somebody's home
// folder): the same line would be refused again, so the backup goes into HOPS's backups folder first, as that account's own.
func (a accountOps) unpackInBackupsFolder(program, file string) string {
	l := selfinstall.Layout{On: a.on}
	folder := filepath.Join(l.Data(), "backups")
	sudo := ""
	if a.sudo != nil && a.sudo() {
		sudo = "sudo "
	}
	if filepath.Dir(file) == folder {
		return "HOPS's own account isn't allowed to read it. To let it, type this, then type the same line again:\n  " +
			sudo + "chown " + l.Account() + " " + hopsfind.ShellQuote(file) + "\n"
	}
	there := filepath.Join(folder, filepath.Base(file))
	return "HOPS's own account isn't allowed to unpack it where it is. Copy it into HOPS's backups folder, " + folder +
		", and unpack it there. Type these 2 lines:\n  " +
		sudo + "install -o " + l.Account() + " -m 600 " + hopsfind.ShellQuote(file) + " " + folder + "/\n  " +
		strings.Replace(a.unpackLine(program), "'<backup_file>'", hopsfind.ShellQuote(there), 1) + "\n"
}

// causeOr is err's cause in plain words, or as it came: this command has no log to look in.
func causeOr(err error) string {
	if why := plainerr.Cause(err); why != "" {
		return why
	}
	return err.Error()
}

// asUnpack is errors.As for a damaged compressed backup.
func asUnpack(err error, target **store.UnpackError) bool { return errors.As(err, target) }
