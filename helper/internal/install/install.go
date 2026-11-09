// Package install sets the HOPS helper up on a target computer as a
// start-at-boot service that runs as the account that ran the install, and
// pairs it with HOPS; Uninstall removes it again but keeps the HOPS
// actions folder.
//
//   - Linux: run with sudo. Program /usr/local/bin/hops-helper, settings
//     /etc/hops-helper/settings.json (folder and file owned by the account,
//     readable by it alone), a systemd system unit with User= the account
//     (SUDO_USER).
//   - Windows: run as administrator. Program %ProgramFiles%\HOPS
//     helper\hops-helper.exe, settings %ProgramData%\HOPS helper\ (only the
//     account, SYSTEM and Administrators may open it), a scheduled task at
//     startup running as the account with S4U (no password kept). The
//     account is the one install.ps1 was started by (--account), not the
//     elevated one.
//
// The service runs "hops-helper run --settings <that file>", so it never
// depends on the account's HOME or profile folders.
//
// Everything the OS does goes through Sys; tests use a fake, so they never
// install a service or touch the real system.
package install

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/link"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/settings"
)

// Options are the install line's: HOPS's address for helpers and the
// one-time pairing code (both omitted by an update of a paired helper), the
// HOPS actions folder (omitted: the one in use, else the default), AsRoot
// (Linux: let scripts run as root when no sudo user is known) and Account
// (Windows: the signed-in account that started the install, passed by
// install.ps1 before it elevates). Version is this program's.
type Options struct {
	HOPS, Code, Folder string
	AsRoot             bool
	Account            string
	Version            string
}

// Result says what an install or uninstall did. Text is the message for
// the person.
type Result struct {
	Account  string // the account scripts run as
	Folder   string // the HOPS actions folder
	Binary   string // the installed program
	Settings string // the settings file
	HOPS     string // the HOPS it is linked to
	Replaced string // the version of the program this install replaced
	Example  string // the example script, when this install put one there
	Warning  string // something to tell although it worked
	Later    bool   // Windows: the program is deleted once this one exits
	Text     string
}

// Account is a user account on the target.
type Account struct {
	Name     string // as the service manager takes it: "jo"; Windows "DESKTOP\jo"
	UID, GID int    // Linux
	SID      string // Windows
	Home     string
	Folder   string // the account's default HOPS actions folder
}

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
	LookupAccount(name string) (Account, error)
	Self() (string, error)
	Hostname() (string, error)
	// ProgramDirs: Windows' Program Files and ProgramData folders.
	ProgramDirs() (programFiles, programData string, err error)
	// Local is where the target's path p is on this disk: p itself,
	// except in tests.
	Local(p string) string
	// Chown gives p to the account (Linux; nothing on Windows).
	Chown(p string, a Account) error
	// Secure makes the settings folder the account's alone (Linux: owned
	// by it, mode 0700; Windows: only it, SYSTEM and Administrators).
	Secure(dir string, a Account) error
	// Service is the service manager: ErrNoSystemd on Linux without it.
	Service() (Service, error)
	Pair(hops, code string, hello link.Hello) (helperID, secret string, err error)
	// Version runs binary --version.
	Version(binary string) (string, error)
	// RemoveLater deletes binary (and its folder) once this program has
	// exited, then shows finalMsg (Windows, where a running program can't
	// delete itself).
	RemoveLater(binary, finalMsg string) error
	Sleep(d time.Duration)
}

// Messages.
const (
	needsSudoText   = "Run this line with sudo (it sets up a service that starts at boot)."
	needsAdminText  = "Run this as administrator (it sets up a task that starts when Windows starts). The install line from HOPS asks for this itself."
	unSudoText      = "Run this line with sudo (it removes the HOPS helper's service)."
	unAdminText     = "Run this as administrator (it removes the HOPS helper's startup task)."
	rootText        = "There is no sudo user, so scripts would run as root. To allow that, run the install line again with --as-root at its end; otherwise run it with sudo from your own account."
	noCodeText      = "This install line has no pairing code, and the HOPS helper on this computer isn't linked to a HOPS yet. Get a line in HOPS: Settings › HOPS helpers › Add a computer."
	otherHOPSText   = "This HOPS helper is linked to a different HOPS (%s). To link it to %s, use an install line with a pairing code from that HOPS: Settings › HOPS helpers › Add a computer."
	pairedLeftText  = " HOPS has already added this computer: remove it there (Settings › HOPS helpers) and get a new line."
	notRunningText  = "The HOPS helper isn't running now."
	notInstalledTxt = "The HOPS helper isn't installed on this computer, so there was nothing to remove."
	// UninstalledText is followed by the folder's path.
	UninstalledText = "The HOPS helper is uninstalled. Your HOPS actions folder was kept: "
	// UninstallFailedText is followed by what went wrong.
	UninstallFailedText = "The HOPS helper couldn't be fully uninstalled: "
	installFailedText   = "The HOPS helper couldn't be installed: "
)

// startWait is how long Install waits for the service to be running.
const (
	startSettle = 2 * time.Second
	startTries  = 4
)

// layout is where the helper's files go on goos.
type layout struct {
	Binary, SettingsDir, Settings string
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
		}, nil
	}
	return layout{Binary: "/usr/local/bin/hops-helper", SettingsDir: "/etc/hops-helper",
		Settings: "/etc/hops-helper/settings.json"}, nil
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
		return len(p) >= 3 && p[1] == ':' && p[2] == '\\' || strings.HasPrefix(p, `\\`)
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

func unsupported(goos string) error {
	return fmt.Errorf("This HOPS helper can't install itself as a service on %s yet. Nothing was installed.", goos)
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
				return Account{}, errors.New(rootText)
			}
			name = "root"
		}
	}
	a, err := sys.LookupAccount(name)
	if err != nil {
		return Account{}, fmt.Errorf("%sthe account %q: %w", installFailedText, name, err)
	}
	return a, nil
}

// oldSettings reads the settings an earlier install left (empty if none).
func oldSettings(file string) (settings.Settings, string, error) {
	if _, err := os.Stat(file); errors.Is(err, os.ErrNotExist) {
		return settings.Settings{}, "", nil
	}
	st, err := settings.Open(file)
	if err != nil {
		return settings.Settings{}, "", err
	}
	return st.Get(), st.Problem(), nil
}

// Install installs the helper as a start-at-boot service, or updates one
// installed earlier (keeping its pairing and folder unless the line gives
// new ones), and starts it. It checks everything it can, then pairs with
// HOPS, and only then writes anything: a refused code, a missing service
// manager or a missing sudo leaves the computer as it was.
func Install(o Options, sys Sys) (Result, error) {
	var res Result
	goos := sys.GOOS()
	if goos != "linux" && goos != "windows" {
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
	svc, err := sys.Service()
	if err != nil {
		return res, err
	}
	lay, err := layoutFor(goos, sys)
	if err != nil {
		return res, fmt.Errorf("%s%w", installFailedText, err)
	}
	res.Account, res.Binary, res.Settings = acct.Name, lay.Binary, lay.Settings

	prev, problem, err := oldSettings(sys.Local(lay.Settings))
	if err != nil {
		return res, fmt.Errorf("%s%w", installFailedText, err)
	}
	if problem != "" {
		res.Warning = problem
	}
	linked := prev.HOPS != "" && prev.HelperID != "" && prev.Secret != ""
	hops := strings.TrimRight(strings.TrimSpace(o.HOPS), "/")
	code := strings.TrimSpace(o.Code)
	switch {
	case code != "" && hops == "":
		return res, errors.New(installFailedText + "the install line has a pairing code but no HOPS address (--hops).")
	case code == "" && !linked:
		return res, errors.New(noCodeText)
	case code == "" && hops != "" && hops != strings.TrimRight(prev.HOPS, "/"):
		return res, fmt.Errorf(otherHOPSText, prev.HOPS, hops)
	}

	folder := strings.TrimSpace(o.Folder)
	switch {
	case folder != "":
		if !absPath(goos, folder) {
			return res, fmt.Errorf("%sthe folder %q must be a full path.", installFailedText, folder)
		}
	case prev.Folder != "":
		folder = prev.Folder
	default:
		folder = acct.Folder
	}
	for _, own := range []string{lay.SettingsDir, dirPath(goos, lay.Binary)} {
		if settings.PathWithin(goos, folder, own) {
			return res, fmt.Errorf("%s%s is the helper's own folder, so it can't be the HOPS actions folder. Choose another with --folder.", installFailedText, folder)
		}
	}
	res.Folder = folder

	self, err := sys.Self()
	if err != nil {
		return res, fmt.Errorf("%sfinding this program: %w", installFailedText, err)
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
		id, secret, err = sys.Pair(hops, code, hello)
		if errors.Is(err, link.ErrCodeInvalid) {
			return res, link.ErrCodeInvalid
		}
		if errors.Is(err, link.ErrUntrustedCert) {
			return res, fmt.Errorf("%v Nothing was installed.", err)
		}
		if err != nil {
			return res, fmt.Errorf("%scouldn't pair with HOPS: %w. Nothing was installed.", installFailedText, err)
		}
		res.HOPS, paired = hops, true
	}

	in := &installer{goos: goos, sys: sys, acct: acct, lay: lay, fresh: !hadBinary && !linked}
	if err := in.write(self, folder, id, secret, res.HOPS, svc, &res); err != nil {
		msg := sentence(installFailedText + err.Error())
		if in.fresh {
			in.undo(svc)
			msg += " Nothing was installed."
			if paired {
				msg += pairedLeftText
			}
		} else if in.stopped {
			msg += " " + notRunningText
		}
		return res, errors.New(msg)
	}
	running, rerr := waitRunning(svc, sys)
	if rerr != nil || !running {
		why := "it isn't running"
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

// sentence ends msg with a full stop.
func sentence(msg string) string {
	if strings.HasSuffix(msg, ".") {
		return msg
	}
	return msg + "."
}

func logHint(goos string, lay layout) string {
	l := joinPath(goos, lay.SettingsDir, "helper.log")
	if goos == "windows" {
		return "Its log is " + l + "."
	}
	return "Its log is " + l + " (and: journalctl -u hops-helper)."
}

// waitRunning gives the service a moment, then checks it is running (and
// stays so past its first seconds).
func waitRunning(svc Service, sys Sys) (bool, error) {
	var (
		ok  bool
		err error
	)
	for i := 0; i < startTries; i++ {
		sys.Sleep(startSettle)
		if ok, err = svc.Running(); ok && err == nil {
			return true, nil
		}
	}
	return ok, err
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
	fmt.Fprintf(&b, " as %s. It starts when this computer starts, and is linked to HOPS at %s.\n", r.Account, r.HOPS)
	if goos != "windows" && r.Account == "root" {
		b.WriteString("Scripts run as root.\n")
	}
	b.WriteString("HOPS actions folder: " + r.Folder)
	if r.Example != "" {
		b.WriteString(" (an example script is in it to try)")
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

	stopped     bool
	madeBinary  bool
	madeDirs    []string // folders made for the HOPS actions folder, outermost first
	madeExample string
}

func (in *installer) local(p string) string { return in.sys.Local(p) }

func (in *installer) write(self, folder, id, secret, hops string, svc Service, res *Result) error {
	// An older helper must not run on while its program is replaced (on
	// Windows a running program can't be).
	if !in.fresh {
		if err := svc.Stop(); err != nil {
			return fmt.Errorf("stopping the HOPS helper that is running: %w", err)
		}
		in.stopped = true
	}

	if !samePath(in.goos, self, in.local(in.lay.Binary)) {
		in.madeBinary = true
		if err := in.copyBinary(self); err != nil {
			return fmt.Errorf("copying the program to %s: %w", in.lay.Binary, err)
		}
	}

	// The settings folder is made the account's alone before the secret
	// goes in.
	dir := in.local(in.lay.SettingsDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("making the settings folder %s: %w", in.lay.SettingsDir, err)
	}
	if err := in.sys.Secure(in.lay.SettingsDir, in.acct); err != nil {
		return fmt.Errorf("making the settings folder %s private to %s: %w", in.lay.SettingsDir, in.acct.Name, err)
	}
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
	if err := in.sys.Chown(in.lay.Settings, in.acct); err != nil {
		return fmt.Errorf("giving %s to %s: %w", in.lay.Settings, in.acct.Name, err)
	}

	// The HOPS actions folder: a folder made now gets the example; one
	// that was already there is the person's (an example they deleted
	// never comes back).
	made, err := in.makeFolder(folder)
	if err != nil {
		return fmt.Errorf("making the HOPS actions folder %s: %w", folder, err)
	}
	ex := examples{goos: in.goos, local: in.local, configDir: in.lay.SettingsDir}
	if made {
		ex.putExample(folder, res)
	} else if pf, ok := ex.pendingExample(); ok {
		// An example whose first write failed is tried again, unless
		// the person has removed that folder since.
		if pf == folder {
			ex.putExample(folder, res)
		} else {
			ex.dropPending()
		}
	}
	if res.Example != "" {
		in.madeExample = res.Example
		if err := in.sys.Chown(res.Example, in.acct); err != nil {
			return fmt.Errorf("giving %s to %s: %w", res.Example, in.acct.Name, err)
		}
	}

	if err := svc.Install(ServiceSpec{Binary: in.lay.Binary, Account: in.acct.Name, SettingsPath: in.lay.Settings}); err != nil {
		return fmt.Errorf("setting up the service: %w", err)
	}
	return nil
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

// makeFolder makes folder (and any missing parents), each given to the
// account. made says the folder itself is new.
func (in *installer) makeFolder(folder string) (made bool, err error) {
	var missing []string
	for p := folder; ; p = dirPath(in.goos, p) {
		if _, err := os.Stat(in.local(p)); err == nil {
			break
		} else if !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
		missing = append([]string{p}, missing...)
		if dirPath(in.goos, p) == p {
			break
		}
	}
	for _, p := range missing {
		if err := os.Mkdir(in.local(p), 0o755); err != nil && !errors.Is(err, os.ErrExist) {
			return false, err
		}
		in.madeDirs = append(in.madeDirs, p)
		if err := in.sys.Chown(p, in.acct); err != nil {
			return false, fmt.Errorf("giving %s to %s: %w", p, in.acct.Name, err)
		}
	}
	st, err := os.Stat(in.local(folder))
	if err != nil {
		return false, err
	}
	if !st.IsDir() {
		return false, errors.New("it isn't a folder")
	}
	return len(missing) > 0, nil
}

// undo takes a failed first install back out: the service, the program,
// the settings, and the example and folders it made (only if empty).
func (in *installer) undo(svc Service) {
	svc.Remove()
	if in.madeBinary {
		os.Remove(in.local(in.lay.Binary))
		if in.goos == "windows" {
			cleanInstallFolder(in.local(dirPath(in.goos, in.lay.Binary)))
		} else {
			removeTempCopies(in.local(dirPath(in.goos, in.lay.Binary)))
		}
	}
	os.RemoveAll(in.local(in.lay.SettingsDir))
	if in.madeExample != "" {
		os.Remove(in.local(in.madeExample))
	}
	for i := len(in.madeDirs) - 1; i >= 0; i-- {
		os.Remove(in.local(in.madeDirs[i]))
	}
}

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

// Uninstall stops and removes the service, the program and the helper's
// settings folder. The HOPS actions folder is never touched; the message
// ends with its path. Every step is tried and every failure reported.
func Uninstall(sys Sys) (Result, error) {
	var res Result
	goos := sys.GOOS()
	if goos != "linux" && goos != "windows" {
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
	_, derr := os.Stat(sys.Local(lay.SettingsDir))
	if svc != nil {
		// Removed even if its files are gone; nothing to do if it isn't there.
		if err := svc.Remove(); err != nil {
			errs = append(errs, fmt.Errorf("removing the service: %w", err))
		}
	}
	if errors.Is(berr, os.ErrNotExist) && errors.Is(derr, os.ErrNotExist) && len(errs) == 0 {
		res.Text = notInstalledTxt
		return res, nil
	}

	if prev, _, err := oldSettings(sys.Local(lay.Settings)); err == nil {
		res.Folder = prev.Folder
	}
	// On Windows the stopped helper may hold its log for a moment.
	var rerr error
	for i := 0; ; i++ {
		rerr = os.RemoveAll(sys.Local(lay.SettingsDir))
		if rerr == nil || goos != "windows" || i == 20 {
			break
		}
		sys.Sleep(500 * time.Millisecond)
	}
	if rerr != nil {
		errs = append(errs, fmt.Errorf("removing the settings folder %s: %w", lay.SettingsDir, rerr))
	}

	final := "The HOPS helper is uninstalled."
	if res.Folder != "" {
		final = UninstalledText + res.Folder
	}
	if berr == nil {
		self, _ := sys.Self()
		if goos == "windows" && self != "" && samePath(goos, self, sys.Local(lay.Binary)) {
			msg := final
			if len(errs) > 0 {
				msg = UninstallFailedText + errors.Join(errs...).Error()
			}
			if err := sys.RemoveLater(lay.Binary, msg); err != nil {
				errs = append(errs, err)
			} else {
				res.Later = true
			}
		} else if err := os.Remove(sys.Local(lay.Binary)); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, fmt.Errorf("removing %s: %w", lay.Binary, err))
		} else if goos == "windows" {
			if err := cleanInstallFolder(sys.Local(dirPath(goos, lay.Binary))); err != nil {
				errs = append(errs, fmt.Errorf("removing %s: %w", dirPath(goos, lay.Binary), err))
			}
		}
	}
	if len(errs) > 0 {
		return res, errors.New(UninstallFailedText + errors.Join(errs...).Error())
	}
	res.Text = final
	if res.Later {
		res.Text = "The HOPS helper's service and settings are removed. Its program is deleted as soon as this command ends; a message will say when that's done."
	}
	return res, nil
}
