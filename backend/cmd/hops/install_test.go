package main

import (
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/selfinstall"
)

// noComputer is a computer that these tests only get as far as asking 1 thing of: any other call ends the test.
type noComputer struct{ selfinstall.Sys }

func (noComputer) Root() bool { return false }

// deaf is a terminal that is there, and never read.
type deaf struct{ strings.Builder }

func (*deaf) ReadLine() (string, error) { return "", io.EOF }
func (*deaf) Forget() error             { return nil }

// aComputer has nothing of the real one's in it.
func aComputer(t *testing.T) installer {
	t.Helper()
	return installer{
		computer: func(func(string)) (selfinstall.Sys, error) { return noComputer{}, nil },
		layout:   selfinstall.Layout{Root: t.TempDir()}, program: "/home/sam/my apps/hops",
		terminal: func() (selfinstall.Terminal, error) { return nil, nil },
		signals:  func(...os.Signal) <-chan os.Signal { return nil },
		address:  func() string { return "" }, prepare: func() {}, quiet: func() {},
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
		got, help, err := installOptions(selfinstall.Linux, c.args)
		if err != nil || help || got != c.want {
			t.Errorf("%q: %+v, %v, %v", c.args, got, help, err)
		}
	}
	for _, c := range []string{"--help", "-h", "-help"} {
		if _, help, err := installOptions(selfinstall.Linux, []string{"--yes", c}); !help || err != nil {
			t.Errorf("%s: %v, %v", c, help, err)
		}
	}
}

// A mistyped command says which part of it is wrong, shows the usage, and does nothing.
func TestInstall_Mistyped(t *testing.T) {
	c := aComputer(t)
	c.computer = func(func(string)) (selfinstall.Sys, error) {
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
		{`Café"Süd"`, `"Café"Süd"" isn't an option.`},
		{"a\x1b[2J", `"a\x1b[2J" isn't an option.`}, // what a terminal would act on is spelled out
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
	c.computer = func(func(string)) (selfinstall.Sys, error) {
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

// install.sh removes the program that it has downloaded, so its place is on no screen for a computer without systemd.
func TestInstall_NoComputer(t *testing.T) {
	c := aComputer(t)
	c.computer = func(func(string)) (selfinstall.Sys, error) { return nil, selfinstall.ErrNoSystemd }
	var out strings.Builder
	if code := c.install(nil, &out, io.Discard); code != 1 || strings.Contains(out.String(), "my apps") || !strings.Contains(out.String(), "under Binary download") {
		t.Errorf("exit code %d:\n%s", code, out.String())
	}
	text := strings.Join(strings.Fields(out.String()), " ")
	for _, s := range []string{"To install HOPS here, ", "under Binary download or under Docker.", "To upgrade a HOPS that you start yourself, ", "follow Steps for Linux without systemd, under Upgrading."} {
		if !strings.Contains(text, s) {
			t.Errorf("%q isn't in:\n%s", s, out.String())
		}
	}
}

// Where the command can't do its work, it says where it can.
func TestInstall_NotCovered(t *testing.T) {
	c := aComputer(t)
	c.computer = func(func(string)) (selfinstall.Sys, error) { return nil, selfinstall.ErrNotCovered }
	var out strings.Builder
	if code := c.install(nil, &out, io.Discard); code != 1 || !strings.Contains(out.String(), "This command can't install HOPS on this kind of computer. Nothing was changed.") {
		t.Errorf("exit code %d:\n%s", code, out.String())
	}
}

// The command is where the others are, and install.sh knows a HOPS that has it by its line in the usage.
func TestInstall_Commands(t *testing.T) {
	if subcommands["install"] == nil || hopsfind.Serves([]string{"install", "--yes"}) {
		t.Error("hops install isn't there, or a running one is taken for a HOPS")
	}
	if !strings.Contains(usageText(), "hops install ") || !strings.Contains(installUsage(selfinstall.Linux), "\n  hops install [options]\n") {
		t.Errorf("the usage is:\n%s\n%s", usageText(), installUsage(selfinstall.Linux))
	}
}

// The usage names the computer and the script that it is for, and has the line that the scripts look for on each.
func TestInstall_UsageEachSystem(t *testing.T) {
	for on, says := range map[selfinstall.System][]string{
		selfinstall.Linux:   {"on this Linux computer,", " install.sh fills them in"},
		selfinstall.Mac:     {"on this Mac,", " install.sh fills them in"},
		selfinstall.Windows: {"on this Windows computer,", " install.ps1 fills them in"},
	} {
		for _, s := range append(says, "\n  hops install [options]\n") {
			if !strings.Contains(installUsage(on), s) {
				t.Errorf("%q isn't in:\n%s", s, installUsage(on))
			}
		}
	}
	// A program that Task Scheduler starts has a window that nobody sees: the command can't tell, and asks there.
	for _, on := range []selfinstall.System{selfinstall.Linux, selfinstall.Mac, selfinstall.Windows} {
		help := strings.Join(strings.Fields(installUsage(on)), " ")
		const last = "it moves a HOPS from another place only with --yes. "
		const says = "From Task Scheduler, or another program that starts it without a window you can see, add --yes (with install.ps1: -Yes): otherwise it waits for an answer that nobody can give. "
		if on == selfinstall.Windows && !strings.Contains(help, last+says+"Options:") {
			t.Errorf("Windows: %q isn't in:\n%s", says, help)
		}
		if on != selfinstall.Windows && !strings.Contains(help, last+"Options:") {
			t.Errorf("%s: the help has changed:\n%s", on.Computer(), help)
		}
	}
	for _, s := range []string{"\n  hops install [options]          install HOPS on this ", ": hops install --help says more\n", "\n  hops reset-password [--data", "\n  hops unpack-backup <file"} {
		if !strings.Contains(usageText(), s) {
			t.Errorf("%q isn't in:\n%s", s, usageText())
		}
	}
}

// What happens without --host is said alike by the 3 helps, and as the screen before the question does (selfinstall's
// aboutHost): an upgrade keeps the --host of the HOPS that is there (Plan.Host).
func TestInstall_HelpSaysWhatHostIsWithoutIt(t *testing.T) {
	const want = "have HOPS answer on this address only. Without it, the new HOPS keeps the --host that yours is started " +
		"with. If there is none, it is as Settings in HOPS says"
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join("..", "..", "..", "packaging", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, c := range []struct{ what, help, option, next string }{
		{"hops install", installUsage(selfinstall.Linux), "\n  --host <address> ", "\n  --port "},
		{"install.sh", read("install.sh"), "\n  --host <address> ", "\n  --port "},
		{"install.ps1", read("install.ps1"), "\n  -Host <address> ", "\n  -Port "},
	} {
		_, rest, found := strings.Cut(c.help, c.option)
		said, _, ends := strings.Cut(rest, c.next)
		if said = strings.Join(strings.Fields(said), " "); !found || !ends || said != want {
			t.Errorf("%s:\n got %s\nwant %s", c.what, said, want)
		}
	}
}
