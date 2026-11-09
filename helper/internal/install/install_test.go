package install

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/instance"
)

// fakeSys stands in for the OS: Start "runs" a helper in this process (it
// takes the lock and writes the run file, answering hello from a test
// server), and Signal "ends" it by giving the lock back.
type fakeSys struct {
	t         *testing.T
	configDir string
	folder    string
	version   string           // what the started helper reports
	noStart   bool             // Start succeeds but no helper comes up
	stubborn  bool             // the helper ignores the polite stop
	deaf      bool             // the helper ignores every stop
	fail      map[string]error // step name -> error to return
	later     bool             // RemoveTarget hands removal (and the message) to a later process

	finalMsg string

	mu       sync.Mutex
	calls    []string
	lock     *instance.Lock
	srv      *httptest.Server
	nextPID  int
	removed  []string
	started  bool
	registry map[string]string
}

func (f *fakeSys) record(s string) {
	f.mu.Lock()
	f.calls = append(f.calls, s)
	f.mu.Unlock()
}

func (f *fakeSys) Enable(exe string) error { f.record("enable " + exe); return f.fail["enable"] }
func (f *fakeSys) Disable() error          { f.record("disable"); return f.fail["disable"] }
func (f *fakeSys) LogHint() string         { return "/the/log" }
func (f *fakeSys) DefaultFolder() (string, error) {
	return f.folder, nil
}
func (f *fakeSys) Register(target, version string) error {
	f.record("register " + target + " " + version)
	return f.fail["register"]
}
func (f *fakeSys) Unregister() error { f.record("unregister"); return f.fail["unregister"] }

func (f *fakeSys) Start(exe string) error {
	f.record("start " + exe)
	f.mu.Lock()
	f.started = true
	f.mu.Unlock()
	if err := f.fail["start"]; err != nil {
		return err
	}
	if f.noStart {
		return nil
	}
	f.helperUp()
	return nil
}

// helperUp brings a fake helper up: lock held, run file written.
func (f *fakeSys) helperUp() {
	f.t.Helper()
	l, err := instance.Acquire(filepath.Join(f.configDir, "helper.lock"))
	if err != nil {
		f.t.Fatalf("fake helper can't take the lock: %v", err)
	}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"app": "hops-helper", "version": f.version})
	}))
	port := f.srv.Listener.Addr().(*nettcp).Port
	f.nextPID++
	f.lock = l
	// Like the real helper's first start: the settings get the default
	// folder.
	sp := filepath.Join(f.configDir, "settings.json")
	if _, err := os.Stat(sp); err != nil {
		os.WriteFile(sp, []byte(`{"folder":`+strconvQuote(f.folder)+`,"connections":[]}`), 0o600)
	}
	if err := instance.WriteInfo(filepath.Join(f.configDir, "helper.run"), instance.Info{PID: 1000 + f.nextPID, Port: port, Version: f.version}); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fakeSys) Signal(pid int, force bool) error {
	f.record("signal " + itoa(pid) + map[bool]string{false: " polite", true: " force"}[force])
	if f.deaf || (f.stubborn && !force) {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lock != nil {
		f.lock.Release()
		f.lock = nil
		f.srv.Close()
	}
	return nil
}

func (f *fakeSys) RemoveTarget(target string, self bool, finalMsg string) (bool, error) {
	f.record("remove-target")
	if f.later {
		f.finalMsg = finalMsg
		return true, nil
	}
	return false, os.Remove(target)
}

func (f *fakeSys) cleanup() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lock != nil {
		f.lock.Release()
		f.srv.Close()
	}
}

func (f *fakeSys) has(prefix string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

func setup(t *testing.T) (*Installer, *fakeSys) {
	t.Helper()
	root := t.TempDir()
	self := filepath.Join(root, "Downloads", "hops-helper-3.2.0-linux-amd64")
	os.MkdirAll(filepath.Dir(self), 0o755)
	if err := os.WriteFile(self, []byte("helper v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := &fakeSys{t: t, fail: map[string]error{}, configDir: filepath.Join(root, "config", "hops-helper"),
		folder: filepath.Join(root, "home", "HOPS actions"), version: "3.2.0"}
	t.Cleanup(f.cleanup)
	in := &Installer{
		Self: self, Target: filepath.Join(root, "home", ".local", "bin", "hops-helper"),
		Version: "3.2.0", ConfigDir: f.configDir, Sys: f, Hello: Hello,
		StopWait: 300 * time.Millisecond, StartWait: 500 * time.Millisecond,
	}
	return in, f
}

func TestInstallFresh(t *testing.T) {
	in, f := setup(t)
	if _, err := in.Install(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(in.Target)
	if err != nil || string(b) != "helper v1" {
		t.Fatalf("installed copy %q, %v", b, err)
	}
	if runtime.GOOS != "windows" {
		if st, _ := os.Stat(in.Target); st.Mode().Perm()&0o111 == 0 {
			t.Errorf("installed copy isn't executable: %v", st.Mode())
		}
	}
	if st, err := os.Stat(f.folder); err != nil || !st.IsDir() {
		t.Errorf("the HOPS actions folder wasn't made: %v", err)
	}
	for _, c := range []string{"enable " + in.Target, "register " + in.Target + " 3.2.0", "start " + in.Target} {
		if !f.has(c) {
			t.Errorf("no %q in %q", c, f.calls)
		}
	}
	if f.has("signal") {
		t.Errorf("stopped something on a fresh install: %q", f.calls)
	}
}

// Running the download again replaces the installed copy in place: the old
// helper is stopped first, and a folder the person deleted isn't made again.
func TestInstallAgainUpgrades(t *testing.T) {
	in, f := setup(t)
	if _, err := in.Install(); err != nil {
		t.Fatal(err)
	}
	old, _ := instance.ReadInfo(filepath.Join(f.configDir, "helper.run"))
	os.RemoveAll(f.folder)
	os.WriteFile(in.Self, []byte("helper v2"), 0o644)
	f.version, in.Version = "3.2.1", "3.2.1"
	if _, err := in.Install(); err != nil {
		t.Fatal(err)
	}
	if !f.has("signal " + itoa(old.PID) + " polite") {
		t.Errorf("the old helper wasn't stopped: %q", f.calls)
	}
	if b, _ := os.ReadFile(in.Target); string(b) != "helper v2" {
		t.Errorf("installed copy %q, want the new one", b)
	}
	if _, err := os.Stat(f.folder); err == nil {
		t.Error("an upgrade made the HOPS actions folder again")
	}
	now, _ := instance.ReadInfo(filepath.Join(f.configDir, "helper.run"))
	if now.PID == old.PID || now.Version != "3.2.1" {
		t.Errorf("running %+v after the upgrade", now)
	}
}

func TestInstallSaysWhenTheHelperDidNotStart(t *testing.T) {
	in, f := setup(t)
	f.noStart = true
	_, err := in.Install()
	if err == nil || !strings.Contains(err.Error(), "didn't start") || !strings.Contains(err.Error(), "/the/log") {
		t.Fatalf("err = %v", err)
	}
}

// A run file left by an earlier helper must never stand in for the new one.
func TestStaleRunFileIsNotTrusted(t *testing.T) {
	in, f := setup(t)
	f.noStart = true
	os.MkdirAll(f.configDir, 0o700)
	instance.WriteInfo(filepath.Join(f.configDir, "helper.run"), instance.Info{PID: 99, Port: 1, Version: "3.2.0"})
	if _, err := in.Install(); err == nil {
		t.Fatal("a stale run file passed for a running helper")
	}
}

func TestInstallSaysWhenAnotherVersionAnswers(t *testing.T) {
	in, f := setup(t)
	f.version = "3.1.9"
	_, err := in.Install()
	if err == nil || !strings.Contains(err.Error(), "3.1.9") {
		t.Fatalf("err = %v", err)
	}
}

func TestStubbornHelperIsForced(t *testing.T) {
	in, f := setup(t)
	if _, err := in.Install(); err != nil {
		t.Fatal(err)
	}
	f.stubborn = true
	if _, err := in.Install(); err != nil {
		t.Fatal(err)
	}
	if !f.has("signal 1001 force") {
		t.Errorf("not forced: %q", f.calls)
	}
}

func TestHelperThatWontStopIsReported(t *testing.T) {
	in, f := setup(t)
	if _, err := in.Install(); err != nil {
		t.Fatal(err)
	}
	f.deaf = true
	_, err := in.Install()
	if err == nil || !strings.Contains(err.Error(), "didn't stop") {
		t.Fatalf("err = %v", err)
	}
}

func TestUninstallKeepsTheFolder(t *testing.T) {
	in, f := setup(t)
	if _, err := in.Install(); err != nil {
		t.Fatal(err)
	}
	chosen := filepath.Join(t.TempDir(), "my scripts")
	os.WriteFile(filepath.Join(f.configDir, "settings.json"), []byte(`{"folder":`+strconvQuote(chosen)+`,"connections":[]}`), 0o600)
	res, err := in.Uninstall()
	if err != nil {
		t.Fatal(err)
	}
	if res.Folder != chosen {
		t.Errorf("Folder = %q, want the chosen one %q", res.Folder, chosen)
	}
	if res.Later {
		t.Error("Linux-style removal was reported as left for later")
	}
	for _, c := range []string{"signal 1001 polite", "disable", "unregister", "remove-target"} {
		if !f.has(c) {
			t.Errorf("no %q in %q", c, f.calls)
		}
	}
	if _, err := os.Stat(in.Target); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("installed copy still there: %v", err)
	}
	if _, err := os.Stat(f.configDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the helper's own folder is still there (it held only the helper's files): %v", err)
	}
	if _, err := os.Stat(f.folder); err != nil {
		t.Errorf("the HOPS actions folder was removed: %v", err)
	}
}

func TestUninstallWithoutSettingsNamesTheDefaultFolder(t *testing.T) {
	in, f := setup(t)
	res, err := in.Uninstall()
	if err != nil {
		t.Fatal(err)
	}
	if res.Folder != f.folder {
		t.Errorf("Folder = %q", res.Folder)
	}
}

func TestShouldInstall(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "bin", "hops-helper")
	os.MkdirAll(filepath.Dir(target), 0o755)
	os.WriteFile(target, nil, 0o755)
	link := filepath.Join(dir, "link")
	os.Symlink(target, link)
	for _, c := range []struct {
		args []string
		self string
		want bool
	}{
		{nil, filepath.Join(dir, "Downloads", "hops-helper-3.2.0-linux-amd64"), true},
		{nil, target, false},
		{nil, link, false},
		{[]string{"--version"}, filepath.Join(dir, "Downloads", "x"), false},
		{[]string{"--test-auto-allow"}, filepath.Join(dir, "Downloads", "x"), false},
	} {
		if got := ShouldInstall(c.args, c.self, target); got != c.want {
			t.Errorf("ShouldInstall(%q, %s) = %v", c.args, c.self, got)
		}
	}
}
