package main

import (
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

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/selfinstall"
	"github.com/weaversgrainthorpe/HOPS/internal/version"
)

// installer is what `hops install` needs of this computer. The tests make their own.
type installer struct {
	computer func(note func(string)) (selfinstall.Sys, error)
	search   hopsfind.Search // Exe is this program
	layout   selfinstall.Layout
	program  string   // where this program is, to be typed
	before   []string // the options that were typed before the command
	terminal func() (selfinstall.Terminal, error)
	signals  func(...os.Signal) <-chan os.Signal
	address  func() string // this computer's own, on its network
	prepare  func()        // for what holds in the whole program
	quiet    func()        // no log on the screen
}

func thisInstaller() installer {
	layout := selfinstall.Layout{On: selfinstall.ThisSystem()}
	in := installer{
		computer: func(note func(string)) (selfinstall.Sys, error) { return selfinstall.OS(layout, note) },
		layout:   layout,
		search:   hopsfind.Default(), program: "hops",
		terminal: selfinstall.OpenTerminal, signals: catch, address: selfinstall.OwnAddress,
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

func catch(which ...os.Signal) <-chan os.Signal {
	c := make(chan os.Signal, 8)
	signal.Notify(c, which...) // until this program ends
	return c
}

func installUsage(on selfinstall.System) string {
	unseen := ""
	if on == selfinstall.Windows {
		unseen = `
From Task Scheduler, or another program that starts it without a window you can see, add --yes (with install.ps1: -Yes):
otherwise it waits for an answer that nobody can give.`
	}
	return `Usage:
  hops install [options]

This installs HOPS on ` + on.Computer() + `, or upgrades the HOPS that is here. It shows what it found and what it will do,
and changes nothing until you answer yes. Without a terminal there is nobody to ask: it then goes ahead with a new install, and
with an upgrade in the standard place, but it moves a HOPS from another place only with --yes.` + unseen + `

Options:
  --yes              don't ask, go ahead. What it isn't sure about is still not done
  --from <folder>    the data folder of the HOPS to upgrade: the one with the file hops.db in it
  --host <address>   have HOPS answer on this address only. Without it, the new HOPS keeps the --host that yours
                     is started with. If there is none, it is as Settings in HOPS says
  --port <number>    go ahead only if this is the port that HOPS answers on
  --version <version>, --url <address>
                     where this program came from, for the lines to type that it shows. ` + on.Script() + ` fills them in
  --help             show this, and do nothing
`
}

// installOptions reads what was typed after `hops install`. An error is for the admin.
func installOptions(on selfinstall.System, args []string) (o selfinstall.Options, help bool, err error) {
	wants := map[string]string{"from": "a folder", "host": "an address", "port": "a number from 1 to 65535", "version": "a version", "url": "an address"}
	for len(args) > 0 {
		typed := args[0]
		args = args[1:]
		if !strings.HasPrefix(typed, "-") {
			return o, false, errors.New(textf("%s isn't an option.", hopsfind.Quoted(typed)))
		}
		option, value, given := strings.Cut(typed, "=")
		name := strings.TrimPrefix(strings.TrimPrefix(option, "-"), "-")
		what, takesValue := wants[name]
		switch {
		case name == "help" || name == "h":
			return o, true, nil
		case name == "yes" && given:
			return o, false, errors.New(textf(`"%s" is typed by itself, without %s.`, option, hopsfind.Quoted("="+value)))
		case name == "yes":
			o.Yes = true
			continue
		case !takesValue:
			return o, false, errors.New(textf("There is no option %s.", hopsfind.Quoted(option)))
		case !given && len(args) > 0 && !strings.HasPrefix(args[0], "-"):
			value, args = args[0], args[1:]
		}
		if value == "" {
			return o, false, errors.New(textf(`"%s" needs %s after it.`, option, what))
		}
		switch name {
		case "from":
			if o.From, err = filepath.Abs(value); err != nil {
				return o, false, errors.New(textf("Couldn't tell which folder %s is: %s. Type its whole path, %s.", hopsfind.Quoted(value), hopsfind.ErrReason(err), on.WholePath()))
			}
		case "port":
			if o.Port, err = strconv.Atoi(value); err != nil || o.Port < 1 || o.Port > 65535 {
				return o, false, errors.New(textf(`"%s" needs %s after it, not %s.`, option, what, hopsfind.Quoted(value)))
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
	o, help, err := installOptions(in.layout.On, args)
	if help {
		_, _ = io.WriteString(stdout, installUsage(in.layout.On))
		return 0
	}
	if err == nil && len(in.before) > 0 {
		err = errors.New(textf(`Options go after the word install, and "--%s" was typed before it.`, in.before[0]))
	}
	if err != nil {
		hopsfind.Say(stderr, "%s Nothing was changed.\n\n", err)
		_, _ = io.WriteString(stderr, installUsage(in.layout.On))
		return 2
	}
	in.quiet() // first of all. What goes wrong is on the screen in plain words, and the installer's log has the rest
	in.prepare()
	stdout = selfinstall.Output(stdout)
	terminal, err := in.terminal()
	if err != nil {
		_, _ = io.WriteString(stdout, selfinstall.NoTerminal(err)) // and goes on as without one
	}
	out := stdout
	if terminal != nil {
		out = terminal
	}
	c := &selfinstall.Command{Search: in.search, Layout: in.layout, Options: o, Version: version.String(), Address: in.address(), Terminal: terminal, Out: stdout,
		Signals: in.signals(selfinstall.Watched()...)}
	if c.Sys, err = in.computer(c.Note); err != nil {
		_, _ = io.WriteString(out, selfinstall.NoComputer(err))
		return 1
	}
	c.Line = in.layout.On.Typed(in.program, append([]string{selfinstall.InstallCommand}, args...)...)
	return c.Run()
}
