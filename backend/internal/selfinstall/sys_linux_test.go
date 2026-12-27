package selfinstall

import (
	"errors"
	"fmt"
	"io/fs"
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
)

// box is a Linux computer whose commands, programs and clock are made up: nothing here reaches the real ones.
type box struct {
	*linuxSys
	missing map[string]bool                  // tools it doesn't have
	ran     []string                         // each command, whole
	answer  func(cmd string) (string, error) // to a command that isn't in answers; nil is "" and no error
	answers map[string]said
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
	b := &box{missing: map[string]bool{}, answers: map[string]said{}, clock: start, start: start,
		at: map[time.Duration]func(){}, running: map[int]hopsfind.Install{}, owned: map[string]string{}}
	b.linuxSys = &linuxSys{
		layout: Layout{Root: root}, proc: filepath.Join(root, "proc"), units: []string{filepath.Join(root, "etc/systemd/system")},
		tool: func(name string) (string, error) {
			if b.missing[name] {
				return "", &noToolError{name}
			}
			return "/usr/bin/" + name, nil
		},
		run: func(_ time.Duration, program string, args ...string) (string, error) {
			cmd := strings.Join(append([]string{program}, args...), " ")
			b.ran = append(b.ran, cmd)
			a, ok := b.answers[cmd]
			if !ok {
				if b.answer != nil {
					return b.answer(cmd)
				}
				return "", nil
			}
			return a.result(cmd)
		},
		look: func() (hopsfind.Result, error) {
			res := hopsfind.Result{Blocked: slices.Clone(b.blocked)}
			for _, in := range b.running {
				res.Installs = append(res.Installs, in)
			}
			return res, nil
		},
		process: func(pid int) (process, error) { return boxProcess{b, pid}, nil },
		chown: func(path string, uid, gid int) error {
			b.owned[path] = fmt.Sprintf("%d:%d", uid, gid)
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
		if cmd == "/usr/bin/systemctl stop -- hops.service" {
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
	if !errors.As(err, &s) || s.PID != pid {
		t.Fatalf("got %v, want a StillRunning of process %d", err, pid)
	}
	names(t, err, "process "+strconv.Itoa(pid), named(s.Program))
	return s
}

func TestStop_Service(t *testing.T) {
	b := newBox(t)
	must(t, b.Stop(b.oldService(t)))
	b.commands(t, "/usr/bin/systemctl stop -- hops.service")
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
	b.answers["/usr/bin/systemctl stop -- hops.service"] = said{"Failed to stop hops.service: Access denied\n", 4}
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
		if !s.Again || s.StartedBy != "cron.service" {
			t.Errorf("%+v", s)
		}
		names(t, s, "started it again", `"cron.service"`)
	}
}

func TestStop_ServiceDoesntEnd(t *testing.T) {
	b := newBox(t)
	old := b.oldService(t)
	b.answer = nil // systemd says it's done, and it isn't
	if s := stillRunning(t, b.Stop(old), 4242); s.Again {
		t.Errorf("%+v", s)
	}
}

// Another HOPS is left alone, unless it uses the same data, by whatever name, or may do.
func TestStop_OtherHOPS(t *testing.T) {
	b := newBox(t)
	old := b.oldService(t)
	b.running[5000] = hopsfind.Install{Program: "/srv/hops", DataDir: b.dataFolder(t, "other"), Kind: hopsfind.ByHand, PID: 5000}
	b.running[5001] = hopsfind.Install{Program: "/app/hops", Kind: hopsfind.InContainer, PID: 5001}
	must(t, b.Stop(old))

	b = newBox(t)
	old = b.oldService(t)
	also := filepath.Join(b.layout.Root, "also")
	link(t, old.DataDir, also)
	b.running[5000] = hopsfind.Install{Program: "/srv/hops", DataDir: also, Kind: hopsfind.ByHand, PID: 5000}
	stillRunning(t, b.Stop(old), 5000)

	b = newBox(t)
	old = b.oldService(t)
	b.running[5000] = hopsfind.Install{Program: "/srv/hops", Kind: hopsfind.ByHand, PID: 5000}
	if s := stillRunning(t, b.Stop(old), 5000); !s.Unsure {
		t.Errorf("%+v", s)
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

// What Stop goes by: a service's program is seen among the running ones, with its data folder.
func TestLookForRunning(t *testing.T) {
	root := tempDir(t)
	proc := filepath.Join(root, "proc")
	if _, err := lookForRunning(hopsfind.Search{ProcDir: proc}); err == nil {
		t.Error("no /proc, and no error")
	}
	for pid, cgroup := range map[string]string{"self": "0::/system.slice/hops-install.service", "42": "0::/system.slice/hops.service"} {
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
	b.commands(t, disable, isEnabled)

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

// disable also removes the service file itself when that is a link to a file kept elsewhere: the service would be gone.
func TestSetBoot_ServiceFileIsALink(t *testing.T) {
	b := newBox(t)
	file := b.layout.Unit()
	link(t, "/home/sam/HOPS/hops.service", file)
	b.answers[isEnabled] = said{"linked\n", 1}
	b.answer = func(cmd string) (string, error) {
		if cmd == disable {
			return "", os.Remove(file)
		}
		return "", nil
	}
	must(t, b.SetBoot("hops", false))
	b.commands(t, disable, reload, isEnabled)
	if to, err := os.Readlink(file); to != "/home/sam/HOPS/hops.service" {
		t.Errorf("the service file is now %q, %v", to, err)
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

func TestWriteUnit(t *testing.T) {
	b := newBox(t)
	b.missing["restorecon"] = true // most computers don't have it
	must(t, b.WriteUnit("[Unit]\n"))
	b.commands(t, reload)
	if text, err := os.ReadFile(b.layout.Unit()); string(text) != "[Unit]\n" {
		t.Errorf("the file has %q, %v", text, err)
	}
	b.missing["restorecon"] = false
	b.answers["/usr/bin/restorecon -R "+b.layout.Unit()] = said{"restorecon: Read-only file system", 255}
	names(t, b.WriteUnit("[Unit]\n"), named(b.layout.Unit()), "Read-only file system")
	b.ran = nil
	b.answers = map[string]said{reload: {"no", 1}}
	if err := b.WriteUnit("[Unit]\n"); err == nil {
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
	ask := fmt.Sprintf("/usr/bin/journalctl --no-pager --lines=200 --since=@%d --unit=hops.service", b.start.Unix())
	b.answers[ask] = said{"line 1\nline 2\n", 0}
	if got := b.Log("hops", b.start); got != "line 1\nline 2" {
		t.Errorf("got %q", got)
	}
	b.commands(t, ask)
	b.answers[ask] = said{"", 0}
	if got := b.Log("hops", b.start); !strings.Contains(got, `"hops.service" wrote nothing`) {
		t.Errorf("got %q", got)
	}
	b.answers[ask] = said{"No journal files were opened due to insufficient permissions.", 1}
	if got := b.Log("hops", b.start); !strings.Contains(got, "couldn't read") || !strings.Contains(got, "insufficient permissions") {
		t.Errorf("got %q", got)
	}
	b.answers[ask] = said{strings.Repeat("é", 100_000) + "the end", 0}
	if got := b.Log("hops", b.start); len(got) > 66_000 || !strings.HasSuffix(got, "the end") || !strings.HasPrefix(got, "(") {
		t.Errorf("%d bytes, from %.60q", len(got), got)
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
	if created, warning, err := b.Account(); !created || warning != "" || err != nil {
		t.Errorf("got %v, %q, %v", created, warning, err)
	}
	b.commands(t, askAccount, useradd, askAccount)

	b = newBox(t)
	b.missing["useradd"], b.missing["nologin"] = true, true
	adduser := "/usr/bin/adduser -S -D -H -h " + b.layout.Data() + " -s /bin/false -G hops hops"
	b.made(adduser)
	b.answers[askGroup] = said{"", 2}
	if created, _, err := b.Account(); !created || err != nil {
		t.Errorf("got %v, %v", created, err)
	}
	b.commands(t, askAccount, askGroup, "/usr/bin/addgroup -S hops", adduser, askAccount)
}

func TestAccount_CantBeMade(t *testing.T) {
	b := newBox(t)
	b.answers[askAccount] = said{"", 2}
	b.missing["useradd"], b.missing["adduser"] = true, true
	created, _, err := b.Account()
	names(t, err, `"hops"`, `"useradd"`, `"adduser"`)
	if created {
		t.Error("it says it made one")
	}

	b.missing["useradd"] = false
	b.answer = func(cmd string) (string, error) {
		return said{"useradd: group hops exists - if you want to add this user to that group, use -g.", 9}.result(cmd)
	}
	created, _, err = b.Account()
	names(t, err, `"hops"`, "group hops exists")
	if created {
		t.Error("it says it made one")
	}

	// Made, and then it isn't there: the undo has to know that it was made.
	b.answer = nil
	if created, _, err = b.Account(); !created || err == nil {
		t.Errorf("got %v, %v", created, err)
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
		created, warning, err := b.Account()
		if created || err != nil || (warning != "") != c.warns {
			t.Errorf("%s: %v, %q, %v", c.line, created, warning, err)
		}
		if c.warns && (!strings.Contains(warning, `"hops"`) || !strings.Contains(warning, "HOPS will run as that account")) {
			t.Errorf("%s: %q", c.line, warning)
		}
		b.commands(t, askAccount)
	}
}

func TestRemoveAccount(t *testing.T) {
	b := newBox(t)
	b.passwd(systemOne)
	b.answers[askGroup] = said{"", 2}
	must(t, b.RemoveAccount())
	b.commands(t, askAccount, "/usr/bin/userdel hops", askGroup)

	b.answers[askGroup] = said{"hops:x:990:\n", 0} // some systems keep the group
	must(t, b.RemoveAccount())
	b.commands(t, askAccount, "/usr/bin/userdel hops", askGroup, "/usr/bin/groupdel hops")

	b.missing["userdel"], b.missing["groupdel"] = true, true
	must(t, b.RemoveAccount())
	b.commands(t, askAccount, "/usr/bin/deluser hops", askGroup, "/usr/bin/delgroup hops")

	b.answers["/usr/bin/deluser hops"] = said{"deluser: hops is in use", 8}
	names(t, b.RemoveAccount(), `"hops"`, "hops is in use")
	b.ran = nil

	b.answers[askAccount] = said{"", 2}
	must(t, b.RemoveAccount())
	b.commands(t, askAccount)

	b.passwd("hops:x:1000:1000::/home/hops:/bin/bash")
	names(t, b.RemoveAccount(), `"hops"`)
	b.commands(t, askAccount)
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
	link(t, data, b.layout.Data()) // the data folder is a link to another disk
	must(t, b.Own(b.layout.Data()))
	b.commands(t, askAccount, "/usr/bin/restorecon -R "+data)

	want := []string{data}
	for _, n := range []string{"a.txt", "backups", "hops.db", "hops.db-wal", "icons", "icons/ spaced 'name' é.svg", "icons/deep",
		"icons/deep/er", "icons/deep/er/one.png", "icons/nothing.svg", "out", "pictures"} {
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
	b.chown = func(path string, _, _ int) error { return &fs.PathError{Op: "lchown", Path: path, Err: syscall.EPERM} }
	err := b.Own(b.layout.Data())
	names(t, err, named(b.layout.Data()))
	if !errors.Is(err, fs.ErrPermission) {
		t.Errorf("%v doesn't keep its cause", err)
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
	out, err := runTool(time.Minute, sh, "-c", `echo "$LC_ALL $LANG $SYSTEMD_OFFLINE"; echo aside >&2`)
	if out != "C.UTF-8  \n" || err != nil {
		t.Errorf("got %q, %v", out, err)
	}
	out, err = runTool(time.Minute, sh, "-c", "echo half; echo 'it went  wrong' >&2; echo 'twice' >&2; exit 3")
	var tool *toolError
	var exit *exec.ExitError
	if !errors.As(err, &tool) || !errors.As(err, &exit) || tool.code != 3 || tool.said != "it went wrong twice" || out != "half\n" {
		t.Errorf("got %q, %+v", out, err)
	}
	names(t, failed("do it", err), "couldn't do it", `"it went wrong twice"`)
	_, err = runTool(time.Minute, sh, "-c", "exit 4")
	names(t, failed("do it", err), "exit status 4")
	_, err = runTool(20*time.Millisecond, sh, "-c", "exec sleep 60")
	names(t, failed("do it", err), "took longer than")
	_, err = runTool(time.Minute, sh+"-not")
	names(t, failed("do it", err), "it isn't there")
}

func TestOS(t *testing.T) {
	s, err := OS(Layout{Root: tempDir(t)})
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
