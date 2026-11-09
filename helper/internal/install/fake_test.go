package install

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/link"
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
	accounts map[string]Account
	root     string
	self     string // this program (a path on this disk)
	svc      *fakeService
	svcErr   error

	pairID, pairSecret string
	pairErr            error
	pairs              []pairCall

	version    string // what the installed program says it is
	chowns     map[string]string
	secured    map[string]string
	removeLate []string
	selfIsBin  bool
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
	neverRuns  bool
}

func (f *fakeService) Install(spec ServiceSpec) error {
	if f.installErr != nil {
		return f.installErr
	}
	f.installs = append(f.installs, spec)
	f.running = !f.neverRuns
	return nil
}
func (f *fakeService) Stop() error            { f.stops++; f.running = false; return nil }
func (f *fakeService) Remove() error          { f.removes++; f.running = false; return nil }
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

// windowsBox is a Windows target: the elevated token is DESKTOP\admin.
func windowsBox(t *testing.T) *fakeSys {
	f := newFake(t, "windows")
	f.priv, f.current = true, `DESKTOP\admin`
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
		chowns: map[string]string{}, secured: map[string]string{}}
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
func (f *fakeSys) Chown(p string, a Account) error    { f.chowns[p] = a.Name; return nil }
func (f *fakeSys) Secure(dir string, a Account) error { f.secured[dir] = a.Name; return nil }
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
func (f *fakeSys) Version(binary string) (string, error) { return f.version, nil }
func (f *fakeSys) RemoveLater(binary, msg string) error {
	f.removeLate = append(f.removeLate, binary, msg)
	return nil
}
func (f *fakeSys) Sleep(time.Duration) {}

func (f *fakeSys) binary() string {
	if f.goos == "windows" {
		return `C:\Program Files\HOPS helper\hops-helper.exe`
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
