package selfinstall

import (
	"bytes"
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
	run     func(limit time.Duration, program string, args ...string) (string, error)
	look    func() (hopsfind.Result, error) // every HOPS that is running
	process func(pid int) (process, error)
	chown   func(path string, uid, gid int) error
	now     func() time.Time
	sleep   func(time.Duration)
}

// OS is this computer, with everything in l's places. ErrNoSystemd: it has no systemd.
func OS(l Layout) (Sys, error) {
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
		process: openProcess, chown: os.Lchown, now: time.Now, sleep: time.Sleep}, nil
}

func (s *linuxSys) Root() bool            { return os.Geteuid() == 0 }
func (s *linuxSys) Now() time.Time        { return s.now() }
func (s *linuxSys) Sleep(d time.Duration) { s.sleep(d) }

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

// runTool runs a tool and gives what it printed, not what it said on its error output: that is in the error. It gets no
// environment of the person's, and speaks English.
func runTool(limit time.Duration, program string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...) // #nosec G204 -- a tool of the system's by its full path, never through a shell
	cmd.Env = []string{"PATH=" + strings.Join(toolDirs, ":"), "LC_ALL=C.UTF-8"}
	cmd.Dir = "/"
	cmd.WaitDelay = time.Second
	var out, said bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &said
	err := cmd.Run()
	if err == nil {
		return out.String(), nil
	}
	e := &toolError{line: strings.Join(append([]string{program}, args...), " "), said: strings.Join(strings.Fields(said.String()), " "), code: -1, cause: err}
	if ctx.Err() != nil {
		e.cause, e.said = errors.Join(ctx.Err(), err), "it took longer than "+hopstime.DurationWords(limit)
	} else if exit := (*exec.ExitError)(nil); errors.As(err, &exit) {
		e.code = exit.ExitCode()
	}
	return out.String(), e
}

// use runs a tool by its name.
func (s *linuxSys) use(limit time.Duration, name string, args ...string) (string, error) {
	path, err := s.tool(name)
	if err != nil {
		return "", err
	}
	return s.run(limit, path, args...)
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
	what := "find out whether the service " + named(unit) + " is running"
	out, err := s.use(askLimit, "systemctl", "show", "--property=ActiveState", "--", unit)
	if err != nil {
		return false, failed(what, err)
	}
	switch state := strings.TrimSpace(out); state {
	case "ActiveState=active", "ActiveState=reloading", "ActiveState=refreshing":
		return true, nil
	case "ActiveState=inactive", "ActiveState=failed", "ActiveState=activating", "ActiveState=deactivating", "ActiveState=maintenance":
		return false, nil // activating: it is between 2 tries
	default:
		return false, &problem{"couldn't " + what + ": systemd's answer was " + named(state), fs.ErrInvalid}
	}
}

func (s *linuxSys) SetBoot(service string, on bool) error {
	unit, err := unitName(service)
	if err != nil {
		return err
	}
	word, what := "disable", "stop the service "+named(unit)+" from starting with the computer"
	if on {
		word, what = "enable", "make the service "+named(unit)+" start with the computer"
	}
	// disable also removes the service file itself when it is a link to a file elsewhere. It has to stay, to be started again.
	file := filepath.Join(filepath.Dir(s.layout.Unit()), unit)
	link := ""
	if info, err := os.Lstat(file); err == nil && info.Mode()&fs.ModeSymlink != 0 {
		if link, err = os.Readlink(file); err != nil {
			return couldnt("read", file, err)
		}
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return couldnt("look at", file, err)
	}
	_, err = s.use(askLimit, "systemctl", word, "--", unit)
	if err != nil {
		err = failed(what, err)
	}
	if link != "" {
		if back := s.linkAgain(link, file); back != nil && err != nil {
			return also(err, back)
		} else if back != nil {
			return back
		}
	}
	if err != nil {
		return err
	}
	starts, how, err := s.startsAtBoot(unit)
	if err != nil {
		return &problem{"couldn't " + what + ": " + err.Error(), err}
	}
	if starts != on {
		return &problem{"couldn't " + what + ": systemd did as it was asked, but " + how, fs.ErrInvalid}
	}
	return nil
}

// linkAgain puts back a service file that is a link, if it is gone.
func (s *linuxSys) linkAgain(link, file string) error {
	there, err := exists(file)
	if err != nil || there {
		return err
	}
	if err := os.Symlink(link, file); err != nil {
		return &problem{"couldn't put back the service file " + named(file) + ", a link to " + named(link) + ": " + why(err), err}
	}
	return s.reload()
}

// startsAtBoot is whether a service starts with the computer, and how that is known. A link in one of systemd's folders
// makes it start whatever systemctl calls it.
func (s *linuxSys) startsAtBoot(unit string) (starts bool, how string, err error) {
	out, err := s.use(askLimit, "systemctl", "is-enabled", "--", unit)
	state := strings.TrimSpace(out)
	if state == "" { // its exit code only says yes or no
		if err == nil {
			err = &problem{"systemd gave no answer", fs.ErrInvalid}
		}
		return false, "", failed("find out whether it does now", err)
	}
	if strings.HasPrefix(state, "enabled") {
		return true, "it still says that the service is " + named(state), nil
	}
	for _, d := range s.units {
		entries, err := os.ReadDir(d)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false, "", couldnt("read the folder", d, err)
		}
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".wants") && !strings.HasSuffix(e.Name(), ".requires") {
				continue
			}
			link := filepath.Join(d, e.Name(), unit)
			if there, err := exists(link); err != nil {
				return false, "", err
			} else if there {
				return true, "the link " + named(link) + " starts it", nil
			}
		}
	}
	return false, "it says that the service is " + named(state), nil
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
	if back := moveUnitFiles(to, from); back != nil {
		return also(err, back)
	}
	if again := s.reload(); again != nil {
		return also(err, again)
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
	logLines  = 200
	mostOfLog = 64 << 10
)

func (s *linuxSys) Log(service string, since time.Time) string {
	unit, err := unitName(service)
	if err != nil {
		return "(" + err.Error() + ")"
	}
	out, err := s.use(askLimit, "journalctl", "--no-pager", "--lines="+strconv.Itoa(logLines),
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

// stoppable refuses a HOPS that Stop and StartOld aren't for.
func stoppable(old hopsfind.Install) error {
	switch {
	case old.Kind == hopsfind.SystemService && old.Service != "":
		return nil
	case old.Kind == hopsfind.ByHand && old.StartedBy == "":
		return nil
	case old.StartedBy != "":
		return &problem{"this HOPS was started by the service " + named(old.StartedBy) + ", which may start it again, so it can't be stopped from here", errors.ErrUnsupported}
	}
	return &problem{"this HOPS can't be stopped or started from here: the way it runs is " + named(string(old.Kind)), errors.ErrUnsupported}
}

func (s *linuxSys) Stop(old hopsfind.Install) error {
	if err := stoppable(old); err != nil {
		return err
	}
	if old.DataDir == "" {
		return &problem{"HOPS wasn't stopped: its data folder isn't known, so nobody could see whether it stays stopped", fs.ErrInvalid}
	}
	before, err := s.look()
	if err != nil {
		return err
	}
	if old.Kind == hopsfind.SystemService {
		unit, err := unitName(old.Service)
		if err != nil {
			return err
		}
		if _, err := s.use(changeLimit, "systemctl", "stop", "--", unit); err != nil {
			return failed("stop the service "+named(unit), err)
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
			if in.Kind == hopsfind.InContainer || in.DataDir != "" && !sameData(in.DataDir, old.DataDir) {
				continue
			}
			was := slices.ContainsFunc(before.Installs, func(b hopsfind.Install) bool { return b.PID == in.PID })
			return &StillRunning{PID: in.PID, Program: in.Program, StartedBy: in.StartedBy, Again: !was, Unsure: in.DataDir == ""}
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

func sameData(a, b string) bool {
	real := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return filepath.Clean(p)
	}
	return real(a) == real(b)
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
			return in.PID == old.PID && in.Kind == hopsfind.ByHand && in.StartedBy == "" && sameData(in.DataDir, old.DataDir)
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
			return &StillRunning{PID: old.PID, Program: old.Program}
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

func (s *linuxSys) Account() (created bool, warning string, err error) {
	a, err := s.account()
	if err != nil {
		return false, "", err
	}
	if a != nil {
		if s.person(a) {
			return false, "The account " + named(ourAccount) + " was already on this computer, and it looks like one that a person signs in with (its number is " +
				strconv.Itoa(a.uid) + " and its shell is " + named(a.shell) + "). HOPS will run as that account, so whoever signs in with it can read and change HOPS's data. If that is all right, there is nothing to do.", nil
		}
		return false, "", nil
	}
	if err := s.makeAccount(); err != nil {
		return false, "", failed("make the account "+named(ourAccount)+" that HOPS runs as", err)
	}
	if a, err = s.account(); err == nil && a == nil {
		err = &problem{"the account " + named(ourAccount) + " was made, but this computer doesn't know it", fs.ErrNotExist}
	}
	return true, "", err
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
	there, err := s.group()
	if err != nil {
		return err
	}
	if !there {
		if _, err := s.use(askLimit, "addgroup", "-S", ourAccount); err != nil {
			return err
		}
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

func (s *linuxSys) RemoveAccount() error {
	a, err := s.account()
	if err != nil || a == nil {
		return err
	}
	if s.person(a) {
		return &problem{"the account " + named(ourAccount) + " wasn't removed: it looks like one that a person signs in with", fs.ErrPermission}
	}
	if err := s.useEither("userdel", "deluser"); err != nil {
		return failed("remove the account "+named(ourAccount), err)
	}
	// Whether its group goes with it is a setting of the computer's. One that stays would be in the way of the next install.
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
	real, err := s.give(dir, a.uid, a.gid, 0o750)
	if err != nil {
		return err
	}
	return s.relabel(real)
}

func (s *linuxSys) Private(dir string) error {
	_, err := s.give(dir, 0, 0, 0o700)
	return err
}

// give gives a folder and all that is in it to an account, which can then change it: a file or folder that its owner
// couldn't change was only open to root. The folder itself gets mode. The disk's own lost+found stays root's.
func (s *linuxSys) give(dir string, uid, gid int, mode fs.FileMode) (real string, err error) {
	if real, err = realFolder(dir); err != nil {
		return "", err
	}
	err = filepath.WalkDir(real, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return couldnt("read", p, err)
		}
		if filepath.Dir(p) == real && d.Name() == lostFound {
			return fs.SkipDir
		}
		if err := s.chown(p, uid, gid); err != nil {
			return couldnt("set the owner of", p, err)
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return couldnt("look at", p, err)
		}
		want := info.Mode().Perm() | 0o600
		if d.IsDir() {
			want |= 0o700
		}
		if p == real {
			want = mode
		}
		if want != info.Mode().Perm() {
			return chmod(p, want)
		}
		return nil
	})
	return real, err
}

// ---- the port ----

func (s *linuxSys) PortHolder(port int) (string, error) {
	what := "find out whether port " + strconv.Itoa(port) + " is free"
	var sockets []string
	for _, table := range []string{"tcp", "tcp6"} {
		b, err := os.ReadFile(filepath.Join(s.proc, "net", table))
		if table == "tcp6" && errors.Is(err, fs.ErrNotExist) {
			continue // this computer has no IPv6
		}
		if err != nil {
			return "", couldntDo(what, err)
		}
		found, err := listening(string(b), port)
		if err != nil {
			return "", couldntDo(what, err)
		}
		sockets = append(sockets, found...)
	}
	if len(sockets) == 0 {
		return "", nil
	}
	return s.holder(sockets), nil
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

// holder is the program that has one of the sockets open. That there is one is known: only its name may not be.
func (s *linuxSys) holder(sockets []string) string {
	const unknown = "a program that couldn't be told"
	programs, err := os.ReadDir(s.proc)
	if err != nil {
		return unknown
	}
	for _, p := range programs {
		if strings.Trim(p.Name(), "0123456789") != "" {
			continue // only the folders named by a number are programs
		}
		dir := filepath.Join(s.proc, p.Name())
		open, _ := os.ReadDir(filepath.Join(dir, "fd")) // of one that has ended, or isn't ours to look at: none
		for _, o := range open {
			to, err := os.Readlink(filepath.Join(dir, "fd", o.Name()))
			if err != nil || !slices.Contains(sockets, to) {
				continue
			}
			name, err := os.ReadFile(filepath.Join(dir, "comm")) // #nosec G304 -- a /proc entry
			if err != nil {
				return unknown + " (process " + p.Name() + ")"
			}
			return named(strings.TrimSpace(string(name))) + " (process " + p.Name() + ")"
		}
	}
	return unknown
}
