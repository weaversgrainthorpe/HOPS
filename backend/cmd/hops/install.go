package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/selfinstall"
	"github.com/weaversgrainthorpe/HOPS/internal/version"
)

// installer is what `hops install`, and the unit that it has systemd start, need of this computer. The tests make their own.
type installer struct {
	computer func(note func(string)) (selfinstall.Computer, error)
	search   hopsfind.Search // Exe is this program, also when its file is gone
	layout   selfinstall.Layout
	program  string   // where this program is, to be typed
	before   []string // the options that were typed before the command
	terminal func() (selfinstall.Terminal, error)
	signals  func(...os.Signal) (c <-chan os.Signal, stop func())
	address  func() string // this computer's own, on its network
	exit     func(int)
	prepare  func() // for what holds in the whole program
	quiet    func() // no log on the screen
}

func thisInstaller() installer {
	in := installer{
		computer: func(note func(string)) (selfinstall.Computer, error) {
			return selfinstall.OS(selfinstall.Layout{}, note)
		},
		search: hopsfind.Default(), program: "hops",
		terminal: selfinstall.OpenTerminal, signals: catch, address: selfinstall.OwnAddress, exit: os.Exit,
		prepare: selfinstall.ZoneOfThisComputer, quiet: func() { slog.SetDefault(slog.New(slog.DiscardHandler)) },
	}
	if in.search.Exe != "" {
		in.program = in.search.Exe
	}
	if runtime.GOOS == "linux" {
		in.search.Exe = "/proc/self/exe" // opens this program itself, whatever is at its place by now
	}
	flag.Visit(func(f *flag.Flag) { in.before = append(in.before, f.Name) })
	return in
}

func catch(which ...os.Signal) (<-chan os.Signal, func()) {
	c := make(chan os.Signal, 8)
	signal.Notify(c, which...)
	return c, func() { signal.Stop(c) }
}

func installUsage() string {
	return `Usage:
  hops install [options]

This installs HOPS on this Linux computer, or upgrades the HOPS that is here. It shows what it found and what it will do,
and changes nothing until you answer yes. Without a terminal there is nobody to ask: it then goes ahead with a new install, and
with an upgrade in the standard place, but it moves a HOPS from another place only with --yes.

Options:
  --yes              don't ask, go ahead. What it isn't sure about is still not done
  --from <folder>    the data folder of the HOPS to upgrade: the one with the file hops.db in it
  --host <address>   have HOPS answer on this address only. Without it, it is as Settings in HOPS says
  --port <number>    go ahead only if this is the port that HOPS answers on
  --version <version>, --url <address>
                     where this program came from, for the lines to type that it shows. install.sh fills them in
  --help             show this, and do nothing
`
}

// installOptions reads what was typed after `hops install`. An error is for the admin.
func installOptions(args []string) (o selfinstall.Options, help bool, err error) {
	wants := map[string]string{"from": "a folder", "host": "an address", "port": "a number from 1 to 65535", "version": "a version", "url": "an address"}
	for len(args) > 0 {
		typed := args[0]
		args = args[1:]
		if !strings.HasPrefix(typed, "-") {
			return o, false, errors.New(textf("%s isn't an option.", strconv.Quote(typed)))
		}
		option, value, given := strings.Cut(typed, "=")
		name := strings.TrimPrefix(strings.TrimPrefix(option, "-"), "-")
		what, takesValue := wants[name]
		switch {
		case name == "help" || name == "h":
			return o, true, nil
		case name == "yes" && given:
			return o, false, errors.New(textf(`"%s" is typed by itself, without %s.`, option, strconv.Quote("="+value)))
		case name == "yes":
			o.Yes = true
			continue
		case !takesValue:
			return o, false, errors.New(textf("There is no option %s.", strconv.Quote(option)))
		case !given && len(args) > 0 && !strings.HasPrefix(args[0], "-"):
			value, args = args[0], args[1:]
		}
		if value == "" {
			return o, false, errors.New(textf(`"%s" needs %s after it.`, option, what))
		}
		switch name {
		case "from":
			if o.From, err = filepath.Abs(value); err != nil {
				return o, false, errors.New(textf("Couldn't tell which folder %s is: %s. Type its whole path, from the first / on.", strconv.Quote(value), hopsfind.ErrReason(err)))
			}
		case "port":
			if o.Port, err = strconv.Atoi(value); err != nil || o.Port < 1 || o.Port > 65535 {
				return o, false, errors.New(textf(`"%s" needs %s after it, not %s.`, option, what, strconv.Quote(value)))
			}
		case "host":
			o.Host = value
		case "version":
			o.Version = value
		case "url":
			o.URL = value
		}
	}
	return o, false, nil
}

// install is `hops install`. What it says goes to the terminal, or to stdout when there is none.
func (in installer) install(args []string, stdout, stderr io.Writer) int {
	o, help, err := installOptions(args)
	if help {
		_, _ = io.WriteString(stdout, installUsage())
		return 0
	}
	if err == nil && len(in.before) > 0 {
		err = errors.New(textf(`Options go after the word install, and "--%s" was typed before it.`, in.before[0]))
	}
	if err != nil {
		hopsfind.Say(stderr, "%s Nothing was changed.\n\n", err)
		_, _ = io.WriteString(stderr, installUsage())
		return 2
	}
	in.quiet() // first of all. What goes wrong is on the screen in plain words, and the unit, which looks again, has the rest in its log
	in.prepare()
	terminal, err := in.terminal()
	if err != nil {
		_, _ = io.WriteString(stdout, selfinstall.NoTerminal(err)) // and goes on as without one
	}
	out := stdout
	if terminal != nil {
		out = terminal
	}
	signals, stop := in.signals(selfinstall.Watched()...)
	defer stop()
	computer, err := in.computer(func(string) {}) // as with quiet
	if err != nil {
		_, _ = io.WriteString(out, selfinstall.NoComputer(err, in.program))
		return 1
	}
	typed := []string{"sudo", hopsfind.ShellQuote(in.program), selfinstall.InstallCommand}
	for _, a := range args {
		typed = append(typed, hopsfind.ShellQuote(a))
	}
	return (&selfinstall.Front{Computer: computer, Search: in.search, Layout: in.layout, Options: o, Version: version.String(),
		Line: strings.Join(typed, " "), Terminal: terminal, Out: stdout, Signals: signals}).Run()
}

// work is what the unit runs: `hops install-work <the unit's folder>`.
func (in installer) work(args []string, stderr io.Writer) int {
	in.prepare()
	w := &selfinstall.Worker{Search: in.search, Layout: in.layout, Version: version.String(), Address: in.address(), PID: os.Getpid(), Err: stderr}
	if len(args) == 1 {
		w.Folder = args[0]
	}
	ctx, stopWork := context.WithCancel(context.Background())
	defer stopWork()
	signals, _ := in.signals(selfinstall.Watched()...) // until this program ends: a second Ctrl+C mustn't end the putting back
	go func() {
		for s := range signals {
			switch s {
			case os.Interrupt:
				stopWork()
			case syscall.SIGTERM:
				w.Terminated()
				in.exit(1)
			}
		}
	}()
	computer, err := in.computer(w.Note)
	if err != nil {
		_, _ = io.WriteString(stderr, selfinstall.NoComputer(err, in.program))
		return 1
	}
	w.Computer = computer
	return w.Run(ctx)
}
