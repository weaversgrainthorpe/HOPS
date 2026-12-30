package install

// The launchd service (macOS): a LaunchDaemon in the system domain. No
// build tag: the plist text and the launchctl steps are unit-tested
// everywhere, with a fake launchctl.

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// launchdPlistPath is where the LaunchDaemon goes on a real Mac.
const launchdPlistPath = "/Library/LaunchDaemons/" + launchdLabel + ".plist"

// launchdTarget is the service in launchctl's system domain.
const launchdTarget = "system/" + launchdLabel

// launchdThrottle is how soon launchd may start the helper again after it
// failed (launchd's ThrottleInterval). startGap is longer, so a helper
// that keeps failing and being restarted isn't taken for one that runs.
const launchdThrottle = 5

// launchdPath is the PATH the helper, and so its scripts, get: launchd's
// own is only the system folders, without Homebrew (/opt/homebrew/bin on
// Apple silicon, /usr/local/bin on Intel) or Docker Desktop.
const launchdPath = "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"

// launchdStderr is the name of the file launchd gives the helper as
// standard error (the helper keeps it small).
const launchdStderr = "stderr.log"

// launchd is a Service run by launchctl, with its plist at PlistPath.
type launchd struct {
	PlistPath string
	Launchctl string // the launchctl program
	Run       commandRunner
	Sleep     func(time.Duration)

	runs string // "runs" at the last Running
	seen bool
}

// plistEscape escapes text for a plist <string>.
func plistEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

// plistText is the helper's LaunchDaemon. It runs as spec.Account with
// spec.Group as its group (which may read the settings). KeepAlive
// restarts it only when it fails: "run" exits 0 when HOPS removed the
// helper (or it was asked to quit), and then it must stay stopped.
// AbandonProcessGroup stays false, and the helper itself stops the scripts
// it started before it quits (each runs in a process group of its own).
func plistText(spec ServiceSpec) string {
	str := func(s string) string { return "<string>" + plistEscape(s) + "</string>" }
	args := []string{spec.Binary, "run", "--settings", spec.SettingsPath, "--state", spec.StatePath}
	if spec.StderrPath != "" {
		args = append(args, "--stderr", spec.StderrPath)
	}
	var a strings.Builder
	for _, s := range args {
		a.WriteString("\t\t" + str(s) + "\n")
	}
	lines := []string{
		`<?xml version="1.0" encoding="UTF-8"?>`,
		`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">`,
		`<!-- The HOPS helper: runs the scripts in this computer's HOPS actions folder`,
		`     when a tile in HOPS asks. Written by "hops-helper install"; removed by`,
		`     "hops-helper uninstall". Don't edit it: run the install command from HOPS again. -->`,
		`<plist version="1.0">`,
		`<dict>`,
		"\t<key>Label</key>",
		"\t" + str(launchdLabel),
		"\t<key>ProgramArguments</key>",
		"\t<array>",
		strings.TrimSuffix(a.String(), "\n"),
		"\t</array>",
		"\t<key>UserName</key>",
		"\t" + str(spec.Account),
	}
	if spec.Group != "" {
		lines = append(lines, "\t<key>GroupName</key>", "\t"+str(spec.Group))
	}
	if spec.StderrPath != "" {
		lines = append(lines, "\t<key>StandardErrorPath</key>", "\t"+str(spec.StderrPath))
	}
	lines = append(lines,
		"\t<key>EnvironmentVariables</key>",
		"\t<dict>",
		"\t\t<key>PATH</key>",
		"\t\t"+str(launchdPath),
		"\t</dict>",
		"\t<key>WorkingDirectory</key>",
		"\t<string>/</string>",
		"\t<key>RunAtLoad</key>",
		"\t<true/>",
		"\t<key>KeepAlive</key>",
		"\t<dict>",
		"\t\t<key>SuccessfulExit</key>",
		"\t\t<false/>",
		"\t</dict>",
		"\t<key>ThrottleInterval</key>",
		fmt.Sprintf("\t<integer>%d</integer>", launchdThrottle),
		"\t<key>AbandonProcessGroup</key>",
		"\t<false/>",
		"\t<key>ExitTimeOut</key>",
		"\t<integer>20</integer>",
		`</dict>`,
		`</plist>`,
		"",
	)
	return strings.Join(lines, "\n")
}

func (l *launchd) launchctl(args ...string) ([]byte, error) {
	out, err := l.Run(l.Launchctl, args...)
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return out, fmt.Errorf("launchctl %s: %w (%s)", strings.Join(args, " "), err, msg)
		}
		return out, fmt.Errorf("launchctl %s: %w", strings.Join(args, " "), err)
	}
	return out, nil
}

// notFound: launchctl's answer for a service that isn't loaded.
func notFound(out []byte) bool {
	s := string(out)
	return strings.Contains(s, "Could not find service") || strings.Contains(s, "No such process")
}

// print is launchctl print for the service: loaded false when launchd
// doesn't have it. Any other failure is an error, never "not loaded".
func (l *launchd) print() (props map[string]string, loaded bool, err error) {
	out, err := l.Run(l.Launchctl, "print", launchdTarget)
	if err != nil {
		if notFound(out) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("launchctl print %s: %w (%s)", launchdTarget, err, strings.TrimSpace(string(out)))
	}
	// The service's own properties are the lines one tab in; deeper ones
	// belong to nested blocks.
	props = map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		if !strings.HasPrefix(line, "\t") || strings.HasPrefix(line, "\t\t") {
			continue
		}
		if k, v, ok := strings.Cut(strings.TrimSpace(line), " = "); ok {
			props[k] = v
		}
	}
	return props, true, nil
}

func (l *launchd) installed() (bool, error) {
	_, err := os.Stat(l.PlistPath)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// bootoutWait is how long bootout waits for the helper to be gone: it
// stops its scripts first (up to 10 s), within launchd's ExitTimeOut.
const bootoutWait = 30

// bootout unloads the service (stopping it) if launchd has it loaded, and
// waits until launchd no longer has it: launchctl returns at once, while
// the helper may still be stopping its scripts, holding its lock.
func (l *launchd) bootout() error {
	if _, loaded, err := l.print(); err != nil || !loaded {
		return err
	}
	if out, err := l.launchctl("bootout", launchdTarget); err != nil && !notFound(out) {
		return err
	}
	for i := 0; i < bootoutWait; i++ {
		_, loaded, err := l.print()
		if err != nil {
			return err
		}
		if !loaded {
			return nil
		}
		l.Sleep(time.Second)
	}
	return fmt.Errorf("the HOPS helper was still stopping %d seconds after launchctl bootout %s", bootoutWait, launchdTarget)
}

// Install writes the plist and (re)loads it, so it starts now and at every
// boot, and an update runs the new program at once. A service that was
// disabled (launchctl disable) is enabled first, or launchd would refuse
// it.
func (l *launchd) Install(spec ServiceSpec) error {
	if err := writeFileAtomic(l.PlistPath, []byte(plistText(spec)), 0o644); err != nil {
		return fmt.Errorf("writing the service %s: %w", l.PlistPath, err)
	}
	if _, err := l.launchctl("enable", launchdTarget); err != nil {
		return err
	}
	if err := l.bootout(); err != nil {
		return err
	}
	return l.bootstrap()
}

// bootstrap loads the service, so it starts now. launchd may still be
// letting go of the old one just after a bootout, so it is tried a few
// times.
func (l *launchd) bootstrap() error {
	var err error
	for i := 0; i < 5; i++ {
		if i > 0 {
			l.Sleep(time.Second)
		}
		if _, err = l.launchctl("bootstrap", "system", l.PlistPath); err == nil {
			return nil
		}
	}
	return err
}

// Stop unloads it now; its plist stays, so it starts at the next boot.
func (l *launchd) Stop() error {
	if ok, err := l.installed(); !ok {
		return err
	}
	return l.bootout()
}

func (l *launchd) Start() error {
	if _, loaded, err := l.print(); err != nil || loaded {
		return err
	}
	return l.bootstrap()
}

func (l *launchd) Remove() error {
	var errs []error
	if err := l.bootout(); err != nil {
		errs = append(errs, err)
	}
	if err := os.Remove(l.PlistPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		errs = append(errs, fmt.Errorf("removing the service %s: %w", l.PlistPath, err))
	}
	return errors.Join(errs...)
}

// Running asks launchctl for the service's state and runs: "running" is
// running, unless launchd has started it again since the last look (a
// helper that keeps failing). A service launchd doesn't have is not
// running; an answer that can't be read is an error, never "not running".
func (l *launchd) Running() (bool, error) {
	props, loaded, err := l.print()
	if err != nil || !loaded {
		return false, err
	}
	state, ok := props["state"]
	if !ok {
		return false, fmt.Errorf("launchctl print %s: no state in its answer", launchdTarget)
	}
	n := props["runs"]
	restarted := l.seen && n != l.runs
	l.runs, l.seen = n, true
	return state == "running" && !restarted, nil
}
