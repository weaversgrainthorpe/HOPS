package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/selfinstall"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
	"github.com/weaversgrainthorpe/HOPS/internal/store"

	_ "modernc.org/sqlite"
)

const resetPasswordCommand = hopsfind.ResetPasswordCommand

// usage prints the command-line help, including the subcommands.
func usage() {
	_, _ = io.WriteString(flag.CommandLine.Output(), usageText())
	flag.PrintDefaults()
}

func usageText() string {
	return fmt.Sprintf(`Usage:
  hops [options]                  start HOPS
  hops %s [options]          install HOPS on %s, or upgrade it: hops %[1]s --help says more
  hops %[3]s [--data <folder>]   forgotten password: print a one-time temporary password
  hops %[4]s <file.db.gz>        unpack a backup beside it, to put it back by hand
  hops %[5]s                   print the licences of the software, icons and photos built into HOPS

Options:
`, selfinstall.InstallCommand, selfinstall.ThisSystem().Computer(), resetPasswordCommand, unpackBackupCommand, hopsfind.LicencesCommand)
}

// accountOps are the user lookups reset-password needs, so tests can stand
// in for root. euid is -1 where users are not switched (Windows); a nil
// writable skips the check. limited is Windows's: this program wasn't started
// as administrator.
type accountOps struct {
	on         selfinstall.System // whose words the lines to type are
	limited    func() bool
	euid       func() int
	stat       func(path string, follow bool) (fileInfo, error)
	lookupUser func(uid int) (name string, gid int, err error)
	switchTo   func(uid, gid int) error
	writable   func(path string) bool
	sudo       func() bool                          // whether this computer has sudo; nil is no
	owner      func(fi fs.FileInfo) fileInfo        // the owner and identity in what the system said of a file
	give       func(f *os.File, uid, gid int) error // gives the open file f to an account
}

// fileInfo is a file's owner and identity.
type fileInfo struct {
	uid, gid         int
	dev, ino         uint64
	symlink, regular bool
}

// runResetPassword is `hops reset-password`: args are what follows the
// subcommand; dataDir is --data if it came before it ("" if not given). It
// returns the process exit code. It never creates a database, runs
// migrations or starts the server.
func runResetPassword(dataDir string, args []string, stdout, stderr io.Writer) int {
	search := resetSearch(hopsfind.Default(), selfinstall.Layout{On: selfinstall.ThisSystem()})
	return resetPassword(dataDir, args, stdout, stderr, search, defaultAccountOps())
}

// resetSearch is s, looking also where `hops install` puts HOPS on Windows: hopsfind knows those places only on Linux, and
// on a Mac the data is beside the program.
func resetSearch(s hopsfind.Search, l selfinstall.Layout) hopsfind.Search {
	if l.On == selfinstall.Windows {
		s.WellKnown = append(s.WellKnown, l.Data())
		s.StandardService, s.StandardDir = l.Service(), l.ProgramDir()
	}
	return s
}

// notRoot is whether more rights could help: this wasn't started as root, or as an administrator on Windows.
func (a accountOps) notRoot() bool {
	return a.euid != nil && a.euid() > 0 || a.limited != nil && a.limited()
}

// dockerLine is a line for a HOPS in Docker, as DEPLOY-DETAILS.md has it: it is typed outside HOPS's container, where its program
// isn't. options are Docker's, before the name of HOPS's service; words come after it, with folders and files as the container has them.
func dockerLine(options string, words ...string) string {
	line := "docker compose run --rm " + options + "hops"
	for _, w := range words {
		line += " " + hopsfind.ShellQuote(w)
	}
	return line
}

// typedWhere ends a message with such lines, once, after the last of them: where they are typed. Outside a container it is "".
func typedWhere() string {
	if inContainer() {
		return "Type it " + whereDockersLinesAre + ".\n"
	}
	return ""
}

// asContainersRoot is dockerLine's option for full rights: a container has no sudo.
const asContainersRoot = "--user root "

// again is the line that runs reset-password, with args after it, with the rights this was run with. Root's has sudo where there is one, as this
// was most likely typed with it; on a Mac it always has, as only an administrator can look inside an installed HOPS's data.
func (a accountOps) again(program string, args ...string) string {
	if inContainer() {
		return dockerLine("", append([]string{resetPasswordCommand}, args...)...)
	}
	if a.on != selfinstall.Linux || a.euid != nil && a.euid() == 0 && a.sudo != nil && a.sudo() {
		return a.on.Typed(program, append([]string{resetPasswordCommand}, args...)...)
	}
	line := hopsfind.ShellQuote(program) + " " + resetPasswordCommand
	for _, arg := range args {
		line += " " + hopsfind.ShellQuote(arg)
	}
	return line
}

// againWith is that line for a folder that the reader puts in, which can have a space in its name. inPlace is what to say
// before it, after which folder that is.
func (a accountOps) againWith(program string) string { return a.again(program) + " --data '<folder>'" }

const inPlace = "in place of <folder>, and keep the quotes"

// asAdministrator says how to run it again with an administrator's rights: what to do, and the line to type.
func (a accountOps) asAdministrator(program string, args ...string) string {
	words := append([]string{resetPasswordCommand}, args...)
	if inContainer() {
		return a.withRights(dockerLine(asContainersRoot, words...))
	}
	return a.withRights(a.on.Typed(program, words...))
}

// withRights says how to type line, which has an administrator's rights.
func (a accountOps) withRights(line string) string {
	how := "Run it with sudo:"
	if a.on == selfinstall.Windows {
		how = a.on.OpenWindow() + " and type:"
	}
	if inContainer() {
		how = "Type this, which runs it with full rights in the container:"
	}
	return how + "\n  " + line + "\n" + typedWhere()
}

// administrator is the same in a few words, for a line about one of several places.
func (a accountOps) administrator() string {
	if a.on == selfinstall.Windows {
		return "run it as administrator"
	}
	if inContainer() {
		return "type it with --user root after --rm"
	}
	return "run it with sudo"
}

// programTyped is the program exe as a line to type names it, "hops" when it isn't known.
func programTyped(exe string) string {
	if exe == "" {
		return "hops"
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		return real
	}
	return exe
}

func resetPassword(dataDir string, args []string, stdout, stderr io.Writer, search hopsfind.Search, acct accountOps) int {
	program := programTyped(search.Exe)
	flags := flag.NewFlagSet(resetPasswordCommand, flag.ContinueOnError)
	flags.SetOutput(io.Discard) // it is said here, with lines that work as typed
	data := flags.String("data", "", "")
	howTo := func() {
		if dataDir == "" && *data == "" { // whoever gave a folder isn't told the line that looks for one, and could find another HOPS
			hopsfind.Say(stderr, "To get a temporary password, type:\n  %s\n", acct.again(program))
		}
		hopsfind.Say(stderr, "To choose the data folder yourself, type this with that folder "+inPlace+":\n  %s\n"+typedWhere(), acct.againWith(program))
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			howTo()
			return 0
		}
		hopsfind.Say(stderr, "%s. Nothing was changed.\n", err)
		howTo()
		return 2
	}
	if flags.NArg() > 0 {
		hopsfind.Say(stderr, "%s isn't an option. Nothing was changed.\n", hopsfind.Quoted(flags.Arg(0)))
		howTo()
		return 2
	}
	if *data != "" {
		dataDir = *data
	}
	if err := checkDataDirArg(dataDir); err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	given := dataDir != ""

	if dataDir == "" {
		res := search.DataFolders()
		// Not allowed to look where the data is: say only that, and the
		// exact command to run instead.
		if res.Blocked > 0 && len(res.Found) <= 1 && acct.notRoot() {
			hopsfind.Say(stderr, "This user isn't allowed to look inside the folder HOPS keeps its data in:\n")
			for _, d := range res.BlockedDirs {
				hopsfind.Say(stderr, "  %s\n", d)
			}
			for _, c := range res.Found {
				hopsfind.Say(stderr, "(It also found HOPS data in %s, so it can't tell which is yours.)\n", c.Dir)
			}
			fmt.Fprint(stderr, "Nothing was changed. "+acct.asAdministrator(program))
			return 1
		}
		switch {
		case len(res.Found) == 0 || (res.Blocked > 0 && len(res.Found) == 1):
			if len(res.Found) == 0 && res.Blocked == 0 {
				hopsfind.Say(stderr, "Found no HOPS database (hops.db), so nothing was changed. Looked at:\n")
			} else {
				hopsfind.Say(stderr, "Couldn't look inside every folder that might hold your data, so nothing was changed. Looked at:\n")
			}
			for _, c := range res.Found {
				hopsfind.Say(stderr, "  %s (%s): has hops.db\n", c.Dir, strings.Join(c.Found, "; "))
			}
			for _, l := range res.Looked {
				hopsfind.Say(stderr, "  %s\n", withAdvice(l, acct))
			}
			hopsfind.Say(stderr, "If your data is in another folder, type this with that folder "+inPlace+":\n  %s\n"+typedWhere(), acct.againWith(program))
			return 1
		case len(res.Found) == 1:
			dataDir = res.Found[0].Dir
			hopsfind.Say(stdout, "Data folder: %s (%s)\n", dataDir, strings.Join(res.Found[0].Found, "; "))
		case res.Installed != "":
			// Several, as after HOPS was moved to its standard place: the installed one's.
			dataDir = res.Installed
			var others []hopsfind.DataFolder
			for _, c := range res.Found {
				if c.Dir == dataDir {
					hopsfind.Say(stdout, "Data folder: %s (%s)\n", dataDir, strings.Join(c.Found, "; "))
				} else {
					others = append(others, c)
				}
			}
			hopsfind.Say(stdout, "This is the data of the HOPS installed on this computer (the service %s). There is HOPS data in %s too, which won't be changed:\n",
				selfinstall.Layout{On: acct.on}.ServiceShown(), counted.Words(len(others), "other folder", "other folders"))
			for _, c := range others {
				hopsfind.Say(stdout, "  %s (%s)\n", c.Dir, strings.Join(c.Found, "; "))
			}
			sayBlocked(stdout, res, acct)
			hopsfind.Say(stdout, "To reset the password there, type this with that folder "+inPlace+":\n  %s\n"+typedWhere()+"\n", acct.againWith(program))
		default:
			hopsfind.Say(stderr, "Found HOPS data in %d folders, so nothing was changed:\n", len(res.Found))
			for _, c := range res.Found {
				hopsfind.Say(stderr, "  %s (%s)\n", c.Dir, strings.Join(c.Found, "; "))
			}
			sayBlocked(stderr, res, acct)
			hopsfind.Say(stderr, "Choose one, and type this with it "+inPlace+":\n  %s\n"+typedWhere(), acct.againWith(program))
			return 1
		}
	}

	// The database that holds the admin's sign-in: hops.db's admin row.
	dbPath := filepath.Join(dataDir, "hops.db")
	if st, err := os.Stat(dbPath); errors.Is(err, fs.ErrNotExist) || (err == nil && !st.Mode().IsRegular()) {
		hopsfind.Say(stderr, "Found no HOPS database (hops.db) in %s, so nothing was changed.\nIf your data is in another folder, type this with that folder "+inPlace+":\n  %s\n"+typedWhere(), dataDir, acct.againWith(program))
		return 1
	} else if err != nil {
		hopsfind.Say(stderr, "Couldn't look inside %s (%s), so nothing was changed.\n", dataDir, hopsfind.ErrReason(err))
		if inContainer() && !acct.notRoot() { // with full rights already
			hopsfind.Say(stderr, "%s, then type the same line again.\n", startCheck(err))
			return 1
		}
		fmt.Fprint(stderr, acct.asAdministrator(program, "--data", dataDir))
		return 1
	}

	first, verify, ok := runAsOwner(dbPath, dataDir, program, acct, stdout, stderr)
	if !ok {
		return 1
	}
	// As root, the file opened must be the one checked: not swapped for a
	// link or another file in between.
	same := func() bool {
		if !verify {
			return true
		}
		fi, err := acct.stat(dbPath, false)
		if err == nil && !fi.symlink && fi.dev == first.dev && fi.ino == first.ino && fi.uid == first.uid {
			return true
		}
		hopsfind.Say(stderr, "%s changed while it was being checked, so nothing was changed.\n", dbPath)
		return false
	}
	if !same() {
		return 1
	}

	// mode=rw never creates a file; the immediate transaction takes the
	// write lock up front so a running server's writes only make it wait.
	// The path is escaped (a #, ? or % in a folder name would otherwise end
	// it early and open a different, new file).
	dsn, err := sqlitefile.URI(dbPath, "mode=rw&_txlock=immediate")
	if err != nil {
		sayCouldnt(stderr, "open", dbPath, err)
		return 1
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		sayCouldnt(stderr, "open", dbPath, err)
		return 1
	}
	defer db.Close()
	// Same wait-for-lock setting and single connection as the app.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA busy_timeout=5000"); err != nil {
		sayCouldnt(stderr, "open", dbPath, err)
		return 1
	}
	if !same() {
		return 1
	}

	reset, err := store.ResetAdminPassword(context.Background(), db)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrNoUser):
			fmt.Fprint(stderr, noAdminWords(dataDir))
		default:
			sayCouldnt(stderr, "reset the password in", dbPath, err)
		}
		return 1
	}

	if given {
		hopsfind.Say(stdout, "Data folder: %s (the folder you gave with --data)\n", dataDir)
	}
	if reset.OldForm == "" {
		hopsfind.Say(stdout, "Temporary password: %s\n\nSign in with this password, then choose a new one.\nEvery browser has been signed out.\n", reset.Temp)
	} else {
		// Data a released older HOPS left (owner, 2026-12-17): that HOPS's sign-in asks for the user name too, and
		// the folder is still its, untouched but for the password.
		older := olderHOPS(reset.OldForm)
		hopsfind.Say(stdout, "User name: %s\nTemporary password: %s\n\n"+
			"Sign in with this temporary password (%s also asks for the user name), then choose a new password when HOPS asks.\n"+
			"Every browser has been signed out.\n"+
			"Nothing else in this data folder was changed: it is still as %s left it. "+
			"You can start that HOPS on it, or this HOPS, which upgrades it as it starts.\n",
			reset.Username, reset.Temp, older, older)
	}
	return 0
}

// couldntCheck: a file or folder that was there a moment ago can't be looked at.
const couldntCheck = "Couldn't check %s (%s), so nothing was changed. Type the same line again.\n"

// sayCouldnt says that the command couldn't do what ("open", say) with the database at path, for err, and what to do about it.
// The store's own advice for a failed read or write is never shown, as it is Settings, which is closed to whoever types this. A cause
// that HOPS has no plain words for is said as it came: this command has no log to look in.
func sayCouldnt(w io.Writer, what, path string, err error) {
	var refused *store.UpgradeFailure // data that HOPS doesn't know, or that is damaged: what and what to do are said there
	if errors.As(err, &refused) {
		hopsfind.Say(w, "Couldn't "+what+" %s. Nothing was changed.\n%s.\n", path, refused.Plain())
		return
	}
	var f *store.Failure
	if errors.As(err, &f) && f.Err != nil {
		err = f.Err
	}
	why, todo := plainerr.Cause(err), startCheck(err)+", then type the same line again"
	switch {
	case dbcheck.MeansDamage(err):
		why, todo = "HOPS's database is damaged", store.DamagedToDoThisHOPS
	case why == plainerr.Cause(errors.New("database is locked")): // busy
		restart := restartHOPS
		if inContainer() {
			restart = restartInDocker
		}
		todo = "Type the same line again. If it says that again, r" + strings.TrimPrefix(restart, "R") + ", then type the line once more"
	case why == "":
		why = err.Error()
	}
	hopsfind.Say(w, "Couldn't "+what+" %s: %s. Nothing was changed.\n%s.\n", path, why, todo)
}

// sayBlocked lists the places that couldn't be looked inside, if any.
func sayBlocked(w io.Writer, res hopsfind.DataResult, acct accountOps) {
	if res.Blocked == 0 {
		return
	}
	hopsfind.Say(w, "and could not look inside %d more (%s to see them):\n", res.Blocked, acct.administrator())
	for _, l := range res.Looked {
		if advised := withAdvice(l, acct); advised != l {
			hopsfind.Say(w, "  %s\n", advised)
		}
	}
}

// withAdvice is one line of where HOPS's data was looked for, with what to do when the place couldn't be looked
// inside; any other line is as it was.
func withAdvice(looked string, acct accountOps) string {
	if strings.Contains(looked, "cannot look inside") || strings.Contains(looked, hopsfind.SettingsUnread) {
		return looked + " — " + acct.administrator()
	}
	return looked
}

// noAdminWords: the data folder's database has no admin to reset (HOPS has never started on it, or older data lost its
// user), said from the admin's side with what to do (wording round W10): a start makes the admin, as a new install's.
func noAdminWords(dataDir string) string {
	return "The data in " + hopsfind.Shown(dataDir) + " has no admin password to reset (HOPS hasn't been started on it, or its admin " +
		"was removed), so nothing was changed. Start HOPS on that data folder: it makes the admin, and you sign in with " +
		"the password admin and choose a new one when HOPS asks.\n"
}

// olderHOPS names, for the admin, the HOPS that keeps its data in the older form form.
func olderHOPS(form store.OldForm) string {
	switch form {
	case store.OldHOPS2:
		return "HOPS 2"
	case store.OldHOPS3:
		return "HOPS 3.0.0, 3.0.1 or 3.1.0"
	}
	return "the older HOPS it came from"
}

// runAsOwner makes sure the database can be changed by this process and
// that any file SQLite creates beside it belongs to its owner: as root it
// becomes the database's owner; as anyone else it checks it may write there.
// When it cannot, it says why (and which command to run instead) and returns
// ok=false, having changed nothing. As root it returns the file it checked
// and verify=true, so the caller can make sure it opens that same file.
func runAsOwner(dbPath, dataDir, program string, acct accountOps, stdout, stderr io.Writer) (first fileInfo, verify, ok bool) {
	if acct.euid == nil || acct.stat == nil {
		return fileInfo{}, false, true
	}
	euid := acct.euid()
	if euid < 0 {
		return fileInfo{}, false, true
	}
	fi, err := acct.stat(dbPath, euid != 0)
	if err != nil {
		hopsfind.Say(stderr, couldntCheck, dbPath, hopsfind.ErrReason(err))
		return fileInfo{}, false, false
	}
	name, gid, lookupErr := acct.lookupUser(fi.uid)
	sudoUser := name
	if lookupErr != nil || name == "" {
		name = textf("user id %d", fi.uid)
		sudoUser = textf("#%d", fi.uid)
	}
	command := textf("sudo -u %s %s %s --data %s", hopsfind.ShellQuote(sudoUser), hopsfind.ShellQuote(program), resetPasswordCommand, hopsfind.ShellQuote(dataDir))

	if inContainer() { // by number, as the container may have no name for it
		command = dockerLine(textf("--user %d:%d ", fi.uid, fi.gid), resetPasswordCommand, "--data", dataDir)
	}

	if euid != 0 {
		if acct.writable == nil || (acct.writable(dbPath) && acct.writable(dataDir)) {
			return fileInfo{}, false, true
		}
		hopsfind.Say(stderr, "%s belongs to %s, and this user cannot change it, so nothing was changed.\nRun this instead:\n  %s\n"+typedWhere(), dbPath, name, command)
		return fileInfo{}, false, false
	}

	if fi.symlink {
		hopsfind.Say(stderr, "%s is a symbolic link, which is not followed when run as root, so nothing was changed.\nRun it with --data on the folder that really holds hops.db.\n", dbPath)
		return fileInfo{}, false, false
	}
	if !fi.regular {
		hopsfind.Say(stderr, "%s is not a regular file, so nothing was changed.\n", dbPath)
		return fileInfo{}, false, false
	}
	if fi.uid == 0 {
		di, err := acct.stat(dataDir, true)
		if err != nil {
			hopsfind.Say(stderr, couldntCheck, dataDir, hopsfind.ErrReason(err))
			return fileInfo{}, false, false
		}
		if di.uid != 0 {
			owner, chownTo := textf("user id %d", di.uid), strconv.Itoa(di.uid) // chown takes the bare number
			if n, _, err := acct.lookupUser(di.uid); err == nil && n != "" {
				owner, chownTo = n, n
			}
			chown := textf("sudo chown %s %s", hopsfind.ShellQuote(chownTo), hopsfind.ShellQuote(dbPath))
			if inContainer() {
				chown = dockerLine(asContainersRoot+"--entrypoint chown ", chownTo, dbPath)
			}
			hopsfind.Say(stderr, "%s belongs to root, but its folder %s belongs to %s, so nothing was changed.\nHOPS normally runs as the folder's owner; give hops.db back to that user (for example %s) and run it again.\n"+typedWhere(), dbPath, dataDir, owner, chown)
			return fileInfo{}, false, false
		}
		return fi, true, true
	}
	if lookupErr != nil {
		hopsfind.Say(stderr, "%s belongs to %s, and that account could not be looked up (%v), so nothing was changed.\nRun this instead:\n  %s\n"+typedWhere(), dbPath, name, lookupErr, command)
		return fileInfo{}, false, false
	}
	if err := acct.switchTo(fi.uid, gid); err != nil {
		hopsfind.Say(stderr, "%s belongs to %s, and could not switch to that user (%v), so nothing was changed.\nRun this instead:\n  %s\n"+typedWhere(), dbPath, name, err, command)
		return fileInfo{}, false, false
	}
	hopsfind.Say(stdout, "Running as %s\n", name)
	return fi, true, true
}
