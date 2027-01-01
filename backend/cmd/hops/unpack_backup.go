package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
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
// the process exit code. dataDir is the folder given after --data, "" for none.
func runUnpackBackup(dataDir string, args []string, stdout, stderr io.Writer) int {
	return unpackBackup(dataDir, args, stdout, stderr, programTyped(hopsfind.Default().Exe), defaultAccountOps())
}

// unpackBackup does it. program is this program, and acct who runs it, for the line that they type next.
func unpackBackup(dataDir string, args []string, stdout, stderr io.Writer, program string, acct accountOps) int {
	if len(args) != 1 {
		hopsfind.Say(stderr, "This unpacks 1 backup, and needs its file. "+typeThis(), acct.unpackLine(program))
		return 2
	}
	out, err := store.UnpackBackupFile(args[0], func(path string) error {
		return store.CheckBackupFile(context.Background(), path)
	}, acct.unpackAsRoot(program))
	if err != nil {
		sayNotUnpacked(stderr, args[0], err, program, acct)
		return 1
	}
	fmt.Fprintf(stdout, "Unpacked it to %s.\nTo use it, stop HOPS. In its data folder, move hops.db somewhere else, with hops.db-wal and hops.db-shm if they are there. "+
		"Then move the unpacked file into that folder and rename it hops.db. It holds no admin password. Once it is there, %s\n", out, acct.passwordFor(program, args[0], dataDir))
	return 0
}

// passwordFor is what to type for the temporary password once the backup file is in place. The line names the data folder, as
// reset-password looks for a HOPS by itself without it, and can find another one on this computer. The folder is the one whose
// backup it is, or the installed HOPS's for its own program. Where the program has other data of its own, or neither is known, the
// reader puts it in: the backup may be another HOPS's. given is the folder that the reader named, which decides.
func (a accountOps) passwordFor(program, file, given string) string {
	whole, err := filepath.Abs(given)
	named := given != "" && err == nil
	if inContainer() { // it has 1 HOPS
		if !named {
			whole = containersData(program)
		}
		named = true
	}
	if named {
		return typeForPassword + a.again(program, "--data", whole)
	}
	data := dataOfBackup(file)
	switch own := a.ownData(program); {
	case own == "" || sameFolder(data, own):
	case data != "":
		data = ""
	case a.installed(program):
		data = own
	}
	if data == "" {
		return "type this line to get a temporary one. Put HOPS's data folder where it says <folder>, and keep the quotes:\n  " + a.againWith(program)
	}
	return typeForPassword + a.again(program, "--data", data)
}

const typeForPassword = "type this line to get a temporary one:\n  "

// containersData is the data folder of the HOPS in this container.
func containersData(program string) string {
	if data, err := hopsfind.DataDirBeside(program); err == nil {
		return data
	}
	return "/app/data" // as HOPS's Dockerfile has it
}

// ownData is the data folder that program uses when it is given none: the installed HOPS's, or the one beside a program that
// somebody starts themselves, "" when that one has no database.
func (a accountOps) ownData(program string) string {
	if a.installed(program) {
		return selfinstall.Layout{On: a.on}.Data()
	}
	if data, err := hopsfind.DataDirBeside(program); err == nil && exists(store.LiveDBPath(data)) {
		return data
	}
	return ""
}

// sameFolder is whether a and b are one folder, by whatever name.
func sameFolder(a, b string) bool {
	if a == b {
		return true
	}
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}

// dataOfBackup is the data folder that the backup file is in the backups folder of, or "" when it is somewhere else.
func dataOfBackup(file string) string {
	whole, err := filepath.Abs(file)
	if err != nil {
		return ""
	}
	folder := filepath.Dir(whole)
	if data := filepath.Dir(folder); filepath.Base(folder) == store.BackupsFolder && exists(store.LiveDBPath(data)) {
		return data
	}
	return ""
}

// typeThis is what to type after a mistake with the file. In Docker the line has the folder already, as the container has it.
func typeThis() string {
	file := "file, its folder included,"
	if inContainer() {
		file = "file's name"
	}
	return "Nothing was changed. Type this with that " + file + " in place of <backup_file>, and keep the quotes (its name ends in .db.gz):\n  %s\n"
}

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
	var link *store.NotAPlainBackup
	var kept *keptByRoot
	var unchecked *store.BackupUnchecked
	var unopened *store.Failure
	packed := strings.HasSuffix(file, backupname.CompressedSuffix)
	switch {
	case errors.As(err, &no):
		hopsfind.Say(stderr, "Couldn't unpack %s: %s. Nothing was changed; try another backup.\n", file, no.Why)
	case errors.As(err, &link):
		hopsfind.Say(stderr, "Couldn't unpack %s: %s. Nothing was changed. Copy the backup itself into the same folder under a new name, "+
			"then type the line again with that name.\n", file, link.Why)
	case errors.As(err, &kept): // it says what to do itself
		hopsfind.Say(stderr, "Couldn't unpack %s: %s\n", file, kept.why)
	case !packed: // it says what to do with that file
		hopsfind.Say(stderr, "Couldn't unpack %s: %v. Nothing was changed.\n", file, err)
	case exists(filepath.Join(filepath.Dir(file), store.UnpackedPrefix+strings.TrimSuffix(filepath.Base(file), ".gz"))): // it was unpacked before
		hopsfind.Say(stderr, "Couldn't unpack %s: %v. Use that file as it is, or delete it and type the same line again.\n", file, err)
	case errors.As(err, &unchecked):
		hopsfind.Say(stderr, couldntCheck, file, causeOr(unchecked.Err))
	case errors.As(err, &unopened) && unopened.Err != nil:
		hopsfind.Say(stderr, couldntCheck, file, causeOr(unopened.Err))
	case refused && disk.Op == "chown": // a disk that keeps no owners (a USB stick): the file HOPS would get there isn't one it can use
		hopsfind.Say(stderr, "Couldn't unpack %s: the disk it is on can't give the unpacked file to the account HOPS runs as (%s). Nothing was changed. "+
			"Copy the backup into a folder on this computer's own disk, then type the same line with the copy's name.\n", file, causeOr(disk.Err))
	case errors.Is(err, fs.ErrPermission) && acct.notRoot():
		hopsfind.Say(stderr, "Couldn't unpack %s (%s), so nothing was changed.\n", file, hopsfind.ErrReason(err))
		fmt.Fprint(stderr, acct.unpackAgain(program, file))
	case refused && disk.Op != "open": // reading or writing stopped partway
		hopsfind.Say(stderr, "Couldn't unpack %s: %s. Nothing was changed. Check that the disk it is on has room and is working, "+
			"then type the same line again.\n", file, causeOr(disk.Err))
	default:
		hopsfind.Say(stderr, "Couldn't unpack %s: %s. "+typeThis(), file, hopsfind.ErrReason(err), acct.unpackLine(program))
	}
}

// unpackLine is the line that unpacks a backup, for a file that the reader puts in. The installed HOPS's needs an administrator's
// rights, as only they reach its backups; run so, the command gives the file it makes to the right account itself (unpackAsRoot).
// A HOPS that somebody starts themselves has no more rights than they typed it with.
func (a accountOps) unpackLine(program string) string {
	if inContainer() {
		return dockerLine("", unpackBackupCommand, filepath.Join(containersData(program), store.BackupsFolder, "<backup_file>"))
	}
	const file = " '<backup_file>'"
	if a.on == selfinstall.Windows {
		return a.on.Typed(program, unpackBackupCommand) + file
	}
	line := hopsfind.ShellQuote(program) + " " + unpackBackupCommand + file
	if a.installed(program) || a.euid != nil && a.euid() == 0 {
		line = a.withSudo(line)
	}
	return line
}

// unpackAgain says how to unpack file for somebody who wasn't allowed to: the same line with an administrator's rights, and the
// file's whole name, as a new window opens in another folder.
func (a accountOps) unpackAgain(program, file string) string {
	if whole, err := filepath.Abs(file); err == nil {
		file = whole
	}
	if inContainer() {
		return a.withRights(dockerLine(asContainersRoot, unpackBackupCommand, file))
	}
	if a.on == selfinstall.Windows {
		return a.withRights(a.on.Typed(program, unpackBackupCommand, file))
	}
	line := hopsfind.ShellQuote(program) + " " + unpackBackupCommand + " " + hopsfind.ShellQuote(file)
	if with := a.withSudo(line); with != line {
		return a.withRights(with)
	}
	return "Run it as root:\n  " + line + "\n"
}

// withSudo is line with sudo before it, where this computer has one (a container often doesn't).
func (a accountOps) withSudo(line string) string {
	if a.sudo != nil && a.sudo() {
		return "sudo " + line
	}
	return line
}

// installed is whether program is the HOPS that the install command put on this computer.
func (a accountOps) installed(program string) bool {
	return program == selfinstall.Layout{On: a.on}.Program()
}

// keptByRoot is why root doesn't unpack a backup, with what to do about it. It completes "Couldn't unpack …: ".
type keptByRoot struct{ why string }

func (e *keptByRoot) Error() string { return e.why }

// unpackAsRoot is what root's unpacking asks and does. The new file is given to the account whose HOPS will use it: the owner of the
// installed HOPS's data folder, else of the folder it is in. It works on the files and the folder as they were opened, never on a
// name, so no other file changes owner. Nil for anybody but root, whose files are their own already, and on Windows, where a
// folder's rights decide.
//
// A backup that belongs to root is unpacked only in a folder that nobody else can change: an account that can may have put a file
// there that only root may read, by giving it a second name (R19-1).
func (a accountOps) unpackAsRoot(program string) *store.UnpackAsRoot {
	if a.on == selfinstall.Windows || a.euid == nil || a.euid() != 0 || a.owner == nil || a.give == nil {
		return nil
	}
	return &store.UnpackAsRoot{
		May: func(backup, folder fs.FileInfo) error {
			its, where := a.owner(backup), a.owner(folder)
			if its.uid == 0 && (where.uid != 0 || folder.Mode().Perm()&0o022 != 0) { // 022: its group or others may write in it
				place := "/root (on a Mac /var/root)"
				if inContainer() { // /root is gone when the line has ended
					place = "a new one that root makes in HOPS's data folder"
				}
				return &keptByRoot{"it belongs to root, and another account can change the folder it is in. Nothing was changed. " +
					"Move it into a folder that only root can change, such as " + place + ", then type the line again with its new place."}
			}
			return nil
		},
		Give: func(made *os.File, folder fs.FileInfo) error {
			to := a.owner(folder)
			if a.installed(program) {
				if data, err := a.stat(selfinstall.Layout{On: a.on}.Data(), true); err == nil {
					to = data
				}
			}
			return a.give(made, to.uid, to.gid)
		},
	}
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
