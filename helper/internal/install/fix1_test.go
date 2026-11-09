package install

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/instance"
)

// I1: once the new helper is started, readiness is checked through its
// API only. Taking its lock to look could make it refuse to start.
func TestReadinessNeverTakesTheLock(t *testing.T) {
	in, f := setup(t)
	var after atomic.Int32
	old := lockHeld
	lockHeld = func(p string) (bool, error) {
		f.mu.Lock()
		started := f.started
		f.mu.Unlock()
		if started {
			after.Add(1)
		}
		return old(p)
	}
	defer func() { lockHeld = old }()
	if _, err := in.Install(); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.started = false
	f.mu.Unlock()
	f.noStart = true
	in.Install() // fails, after polling the whole StartWait
	if n := after.Load(); n != 0 {
		t.Errorf("the lock was probed %d times after the helper was started", n)
	}
}

// I2: an actions folder inside the helper's own folder survives uninstall;
// only the helper's own files are removed, by name.
func TestUninstallKeepsAFolderInsideTheConfigFolder(t *testing.T) {
	in, f := setup(t)
	if _, err := in.Install(); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(f.configDir, "actions")
	os.MkdirAll(inside, 0o755)
	os.WriteFile(filepath.Join(inside, "backup.sh"), []byte("echo hi"), 0o755)
	os.WriteFile(filepath.Join(f.configDir, "settings.json"), []byte(`{"folder":`+strconvQuote(inside)+`}`), 0o600)
	os.WriteFile(filepath.Join(f.configDir, "settings.json.unreadable-20261109T000000Z"), nil, 0o600)
	os.WriteFile(filepath.Join(f.configDir, "helper.log"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(f.configDir, "helper.log.1"), []byte("x"), 0o600)
	res, err := in.Uninstall()
	if err != nil {
		t.Fatal(err)
	}
	if res.Folder != inside {
		t.Errorf("Folder = %q", res.Folder)
	}
	if b, err := os.ReadFile(filepath.Join(inside, "backup.sh")); err != nil || string(b) != "echo hi" {
		t.Fatalf("the actions folder inside the config folder was harmed: %v", err)
	}
	left, _ := os.ReadDir(f.configDir)
	if len(left) != 1 || left[0].Name() != "actions" {
		var names []string
		for _, e := range left {
			names = append(names, e.Name())
		}
		t.Errorf("left in the config folder: %q, want only actions", names)
	}
}

// I3: when the removal of the installed copy is left to a later process
// (Windows), that process gets the final message to show, and the
// uninstaller doesn't show it itself.
func TestSelfRemovalCarriesTheFinalMessage(t *testing.T) {
	in, f := setup(t)
	if _, err := in.Install(); err != nil {
		t.Fatal(err)
	}
	f.later = true
	res, err := in.Uninstall()
	if err != nil {
		t.Fatal(err)
	}
	if !res.Later || f.finalMsg != UninstalledText+f.folder {
		t.Errorf("later %v, final message %q", res.Later, f.finalMsg)
	}
	f2in, f2 := setup(t)
	if _, err := f2in.Install(); err != nil {
		t.Fatal(err)
	}
	f2.later = true
	f2.fail["disable"] = errors.New("registry says no")
	_, err = f2in.Uninstall()
	if err == nil || !strings.HasPrefix(f2.finalMsg, UninstallFailedText) || !strings.Contains(f2.finalMsg, "registry says no") {
		t.Errorf("err %v, final message %q", err, f2.finalMsg)
	}
}

// M2: no install (or uninstall) as root or elevated.
func TestElevatedRefused(t *testing.T) {
	in, f := setup(t)
	in.Elevated = func() bool { return true }
	if _, err := in.Install(); !errors.Is(err, ErrElevated) {
		t.Errorf("Install as root: %v", err)
	}
	if _, err := in.Uninstall(); !errors.Is(err, ErrElevated) {
		t.Errorf("Uninstall as root: %v", err)
	}
	if len(f.calls) != 0 {
		t.Errorf("did things as root: %q", f.calls)
	}
}

// M4: a helper that won't stop means nothing is removed.
func TestUninstallStopsEarlyWhenTheHelperWontStop(t *testing.T) {
	in, f := setup(t)
	if _, err := in.Install(); err != nil {
		t.Fatal(err)
	}
	f.deaf = true
	_, err := in.Uninstall()
	if err == nil || !strings.Contains(err.Error(), "didn't stop") || !strings.Contains(err.Error(), "Nothing was removed") {
		t.Fatalf("err = %v", err)
	}
	if f.has("disable") || f.has("remove-target") {
		t.Errorf("went on removing: %q", f.calls)
	}
	if _, err := os.Stat(filepath.Join(f.configDir, "helper.lock")); err != nil {
		t.Errorf("the running helper's lock was removed: %v", err)
	}
}

// M5 + M9: each failing step is named, and once the old helper was stopped
// the message says none is running now.
func TestInstallStepFailures(t *testing.T) {
	for _, step := range []string{"enable", "register", "start"} {
		t.Run(step, func(t *testing.T) {
			in, f := setup(t)
			if _, err := in.Install(); err != nil {
				t.Fatal(err)
			}
			f.fail[step] = errors.New(step + " broke")
			_, err := in.Install()
			if err == nil || !strings.Contains(err.Error(), step+" broke") {
				t.Fatalf("err = %v", err)
			}
			if !strings.Contains(err.Error(), "The HOPS helper isn't running now") {
				t.Errorf("doesn't say no helper is running: %v", err)
			}
		})
	}
	in, f := setup(t)
	f.fail["enable"] = errors.New("enable broke")
	_, err := in.Install()
	if err == nil || strings.Contains(err.Error(), "isn't running now") {
		t.Errorf("fresh install (nothing was stopped): %v", err)
	}
}

// M9: uninstall tries every step and reports every failure.
func TestUninstallJoinsEveryFailure(t *testing.T) {
	in, f := setup(t)
	if _, err := in.Install(); err != nil {
		t.Fatal(err)
	}
	f.fail["disable"] = errors.New("disable broke")
	f.fail["unregister"] = errors.New("unregister broke")
	_, err := in.Uninstall()
	if err == nil || !strings.Contains(err.Error(), "disable broke") || !strings.Contains(err.Error(), "unregister broke") {
		t.Fatalf("err = %v", err)
	}
	if !f.has("remove-target") {
		t.Error("stopped at the first failure")
	}
}

// M6: whether to make the actions folder follows the settings, not whether
// the program file is there.
func TestFolderMadeUntilSettingsHaveOne(t *testing.T) {
	in, f := setup(t)
	// A first try copied the program, then failed.
	os.MkdirAll(filepath.Dir(in.Target), 0o755)
	os.WriteFile(in.Target, []byte("half"), 0o755)
	if _, err := in.Install(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.folder); err != nil {
		t.Errorf("rerun after a failed first install didn't make the folder: %v", err)
	}
}

// Upgrade in place keeps the settings (connections, chosen folder).
func TestUpgradeKeepsSettings(t *testing.T) {
	in, f := setup(t)
	if _, err := in.Install(); err != nil {
		t.Fatal(err)
	}
	body := `{"folder":"/x","connections":[{"origin":"http://hops.lan","tokenHash":"ab","addedAt":"2026-11-09T00:00:00Z"}]}`
	os.WriteFile(filepath.Join(f.configDir, "settings.json"), []byte(body), 0o600)
	f.version, in.Version = "3.2.1", "3.2.1"
	res, err := in.Install()
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(f.configDir, "settings.json")); string(b) != body {
		t.Errorf("settings after upgrade: %s", b)
	}
	if res.Replaced != "3.2.0" {
		t.Errorf("Replaced = %q, want 3.2.0", res.Replaced)
	}
	_ = instance.Info{}
}

// M9: the Windows comparison is case-insensitive, tested here on Linux.
func TestSamePathPerOS(t *testing.T) {
	a, b := `C:\Users\Jo\AppData\Local\Programs\HOPS helper\hops-helper.exe`, `c:\users\jo\appdata\local\programs\hops helper\HOPS-HELPER.EXE`
	if !samePathOS("windows", a, b) {
		t.Error("windows: case should not matter")
	}
	if samePathOS("linux", "/home/jo/x", "/home/jo/X") {
		t.Error("linux: case matters")
	}
}
