package selfinstall

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
)

// box is a Linux computer whose commands, programs and clock are made up: nothing here reaches the real ones.
type box struct {
	*linuxSys
	missing map[string]bool                  // tools it doesn't have
	ran     []string                         // each command, whole
	answer  func(cmd string) (string, error) // to a command that isn't in answers; nil is "" and no error
	answers map[string]said
	aside   map[string]string // what a command that worked says on its error output
	passed  []string          // what was passed on for the installer's log
	clock   time.Time
	at      map[time.Duration]func() // what happens at a time after the start
	start   time.Time

	running map[int]hopsfind.Install
	blocked []string
	signals []string // "4242 terminated"
	onTERM  func(pid int)
	owned   map[string]string // path: "uid:gid"
}

type said struct {
	out  string
	code int // the exit code; not 0 is an error, with out on the error output too
}

func newBox(t *testing.T) *box {
	t.Helper()
	root := tempDir(t)
	start := time.Date(2026, 12, 27, 14, 5, 0, 0, time.UTC)
	b := &box{missing: map[string]bool{}, aside: map[string]string{}, clock: start,
		answers: map[string]said{askTriggers: {"TriggeredBy=\n", 0}}, start: start,
		at: map[time.Duration]func(){}, running: map[int]hopsfind.Install{}, owned: map[string]string{}}
	b.linuxSys = &linuxSys{
		tools: tools{noted: map[string]bool{},
			tool: func(name string) (string, error) {
				if b.missing[name] {
					return "", &noToolError{name}
				}
				return "/usr/bin/" + name, nil
			},
			run: func(_ time.Duration, program string, args ...string) (string, string, error) {
				cmd := strings.Join(append([]string{program}, args...), " ")
				b.ran = append(b.ran, cmd)
				a, ok := b.answers[cmd]
				if !ok {
					if b.answer != nil {
						out, err := b.answer(cmd)
						return out, b.aside[cmd], err
					}
					return "", b.aside[cmd], nil
				}
				out, err := a.result(cmd)
				return out, b.aside[cmd], err
			},
			note: func(line string) { b.passed = append(b.passed, line) }},
		layout: Layout{Root: root}, proc: filepath.Join(root, "proc"), units: []string{filepath.Join(root, "etc/systemd/system")},
		look: func() (hopsfind.Result, error) {
			res := hopsfind.Result{Blocked: slices.Clone(b.blocked)}
			for _, in := range b.running {
				res.Installs = append(res.Installs, in)
			}
			return res, nil
		},
		process: func(pid int) (process, error) { return boxProcess{b, pid}, nil },
		chown: func(in *os.Root, name string, uid, gid int) error {
			b.owned[filepath.Join(in.Name(), name)] = fmt.Sprintf("%d:%d", uid, gid)
			return nil
		},
		now: func() time.Time { return b.clock },
		sleep: func(d time.Duration) {
			for range int(d / time.Second) {
				b.clock = b.clock.Add(time.Second)
				if f := b.at[b.clock.Sub(b.start)]; f != nil {
					f()
				}
			}
		},
	}
	for _, d := range []string{"proc", "etc/systemd/system", "var/lib", "opt/hops"} {
		must(t, os.MkdirAll(filepath.Join(root, d), 0o755))
	}
	return b
}

func (s said) result(cmd string) (string, error) {
	if s.code == 0 {
		return s.out, nil
	}
	return s.out, &toolError{line: cmd, said: strings.TrimSpace(s.out), code: s.code, cause: errors.New("exit status " + strconv.Itoa(s.code))}
}

type boxProcess struct {
	b   *box
	pid int
}

func (p boxProcess) Signal(sig os.Signal) error {
	p.b.signals = append(p.b.signals, fmt.Sprint(p.pid, " ", sig))
	if p.b.onTERM != nil {
		p.b.onTERM(p.pid)
	}
	return nil
}
func (p boxProcess) Release() error { return nil }

// commands checks the exact words of every command that was run.
func (b *box) commands(t *testing.T, want ...string) {
	t.Helper()
	if !slices.Equal(b.ran, want) {
		t.Errorf("it ran\n  %s\nwant\n  %s", strings.Join(b.ran, "\n  "), strings.Join(want, "\n  "))
	}
	b.ran = nil
}

// ---- stopping ----

func (b *box) dataFolder(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(b.layout.Root, "home/sam", name)
	must(t, os.MkdirAll(dir, 0o755))
	return dir
}

func (b *box) oldService(t *testing.T) hopsfind.Install {
	t.Helper()
	in := hopsfind.Install{Program: "/home/sam/HOPS/backend/hops", DataDir: b.dataFolder(t, "data"), Kind: hopsfind.SystemService,
		Service: "hops.service", PID: 4242}
	b.running[in.PID] = asSeen(in)
	b.answer = func(cmd string) (string, error) {
		if cmd == stopIt {
			delete(b.running, 4242)
		}
		return "", nil
	}
	return in
}

// asSeen is a service's program when only the running programs are looked at.
func asSeen(in hopsfind.Install) hopsfind.Install {
	in.Kind, in.StartedBy, in.Service = hopsfind.ByHand, in.Service, ""
	return in
}

func (b *box) byHand(t *testing.T) hopsfind.Install {
	t.Helper()
	in := hopsfind.Install{Program: "/home/sam/HOPS/backend/hops", DataDir: b.dataFolder(t, "data"), Kind: hopsfind.ByHand, PID: 4242}
	b.running[in.PID] = in
	b.onTERM = func(pid int) { delete(b.running, pid) }
	b.exe(t, 4242, in.Program)
	return in
}

// exe makes a program's file known in /proc.
func (b *box) exe(t *testing.T, pid int, program string) {
	t.Helper()
	dir := filepath.Join(b.proc, strconv.Itoa(pid))
	must(t, os.MkdirAll(dir, 0o755))
	must(t, os.RemoveAll(filepath.Join(dir, "exe")))
	link(t, program, filepath.Join(dir, "exe"))
}

func stillRunning(t *testing.T, err error, pid int) *StillRunning {
	t.Helper()
	var s *StillRunning
	if !errors.As(err, &s) || s.HOPS.PID != pid {
		t.Fatalf("got %v, want a StillRunning of process %d", err, pid)
	}
	names(t, err, "process "+strconv.Itoa(pid), named(s.HOPS.Program))
	return s
}

func TestStop_Service(t *testing.T) {
	b := newBox(t)
	must(t, b.Stop(b.oldService(t)))
	b.commands(t, askTriggers, stopIt)
	if d := b.clock.Sub(b.start); d < 10*time.Second || d > 12*time.Second {
		t.Errorf("it watched for %v", d)
	}
	if len(b.signals) > 0 {
		t.Errorf("signals: %q", b.signals)
	}
}

func TestStop_ServiceFails(t *testing.T) {
	b := newBox(t)
	old := b.oldService(t)
	b.answers[stopIt] = said{"Failed to stop hops.service: Access denied\n", 4}
	err := b.Stop(old)
	names(t, err, `"hops.service"`, "Failed to stop hops.service: Access denied")
	var tool *toolError
	if !errors.As(err, &tool) {
		t.Errorf("%v doesn't keep its cause", err)
	}
}

// A service with Restart=always is stopped by systemd; cron or a script may start another at any time.
func TestStop_ComesBack(t *testing.T) {
	for _, after := range []time.Duration{time.Second, 5 * time.Second, 10 * time.Second} {
		b := newBox(t)
		old := b.oldService(t)
		b.at[after] = func() {
			in := asSeen(old)
			in.PID, in.StartedBy = 4300, "cron.service"
			b.running[4300] = in
		}
		s := stillRunning(t, b.Stop(old), 4300)
		if !s.Again || s.Other || s.HOPS.StartedBy != "cron.service" {
			t.Errorf("%+v", s)
		}
		names(t, s, "HOPS was stopped, but something started it again", `"cron.service"`)
		saysNot(t, s, "backup", "asked to stop")
	}
}

func TestStop_ServiceDoesntEnd(t *testing.T) {
	b := newBox(t)
	old := b.oldService(t)
	b.answer = nil // systemd says it's done, and it isn't
	s := stillRunning(t, b.Stop(old), 4242)
	if s.Again || s.Other {
		t.Errorf("%+v", s)
	}
	names(t, s, "HOPS was asked to stop, but it is still running", "finishing a backup")
	saysNot(t, s, "started it again")
}

// Another HOPS is left alone, unless it uses the same data, by whatever name, or may do: then nothing is stopped, as the
// data couldn't be copied, and that one was never asked to stop.
func TestStop_OtherHOPS(t *testing.T) {
	b := newBox(t)
	old := b.oldService(t)
	b.running[5000] = hopsfind.Install{Program: "/srv/hops", DataDir: b.dataFolder(t, "other"), Kind: hopsfind.ByHand, PID: 5000}
	b.running[5001] = hopsfind.Install{Program: "/app/hops", Kind: hopsfind.InContainer, PID: 5001}
	must(t, b.Stop(old))

	for name, c := range map[string]struct {
		other  hopsfind.Install
		unsure bool
		says   []string
		not    []string
	}{
		"by hand": {hopsfind.Install{Kind: hopsfind.ByHand}, false, []string{"another HOPS is using the same data", "sudo kill 5000"}, []string{"systemctl"}},
		"a service": {hopsfind.Install{Kind: hopsfind.ByHand, StartedBy: "hops 2.service"}, false,
			[]string{`the service "hops 2.service"`, "sudo systemctl disable --now 'hops 2.service'", "sudo kill 5000"}, []string{"--user"}},
		"started by an account's service": {hopsfind.Install{Kind: hopsfind.ByHand, StartedBy: "hops.service", StartedByUserService: true, User: "sam"}, false,
			[]string{`"sam"`, "without sudo", ": systemctl --user disable --now hops.service", "sudo kill 5000"}, []string{"sudo systemctl"}},
		"an account's service": {hopsfind.Install{Kind: hopsfind.UserService, Service: "hops.service"}, false,
			[]string{"the account that it runs as", ": systemctl --user disable --now hops.service"}, []string{"sudo systemctl"}},
		"unknown data": {hopsfind.Install{Kind: hopsfind.ByHand}, true, []string{"another HOPS may be using the same data", "couldn't be told", "sudo kill 5000"}, nil},
	} {
		for _, byHand := range []bool{false, true} {
			b := newBox(t)
			old := b.oldService(t)
			if byHand {
				old = b.byHand(t)
			}
			also := filepath.Join(b.layout.Root, "also")
			link(t, old.DataDir, also)
			c.other.Program, c.other.PID, c.other.DataDir = "/srv/hops", 5000, also
			if c.unsure {
				c.other.DataDir = ""
			}
			b.running[5000] = c.other
			s := stillRunning(t, b.Stop(old), 5000)
			if !s.Other || s.Again || s.Unsure != c.unsure {
				t.Errorf("%s: %+v", name, s)
			}
			names(t, s, append(c.says, "HOPS wasn't stopped", "run this command again")...)
			saysNot(t, s, append(c.not, "backup", "asked to stop", "started it again")...)
			b.commands(t)
			if len(b.signals) > 0 || len(b.running) != 2 {
				t.Errorf("%s: signals %q, running %v", name, b.signals, b.running)
			}
		}
	}
}

// One that comes, or whose data folder can't be told any more, after the old one was stopped.
func TestStop_UnsureAfter(t *testing.T) {
	b := newBox(t)
	old := b.oldService(t)
	b.at[3*time.Second] = func() {
		b.running[5000] = hopsfind.Install{Program: "/srv/hops", Kind: hopsfind.ByHand, PID: 5000}
	}
	s := stillRunning(t, b.Stop(old), 5000)
	if !s.Again || !s.Unsure {
		t.Errorf("%+v", s)
	}
	names(t, s, "couldn't be told", "may be using the same data", "HOPS was stopped")
	saysNot(t, s, "started it again", "backup")
}

// The service's program is itself, also when its script started that.
func TestStop_ItsOwnProgram(t *testing.T) {
	b := newBox(t)
	old := b.oldService(t)
	old.PID = 4000 // the script
	must(t, b.Stop(old))
	b.commands(t, askTriggers, stopIt)
}

const (
	askTriggers = "/usr/bin/systemctl show --property=TriggeredBy -- hops.service"
	stopIt      = "/usr/bin/systemctl stop -- hops.service"
)

// triggered gives hops.service a timer and a socket that are as systemd says.
func (b *box) triggered(active, enabled string, code int) {
	b.answers[askTriggers] = said{"TriggeredBy=hops.timer hops.socket\n", 0}
	b.answers["/usr/bin/systemctl show --property=ActiveState -- hops.timer"] = said{"ActiveState=" + active + "\n", 0}
	b.answers["/usr/bin/systemctl is-enabled -- hops.timer"] = said{enabled + "\n", code}
	b.answers["/usr/bin/systemctl show --property=ActiveState -- hops.socket"] = said{"ActiveState=inactive\n", 0}
	b.answers["/usr/bin/systemctl is-enabled -- hops.socket"] = said{"disabled\n", 1}
}

// systemctl stop succeeds, and only says aside that a timer will start the service again.
func TestStop_TimerStartsItAgain(t *testing.T) {
	for _, c := range []struct {
		active, enabled string
		code            int
		refused         bool
	}{{"active", "disabled", 1, true}, {"inactive", "enabled", 0, true}, {"active", "enabled", 0, true}, {"inactive", "disabled", 1, false}} {
		b := newBox(t)
		old := b.oldService(t)
		b.triggered(c.active, c.enabled, c.code)
		err := b.Stop(old)
		if !c.refused {
			must(t, err)
			continue
		}
		var again *StartedAgainBy
		if !errors.As(err, &again) || !slices.Equal(again.Units, []string{"hops.timer"}) || again.Service != "hops.service" {
			t.Fatalf("%+v: got %v", c, err)
		}
		names(t, err, "HOPS wasn't stopped", `"hops.timer"`, "sudo systemctl disable --now hops.timer")
		saysNot(t, err, "hops.socket")
		if slices.Contains(b.ran, stopIt) || len(b.running) != 1 {
			t.Errorf("%+v: it ran %q", c, b.ran)
		}
	}
	names(t, &StartedAgainBy{Service: "hops.service", Units: []string{"hops.timer", "hops.socket"}},
		`"hops.timer" and "hops.socket"`, "sudo systemctl disable --now hops.timer hops.socket")
}

// Not knowing what starts it again is never "nothing does".
func TestStop_CantAskWhatStartsIt(t *testing.T) {
	for cmd, a := range map[string]said{
		askTriggers: {"Failed to connect to bus", 1},
		"/usr/bin/systemctl show --property=ActiveState -- hops.timer": {"Failed to connect to bus", 1},
		"/usr/bin/systemctl is-enabled -- hops.timer":                  {"", 1},
	} {
		b := newBox(t)
		old := b.oldService(t)
		b.triggered("inactive", "disabled", 1)
		b.answers[cmd] = a
		if err := b.Stop(old); err == nil || slices.Contains(b.ran, stopIt) {
			t.Errorf("%s: %v, after %q", cmd, err, b.ran)
		}
	}
	b := newBox(t)
	old := b.oldService(t)
	b.answers[askTriggers] = said{"", 0}
	if err := b.Stop(old); err == nil {
		t.Error("systemd gave no answer, and no error")
	}
}

// What a tool that worked says aside is a warning: it goes to the installer's log, once.
func TestToolsAside(t *testing.T) {
	b := newBox(t)
	old := b.oldService(t)
	b.aside[stopIt] = "Stopping 'hops.service', but its triggering units are still active: hops.\x1b[2Jtimer"
	must(t, b.Stop(old))
	b.running[4242] = asSeen(old)
	must(t, b.Stop(old))
	if len(b.passed) != 1 || !strings.Contains(b.passed[0], "still active: hops.") || !strings.Contains(b.passed[0], "systemctl stop") ||
		strings.Contains(b.passed[0], "\x1b") {
		t.Errorf("noted: %q", b.passed)
	}
}

func TestSameData(t *testing.T) {
	dir := tempDir(t)
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	must(t, os.WriteFile(a, nil, 0o600))
	if sameData(a, b) || !sameData(b, b+"/") {
		t.Error("of 2 names of which 1 or none is there")
	}
	// The same thing at 2 paths without a link between them, as a folder is that is mounted in 2 places.
	must(t, os.Link(a, b))
	if !sameData(a, b) {
		t.Error("the same thing by another path isn't the same")
	}
}

// Not being able to look is never "it has stopped". What couldn't be looked at before either was said when HOPS was
// looked for.
func TestStop_CantLook(t *testing.T) {
	b := newBox(t)
	old := b.oldService(t)
	b.blocked = []string{"/home/sam/.mount/app (process 77): cannot look inside (permission denied)"}
	must(t, b.Stop(old))

	b = newBox(t)
	old = b.oldService(t)
	b.at[3*time.Second] = func() { b.blocked = []string{"hops (process 78): cannot look inside (input/output error)"} }
	names(t, b.Stop(old), "process 78")

	b = newBox(t)
	old = b.oldService(t)
	why := errors.New("no /proc")
	b.look = func() (hopsfind.Result, error) { return hopsfind.Result{}, why }
	if err := b.Stop(old); !errors.Is(err, why) {
		t.Errorf("got %v", err)
	}
	saysNot(t, b.Stop(old), "still running")
	b.commands(t) // nothing was stopped, as it couldn't be seen to have worked
}

func TestStop_ByHandGetsTERM(t *testing.T) {
	b := newBox(t)
	old := b.byHand(t)
	b.onTERM = nil
	b.at[40*time.Second] = func() { delete(b.running, 4242) } // it is finishing a backup
	must(t, b.Stop(old))
	if !slices.Equal(b.signals, []string{"4242 " + syscall.SIGTERM.String()}) {
		t.Errorf("signals: %q", b.signals)
	}
	if d := b.clock.Sub(b.start); d < 50*time.Second || d > 52*time.Second {
		t.Errorf("it took %v, want 40 seconds to end and 10 to watch", d)
	}
	b.commands(t)
}

// Where signing in over SSH has no session of its own, a HOPS started that way is part of the service ssh. Decide takes it
// for one started by hand, and it is stopped like one.
func TestStop_StartedOverSSH(t *testing.T) {
	b := newBox(t)
	must(t, os.MkdirAll(filepath.Join(b.layout.Root, "data"), 0o755))
	aRunningHOPS(t, b.layout.Root, "ssh.service")
	b.look = func() (hopsfind.Result, error) {
		return lookForRunning(hopsfind.Search{ProcDir: b.proc, IsHOPS: func(string) (bool, error) { return true, nil }})
	}
	b.onTERM = func(int) { must(t, os.RemoveAll(filepath.Join(b.proc, "42"))) }
	res, err := b.look()
	must(t, err)
	if len(res.Installs) != 1 || res.Installs[0].StartedBy != "ssh.service" {
		t.Fatalf("found %+v", res)
	}
	old := res.Installs[0]
	old.StartedBy = "" // as in Plan.Old
	must(t, b.Stop(old))
	if !slices.Equal(b.signals, []string{"42 " + syscall.SIGTERM.String()}) {
		t.Errorf("signals: %q", b.signals)
	}
	b.commands(t)
}

func TestStop_ByHandNeverKilled(t *testing.T) {
	b := newBox(t)
	old := b.byHand(t)
	b.onTERM = nil
	if s := stillRunning(t, b.Stop(old), 4242); s.Again {
		t.Errorf("%+v", s)
	}
	if d := b.clock.Sub(b.start); d < time.Minute || d > 62*time.Second || len(b.signals) != 1 {
		t.Errorf("after %v it had sent %q", d, b.signals)
	}
}

func TestStop_ByHandComesBack(t *testing.T) {
	b := newBox(t)
	old := b.byHand(t)
	b.at[7*time.Second] = func() { again := old; again.PID = 4300; b.running[4300] = again }
	if s := stillRunning(t, b.Stop(old), 4300); !s.Again {
		t.Errorf("%+v", s)
	}
}

func TestStop_NeverSignalsAnotherPID(t *testing.T) {
	// The number is another program's now.
	b := newBox(t)
	old := b.byHand(t)
	delete(b.running, 4242)
	b.exe(t, 4242, "/usr/bin/vim")
	names(t, b.Stop(old), "process 4242", `"/usr/bin/vim"`)

	// It is a HOPS, but another one.
	c := newBox(t)
	old = c.byHand(t)
	other := old
	other.Program, other.DataDir = "/srv/hops", c.dataFolder(t, "other")
	c.running[4242] = other
	c.exe(t, 4242, "/srv/hops")
	names(t, c.Stop(old), "process 4242", `"/srv/hops"`)

	// The same data, but a service runs it now, and would start it again.
	d := newBox(t)
	old = d.byHand(t)
	other = old
	other.StartedBy = "hops.service"
	d.running[4242] = other
	names(t, d.Stop(old), "process 4242")

	if len(b.signals)+len(c.signals)+len(d.signals) > 0 {
		t.Errorf("signals: %q %q %q", b.signals, c.signals, d.signals)
	}
}

func TestStop_ByHandEndedAlready(t *testing.T) {
	b := newBox(t)
	old := b.byHand(t)
	delete(b.running, 4242)
	must(t, os.RemoveAll(filepath.Join(b.proc, "4242")))
	must(t, b.Stop(old))
	old.PID = 0 // only its folder was known
	must(t, b.Stop(old))
	if len(b.signals) > 0 {
		t.Errorf("signals: %q", b.signals)
	}
}

func TestStop_Refuses(t *testing.T) {
	b := newBox(t)
	good := b.oldService(t)
	for name, change := range map[string]func(*hopsfind.Install){
		"container":              func(in *hopsfind.Install) { in.Kind = hopsfind.InContainer },
		"an account's service":   func(in *hopsfind.Install) { in.Kind = hopsfind.UserService },
		"started by a service":   func(in *hopsfind.Install) { in.Kind, in.StartedBy = hopsfind.ByHand, "cron.service" },
		"unknown data folder":    func(in *hopsfind.Install) { in.DataDir = "" },
		"service without a name": func(in *hopsfind.Install) { in.Service = "" },
		"no kind":                func(in *hopsfind.Install) { in.Kind = "" },
	} {
		in := good
		change(&in)
		if err := b.Stop(in); err == nil {
			t.Errorf("%s: no error", name)
		}
		if _, err := b.StartOld(in); err == nil && name != "unknown data folder" {
			t.Errorf("%s: started", name)
		}
	}
	if !slices.Equal(b.ran, []string{"/usr/bin/systemctl reset-failed -- hops.service", "/usr/bin/systemctl start -- hops.service"}) || len(b.signals) > 0 {
		t.Errorf("it did %q, %q", b.ran, b.signals) // the one that StartOld may start
	}
}

func TestStartOld(t *testing.T) {
	b := newBox(t)
	byHand, err := b.StartOld(b.oldService(t))
	if byHand || err != nil {
		t.Errorf("a service: %v, %v", byHand, err)
	}
	b.commands(t, "/usr/bin/systemctl reset-failed -- hops.service", "/usr/bin/systemctl start -- hops.service")
	byHand, err = b.StartOld(b.byHand(t))
	if !byHand || err != nil {
		t.Errorf("by hand: %v, %v", byHand, err)
	}
	b.commands(t)
}

// The real way to a process, on one that this test starts.
func TestOpenProcess(t *testing.T) {
	cmd := exec.Command("sleep", "60")
	must(t, cmd.Start())
	p, err := openProcess(cmd.Process.Pid)
	must(t, err)
	must(t, p.Signal(syscall.SIGTERM))
	err = cmd.Wait()
	var ended *exec.ExitError
	if !errors.As(err, &ended) || ended.Sys().(syscall.WaitStatus).Signal() != syscall.SIGTERM {
		t.Errorf("it ended with %v", err)
	}
	if err := p.Signal(syscall.SIGTERM); !errors.Is(err, os.ErrProcessDone) {
		t.Errorf("a signal to one that ended: %v", err)
	}
	must(t, p.Release())
}

// aRunningHOPS makes a /proc in root with this program and a HOPS, process 42, that is part of a service.
func aRunningHOPS(t *testing.T, root, service string) {
	t.Helper()
	proc := filepath.Join(root, "proc")
	for pid, cgroup := range map[string]string{"self": "0::/user.slice/session-4.scope", "42": "0::/system.slice/" + service} {
		dir := filepath.Join(proc, pid)
		must(t, os.MkdirAll(filepath.Join(dir, "ns"), 0o755))
		link(t, "pid:[1]", filepath.Join(dir, "ns", "pid"))
		must(t, os.WriteFile(filepath.Join(dir, "cgroup"), []byte(cgroup+"\n"), 0o600))
	}
	dir := filepath.Join(proc, "42")
	must(t, os.WriteFile(filepath.Join(dir, "cmdline"), []byte("./hops\x00--data\x00../data\x00"), 0o600))
	must(t, os.WriteFile(filepath.Join(dir, "status"), []byte("Name:\thops\nPPid:\t1\n"), 0o600))
	must(t, os.MkdirAll(filepath.Join(root, "backend"), 0o755))
	link(t, filepath.Join(root, "backend", "hops"), filepath.Join(dir, "exe"))
	link(t, filepath.Join(root, "backend"), filepath.Join(dir, "cwd"))
}

// What Stop goes by: a service's program is seen among the running ones, with its data folder.
func TestLookForRunning(t *testing.T) {
	root := tempDir(t)
	proc := filepath.Join(root, "proc")
	if _, err := lookForRunning(hopsfind.Search{ProcDir: proc}); err == nil {
		t.Error("no /proc, and no error")
	}
	aRunningHOPS(t, root, "hops.service")
	res, err := lookForRunning(hopsfind.Search{ProcDir: proc, IsHOPS: func(string) (bool, error) { return true, nil }})
	must(t, err)
	if len(res.Installs) != 1 || len(res.Blocked) > 0 {
		t.Fatalf("found %+v", res)
	}
	if in := res.Installs[0]; in.PID != 42 || in.DataDir != filepath.Join(root, "data") || in.StartedBy != "hops.service" {
		t.Errorf("found %+v", in)
	}
}

// ---- services ----

func TestStart(t *testing.T) {
	b := newBox(t)
	must(t, b.Start("hops"))
	b.commands(t, "/usr/bin/systemctl reset-failed -- hops.service", "/usr/bin/systemctl start -- hops.service")

	// A service that never failed has nothing to reset, and an older systemd says so with an error.
	b.answers["/usr/bin/systemctl reset-failed -- hops.service"] = said{"Failed to reset failed state of unit hops.service: Unit hops.service not loaded.", 1}
	must(t, b.Start("hops.service"))

	b.answers["/usr/bin/systemctl start -- hops.service"] = said{"Job for hops.service failed.\nSee \"systemctl status hops.service\" for details.", 1}
	names(t, b.Start("hops.service"), `"hops.service"`, "Job for hops.service failed.", "not loaded")

	for _, bad := range []string{"", "../hops", "a b", "-x\n"} {
		if err := b.Start(bad); err == nil {
			t.Errorf("%q is accepted", bad)
		}
	}
}

func TestRunning(t *testing.T) {
	const ask = "/usr/bin/systemctl show --property=ActiveState -- hops.service"
	for state, want := range map[string]bool{"active": true, "reloading": true, "refreshing": true, "inactive": false,
		"failed": false, "activating": false, "deactivating": false, "maintenance": false} {
		b := newBox(t)
		b.answers[ask] = said{"ActiveState=" + state + "\n", 0}
		if got, err := b.Running("hops"); got != want || err != nil {
			t.Errorf("%s: %v, %v", state, got, err)
		}
		b.commands(t, ask)
	}
	for _, a := range []said{{"", 0}, {"ActiveState=puzzled", 0}, {"Failed to connect to bus", 1}} {
		b := newBox(t)
		b.answers[ask] = a
		if _, err := b.Running("hops"); err == nil {
			t.Errorf("%+v: no error", a)
		} else {
			names(t, err, `"hops.service"`, a.out)
		}
	}
}

const (
	enable    = "/usr/bin/systemctl enable -- hops.service"
	disable   = "/usr/bin/systemctl disable -- hops.service"
	isEnabled = "/usr/bin/systemctl is-enabled -- hops.service"
	reload    = "/usr/bin/systemctl daemon-reload"
)

func TestSetBoot(t *testing.T) {
	b := newBox(t)
	b.answers[isEnabled] = said{"enabled\n", 0}
	must(t, b.SetBoot("hops", true))
	b.commands(t, enable, isEnabled)
	if err := b.SetBoot("hops", false); err == nil {
		t.Error("it is still enabled, and no error")
	}

	b = newBox(t)
	b.answers[isEnabled] = said{"disabled\n", 1}
	must(t, b.SetBoot("hops.service", false))
	b.commands(t, disable, isEnabled, askTriggers)

	// One with no [Install] part: systemctl enable changes nothing, and calls it a success.
	b.answers[isEnabled] = said{"static\n", 0}
	names(t, b.SetBoot("hops", true), `"hops.service"`, "static")

	b.answers[disable] = said{"Failed to disable unit: Access denied", 1}
	names(t, b.SetBoot("hops", false), "Access denied")

	b = newBox(t)
	b.answers[isEnabled] = said{"", 1}
	if err := b.SetBoot("hops", false); err == nil {
		t.Error("it couldn't be checked, and no error")
	}
}

// Something else starts it with the computer: a link that disable doesn't know of.
func TestSetBoot_StartedByALink(t *testing.T) {
	b := newBox(t)
	b.answers[isEnabled] = said{"static\n", 0}
	must(t, b.SetBoot("hops", false))
	wants := filepath.Join(b.units[0], "multi-user.target.wants")
	must(t, os.Mkdir(wants, 0o755))
	link(t, "../hops.service", filepath.Join(wants, "hops.service"))
	names(t, b.SetBoot("hops", false), named(filepath.Join(wants, "hops.service")))
	must(t, b.SetBoot("hops", true))
}

// disable also removes the service file itself when that is a link to a file kept elsewhere. A power cut then would leave
// the old HOPS without its service, so disable isn't used: only the links that start it are removed.
func TestSetBoot_ServiceFileIsALink(t *testing.T) {
	b := newBox(t)
	file := b.layout.Unit()
	link(t, "/home/sam/HOPS/hops.service", file)
	b.answers[isEnabled] = said{"linked\n", 1}
	var starts []string
	for _, d := range []string{"multi-user.target.wants", "network.target.requires"} {
		must(t, os.Mkdir(filepath.Join(b.units[0], d), 0o755))
		starts = append(starts, filepath.Join(b.units[0], d, "hops.service"))
		link(t, "/home/sam/HOPS/hops.service", starts[len(starts)-1])
		link(t, "/home/sam/other.service", filepath.Join(b.units[0], d, "other.service"))
	}
	must(t, b.SetBoot("hops", false))
	b.commands(t, reload, isEnabled, askTriggers)
	if to, err := os.Readlink(file); to != "/home/sam/HOPS/hops.service" {
		t.Errorf("the service file is now %q, %v", to, err)
	}
	for _, l := range starts {
		if there, err := exists(l); there || err != nil {
			t.Errorf("%s is still there (%v)", l, err)
		}
		if there, err := exists(filepath.Join(filepath.Dir(l), "other.service")); !there || err != nil {
			t.Errorf("the link of another service is gone (%v)", err)
		}
	}

	link(t, "/home/sam/HOPS/hops.service", starts[0])
	was := do
	do.Remove = func(string) error { return errStep }
	err := b.SetBoot("hops", false)
	do = was
	names(t, err, named(starts[0]))
	if !errors.Is(err, errStep) {
		t.Errorf("%v doesn't keep its cause", err)
	}
}

// A timer starts it after the computer has started, whatever the service says of itself.
func TestSetBoot_Timer(t *testing.T) {
	b := newBox(t)
	b.answers[isEnabled] = said{"disabled\n", 1}
	b.triggered("inactive", "enabled", 0)
	names(t, b.SetBoot("hops", false), `"hops.service"`, `"hops.timer"`, "sudo systemctl disable --now hops.timer")
	b.triggered("inactive", "disabled", 1)
	must(t, b.SetBoot("hops", false))
	b.answers[askTriggers] = said{"Failed to connect to bus", 1}
	if err := b.SetBoot("hops", false); err == nil {
		t.Error("it couldn't be checked, and no error")
	}

	// It doesn't make up for a service that couldn't be turned on.
	b.triggered("active", "enabled", 0)
	if err := b.SetBoot("hops", true); err == nil {
		t.Error("the service isn't on, and no error")
	}
}

func TestMoveUnit(t *testing.T) {
	b := newBox(t)
	from, to := b.layout.Unit(), filepath.Join(b.layout.ProgramDir(), "hops.service")
	oldUnit(t, from)
	want := unitAt(t, from)
	must(t, b.MoveUnit(from, to))
	sameTree(t, "the moved service", unitAt(t, to), want, true)
	b.commands(t, "/usr/bin/restorecon -R "+to+" "+to+".d", reload)

	// systemd doesn't read them: everything goes back.
	b.answers[reload] = said{"Reload daemon failed: Transport endpoint is not connected", 1}
	names(t, b.MoveUnit(to, from), "Transport endpoint is not connected")
	sameTree(t, "the service", unitAt(t, to), want, true)
	if left := unitAt(t, from); len(left) > 0 {
		t.Errorf("left: %v", left)
	}
	b.ran = nil
	if err := b.MoveUnit(from, to); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("nothing to move: %v", err)
	}
	b.commands(t)
}

// Neither the move nor the way back can be finished: the admin is told where the service file is.
func TestMoveUnit_SaysWhereItIs(t *testing.T) {
	start := func() (b *box, from, to string) {
		b = newBox(t)
		from, to = b.layout.Unit(), filepath.Join(b.layout.ProgramDir(), "hops.service")
		oldUnit(t, from)
		b.answers[reload] = said{"Reload daemon failed", 1}
		return b, from, to
	}
	b, from, to := start()
	names(t, b.MoveUnit(from, to), "Reload daemon failed", "whole in "+named(from)) // it was moved back, but systemd can't be told

	// And moving back fails, at each of its steps.
	was := do
	t.Cleanup(func() { do = was })
	for fail := 1; ; fail++ {
		b, from, to = start()
		want := unitAt(t, from)
		failed := false
		b.answers = nil
		b.answer = func(cmd string) (string, error) {
			if cmd != reload {
				return "", nil
			}
			everyStep(func(n int) error {
				if n >= fail {
					failed = true
					return errStep
				}
				return nil
			})
			return said{"Reload daemon failed", 1}.result(cmd)
		}
		err := b.MoveUnit(from, to)
		do = was
		whole := false
		for _, place := range []string{from, to} {
			if strings.Contains(err.Error(), "whole in "+named(place)) {
				whole = true
				sameTree(t, "the service that is said to be whole after "+err.Error(), unitAt(t, place), want, false)
			}
		}
		if !whole {
			t.Errorf("step %d: it doesn't say where the service file is: %v", fail, err)
		}
		if !failed {
			if fail < 10 {
				t.Errorf("only %d steps could fail", fail-1)
			}
			return
		}
	}
}

func TestWriteUnit(t *testing.T) {
	const ours = "# Written by HOPS (a test).\n[Unit]\n"
	b := newBox(t)
	b.missing["restorecon"] = true // most computers don't have it
	must(t, b.WriteUnit(ours))
	b.commands(t, reload)
	if text, err := os.ReadFile(b.layout.Unit()); string(text) != ours {
		t.Errorf("the file has %q, %v", text, err)
	}
	b.missing["restorecon"] = false
	b.answers["/usr/bin/restorecon -R "+b.layout.Unit()] = said{"restorecon: Read-only file system", 255}
	names(t, b.WriteUnit(ours), named(b.layout.Unit()), "Read-only file system")
	b.ran = nil
	b.answers = map[string]said{reload: {"no", 1}}
	if err := b.WriteUnit(ours); err == nil {
		t.Error("systemd didn't read it, and no error")
	}
}

func TestUnitHere(t *testing.T) {
	const virt = "/usr/bin/systemd-detect-virt --container"
	b := newBox(t)
	self, err := os.Executable()
	must(t, err)
	b.answer = nil
	b.passwd("hops:x:990:985::/var/lib/hops:/usr/sbin/nologin")
	b.answers["/usr/bin/getent group 985"] = said{"hops:x:985:\n", 0}
	b.answers[virt] = said{"none\n", 1}
	tool := b.tool
	systemctl := self // a program for this processor
	b.tool = func(name string) (string, error) {
		if name == "systemctl" {
			return systemctl, nil
		}
		return tool(name)
	}
	check := func(want UnitOptions) {
		t.Helper()
		if got, err := b.UnitHere(); got != want || err != nil {
			t.Errorf("got %+v, %v; want %+v", got, err, want)
		}
	}
	check(UnitOptions{Group: "hops", Native: true})
	b.answers[virt] = said{"lxc\n", 0}
	b.answers["/usr/bin/getent group 985"] = said{"", 2} // a group with no name
	check(UnitOptions{Group: "985", Native: true, Container: "lxc"})
	b.missing["systemd-detect-virt"] = true
	systemctl = filepath.Join(b.layout.Root, "systemctl") // one that can't be told: the line is left out
	must(t, os.WriteFile(systemctl, []byte("#!/bin/sh\n"), 0o600))
	check(UnitOptions{Group: "985"})

	b.missing["systemd-detect-virt"] = false
	b.answers[virt] = said{"Failed to detect", 1}
	if _, err := b.UnitHere(); err == nil {
		t.Error("it couldn't be told whether this is a container, and no error")
	}
	b.answers["/usr/bin/getent passwd hops"] = said{"", 2}
	if _, err := b.UnitHere(); err == nil {
		t.Error("there is no account, and no error")
	}
}

func TestLog(t *testing.T) {
	b := newBox(t)
	const status = "/usr/bin/systemctl status --no-pager --full --lines=0 -- hops.service"
	ask := fmt.Sprintf("/usr/bin/journalctl --quiet --no-pager --lines=200 --since=@%d --unit=hops.service", b.start.Unix())
	check := func(want string) {
		t.Helper()
		if got := b.Log("hops", b.start); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	b.answers[status] = said{"hops.service - HOPS\n  Active: failed (Result: exit-code)\n", 3} // as for each that doesn't run
	b.answers[ask] = said{"line 1\nline 2\n", 0}
	check("hops.service - HOPS\n  Active: failed (Result: exit-code)\n\nline 1\nline 2")
	b.commands(t, status, ask)
	b.answers[ask] = said{"", 0}
	check("hops.service - HOPS\n  Active: failed (Result: exit-code)\n\n(the service \"hops.service\" wrote nothing in the log)")
	b.answers[ask] = said{"No journal files were opened due to insufficient permissions.", 1}
	got := b.Log("hops", b.start)
	if !strings.Contains(got, "couldn't read") || !strings.Contains(got, "insufficient permissions") || !strings.Contains(got, "Active: failed") {
		t.Errorf("got %q", got)
	}
	b.answers[status] = said{strings.Repeat("a line\n", 40), 0} // the programs of a busy service
	b.answers[ask] = said{strings.Repeat("é", 100_000) + "the end", 0}
	if got := b.Log("hops", b.start); len(got) > 66_000 || !strings.HasSuffix(got, "the end") || strings.Count(got, "a line\n") != 12 || !strings.Contains(got, "(only the end)") {
		t.Errorf("%d bytes, from %.200q", len(got), got)
	}
	b.answers[status] = said{"", 1}
	b.answers[ask] = said{"line 1\n", 0}
	if got := b.Log("hops", b.start); !strings.Contains(got, "(couldn't ask systemd") || !strings.HasSuffix(got, "line 1") {
		t.Errorf("got %q", got)
	}
}

// ---- the account ----

func (b *box) passwd(line string) {
	b.answers["/usr/bin/getent passwd hops"] = said{line + "\n", 0}
}

const (
	askAccount = "/usr/bin/getent passwd hops"
	askGroup   = "/usr/bin/getent group hops"
	systemOne  = "hops:x:990:990::/var/lib/hops:/usr/sbin/nologin"
)

// made: there is no account until cmd has run.
func (b *box) made(cmd string) {
	b.answers[askAccount] = said{"", 2}
	b.answer = func(c string) (string, error) {
		if c == cmd {
			b.passwd(systemOne)
		}
		return "", nil
	}
}

func TestAccount_Made(t *testing.T) {
	b := newBox(t)
	useradd := "/usr/bin/useradd --system --user-group --home-dir " + b.layout.Data() + " --no-create-home --shell /usr/bin/nologin hops"
	b.made(useradd)
	b.answers[askGroup] = said{"", 2}
	if made, warning, err := b.Account(); made != (Made{true, true}) || warning != "" || err != nil {
		t.Errorf("got %v, %q, %v", made, warning, err)
	}
	b.commands(t, askAccount, askGroup, useradd, askAccount)

	b = newBox(t)
	b.missing["useradd"], b.missing["nologin"] = true, true
	adduser := "/usr/bin/adduser -S -D -H -h " + b.layout.Data() + " -s /bin/false -G hops hops"
	b.made(adduser)
	b.answers[askGroup] = said{"", 2}
	if made, _, err := b.Account(); made != (Made{true, true}) || err != nil {
		t.Errorf("got %v, %v", made, err)
	}
	b.commands(t, askAccount, askGroup, "/usr/bin/addgroup -S hops", adduser, askAccount)
}

func TestAccount_CantBeMade(t *testing.T) {
	b := newBox(t)
	b.answers[askAccount], b.answers[askGroup] = said{"", 2}, said{"", 2}
	b.missing["useradd"], b.missing["adduser"] = true, true
	made, _, err := b.Account()
	names(t, err, `"hops"`, `"useradd"`, `"adduser"`)
	if made != (Made{}) {
		t.Errorf("it says it made %+v", made)
	}

	b.missing["useradd"] = false
	b.answer = func(cmd string) (string, error) {
		return said{"useradd: cannot lock /etc/passwd; try again later.", 1}.result(cmd)
	}
	made, _, err = b.Account()
	names(t, err, `"hops"`, "cannot lock /etc/passwd")
	if made != (Made{}) {
		t.Errorf("it says it made %+v", made)
	}

	// Made, and then it isn't there: the undo has to know that it was made.
	b.answer = nil
	if made, _, err = b.Account(); made != (Made{true, true}) || err == nil {
		t.Errorf("got %v, %v", made, err)
	}
}

// A tool can fail when it has made the account, or only its group: what is there now is told, for the undo.
func TestAccount_HalfMade(t *testing.T) {
	for _, c := range []struct {
		account, group said
		want           Made
		says           string
	}{
		{said{systemOne + "\n", 0}, said{"hops:x:990:\n", 0}, Made{true, true}, "no space"},
		{said{"", 2}, said{"hops:x:990:\n", 0}, Made{false, true}, "no space"},
		{said{"", 2}, said{"", 2}, Made{}, "no space"},
		{said{"can't connect", 1}, said{"can't connect", 1}, Made{true, true}, "can't connect"}, // it may be there
	} {
		for _, small := range []bool{false, true} {
			b := newBox(t)
			b.missing["useradd"] = small
			b.answers[askAccount], b.answers[askGroup] = said{"", 2}, said{"", 2}
			b.answer = func(cmd string) (string, error) {
				if strings.HasPrefix(cmd, "/usr/bin/addgroup") {
					return "", nil
				}
				b.answers[askAccount], b.answers[askGroup] = c.account, c.group
				return said{"no space left on device", 1}.result(cmd)
			}
			made, _, err := b.Account()
			names(t, err, `"hops"`, "no space left on device", c.says)
			if made != c.want {
				t.Errorf("%+v, small %v: it says it made %+v", c, small, made)
			}
		}
	}
}

// A group of that name was there without the account. Its members could read HOPS's data, and removing the account would
// take the group away too, so nothing is made.
func TestAccount_GroupOnly(t *testing.T) {
	for _, small := range []bool{false, true} {
		b := newBox(t)
		b.missing["useradd"] = small
		b.answers[askAccount], b.answers[askGroup] = said{"", 2}, said{"hops:x:990:sam\n", 0}
		made, _, err := b.Account()
		names(t, err, `the group "hops"`, "sudo groupdel hops")
		if made != (Made{}) {
			t.Errorf("it says it made %+v", made)
		}
		b.commands(t, askAccount, askGroup)
	}
	b := newBox(t)
	b.answers[askAccount], b.answers[askGroup] = said{"", 2}, said{"can't connect", 1}
	if made, _, err := b.Account(); err == nil || made != (Made{}) {
		t.Errorf("it couldn't look for the group: %v, %v", made, err)
	}
}

// "Couldn't look" is never "there is no such account".
func TestAccount_CantLook(t *testing.T) {
	for _, a := range []said{{"getent: can't connect", 1}, {"", 0}, {"hops:x:many:990::/:/bin/sh", 0}, {"hops:x:990", 0}} {
		b := newBox(t)
		b.answers[askAccount] = a
		if _, _, err := b.Account(); err == nil {
			t.Errorf("%+v: no error", a)
		}
		b.commands(t, askAccount)
	}
}

func TestAccount_LoginUser(t *testing.T) {
	for _, c := range []struct {
		line, loginDefs string
		warns           bool
	}{
		{systemOne, "", false},
		{"hops:x:990:990::/:/bin/false", "", false},
		{"hops:x:1000:1000:Hops:/home/hops:/bin/bash", "", true},
		{"hops:x:1000:1000::/var/lib/hops:/usr/sbin/nologin", "", true},
		{"hops:x:990:990::/var/lib/hops:/bin/sh", "", true},
		{"hops:x:600:600::/var/lib/hops:/usr/sbin/nologin", "# UID_MIN 100\nUID_MIN\t\t  500\n", true},
		{"hops:x:1500:1500::/var/lib/hops:/usr/sbin/nologin", "UID_MIN 2000\n", false},
	} {
		b := newBox(t)
		b.passwd(c.line)
		if c.loginDefs != "" {
			must(t, os.WriteFile(filepath.Join(b.layout.Root, "etc/login.defs"), []byte(c.loginDefs), 0o600))
		}
		made, warning, err := b.Account()
		if made != (Made{}) || err != nil || (warning != "") != c.warns {
			t.Errorf("%s: %v, %q, %v", c.line, made, warning, err)
		}
		if c.warns && (!strings.Contains(warning, `"hops"`) || !strings.Contains(warning, "HOPS will run as that account")) {
			t.Errorf("%s: %q", c.line, warning)
		}
		b.commands(t, askAccount)
	}
}

func TestRemoveAccount(t *testing.T) {
	both := Made{true, true}
	b := newBox(t)
	b.passwd(systemOne)
	b.answers[askGroup] = said{"", 2}
	must(t, b.RemoveAccount(both))
	b.commands(t, askAccount, "/usr/bin/userdel hops", askGroup)

	b.answers[askGroup] = said{"hops:x:990:\n", 0} // some systems keep the group
	must(t, b.RemoveAccount(both))
	b.commands(t, askAccount, "/usr/bin/userdel hops", askGroup, "/usr/bin/groupdel hops")

	b.missing["userdel"], b.missing["groupdel"] = true, true
	must(t, b.RemoveAccount(both))
	b.commands(t, askAccount, "/usr/bin/deluser hops", askGroup, "/usr/bin/delgroup hops")

	b.answers["/usr/bin/deluser hops"] = said{"deluser: hops is in use", 8}
	names(t, b.RemoveAccount(both), `"hops"`, "hops is in use")
	b.ran = nil

	b.answers[askAccount] = said{"", 2} // only the group was made
	must(t, b.RemoveAccount(both))
	b.commands(t, askAccount, askGroup, "/usr/bin/delgroup hops")

	b.passwd("hops:x:1000:1000::/home/hops:/bin/bash")
	names(t, b.RemoveAccount(both), `"hops"`)
	b.commands(t, askAccount)

	// Only what this run made: the rest was the computer's.
	b.passwd(systemOne)
	must(t, b.RemoveAccount(Made{}))
	b.commands(t)
	must(t, b.RemoveAccount(Made{Group: true}))
	b.commands(t, askGroup, "/usr/bin/delgroup hops")
}

func TestOwn(t *testing.T) {
	b := newBox(t)
	b.passwd("hops:x:990:985::/var/lib/hops:/usr/sbin/nologin")
	elsewhere := filepath.Join(b.layout.Root, "elsewhere")
	must(t, os.WriteFile(elsewhere, nil, 0o600))
	data := filepath.Join(b.layout.Root, "disk")
	dataFolder(t, data, "a")
	must(t, os.Chmod(data, 0o755))
	link(t, "icons", filepath.Join(data, "pictures"))
	link(t, elsewhere, filepath.Join(data, "out"))
	put(t, data, "lost+found/x", "", 0o600, longAgo)
	put(t, data, "icons/lost+found/y", "", 0o600, longAgo) // not the disk's
	link(t, data, b.layout.Data())                         // the data folder is a link to another disk
	must(t, b.Own(b.layout.Data()))
	b.commands(t, askAccount, "/usr/bin/restorecon -R "+data)

	want := []string{data}
	for _, n := range []string{"a.txt", "backups", "hops.db", "hops.db-wal", "icons", "icons/ spaced 'name' é.svg", "icons/deep",
		"icons/deep/er", "icons/deep/er/one.png", "icons/lost+found", "icons/lost+found/y", "icons/nothing.svg", "out", "pictures"} {
		want = append(want, filepath.Join(data, n))
	}
	var got []string
	for p, owner := range b.owned {
		got = append(got, p)
		if owner != "990:985" {
			t.Errorf("%s belongs to %s", p, owner)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("given away: %q\nwant %q", got, want)
	}
	for p, mode := range map[string]fs.FileMode{data: 0o750, elsewhere: 0o600, filepath.Join(data, "icons/nothing.svg"): 0o644,
		filepath.Join(data, "icons"): 0o755, filepath.Join(data, "hops.db"): 0o600} {
		info, err := os.Stat(p)
		must(t, err)
		if info.Mode().Perm() != mode {
			t.Errorf("%s is %v, want %v", p, info.Mode().Perm(), mode)
		}
	}
}

func TestOwn_Fails(t *testing.T) {
	b := newBox(t)
	b.answers[askAccount] = said{"", 2}
	must(t, os.Mkdir(b.layout.Data(), 0o755))
	names(t, b.Own(b.layout.Data()), `"hops"`)
	if len(b.owned) > 0 {
		t.Errorf("given away: %v", b.owned)
	}
	b.passwd(systemOne)
	names(t, b.Own(b.layout.Data()+"-not"), named(b.layout.Data()+"-not"))
	b.chown = func(_ *os.Root, name string, _, _ int) error {
		return &fs.PathError{Op: "lchownat", Path: name, Err: syscall.EPERM}
	}
	err := b.Own(b.layout.Data())
	names(t, err, named(b.layout.Data()))
	if !errors.Is(err, fs.ErrPermission) {
		t.Errorf("%v doesn't keep its cause", err)
	}
}

// modes is the permissions of everything in a folder, and of the folder.
func modes(t *testing.T, dir string) map[string]fs.FileMode {
	t.Helper()
	all := map[string]fs.FileMode{}
	must(t, filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
		must(t, err)
		info, err := os.Lstat(p)
		must(t, err)
		all[p] = info.Mode()
		return nil
	}))
	return all
}

// A program that still has the folder open swaps a folder in it for a link to one elsewhere, while root changes owners.
// Nothing outside may be changed.
func TestOwnAndPrivate_CantBeLedOut(t *testing.T) {
	for name, give := range map[string]func(*box, string) error{"Own": (*box).Own, "Private": (*box).Private} {
		b := newBox(t)
		b.passwd(systemOne)
		outside := filepath.Join(b.layout.Root, "outside")
		put(t, outside, "secret/key", "key", 0o400, longAgo)
		must(t, os.Chmod(outside, 0o500))
		before := modes(t, outside)
		data := b.layout.Data()
		dataFolder(t, data, "a")
		chown, swapped := b.chown, false
		b.chown = func(in *os.Root, name string, uid, gid int) error {
			if err := chown(in, name, uid, gid); err != nil {
				return err
			}
			if real := filepath.Join(data, "icons"); filepath.Join(in.Name(), name) == real && !swapped {
				swapped = true
				must(t, os.Rename(real, filepath.Join(data, "icons-was")))
				link(t, outside, real)
			}
			return nil
		}
		err := give(b, data)
		if !swapped || err == nil {
			t.Errorf("%s: swapped %v, and the error is %v", name, swapped, err)
		}
		if after := modes(t, outside); !maps.Equal(after, before) {
			t.Errorf("%s: outside it was %v and is %v", name, before, after)
		}
		for p := range b.owned {
			if rel, err := filepath.Rel(data, p); err != nil || strings.HasPrefix(rel, "icons/") || strings.HasPrefix(rel, "..") {
				t.Errorf("%s: %s was given away", name, p)
			}
		}
		must(t, os.Chmod(outside, 0o700))
	}
}

// Nobody else can get into the folder until all of it is done; after an error it stays closed.
func TestOwnAndPrivate_ClosedMeanwhile(t *testing.T) {
	for name, give := range map[string]func(*box, string) error{"Own": (*box).Own, "Private": (*box).Private} {
		for _, fails := range []bool{false, true} {
			b := newBox(t)
			b.passwd(systemOne)
			data := b.layout.Data()
			dataFolder(t, data, "a")
			must(t, os.Chmod(data, 0o755))
			mode := func() fs.FileMode {
				info, err := os.Stat(data)
				must(t, err)
				return info.Mode().Perm()
			}
			chown := b.chown
			var order []string
			b.chown = func(in *os.Root, name string, uid, gid int) error {
				path := filepath.Join(in.Name(), name)
				order = append(order, path+" "+fmt.Sprint(uid))
				if path != data && (mode() != 0o700 || b.owned[data] != "0:0") {
					t.Errorf("%s of %s: the folder is %v, of %s", name, path, mode(), b.owned[data])
				}
				if fails && strings.HasSuffix(path, "hops.db") {
					return errStep
				}
				return chown(in, name, uid, gid)
			}
			b.answer = func(cmd string) (string, error) {
				if strings.Contains(cmd, "restorecon") && mode() != 0o700 {
					t.Errorf("restorecon while the folder is %v", mode())
				}
				return "", nil
			}
			err := give(b, data)
			if fails != (err != nil) {
				t.Errorf("%s: %v", name, err)
			}
			if order[0] != data+" 0" {
				t.Errorf("%s: it began with %s", name, order[0])
			}
			want, owner := fs.FileMode(0o700), "0:0"
			if name == "Own" && !fails {
				want, owner = 0o750, "990:990"
			}
			if mode() != want || b.owned[data] != owner {
				t.Errorf("%s, fails %v: the folder is %v, of %s", name, fails, mode(), b.owned[data])
			}
		}
	}
}

// Own closes the folder before it begins, so a failure on the way keeps HOPS out of it: that has to be said, and only then.
func TestOwn_SaysItIsClosed(t *testing.T) {
	const closed = "HOPS can't use the folder "
	start := func() (*box, string) {
		b := newBox(t)
		b.passwd(systemOne)
		dataFolder(t, b.layout.Data(), "a")
		return b, b.layout.Data()
	}
	b, data := start()
	all := 0
	b.chown = func(*os.Root, string, int, int) error { all++; return nil }
	must(t, b.Own(data))
	for fail := 1; fail <= all; fail++ { // each change of an owner, from the first to the last
		b, data = start()
		n, chown := 0, b.chown
		b.chown = func(in *os.Root, name string, uid, gid int) error {
			if n++; n == fail {
				return errStep
			}
			return chown(in, name, uid, gid)
		}
		err := b.Own(data)
		names(t, err, named(data))
		if !errors.Is(err, errStep) {
			t.Errorf("%d: %v doesn't keep its cause", fail, err)
		}
		if says := strings.Contains(err.Error(), closed+named(data)); says != (b.owned[data] == "0:0") {
			t.Errorf("%d: the folder is of %q, and the error is: %v", fail, b.owned[data], err)
		}
	}
	b, data = start()
	b.answers["/usr/bin/restorecon -R "+data] = said{"restorecon: Read-only file system", 255}
	names(t, b.Own(data), "Read-only file system", closed+named(data))

	// A kept folder is meant to be closed to HOPS.
	b, data = start()
	b.chown = func(_ *os.Root, name string, _, _ int) error {
		if name == "hops.db" {
			return errStep
		}
		return nil
	}
	saysNot(t, b.Private(data), "HOPS can't")
}

// A file named lost+found isn't the disk's own folder, and what comes after it isn't passed over.
func TestOwn_FileNamedLostFound(t *testing.T) {
	b := newBox(t)
	b.passwd(systemOne)
	data := b.layout.Data()
	for _, n := range []string{"a", lostFound, "zz"} {
		put(t, data, n, "", 0o600, longAgo)
	}
	must(t, b.Own(data))
	for _, n := range []string{"a", lostFound, "zz"} {
		if b.owned[filepath.Join(data, n)] != "990:990" {
			t.Errorf("%s belongs to %q", n, b.owned[filepath.Join(data, n)])
		}
	}
}

func TestLabel(t *testing.T) {
	b := newBox(t)
	program := b.layout.Program()
	put(t, filepath.Dir(program), "hops", "", 0o755, longAgo)
	must(t, b.Label(program))
	b.commands(t, "/usr/bin/restorecon -R "+program)
	b.answers["/usr/bin/restorecon -R "+program] = said{"restorecon: Read-only file system", 255}
	names(t, b.Label(program), named(program), "Read-only file system")
	b.missing["restorecon"] = true // no SELinux: nothing to do
	must(t, b.Label(program))
	if err := b.Label(program + "-not"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("one that isn't there: %v", err)
	}
}

func TestPrivate(t *testing.T) {
	b := newBox(t)
	kept := Previous(b.layout.Data())
	dataFolder(t, kept, "a")
	must(t, b.Private(kept))
	b.commands(t)
	if b.owned[kept] != "0:0" || b.owned[filepath.Join(kept, "hops.db")] != "0:0" || len(b.owned) != 11 {
		t.Errorf("owners: %v", b.owned)
	}
	info, err := os.Stat(kept)
	must(t, err)
	if info.Mode().Perm() != 0o700 {
		t.Errorf("the folder is %v", info.Mode())
	}
	names(t, b.Private(kept+"-not"), named(kept+"-not"))
}

// ---- the port ----

func TestPortHolder(t *testing.T) {
	const (
		head      = "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n"
		listening = "   0: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 5551 1 0 100 0 0 10 0\n"
		talking   = "   1: 0100007F:0050 0100007F:9999 01 00000000:00000000 00:00000000 00000000  1000        0 5552 1 0 100 0 0 10 0\n"
		on6       = "   0: 00000000000000000000000000000000:01BB 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000 0 0 5553 1 0 100 0 0 10 0\n"
	)
	b := newBox(t)
	if _, err := b.PortHolder(8080); err == nil {
		t.Error("the ports can't be read, and no error")
	}
	put(t, b.proc, "net/tcp", head+listening+talking, 0o600, longAgo)
	put(t, b.proc, "net/tcp6", head+on6, 0o600, longAgo)
	put(t, b.proc, "812/comm", "nginx\n", 0o600, longAgo)
	put(t, b.proc, "812/fd/0", "", 0o600, longAgo)
	link(t, "socket:[5551]", filepath.Join(b.proc, "812/fd/7"))
	put(t, b.proc, "900/comm", "other\n", 0o600, longAgo)
	for port, want := range map[int]string{8080: `"nginx" (process 812)`, 80: "", 443: "a program that couldn't be told", 9000: ""} {
		if got, err := b.PortHolder(port); got != want || err != nil {
			t.Errorf("port %d: %q, %v; want %q", port, got, err, want)
		}
	}
	must(t, os.Remove(filepath.Join(b.proc, "net/tcp6"))) // no IPv6 on this computer
	if got, err := b.PortHolder(443); got != "" || err != nil {
		t.Errorf("without IPv6: %q, %v", got, err)
	}
	put(t, b.proc, "net/tcp", head+"what is this\n", 0o600, longAgo)
	if _, err := b.PortHolder(8080); err == nil {
		t.Error("a line that can't be read, and no error")
	}
}

// A port is a service's when its main program, or another in its control group, has it open.
func TestListens(t *testing.T) {
	const (
		head = "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n"
		on   = "   0: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 5551 1 0 100 0 0 10 0\n"
		ask  = "/usr/bin/systemctl show --property=MainPID --property=ControlGroup -- hops.service"
	)
	for name, c := range map[string]struct {
		pid, cgroup, systemd string
		want                 bool
	}{
		"main program":    {"812", "0::/x", "MainPID=812\nControlGroup=\n", true},
		"control group":   {"812", "0::/system.slice/hops.service", "MainPID=700\nControlGroup=/system.slice/hops.service\n", true},
		"beneath it":      {"812", "0::/system.slice/hops.service/child", "MainPID=700\nControlGroup=/system.slice/hops.service\n", true},
		"older Linux":     {"812", "4:cpu:/\n1:name=systemd:/system.slice/hops.service\n0::/", "MainPID=700\nControlGroup=/system.slice/hops.service\n", true},
		"another service": {"812", "0::/system.slice/hops.service2", "MainPID=700\nControlGroup=/system.slice/hops.service\n", false},
		"another control": {"812", "4:cpu:/system.slice/hops.service", "MainPID=700\nControlGroup=/system.slice/hops.service\n", false},
		"service stopped": {"812", "0::/", "MainPID=0\nControlGroup=\n", false},
	} {
		b := newBox(t)
		put(t, b.proc, "net/tcp", head+on, 0o600, longAgo)
		put(t, b.proc, "700/cgroup", "0::/system.slice/hops.service\n", 0o600, longAgo) // ours, but it doesn't have the port
		put(t, b.proc, c.pid+"/cgroup", c.cgroup+"\n", 0o600, longAgo)
		put(t, b.proc, c.pid+"/fd/0", "", 0o600, longAgo)
		link(t, "socket:[5551]", filepath.Join(b.proc, c.pid, "fd/7"))
		b.answers[ask] = said{c.systemd, 0}
		if got, err := b.Listens("hops", 8080); got != c.want || err != nil {
			t.Errorf("%s: %v, %v", name, got, err)
		}
		if got, err := b.Listens("hops", 80); got || err != nil {
			t.Errorf("%s: a free port: %v, %v", name, got, err)
		}
		for _, bad := range []said{{"Failed to connect to bus", 1}, {"", 0}, {"MainPID=x\n", 0}} {
			b.answers[ask] = bad
			if _, err := b.Listens("hops", 8080); err == nil {
				t.Errorf("systemd says %+v, and no error", bad)
			} else {
				names(t, err, "8080")
			}
		}
	}
	b := newBox(t)
	if _, err := b.Listens("hops", 8080); err == nil {
		t.Error("the ports can't be read, and no error")
	}
}

// answering is a box where something answers at every port.
type answering struct {
	*box
	h Health
}

func (a answering) Health(string, int) (Health, error) { return a.h, nil }

// The port is in use, but by what can't be seen: that is never "another program", which it may not be.
func TestListens_CantTellWhose(t *testing.T) {
	const (
		head = "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n"
		on   = "   0: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 5551 1 0 100 0 0 10 0\n"
		on6  = "   0: 00000000000000000000000001000000:1F90 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000 0 0 5553 1 0 100 0 0 10 0\n"
	)
	for name, prepare := range map[string]func(b *box){
		"no program": func(*box) {},
		"only of 1 of 2 sockets": func(b *box) {
			put(t, b.proc, "net/tcp6", head+on6, 0o600, longAgo)
			put(t, b.proc, "812/cgroup", "0::/system.slice/nginx.service\n", 0o600, longAgo)
			put(t, b.proc, "812/comm", "nginx\n", 0o600, longAgo)
			put(t, b.proc, "812/fd/0", "", 0o600, longAgo)
			link(t, "socket:[5551]", filepath.Join(b.proc, "812/fd/7"))
		},
		"a program without its control group": func(b *box) {
			put(t, b.proc, "812/comm", "hops\n", 0o600, longAgo)
			put(t, b.proc, "812/fd/0", "", 0o600, longAgo)
			link(t, "socket:[5551]", filepath.Join(b.proc, "812/fd/7"))
		},
	} {
		b := newBox(t)
		must(t, os.Mkdir(b.layout.Data(), 0o750))
		put(t, b.proc, "net/tcp", head+on, 0o600, longAgo)
		prepare(b)
		b.answers["/usr/bin/systemctl show --property=MainPID --property=ControlGroup -- hops.service"] =
			said{"MainPID=700\nControlGroup=/system.slice/hops.service\n", 0}
		b.answers["/usr/bin/systemctl show --property=ActiveState -- hops.service"] = said{"ActiveState=active\n", 0}
		if ours, err := b.Listens("hops", 8080); ours || err == nil {
			t.Errorf("%s: %v, %v", name, ours, err)
		} else {
			names(t, err, "couldn't find out", "8080")
		}
		err := WaitNew(context.Background(), answering{b, Health{Status: "ok", Version: "3.2.0"}}, b.layout.Data(), "", nil, "3.2.0", func(string) {})
		names(t, notReady(t, err, Silent), "Port 8080 is used by", "whether that is this HOPS couldn't be found out")
		saysNot(t, err, "Another program", "another program", "isn't this HOPS")
	}
}

// Firewall rules can send a port on to a container or another computer: there is an answer, and no program here that has the port.
func TestWaitNew_AnswerFromElsewhere(t *testing.T) {
	b := newBox(t)
	must(t, os.Mkdir(b.layout.Data(), 0o750))
	put(t, b.proc, "net/tcp", "  sl  local_address\n", 0o600, longAgo)
	b.answers["/usr/bin/systemctl show --property=ActiveState -- hops.service"] = said{"ActiveState=active\n", 0}
	err := WaitNew(context.Background(), answering{b, Health{Status: "ok", Version: "3.2.0"}}, b.layout.Data(), "192.0.2.10", nil, "3.2.0", func(string) {})
	names(t, notReady(t, err, Silent), "omething that isn't this HOPS answered at port 8080", "no program on this computer has that port")
}

func TestPortHolder_Real(t *testing.T) {
	b := newBox(t)
	b.proc = "/proc"
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	port := l.Addr().(*net.TCPAddr).Port
	got, err := b.PortHolder(port)
	if err != nil || !strings.HasSuffix(got, fmt.Sprintf("(process %d)", os.Getpid())) {
		t.Errorf("got %q, %v", got, err)
	}
	must(t, l.Close())
	if got, err := b.PortHolder(port); got != "" || err != nil {
		t.Errorf("once closed: %q, %v", got, err)
	}
}

// ---- the system's tools ----

func TestSystemTool(t *testing.T) {
	dir := tempDir(t)
	for _, n := range []string{"sh", "only-in-path"} {
		must(t, os.WriteFile(filepath.Join(dir, n), []byte("#!/bin/sh\n"), 0o700)) // #nosec G306 -- it has to look like a program
	}
	t.Setenv("PATH", dir)
	got, err := systemTool("sh")
	if err != nil || strings.HasPrefix(got, dir) {
		t.Errorf("sh is %q, %v", got, err)
	}
	_, err = systemTool("only-in-path")
	var none *noToolError
	if !errors.As(err, &none) {
		t.Errorf("got %v", err)
	}
	names(t, err, `"only-in-path"`, "/usr/bin")
}

func TestRunTool(t *testing.T) {
	sh, err := systemTool("sh")
	must(t, err)
	t.Setenv("LANG", "de_DE.UTF-8")
	t.Setenv("SYSTEMD_OFFLINE", "1")
	out, aside, err := runTool(time.Minute, sh, "-c", `echo "$LC_ALL $LANG $SYSTEMD_OFFLINE"; echo a >&2; echo  side >&2`)
	if out != "C.UTF-8  \n" || aside != "a side" || err != nil {
		t.Errorf("got %q, %q, %v", out, aside, err)
	}
	out, _, err = runTool(time.Minute, sh, "-c", "echo half; echo 'it went  wrong' >&2; echo 'twice' >&2; exit 3")
	var tool *toolError
	var exit *exec.ExitError
	if !errors.As(err, &tool) || !errors.As(err, &exit) || tool.code != 3 || tool.said != "it went wrong twice" || out != "half\n" {
		t.Errorf("got %q, %+v", out, err)
	}
	names(t, failed("do it", err), "couldn't do it", `"it went wrong twice"`)
	_, _, err = runTool(time.Minute, sh, "-c", "exit 4")
	names(t, failed("do it", err), "exit status 4")
	_, _, err = runTool(20*time.Millisecond, sh, "-c", "exec sleep 60")
	names(t, failed("do it", err), "took longer than")
	_, _, err = runTool(time.Minute, sh+"-not")
	names(t, failed("do it", err), "it isn't there")
}

func TestOS(t *testing.T) {
	s, err := OS(Layout{Root: tempDir(t)}, func(string) {})
	if err != nil {
		if !errors.Is(err, ErrNoSystemd) {
			t.Error(err)
		}
		return // a computer without systemd
	}
	if s.Root() != (os.Geteuid() == 0) {
		t.Errorf("Root() = %v", s.Root())
	}
	if d := time.Since(s.Now()); d < 0 || d > time.Minute {
		t.Errorf("its clock is %v behind", d)
	}
}

func TestMoveUnitFiles_NotAFile(t *testing.T) {
	from, to := unitPlaces(t)
	oldUnit(t, from)
	pipe := filepath.Join(from+".d", "pipe")
	must(t, syscall.Mkfifo(pipe, 0o600))
	names(t, moveUnitFiles(from, to), named(pipe))
	if len(inTheFolders(t, from)) != 2 || len(inTheFolders(t, to)) > 0 {
		t.Errorf("it is at %v and %v", inTheFolders(t, from), inTheFolders(t, to))
	}
}

// A pipe in the place of HOPS's own file would be waited for, for ever.
func TestLastPort_NotAPort(t *testing.T) {
	for name, place := range map[string]func(string) error{
		"pipe": func(p string) error { return syscall.Mkfifo(p, 0o600) },
		"pipe that is open": func(p string) error {
			if err := syscall.Mkfifo(p, 0o600); err != nil {
				return err
			}
			w, err := os.OpenFile(p, os.O_RDWR, 0)
			t.Cleanup(func() { _ = w.Close() })
			return err
		},
		"folder": func(p string) error { return os.Mkdir(p, 0o700) },
		"long":   func(p string) error { return os.WriteFile(p, []byte("80"+strings.Repeat(" ", 1<<20)), 0o600) },
	} {
		data := tempDir(t)
		file := filepath.Join(data, safemode.LastPortFile)
		must(t, place(file))
		done := make(chan error, 1)
		go func() {
			port, err := lastPort(data)
			if port != safemode.DefaultPort {
				err = errors.Join(err, fmt.Errorf("the port is %d", port))
			}
			done <- err
		}()
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("%s: no error", name)
				continue
			}
			names(t, err, named(file))
			saysNot(t, err, "the port is")
		case <-time.After(10 * time.Second):
			t.Errorf("%s: it is still waiting", name)
		}
	}
}

// ---- the home folders, and sudo ----

func TestHomes(t *testing.T) {
	const ask = "/usr/bin/getent passwd"
	b := newBox(t)
	b.answers[ask] = said{"root:x:0:0:root:/root:/bin/bash\ndaemon:x:1:1::/usr/sbin:/usr/sbin/nologin\nhops:x:990:990::/srv/hops:/usr/sbin/nologin\n" +
		"sam:x:1000:1000:Sam:/home/sam:/bin/bash\nthis isn't one\nnohome:x:1001:1001:::/bin/bash\n", 0}
	homes, err := b.Homes()
	if err != nil || !slices.Equal(homes, []string{"/root", "/home/sam"}) {
		t.Errorf("got %q, %v", homes, err)
	}
	b.commands(t, ask)
	for _, a := range []said{{"getent: can't connect", 1}, {"", 0}, {"", 2}, {"this isn't one\n", 0}} {
		b.answers[ask] = a
		if homes, err := b.Homes(); err == nil || homes != nil {
			t.Errorf("%+v: %q, %v", a, homes, err)
		}
	}
}

func TestSudo(t *testing.T) {
	b := newBox(t)
	if !b.Sudo() {
		t.Error("it is there")
	}
	b.missing["sudo"] = true
	if b.Sudo() {
		t.Error("it isn't there")
	}
}

// A line of the computer's list of connections that can't be read is shown as it is, in one pair of quote marks (it was
// a quote inside a quote, with "\\n" at its end; Task 9.43).
func TestAnUnreadableListOfConnectionsIsSaidOnce(t *testing.T) {
	_, err := listening("  sl  local_address\n   0: Süd \"x\"\n", 8080)
	if err == nil {
		t.Fatal("read")
	}
	const want = `couldn't find out what uses port 8080: a line of this computer's list of connections isn't as expected: "0: Süd "x""`
	if got := couldntDo("find out what uses port 8080", err).Error(); got != want {
		t.Errorf("%s\nwant %s", got, want)
	}
}
