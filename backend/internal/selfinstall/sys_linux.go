package selfinstall

import (
	"bytes"
	"cmp"
	"context"
	"debug/elf"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// linuxSys is a Linux computer with systemd. Whatever could change something outside the folders it is given goes
// through a field, which the tests replace.
type linuxSys struct {
	layout  Layout
	proc    string                            // /proc
	units   []string                          // the folders systemd reads service files from
	tool    func(name string) (string, error) // the full path of one of the system's tools
	run     func(limit time.Duration, program string, args ...string) (out, said string, err error)
	note    func(string)                    // for the installer's log
	noted   map[string]bool                 // what it was told
	look    func() (hopsfind.Result, error) // every HOPS that is running
	process func(pid int) (process, error)
	chown   func(in *os.Root, name string, uid, gid int) error
	now     func() time.Time
	sleep   func(time.Duration)
}

// OS is this computer, with everything in l's places. note gets what a tool of the system's that did its work said besides,
// for the log: it may be a warning. ErrNoSystemd: this computer has no systemd.
func OS(l Layout, note func(string)) (Sys, error) {
	switch st, err := os.Stat("/run/systemd/system"); { // what sd_booted(3) looks at
	case errors.Is(err, fs.ErrNotExist), err == nil && !st.IsDir():
		return nil, ErrNoSystemd
	case err != nil:
		return nil, couldnt("find out whether this computer uses systemd, in", "/run/systemd/system", err)
	}
	if _, err := systemTool("systemctl"); err != nil {
		return nil, err
	}
	all := hopsfind.Default()
	running := hopsfind.Search{ProcDir: all.ProcDir, SelfPID: all.SelfPID}
	return &linuxSys{layout: l, proc: all.ProcDir, units: all.UnitDirs, tool: systemTool, run: runTool,
		look:    func() (hopsfind.Result, error) { return lookForRunning(running) },
		process: openProcess, chown: (*os.Root).Lchown, note: note, noted: map[string]bool{}, now: time.Now, sleep: time.Sleep}, nil
}

func (s *linuxSys) Root() bool            { return os.Geteuid() == 0 }
func (s *linuxSys) Now() time.Time        { return s.now() }
func (s *linuxSys) Sleep(d time.Duration) { s.sleep(d) }

// Sudo is only false when it is sure that there is none.
func (s *linuxSys) Sudo() bool {
	_, err := s.tool("sudo")
	return !isMissing(err)
}

func (s *linuxSys) Health(host string, port int) (Health, error) { return askHealth(host, port) }

// ---- the system's tools ----

// toolDirs are the only folders a tool that root runs is taken from: never PATH, which sudo may keep from the account
// that typed the command.
var toolDirs = []string{"/usr/sbin", "/usr/bin", "/sbin", "/bin"}

// systemTool is the full path of name in toolDirs, or a *noToolError.
func systemTool(name string) (string, error) {
	for _, d := range toolDirs {
		p := filepath.Join(d, name)
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o111 != 0 {
			return p, nil
		}
	}
	return "", &noToolError{name}
}

type noToolError struct{ name string }

func (e *noToolError) Error() string {
	return "this computer has no program " + named(e.name) + " in " + strings.Join(toolDirs, ", ")
}

func isMissing(err error) bool {
	var none *noToolError
	return errors.As(err, &none)
}

// toolError is a tool that failed.
type toolError struct {
	line  string // the command
	said  string // on its error output, on one line; "" when it said nothing
	code  int    // its exit code, -1 when it didn't get as far
	cause error
}

func (e *toolError) Error() string {
	if e.said != "" {
		return e.line + ": " + e.cause.Error() + " (" + e.said + ")"
	}
	return e.line + ": " + e.cause.Error()
}
func (e *toolError) Unwrap() error { return e.cause }

// failed is couldnt for what a tool did: its reason is in the tool's own words.
func failed(what string, err error) error {
	reason := ""
	var tool *toolError
	var words *problem
	switch {
	case errors.As(err, &words), isMissing(err):
		reason = err.Error()
	case errors.As(err, &tool) && tool.said != "":
		reason = "this computer's reason is " + named(tool.said)
	default:
		reason = why(err)
	}
	return &problem{"couldn't " + what + ": " + reason, err}
}

const (
	askLimit    = 30 * time.Second // for a tool that only looks, or makes a small change
	changeLimit = 5 * time.Minute  // to start or stop a service: systemd's own limit is 90 seconds, unless its file says more
)

// runTool runs a tool and gives what it printed, and apart from that what it said on its error output, on one line: that is
// in the error too. It gets no environment of the person's, and speaks English.
func runTool(limit time.Duration, program string, args ...string) (out, said string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...) // #nosec G204 -- a tool of the system's by its full path, never through a shell
	cmd.Env = []string{"PATH=" + strings.Join(toolDirs, ":"), "LC_ALL=C.UTF-8"}
	cmd.Dir = "/"
	cmd.WaitDelay = time.Second
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // Ctrl+C in the terminal is for this program, which says what it means
	var printed, aside bytes.Buffer
	cmd.Stdout, cmd.Stderr = &printed, &aside
	err = cmd.Run()
	out, said = printed.String(), strings.Join(strings.Fields(aside.String()), " ")
	if err == nil {
		return out, said, nil
	}
	e := &toolError{line: strings.Join(append([]string{program}, args...), " "), said: said, code: -1, cause: err}
	if ctx.Err() != nil {
		e.cause, e.said = errors.Join(ctx.Err(), err), "it took longer than "+hopstime.DurationWords(limit)
	} else if exit := (*exec.ExitError)(nil); errors.As(err, &exit) {
		e.code = exit.ExitCode()
	}
	return out, said, e
}

// use runs a tool by its name. What it says besides its answer goes to note, once: many are asked again and again.
func (s *linuxSys) use(limit time.Duration, name string, args ...string) (string, error) {
	path, err := s.tool(name)
	if err != nil {
		return "", err
	}
	out, said, err := s.run(limit, path, args...)
	if err == nil && said != "" {
		line := strings.Join(append([]string{name}, args...), " ") + " said: " + named(said)
		if !s.noted[line] {
			s.noted[line] = true
			s.note(line)
		}
	}
	return out, err
}

func exitCode(err error) int {
	var tool *toolError
	if errors.As(err, &tool) {
		return tool.code
	}
	return -1
}

// ---- services ----

// unitName is a service's name with ".service", refused when it isn't one.
func unitName(service string) (string, error) {
	name := strings.TrimSuffix(service, ".service") + ".service"
	if len(name) > 255 || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "-") ||
		strings.ContainsFunc(name, func(r rune) bool {
			return (r < '0' || r > '9') && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && !strings.ContainsRune(`:-_.\@`, r)
		}) {
		return "", &problem{named(service) + " isn't the name of a service", fs.ErrInvalid}
	}
	return name, nil
}

func (s *linuxSys) Start(service string) error {
	unit, err := unitName(service)
	if err != nil {
		return err
	}
	// Without this, systemd refuses one that has failed too often in a short time. It is an error too for one that never
	// ran, so it only counts when the start fails.
	_, resetErr := s.use(askLimit, "systemctl", "reset-failed", "--", unit)
	if _, err := s.use(changeLimit, "systemctl", "start", "--", unit); err != nil {
		err = failed("start the service "+named(unit), err)
		if resetErr != nil {
			err = also(err, failed("clear its earlier failures", resetErr))
		}
		return err
	}
	return nil
}

func (s *linuxSys) Running(service string) (bool, error) {
	unit, err := unitName(service)
	if err != nil {
		return false, err
	}
	switch state, err := s.state(unit); state {
	case "active", "reloading", "refreshing":
		return true, err
	default:
		return false, err // activating: it is between 2 tries
	}
}

// property is what systemd says of a unit under one or more names, each on a line of its own ("MainPID=812").
func (s *linuxSys) property(what, unit string, wanted ...string) (map[string]string, error) {
	args := []string{"show"}
	for _, name := range wanted {
		args = append(args, "--property="+name)
	}
	out, err := s.use(askLimit, "systemctl", append(args, "--", unit)...)
	if err != nil {
		return nil, failed(what, err)
	}
	said := map[string]string{}
	for line := range strings.Lines(out) {
		if name, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			said[name] = value
		}
	}
	for _, name := range wanted {
		if _, ok := said[name]; !ok {
			return nil, &problem{"couldn't " + what + ": systemd's answer was " + named(strings.TrimSpace(out)), fs.ErrInvalid}
		}
	}
	return said, nil
}

// state is what systemd calls a unit's state now: one of the 8 it has.
func (s *linuxSys) state(unit string) (string, error) {
	what := "find out whether " + named(unit) + " is running"
	said, err := s.property(what, unit, "ActiveState")
	if err != nil {
		return "", err
	}
	state := said["ActiveState"]
	if !slices.Contains([]string{"active", "reloading", "refreshing", "inactive", "failed", "activating", "deactivating", "maintenance"}, state) {
		return "", &problem{"couldn't " + what + ": systemd's answer was " + named("ActiveState="+state), fs.ErrInvalid}
	}
	return state, nil
}

// triggers is the timers, sockets and paths that would start a service: all that systemd knows, on or off.
func (s *linuxSys) triggers(unit string) ([]string, error) {
	said, err := s.property("find out what starts the service "+named(unit), unit, "TriggeredBy")
	return strings.Fields(said["TriggeredBy"]), err
}

// startAgain refuses a service that one of its triggers would start again after it was stopped: now, or once the computer
// has started again.
func (s *linuxSys) startAgain(unit string) error {
	units, err := s.triggers(unit)
	if err != nil {
		return err
	}
	again := &StartedAgainBy{Service: unit}
	for _, u := range units {
		state, err := s.state(u)
		if err != nil {
			return err
		}
		on := state != "inactive" && state != "failed"
		if !on {
			if on, _, err = s.enabled(u); err != nil {
				return &problem{"couldn't find out whether " + named(u) + " would start the service " + named(unit) + " again: " + err.Error(), err}
			}
		}
		if on {
			again.Units = append(again.Units, u)
		}
	}
	if len(again.Units) > 0 {
		return again
	}
	return nil
}

func (s *linuxSys) SetBoot(service string, on bool) error {
	unit, err := unitName(service)
	if err != nil {
		return err
	}
	what := "stop the service " + named(unit) + " from starting with the computer"
	if on {
		what = "make the service " + named(unit) + " start with the computer"
		_, err = s.use(askLimit, "systemctl", "enable", "--", unit)
	} else {
		err = s.disable(unit)
	}
	if err != nil {
		return failed(what, err)
	}
	starts, how, err := s.enabled(unit)
	if err == nil && !on && !starts {
		starts, how, err = s.triggerEnabled(unit)
	}
	if err != nil {
		return &problem{"couldn't " + what + ": " + err.Error(), err}
	}
	if starts != on {
		return &problem{"couldn't " + what + ": systemd did as it was asked, but " + how, fs.ErrInvalid}
	}
	return nil
}

// disable stops a service from starting with the computer. systemctl disable would also remove the service file itself
// when that is a link to a file elsewhere, and it has to stay, to be started again: then only the links that start the
// service are removed.
func (s *linuxSys) disable(unit string) error {
	dir := filepath.Dir(s.layout.Unit())
	file := filepath.Join(dir, unit)
	info, err := os.Lstat(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return couldnt("look at", file, err)
	}
	if err != nil || info.Mode()&fs.ModeSymlink == 0 {
		_, err := s.use(askLimit, "systemctl", "disable", "--", unit)
		return err
	}
	links, err := startLinks([]string{dir}, unit)
	if err != nil {
		return err
	}
	for _, link := range links {
		if err := do.Remove(link); err != nil {
			return couldnt("remove the link", link, err)
		}
	}
	return s.reload()
}

// startLinks is the links in systemd's folders that make a unit start with another one.
func startLinks(dirs []string, unit string) (links []string, err error) {
	for _, d := range dirs {
		entries, err := os.ReadDir(d)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, couldnt("read the folder", d, err)
		}
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".wants") && !strings.HasSuffix(e.Name(), ".requires") {
				continue
			}
			link := filepath.Join(d, e.Name(), unit)
			if there, err := exists(link); err != nil {
				return nil, err
			} else if there {
				links = append(links, link)
			}
		}
	}
	return links, nil
}

// enabled is whether a unit starts with the computer by itself, and how that is known. A link in one of systemd's folders
// makes it start whatever systemctl calls it.
func (s *linuxSys) enabled(unit string) (starts bool, how string, err error) {
	out, err := s.use(askLimit, "systemctl", "is-enabled", "--", unit)
	state := strings.TrimSpace(out)
	if state == "" { // its exit code only says yes or no
		if err == nil {
			err = &problem{"systemd gave no answer", fs.ErrInvalid}
		}
		return false, "", failed("find out whether "+named(unit)+" starts with the computer now", err)
	}
	if strings.HasPrefix(state, "enabled") {
		return true, "it still says that " + named(unit) + " is " + named(state), nil
	}
	links, err := startLinks(s.units, unit)
	if err != nil {
		return false, "", err
	}
	if len(links) > 0 {
		return true, "the link " + named(links[0]) + " starts it", nil
	}
	return false, "it says that " + named(unit) + " is " + named(state), nil
}

// triggerEnabled is whether something else that starts with the computer starts a service.
func (s *linuxSys) triggerEnabled(unit string) (starts bool, how string, err error) {
	units, err := s.triggers(unit)
	if err != nil {
		return false, "", err
	}
	for _, u := range units {
		if on, _, err := s.enabled(u); err != nil || on {
			return on, named(u) + " starts it too. To turn that off, " + turnUnitsOff([]string{u}), err
		}
	}
	return false, "", nil
}

func (s *linuxSys) reload() error {
	if _, err := s.use(askLimit, "systemctl", "daemon-reload"); err != nil {
		return failed("have systemd read its service files again", err)
	}
	return nil
}

func (s *linuxSys) MoveUnit(from, to string) error {
	if err := moveUnitFiles(from, to); err != nil {
		return err
	}
	err := s.relabel(to, to+".d")
	if err == nil {
		err = s.reload()
	}
	if err == nil {
		return nil
	}
	at, _, back := moveParts(to, from)
	if back == nil {
		back = s.reload()
	}
	if back != nil {
		return wholeIn(also(err, back), unitWhole, at)
	}
	return err
}

func (s *linuxSys) WriteUnit(text string) error {
	if err := writeUnitFile(s.layout.Unit(), text); err != nil {
		return err
	}
	if err := s.relabel(s.layout.Unit()); err != nil {
		return err
	}
	return s.reload()
}

func (s *linuxSys) Label(path string) error {
	if there, err := exists(path); err != nil {
		return err
	} else if !there {
		return couldnt("set the SELinux label of", path, fs.ErrNotExist)
	}
	return s.relabel(path)
}

// relabel gives what was put somewhere the SELinux label of its place. Without restorecon a computer doesn't use them.
func (s *linuxSys) relabel(paths ...string) error {
	args := []string{"-R"}
	for _, p := range paths {
		there, err := exists(p)
		if err != nil {
			return err
		}
		if there {
			args = append(args, p)
		}
	}
	if _, err := s.use(changeLimit, "restorecon", args...); err != nil && !isMissing(err) {
		return failed("set the SELinux label of "+named(paths[0]), err)
	}
	return nil
}

func (s *linuxSys) UnitHere() (UnitOptions, error) {
	a, err := s.account()
	if err != nil {
		return UnitOptions{}, err
	}
	if a == nil {
		return UnitOptions{}, noAccount()
	}
	o := UnitOptions{Group: strconv.Itoa(a.gid)}
	switch out, err := s.use(askLimit, "getent", "group", o.Group); {
	case err == nil:
		if name, _, _ := strings.Cut(out, ":"); systemName.MatchString(name) {
			o.Group = name
		}
	case exitCode(err) != notInDatabase:
		return UnitOptions{}, failed("look for the group of the account "+named(ourAccount), err)
	}
	// It ends with an error, and says "none", when this isn't a container.
	out, err := s.use(askLimit, "systemd-detect-virt", "--container")
	kind := strings.TrimSpace(out)
	switch {
	case isMissing(err), kind == "none":
	case err != nil:
		return UnitOptions{}, failed("find out whether this computer is a container", err)
	default:
		o.Container = kind
	}
	systemctl, err := s.tool("systemctl")
	if err != nil {
		return UnitOptions{}, err
	}
	o.Native = sameProcessor(systemctl)
	return o, nil
}

// sameProcessor: a program of systemd's is made for the processor HOPS is. A 64-bit HOPS on a 32-bit system, or a file that
// can't be told, is a no: only one line that protects HOPS more is then left out of its service file.
func sameProcessor(program string) bool {
	f, err := elf.Open(program)
	if err != nil {
		return false
	}
	defer f.Close()
	return f.Class == elf.ELFCLASS64 && f.Machine == map[string]elf.Machine{"amd64": elf.EM_X86_64, "arm64": elf.EM_AARCH64}[runtime.GOARCH]
}

const (
	statusLines = 12 // the rest is what it says in the log, or the programs it runs
	logLines    = 200
	mostOfLog   = 64 << 10
)

func (s *linuxSys) Log(service string, since time.Time) string {
	unit, err := unitName(service)
	if err != nil {
		return "(" + err.Error() + ")"
	}
	return s.statusNow(unit) + "\n\n" + s.logSince(unit, since)
}

func (s *linuxSys) statusNow(unit string) string {
	out, err := s.use(askLimit, "systemctl", "status", "--no-pager", "--full", "--lines=0", "--", unit)
	if strings.TrimSpace(out) == "" { // its exit code says how the service is, so only no answer is a failure
		if err == nil {
			err = &problem{"it gave no answer", fs.ErrInvalid}
		}
		return "(" + failed("ask systemd how the service "+named(unit)+" is", err).Error() + ")"
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	return strings.Join(lines[:min(len(lines), statusLines)], "\n")
}

func (s *linuxSys) logSince(unit string, since time.Time) string {
	// Without --quiet, an empty log is a line that says so.
	out, err := s.use(askLimit, "journalctl", "--quiet", "--no-pager", "--lines="+strconv.Itoa(logLines),
		"--since=@"+strconv.FormatInt(since.Unix(), 10), "--unit="+unit)
	out = strings.TrimSpace(out)
	if len(out) > mostOfLog {
		out = "(only the end)\n" + strings.ToValidUTF8(out[len(out)-mostOfLog:], "")
	}
	if err != nil {
		return strings.TrimSpace(out + "\n(" + failed("read the log of the service "+named(unit), err).Error() + ")")
	}
	if out == "" {
		return "(the service " + named(unit) + " wrote nothing in the log)"
	}
	return out
}

// ---- stopping and starting the old one ----

const (
	watchFor = 10 * time.Second // that nothing starts it again
	endLimit = time.Minute      // to end after it was asked to: it may be finishing a backup
)

// lookForRunning finds the running HOPSes only: looking through the services too takes a small computer long, and this is
// done every second.
func lookForRunning(s hopsfind.Search) (hopsfind.Result, error) {
	if _, err := os.ReadDir(s.ProcDir); err != nil {
		return hopsfind.Result{}, couldnt("look at the running programs in", s.ProcDir, err)
	}
	return s.Installs(""), nil
}

func (s *linuxSys) Stop(old hopsfind.Install) error {
	if err := refuseStop(Linux, old, nil); err != nil {
		return err
	}
	before, err := s.look()
	if err != nil {
		return err
	}
	if old.Kind == hopsfind.SystemService {
		if old.Service, err = unitName(old.Service); err != nil {
			return err
		}
	}
	if err := refuseStop(Linux, old, before.Installs); err != nil {
		return err
	}
	if old.Kind == hopsfind.SystemService {
		if err := s.startAgain(old.Service); err != nil {
			return err
		}
		if _, err := s.use(changeLimit, "systemctl", "stop", "--", old.Service); err != nil {
			return failed("stop the service "+named(old.Service), err)
		}
	} else if old.PID != 0 {
		if err := s.end(old); err != nil {
			return err
		}
	}
	return s.staysStopped(old, before)
}

// staysStopped watches that no HOPS uses the old one's data folder.
func (s *linuxSys) staysStopped(old hopsfind.Install, before hopsfind.Result) error {
	until := s.now().Add(watchFor)
	for {
		res, err := s.look()
		if err != nil {
			return err
		}
		for _, in := range res.Installs {
			uses, unsure := usesData(in, old.DataDir)
			if !uses {
				continue
			}
			was := slices.ContainsFunc(before.Installs, func(b hopsfind.Install) bool { return b.PID == in.PID })
			return &StillRunning{HOPS: in, Again: !was, Unsure: unsure}
		}
		for _, line := range res.Blocked { // the ones from before were said when HOPS was looked for
			if !slices.Contains(before.Blocked, line) {
				return &problem{"couldn't make sure that HOPS stays stopped: " + line, fs.ErrPermission}
			}
		}
		if !s.now().Before(until) {
			return nil
		}
		s.sleep(time.Second)
	}
}

// process is a running program that is held on to, so that a signal can't reach another one that gets its number.
type process interface {
	Signal(os.Signal) error // os.ErrProcessDone when it has ended
	Release() error
}

// openProcess holds on to a process: by a pidfd, or on a Linux without them (before 5.3) by its number alone.
func openProcess(pid int) (process, error) { return os.FindProcess(pid) }

// end asks a HOPS that was started by hand to end, and waits until it has. What has its number now is first held on to and
// then looked at: only the same HOPS gets the signal.
func (s *linuxSys) end(old hopsfind.Install) error {
	what := "stop HOPS (process " + strconv.Itoa(old.PID) + ")"
	p, err := s.process(old.PID)
	if err != nil {
		return couldntDo(what, err)
	}
	defer func() { _ = p.Release() }()
	running := func() (bool, error) {
		res, err := s.look()
		return slices.ContainsFunc(res.Installs, func(in hopsfind.Install) bool {
			return in.PID == old.PID && in.Kind == hopsfind.ByHand && (in.StartedBy == "" || signedIn(&in)) && sameData(in.DataDir, old.DataDir)
		}), err
	}
	is, err := running()
	if err != nil {
		return err
	}
	if !is {
		exe, err := os.Readlink(filepath.Join(s.proc, strconv.Itoa(old.PID), "exe"))
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
			return nil // it has ended already
		}
		if err != nil {
			return couldntDo(what, err)
		}
		return &problem{"process " + strconv.Itoa(old.PID) + " isn't the HOPS that was found any more: that has ended, and " + named(exe) +
			" has its number now, which was left alone. Run this command again, so that it looks for HOPS afresh", os.ErrProcessDone}
	}
	if err := p.Signal(syscall.SIGTERM); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return couldntDo(what, err)
	}
	for until := s.now().Add(endLimit); ; s.sleep(time.Second) {
		if is, err := running(); err != nil || !is {
			return err
		}
		if !s.now().Before(until) {
			return &StillRunning{HOPS: old}
		}
	}
}

func couldntDo(what string, err error) error {
	return &problem{"couldn't " + what + ": " + why(err), err}
}

func (s *linuxSys) StartOld(old hopsfind.Install) (bool, error) {
	if err := stoppable(old); err != nil {
		return false, err
	}
	if old.Kind == hopsfind.ByHand {
		return true, nil
	}
	return false, s.Start(old.Service)
}

// ---- the account ----

// account is what the computer knows of the account hops.
type account struct {
	uid, gid int
	shell    string
}

// Homes says so when not even root's is known: then nothing is known of the others either.
func (s *linuxSys) Homes() ([]string, error) {
	what := "look for the home folders of this computer's accounts"
	out, err := s.use(askLimit, "getent", "passwd")
	if err != nil {
		return nil, failed(what, err)
	}
	var homes []string
	for line := range strings.Lines(out) {
		f := strings.Split(strings.TrimSpace(line), ":")
		if len(f) != 7 || !filepath.IsAbs(f[5]) {
			continue
		}
		if uid, err := strconv.Atoi(f[2]); err == nil && (uid == 0 || s.person(&account{uid: uid, shell: f[6]})) {
			homes = append(homes, f[5])
		}
	}
	if len(homes) == 0 {
		return nil, &problem{"couldn't " + what + ": there is none in this computer's answer", fs.ErrInvalid}
	}
	return homes, nil
}

// notInDatabase is getent's exit code for a name that isn't there. Any other is a failure to look.
const notInDatabase = 2

// account is nil when there is none.
func (s *linuxSys) account() (*account, error) {
	what := "look for the account " + named(ourAccount)
	out, err := s.use(askLimit, "getent", "passwd", ourAccount)
	if exitCode(err) == notInDatabase {
		return nil, nil
	}
	if err != nil {
		return nil, failed(what, err)
	}
	f := strings.Split(strings.TrimSpace(out), ":")
	if len(f) != 7 {
		return nil, &problem{"couldn't " + what + ": this computer's answer was " + named(strings.TrimSpace(out)), fs.ErrInvalid}
	}
	uid, err1 := strconv.Atoi(f[2])
	gid, err2 := strconv.Atoi(f[3])
	if err := errors.Join(err1, err2); err != nil {
		return nil, &problem{"couldn't " + what + ": its numbers in this computer's answer aren't numbers: " + named(strings.TrimSpace(out)), err}
	}
	return &account{uid: uid, gid: gid, shell: f[6]}, nil
}

func noAccount() error {
	return &problem{"there is no account " + named(ourAccount) + " on this computer", fs.ErrNotExist}
}

// person: the account looks like one that somebody signs in with, by its number or its shell.
func (s *linuxSys) person(a *account) bool {
	shell := filepath.Base(a.shell)
	return a.uid >= s.firstPerson() || shell != "nologin" && shell != "false"
}

// firstPerson is the lowest number of a person's account: UID_MIN in /etc/login.defs, or its usual value.
func (s *linuxSys) firstPerson() int {
	const usual = 1000
	b, err := os.ReadFile(s.layout.at("/etc/login.defs"))
	if err != nil {
		return usual
	}
	for line := range strings.Lines(string(b)) {
		if f := strings.Fields(line); len(f) > 1 && f[0] == "UID_MIN" {
			if n, err := strconv.Atoi(f[1]); err == nil {
				return n
			}
		}
	}
	return usual
}

func (s *linuxSys) Account() (made Made, warning string, err error) {
	a, err := s.account()
	if err != nil {
		return Made{}, "", err
	}
	if a != nil {
		if s.person(a) {
			return Made{}, "The account " + named(ourAccount) + " was already on this computer, and it looks like one that a person signs in with (its number is " +
				strconv.Itoa(a.uid) + " and its shell is " + named(a.shell) + "). HOPS will run as that account, so whoever signs in with it can read and change HOPS's data. If that is all right, there is nothing to do.", nil
		}
		return Made{}, "", nil
	}
	there, err := s.group()
	if err != nil {
		return Made{}, "", err
	}
	if there { // whoever is in it could read HOPS's data, and removing the account later could take it away
		return Made{}, "", &problem{"couldn't make the account " + named(ourAccount) + " that HOPS runs as: this computer has no such account, but it does have the group " +
			named(ourAccount) + ", and HOPS needs that name for a group of its own. If nothing uses that group, remove it, then run this command again. To remove it, type: sudo groupdel " +
			ourAccount, fs.ErrExist}
	}
	if err := s.makeAccount(); err != nil {
		return s.halfMade(failed("make the account "+named(ourAccount)+" that HOPS runs as", err))
	}
	if a, err = s.account(); err == nil && a == nil {
		err = &problem{"the account " + named(ourAccount) + " was made, but this computer doesn't know it", fs.ErrNotExist}
	}
	return Made{Account: true, Group: true}, "", err
}

// halfMade is what there is of the account after it couldn't be made: neither part was there before. One that can't be
// looked for may be there.
func (s *linuxSys) halfMade(err error) (Made, string, error) {
	a, accountErr := s.account()
	group, groupErr := s.group()
	if left := errors.Join(accountErr, groupErr); left != nil {
		err = also(err, cmp.Or(accountErr, groupErr))
	}
	return Made{Account: a != nil || accountErr != nil, Group: group || groupErr != nil}, "", err
}

// makeAccount makes a system account with a group of its own, no home folder and no way to sign in: with useradd, or with
// BusyBox's adduser on a small system.
func (s *linuxSys) makeAccount() error {
	shell, err := s.tool("nologin")
	if err != nil {
		shell = "/bin/false" // as good: nobody can sign in with it
	}
	_, err = s.use(askLimit, "useradd", "--system", "--user-group", "--home-dir", s.layout.Data(), "--no-create-home", "--shell", shell, ourAccount)
	if !isMissing(err) {
		return err
	}
	if _, small := s.tool("adduser"); small != nil {
		return &problem{err.Error() + ", and no " + named("adduser") + " either", errors.Join(err, small)}
	}
	if _, err := s.use(askLimit, "addgroup", "-S", ourAccount); err != nil {
		return err
	}
	_, err = s.use(askLimit, "adduser", "-S", "-D", "-H", "-h", s.layout.Data(), "-s", shell, "-G", ourAccount, ourAccount)
	return err
}

// group: there is a group hops.
func (s *linuxSys) group() (bool, error) {
	_, err := s.use(askLimit, "getent", "group", ourAccount)
	if exitCode(err) == notInDatabase {
		return false, nil
	}
	if err != nil {
		return false, failed("look for the group "+named(ourAccount), err)
	}
	return true, nil
}

func (s *linuxSys) RemoveAccount(made Made) error {
	if made.Account {
		a, err := s.account()
		if err != nil {
			return err
		}
		if a != nil && s.person(a) {
			return &problem{"the account " + named(ourAccount) + " wasn't removed: it looks like one that a person signs in with", fs.ErrPermission}
		}
		if a != nil {
			if err := s.useEither("userdel", "deluser"); err != nil {
				return failed("remove the account "+named(ourAccount), err)
			}
		}
	}
	if !made.Group {
		return nil
	}
	// Whether it went with the account is a setting of the computer's. One that stays would be in the way of the next install.
	there, err := s.group()
	if err != nil || !there {
		return err
	}
	if err := s.useEither("groupdel", "delgroup"); err != nil {
		return failed("remove the group "+named(ourAccount), err)
	}
	return nil
}

// useEither runs the first of 2 tools that this computer has on the name hops.
func (s *linuxSys) useEither(usual, small string) error {
	_, err := s.use(askLimit, usual, ourAccount)
	if isMissing(err) {
		_, err = s.use(askLimit, small, ourAccount)
	}
	return err
}

func (s *linuxSys) Own(dir string) error {
	a, err := s.account()
	if err != nil {
		return err
	}
	if a == nil {
		return noAccount()
	}
	f, err := openFolder(dir)
	if err != nil {
		return err
	}
	defer f.close()
	closed, err := s.give(f, a.uid, a.gid)
	if err == nil {
		err = s.relabel(f.real)
	}
	if err == nil { // its owner last: until then the error below is true
		err = chmodIn(f, ".", 0o750)
	}
	if err == nil {
		err = s.chownIn(f, ".", a.uid, a.gid)
	}
	if err != nil && closed {
		return &problem{err.Error() + ". Until this is put right, HOPS can't use the folder " + named(f.name) + ": only root can", err}
	}
	return err
}

func (s *linuxSys) Private(dir string) error {
	f, err := openFolder(dir)
	if err != nil {
		return err
	}
	defer f.close()
	_, err = s.give(f, 0, 0) // closed to HOPS is what it is meant to be
	return err
}

// give closes a folder to all but root, and gives everything in it to an account, which can then change it: a file or folder
// that its owner couldn't change was only open to root. The disk's own lost+found stays root's. A program that has the
// folder open could still swap something in it for a link, so all of it goes by the open folder, which no link leads out of.
// closed: the folder itself is root's now, also after an error.
func (s *linuxSys) give(f *folder, uid, gid int) (closed bool, err error) {
	if err := s.chownIn(f, ".", 0, 0); err != nil {
		return false, err
	}
	if err := chmodIn(f, ".", 0o700); err != nil {
		return true, err
	}
	return true, s.giveAll(f, ".", uid, gid)
}

// giveAll gives what is in the folder in.
func (s *linuxSys) giveAll(f *folder, in string, uid, gid int) error {
	was, err := f.root.Lstat(in)
	if err != nil {
		return couldnt("look at", f.path(in), err)
	}
	names, err := f.names(in, was)
	if err != nil {
		return couldnt("read the folder", f.path(in), err)
	}
	for _, name := range names {
		rel := filepath.Join(in, name)
		info, err := f.root.Lstat(rel)
		if err != nil {
			return couldnt("look at", f.path(rel), err)
		}
		mode := info.Mode().Perm() | 0o600
		switch {
		case rel == lostFound && info.IsDir():
			continue
		case info.Mode()&fs.ModeSymlink != 0: // which has no permissions of its own
			if err := s.chownIn(f, rel, uid, gid); err != nil {
				return err
			}
			continue
		case info.IsDir():
			mode |= 0o700
		}
		if err := s.chownIn(f, rel, uid, gid); err != nil {
			return err
		}
		if err := chmodIn(f, rel, mode); err != nil {
			return err
		}
		if info.IsDir() {
			if err := s.giveAll(f, rel, uid, gid); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *linuxSys) chownIn(f *folder, rel string, uid, gid int) error {
	if err := s.chown(f.root, rel, uid, gid); err != nil {
		return couldnt("set the owner of", f.path(rel), err)
	}
	return nil
}

func chmodIn(f *folder, rel string, mode fs.FileMode) error {
	if err := f.root.Chmod(rel, mode); err != nil {
		return couldnt("set the permissions of", f.path(rel), err)
	}
	return nil
}

// ---- the port ----

func (s *linuxSys) PortHolder(port int) (string, error) {
	sockets, err := s.sockets(port)
	if err != nil || len(sockets) == 0 {
		return "", err
	}
	const unknown = "a program that couldn't be told"
	holders := s.holders(sockets)
	if len(holders) == 0 {
		return unknown, nil
	}
	name, err := os.ReadFile(filepath.Join(s.proc, holders[0], "comm")) // #nosec G304 -- a /proc entry
	if err != nil {
		return unknown + " (process " + holders[0] + ")", nil
	}
	return named(strings.TrimSpace(string(name))) + " (process " + holders[0] + ")", nil
}

func (s *linuxSys) Holds(pid, port int) (bool, error) {
	sockets, err := s.sockets(port)
	if err != nil || len(sockets) == 0 {
		return false, err
	}
	for _, socket := range sockets {
		holders := s.holders([]string{socket})
		if slices.Contains(holders, strconv.Itoa(pid)) {
			return true, nil
		}
		if len(holders) == 0 {
			err = &problem{"couldn't find out whose port " + strconv.Itoa(port) + " is: the program that has it couldn't be seen", fs.ErrNotExist}
		}
	}
	return false, err
}

func (s *linuxSys) Listens(service string, port int) (bool, error) {
	unit, err := unitName(service)
	if err != nil {
		return false, err
	}
	sockets, err := s.sockets(port)
	if err != nil || len(sockets) == 0 {
		return false, err
	}
	what := "find out whether port " + strconv.Itoa(port) + " is the service " + named(unit) + "'s"
	said, err := s.property(what, unit, "MainPID", "ControlGroup")
	if err != nil {
		return false, err
	}
	if _, err := strconv.Atoi(said["MainPID"]); err != nil {
		return false, &problem{"couldn't " + what + ": systemd's answer was " + named(said["MainPID"]), err}
	}
	var unseen error
	for _, socket := range sockets {
		holders := s.holders([]string{socket})
		if len(holders) == 0 {
			unseen = &problem{"the program that has it couldn't be seen", fs.ErrNotExist}
		}
		for _, pid := range holders {
			ours := pid == said["MainPID"]
			if !ours && said["ControlGroup"] != "" {
				var err error
				if ours, err = s.inGroup(pid, said["ControlGroup"]); err != nil {
					unseen = err
				}
			}
			if ours {
				return true, nil
			}
		}
	}
	if unseen != nil {
		return false, &problem{"couldn't " + what + ": " + unseen.Error(), unseen}
	}
	return false, nil
}

// inGroup: a program runs in a control group of systemd's, or in one beneath it.
func (s *linuxSys) inGroup(pid, group string) (bool, error) {
	file := filepath.Join(s.proc, pid, "cgroup")
	b, err := os.ReadFile(file) // #nosec G304 -- a /proc entry
	if err != nil {
		return false, couldnt("read", file, err)
	}
	for line := range strings.Lines(string(b)) {
		// "0::/system.slice/hops.service", or on an older Linux "1:name=systemd:/system.slice/hops.service".
		f := strings.SplitN(strings.TrimSpace(line), ":", 3)
		if len(f) == 3 && (f[1] == "" || f[1] == "name=systemd") && (f[2] == group || strings.HasPrefix(f[2], group+"/")) {
			return true, nil
		}
	}
	return false, nil
}

// sockets is those that listen on a port, by their names in /proc.
func (s *linuxSys) sockets(port int) (all []string, err error) {
	what := "find out what uses port " + strconv.Itoa(port)
	for _, table := range []string{"tcp", "tcp6"} {
		b, err := os.ReadFile(filepath.Join(s.proc, "net", table)) // #nosec G304 -- a /proc entry
		if table == "tcp6" && errors.Is(err, fs.ErrNotExist) {
			continue // this computer has no IPv6
		}
		if err != nil {
			return nil, couldntDo(what, err)
		}
		found, err := listening(string(b), port)
		if err != nil {
			return nil, couldntDo(what, err)
		}
		all = append(all, found...)
	}
	return all, nil
}

// listening is the sockets that listen on a port, in a table of /proc/net.
func listening(table string, port int) (sockets []string, err error) {
	_, lines, _ := strings.Cut(table, "\n") // the first is the names of the columns
	for line := range strings.Lines(lines) {
		const local, state, inode = 1, 3, 9
		f := strings.Fields(line)
		if len(f) <= inode {
			return nil, fmt.Errorf("a line of its list of connections isn't as expected: %q", line)
		}
		_, hex, _ := strings.Cut(f[local], ":")
		n, err := strconv.ParseUint(hex, 16, 16)
		if err != nil {
			return nil, fmt.Errorf("a line of its list of connections isn't as expected: %q", line)
		}
		if int(n) == port && f[state] == "0A" {
			sockets = append(sockets, "socket:["+f[inode]+"]")
		}
	}
	return sockets, nil
}

// holders is the numbers of the programs that have one of the sockets open. That there is one is known, but it may not let
// itself be looked at.
func (s *linuxSys) holders(sockets []string) (pids []string) {
	programs, _ := os.ReadDir(s.proc) // without /proc there were no sockets either
	for _, p := range programs {
		if strings.Trim(p.Name(), "0123456789") != "" {
			continue // only the folders named by a number are programs
		}
		dir := filepath.Join(s.proc, p.Name(), "fd")
		open, _ := os.ReadDir(dir) // of one that has ended, or isn't ours to look at: none
		if slices.ContainsFunc(open, func(o fs.DirEntry) bool {
			to, err := os.Readlink(filepath.Join(dir, o.Name()))
			return err == nil && slices.Contains(sockets, to)
		}) {
			pids = append(pids, p.Name())
		}
	}
	return pids
}
