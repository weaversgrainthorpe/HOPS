package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/logbuf"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// HOPS as a Windows service: everything but the calls to Windows itself (service_windows.go) runs here too.

func TestWhatTheServiceReports(t *testing.T) {
	for _, c := range []struct {
		name string
		from serviceReport
		on   serviceEvent
		want serviceReport
	}{
		{"still getting ready", serviceReport{serviceStarting, 1}, timePassed, serviceReport{serviceStarting, 2}},
		{"HOPS listens", serviceReport{serviceStarting, 4}, hopsListens, serviceReport{serviceRunning, 0}},
		{"running, time passes", serviceReport{serviceRunning, 0}, timePassed, serviceReport{serviceRunning, 0}},
		{"HOPS's own server after the updating page", serviceReport{serviceRunning, 0}, hopsListens, serviceReport{serviceRunning, 0}},
		{"asked to stop", serviceReport{serviceRunning, 0}, stopAsked, serviceReport{serviceStopping, 1}},
		{"asked to stop while getting ready", serviceReport{serviceStarting, 3}, stopAsked, serviceReport{serviceStopping, 1}},
		{"still saving", serviceReport{serviceStopping, 1}, timePassed, serviceReport{serviceStopping, 2}},
		{"asked to stop twice", serviceReport{serviceStopping, 5}, stopAsked, serviceReport{serviceStopping, 5}},
		{"listens only after it was asked to stop", serviceReport{serviceStopping, 2}, hopsListens, serviceReport{serviceStopping, 2}},
		{"asked how it is", serviceReport{serviceStopping, 2}, stateAsked, serviceReport{serviceStopping, 2}},
	} {
		if got := c.from.after(c.on); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// 75 has the service manager start HOPS again (its recovery settings); a stop someone asked for never does.
func TestTheServicesExitCode(t *testing.T) {
	for _, c := range []struct {
		restart, stopped bool
		want             uint32
	}{{true, false, 75}, {false, true, 0}, {true, true, 0}, {false, false, 0}} {
		if got := serviceExitCode(c.restart, c.stopped); got != c.want {
			t.Errorf("restart %v, asked to stop %v: %d, want %d", c.restart, c.stopped, got, c.want)
		}
	}
}

// asService makes this test process's HOPS a service (service nil again afterwards).
func asService(t *testing.T) *serviceLink {
	t.Helper()
	service = newServiceLink()
	t.Cleanup(func() { service = nil })
	return service
}

// The whole life of the service over a stand-in for HOPS: "running" only once it listens, "stopping" for as long as it
// takes to save, and no end before it has.
func TestTheServiceStopsOnlyWhenHOPSHasSaved(t *testing.T) {
	link := asService(t)
	events, tick, told := make(chan serviceEvent), make(chan time.Time), make(chan serviceReport)
	listen, saved, code := make(chan struct{}), make(chan struct{}), make(chan uint32, 1)
	hops := func() bool {
		<-listen
		serviceListens()
		<-stopRequests()
		<-saved
		return false
	}
	go func() { code <- superviseService(hops, link, events, tick, func(r serviceReport) { told <- r }) }()

	expect := func(what string, want serviceReport) {
		t.Helper()
		select {
		case got := <-told:
			if got != want {
				t.Fatalf("%s: told %+v, want %+v", what, got, want)
			}
		case c := <-code:
			t.Fatalf("%s: the service ended with %d", what, c)
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: nothing was told", what)
		}
	}
	expect("the start", serviceReport{serviceStarting, 1})
	tick <- time.Time{}
	expect("getting ready", serviceReport{serviceStarting, 2})
	close(listen)
	expect("HOPS listens", serviceReport{serviceRunning, 0})
	tick <- time.Time{} // nothing new to tell
	events <- stateAsked
	expect("asked how it is", serviceReport{serviceRunning, 0})
	events <- stopAsked
	expect("asked to stop", serviceReport{serviceStopping, 1})
	for step := uint32(2); step < 20; step++ { // far longer than Windows's 30 seconds
		tick <- time.Time{}
		expect("still saving", serviceReport{serviceStopping, step})
	}
	close(saved)
	if c := <-code; c != 0 {
		t.Errorf("a stop that was asked for ended with %d, want 0", c)
	}
}

func TestARestartOfTheServiceEndsWith75(t *testing.T) {
	link := asService(t)
	code := superviseService(func() bool { return true }, link, nil, nil, func(serviceReport) {})
	if code != 75 {
		t.Errorf("a restart HOPS asked for ended the service with %d, want 75", code)
	}
}

// The page shown while HOPS updates its data counts as listening: an update can take far longer than Windows waits for a
// service that is only starting, and can't be asked to stop.
func TestTheServiceRunsWhileTheUpdatingPageIsUp(t *testing.T) {
	link := asService(t)
	dir := t.TempDir()
	if err := safemode.RememberAddr(dir, freePort(t), settings.ListenLocal); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stopUpdatingPage)
	showUpdatingPage(&config.Config{DataDir: dir}, "a made-up step")
	select {
	case <-link.listens:
	default:
		t.Error("the service wasn't told that the page is up")
	}
}

// On the "HOPS can't start safely" page, and when even that page has no address to listen on, HOPS waits to be stopped:
// the service runs, and the service manager's Stop ends it.
func TestTheServiceStopsOnTheCantStartPage(t *testing.T) {
	for _, taken := range []bool{false, true} {
		t.Run(fmt.Sprintf("address taken %v", taken), func(t *testing.T) {
			link := asService(t)
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			dir := t.TempDir()
			if err := safemode.RememberAddr(dir, ln.Addr().(*net.TCPAddr).Port, settings.ListenLocal); err != nil {
				t.Fatal(err)
			}
			if !taken {
				_ = ln.Close()
			}
			ended := make(chan struct{})
			go func() {
				runSafeMode(&config.Config{DataDir: dir, BindHost: "127.0.0.1"}, &safemode.UnsafeStartError{Msg: "a made-up reason"})
				close(ended)
			}()
			select {
			case <-link.listens:
			case <-time.After(10 * time.Second):
				t.Fatal("the service was never told that it runs")
			}
			link.askToStop()
			select {
			case <-ended:
			case <-time.After(10 * time.Second):
				t.Fatal("HOPS didn't stop")
			}
		})
	}
}

// ---- the log file ----

func openTestLog(t *testing.T, path string) *serviceLog {
	t.Helper()
	l, err := openServiceLog(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.f.Close() })
	return l
}

func fileText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestTheServicesLogGoesOnAfterARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hops.log")
	for _, line := range []string{"first start\n", "second start\n"} {
		if _, err := openTestLog(t, path).Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	if got := fileText(t, path); got != "first start\nsecond start\n" {
		t.Errorf("the log holds %q", got)
	}
}

// Over its limit the file is kept once as hops.log.1 (the one before that goes) and begins again: at a start and while
// HOPS runs alike, so months of running stay at about 10 MB.
func TestTheServicesLogStaysSmall(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hops.log")
	if err := os.WriteFile(path, bytes.Repeat([]byte("a"), serviceLogMax), 0o600); err != nil {
		t.Fatal(err)
	}
	l := openTestLog(t, path)
	if _, err := l.Write([]byte("b\n")); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, path); got != "b\n" {
		t.Errorf("the log holds %d bytes, want the new line alone", len(got))
	}
	if got := fileText(t, path+".1"); len(got) != serviceLogMax || got[0] != 'a' {
		t.Errorf("hops.log.1 holds %d bytes, want the old log", len(got))
	}
	// Running on: the next time replaces hops.log.1.
	if _, err := l.Write(bytes.Repeat([]byte("c"), serviceLogMax-2)); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Write([]byte("d\n")); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, path); got != "d\n" {
		t.Errorf("the log holds %d bytes, want the new line alone", len(got))
	}
	if got := fileText(t, path+".1"); len(got) != serviceLogMax || !strings.HasPrefix(got, "b\nccc") {
		t.Errorf("hops.log.1 holds %d bytes, want the log before", len(got))
	}
}

// An old log that can't be put aside loses nothing: HOPS goes on in the same file, and tries again 5 MB later.
func TestAnOldLogThatCantBePutAsideIsKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hops.log")
	if err := os.WriteFile(path, bytes.Repeat([]byte("a"), serviceLogMax), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path+".1", 0o700); err != nil { // in the way
		t.Fatal(err)
	}
	l := openTestLog(t, path)
	if _, err := l.Write([]byte("b\n")); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, path); len(got) != serviceLogMax+2 || !strings.HasSuffix(got, "ab\n") {
		t.Errorf("the log holds %d bytes, want the old lines and the new one", len(got))
	}
	if l.max != 2*serviceLogMax {
		t.Errorf("the next try is at %d bytes, want %d", l.max, 2*serviceLogMax)
	}
}

// What an admin reads in Event Viewer when the log file can't be opened: what is wrong, that HOPS runs, where its log is
// meanwhile, and what to do.
func TestTheEventForALogFileThatCantBeOpened(t *testing.T) {
	got := logFileProblem(errors.New("Access is denied."))
	for _, want := range []string{serviceLogPath, "HOPS runs as usual", "Settings › Logs", "Restart-Service " + serviceName,
		`NT SERVICE\` + serviceName, "Access is denied.",
		"Then " + winOpen + ", and type: Restart-Service " + serviceName + "\r\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("the event doesn't say %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "(Admin)") { // names that differ between versions of Windows
		t.Errorf("another way to open PowerShell:\n%s", got)
	}
}

// ---- HOPS itself, run as the service would run it ----

const serviceChildEnv = "HOPS_TEST_SERVICE_CHILD"

// TestServiceChild is not a test of its own: it is the process the tests below start.
func TestServiceChild(t *testing.T) {
	mode, dir, _ := strings.Cut(os.Getenv(serviceChildEnv), " ")
	if mode == "" {
		return // the tests below start it with a mode
	}
	if err := startServiceLog(filepath.Join(dir, "logs", "hops.log")); err != nil {
		for _, r := range logbuf.Shared().Snapshot().Records {
			fmt.Printf("in HOPS's log: %s %s\n", r.Level, r.Message)
		}
		os.Exit(3)
	}
	if mode == "crash" {
		slog.Info("a line of HOPS's log")
		fmt.Fprintln(os.Stderr, "a line to standard error")
		go func() { panic("a made-up crash") }()
		select {}
	}
	flag.CommandLine = flag.NewFlagSet("hops", flag.ExitOnError)
	os.Args = []string{"hops", "--data", filepath.Join(dir, "data"), "--host", "127.0.0.1"}
	service = newServiceLink()
	events := make(chan serviceEvent)
	go func() {
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
		events <- stopAsked
	}()
	code := superviseService(run, service, events, nil, func(r serviceReport) { fmt.Printf("told %d\n", r.State) })
	fmt.Printf("ended %d\n", code)
	os.Exit(0)
}

func serviceChild(t *testing.T, mode, dir string) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestServiceChild$")
	cmd.Env = append(os.Environ(), serviceChildEnv+"="+mode+" "+dir)
	return cmd
}

// serviceFolder is a made-up computer: a logs folder, and a data folder whose port is set.
func serviceFolder(t *testing.T, port int) string {
	t.Helper()
	dir := t.TempDir()
	for _, sub := range []string{"logs", "data"} {
		if err := os.Mkdir(filepath.Join(dir, sub), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	db, err := sqlitefile.Open(store.LiveDBPath(filepath.Join(dir, "data")))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO app_settings(key, value) VALUES('server.port', ?)`, strconv.Itoa(port)); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestHOPSAsAServiceStartsServesAndStops(t *testing.T) {
	port := freePort(t)
	dir := serviceFolder(t, port)
	cmd := serviceChild(t, "serve", dir)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(out)
	var got []string
	for lines.Scan() {
		got = append(got, lines.Text())
		if lines.Text() == fmt.Sprintf("told %d", serviceRunning) {
			resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/api/health", port))
			if err != nil {
				t.Errorf("told running, but HOPS doesn't answer: %v", err)
			} else {
				_ = resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					t.Errorf("told running, but /api/health answers %d", resp.StatusCode)
				}
			}
			if _, err := io.WriteString(in, "stop\n"); err != nil {
				t.Fatal(err)
			}
		}
	}
	log := fileText(t, filepath.Join(dir, "logs", "hops.log"))
	if err := cmd.Wait(); err != nil {
		t.Fatalf("%v\n%s", err, log)
	}
	want := []string{fmt.Sprintf("told %d", serviceStarting), fmt.Sprintf("told %d", serviceRunning),
		fmt.Sprintf("told %d", serviceStopping), "ended 0"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("told %q, want %q", got, want)
	}
	for _, line := range []string{"server starting", "received shutdown signal", "server shut down cleanly"} {
		if !strings.Contains(log, line) {
			t.Errorf("the log file doesn't say %q:\n%s", line, log)
		}
	}
}

func TestAServiceThatCantListenEndsWithTheReasonInItsLog(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	dir := serviceFolder(t, port)
	out, err := serviceChild(t, "serve", dir).Output()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Errorf("ended with %v, want exit code 1", err)
	}
	if strings.Contains(string(out), fmt.Sprintf("told %d", serviceRunning)) {
		t.Errorf("told running with nothing listening: %s", out)
	}
	if log := fileText(t, filepath.Join(dir, "logs", "hops.log")); !strings.Contains(log, "server failed to start") ||
		!strings.Contains(log, strconv.Itoa(port)) {
		t.Errorf("the log file doesn't say why:\n%s", log)
	} else if plain := fmt.Sprintf("\nHOPS couldn't start: port %d is already used by another program on this computer, and there is no other address "+
		"that worked before to go back to. "+stopTheOther+"\n", port); !strings.Contains(log, plain) {
		// Task 9.18 (A18-3): the same as plain text, for somebody who starts HOPS in a window.
		t.Errorf("no plain line on standard error:\n%s", log)
	}
}

func TestACrashIsWrittenInTheServicesLog(t *testing.T) {
	dir := serviceFolder(t, 1)
	if err := serviceChild(t, "crash", dir).Run(); err == nil {
		t.Fatal("the crash didn't end HOPS")
	}
	log := fileText(t, filepath.Join(dir, "logs", "hops.log"))
	for _, want := range []string{"a line of HOPS's log", "a line to standard error", "a made-up crash", "goroutine "} {
		if !strings.Contains(log, want) {
			t.Errorf("the log file doesn't hold %q:\n%s", want, log)
		}
	}
}

func TestALogFileThatCantBeOpenedIsSaidInHOPSsLog(t *testing.T) {
	dir := t.TempDir() // no logs folder
	out, _ := serviceChild(t, "crash", dir).Output()
	if !strings.Contains(string(out), "in HOPS's log: error couldn't open HOPS's log file") {
		t.Errorf("Settings › Logs wouldn't say it: %s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "logs")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("HOPS made the logs folder itself, with rights nobody chose: %v", err)
	}
}
