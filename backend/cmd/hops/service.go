package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/logbuf"
)

// HOPS as a Windows service: what it tells Windows's service manager and when, how a stop reaches HOPS, and its log
// file. Everything here is plain Go, so it is tested on every system; the calls to Windows itself are in
// service_windows.go. Started any other way (in a window, by systemd, by launchd, in Docker, by NSSM), service is nil
// and nothing here changes what HOPS does.

const (
	// serviceName is the service's name inside Windows (the Services window shows "HOPS server").
	serviceName = "HOPSServer"
	// serviceLogPath is the service's log file: a service has no window for its lines. Its folder is made by
	// `hops install`, with its rights; HOPS never makes it, so the log is never left open to every account.
	serviceLogPath   = serviceLogFolder + `\hops.log`
	serviceLogFolder = `C:\ProgramData\HOPS logs`
	// serviceLogMax is how large the log file gets before it is put aside as hops.log.1 and begins again.
	serviceLogMax = 5 << 20
	// restartExitCode has whatever runs HOPS start it again: 75 = EX_TEMPFAIL, "transient failure, please retry".
	restartExitCode = 75
	// While HOPS gets ready or stops, the service manager hears every serviceStep that it is still at it; it takes
	// serviceHint of silence for a hang.
	serviceStep = 10 * time.Second
	serviceHint = 30 * time.Second
)

// serviceState is what the service manager is told HOPS is doing.
type serviceState int

const (
	serviceStarting serviceState = iota // getting ready: nothing answers yet
	serviceRunning                      // HOPS listens (its own pages, or the page shown while it updates or can't start)
	serviceStopping                     // asked to stop, and still saving
)

// serviceEvent is what can change that, or has to be answered.
type serviceEvent int

const (
	hopsListens serviceEvent = iota
	timePassed               // serviceStep went by
	stopAsked                // Stop in the Services window, or Windows shutting down
	stateAsked               // the service manager asks how it is
)

// serviceReport is one report to the service manager. Step grows with each one while HOPS gets ready or stops: that is
// how the service manager knows it isn't stuck, however long it takes.
type serviceReport struct {
	State serviceState
	Step  uint32
}

// after is the report once e has happened.
func (r serviceReport) after(e serviceEvent) serviceReport {
	switch {
	case e == stopAsked && r.State != serviceStopping:
		return serviceReport{State: serviceStopping, Step: 1}
	case e == hopsListens && r.State == serviceStarting:
		return serviceReport{State: serviceRunning}
	case e == timePassed && r.State != serviceRunning:
		r.Step++
	}
	return r
}

// serviceExitCode is what the service ends with: 75 for a restart HOPS asked for itself (after a restore, or Restart
// HOPS), which the service's recovery settings answer by starting it again. A stop someone asked for is always 0, even
// in the middle of such a restart, so HOPS stays stopped.
func serviceExitCode(restart, stopped bool) uint32 {
	if restart && !stopped {
		return restartExitCode
	}
	return 0
}

// serviceLink joins HOPS (run) and the service around it.
type serviceLink struct {
	stop    chan os.Signal // the service manager's stop, where Ctrl+C arrives when HOPS runs in a window
	listens chan struct{}  // HOPS listens
}

// service is nil unless HOPS runs as a Windows service.
var service *serviceLink

func newServiceLink() *serviceLink {
	return &serviceLink{stop: make(chan os.Signal, 1), listens: make(chan struct{}, 1)}
}

// serviceStop is the service manager's stop, as the signal HOPS's log names.
type serviceStop struct{}

func (serviceStop) Signal()        {}
func (serviceStop) String() string { return "stop from Windows's service manager" }

// askToStop has HOPS stop as Ctrl+C does.
func (l *serviceLink) askToStop() {
	select {
	case l.stop <- serviceStop{}:
	default: // asked already
	}
}

// serviceListens tells the service that HOPS answers browsers, or waits only to be stopped.
func serviceListens() {
	if service == nil {
		return
	}
	select {
	case service.listens <- struct{}{}:
	default: // told already
	}
}

// stopRequests is where HOPS hears that it must stop: Ctrl+C or SIGTERM, or as a Windows service the service manager
// alone. A service doesn't listen to signals, as Windows also sends one when somebody signs out of the computer.
func stopRequests() <-chan os.Signal {
	if service != nil {
		return service.stop
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	return stop
}

// stopContext is the same as a context, done when HOPS must stop.
func stopContext() (context.Context, context.CancelFunc) {
	if service == nil {
		return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	}
	ctx, cancel := context.WithCancel(context.Background())
	stop := service.stop
	go func() {
		select {
		case <-stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

// superviseService runs HOPS (run) as the service and tells the service manager how it is, until HOPS has ended; the
// answer is the service's exit code. It sets no limit of its own: a stop takes as long as HOPS takes to save.
func superviseService(run func() bool, link *serviceLink, events <-chan serviceEvent, tick <-chan time.Time, tell func(serviceReport)) uint32 {
	ended := make(chan bool, 1)
	go func() { ended <- run() }()
	r, stopped := serviceReport{State: serviceStarting, Step: 1}, false
	tell(r)
	for {
		var e serviceEvent
		select {
		case restart := <-ended:
			return serviceExitCode(restart, stopped)
		case <-link.listens:
			e = hopsListens
		case <-tick:
			e = timePassed
		case e = <-events:
		}
		if e == stopAsked {
			stopped = true
			link.askToStop()
		}
		next := r.after(e)
		if next != r || e == stateAsked {
			tell(next)
		}
		r = next
	}
}

// ---- the log file ----

// serviceLog is the service's log file, kept small: at most hops.log and one hops.log.1, about serviceLogMax each. Only
// the logger writes to it, one line at a time.
type serviceLog struct {
	path string
	f    *os.File
	size int64
	max  int64 // put aside once a line would pass this
}

// openServiceLog opens the log file at path to go on after what it holds.
func openServiceLog(path string) (*serviceLog, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) // #nosec G304 -- serviceLogPath, fixed (a test's own folder)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close() // nothing written to it
		return nil, err
	}
	return &serviceLog{path: path, f: f, size: st.Size(), max: serviceLogMax}, nil
}

func (l *serviceLog) Write(p []byte) (int, error) {
	if l.size+int64(len(p)) > l.max {
		if err := l.putAside(); err != nil {
			// Nothing is lost: the file goes on, and the next try is a full serviceLogMax later. Logged on the side, as
			// this is inside the logger.
			l.max = l.size + serviceLogMax
			go slog.Warn("couldn't put HOPS's full log file aside, so it goes on growing; HOPS tries again when it has grown as much again",
				"component", "service", "path", l.path, "error", err)
		} else {
			l.size, l.max = 0, serviceLogMax
		}
	}
	n, err := l.f.Write(p)
	l.size += int64(n)
	return n, err
}

// putAside copies the log file to hops.log.1, over the one before, and empties it. Not a rename: Windows refuses one
// while the file is open, and it is also open as standard error and for a crash.
func (l *serviceLog) putAside() error {
	from, err := os.Open(l.path) // #nosec G304 -- as openServiceLog
	if err != nil {
		return err
	}
	defer func() { _ = from.Close() }()                                            // only read
	to, err := os.OpenFile(l.path+".1", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600) // #nosec G304 -- as openServiceLog
	if err != nil {
		return err
	}
	_, err = io.Copy(to, from)
	if cerr := to.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Truncate(l.path, 0)
}

// startServiceLog sends this start's log lines, what HOPS prints to standard error, and a crash, to the log file at
// path. When it can't be opened, HOPS runs without it, and its own log (Settings › Logs) says so; the caller tells
// Windows too.
func startServiceLog(path string) error {
	l, err := openServiceLog(path)
	if err != nil {
		setLogLevel("info")
		slog.Error("couldn't open HOPS's log file, so this start's log is kept only in HOPS itself, on Settings › Logs, until HOPS stops",
			"component", "service", "path", path, "error", err)
		return err
	}
	os.Stderr = l.f
	logbuf.Install(l, slog.LevelInfo) // before run's own setLogLevel, which from here on only sets the level
	if err := debug.SetCrashOutput(l.f, debug.CrashOptions{}); err != nil {
		slog.Warn("if HOPS crashes, the reason won't be in its log file", "component", "service", "path", path, "error", err)
	}
	return nil
}

// logFileProblem is the event an admin finds in Windows's Event Viewer when the log file can't be opened.
func logFileProblem(err error) string {
	return fmt.Sprintf("HOPS couldn't open its log file, %s. HOPS runs as usual, but nothing is written to that file "+
		"until HOPS is started again and can open it. Until then, read HOPS's log in HOPS itself, on Settings › Logs.\r\n\r\n"+
		"To have the file back: check that the folder %s is there, and that the account NT SERVICE\\%s may change files "+
		"in it (right-click the folder, then Properties › Security). Then right-click the Start button, choose Terminal "+
		"(Admin) or Windows PowerShell (Admin), and type: Restart-Service %s\r\n\r\nDetails: %v",
		serviceLogPath, serviceLogFolder, serviceName, serviceName, err)
}
