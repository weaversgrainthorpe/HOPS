//go:build !windows

package main

import (
	"bytes"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/actions"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/install"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/instance"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/runner"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/settings"
)

// capture runs args with standard output and error captured.
func capture(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	or, ow, _ := os.Pipe()
	er, ew, _ := os.Pipe()
	so, se := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = ow, ew
	code = run(args)
	os.Stdout, os.Stderr = so, se
	ow.Close()
	ew.Close()
	ob := make([]byte, 4096)
	n, _ := or.Read(ob)
	eb := make([]byte, 4096)
	m, _ := er.Read(eb)
	return code, string(ob[:n]), string(eb[:m])
}

// sandbox points HOME and the config folder at temporary folders, and
// returns the config folder the helper uses (on macOS it is under HOME,
// Library/Application Support).
func sandbox(t *testing.T) string {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cfg, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestVersionFlag(t *testing.T) {
	if code, out, _ := capture(t, "--version"); code != 0 || out != version+"\n" {
		t.Errorf("--version exit %d, printed %q", code, out)
	}
}

func TestNoArgumentsShowsUsage(t *testing.T) {
	code, _, errOut := capture(t)
	if code != 2 || !strings.Contains(errOut, "hops-helper run") || !strings.Contains(errOut, "hops-helper install") {
		t.Errorf("exit %d, said %q", code, errOut)
	}
	if code, _, errOut := capture(t, "serve"); code != 2 || !strings.Contains(errOut, `unknown command "serve"`) {
		t.Errorf("unknown command: exit %d, said %q", code, errOut)
	}
}

// "hops-helper run" typed by hand is refused, pointing at the service and its
// log, and leaves nothing behind (A22-2).
func TestRunByHandRefused(t *testing.T) {
	cfg := sandbox(t)
	code, _, errOut := capture(t, "run")
	want := "The HOPS helper runs as a service, which starts with this computer, so there is nothing to start by hand. Its log is "
	if code != 2 || !strings.HasPrefix(errOut, want) || !strings.Contains(errOut, "helper.log") {
		t.Errorf("exit %d, said %q", code, errOut)
	}
	if left, _ := os.ReadDir(cfg); len(left) != 0 {
		t.Errorf("left %v in the account's config folder", left)
	}
}

// noLockWait: the other copy stays, so waiting for it to go shows nothing (instance has its own test of the wait).
func noLockWait(t *testing.T) {
	old := lockWait
	lockWait = 0
	t.Cleanup(func() { lockWait = old })
}

func TestSecondStartRefused(t *testing.T) {
	noLockWait(t)
	dir := t.TempDir()
	lock, err := instance.Acquire(filepath.Join(dir, "helper.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	if code, _, errOut := capture(t, "run", "--settings", filepath.Join(dir, "settings.json")); code != 1 || errOut != "The HOPS helper is already running\n" {
		t.Errorf("exit %d, said %q", code, errOut)
	}
	// The refusal is in helper.log too.
	b, err := os.ReadFile(filepath.Join(dir, "helper.log"))
	if err != nil || !strings.Contains(string(b), "The HOPS helper is already running") {
		t.Errorf("helper.log %q, %v", b, err)
	}
}

// winSys is a Windows with its program data in dir, as far as "run" asks. Its
// paths are joined with a backslash, which is part of a file's name here.
type winSys struct {
	install.Sys
	dir   string
	other bool // the log folder isn't the one the install made
	held  *bool
}

func (s winSys) GOOS() string                         { return "windows" }
func (s winSys) ProgramDirs() (string, string, error) { return s.dir, s.dir, nil }
func (s winSys) Local(p string) string                { return p }
func (s winSys) HoldDir(string) (func(), bool, error) {
	if s.other {
		return nil, true, install.ErrUntrusted
	}
	*s.held = true
	return func() { *s.held = false }, true, nil
}

// On Windows the service doesn't start in a log folder that isn't its
// install's: it says so where it can be seen and writes nothing in that folder.
// In its own folder it starts as ever and lets go of it.
func TestWindowsServiceChecksItsLogFolder(t *testing.T) {
	dir := t.TempDir()
	base := dir + `\HOPS helper`
	state, note := base+`\state`, base+`\HOPS helper didn't start.txt`
	if err := os.Mkdir(state, 0o700); err != nil {
		t.Fatal(err)
	}
	held := false
	old := newSys
	t.Cleanup(func() { newSys = old })
	args := []string{"run", "--settings", base + `\settings.json`, "--state", state}

	newSys = func() install.Sys { return winSys{dir: dir, other: true, held: &held} }
	code, _, errOut := capture(t, args...)
	if code != 1 || !strings.HasPrefix(errOut, "The HOPS helper didn't start: its log folder "+state+" isn't the one its install made") {
		t.Errorf("exit %d, said %q", code, errOut)
	}
	if b, _ := os.ReadFile(note); !strings.Contains(string(b), "The HOPS helper didn't start: its log folder ") {
		t.Errorf("note %q", b)
	}
	if left, _ := os.ReadDir(state); len(left) != 0 {
		t.Errorf("written in the folder: %v", left)
	}

	// (With no settings here it stops later, and says that in its log.)
	newSys = func() install.Sys { return winSys{dir: dir, held: &held} }
	code, _, errOut = capture(t, args...)
	if code != 1 || !strings.Contains(errOut, "settings.json is missing") || held {
		t.Errorf("exit %d, said %q, still held %v", code, errOut, held)
	}
	if b, _ := os.ReadFile(filepath.Join(state, "helper.log")); !strings.Contains(string(b), "settings.json is missing") {
		t.Errorf("helper.log %q", b)
	}
	if _, err := os.Stat(note); !os.IsNotExist(err) {
		t.Errorf("the note is still there: %v", err)
	}

	// A second copy is refused as ever.
	noLockWait(t)
	lock, err := instance.Acquire(filepath.Join(state, "helper.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	if code, _, errOut = capture(t, args...); code != 1 || errOut != "The HOPS helper is already running\n" || held {
		t.Errorf("second copy: exit %d, said %q, still held %v", code, errOut, held)
	}
}

// A service whose settings file is damaged or missing says which, and what to
// do, on standard error and in its log. Its settings folder is read-only to
// it, as an install makes it on Linux and macOS.
func TestUnusableSettingsSayWhatToDo(t *testing.T) {
	const again = "Get a new command in HOPS (Settings › HOPS helpers › Add a computer) and run it on this computer. " +
		"HOPS then lists it as a new computer: choose that one in your remote script tiles."
	for _, c := range []struct {
		name, content string
		readOnly      bool
		want          string // %s: the settings file
	}{
		{"damaged", "{not json", true, "The HOPS helper can't start: its settings file %s is damaged. " + again},
		{"empty", "", true, "The HOPS helper can't start: its settings file %s is damaged. " + again},
		{"nothing in it", "{}", true, "The HOPS helper can't start: its settings file %s is damaged. " + again},
		{"missing", "no file", true, "The HOPS helper can't start: its settings file %s is missing. " + again},
		// One that may write there (as root, or on Windows) changes nothing either.
		{"damaged, not read-only", "{not json", false, "The HOPS helper can't start: its settings file %s is damaged. " + again},
	} {
		t.Run(c.name, func(t *testing.T) {
			sandbox(t)
			dir := t.TempDir()
			file := filepath.Join(dir, "settings.json")
			if c.content != "no file" {
				if err := os.WriteFile(file, []byte(c.content), 0o400); err != nil {
					t.Fatal(err)
				}
			}
			if c.readOnly {
				os.Chmod(dir, 0o500)
				t.Cleanup(func() { os.Chmod(dir, 0o700) })
			}
			state := t.TempDir()
			want := strings.Replace(c.want, "%s", file, 1)
			code, _, errOut := capture(t, "run", "--settings", file, "--state", state)
			if code != 1 || errOut != want+"\n" {
				t.Errorf("exit %d, said %q\nwant %q", code, errOut, want)
			}
			if b, _ := os.ReadFile(filepath.Join(state, "helper.log")); !strings.HasSuffix(string(b), want+"\n") {
				t.Errorf("helper.log %q", b)
			}
			left, _ := filepath.Glob(filepath.Join(dir, "*"))
			if kept := c.content != "no file"; (len(left) == 1) != kept {
				t.Errorf("the settings folder holds %v", left)
			}
		})
	}
}

// A development build (version "dev" here) never installs itself.
func TestDevBuildDoesNotInstall(t *testing.T) {
	sandbox(t)
	if code, _, errOut := capture(t, "install"); code != 1 || !strings.Contains(errOut, "development build") {
		t.Errorf("exit %d, said %q", code, errOut)
	}
}

// uninstall takes no options. (A real uninstall is never run by a test:
// the install package's tests cover it with a fake system.)
func TestUninstallTakesNoOptions(t *testing.T) {
	sandbox(t)
	if code, _, errOut := capture(t, "uninstall", "--now"); code != 2 || !strings.Contains(errOut, "unexpected") {
		t.Errorf("exit %d, said %q", code, errOut)
	}
}

// The service names its settings file (--settings, only read) and its
// state folder (--state, for its log and lock), not the account's config
// folder.
func TestRunUsesSettingsFlag(t *testing.T) {
	cfg := sandbox(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":"helper-removed"}`)
	}))
	defer srv.Close()
	dir := filepath.Join(t.TempDir(), "etc", "hops-helper")
	st, err := settings.Open(filepath.Join(dir, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetLink(srv.URL, "h-1", "sec"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetFolder(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	// The settings are only read: the folder may be read-only to the service.
	os.Chmod(filepath.Join(dir, "settings.json"), 0o400)
	os.Chmod(dir, 0o500)
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	state := filepath.Join(t.TempDir(), "var", "lib", "hops-helper")
	code, _, errOut := capture(t, "run", "--settings", filepath.Join(dir, "settings.json"), "--state", state)
	if code != 0 || !strings.Contains(errOut, "HOPS no longer knows this helper") {
		t.Errorf("exit %d, said %q", code, errOut)
	}
	if b, _ := os.ReadFile(filepath.Join(state, "helper.log")); !strings.Contains(string(b), "settings "+filepath.Join(dir, "settings.json")) {
		t.Errorf("helper.log %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "helper.log")); !os.IsNotExist(err) {
		t.Errorf("wrote into the settings folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cfg, "hops-helper")); !os.IsNotExist(err) {
		t.Errorf("the account's config folder was used: %v", err)
	}
}

// A helper HOPS has removed logs why and exits 0, so a service manager
// that restarts only on failure leaves it stopped.
func TestRemovedHelperExitsZero(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/helpers/link" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":"helper-removed"}`)
	}))
	defer srv.Close()
	st, err := settings.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetLink(srv.URL, "h-gone", "sec"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetFolder(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := capture(t, "run", "--settings", file)
	if code != 0 || !strings.Contains(errOut, "HOPS no longer knows this helper") {
		t.Errorf("exit %d, said %q", code, errOut)
	}
	b, _ := os.ReadFile(filepath.Join(filepath.Dir(file), "helper.log"))
	if !strings.Contains(string(b), "HOPS no longer knows this helper") {
		t.Errorf("helper.log %q", b)
	}
}

// The install's internal folder step is reachable as a command.
func TestAccountFolderCommand(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "HOPS actions")
	code, out, _ := capture(t, "account-folder", "--folder", folder)
	if code != 0 || !strings.Contains(out, `"made":true`) {
		t.Errorf("exit %d, printed %q", code, out)
	}
}

// The install line's options, including --default-folder (ruling H).
func TestInstallOptions(t *testing.T) {
	o, code := installOptions([]string{"--hops", "http://hops.example.lan:8080", "--code", "K7Q1", "--account", `DESKTOP\jo`,
		"--default-folder", `C:\Users\jo\Documents\HOPS actions`})
	if code >= 0 || o.HOPS != "http://hops.example.lan:8080" || o.Code != "K7Q1" || o.Account != `DESKTOP\jo` ||
		o.DefaultFolder != `C:\Users\jo\Documents\HOPS actions` || o.Folder != "" {
		t.Errorf("options %+v, code %d", o, code)
	}
}

// M2: under launchd standard error is the state folder's stderr.log; it
// is recognised, and emptied at a start once over its cap. Any other
// standard error is left alone.
func TestServiceStderr(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "stderr.log")
	if err := os.WriteFile(p, make([]byte, stderrCap+1), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	old := os.Stderr
	defer func() { os.Stderr = old }()
	os.Stderr = f
	if !serviceStderr(p) {
		t.Fatal("stderr.log not recognised")
	}
	if st, _ := os.Stat(p); st.Size() == 0 || st.Size() > 200 {
		t.Errorf("size after a start %d, want only the emptied note", st.Size())
	}
	if serviceStderr(filepath.Join(t.TempDir(), "stderr.log")) {
		t.Error("another file taken as standard error")
	}
	if serviceStderr("") {
		t.Error("no --stderr, yet taken as the service's")
	}
	os.Stderr = old
	if serviceStderr(p) {
		t.Error("a terminal's standard error taken as the service's")
	}
}

// stuckFile is a standard error that can be written to but not emptied.
type stuckFile struct {
	bytes.Buffer
	truncErr, seekErr error
}

func (f *stuckFile) Truncate(int64) error           { return f.truncErr }
func (f *stuckFile) Seek(int64, int) (int64, error) { return 0, f.seekErr }

// It says that it was emptied only when it was; otherwise that it couldn't
// be, and why.
func TestEmptyStderrSaysWhenItCouldnt(t *testing.T) {
	no := errors.New("operation not permitted")
	for _, c := range []struct {
		f    *stuckFile
		want string
	}{
		{&stuckFile{}, ": emptied at 300 KB\n"},
		{&stuckFile{truncErr: no}, ": this file is 300 KB and couldn't be emptied, so it keeps growing (operation not permitted). The HOPS helper tries again when it next starts.\n"},
		{&stuckFile{seekErr: no}, ": this file is 300 KB and couldn't be emptied, so it keeps growing (operation not permitted). The HOPS helper tries again when it next starts.\n"},
	} {
		emptyStderr(c.f, 300<<10)
		if got := c.f.String(); !strings.HasSuffix(got, c.want) || strings.Count(got, "\n") != 1 {
			t.Errorf("wrote %q, want it to end %q", got, c.want)
		}
	}
}

// waitingScript puts a script in a new actions folder that runs until the
// test ends (it goes with its folder).
func waitingScript(t *testing.T) (folder string) {
	t.Helper()
	folder = t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "backup.sh"), []byte("echo started\nwhile [ -f \"$0\" ]; do sleep 0.1; done\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return folder
}

// What the log says of a script still running as the helper quits: on Linux
// systemd ends it, on Windows its job does (A22-3).
func TestQuitSaysWhatEndsTheScripts(t *testing.T) {
	folder := waitingScript(t)
	rn := runner.New(outputCap)
	var buf strings.Builder
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	log.SetFlags(0)
	start := func() {
		t.Helper()
		if _, err := rn.Start(actions.Action{Name: "backup", File: "backup.sh"}, folder, 0); err != nil {
			t.Fatal(err)
		}
	}
	start()
	t.Cleanup(func() { rn.StopAll(5 * time.Second) })
	for goos, want := range map[string]string{
		"linux":   "HOPS helper quitting; systemd ends the 1 script still running: backup\n",
		"windows": "HOPS helper quitting; Windows ends the 1 script still running: backup\n",
	} {
		buf.Reset()
		warnActive(rn, goos)
		if buf.String() != want {
			t.Errorf("%s: %q, want %q", goos, buf.String(), want)
		}
	}
	// 2 of them; and on macOS the helper stops them itself.
	start()
	buf.Reset()
	warnActive(rn, "linux")
	stopAll(rn)
	if want := "HOPS helper quitting; systemd ends the 2 scripts still running: backup, backup\n" +
		"HOPS helper quitting; it stopped the 2 scripts still running: backup, backup\n"; buf.String() != want {
		t.Errorf("%q, want %q", buf.String(), want)
	}
}

// Which scripts the helper stopped on a Mac as it quits, and which it
// couldn't: with none stopped it doesn't say "0 scripts ()" (R22-3).
func TestQuitSaysWhatWasStopped(t *testing.T) {
	for _, c := range []struct {
		stopped, left []string
		want          string
	}{
		{nil, nil, "HOPS helper quitting"},
		{[]string{"backup"}, nil, "HOPS helper quitting; it stopped the 1 script still running: backup"},
		{[]string{"backup"}, []string{"sync"}, "HOPS helper quitting; it stopped 1 script (backup), but these still run: sync"},
		{nil, []string{"sync"}, "HOPS helper quitting; it couldn't stop the 1 script still running: sync"},
		{nil, []string{"backup", "sync"}, "HOPS helper quitting; it couldn't stop the 2 scripts still running: backup, sync"},
	} {
		if got := stoppedWords(c.stopped, c.left); got != c.want {
			t.Errorf("stopped %q, left %q: %q, want %q", c.stopped, c.left, got, c.want)
		}
	}
}

// Removing the computer in HOPS while a script runs there cuts the script
// off: helper.log names it (A22-4).
func TestRemovedDuringARunNamesTheScript(t *testing.T) {
	var removed atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/helpers/link", func(w http.ResponseWriter, r *http.Request) {
		if removed.Load() {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"error":"helper-removed"}`)
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		io.WriteString(w, `{"type":"run","runId":"r-1","action":"backup"}`+"\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	mux.HandleFunc("POST /api/helpers/report", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), `"started"`) { // the script's first line: it runs
			removed.Store(true)
		}
		if removed.Load() {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"error":"helper-removed"}`)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	file := filepath.Join(t.TempDir(), "settings.json")
	st, err := settings.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(st.SetLink(srv.URL, "h-1", "sec"), st.SetFolder(waitingScript(t))); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := capture(t, "run", "--settings", file); code != 0 {
		t.Errorf("exit %d, said %q", code, errOut)
	}
	want := "HOPS helper quitting; systemd ends the 1 script still running: backup\n"
	if stopsScripts {
		want = "HOPS helper quitting; it stopped the 1 script still running: backup\n"
	}
	if b, _ := os.ReadFile(filepath.Join(filepath.Dir(file), "helper.log")); !removed.Load() || !strings.Contains(string(b), want) {
		t.Errorf("removed %v, helper.log %q", removed.Load(), b)
	}
}
