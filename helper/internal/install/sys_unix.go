//go:build !windows

package install

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/link"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/runner"
)

type osSys struct{}

// toolDirs are the only folders the system tools root runs (getent,
// groupadd, groupdel, systemctl) are taken from: never PATH, which sudo
// may keep from the account.
var toolDirs = []string{"/usr/sbin", "/usr/bin", "/sbin", "/bin"}

// systemTool is the full path of name in toolDirs (the first that has it
// as a runnable file), or a *noToolError.
func systemTool(name string) (string, error) {
	for _, d := range toolDirs {
		p := filepath.Join(d, name)
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o111 != 0 {
			return p, nil
		}
	}
	return "", &noToolError{name: name, dirs: toolDirs}
}

// OS is the real Sys.
func OS() Sys { return osSys{} }

func (osSys) GOOS() string     { return runtime.GOOS }
func (osSys) Privileged() bool { return os.Geteuid() == 0 }

// SudoUser is who ran sudo (SUDO_USER) or doas (DOAS_USER). These say who
// started this process; they are not settings.
func (osSys) SudoUser() string {
	if u := os.Getenv("SUDO_USER"); u != "" { // config-guard: allow This names who ran sudo; it is process environment, not a setting.
		return u
	}
	return os.Getenv("DOAS_USER") // config-guard: allow This names who ran doas; it is process environment, not a setting.
}

func (osSys) CurrentAccount() (string, error) {
	u, err := user.Current()
	if err != nil {
		return "", err
	}
	return u.Username, nil
}

// CurrentSID: Windows only.
func (osSys) CurrentSID() (string, error) { return "", nil }

// LookupAccount finds name in the account database: Go's own reading of
// /etc/passwd, then getent for accounts from LDAP and the like.
func (osSys) LookupAccount(name string) (Account, error) {
	var uid, gid, home string
	if u, err := user.Lookup(name); err == nil {
		uid, gid, home = u.Uid, u.Gid, u.HomeDir
	} else {
		getent, err := systemTool("getent")
		if err != nil {
			return Account{}, err
		}
		out, gerr := exec.Command(getent, "passwd", name).Output()
		f := strings.Split(strings.TrimSpace(string(out)), ":")
		if gerr != nil || len(f) < 7 {
			return Account{}, fmt.Errorf("there is no such account on this computer")
		}
		uid, gid, home = f[2], f[3], f[5]
	}
	a := Account{Name: name, Home: home}
	var err1, err2 error
	a.UID, err1 = strconv.Atoi(uid)
	a.GID, err2 = strconv.Atoi(gid)
	if err := errors.Join(err1, err2); err != nil {
		return Account{}, fmt.Errorf("its user or group id isn't a number: %w", err)
	}
	if home == "" {
		return Account{}, errors.New("it has no home folder")
	}
	a.Folder = filepath.Join(home, "HOPS actions")
	return a, nil
}

func (osSys) Self() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(p)
}

func (osSys) Hostname() (string, error) { return os.Hostname() }

func (osSys) ProgramDirs() (string, string, error) {
	return "", "", errors.New("there are no Program Files here")
}

func (osSys) Local(p string) string { return p }

// TrustedDir: a real folder (not a link), owned by root, that no one else
// may write to.
func (osSys) TrustedDir(dir string) (bool, error) {
	st, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !st.IsDir() || !ok || sys.Uid != 0 || st.Mode().Perm()&0o022 != 0 {
		return true, ErrUntrusted
	}
	return true, nil
}

// getentGroup looks a group up with one getent call: its id and listed
// members. getent's exit code 2 is "no such group"; any other failure is
// an error, never "no group" or "no members".
func getentGroup(name string) (gid int, members []string, found bool, err error) {
	getent, err := systemTool("getent")
	if err != nil {
		return 0, nil, false, err
	}
	out, err := exec.Command(getent, "group", name).Output()
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 2 {
		return 0, nil, false, nil
	}
	if err != nil {
		return 0, nil, false, fmt.Errorf("getent group %s: %w", name, err)
	}
	f := strings.Split(strings.TrimSpace(string(out)), ":")
	if len(f) < 4 {
		return 0, nil, false, fmt.Errorf("getent group %s: unexpected answer %q", name, strings.TrimSpace(string(out)))
	}
	gid, err = strconv.Atoi(f[2])
	if err != nil {
		return 0, nil, false, fmt.Errorf("getent group %s: the group id %q isn't a number", name, f[2])
	}
	if f[3] != "" {
		members = strings.Split(f[3], ",")
	}
	return gid, members, true, nil
}

// macGroups is the hops-helper group through Directory Services (macOS).
var macGroups = dsGroups{Run: runCommand}

// ServiceGroup looks the hops-helper group up, with its listed members.
func (osSys) ServiceGroup() (int, []string, bool, error) {
	if runtime.GOOS == "darwin" {
		return macGroups.lookup(ServiceGroupName)
	}
	return getentGroup(ServiceGroupName)
}

// CreateServiceGroup makes the hops-helper system group with groupadd
// (macOS: dseditgroup).
func (osSys) CreateServiceGroup() (int, error) {
	if runtime.GOOS == "darwin" {
		return macGroups.create(ServiceGroupName)
	}
	groupadd, err := systemTool("groupadd")
	if err != nil {
		return 0, err
	}
	if out, err := runCommand(groupadd, "--system", ServiceGroupName); err != nil {
		return 0, fmt.Errorf("groupadd: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	gid, _, found, err := getentGroup(ServiceGroupName)
	if err == nil && !found {
		err = errors.New("it was made but can't be found")
	}
	return gid, err
}

func (osSys) RemoveServiceGroup() error {
	if runtime.GOOS == "darwin" {
		return macGroups.remove(ServiceGroupName)
	}
	_, _, found, err := getentGroup(ServiceGroupName)
	if err != nil || !found {
		return err
	}
	groupdel, err := systemTool("groupdel")
	if err != nil {
		return err
	}
	if out, err := runCommand(groupdel, ServiceGroupName); err != nil {
		return fmt.Errorf("groupdel: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// SecureSettings: root:hops-helper, 0750. The folder is made here, or an
// existing one is checked (a real folder, not a link, owned by root; /etc
// is root's alone, so it can't be swapped after).
func (s osSys) SecureSettings(dir string, _ Account, gid int) (bool, error) {
	created := false
	if err := os.Mkdir(dir, 0o700); err == nil {
		created = true
	} else if !errors.Is(err, os.ErrExist) {
		return false, err
	}
	if _, err := s.TrustedDir(dir); err != nil {
		return created, err
	}
	if err := os.Lchown(dir, 0, gid); err != nil {
		return created, err
	}
	return created, os.Chmod(dir, 0o750)
}

// SecureSettingsFile: root:hops-helper, 0640.
func (osSys) SecureSettingsFile(file string, gid int) error {
	if err := os.Lchown(file, 0, gid); err != nil {
		return err
	}
	return os.Chmod(file, 0o640)
}

// PrepareState: on Linux nothing; the unit's StateDirectory= has systemd
// make it, owned by the account. On macOS (launchd has no such thing) it
// is made here: its parent, the log folder in /Library/Logs, is root's
// (root:wheel 0755) and holds launchd's stderr.log, which is the
// account's file (so launchd can open it whether as root or as the
// account) but can't be swapped for a link, as only root may change that
// folder. The state folder in it is the account's, 0700. An existing one
// (a real folder, never a link) is given to the account again, and
// anything in it another account owns (an earlier install's log) is
// removed: it is never chowned, as a file there may be a hard link to one
// of root's.
func (osSys) PrepareState(dir string, a Account) (bool, error) {
	if runtime.GOOS != "darwin" {
		return false, nil
	}
	madeRoot, err := prepareLogRoot(filepath.Dir(dir), filepath.Base(dir), a)
	if err != nil {
		return madeRoot, err
	}
	made, err := prepareAccountDir(dir, a)
	return madeRoot || made, err
}

// prepareLogRoot makes dir root's (root:wheel 0755), keeps in it only the
// state folder (named state, a real folder) and stderr.log, and makes
// stderr.log a fresh file of the account's unless it already is a plain,
// single-linked one of the account's.
func prepareLogRoot(dir, state string, a Account) (bool, error) {
	parent := filepath.Dir(dir)
	if exists, err := trustedParent(parent); err != nil || !exists {
		if err == nil {
			err = os.ErrNotExist
		}
		return false, fmt.Errorf("%s: %w", parent, err)
	}
	created := false
	if err := os.Mkdir(dir, 0o755); err == nil {
		created = true
	} else if !errors.Is(err, os.ErrExist) {
		return false, err
	}
	st, err := os.Lstat(dir)
	if err != nil {
		return created, err
	}
	if !st.IsDir() {
		return created, ErrUntrusted
	}
	// From here on only root may add, remove or rename what is in it.
	if err := chownRoot(dir); err != nil {
		return created, err
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		return created, err
	}
	// An ACL entry left on a folder taken over (one that lets the account
	// add or delete in it) would undo the mode: every entry goes.
	if err := clearACL(dir); err != nil {
		return created, fmt.Errorf("the access list (ACL) on %s couldn't be cleared, so it can't be made root's alone: %w. Remove it (sudo rm -r '%s'), then run this command again", dir, err, dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return created, err
	}
	stderr := filepath.Join(dir, launchdStderr)
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		info, err := os.Lstat(p)
		if err != nil {
			return created, err
		}
		sys, _ := info.Sys().(*syscall.Stat_t)
		switch {
		case e.Name() == state && info.IsDir():
			continue
		case e.Name() == launchdStderr && info.Mode().IsRegular() && sys != nil && int(sys.Uid) == a.UID && sys.Nlink == 1:
			continue
		}
		if err := os.RemoveAll(p); err != nil {
			return created, err
		}
	}
	f, err := os.OpenFile(stderr, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if errors.Is(err, os.ErrExist) {
		return created, nil // the account's own, kept above
	}
	if err != nil {
		return created, err
	}
	defer f.Close()
	return created, f.Chown(a.UID, a.GID)
}

// chownRoot gives a folder to root:wheel without following a link (a test
// that isn't root replaces it).
var chownRoot = func(p string) error { return os.Lchown(p, 0, 0) }

// clearACL removes every ACL entry from a folder (macOS: chmod -N); a
// test replaces it.
var clearACL = func(p string) error {
	if out, err := runCommand("/bin/chmod", "-N", p); err != nil {
		return fmt.Errorf("chmod -N: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// trustedParent checks the state folder's parent (a test replaces it).
var trustedParent = func(dir string) (bool, error) { return (osSys{}).TrustedDir(dir) }

// prepareAccountDir makes dir the account's (see PrepareState). Its parent
// must be root's alone, so nothing can be swapped in while this runs.
func prepareAccountDir(dir string, a Account) (bool, error) {
	parent := filepath.Dir(dir)
	if exists, err := trustedParent(parent); err != nil || !exists {
		if err == nil {
			err = os.ErrNotExist
		}
		return false, fmt.Errorf("%s: %w", parent, err)
	}
	created := false
	if err := os.Mkdir(dir, 0o700); err == nil {
		created = true
	} else if !errors.Is(err, os.ErrExist) {
		return false, err
	}
	st, err := os.Lstat(dir)
	if err != nil {
		return created, err
	}
	if !st.IsDir() {
		return created, ErrUntrusted
	}
	if err := os.Lchown(dir, a.UID, a.GID); err != nil {
		return created, err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return created, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return created, err
	}
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		info, err := os.Lstat(p)
		if err != nil {
			return created, err
		}
		if sys, ok := info.Sys().(*syscall.Stat_t); ok && int(sys.Uid) == a.UID {
			continue
		}
		if err := os.RemoveAll(p); err != nil {
			return created, err
		}
	}
	return created, nil
}

// AccountFolder runs "binary account-folder" as the account: its own user
// and group ids and groups, HOME its home, from /. Root itself (an
// --as-root install) does it here.
func (osSys) AccountFolder(binary string, a Account, folder string, retry []string, _ bool) (FolderResult, error) {
	if a.UID == 0 {
		return prepareFolder(runtime.GOOS, func(p string) string { return p }, folder, retry, nil)
	}
	var ids []string
	if u, err := user.LookupId(strconv.Itoa(a.UID)); err == nil {
		ids, _ = u.GroupIds()
	}
	groups, dropped := groupsFor(runtime.GOOS, a.GID, ids)
	fr, err := runAccountFolder(accountCommand(binary, a, groups, folder, retry))
	if err != nil && len(dropped) > 0 {
		var names []string
		for _, g := range dropped {
			if gr, gerr := user.LookupGroupId(strconv.Itoa(int(g))); gerr == nil {
				names = append(names, gr.Name)
			} else {
				names = append(names, strconv.Itoa(int(g)))
			}
		}
		err = fmt.Errorf("%w (macOS let this step have only %s's first %d groups, not %s)", err, a.Name, macMaxGroups, strings.Join(names, ", "))
	}
	return fr, err
}

// groupsFor is the account's group list for the folder step: its own group
// first, then the others from ids. On macOS at most macMaxGroups are kept;
// dropped lists the rest.
func groupsFor(goos string, gid int, ids []string) (groups, dropped []uint32) {
	groups = []uint32{uint32(gid)}
	for _, g := range ids {
		if n, err := strconv.Atoi(g); err == nil && n != gid {
			groups = append(groups, uint32(n))
		}
	}
	if goos == "darwin" && len(groups) > macMaxGroups {
		groups, dropped = groups[:macMaxGroups], groups[macMaxGroups:]
	}
	return groups, dropped
}

// macMaxGroups is macOS's setgroups limit (NGROUPS_MAX): an admin account
// is often in more groups than that, and setgroups then fails the start
// ("invalid argument"). The account's own group comes first and is kept;
// making a folder in its home needs no other.
const macMaxGroups = 16

// LooseWhy: Linux and macOS make the folder as the account; nothing to
// warn of.
func (osSys) LooseWhy(string, bool, string) (string, error) { return "", nil }

// accountCommand is the child that makes the folder as the account, in a
// new session with no controlling terminal (so nothing running as the
// account can reach the administrator's terminal through it).
func accountCommand(binary string, a Account, groups []uint32, folder string, retry []string) *exec.Cmd {
	cmd := exec.Command(binary, accountFolderArgs(folder, retry)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Credential: &syscall.Credential{
		Uid: uint32(a.UID), Gid: uint32(a.GID), Groups: groups}}
	cmd.Env = []string{"HOME=" + a.Home, "USER=" + a.Name, "LOGNAME=" + a.Name, "PATH=/usr/bin:/bin"}
	cmd.Dir = "/"
	return cmd
}

// Service is systemd, when it is this computer's service manager (its
// systemctl is there and it is running as the init system); on macOS it
// is launchd.
func (osSys) Service() (Service, error) {
	if runtime.GOOS == "darwin" {
		return &launchd{PlistPath: launchdPlistPath, Launchctl: "/bin/launchctl", Run: runCommand, Sleep: time.Sleep}, nil
	}
	if runtime.GOOS != "linux" {
		return nil, unsupported(runtime.GOOS)
	}
	if st, err := os.Stat("/run/systemd/system"); err != nil || !st.IsDir() {
		return nil, ErrNoSystemd
	}
	// systemd runs, so a systemctl that isn't in the system's folders is
	// an error, not "no systemd".
	ctl, err := systemTool("systemctl")
	if err != nil {
		return nil, err
	}
	return &systemd{UnitPath: systemdUnitPath, Systemctl: ctl, Run: runCommand}, nil
}

func (osSys) Pair(hops, code string, hello link.Hello) (string, string, error) {
	return link.Pair(context.Background(), hops, code, hello)
}

func (osSys) Unpair(hops, helperID, secret string) error {
	return link.Unpair(context.Background(), hops, helperID, secret)
}

func (osSys) Version(binary string) (string, error) { return programVersion(binary) }

// StopLeftRuns: on macOS, the record in the state folder is read without
// following a link (it is in the account's folder), and only processes of
// the folder's owner are ever stopped, so a forged record can at most stop
// what the account itself could. On Linux systemd ended them already.
func (osSys) StopLeftRuns(stateDir string) (string, error) {
	procs := runner.SystemProcs()
	if procs == nil {
		return "", nil
	}
	st, err := os.Lstat(stateDir)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !st.IsDir() || !ok {
		return "", nil
	}
	raw, err := readNoFollow(filepath.Join(stateDir, runner.LedgerFile), 1<<20)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading %s: %w", runner.LedgerFile, err)
	}
	l, err := runner.ReadLedger(raw)
	if err != nil {
		return "", fmt.Errorf("%s is damaged (%v), so scripts it names weren't checked", runner.LedgerFile, err)
	}
	owner := sys.Uid
	res := runner.Sweep(l, procs, func(uid uint32) bool { return uid == owner }, time.Sleep)
	if len(res.Left) > 0 {
		return "", errors.New(res.Text())
	}
	return res.Text(), nil
}

// readNoFollow reads a plain file of at most max bytes, refusing a link
// (or a FIFO, which would hang the read).
func readNoFollow(p string, max int64) ([]byte, error) {
	f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New("it isn't a plain file")
	}
	return io.ReadAll(io.LimitReader(f, max))
}

// MakeRootDir: dir, root:wheel 0755 (made with umask, then set). One
// already there is os.ErrExist.
func (osSys) MakeRootDir(dir string) error {
	if err := os.Mkdir(dir, 0o755); err != nil {
		return err
	}
	return errors.Join(os.Lchown(dir, 0, 0), os.Chmod(dir, 0o755))
}

func (osSys) RemoveLater(string, string) error {
	return errors.New("removing a program later is only needed on Windows")
}

func (osSys) Sleep(d time.Duration) { time.Sleep(d) }
