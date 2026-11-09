// Package install makes the downloaded HOPS helper install itself for this
// account, with no admin rights and no installer program: running the
// download copies it to the per-user location, makes the HOPS actions
// folder, turns on start at login and starts the installed copy, then
// checks that it is the copy answering. Running a newer download does the
// same in place (the old helper is stopped first). Uninstall undoes it all
// but keeps the HOPS actions folder.
package install

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/instance"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/settings"
)

// Messages the person sees when it's done.
const (
	InstalledText = "The HOPS helper is installed and running. Go back to HOPS and press Connect."
	// UninstalledText is followed by the folder's path.
	UninstalledText = "The HOPS helper is uninstalled. Your HOPS actions folder was kept: "
	// UninstallFailedText is followed by what went wrong.
	UninstallFailedText = "The HOPS helper couldn't be fully uninstalled: "
	// NotRunningText is added when a failure came after the old helper was
	// stopped.
	NotRunningText = "The HOPS helper isn't running now."
)

// ErrElevated: the helper installs for the person's own account, so it is
// never installed as root or as administrator. Its text says why and what
// to do, per OS (see elevated_*.go).
var ErrElevated = errors.New(elevatedText)

// lockHeld is instance.Held; a test watches when it is called.
var lockHeld = instance.Held

// System is what installing needs from the OS. OS() gives the real one.
type System interface {
	Enable(exe string) error // start at login
	Disable() error
	Start(exe string) error // start now, the way login will
	LogHint() string        // where the helper's output goes
	// Register and Unregister the "Apps & features" entry (Windows only).
	Register(target, version string) error
	Unregister() error
	// Signal asks process pid to quit (force: make it).
	Signal(pid int, force bool) error
	// RemoveTarget removes the installed copy (and, on Windows, its
	// folder). self says it is the program running now. If the removal
	// has to wait until this program exits (Windows), it returns later =
	// true, and the process that removes it shows finalMsg once it has
	// (or names the files that are left).
	RemoveTarget(target string, self bool, finalMsg string) (later bool, err error)
	DefaultFolder() (string, error)
}

// Installer installs Self at Target.
type Installer struct {
	Self      string // the program running now
	Target    string // the per-user install location, see Target()
	Version   string
	ConfigDir string // the helper's own folder: lock, run file, settings
	Sys       System
	// Hello asks the helper on port for its app name and version.
	Hello func(port int) (app, version string, err error)

	StopWait  time.Duration // for a running helper to quit
	StartWait time.Duration // for the new one to answer
	// Elevated reports running as root or as administrator (nil: never).
	Elevated func() bool
}

// New returns the Installer for this program on this computer.
func New(version string) (*Installer, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("finding this program: %w", err)
	}
	target, err := Target()
	if err != nil {
		return nil, err
	}
	sp, err := settings.DefaultPath()
	if err != nil {
		return nil, err
	}
	return &Installer{Self: self, Target: target, Version: version, ConfigDir: filepath.Dir(sp),
		Sys: OS(), Hello: Hello, StopWait: 5 * time.Second, StartWait: 15 * time.Second, Elevated: elevated}, nil
}

// ShouldInstall: run with no arguments from anywhere but the install
// location, the helper installs itself. Any argument (a test flag,
// --version) means it is being run on purpose, as it is.
func ShouldInstall(args []string, self, target string) bool {
	return len(args) == 0 && !SamePath(self, target)
}

// SamePath compares two paths after following links (and, on Windows,
// ignoring case).
func SamePath(a, b string) bool { return samePathOS(runtime.GOOS, a, b) }

// samePathOS compares as goos does; the paths are normalised only when
// goos is this system (so the Windows rule is testable on Linux).
func samePathOS(goos, a, b string) bool {
	norm := func(p string) string {
		if goos != runtime.GOOS {
			return p
		}
		if r, err := filepath.EvalSymlinks(p); err == nil {
			p = r
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		return filepath.Clean(p)
	}
	a, b = norm(a), norm(b)
	if goos == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func (in *Installer) lockPath() string { return filepath.Join(in.ConfigDir, "helper.lock") }
func (in *Installer) runPath() string  { return filepath.Join(in.ConfigDir, "helper.run") }

// Result says what was done.
type Result struct {
	Folder  string // the HOPS actions folder (made, or kept)
	Example string // the example script, when this install put one there
	// Warning: something the person must be told although the install
	// worked (the example script couldn't be written).
	Warning  string
	Replaced string // the version of the helper that was running, if not this one
	// Later: the installed copy is removed after this program exits, and
	// the process doing that shows the final message (Windows).
	Later bool
}

// Install installs, or upgrades in place, and starts the helper. Upgrading
// keeps the helper's settings (its connections and chosen folder).
func (in *Installer) Install() (Result, error) {
	var res Result
	if in.Elevated != nil && in.Elevated() {
		return res, ErrElevated
	}
	prev, stopped, err := in.stopRunning()
	if err != nil {
		return res, err
	}
	if prev != "" && prev != in.Version {
		res.Replaced = prev
	}
	fail := func(format string, args ...any) (Result, error) {
		err := fmt.Errorf(format, args...)
		if stopped {
			err = fmt.Errorf("%w. %s", err, NotRunningText)
		}
		return res, err
	}
	// The run file is how the new helper says it's up; an old one must
	// never stand in for it.
	if err := os.Remove(in.runPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fail("clearing the old helper's run file: %w", err)
	}
	if err := copyFile(in.Self, in.Target); err != nil {
		return fail("copying the helper to %s: %w", in.Target, err)
	}
	// Until the settings name a folder (a first install, or one that
	// failed part way), make the default one. After that it is the
	// person's: an upgrade never makes a folder they deleted again.
	if in.settingsFolder() == "" {
		folder, err := in.Sys.DefaultFolder()
		isNew := false
		if err == nil {
			_, serr := os.Stat(folder)
			isNew = errors.Is(serr, os.ErrNotExist)
			err = os.MkdirAll(folder, 0o755)
		}
		if err != nil {
			return fail("making the HOPS actions folder: %w", err)
		}
		res.Folder = folder
		// Only a folder made just now gets the example: one that was
		// already there (made by the person, or kept by an uninstall) is
		// theirs, so an example they deleted never comes back.
		if isNew {
			in.putExample(folder, &res)
		}
	}
	// An example whose first write failed is tried again (see putExample).
	if folder, ok := in.pendingExample(); ok && res.Example == "" && res.Warning == "" {
		if st, err := os.Stat(folder); err == nil && st.IsDir() {
			in.putExample(folder, &res)
		} else {
			// The person removed the folder: theirs to remove, so no retry.
			os.Remove(filepath.Join(in.ConfigDir, pendingExampleFile))
		}
	}
	if err := in.Sys.Enable(in.Target); err != nil {
		return fail("turning on start at login: %w", err)
	}
	if err := in.Sys.Register(in.Target, in.Version); err != nil {
		return fail("adding the helper to Apps & features: %w", err)
	}
	if err := in.Sys.Start(in.Target); err != nil {
		return fail("starting the helper: %w", err)
	}
	return res, in.waitRunning()
}

// Uninstall stops the helper and removes it, its start at login and its
// own files. The HOPS actions folder is never touched, wherever it is;
// Result.Folder names it. If the helper won't stop, nothing is removed.
// Otherwise every step is tried, and every failure is reported.
func (in *Installer) Uninstall() (Result, error) {
	var res Result
	if uninstallRefusesElevated && in.Elevated != nil && in.Elevated() {
		return res, ErrElevated
	}
	if _, _, err := in.stopRunning(); err != nil {
		return res, fmt.Errorf("%w. Nothing was removed", err)
	}
	var errs []error
	if err := in.Sys.Disable(); err != nil {
		errs = append(errs, fmt.Errorf("turning off start at login: %w", err))
	}
	if err := in.Sys.Unregister(); err != nil {
		errs = append(errs, fmt.Errorf("removing the helper from Apps & features: %w", err))
	}
	res.Folder = in.folder()
	if err := in.removeOwnFiles(res.Folder); err != nil {
		errs = append(errs, fmt.Errorf("removing the helper's settings: %w", err))
	}
	if _, err := os.Stat(in.Target); err == nil {
		final := UninstalledText + res.Folder
		if len(errs) > 0 {
			final = UninstallFailedText + errors.Join(errs...).Error()
		}
		later, err := in.Sys.RemoveTarget(in.Target, SamePath(in.Self, in.Target), final)
		if err != nil {
			errs = append(errs, fmt.Errorf("removing %s: %w", in.Target, err))
		}
		res.Later = later && err == nil
	}
	return res, errors.Join(errs...)
}

// ownFiles are the helper's own files in ConfigDir, by name and pattern.
var ownFiles = []string{pendingExampleFile, "settings.json", "settings.json.unreadable-*", ".settings-*.tmp",
	"helper.lock", "helper.run", ".helper.run-*", "helper.log", "helper.log.1"}

// removeOwnFiles removes only the helper's own files, matched by exact
// name (so a file of the person's that differs only in case, on Windows,
// is not one of them), then the folder if that leaves it empty, and never
// when it is, or holds, the actions folder.
func (in *Installer) removeOwnFiles(actions string) error {
	entries, err := os.ReadDir(in.ConfigDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		for _, pat := range ownFiles {
			if ok, _ := path.Match(pat, e.Name()); ok && !e.IsDir() {
				if err := os.Remove(filepath.Join(in.ConfigDir, e.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
					errs = append(errs, err)
				}
				break
			}
		}
	}
	if actions != "" && settings.PathWithin(runtime.GOOS, actions, in.ConfigDir) {
		return errors.Join(errs...)
	}
	if left, err := os.ReadDir(in.ConfigDir); err == nil && len(left) == 0 {
		if err := os.Remove(in.ConfigDir); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// settingsFolder is the folder the settings name, or "".
func (in *Installer) settingsFolder() string {
	var s struct {
		Folder string `json:"folder"`
	}
	if b, err := os.ReadFile(filepath.Join(in.ConfigDir, "settings.json")); err == nil {
		if json.Unmarshal(b, &s) == nil {
			return s.Folder
		}
	}
	return ""
}

// folder is the HOPS actions folder in use: the chosen one, else the
// default.
func (in *Installer) folder() string {
	if f := in.settingsFolder(); f != "" {
		return f
	}
	if f, err := in.Sys.DefaultFolder(); err == nil {
		return f
	}
	return "(unknown)"
}

// stopRunning stops the helper running for this account, if there is one:
// politely, then by force. It returns that helper's version and whether it
// stopped one.
func (in *Installer) stopRunning() (version string, stopped bool, err error) {
	held, err := lockHeld(in.lockPath())
	if err != nil {
		return "", false, fmt.Errorf("checking for a running HOPS helper: %w", err)
	}
	if !held {
		return "", false, nil
	}
	var info instance.Info
	deadline := time.Now().Add(2 * time.Second) // it may have only just started
	for {
		info, err = instance.ReadInfo(in.runPath())
		if err == nil || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		return "", false, fmt.Errorf("a HOPS helper is running but can't be identified to stop it (%v). Quit it, then run this again", err)
	}
	if info.PID == os.Getpid() {
		return "", false, nil
	}
	for _, force := range []bool{false, true} {
		if err := in.Sys.Signal(info.PID, force); err != nil {
			return info.Version, false, fmt.Errorf("stopping the running HOPS helper (process %d): %w", info.PID, err)
		}
		if in.waitFree() {
			return info.Version, true, nil
		}
	}
	return info.Version, false, fmt.Errorf("the running HOPS helper (process %d) didn't stop. Quit it, then run this again", info.PID)
}

func (in *Installer) waitFree() bool {
	deadline := time.Now().Add(in.StopWait)
	for {
		held, err := lockHeld(in.lockPath())
		if err == nil && !held {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// waitRunning waits for the new helper to write its run file and answer
// hello with this version on that port. It never takes the helper's lock
// to look: a helper starting just then would find the lock taken and quit
// as "already running". The run file was removed before the start, so only
// the new helper can have written it.
func (in *Installer) waitRunning() error {
	deadline := time.Now().Add(in.StartWait)
	why := "it never said it was up (no run file)"
	for {
		info, err := instance.ReadInfo(in.runPath())
		if err == nil {
			app, ver, herr := in.Hello(info.Port)
			switch {
			case herr != nil:
				why = fmt.Sprintf("it didn't answer on port %d: %v", info.Port, herr)
			case app != "hops-helper":
				why = fmt.Sprintf("something else (%q) answered on port %d", app, info.Port)
			case ver != in.Version:
				why = fmt.Sprintf("version %s answered, not %s", ver, in.Version)
			default:
				return nil
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			why = err.Error()
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the HOPS helper was installed but didn't start: %s. Its log: %s", why, in.Sys.LogHint())
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// Hello asks the helper on 127.0.0.1:port who it is.
func Hello(port int) (app, version string, err error) {
	c := &http.Client{Timeout: 2 * time.Second}
	resp, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/v1/hello", port))
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	var h struct {
		App     string `json:"app"`
		Version string `json:"version"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&h); err != nil {
		return "", "", fmt.Errorf("unreadable answer (%s): %w", resp.Status, err)
	}
	return h.App, h.Version, nil
}

// copyFile copies src to dst through a temp file in dst's folder and a
// rename, so dst is never half-written. Windows may hold an exe that has
// only just quit for a moment, so the rename is retried briefly.
func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	r, err := os.Open(src)
	if err != nil {
		return err
	}
	defer r.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".hops-helper-*.new")
	if err != nil {
		return err
	}
	_, cerr := io.Copy(tmp, r)
	serr := tmp.Sync()
	clerr := tmp.Close()
	if err := errors.Join(cerr, serr, clerr, os.Chmod(tmp.Name(), 0o755)); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		err = os.Rename(tmp.Name(), dst)
		if err == nil || time.Now().After(deadline) {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}
