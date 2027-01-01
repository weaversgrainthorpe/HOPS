// Package install sets the HOPS helper up on a target computer as a
// start-at-boot service that runs as the account that ran the install, and
// pairs it with HOPS; Uninstall removes it again but keeps the HOPS
// actions folder.
//
// What the administrator (root) owns and what the account owns are kept
// apart, so the account (or a script running as it) can never steer what
// the install, run as root or administrator, writes:
//
//   - Linux (run with sudo): the program /usr/local/bin/hops-helper; the
//     settings (HOPS address, pairing secret, folder) in /etc/hops-helper,
//     root:hops-helper 0750 / 0640, readable by the service through the
//     hops-helper group and written only by the install; the service's own
//     log and lock in /var/lib/hops-helper, which systemd makes for the
//     account (StateDirectory) and the install never writes into; a systemd
//     unit with User= the account (SUDO_USER).
//   - macOS (run with sudo): the program in /Library/Application
//     Support/HOPS helper, a folder only root may change; as on Linux, the
//     settings in /etc/hops-helper and the hops-helper group (made with
//     dseditgroup); the log and lock in /Library/Logs/HOPS helper, which the
//     install makes for the account; a LaunchDaemon (lan.hops.helper)
//     with UserName the account (SUDO_USER) and GroupName hops-helper.
//   - Windows (run as administrator): the program in %ProgramFiles%\HOPS
//     helper; the settings in %ProgramData%\HOPS helper, owned by
//     Administrators, which only SYSTEM and Administrators may change and
//     the account may only read; the log and lock in its "state" folder,
//     which the account may change; a startup task as the account with S4U.
//     The account is the one install.ps1 was started by (--account), and
//     it must be the administrator who approved the install: Windows sets
//     an S4U task up only for the account that registers it.
//
// install.sh checks the download again as root in a folder of root's
// (Linux /var/lib/hops-helper-stage, macOS /Library/Application
// Support/HOPS helper/stage), never in $TMPDIR or /tmp, and runs that
// checked copy; uninstall removes that folder too.
//
// The HOPS actions folder and the example scripts are made as the account
// (on Linux and macOS by a child process with the account's ids), never by
// root.
//
// Everything the OS does goes through Sys; tests use a fake, so they never
// install a service or touch the real system.
package install

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/link"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/words"
)

// Options are the install line's: HOPS's address for helpers and the
// one-time pairing code (both omitted by an update of a paired helper), the
// HOPS actions folder (omitted: the one in use, else the default), AsRoot
// (Linux: let scripts run as root when no sudo user is known) and Account
// (Windows: the signed-in account that started the install, passed by
// install.ps1 before it elevates). DefaultFolder (ruling H) is the folder
// to use only when the computer has none yet and the line gives no
// --folder (install.ps1 passes the unelevated account's Documents\HOPS
// actions). Version is this program's. AsRoot applies to macOS as to Linux.
type Options struct {
	HOPS, Code, Folder string
	DefaultFolder      string
	AsRoot             bool
	Account            string
	Version            string
}

// Result says what an install or uninstall did. Text is the message for
// the person.
type Result struct {
	Account   string   // the account scripts run as
	Folder    string   // the HOPS actions folder
	Binary    string   // the installed program
	Settings  string   // the settings file
	HOPS      string   // the HOPS it is linked to
	Replaced  string   // the version of the program this install replaced
	MovedFrom string   // the HOPS address it was linked to before this line moved it
	New       bool     // with MovedFrom: HOPS there didn't know it, so it is a new computer in it
	Examples  []string // the example scripts this install put there
	Warning   string   // something to tell although it worked
	// StillListed: after an uninstall, HOPS still lists this computer (it
	// keeps one that has linked, or couldn't be asked).
	StillListed bool
	Text        string
}

// Account is a user account on the target.
type Account struct {
	Name     string // "jo"; Windows "DESKTOP\jo"
	UID, GID int    // Linux
	SID      string // Windows
	Home     string
	Folder   string // the account's default HOPS actions folder
}

// FolderResult is what making the HOPS actions folder did.
type FolderResult struct {
	Made        bool         `json:"made"`               // the folder is new
	Examples    []string     `json:"examples,omitempty"` // the example scripts written now
	ExampleErrs []ExampleErr `json:"exampleErrs,omitempty"`
}

// ExampleErr is an example script that couldn't be written, and why.
type ExampleErr struct {
	Name string `json:"name"` // its file name
	Err  string `json:"err"`
}

// ErrUntrusted: a folder the helper keeps its settings in exists but
// wasn't made by the administrator (root), so nothing in it is used.
var ErrUntrusted = errors.New("not owned by the administrator")

// Sys is what installing needs from the OS. OS() is the real one.
type Sys interface {
	GOOS() string
	// Privileged: Linux running as root; Windows running elevated as an
	// administrator.
	Privileged() bool
	// SudoUser is the account that ran sudo (or doas), "" if none.
	SudoUser() string
	// CurrentAccount is the account this process runs as.
	CurrentAccount() (string, error)
	// CurrentSID (Windows) is the SID of the account this process runs as
	// (its token's user); "" elsewhere.
	CurrentSID() (string, error)
	LookupAccount(name string) (Account, error)
	Self() (string, error)
	Hostname() (string, error)
	// ProgramDirs: Windows' Program Files and ProgramData folders.
	ProgramDirs() (programFiles, programData string, err error)
	// Local is where the target's path p is on this disk: p itself,
	// except in tests.
	Local(p string) string
	// TrustedDir reports whether dir exists; if it does but isn't a real
	// folder owned by root (Linux) or SYSTEM/Administrators (Windows), the
	// error is ErrUntrusted.
	TrustedDir(dir string) (exists bool, err error)
	// HoldDir (Windows) is TrustedDir that keeps the folder open, so that no
	// one can rename or delete it until release. release is nil unless the
	// folder is there and trusted.
	HoldDir(dir string) (release func(), exists bool, err error)
	// ServiceGroup looks the hops-helper group up (Linux): its id, its
	// members, whether it exists. CreateServiceGroup makes it;
	// RemoveServiceGroup removes it. Windows has no such group.
	ServiceGroup() (gid int, members []string, exists bool, err error)
	CreateServiceGroup() (int, error)
	RemoveServiceGroup() error
	// SecureSettings makes the settings folder the administrator's, which
	// only the service may read: Linux root:group 0750; Windows owner
	// Administrators, protected ACL (SYSTEM, Administrators: full; the
	// account: read). A missing folder is made with that security in the
	// same step (created = true); an existing one is opened without
	// following links or junctions, checked to be a real folder the
	// administrator owns (else ErrUntrusted), and secured through that
	// same handle. Done before the secret goes in.
	SecureSettings(dir string, a Account, gid int) (created bool, err error)
	// SecureSettingsFile: Linux root:group 0640 (Windows: inherited).
	SecureSettingsFile(file string, gid int) error
	// PrepareState makes the folder the service writes its log and lock in
	// (Windows: owned by Administrators; the account may add and change
	// what is in it, but isn't given the right to delete the folder itself
	// or change its permissions), with its security in the same step. One
	// already there is only checked, by a handle that doesn't follow links
	// (a real folder the administrator owns, else ErrUntrusted), never
	// changed. As the account may add and change files in it, the service
	// checks it again at each start (HoldState).
	// Linux: nothing, systemd makes it as the account.
	PrepareState(dir string, a Account) (created bool, err error)
	// AccountFolder makes folder (and, when it is new, the example scripts)
	// as the account: on Linux and macOS a child process (the installed
	// program at binary) with the account's ids, in a session of its own.
	// protect (Windows, a folder outside the account's profile): a folder
	// made now is made with an ACL of its own (the account, SYSTEM and
	// Administrators only) in the same step; one already there is left as
	// it is.
	AccountFolder(binary string, a Account, folder string, protect bool) (FolderResult, error)
	// LooseWhy (Windows) says which groups of other accounts may change
	// folder p (self: the HOPS actions folder itself; else a folder above
	// it), "" if none. It reads p by a handle that follows no link.
	LooseWhy(p string, self bool, accountSID string) (string, error)
	// Service is the service manager: ErrNoSystemd on Linux without it.
	Service() (Service, error)
	Pair(hops, code string, hello link.Hello) (helperID, secret string, err error)
	// Unpair takes the helper paired as helperID back out of HOPS, with its
	// own credential (a first install that failed after pairing).
	Unpair(hops, helperID, secret string) error
	// Version runs binary --version.
	Version(binary string) (string, error)
	// MakeRootDir (macOS) makes dir, whose parent exists, owned by root
	// (root:wheel, 0755).
	MakeRootDir(dir string) error
	// RemoveAtRestart has the system delete p (a file, or a folder that is
	// empty by then) when this computer next restarts (Windows, where a
	// running program can't delete itself).
	RemoveAtRestart(p string) error
	Sleep(d time.Duration)
}

// Messages.
const (
	needsSudoText  = "This needs administrator rights (it sets up a service that starts at boot). Run the same command again with sudo and a space in front of it; sudo asks for your password."
	needsAdminText = "This needs administrator rights (it sets up a task that starts when Windows starts). " + adminHowText
	unSudoText     = "This needs administrator rights (it removes the HOPS helper's service). Run the same command again with sudo and a space in front of it; sudo asks for your password."
	unAdminText    = "This needs administrator rights (it removes the HOPS helper's startup task). " + adminHowText
	// adminHowText says how to open an administrator PowerShell (Windows 10 and 11), in one sentence.
	// A standard account is asked for an administrator's name and password instead of Yes.
	adminHowText = `Open PowerShell as administrator (click Start, type powershell, click "Run as administrator" on the right, then click Yes, or enter an administrator's name and password if it asks) and paste the command again.`
	// rootText is followed by what to type (asRootTyped) and rootElseText.
	rootText        = "There is no sudo user, so scripts would run as root. To allow that, run the install command again with a space and "
	rootElseText    = "; otherwise sign in to your own account and run the command from there (sudo asks for your password)."
	noCodeText      = "This install command has no pairing code, and the HOPS helper on this computer isn't linked to a HOPS yet. Get a command in HOPS: Settings › HOPS helpers › Add a computer."
	otherHOPSText   = "This HOPS helper is linked to HOPS at \"%s\", not \"%s\". If HOPS has moved to \"%[2]s\": in HOPS, open Settings › HOPS helpers, click Manage › HOPS has a new address on this computer, and run the command it gives; it keeps the computer and its tiles. For another HOPS, use a command from its Add a computer."
	pairedLeftText  = " HOPS has already added this computer: remove it there (Settings › HOPS helpers) and get a new command."
	notRunningText  = " The HOPS helper isn't running now, so tiles can't run scripts on this computer."
	runningText     = " The HOPS helper is running again."
	notInstalledTxt = "The HOPS helper isn't installed on this computer, so there was nothing to remove."
	untrustedLinux  = "%s isn't a folder owned by root, so the HOPS helper can't trust what is in it. Remove it (sudo rm -r %s), then run this command again."
	untrustedWin    = "%s wasn't made by an administrator, so the HOPS helper can't trust what is in it. Delete that folder in File Explorer (it asks for administrator permission: click Continue), then run this command again."
	groupTakenText  = "This computer already has a group named " + ServiceGroupName + ", with members (%s), that the HOPS helper didn't make. The helper needs that name for its own group. Remove or rename that group, then run this command again. Nothing was installed."
	// UninstalledText is followed by the folder's path.
	UninstalledText = "The HOPS helper is uninstalled. Your HOPS actions folder was kept: "
	// UninstallFailedText is followed by what went wrong.
	UninstallFailedText = "The HOPS helper couldn't be fully uninstalled: "
	installFailedText   = "The HOPS helper couldn't be installed: "
)

// leftText: a failed first install couldn't take everything back out.
// Under it, each step that failed, with the line that removes what it left.
const leftText = " Some of what this install put on this computer couldn't be removed again, so it may still be here. " +
	"To remove it, type the line under each step that failed, in this window:"

// unpairedText: a failed first install has taken its computer back out
// of HOPS.
const unpairedText = " HOPS had added this computer; it has been removed from HOPS again."

// otherAdminText (Windows): the administrator who approved the install
// isn't the account the scripts would run as. Windows lets an account set
// up the helper's startup task (S4U) only for itself.
const otherAdminText = "The HOPS helper runs scripts as the account that installs it, and on Windows that account must be an administrator " +
	"installing it itself. This install was approved as %s, which isn't %s, and Windows won't let one account set the helper up for another. " +
	"Sign in to the account the scripts should run as (it must be an administrator), or make %[2]s an administrator and sign in as it, " +
	"and run the command again from there. Nothing was installed."

// Waiting for the service: a first look after startSettle, then it must be
// seen running twice in a row, startGap apart (longer than systemd's
// RestartSec, so a helper that keeps failing and being restarted isn't
// taken for one that runs), within startTries looks.
const (
	startSettle = 2 * time.Second
	startGap    = 6 * time.Second
	startTries  = 5
)

// On macOS the helper's logs are in macLogDir, where Console shows them:
// a folder only root may change, holding stderr.log (launchd's
// StandardErrorPath, the account's file, which the account can't swap for
// a link) and the account's own state folder (helper.log, lock).
const (
	macLogDir   = "/Library/Logs/HOPS helper"
	macStateDir = macLogDir + "/state"
	macStderr   = macLogDir + "/" + launchdStderr
)

// macBinary is the program on macOS, in a folder only root may change.
const macBinary = "/Library/Application Support/HOPS helper/hops-helper"

// The folders install.sh's root stage checks the download in (a folder of
// root's, never $TMPDIR or /tmp): removed at uninstall.
const (
	linuxStageDir = "/var/lib/hops-helper-stage"
	macStageDir   = "/Library/Application Support/HOPS helper/stage"
)

// Uninstall's word on whether HOPS still lists the computer: "no longer"
// only when HOPS said so; "still" when HOPS said it keeps it; "may" when
// HOPS couldn't be asked or gave no clear answer.
const (
	unlistedText    = "HOPS no longer lists this computer."
	forgottenText   = "HOPS doesn't know this computer any more, so its old pairing no longer works."
	stillListedText = "HOPS still lists this computer. Remove it in Settings › HOPS helpers: until you do, a copy of its old pairing still works."
	mayListText     = "HOPS may still list this computer. Remove it in Settings › HOPS helpers: until you do, a copy of its old pairing may still work."
	notAskedText    = "HOPS wasn't asked to remove this computer (%s). If HOPS lists it, remove it in Settings › HOPS helpers."
	tellingHOPSText = "Telling HOPS this computer is going…"
)

// progress shows a step that may take a while (Uninstall's call to HOPS)
// before it starts. Tests replace it.
var progress = func(msg string) { fmt.Println(msg) }

// noToolError: a system tool root runs (getent, groupadd, groupdel,
// systemctl) isn't in the system's own folders; PATH is never searched.
type noToolError struct {
	name string
	dirs []string
}

func (e *noToolError) Error() string {
	where := e.dirs[len(e.dirs)-1]
	if n := len(e.dirs); n > 1 {
		where = strings.Join(e.dirs[:n-1], ", ") + " or " + where
	}
	return fmt.Sprintf("Couldn't find %s in %s.", e.name, where)
}

// supported is whether this helper installs itself as a service on goos.
func supported(goos string) bool { return goos == "linux" || goos == "windows" || goos == "darwin" }

// ServiceGroupName is the Linux and macOS group that may read the settings.
const ServiceGroupName = "hops-helper"

// installRecord, in the settings folder (the administrator's), says what
// the install made, so uninstall removes exactly that.
type installRecord struct {
	CreatedGroup bool `json:"createdGroup"`
}

const installRecordFile = "install.json"

// readRecord reads the record at file, and gives its bytes. One that isn't
// there says that nothing was made; one that can't be read is an error.
func readRecord(file string) (r installRecord, raw []byte, err error) {
	raw, err = os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return r, nil, nil
	}
	if err == nil {
		err = json.Unmarshal(raw, &r)
	}
	return r, raw, err
}

// layout is where the helper's files go on goos.
type layout struct {
	Binary, SettingsDir, Settings, StateDir string
	// LogDir (macOS) holds StateDir and Stderr; "" elsewhere.
	LogDir, Stderr string
	// Stage (Linux, macOS) is install.sh's root folder for the checked
	// copy of the download; "" on Windows.
	Stage string
}

// logRoot is the folder that holds everything the helper logs: removed at
// uninstall.
func (l layout) logRoot() string {
	if l.LogDir != "" {
		return l.LogDir
	}
	return l.StateDir
}

func layoutFor(goos string, sys Sys) (layout, error) {
	if goos == "windows" {
		pf, pd, err := sys.ProgramDirs()
		if err != nil {
			return layout{}, err
		}
		dir := joinPath(goos, pd, "HOPS helper")
		return layout{
			Binary:      joinPath(goos, pf, "HOPS helper", "hops-helper.exe"),
			SettingsDir: dir,
			Settings:    joinPath(goos, dir, "settings.json"),
			StateDir:    joinPath(goos, dir, "state"),
		}, nil
	}
	lay := layout{Binary: "/usr/local/bin/hops-helper", SettingsDir: "/etc/hops-helper",
		Settings: "/etc/hops-helper/settings.json", StateDir: "/var/lib/hops-helper", Stage: linuxStageDir}
	if goos == "darwin" {
		lay.Binary, lay.Stage = macBinary, macStageDir
		lay.StateDir, lay.LogDir, lay.Stderr = macStateDir, macLogDir, macStderr
	}
	return lay, nil
}

// joinPath, dirPath and absPath work on goos's paths, whatever this
// system is.
func joinPath(goos string, elem ...string) string {
	if goos != "windows" {
		return path.Join(elem...)
	}
	out := ""
	for _, e := range elem {
		if e == "" {
			continue
		}
		if out == "" {
			out = e
		} else {
			out = strings.TrimRight(out, `\`) + `\` + strings.TrimLeft(e, `\`)
		}
	}
	return out
}

func dirPath(goos, p string) string {
	if goos == "windows" {
		return windowsDir(p)
	}
	return path.Dir(p)
}

func absPath(goos, p string) bool {
	if goos == "windows" {
		return len(p) >= 3 && p[1] == ':' && p[2] == '\\'
	}
	return strings.HasPrefix(p, "/")
}

// shortName is an account name without its Windows computer or domain.
func shortName(name string) string {
	if i := strings.LastIndexByte(name, '\\'); i >= 0 {
		return name[i+1:]
	}
	return name
}

// systemdUserName: a name systemd takes as it is in User= (no specifiers,
// not all digits); any other account is named by its uid.
var systemdUserName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,30}$`)

// serviceAccount is the account as the service manager is given it.
func serviceAccount(goos string, a Account) string {
	if goos == "linux" && !systemdUserName.MatchString(a.Name) {
		return strconv.Itoa(a.UID)
	}
	return a.Name
}

func unsupported(goos string) error {
	return fmt.Errorf("This HOPS helper can't install itself as a service on %s yet. Nothing was installed.", goos)
}

func untrusted(goos, dir string) error {
	if goos == "windows" {
		return fmt.Errorf(untrustedWin, dir)
	}
	rm := dir
	if strings.Contains(dir, " ") { // the Mac's program folder
		rm = "'" + dir + "'"
	}
	return fmt.Errorf(untrustedLinux, dir, rm)
}

// installAccount is who the scripts will run as.
func installAccount(o Options, sys Sys) (Account, error) {
	var name string
	if sys.GOOS() == "windows" {
		name = strings.TrimSpace(o.Account)
		if name == "" {
			cur, err := sys.CurrentAccount()
			if err != nil {
				return Account{}, fmt.Errorf("%sfinding your account: %w", installFailedText, err)
			}
			name = cur
		}
	} else {
		name = sys.SudoUser()
		if name == "" || name == "root" {
			if !o.AsRoot {
				return Account{}, errors.New(rootText + asRootTyped(o) + rootElseText)
			}
			name = "root"
		}
	}
	a, err := sys.LookupAccount(name)
	if err != nil {
		return Account{}, fmt.Errorf("%sthe account %s: %w", installFailedText, words.Quoted(name), err)
	}
	return a, nil
}

// asRootTyped is what to type at the end of the line HOPS gave so --as-root
// reaches the install. The line ends in "| sh", which needs "-s --" before
// any option for the script; with a folder chosen it already ends in
// "| sh -s -- --folder '…'". The install script says the same (it knows its
// options).
func asRootTyped(o Options) string {
	if o.Folder != "" {
		return "--as-root at its end"
	}
	return "-s -- --as-root at its end (it then ends in: | sh -s -- --as-root)"
}

// sameAccount (Windows) refuses an install approved by an administrator
// other than the account itself, before anything is paired or written:
// Windows refuses the startup task (S4U) for any account but the one
// setting it up, so it would only fail later.
func sameAccount(sys Sys, acct Account) error {
	sid, err := sys.CurrentSID()
	if err != nil || sid == "" {
		return fmt.Errorf("%swhich account this install runs as couldn't be found (%v). Nothing was installed.", installFailedText, err)
	}
	if strings.EqualFold(sid, acct.SID) {
		return nil
	}
	who, err := sys.CurrentAccount()
	if err != nil || who == "" {
		who = "another account (" + sid + ")"
	}
	return fmt.Errorf(otherAdminText, who, acct.Name)
}

// oldSettings reads the settings an earlier install left (empty if none),
// changing nothing: a damaged file reads as not linked, with problem
// saying so (it is moved aside only once the install writes).
func oldSettings(file string) (s settings.Settings, problem string, err error) {
	raw, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return s, "", nil
	}
	if err != nil {
		return s, "", fmt.Errorf("reading the HOPS helper settings: %w", err)
	}
	if json.Unmarshal(raw, &s) != nil {
		return settings.Settings{}, fmt.Sprintf("The old settings %s were damaged; they are kept beside the new ones as %s.unreadable-<time>.", file, filepath.Base(file)), nil
	}
	return s, "", nil
}

// Install installs the helper as a start-at-boot service, or updates one
// installed earlier (keeping its pairing and folder unless the line gives
// new ones), and starts it. It checks everything it can, then pairs with
// HOPS, and only then writes anything: a refused code, a missing service
// manager or a missing sudo leaves the computer as it was.
func Install(o Options, sys Sys) (Result, error) {
	res, err := install(o, sys)
	// A missing system tool stopped it before anything was written (once
	// writing has begun, the message says what was undone instead).
	var nt *noToolError
	if errors.As(err, &nt) {
		err = errors.New(nt.Error() + " Nothing was installed.")
	}
	return res, err
}

func install(o Options, sys Sys) (Result, error) {
	var res Result
	goos := sys.GOOS()
	if !supported(goos) {
		return res, unsupported(goos)
	}
	if !sys.Privileged() {
		if goos == "windows" {
			return res, errors.New(needsAdminText)
		}
		return res, errors.New(needsSudoText)
	}
	acct, err := installAccount(o, sys)
	if err != nil {
		return res, err
	}
	if goos == "windows" {
		if err := sameAccount(sys, acct); err != nil {
			return res, err
		}
	}
	svc, err := sys.Service()
	if err != nil {
		return res, err
	}
	lay, err := layoutFor(goos, sys)
	if err != nil {
		return res, fmt.Errorf("%s%w", installFailedText, err)
	}
	res.Account, res.Binary, res.Settings = acct.Name, lay.Binary, lay.Settings

	// The settings folder must be the administrator's before anything in
	// it is believed.
	hadSettingsDir, err := sys.TrustedDir(lay.SettingsDir)
	if errors.Is(err, ErrUntrusted) {
		return res, untrusted(goos, lay.SettingsDir)
	}
	if err != nil {
		return res, fmt.Errorf("%s%s: %w", installFailedText, lay.SettingsDir, err)
	}
	var prev settings.Settings
	if hadSettingsDir {
		p, problem, err := oldSettings(sys.Local(lay.Settings))
		if err != nil {
			return res, fmt.Errorf("%s%w", installFailedText, err)
		}
		prev, res.Warning = p, problem
	}
	linked := prev.HOPS != "" && prev.HelperID != "" && prev.Secret != ""
	hops := strings.TrimRight(strings.TrimSpace(o.HOPS), "/")
	code := strings.TrimSpace(o.Code)
	switch {
	case code != "" && hops == "":
		return res, errors.New(installFailedText + "the install command has a pairing code but no HOPS address (--hops).")
	case code == "" && !linked:
		return res, errors.New(noCodeText)
	case code == "" && hops != "" && hops != strings.TrimRight(prev.HOPS, "/"):
		return res, fmt.Errorf(otherHOPSText, prev.HOPS, hops)
	}

	folder := strings.TrimSpace(o.Folder)
	if goos == "windows" {
		folder = strings.ReplaceAll(folder, "/", `\`) // C:\Tools/x is C:\Tools\x: every folder above it is checked
	}
	what := "folder"
	switch {
	case folder != "":
	case prev.Folder != "":
		folder = prev.Folder
	case strings.TrimSpace(o.DefaultFolder) != "":
		folder, what = strings.TrimSpace(o.DefaultFolder), "default folder"
		if goos == "windows" {
			folder = strings.ReplaceAll(folder, "/", `\`)
		}
	default:
		folder = acct.Folder
	}
	if goos == "windows" && strings.HasPrefix(folder, `\\`) {
		// The startup task (S4U, no password kept) has no network sign-in.
		return res, fmt.Errorf("%s%s is a network folder, which the HOPS helper can't open on Windows. "+
			"Choose a folder on this computer (Settings › HOPS helpers › Add a computer › Options). Nothing was installed.", installFailedText, folder)
	}
	if !absPath(goos, folder) {
		such := "/home/sam/scripts"
		if goos == "windows" {
			such = `C:\Scripts`
		}
		return res, fmt.Errorf("%sthe %s %s must be a full path, such as %s.", installFailedText, what, words.Quoted(folder), such)
	}
	for _, own := range []string{lay.SettingsDir, lay.logRoot(), lay.StateDir, dirPath(goos, lay.Binary), lay.Stage} {
		if own != "" && settings.PathWithin(goos, folder, own) {
			return res, fmt.Errorf("%s%s is the helper's own folder, so it can't be the HOPS actions folder. Choose another with --folder.", installFailedText, folder)
		}
	}
	res.Folder = folder

	// The hops-helper group (Linux): one the helper didn't make, with
	// members, isn't taken over.
	var rec installRecord
	var recRaw []byte
	var recErr error
	if hadSettingsDir {
		rec, recRaw, recErr = readRecord(sys.Local(joinPath(goos, lay.SettingsDir, installRecordFile)))
	}
	groupExists := false
	if goos != "windows" {
		_, members, exists, err := sys.ServiceGroup()
		if err != nil {
			return res, fmt.Errorf("%slooking up the %s group: %w", installFailedText, ServiceGroupName, err)
		}
		if exists && !rec.CreatedGroup && len(members) > 0 {
			return res, fmt.Errorf(groupTakenText, strings.Join(members, ", "))
		}
		groupExists = exists
	}
	_, serr := os.Lstat(sys.Local(lay.logRoot()))
	hadState := serr == nil

	self, err := sys.Self()
	if err != nil {
		return res, fmt.Errorf("%sfinding this program: %w", installFailedText, err)
	}
	// macOS: the program's folder must be root's (one that isn't is
	// refused now; a missing one is made as root when the program is
	// written).
	hadBinDir := true
	if goos == "darwin" {
		binDir := dirPath(goos, lay.Binary)
		// Its parent too: one others may change could have the folder
		// swapped for theirs.
		parent := dirPath(goos, binDir)
		pok, err := sys.TrustedDir(parent)
		if errors.Is(err, ErrUntrusted) || (err == nil && !pok) {
			return res, fmt.Errorf("%s%s isn't a folder only root can change, so the HOPS helper's program can't be kept in it. Nothing was installed.", installFailedText, parent)
		}
		if err != nil {
			return res, fmt.Errorf("%s%s: %w", installFailedText, parent, err)
		}
		ok, err := sys.TrustedDir(binDir)
		if errors.Is(err, ErrUntrusted) {
			return res, untrusted(goos, binDir)
		}
		if err != nil {
			return res, fmt.Errorf("%s%s: %w", installFailedText, binDir, err)
		}
		hadBinDir = ok
	}
	_, berr := os.Stat(sys.Local(lay.Binary))
	hadBinary := berr == nil
	if hadBinary {
		v, err := sys.Version(lay.Binary)
		if err != nil || v == "" {
			v = "an unknown version"
		}
		res.Replaced = v
	}

	// Pair before anything is written.
	id, secret := prev.HelperID, prev.Secret
	res.HOPS = prev.HOPS
	paired := false
	if code != "" {
		host, err := sys.Hostname()
		if err != nil {
			return res, fmt.Errorf("%sfinding this computer's name: %w", installFailedText, err)
		}
		hello := link.Hello{Version: o.Version, OS: goos, Arch: runtime.GOARCH, Account: shortName(acct.Name),
			Folder: folder, Name: host}
		if linked {
			// Already paired: it keeps the same helper, also when HOPS has
			// a new address (a move). Pair sends only a proof of the
			// secret (ruling I), so a line from elsewhere learns nothing.
			hello.HelperID, hello.Secret = prev.HelperID, prev.Secret
		}
		id, secret, err = sys.Pair(hops, code, hello)
		if errors.Is(err, link.ErrCodeInvalid) {
			return res, link.ErrCodeInvalid
		}
		if errors.Is(err, link.ErrUntrustedCert) {
			return res, fmt.Errorf("%v Nothing was installed.", err)
		}
		if err != nil {
			why := "couldn't pair with HOPS: " + err.Error()
			if words := link.UnreachableWords(err); words != "" {
				why = "couldn't reach HOPS at \"" + hops + "\": " + words
			}
			return res, &sentenceError{sentence(installFailedText+why) + " Nothing was installed.", err}
		}
		res.HOPS, paired = hops, true
		if linked && hops != strings.TrimRight(prev.HOPS, "/") {
			res.MovedFrom, res.New = prev.HOPS, id != prev.HelperID
		}
	}

	// Ruling G: a computer that was already linked has just been paired
	// again, and HOPS has already replaced its old secret. The new one is
	// saved at once and never taken back by a later failure, or a failed
	// update would leave the helper with a secret HOPS no longer knows.
	if paired && linked {
		if err := saveRepair(sys, goos, lay, res.HOPS, id, secret); err != nil {
			return res, fmt.Errorf("%sHOPS has paired this computer again, but the new pairing couldn't be saved in %s: %v. "+
				"Get a new command (Settings › HOPS helpers › Add a computer).", installFailedText, lay.Settings, err)
		}
	}

	in := &installer{goos: goos, sys: sys, acct: acct, lay: lay, fresh: !hadBinary && !linked,
		rec: rec, recRaw: recRaw, recBad: recErr != nil, groupExists: groupExists, hadState: hadState, hadBinDir: hadBinDir}
	if err := in.write(self, folder, id, secret, res.HOPS, svc, &res); err != nil {
		msg, next := sentence(installFailedText+err.Error()), nextText(paired)
		left := ""
		if in.fresh {
			if uerr := in.undo(svc); uerr != nil {
				left = leftText + "\n" + uerr.Error()
			} else {
				msg += " Nothing was installed."
			}
			if in.folderMade {
				msg += fmt.Sprintf(" (The HOPS actions folder %s was made and is kept.)", folder)
				if len(in.exampleErrs) > 0 {
					msg += " " + missingExamplesText(goos, folder, in.exampleErrs)
				}
			}
		} else {
			// The helper that was here is started again, if it was linked.
			state := notRunningText
			if linked && svc.Start() == nil {
				if ok, err := waitRunning(svc, sys); ok && err == nil {
					state = runningText
				}
			}
			msg += state
		}
		if paired && !linked {
			// HOPS added this computer in this run (a new pairing, also
			// when the program was here already): it is taken out again,
			// so a failed install leaves no computer in HOPS. (A re-pair
			// isn't: the computer was in HOPS already.) If settings were
			// written they hold a dead pairing, which the next line's
			// pairing replaces with a new computer.
			if uerr := sys.Unpair(res.HOPS, id, secret); uerr != nil {
				next = ""
				msg += pairedLeftText + fmt.Sprintf(" (It couldn't be removed from here: %s)", sentence(uerr.Error()))
			} else {
				msg += unpairedText
			}
		}
		return res, errors.New(msg + next + left)
	}
	running, rerr := waitRunning(svc, sys)
	if rerr != nil || !running {
		why := "it isn't running (or keeps stopping)"
		if rerr != nil {
			why = fmt.Sprintf("its state couldn't be read (%v)", rerr)
		}
		msg := fmt.Sprintf("The HOPS helper was installed and set to start at boot, but %s. %s", why, logHint(goos, lay))
		if res.Warning != "" {
			msg += "\n" + res.Warning
		}
		return res, errors.New(msg)
	}
	res.Text = installedText(goos, res, o.Version)
	return res, nil
}

// nextText is what to do after a failure once its cause is put right: a
// command whose one-time code was used can't be run again.
func nextText(codeUsed bool) string {
	if codeUsed {
		return " Once the cause is put right, get a new command (Settings › HOPS helpers › Add a computer)."
	}
	return " Once the cause is put right, run the same command again."
}

// saveRepair writes a re-pair's new link into the settings an earlier
// install made (in the administrator's folder, already checked by
// TrustedDir), keeping the file readable by the service (Linux: its group).
func saveRepair(sys Sys, goos string, lay layout, hops, id, secret string) error {
	st, err := settings.Open(sys.Local(lay.Settings))
	if err != nil {
		return err
	}
	if err := st.SetLink(hops, id, secret); err != nil {
		return err
	}
	gid := 0
	if goos != "windows" {
		g, _, exists, err := sys.ServiceGroup()
		if err != nil {
			return fmt.Errorf("looking up the %s group: %w", ServiceGroupName, err)
		}
		if !exists {
			return nil // the install makes the group and secures the file below
		}
		gid = g
	}
	return sys.SecureSettingsFile(lay.Settings, gid)
}

// sentenceError is a worded message that still wraps its cause.
type sentenceError struct {
	msg string
	err error
}

func (e *sentenceError) Error() string { return e.msg }
func (e *sentenceError) Unwrap() error { return e.err }

// sentence ends msg with a full stop.
func sentence(msg string) string {
	if strings.HasSuffix(msg, ".") || strings.HasSuffix(msg, "?") {
		return msg
	}
	return msg + "."
}

// ByHandText answers someone who types the service's own command.
func ByHandText(sys Sys) string {
	text := "The HOPS helper runs as a service, which starts with this computer, so there is nothing to start by hand."
	if lay, err := layoutFor(sys.GOOS(), sys); err == nil {
		text += " " + logHint(sys.GOOS(), lay)
	}
	return text
}

func logHint(goos string, lay layout) string {
	l := joinPath(goos, lay.StateDir, "helper.log")
	switch goos {
	case "windows":
		return "Its log is " + l + "."
	case "darwin":
		return "Its log is " + l + " (and " + lay.Stderr + ", and: sudo launchctl print " + launchdTarget + ")."
	}
	return "Its log is " + l + " (and: journalctl -u hops-helper)."
}

// waitRunning gives the service a moment, then wants it seen running twice
// in a row, startGap apart.
func waitRunning(svc Service, sys Sys) (bool, error) {
	var err error
	sys.Sleep(startSettle)
	seen := 0
	for i := 0; i < startTries; i++ {
		var ok bool
		ok, err = svc.Running()
		if ok && err == nil {
			seen++
			if seen == 2 {
				return true, nil
			}
		} else {
			seen = 0
		}
		sys.Sleep(startGap)
	}
	return false, err
}

func installedText(goos string, r Result, version string) string {
	var b strings.Builder
	switch {
	case r.Replaced == "":
		b.WriteString("The HOPS helper is installed and running")
	case r.Replaced == version:
		b.WriteString("The HOPS helper is installed again and running")
	default:
		fmt.Fprintf(&b, "The HOPS helper is updated (it was %s) and running", r.Replaced)
	}
	fmt.Fprintf(&b, " as %s. It starts when this computer starts, and is linked to HOPS at \"%s\".\n", r.Account, r.HOPS)
	switch {
	case r.MovedFrom != "" && r.New:
		fmt.Fprintf(&b, "It is a new computer in this HOPS. It was linked to HOPS at \"%s\", where its tiles can't run scripts any more: "+
			"if that HOPS still lists it, remove it there (Settings › HOPS helpers).\n", r.MovedFrom)
	case r.MovedFrom != "":
		fmt.Fprintf(&b, "It moved from HOPS at \"%s\", and is the same computer in HOPS, with its tiles.\n", r.MovedFrom)
	}
	if goos != "windows" && r.Account == "root" {
		b.WriteString("Scripts run as root.\n")
	}
	b.WriteString("HOPS actions folder: " + r.Folder)
	switch len(r.Examples) {
	case 0:
	case 1:
		b.WriteString(" (an example script is in it to try)")
	default:
		fmt.Fprintf(&b, " (%d example scripts are in it to try)", len(r.Examples))
	}
	b.WriteString("\nCheck that this computer shows online in HOPS: Settings › HOPS helpers.")
	if r.Warning != "" {
		b.WriteString("\n" + r.Warning)
	}
	return b.String()
}

// installer does the writing part of an install, remembering what it
// made so a failed first install can be undone.
type installer struct {
	goos  string
	sys   Sys
	acct  Account
	lay   layout
	fresh bool // nothing was installed before

	rec         installRecord // what earlier installs made
	recRaw      []byte        // the record file as it was (nil: none)
	recBad      bool          // it couldn't be read: it is left, so Uninstall says so
	groupExists bool
	hadState    bool
	hadBinDir   bool // macOS: the program's folder was there

	madeBinary      bool
	madeBinDir      bool
	madeSettingsDir bool
	madeGroup       bool
	madeState       bool
	settingsRaw     []byte // the settings file as it was before this install
	wroteSettings   bool
	wroteRecord     bool
	folderMade      bool
	exampleErrs     []ExampleErr // the example scripts that couldn't be written
}

func (in *installer) local(p string) string { return in.sys.Local(p) }

func (in *installer) write(self, folder, id, secret, hops string, svc Service, res *Result) error {
	// An older helper must not run on while its program is replaced (on
	// Windows a running program can't be).
	if !in.fresh {
		if err := svc.Stop(); err != nil {
			return fmt.Errorf("stopping the HOPS helper that is running: %w", err)
		}
	}

	if in.goos == "darwin" && !in.hadBinDir {
		if err := in.rootBinDir(); err != nil {
			return err
		}
	}
	if !samePath(in.goos, self, in.local(in.lay.Binary)) {
		in.madeBinary = true
		if err := in.copyBinary(self); err != nil {
			return fmt.Errorf("copying the program to %s: %w", in.lay.Binary, err)
		}
	}

	// The settings folder: the administrator's, made (or checked and
	// secured, by a handle that follows no link) before the secret goes in.
	gid := 0
	if in.goos != "windows" {
		if in.groupExists {
			g, _, _, err := in.sys.ServiceGroup()
			if err != nil {
				return fmt.Errorf("looking up the %s group: %w", ServiceGroupName, err)
			}
			gid = g
		} else {
			in.madeGroup = true // also when it fails: it may be made but not found
			g, err := in.sys.CreateServiceGroup()
			if err != nil {
				return fmt.Errorf("making the %s group: %w", ServiceGroupName, err)
			}
			gid = g
		}
	}
	created, err := in.sys.SecureSettings(in.lay.SettingsDir, in.acct, gid)
	in.madeSettingsDir = created
	if errors.Is(err, ErrUntrusted) {
		return untrustedNow(in.goos, in.lay.SettingsDir)
	}
	if err != nil {
		return fmt.Errorf("making the settings folder %s private: %w", in.lay.SettingsDir, err)
	}
	// What the install made, recorded at once so uninstall (or a later
	// failure) removes exactly that.
	if !in.recBad {
		if b, err := json.Marshal(installRecord{CreatedGroup: in.rec.CreatedGroup || in.madeGroup}); err != nil {
			return err
		} else if err := writeFileAtomic(in.local(joinPath(in.goos, in.lay.SettingsDir, installRecordFile)), b, 0o600); err != nil {
			return fmt.Errorf("recording what the install made: %w", err)
		}
		in.wroteRecord = true
	}

	madeState, err := in.sys.PrepareState(in.lay.StateDir, in.acct)
	in.madeState = madeState
	if errors.Is(err, ErrUntrusted) {
		return untrustedNow(in.goos, in.lay.StateDir)
	}
	if err != nil {
		return fmt.Errorf("making the folder %s for the helper's log: %w", in.lay.StateDir, err)
	}

	// The HOPS actions folder, made as the account. A folder made now
	// gets the starter examples; one that was already there is the
	// person's (an example they deleted never comes back).
	protect := in.goos == "windows" && !settings.PathWithin(in.goos, folder, in.acct.Home)
	fr, err := in.sys.AccountFolder(in.lay.Binary, in.acct, folder, protect)
	if err != nil {
		return fmt.Errorf("making the HOPS actions folder %s as %s: %w", folder, in.acct.Name, err)
	}
	in.folderMade = fr.Made
	if w := macPrivacyWarning(in.goos, folder, in.acct.Home); w != "" {
		res.Warning = joinLines(res.Warning, w)
	}
	// A folder outside the profile that others can change (it, or a
	// folder above it the install didn't make) is used, with a warning.
	if protect {
		if w := looseWarning(in.sys, folder, in.acct.SID); w != "" {
			res.Warning = joinLines(res.Warning, w)
		}
	}
	res.Examples = fr.Examples
	in.exampleErrs = fr.ExampleErrs
	if len(fr.ExampleErrs) > 0 {
		res.Warning = joinLines(res.Warning, missingExamplesText(in.goos, folder, fr.ExampleErrs))
	}

	// The settings, only now: a failure before this leaves the folder in use
	// as it was.
	in.settingsRaw, _ = os.ReadFile(in.local(in.lay.Settings))
	in.wroteSettings = true
	st, err := settings.Open(in.local(in.lay.Settings))
	if err != nil {
		return err
	}
	if err := st.SetLink(hops, id, secret); err != nil {
		return err
	}
	if err := st.SetFolder(folder); err != nil {
		return fmt.Errorf("saving the HOPS actions folder: %w", err)
	}
	if err := in.sys.SecureSettingsFile(in.lay.Settings, gid); err != nil {
		return fmt.Errorf("making %s private: %w", in.lay.Settings, err)
	}

	spec := ServiceSpec{Binary: in.lay.Binary, Account: serviceAccount(in.goos, in.acct),
		SettingsPath: in.lay.Settings, StatePath: in.lay.StateDir, StderrPath: in.lay.Stderr}
	if in.goos != "windows" {
		spec.Group = ServiceGroupName
	} else {
		// The settings folder, secured above: only administrators may
		// change what is staged there.
		spec.StageDir = in.local(in.lay.SettingsDir)
	}
	if err := svc.Install(spec); err != nil {
		return fmt.Errorf("setting up the service: %w", err)
	}
	return nil
}

// rootBinDir (macOS) makes the program's folder as root's, then checks it
// again: one put there since the first check isn't used.
func (in *installer) rootBinDir() error {
	dir := dirPath(in.goos, in.lay.Binary)
	if err := in.sys.MakeRootDir(dir); err != nil {
		if errors.Is(err, os.ErrExist) {
			return untrustedNow(in.goos, dir)
		}
		return fmt.Errorf("making the folder %s for the program: %w", dir, err)
	}
	in.madeBinDir = true
	if _, err := in.sys.TrustedDir(dir); err != nil {
		if errors.Is(err, ErrUntrusted) {
			return untrustedNow(in.goos, dir)
		}
		return fmt.Errorf("%s: %w", dir, err)
	}
	return nil
}

// macPrivacyWarning (macOS): its privacy protection keeps a service like
// the helper out of these folders (seen on macOS 14: "operation not
// permitted"), though the install, run from Terminal, could make the
// folder there.
func macPrivacyWarning(goos, folder, home string) string {
	if goos != "darwin" {
		return ""
	}
	var places []string
	for _, p := range []string{"Desktop", "Documents", "Downloads", "Library/Mobile Documents", "Library/CloudStorage"} {
		places = append(places, joinPath(goos, home, p))
	}
	places = append(places, "/Volumes")
	for _, p := range places {
		if settings.PathWithin(goos, folder, p) { // case-insensitively, as the Mac's disk
			return fmt.Sprintf("macOS keeps background services such as the HOPS helper out of %s, so it can't see the scripts in %s. "+
				"To use another folder (such as ~/HOPS actions), install the helper again with it (Settings › HOPS helpers › Add a computer › Options). "+
				"To keep this one, give "+macBinary+" Full Disk Access in System Settings › Privacy & Security.", p, folder)
		}
	}
	return ""
}

// looseWarning checks folder and each folder above it (Windows) and
// words the first that other accounts can change. A check that fails is
// said too, never taken as "fine".
func looseWarning(sys Sys, folder, accountSID string) string {
	for p := folder; ; {
		why, err := sys.LooseWhy(p, p == folder, accountSID)
		if err != nil {
			return fmt.Sprintf("Whether other accounts can change '%s' couldn't be checked: %v.", p, err)
		}
		if why != "" {
			return looseText(p, why)
		}
		parent := winParent(p)
		if parent == p {
			return ""
		}
		p = parent
	}
}

// winParent is the folder above a Windows path; a drive's root (C:\) is
// its own.
func winParent(p string) string {
	d := windowsDir(strings.TrimRight(p, `\`))
	if len(d) == 2 && d[1] == ':' {
		d += `\`
	}
	return d
}

func joinLines(a, b string) string {
	if a == "" {
		return b
	}
	return a + "\n" + b
}

// copyBinary puts this program at the install path, through a temporary
// copy beside it renamed over the old one. On Windows the old program
// may take a moment to be let go after its task stops.
func (in *installer) copyBinary(self string) error {
	dst := in.local(in.lay.Binary)
	if err := os.MkdirAll(in.local(dirPath(in.goos, in.lay.Binary)), 0o755); err != nil {
		return err
	}
	src, err := os.ReadFile(self)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(in.local(dirPath(in.goos, in.lay.Binary)), ".hops-helper-*.new")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, werr := tmp.Write(src)
	serr := tmp.Sync()
	if err := errors.Join(werr, serr, tmp.Close(), os.Chmod(name, 0o755)); err != nil {
		os.Remove(name)
		return err
	}
	for i := 0; ; i++ {
		err = os.Rename(name, dst)
		if err == nil || in.goos != "windows" || i == 20 {
			break
		}
		in.sys.Sleep(500 * time.Millisecond)
	}
	if err != nil {
		os.Remove(name)
	}
	return err
}

// untrustedNow: a folder the install checked (or found missing) before
// pairing was replaced since by one it can't trust.
func untrustedNow(goos, dir string) error {
	how := "in File Explorer (it asks for administrator permission: click Continue)"
	if goos != "windows" {
		how = "(" + removeLine(goos, dir) + ")"
	}
	return fmt.Errorf("%s isn't a plain folder made by the administrator (it was changed while the install ran, or by someone else); "+
		"nothing was written into it. Delete it %s", dir, how)
}

// undo takes a failed first install back out: the service, the program
// and exactly what it made in the administrator's places (the settings
// folder, its log folder, the group); a settings folder that was there
// before gets its old settings and record back, so no new secret is left.
// The HOPS actions folder is the account's and is left (the message says
// so). Every step is tried; the error names each one that failed, as
// Uninstall does, with the line that removes what it left under it.
func (in *installer) undo(svc Service) error {
	var errs []error
	step := func(what string, err error, line string) {
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w\n  %s", what, err, line))
		}
	}
	step("removing the service", svc.Remove(), removeServiceLine(in.goos))
	if !in.madeSettingsDir {
		restore := func(file string, raw []byte) {
			if raw == nil {
				step("removing "+file, os.RemoveAll(in.local(file)), removeLine(in.goos, file)) // nil if it isn't there
			} else {
				step("putting the old "+file+" back", writeFileAtomic(in.local(file), raw, 0o600), removeLine(in.goos, file))
			}
		}
		if in.wroteSettings {
			restore(in.lay.Settings, in.settingsRaw)
		}
		if in.wroteRecord {
			restore(joinPath(in.goos, in.lay.SettingsDir, installRecordFile), in.recRaw)
		}
		if in.madeState && in.goos == "windows" {
			step("removing the log folder "+in.lay.StateDir, removeFolder(in.goos, in.sys, in.lay.StateDir), removeLine(in.goos, in.lay.StateDir))
		}
	}
	if in.goos != "windows" && !in.hadState { // systemd may have made it
		dir := in.lay.logRoot()
		step("removing the log folder "+dir, removeFolder(in.goos, in.sys, dir), removeLine(in.goos, dir))
	}
	if in.madeGroup {
		step("removing the "+ServiceGroupName+" group", in.sys.RemoveServiceGroup(), removeGroupLine(in.goos))
	}
	binDir := dirPath(in.goos, in.lay.Binary)
	if in.madeBinary {
		step("removing "+in.lay.Binary, removeProgram(in.goos, in.sys, in.lay.Binary), removeLine(in.goos, in.lay.Binary))
		step("removing unused copies of the program from "+binDir, removeTempCopies(in.local(binDir)),
			removeLine(in.goos, joinPath(in.goos, binDir, ".hops-helper-*")))
	}
	if in.madeBinDir || (in.madeBinary && in.goos == "windows") {
		step("removing the folder "+binDir, removeIfEmpty(in.local(binDir)), removeEmptyLine(in.goos, binDir))
	}
	if in.madeSettingsDir {
		dir := in.lay.SettingsDir
		step("removing the settings folder "+dir, removeFolder(in.goos, in.sys, dir), removeLine(in.goos, dir))
	}
	return errors.Join(errs...)
}

// The lines a person types (Linux, macOS: with sudo; Windows: in PowerShell
// as administrator) to remove what a step couldn't.

func removeServiceLine(goos string) string {
	switch goos {
	case "windows":
		return `schtasks /End /TN "` + taskName + `"; schtasks /Delete /TN "` + taskName + `" /F`
	case "darwin":
		return "sudo launchctl bootout " + launchdTarget + "; sudo rm -f " + launchdPlistPath
	}
	return "sudo systemctl disable --now " + unitName + "; sudo rm -f " + systemdUnitPath + "; sudo systemctl daemon-reload"
}

func removeGroupLine(goos string) string {
	if goos == "darwin" {
		return "sudo dseditgroup -o delete " + ServiceGroupName
	}
	return "sudo groupdel " + ServiceGroupName
}

// removeLine removes the file or folder p. A * at its end stands for the
// rest of a name, so it is outside a shell's quotes.
func removeLine(goos, p string) string {
	if goos == "windows" {
		return "Remove-Item -Recurse -Force " + psQuote(p)
	}
	if dir, name := path.Split(p); strings.HasSuffix(name, "*") {
		return "sudo rm -r " + shQuote(path.Clean(dir)) + "/" + name
	}
	return "sudo rm -r " + shQuote(p)
}

// removeEmptyLine removes the folder p, never with something in it unasked.
func removeEmptyLine(goos, p string) string {
	if goos == "windows" {
		return "Remove-Item " + psQuote(p)
	}
	return "sudo rmdir " + shQuote(p)
}

// shQuote is a shell's single-quoted word.
func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// samePath reports whether a (this program) is the installed program b.
func samePath(goos, a, b string) bool {
	norm := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			p = r
		}
		return p
	}
	a, b = norm(a), norm(b)
	if goos == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// Uninstall stops and removes the service, the program, the settings, the
// helper's log folder and (Linux) its group. The HOPS actions folder is
// never touched; the message ends with its path. Every step is tried and
// every failure reported. A settings folder the administrator didn't make
// is left alone and named.
func Uninstall(sys Sys) (Result, error) {
	var res Result
	goos := sys.GOOS()
	if !supported(goos) {
		return res, fmt.Errorf("This HOPS helper can't uninstall a service on %s.", goos)
	}
	if !sys.Privileged() {
		if goos == "windows" {
			return res, errors.New(unAdminText)
		}
		return res, errors.New(unSudoText)
	}
	lay, err := layoutFor(goos, sys)
	if err != nil {
		return res, errors.New(UninstallFailedText + err.Error())
	}
	res.Binary, res.Settings = lay.Binary, lay.Settings
	var errs []error

	svc, serr := sys.Service()
	if serr != nil && !errors.Is(serr, ErrNoSystemd) {
		errs = append(errs, fmt.Errorf("finding the service manager: %w", serr))
	}
	_, berr := os.Stat(sys.Local(lay.Binary))
	hasSettings, terr := sys.TrustedDir(lay.SettingsDir)
	_, lerr := os.Stat(sys.Local(lay.logRoot()))
	if svc != nil {
		// Removed even if its files are gone; nothing to do if it isn't there.
		if err := svc.Remove(); err != nil {
			errs = append(errs, fmt.Errorf("removing the service: %w", err))
		}
	}
	_, sterr := os.Lstat(sys.Local(lay.Stage))
	hasStage := lay.Stage != "" && sterr == nil
	if errors.Is(berr, os.ErrNotExist) && !hasStage && !hasSettings && terr == nil && errors.Is(lerr, os.ErrNotExist) && len(errs) == 0 {
		res.StillListed = true
		res.Text = notInstalledTxt + "\n" + fmt.Sprintf(notAskedText, "nothing of the HOPS helper is here to ask with")
		return res, nil
	}
	var rec installRecord
	var recErr error
	var prev settings.Settings
	notAsked := "its settings weren't there" // why HOPS can't be asked, when it can't
	switch {
	case errors.Is(terr, ErrUntrusted):
		notAsked = "its settings folder isn't the administrator's, so what is in it wasn't used"
		errs = append(errs, fmt.Errorf("%s was left: it isn't a folder the administrator made, so delete it yourself", lay.SettingsDir))
	case terr != nil:
		notAsked = "its settings couldn't be checked"
		errs = append(errs, fmt.Errorf("%s: %w", lay.SettingsDir, terr))
	case hasSettings:
		// Read before they go: the folder, and the link HOPS is asked to
		// drop below.
		p, problem, err := oldSettings(sys.Local(lay.Settings))
		if err == nil {
			prev = p
			res.Folder = prev.Folder
		}
		switch {
		case err != nil || problem != "":
			notAsked = "its settings couldn't be read"
		default:
			notAsked = "it had no link to HOPS in its settings"
		}
		rec, _, recErr = readRecord(sys.Local(joinPath(goos, lay.SettingsDir, installRecordFile)))
		if rerr := removeFolder(goos, sys, lay.SettingsDir); rerr != nil {
			errs = append(errs, fmt.Errorf("removing the settings folder %s: %w", lay.SettingsDir, rerr))
		}
	}
	// The log folder (Linux, macOS; on Windows it went with the settings). It is
	// the account's, but its parent is root's, so removing it (never
	// following links) can't reach anything else.
	if err := os.RemoveAll(sys.Local(lay.logRoot())); err != nil {
		errs = append(errs, fmt.Errorf("removing the log folder %s: %w", lay.logRoot(), err))
	}
	// The group goes only if the install made it.
	if rec.CreatedGroup {
		if err := sys.RemoveServiceGroup(); err != nil {
			errs = append(errs, fmt.Errorf("removing the %s group: %w", ServiceGroupName, err))
		}
	} else if recErr != nil && goos != "windows" {
		if _, _, exists, err := sys.ServiceGroup(); exists || err != nil {
			errs = append(errs, fmt.Errorf("removing the %s group: it may still be here, as the record of whether the install made it couldn't be read. "+
				"If you didn't make that group yourself, type this line to remove it:\n  %s", ServiceGroupName, removeGroupLine(goos)))
		}
	}
	// install.sh's root folder for checking downloads (root's; a link in
	// its place is removed, not followed).
	if hasStage {
		if err := os.RemoveAll(sys.Local(lay.Stage)); err != nil {
			errs = append(errs, fmt.Errorf("removing %s: %w", lay.Stage, err))
		}
	}

	// L15: HOPS is asked to drop the computer (it does only for one that
	// never linked), and the person is told whether it still lists it.
	// Every uninstall ends with a word on it.
	var listed string
	if prev.HOPS != "" && prev.HelperID != "" && prev.Secret != "" {
		listed = unpairWord(sys, prev, &res)
	} else {
		res.StillListed = true
		listed = fmt.Sprintf(notAskedText, notAsked)
	}

	res.Text = "The HOPS helper is uninstalled."
	if res.Folder != "" {
		res.Text = UninstalledText + res.Folder
	}
	later := "" // said whether or not another step failed
	if berr == nil {
		self, _ := sys.Self()
		if goos == "windows" && self != "" && samePath(goos, self, sys.Local(lay.Binary)) {
			goes, err := removeAtRestart(sys.Local(lay.Binary), sys.RemoveAtRestart)
			if err != nil {
				errs = append(errs, err)
			}
			if goes {
				later = "\nThe HOPS helper's program goes when this computer next restarts."
			}
		} else if err := removeProgram(goos, sys, lay.Binary); err != nil {
			errs = append(errs, fmt.Errorf("removing %s: %w", lay.Binary, err))
		} else if goos == "windows" {
			if err := cleanInstallFolder(sys.Local(dirPath(goos, lay.Binary))); err != nil {
				errs = append(errs, fmt.Errorf("removing %s: %w", dirPath(goos, lay.Binary), err))
			}
		}
	}
	if goos == "darwin" {
		// The program's own folder, once empty (anything else in it is kept).
		os.Remove(sys.Local(dirPath(goos, lay.Binary)))
	}
	if len(errs) > 0 {
		res.Text = ""
		return res, errors.New(joinLines(UninstallFailedText+errors.Join(errs...).Error()+later, listed))
	}
	res.Text += later + "\n\n" + listed
	return res, nil
}

// removeFolder deletes the folder dir and what is in it. On Windows the
// stopped helper may hold its log for a moment.
func removeFolder(goos string, sys Sys, dir string) error {
	for i := 0; ; i++ {
		err := os.RemoveAll(sys.Local(dir))
		if err == nil || goos != "windows" || i == 20 {
			return err
		}
		sys.Sleep(500 * time.Millisecond)
	}
}

// removeProgram deletes the installed program. On Windows a program that was
// just stopped may be held for a moment.
func removeProgram(goos string, sys Sys, binary string) error {
	for i := 0; ; i++ {
		err := os.Remove(sys.Local(binary))
		if err == nil || errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if goos != "windows" || i == 20 {
			return err
		}
		sys.Sleep(500 * time.Millisecond)
	}
}

// unpairWord asks HOPS to drop the computer (it does only for one that never
// linked) and words the answer: "no longer lists" only on HOPS's success,
// "doesn't know" when HOPS refuses the pairing as removed.
func unpairWord(sys Sys, prev settings.Settings, res *Result) string {
	progress(tellingHOPSText)
	uerr := sys.Unpair(prev.HOPS, prev.HelperID, prev.Secret)
	if uerr == nil {
		return unlistedText
	}
	if errors.Is(uerr, link.ErrNotKnown) {
		// HOPS refused exactly this pairing as removed (the usual order:
		// Remove from HOPS in Settings, then uninstall). It isn't listed,
		// and a copy of the pairing doesn't work.
		return forgottenText
	}
	res.StillListed = true
	switch {
	case errors.Is(uerr, link.ErrEstablished):
		return stillListedText
	case errors.Is(uerr, link.ErrUnreachable):
		why := link.UnreachableWords(uerr)
		if why == "" {
			why = strings.TrimPrefix(uerr.Error(), link.ErrUnreachable.Error()+" at \""+prev.HOPS+"\": ")
		}
		return fmt.Sprintf("Couldn't reach HOPS at \"%s\": %s %s", prev.HOPS, sentence(why), mayListText)
	}
	return fmt.Sprintf("%s (Asking HOPS failed: %s)", mayListText, sentence(uerr.Error()))
}
