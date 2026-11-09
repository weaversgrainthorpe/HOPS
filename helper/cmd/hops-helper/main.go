// Command hops-helper is the HOPS helper: a small per-user service on
// 127.0.0.1 that runs the scripts in this computer's HOPS actions folder for
// the HOPS addresses its owner allowed.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/api"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/install"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/instance"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/prompt"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/runner"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/settings"
)

// version is set at build time with -ldflags "-X main.version=x.y.z".
var version = "dev"

// outputCap is how much output each run keeps (see runner.New).
const outputCap = 1 << 20

func main() { os.Exit(run(os.Args[1:])) }

// fail tells the person why the helper can't run: on standard error, and in
// a message box where there is no console (Windows).
func fail(format string, args ...any) int {
	msg := fmt.Sprintf(format, args...)
	fmt.Fprintln(os.Stderr, msg)
	prompt.Notify(msg)
	return 1
}

// newInstaller is install.New; tests replace it.
var newInstaller = install.New

func run(args []string) int {
	fs := flag.NewFlagSet("hops-helper", flag.ContinueOnError)
	showVersion := fs.Bool("version", false, "print the version and exit")
	showFolder := fs.Bool("default-folder", false, "print the default HOPS actions folder and exit (for the installer)")
	uninstall := fs.Bool("uninstall", false, "remove the HOPS helper from this account (the HOPS actions folder is kept)")
	dev := devFlags(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *uninstall || len(args) == 0 {
		in, err := newInstaller(version)
		if err != nil {
			return tellFail("The HOPS helper can't start: %v", err)
		}
		if *uninstall {
			return runUninstall(in)
		}
		if install.ShouldInstall(args, in.Self, in.Target) {
			return runInstall(in)
		}
	}
	if *showVersion {
		fmt.Println(version)
		return 0
	}
	if *showFolder {
		dir, err := settings.DefaultFolder()
		if err != nil {
			return fail("%v", err)
		}
		fmt.Println(dir)
		return 0
	}
	if err := dev.check(); err != nil {
		return fail("%v", err)
	}

	settingsPath, err := settings.DefaultPath()
	if err != nil {
		return fail("The HOPS helper can't start: %v", err)
	}
	lockPath := filepath.Join(filepath.Dir(settingsPath), "helper.lock")
	lock, err := instance.Acquire(lockPath)
	if errors.Is(err, instance.ErrRunning) {
		return fail("%v", instance.ErrRunning)
	}
	if err != nil {
		return fail("The HOPS helper can't start: %v", err)
	}
	defer lock.Release()

	if p, cleanup, err := dev.settingsPath(); err != nil {
		return fail("%v", err)
	} else if p != "" {
		settingsPath = p
		defer cleanup()
	}
	store, err := settings.Open(settingsPath)
	if err != nil {
		return fail("The HOPS helper can't start: %v", err)
	}
	if p := store.Problem(); p != "" {
		log.Print(p)
	}
	if err := dev.applyFolder(store); err != nil {
		return fail("%v", err)
	}
	if store.Folder() == "" {
		def, err := settings.DefaultFolder()
		if err == nil {
			err = store.SetFolder(def)
		}
		if err != nil {
			return fail("The HOPS helper can't start: %v", err)
		}
	}

	ln, err := api.Listen(api.DefaultPorts)
	if err != nil {
		return fail("The HOPS helper can't start: %v", err)
	}
	base := "http://" + ln.Addr().String()
	pages := prompt.NewPages(prompt.PageOpener)
	pages.SetBase(base)
	asker := dev.asker(prompt.New(pages))
	rn := runner.New(outputCap)

	srv := &http.Server{
		Handler: api.New(api.Config{
			Version: version, Account: account(), GOOS: runtime.GOOS, GOARCH: runtime.GOARCH,
			Store: store, Runner: rn, Asker: asker, Pages: pages, TimeScale: dev.timeScale(),
			Port: ln.Addr().(*net.TCPAddr).Port,
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	// The run file says which process this is, on which port, so an
	// upgrade or uninstall can stop it and the installer can check it.
	runPath := filepath.Join(filepath.Dir(lockPath), "helper.run")
	if err := instance.WriteInfo(runPath, instance.Info{PID: os.Getpid(), Port: ln.Addr().(*net.TCPAddr).Port, Version: version}); err != nil {
		ln.Close()
		return fail("The HOPS helper can't start: writing %s: %v", runPath, err)
	}
	defer os.Remove(runPath)
	log.Printf("HOPS helper %s on %s; settings %s; HOPS actions folder %s", version, base, settingsPath, store.Folder())
	dev.announce()

	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	select {
	case err := <-done:
		return fail("The HOPS helper stopped: %v", err)
	case s := <-sig:
		warnActive(rn, s)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		srv.Close() // streams still open: end them
	}
	return 0
}

// warnActive says which scripts are still running as the helper quits, and
// what happens to them. There is no window to ask in (no tray icon), and a
// quit by signal (log-out, systemctl stop) can't be refused.
func warnActive(rn *runner.Runner, s os.Signal) {
	var names []string
	for _, ri := range rn.Runs() {
		if ri.State == runner.StateRunning {
			names = append(names, ri.Action)
		}
	}
	if len(names) == 0 {
		log.Printf("HOPS helper quitting (%v)", s)
		return
	}
	fate := "they keep running on their own"
	if runtime.GOOS == "windows" {
		fate = "Windows ends them with the helper"
	}
	log.Printf("HOPS helper quitting (%v) with %d script(s) still running (%s): %s", s, len(names), fate, strings.Join(names, ", "))
}

// account is the user account this helper runs as, without a Windows
// domain or computer name.
func account() string {
	u, err := user.Current()
	if err != nil || u.Username == "" {
		return "unknown"
	}
	name := u.Username
	if i := strings.LastIndexByte(name, '\\'); i >= 0 {
		name = name[i+1:]
	}
	return name
}

// tellFail is fail for the installer: the message also goes to a
// notification (Linux) or message box (Windows), since a download may be
// run from a file manager with no terminal.
func tellFail(format string, args ...any) int {
	msg := fmt.Sprintf(format, args...)
	fmt.Fprintln(os.Stderr, msg)
	if err := prompt.Tell(msg); err != nil {
		fmt.Fprintf(os.Stderr, "(The desktop notification didn't show: %v)\n", err)
	}
	return 1
}

// tell says msg on the terminal and as a notification or message box.
func tell(msg string) {
	fmt.Println(msg)
	if err := prompt.Tell(msg); err != nil {
		fmt.Fprintf(os.Stderr, "(The desktop notification didn't show: %v)\n", err)
	}
}

// runInstall installs (or upgrades) this download for this account and
// starts it.
func runInstall(in *install.Installer) int {
	fmt.Printf("Installing the HOPS helper %s to %s\n", version, in.Target)
	if _, err := in.Install(); err != nil {
		return tellFail("The HOPS helper couldn't be installed: %v", err)
	}
	tell(install.InstalledText)
	return 0
}

func runUninstall(in *install.Installer) int {
	res, err := in.Uninstall()
	if err != nil {
		return tellFail("The HOPS helper couldn't be fully uninstalled: %v", err)
	}
	tell(install.UninstalledText + res.Folder)
	return 0
}
