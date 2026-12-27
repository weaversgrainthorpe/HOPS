package main

import (
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/selfinstall"
)

// noComputer is a computer that these commands only get as far as asking 2 things of: any other call ends the test.
type noComputer struct {
	selfinstall.Computer
	root bool
	unit func() (selfinstall.UnderWay, error)
}

func (c noComputer) Root() bool                              { return c.root }
func (c noComputer) Now() time.Time                          { return time.Date(2026, 12, 27, 13, 5, 0, 0, time.UTC) }
func (c noComputer) UnderWay() (selfinstall.UnderWay, error) { return c.unit() }

// deaf is a terminal that is there, and never read.
type deaf struct{ strings.Builder }

func (*deaf) ReadLine() (string, error) { return "", io.EOF }
func (*deaf) Forget() error             { return nil }

// aComputer has nothing of the real one's in it.
func aComputer(t *testing.T) installer {
	t.Helper()
	signals := make(chan os.Signal)
	return installer{
		computer: func(func(string)) (selfinstall.Computer, error) {
			return noComputer{unit: func() (selfinstall.UnderWay, error) { return selfinstall.UnderWay{}, nil }}, nil
		},
		layout: selfinstall.Layout{Root: t.TempDir()}, program: "/home/sam/my apps/hops",
		terminal: func() (selfinstall.Terminal, error) { return nil, nil },
		signals:  func(...os.Signal) (<-chan os.Signal, func()) { return signals, func() {} },
		address:  func() string { return "" }, exit: func(int) { t.Error("it ended the program") }, prepare: func() {}, quiet: func() {},
	}
}

func TestInstallOptions(t *testing.T) {
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args []string
		want selfinstall.Options
	}{
		{nil, selfinstall.Options{}},
		{[]string{"--yes"}, selfinstall.Options{Yes: true}},
		{[]string{"--from", "/srv/hops data", "--port", "8095", "--host=192.0.2.4"}, selfinstall.Options{From: "/srv/hops data", Port: 8095, Host: "192.0.2.4"}},
		{[]string{"--from", "data/"}, selfinstall.Options{From: filepath.Join(here, "data")}},
		{[]string{"-yes", "--url=https://192.0.2.7/hops", "--version", "3.2.0"}, selfinstall.Options{Yes: true, URL: "https://192.0.2.7/hops", Version: "3.2.0"}},
	} {
		got, help, err := installOptions(c.args)
		if err != nil || help || got != c.want {
			t.Errorf("%q: %+v, %v, %v", c.args, got, help, err)
		}
	}
	for _, c := range []string{"--help", "-h", "-help"} {
		if _, help, err := installOptions([]string{"--yes", c}); !help || err != nil {
			t.Errorf("%s: %v, %v", c, help, err)
		}
	}
}

// A mistyped command says which part of it is wrong, shows the usage, and does nothing.
func TestInstall_Mistyped(t *testing.T) {
	c := aComputer(t)
	c.computer = func(func(string)) (selfinstall.Computer, error) {
		t.Error("it looked at the computer")
		return nil, io.EOF
	}
	for _, bad := range []struct {
		typed string
		says  string
	}{
		{"--form /srv/data", `There is no option "--form".`},
		{"--from", `"--from" needs a folder after it.`},
		{"--from --yes", `"--from" needs a folder after it.`},
		{"--from=", `"--from" needs a folder after it.`},
		{"--port", `"--port" needs a number from 1 to 65535 after it.`},
		{"--port 80a", `"--port" needs a number from 1 to 65535 after it, not "80a".`},
		{"--port 65536", `"--port" needs a number from 1 to 65535 after it, not "65536".`},
		{"--host", `"--host" needs an address after it.`},
		{"--version", `"--version" needs a version after it.`},
		{"--url", `"--url" needs an address after it.`},
		{"--yes=no", `"--yes" is typed by itself, without "=no".`},
		{"--yes please", `"please" isn't an option.`},
		{"-- --yes", `There is no option "--".`},
	} {
		var out, screen strings.Builder
		if code := c.install(strings.Fields(bad.typed), &out, &screen); code != 2 {
			t.Errorf("%s: exit code %d", bad.typed, code)
		}
		if text := screen.String(); !strings.HasPrefix(text, bad.says+" Nothing was changed.\n\nUsage:\n  hops install") || out.Len() != 0 {
			t.Errorf("%s:\n%s%s", bad.typed, out.String(), text)
		}
	}
	// What is typed before the word belongs to a HOPS that is started.
	c.before = []string{"data", "host"}
	var screen strings.Builder
	if code := c.install(nil, io.Discard, &screen); code != 2 || !strings.HasPrefix(screen.String(), `Options go after the word install, and "--data" was typed before it. Nothing was changed.`) {
		t.Errorf("exit code %d:\n%s", code, screen.String())
	}
}

// HOPS's own log isn't for the screen of a command. run() has set its level by then, as here.
func TestInstall_NoLogOnTheScreen(t *testing.T) {
	was, logger, zone := os.Stderr, slog.Default(), hopstime.Current()
	t.Cleanup(func() { slog.SetDefault(logger); hopstime.Restore(zone) })
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	setLogLevel("info")
	c, real := aComputer(t), thisInstaller()
	c.prepare, c.quiet = real.prepare, real.quiet
	c.install(nil, io.Discard, io.Discard)
	os.Stderr = was
	_ = w.Close()
	if b, err := io.ReadAll(r); err != nil || len(b) > 0 {
		t.Errorf("before the first screen, on the standard error: %s%v", b, err)
	}
}

func TestInstall_Help(t *testing.T) {
	c := aComputer(t)
	c.computer = func(func(string)) (selfinstall.Computer, error) {
		t.Error("it looked at the computer")
		return nil, io.EOF
	}
	var out strings.Builder
	if code := c.install([]string{"--help"}, &out, io.Discard); code != 0 {
		t.Errorf("exit code %d", code)
	}
	for _, option := range []string{"--yes", "--from <folder>", "--port <number>", "--host <address>", "--url", "--version"} {
		if !strings.Contains(out.String(), option) {
			t.Errorf("%s isn't in:\n%s", option, out.String())
		}
	}
	if !strings.Contains(strings.Join(strings.Fields(out.String()), " "), "Without a terminal there is nobody to ask: it then goes ahead with a new install, and with an upgrade in the standard place") {
		t.Errorf("it doesn't say what happens without a terminal:\n%s", out.String())
	}
	if strings.Contains(out.String(), selfinstall.WorkCommand) {
		t.Error("the unit's own command is in the usage")
	}
}

// Who isn't an administrator gets the line as it was typed, with sudo and the whole path.
func TestInstall_NotRoot(t *testing.T) {
	c := aComputer(t)
	var out strings.Builder
	code := c.install([]string{"--from", "/srv/hops data", "--yes"}, &out, io.Discard)
	if code != 1 || !strings.Contains(out.String(), "\n  sudo '/home/sam/my apps/hops' install --from '/srv/hops data' --yes\n") {
		t.Errorf("exit code %d:\n%s", code, out.String())
	}
	window := &deaf{}
	c.terminal = func() (selfinstall.Terminal, error) { return window, nil }
	out.Reset()
	if code := c.install(nil, &out, io.Discard); code != 1 || out.Len() != 0 || !strings.Contains(window.String(), "sudo ") {
		t.Errorf("exit code %d, on the standard output: %q, in the window: %q", code, out.String(), window.String())
	}
	c.terminal = func() (selfinstall.Terminal, error) { return nil, errors.New("it is locked") }
	if code := c.install(nil, &out, io.Discard); code != 1 || !strings.Contains(out.String(), "It is locked") || !strings.Contains(out.String(), "sudo ") {
		t.Errorf("exit code %d:\n%s", code, out.String())
	}
}

func TestInstall_NoComputer(t *testing.T) {
	c := aComputer(t)
	c.computer = func(func(string)) (selfinstall.Computer, error) { return nil, selfinstall.ErrNoSystemd }
	var out strings.Builder
	if code := c.install(nil, &out, io.Discard); code != 1 || !strings.Contains(out.String(), "\n  '/home/sam/my apps/hops'\n") {
		t.Errorf("exit code %d:\n%s", code, out.String())
	}
}

// Typed by hand, the unit's own command does nothing.
func TestInstallWork_ByHand(t *testing.T) {
	c := aComputer(t)
	for _, args := range [][]string{nil, {"/opt/.hops-install-0123456789abcdef"}, {"--help"}, {"a", "b"}} {
		var screen strings.Builder
		code := c.work(args, &screen)
		if code != 2 || !strings.Contains(strings.Join(strings.Fields(screen.String()), " "), "which starts it by itself. Nothing was changed.") {
			t.Errorf("%q: exit code %d:\n%s", args, code, screen.String())
		}
	}
	c.computer = func(func(string)) (selfinstall.Computer, error) { return nil, selfinstall.ErrNotCovered }
	var screen strings.Builder
	if code := c.work(nil, &screen); code != 1 || !strings.Contains(screen.String(), "on Linux only") {
		t.Errorf("exit code %d:\n%s", code, screen.String())
	}
}

// SIGTERM is the end of the work at once; Ctrl+C is not.
func TestInstallWork_Signals(t *testing.T) {
	c := aComputer(t)
	signals, ended, asked := make(chan os.Signal), make(chan int, 1), make(chan struct{})
	var watched []os.Signal
	c.signals = func(which ...os.Signal) (<-chan os.Signal, func()) { watched = which; return signals, func() {} }
	c.exit = func(code int) { ended <- code; <-asked }
	c.computer = func(func(string)) (selfinstall.Computer, error) {
		return noComputer{unit: func() (selfinstall.UnderWay, error) {
			signals <- os.Interrupt
			signals <- os.Interrupt
			signals <- syscall.SIGHUP
			select {
			case code := <-ended:
				t.Errorf("ended with %d", code)
			default:
			}
			signals <- syscall.SIGTERM
			if code := <-ended; code != 1 {
				t.Errorf("ended with %d", code)
			}
			close(asked)
			return selfinstall.UnderWay{}, errors.New("no")
		}}, nil
	}
	c.work([]string{"/opt/.hops-install-0123456789abcdef"}, io.Discard)
	for _, s := range []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP} {
		if !slices.Contains(watched, s) {
			t.Errorf("%v isn't watched", s)
		}
	}
}

// The words are where the others are, and the unit's own isn't in the usage. The 2 that are still to come are known to the
// search already.
func TestInstall_Commands(t *testing.T) {
	for _, name := range []string{"install", "install-work"} {
		if subcommands[name] == nil {
			t.Errorf("hops %s isn't there", name)
		}
	}
	for _, name := range []string{"install", "install-work", "go-back", "uninstall"} {
		if hopsfind.Serves([]string{name, "--yes"}) {
			t.Errorf("a running hops %s is taken for a HOPS", name)
		}
	}
	text := usageText()
	if !strings.Contains(text, "hops install ") || strings.Contains(text, "install-work") {
		t.Errorf("the usage is:\n%s", text)
	}
}
