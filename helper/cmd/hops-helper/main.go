// Command hops-helper is the HOPS helper. It is installed on a target
// computer as a start-at-boot service running as the account that installed
// it, keeps one outbound link to its HOPS, and runs the scripts in this
// computer's HOPS actions folder when a tile in HOPS asks. Nothing on this
// computer listens on the network.
//
//	hops-helper run [--settings FILE --state DIR]   the service itself (the install sets it up)
//	hops-helper install ...  install on this computer (from HOPS's install line)
//	hops-helper uninstall    remove it (the HOPS actions folder is kept)
//	hops-helper --version
//	hops-helper licences     print the licences of the software it is built from
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/install"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/instance"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/licences"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/link"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/logfile"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/runner"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/settings"
)

// version is set at build time with -ldflags "-X main.version=x.y.z".
var version = "dev"

// outputCap is how much output each run keeps (see runner.New).
const outputCap = 1 << 20

const usage = `Usage:
  hops-helper run           run the HOPS helper (its service does this)
  hops-helper install ...   install it on this computer as a service (use the command from HOPS: Settings › HOPS helpers › Add a computer)
  hops-helper uninstall     remove it from this computer (the HOPS actions folder is kept)
  hops-helper licences      print the licences of the software built into the HOPS helper
  hops-helper --version     print the version`

// notLinkedText: the service started, but no install has paired it.
const notLinkedText = "This HOPS helper isn't linked to a HOPS yet. Run the install command from HOPS on this computer " +
	"(Settings › HOPS helpers › Add a computer)."

// devInstallText: a development build never installs itself.
const devInstallText = "This is a development build of the HOPS helper, so it doesn't install itself. Use a release download, or run this build with its test flags."

func main() {
	// Every log line's time is UTC with a Z (logfile.Stamp), never this computer's own zone.
	log.SetFlags(0)
	log.SetOutput(logfile.Stamped(os.Stderr))
	os.Exit(run(os.Args[1:]))
}

// fileLog is the helper's own log, helper.log, once it is open.
var fileLog *log.Logger

// fail tells the person why the helper can't go on: on standard error and
// in helper.log (a service has no terminal).
func fail(format string, args ...any) int {
	msg := fmt.Sprintf(format, args...)
	fmt.Fprintln(os.Stderr, msg)
	if fileLog != nil {
		fileLog.Print(msg)
	}
	return 1
}

// stopContext ends when the helper is asked to quit; a test replaces it.
var stopContext = func() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

func run(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, usage)
		return 2
	}
	switch args[0] {
	case "--version", "-version", "version":
		fmt.Println(version)
		return 0
	case "licences":
		if _, err := io.WriteString(os.Stdout, licences.Text(version)); err != nil {
			return fail("Couldn't print all of the licences: %v", err)
		}
		return 0
	case "--default-folder", "-default-folder":
		dir, err := settings.DefaultFolder()
		if err != nil {
			return fail("%v", err)
		}
		fmt.Println(dir)
		return 0
	case "run":
		return serve(args[1:])
	case "install":
		if devBuild || version == "dev" {
			return fail("%s", devInstallText)
		}
		o, code := installOptions(args[1:])
		if code >= 0 {
			return code
		}
		res, err := install.Install(o, newSys())
		if res.Text != "" {
			fmt.Println(res.Text)
		}
		if err != nil {
			return fail("%v", err)
		}
		return 0
	case "uninstall":
		if len(args) > 1 {
			fmt.Fprintf(os.Stderr, "hops-helper uninstall: unexpected %q\n", args[1])
			return 2
		}
		res, err := install.Uninstall(newSys())
		if err != nil {
			return fail("%v", err)
		}
		fmt.Println(res.Text)
		return 0
	case install.AccountFolderCommand:
		// Internal: the install runs this as the account (not listed).
		return install.RunAccountFolder(args[1:], os.Stdout, os.Stderr)
	case "-h", "--help", "-help", "help":
		fmt.Println(usage)
		return 0
	}
	fmt.Fprintf(os.Stderr, "hops-helper: unknown command %q\n\n%s\n", args[0], usage)
	return 2
}

// newSys is the system the install works on; tests never reach it.
var newSys = install.OS

// installOptions reads the install line's options. code >= 0: stop with
// that exit code.
func installOptions(args []string) (install.Options, int) {
	fs := flag.NewFlagSet("hops-helper install", flag.ContinueOnError)
	o := install.Options{Version: version}
	fs.StringVar(&o.HOPS, "hops", "", "HOPS's address for helpers")
	fs.StringVar(&o.Code, "code", "", "the one-time pairing code from HOPS")
	fs.StringVar(&o.Folder, "folder", "", "the HOPS actions folder (a full path; default: the one in use, else ~/HOPS actions or Documents\\HOPS actions)")
	fs.StringVar(&o.DefaultFolder, "default-folder", "", "the HOPS actions folder to use only if this computer has none yet and --folder isn't given (install.ps1 passes your Documents\\HOPS actions)")
	fs.BoolVar(&o.AsRoot, "as-root", false, "Linux and macOS: run scripts as root when there is no sudo user")
	fs.StringVar(&o.Account, "account", "", "Windows: the account scripts run as (the install command passes the signed-in one)")
	if err := fs.Parse(args); err != nil {
		return o, 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "hops-helper install: unexpected %q\n", fs.Arg(0))
		return o, 2
	}
	return o, -1
}

// serve is "hops-helper run": the service. It keeps the link to HOPS until
// it is told to quit, or HOPS says this helper was removed.
func serve(args []string) int {
	fs := flag.NewFlagSet("hops-helper run", flag.ContinueOnError)
	dev := devFlags(fs)
	settingsFlag := fs.String("settings", "", "the settings file (the service passes the one the install made)")
	stateFlag := fs.String("state", "", "the folder for the helper's log and lock (default: the settings file's folder)")
	stderrFlag := fs.String("stderr", "", "the file the service manager gives the helper as standard error (macOS; the helper keeps it small)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "hops-helper run: unexpected %q\n", fs.Arg(0))
		return 2
	}
	if err := dev.check(); err != nil {
		return fail("%v", err)
	}
	// macOS: the helper leads its session, so the scripts it starts carry
	// its session id even after it is gone (see runner.Sweep).
	procs := runner.SystemProcs()
	if procs != nil {
		runner.LeadSession()
	}

	// The service names its settings file, so it never depends on the
	// account's HOME or profile folders being set up for it.
	settingsPath := *settingsFlag
	if settingsPath == "" {
		p, err := settings.DefaultPath()
		if err != nil {
			return fail("The HOPS helper can't start: %v", err)
		}
		settingsPath = p
	}
	devDir := ""
	if dir, cleanup, err := dev.configDir(); err != nil {
		return fail("%v", err)
	} else if dir != "" {
		settingsPath = filepath.Join(dir, "settings.json")
		devDir = dir
		defer cleanup()
	}
	// The helper always writes its own log (a service has no terminal).
	// Only the copy holding the lock may rotate it; a refused copy adds a
	// line.
	// The service's settings are the administrator's and only read here;
	// what the helper writes (log, lock) goes in its state folder.
	stateDir := *stateFlag
	if stateDir == "" || devDir != "" {
		stateDir = filepath.Dir(settingsPath)
	}
	logPath := filepath.Join(stateDir, "helper.log")
	lockPath := filepath.Join(stateDir, "helper.lock")
	lock, err := instance.Acquire(lockPath)
	if err != nil {
		msg := fmt.Sprintf("The HOPS helper can't start: %v", err)
		if errors.Is(err, instance.ErrRunning) {
			msg = instance.ErrRunning.Error()
		}
		if lerr := logfile.AppendLine(logPath, msg); lerr != nil {
			fmt.Fprintf(os.Stderr, "The HOPS helper can't write its log %s: %v\n", logPath, lerr)
		}
		return fail("%s", msg)
	}
	defer lock.Release()
	// Under launchd, standard error is the file the service names with
	// --stderr (in a folder only root may change): it keeps what is said
	// before helper.log opens, and a crash's trace. It gets no copy of
	// helper.log, and is emptied at a start once it is over its cap, so it
	// stays small.
	ownStderr := serviceStderr(*stderrFlag)
	if lf, err := logfile.Open(logPath, logfile.MaxSize); err != nil {
		fmt.Fprintf(os.Stderr, "The HOPS helper can't write its log %s: %v\n", logPath, err)
	} else {
		defer lf.Close()
		// Every line's time is UTC with a Z (logfile.Stamp), never this computer's own zone.
		fileLog = log.New(logfile.Stamped(lf), "", 0)
		if ownStderr {
			log.SetOutput(logfile.Stamped(lf))
		} else {
			log.SetOutput(logfile.Stamped(logfile.Tee(lf, os.Stderr)))
		}
		log.SetFlags(0)
		defer func() { fileLog = nil; log.SetOutput(logfile.Stamped(os.Stderr)) }()
	}

	// macOS: what a helper killed outright left running is stopped first,
	// before anything else can stop this start (settings, pairing). Only
	// the copy holding the lock gets here, so it never stops a live
	// helper's scripts.
	var ledger *runner.Ledger
	if procs != nil {
		l, err := runner.OpenLedger(filepath.Join(stateDir, runner.LedgerFile))
		if err != nil {
			log.Print(err)
		}
		if l == nil {
			return fail("The HOPS helper can't start: it can't keep a record of the scripts it runs.")
		}
		if text := runner.Sweep(l, procs, nil, time.Sleep).Text(); text != "" {
			log.Printf("Checked the scripts the last HOPS helper recorded: %s.", text)
		}
		ledger = l
	}

	store, err := settings.Open(settingsPath)
	if err != nil {
		return fail("The HOPS helper can't start: %v", err)
	}
	if p := store.Problem(); p != "" {
		log.Print(p)
	}
	hello := link.Hello{Version: version, OS: runtime.GOOS, Arch: runtime.GOARCH, Account: account()}
	ctx, stop := stopContext()
	defer stop()
	if err := dev.link(ctx, store, hello); err != nil {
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
	if !store.Linked() {
		return fail("%s", notLinkedText)
	}

	s := store.Get()
	rn := runner.New(outputCap)
	rn.LogPath = logPath
	if ledger != nil {
		rn.UseLedger(ledger, procs)
	}
	c := &link.Client{
		HOPS: s.HOPS, HelperID: s.HelperID, Secret: s.Secret,
		Runner: rn, Folder: store.Folder, Hello: hello, TimeScale: dev.timeScale(),
	}
	log.Printf("HOPS helper %s, running as %s; HOPS %s; settings %s; HOPS actions folder %s",
		version, hello.Account, s.HOPS, settingsPath, store.Folder())
	dev.announce()

	err = c.Run(ctx)
	if stopsScripts {
		// On macOS nothing else ends the scripts (each has its own process
		// group, and launchd ends only the helper's).
		stopAll(rn)
	}
	if errors.Is(err, link.ErrRemoved) {
		// Logged by the link. Exit 0: a service manager restarting it
		// would only be refused again until it is re-installed.
		fmt.Fprintln(os.Stderr, err)
		return 0
	}
	if ctx.Err() == nil && err != nil {
		return fail("The HOPS helper stopped: %v", err)
	}
	if !stopsScripts {
		warnActive(rn)
	}
	return 0
}

// stderrCap is the size over which a start empties the service's stderr
// file.
const stderrCap = 256 << 10

// serviceStderr reports whether standard error is the file path (launchd's
// StandardErrorPath), and empties it first, through standard error itself,
// if it has grown past stderrCap. path "" (not under launchd): false.
func serviceStderr(path string) bool {
	if path == "" {
		return false
	}
	es, err := os.Stderr.Stat()
	if err != nil {
		return false
	}
	fs, err := os.Stat(path)
	if err != nil || !os.SameFile(es, fs) {
		return false
	}
	if es.Size() > stderrCap {
		os.Stderr.Truncate(0)
		os.Stderr.Seek(0, io.SeekStart)
		fmt.Fprintf(os.Stderr, "%s: emptied at %d KB\n", logfile.Stamp(time.Now()), es.Size()>>10)
	}
	return true
}

// stopsScripts: the helper itself stops the scripts still running as it
// quits (macOS). On Linux systemd ends them with the service (its control
// group), and on Windows the job does.
var stopsScripts = runtime.GOOS == "darwin"

// stopAllWait is how long stopAll waits for the scripts to end: SIGTERM,
// SIGKILL after 3 s, and time for their output to close. launchd's
// ExitTimeOut (20 s) is longer.
const stopAllWait = 10 * time.Second

// stopAll stops every script still running as the helper quits, and logs
// which, and any it couldn't.
func stopAll(rn *runner.Runner) {
	stopped, left := rn.StopAll(stopAllWait)
	switch {
	case len(left) > 0:
		log.Printf("HOPS helper quitting; it stopped %d script(s) (%s), but these still run: %s",
			len(stopped), strings.Join(stopped, ", "), strings.Join(left, ", "))
	case len(stopped) > 0:
		log.Printf("HOPS helper quitting; it stopped the %d script(s) still running: %s", len(stopped), strings.Join(stopped, ", "))
	default:
		log.Print("HOPS helper quitting")
	}
}

// warnActive says which scripts are still running as the helper quits, and
// what happens to them.
func warnActive(rn *runner.Runner) {
	var names []string
	for _, ri := range rn.Runs() {
		if ri.State == runner.StateRunning {
			names = append(names, ri.Action)
		}
	}
	if len(names) == 0 {
		log.Print("HOPS helper quitting")
		return
	}
	fate := "they keep running on their own"
	if runtime.GOOS == "windows" {
		fate = "Windows ends them with the helper"
	}
	log.Printf("HOPS helper quitting with %d script(s) still running (%s): %s", len(names), fate, strings.Join(names, ", "))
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
