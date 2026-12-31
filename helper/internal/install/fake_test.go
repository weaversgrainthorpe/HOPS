package install

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/link"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/settings"
)

// fakeSys is a target computer inside a temporary folder: every path the
// installer uses is mapped under root, and the service manager, accounts,
// ownership and pairing are recorded, never real.
type fakeSys struct {
	t        *testing.T
	goos     string
	priv     bool
	sudo     string
	current  string
	tokenSID string // CurrentSID's answer, when set
	accounts map[string]Account
	root     string
	self     string // this program (a path on this disk)
	svc      *fakeService
	svcErr   error

	pairID, pairSecret string
	pairErr            error
	pairs              []pairCall
	unpairs            []string // "hops id.secret" for each Unpair
	unpairErr          error
	progressAtUnpair   []string // progressLog's last line at each Unpair

	version      string   // what the installed program says it is
	rootDirs     []string // folders MakeRootDir made
	atRestart    []string // what Windows is to delete at the next restart
	atRestartErr error
	selfIsBin    bool

	// What was done as the administrator, and as the account.
	untrusted      map[string]bool   // folders that exist but aren't the administrator's
	gid            int               // the service group's id
	groupMade      int               // times the group was made
	groupExists    bool              // the hops-helper group is there
	groupMembers   []string          // its members
	beforeSecure   func()            // runs just before SecureSettings (a swap)
	midWalk        func(p string)    // runs after each folder walkCreate makes
	loose          map[string]string // folder -> why other accounts may change it
	looseAsked     []string
	groupErr       error
	groupGone      bool // RemoveServiceGroup was called
	groupRemoveErr error
	groupMakeErr   error             // it is made all the same
	secured        map[string]string // settings folder -> account
	securedFile    map[string]int    // settings file -> gid
	state          map[string]string // state folder -> account
	protected      map[string]string // actions folder -> account (Windows)
	asAccount      []string          // "account:folder" for each AccountFolder
	held           int               // folders HoldDir holds now
	holdErr        error             // HoldDir can't look
}

type pairCall struct {
	hops, code string
	hello      link.Hello
}

// fakeService is a service manager that only records.
type fakeService struct {
	installs   []ServiceSpec
	stops      int
	removes    int
	running    bool
	installErr error
	stopErr    error
	removeErr  error
	starts     int
	startErr   error
	neverRuns  bool
	onInstall  func()
}

func (f *fakeService) Install(spec ServiceSpec) error {
	if f.onInstall != nil {
		f.onInstall()
	}
	if f.installErr != nil {
		return f.installErr
	}
	f.installs = append(f.installs, spec)
	f.running = !f.neverRuns
	return nil
}
func (f *fakeService) Stop() error {
	if f.stopErr != nil {
		return f.stopErr
	}
	f.stops++
	f.running = false
	return nil
}
func (f *fakeService) Start() error {
	if f.startErr != nil {
		return f.startErr
	}
	f.starts++
	f.running = !f.neverRuns
	return nil
}
func (f *fakeService) Remove() error {
	if f.removeErr != nil {
		return f.removeErr
	}
	f.removes++
	f.running = false
	return nil
}
func (f *fakeService) Running() (bool, error) { return f.running, nil }

const testHOPS = "http://hops.example.lan:8080"

// linuxBox is a Linux target where jo has run the line with sudo.
func linuxBox(t *testing.T) *fakeSys {
	f := newFake(t, "linux")
	f.priv, f.sudo = true, "jo"
	f.accounts = map[string]Account{
		"jo":   {Name: "jo", UID: 1000, GID: 1000, Home: "/home/jo", Folder: "/home/jo/HOPS actions"},
		"root": {Name: "root", Home: "/root", Folder: "/root/HOPS actions"},
	}
	os.MkdirAll(f.Local("/home/jo"), 0o755)
	for _, d := range []string{"/root", "/etc", "/usr/local/bin"} {
		os.MkdirAll(f.Local(d), 0o755)
	}
	return f
}

// macBox is a Mac where jo has run the line with sudo.
func macBox(t *testing.T) *fakeSys {
	f := newFake(t, "darwin")
	f.priv, f.sudo = true, "jo"
	f.accounts = map[string]Account{
		"jo":   {Name: "jo", UID: 501, GID: 20, Home: "/Users/jo", Folder: "/Users/jo/HOPS actions"},
		"root": {Name: "root", Home: "/var/root", Folder: "/var/root/HOPS actions"},
	}
	for _, d := range []string{"/Users/jo", "/var/root", "/etc", "/usr/local/bin", "/Library/Logs", "/Library/LaunchDaemons", "/Library/Application Support"} {
		os.MkdirAll(f.Local(d), 0o755)
	}
	return f
}

// windowsBox is a Windows target where jo, an administrator, has run the
// line and approved it: the elevated token is DESKTOP\jo.
func windowsBox(t *testing.T) *fakeSys {
	f := newFake(t, "windows")
	f.priv, f.current = true, `DESKTOP\jo`
	f.accounts = map[string]Account{
		`DESKTOP\jo`: {Name: `DESKTOP\jo`, SID: "S-1-5-21-1-2-3-1001", Home: `C:\Users\jo`,
			Folder: `C:\Users\jo\OneDrive\Documents\HOPS actions`},
		`DESKTOP\admin`: {Name: `DESKTOP\admin`, SID: "S-1-5-21-1-2-3-500", Home: `C:\Users\admin`,
			Folder: `C:\Users\admin\Documents\HOPS actions`},
	}
	os.MkdirAll(f.Local(`C:\Users\jo\OneDrive\Documents`), 0o755)
	for _, d := range []string{`C:\Users\admin\Documents`, `C:\Program Files`, `C:\ProgramData`} {
		os.MkdirAll(f.Local(d), 0o755)
	}
	return f
}

func newFake(t *testing.T, goos string) *fakeSys {
	dir := t.TempDir()
	f := &fakeSys{t: t, goos: goos, root: filepath.Join(dir, "target"), svc: &fakeService{},
		pairID: "h-1", pairSecret: "s3cret", version: "3.1.0",
		gid: 990, untrusted: map[string]bool{}, secured: map[string]string{}, securedFile: map[string]int{},
		state: map[string]string{}, protected: map[string]string{}, loose: map[string]string{}}
	f.self = filepath.Join(dir, "download", "hops-helper")
	os.MkdirAll(filepath.Dir(f.self), 0o755)
	os.WriteFile(f.self, []byte("helper 3.2.0"), 0o755)
	os.MkdirAll(f.root, 0o755)
	return f
}

func (f *fakeSys) GOOS() string     { return f.goos }
func (f *fakeSys) Privileged() bool { return f.priv }
func (f *fakeSys) SudoUser() string { return f.sudo }
func (f *fakeSys) CurrentAccount() (string, error) {
	if f.current == "" {
		return "root", nil
	}
	return f.current, nil
}

// CurrentSID is the SID of the elevated token's account (f.current), or
// f.tokenSID when a test sets it.
func (f *fakeSys) CurrentSID() (string, error) {
	if f.tokenSID != "" {
		return f.tokenSID, nil
	}
	if f.goos != "windows" {
		return "", nil
	}
	return f.accounts[f.current].SID, nil
}
func (f *fakeSys) LookupAccount(name string) (Account, error) {
	a, ok := f.accounts[name]
	if !ok {
		return Account{}, errors.New("there is no such account on this computer")
	}
	return a, nil
}
func (f *fakeSys) Self() (string, error) {
	if f.selfIsBin {
		return f.Local(f.binary()), nil
	}
	return f.self, nil
}
func (f *fakeSys) Hostname() (string, error) { return "pi4.example.lan", nil }
func (f *fakeSys) ProgramDirs() (string, string, error) {
	return `C:\Program Files`, `C:\ProgramData`, nil
}

// Local maps the target's path under root: C:\Program Files\x becomes
// root/C/Program Files/x.
func (f *fakeSys) Local(p string) string {
	if f.goos == "windows" {
		p = strings.Replace(p, ":", "", 1)
		p = strings.ReplaceAll(p, `\`, "/")
	}
	return filepath.Join(f.root, filepath.FromSlash(p))
}

// TrustedDir, SecureSettings and PrepareState act like the real ones on a
// handle that follows no link: a link (or a folder marked untrusted) is
// ErrUntrusted, and nothing is done through it.
func (f *fakeSys) TrustedDir(dir string) (bool, error) {
	st, err := os.Lstat(f.Local(dir))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if f.untrusted[dir] || !st.IsDir() {
		return true, ErrUntrusted
	}
	return true, nil
}

func (f *fakeSys) HoldDir(dir string) (func(), bool, error) {
	if f.holdErr != nil {
		return nil, false, f.holdErr
	}
	exists, err := f.TrustedDir(dir)
	if err != nil || !exists {
		return nil, exists, err
	}
	f.held++
	return func() { f.held-- }, true, nil
}

// secureDir makes dir, or checks an existing one.
func (f *fakeSys) secureDir(dir string) (bool, error) {
	if err := os.Mkdir(f.Local(dir), 0o700); err == nil {
		return true, nil
	} else if !errors.Is(err, os.ErrExist) {
		return false, err
	}
	_, err := f.TrustedDir(dir)
	return false, err
}

func (f *fakeSys) ServiceGroup() (int, []string, bool, error) {
	return f.gid, f.groupMembers, f.groupExists, f.groupErr
}
func (f *fakeSys) CreateServiceGroup() (int, error) {
	f.groupMade++
	f.groupExists = true
	return f.gid, f.groupMakeErr
}
func (f *fakeSys) RemoveServiceGroup() error {
	if f.groupRemoveErr != nil {
		return f.groupRemoveErr
	}
	f.groupGone, f.groupExists = true, false
	return nil
}
func (f *fakeSys) SecureSettings(dir string, a Account, gid int) (bool, error) {
	if f.beforeSecure != nil {
		f.beforeSecure()
	}
	if gid != f.gid && f.goos != "windows" {
		f.t.Errorf("settings folder given gid %d", gid)
	}
	created, err := f.secureDir(dir)
	if err == nil {
		f.secured[dir] = a.Name
	}
	return created, err
}
func (f *fakeSys) SecureSettingsFile(file string, gid int) error {
	f.securedFile[file] = gid
	return nil
}
func (f *fakeSys) PrepareState(dir string, a Account) (bool, error) {
	if f.goos == "linux" {
		return false, nil // systemd makes it
	}
	if f.goos == "darwin" {
		// The root-owned log folder above it, with stderr.log.
		os.MkdirAll(f.Local(dirPath(f.goos, dir)), 0o755)
		os.WriteFile(f.Local(joinPath(f.goos, dirPath(f.goos, dir), launchdStderr)), nil, 0o600)
	}
	created, err := f.secureDir(dir)
	if err == nil {
		if created {
			f.state[dir] = "made for " + a.Name
		} else {
			f.state[dir] = "checked"
		}
	}
	return created, err
}

// AccountFolder acts as the account would: like the kernel, it refuses to
// make or write anything that isn't, once links are followed, in the
// account's home (root may write anywhere). A protected folder made now is
// recorded as made with its own ACL.
func (f *fakeSys) AccountFolder(binary string, a Account, folder string, protect bool) (FolderResult, error) {
	f.asAccount = append(f.asAccount, a.Name+":"+folder)
	if binary != f.binary() {
		f.t.Errorf("account step run with %s", binary)
	}
	if a.Name != "root" && f.goos != "windows" && !settings.PathWithin(runtime.GOOS, f.Local(folder), f.Local(a.Home)) {
		return FolderResult{}, fmt.Errorf("mkdir %s: permission denied", folder)
	}
	var makePath func(string) error
	if protect {
		ops := walkOps{
			isDir: func(p string) (bool, error) {
				st, err := os.Lstat(p)
				if errors.Is(err, os.ErrNotExist) {
					return false, nil
				}
				if err != nil {
					return false, err
				}
				if !st.IsDir() {
					return true, errors.New("it isn't a plain folder (a file, link or junction)")
				}
				return true, nil
			},
			make: func(p string, final bool) error {
				if err := os.Mkdir(p, 0o755); err != nil {
					return err
				}
				kind := "parent"
				if final {
					kind = "folder"
				}
				f.protected[f.logical(p)] = kind + " for " + a.Name
				if f.midWalk != nil {
					f.midWalk(p)
				}
				return nil
			},
		}
		makePath = func(p string) error { return walkCreate(p, ops) }
	}
	return prepareFolder(f.goos, f.Local, folder, makePath)
}

func (f *fakeSys) LooseWhy(p string, self bool, _ string) (string, error) {
	f.looseAsked = append(f.looseAsked, p)
	return f.loose[p], nil
}

// logical is the target's path for a path on this disk (Windows fakes).
func (f *fakeSys) logical(local string) string {
	rel, _ := filepath.Rel(f.root, local)
	rel = filepath.ToSlash(rel)
	if f.goos != "windows" {
		return "/" + rel
	}
	drive, rest, _ := strings.Cut(rel, "/")
	return drive + `:\` + strings.ReplaceAll(rest, "/", `\`)
}
func (f *fakeSys) Service() (Service, error) {
	if f.svcErr != nil {
		return nil, f.svcErr
	}
	return f.svc, nil
}
func (f *fakeSys) Pair(hops, code string, hello link.Hello) (string, string, error) {
	f.pairs = append(f.pairs, pairCall{hops, code, hello})
	if f.pairErr != nil {
		return "", "", f.pairErr
	}
	return f.pairID, f.pairSecret, nil
}
func (f *fakeSys) Unpair(hops, id, secret string) error {
	f.unpairs = append(f.unpairs, hops+" "+id+"."+secret)
	last := ""
	if n := len(progressLog); n > 0 {
		last = progressLog[n-1]
	}
	f.progressAtUnpair = append(f.progressAtUnpair, last)
	return f.unpairErr
}
func (f *fakeSys) Version(binary string) (string, error) {
	return f.version, nil
}

// MakeRootDir makes dir as the administrator's (recorded).
func (f *fakeSys) MakeRootDir(dir string) error {
	if err := os.Mkdir(f.Local(dir), 0o755); err != nil {
		return err
	}
	f.rootDirs = append(f.rootDirs, dir)
	return nil
}
func (f *fakeSys) RemoveAtRestart(p string) error {
	if f.atRestartErr != nil {
		return f.atRestartErr
	}
	f.atRestart = append(f.atRestart, p)
	return nil
}
func (f *fakeSys) Sleep(time.Duration) {}

func (f *fakeSys) binary() string {
	switch f.goos {
	case "windows":
		return `C:\Program Files\HOPS helper\hops-helper.exe`
	case "darwin":
		return macBinary
	}
	return "/usr/local/bin/hops-helper"
}

// files lists every file and folder under root (relative), for "nothing
// was written" checks.
func (f *fakeSys) files() []string {
	var out []string
	filepath.Walk(f.root, func(p string, info os.FileInfo, err error) error {
		if err == nil && p != f.root {
			rel, _ := filepath.Rel(f.root, p)
			out = append(out, rel)
		}
		return nil
	})
	return out
}

func (f *fakeSys) exists(p string) bool {
	_, err := os.Stat(f.Local(p))
	return err == nil
}
