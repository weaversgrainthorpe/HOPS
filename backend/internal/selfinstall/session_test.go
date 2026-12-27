//go:build linux

package selfinstall

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// window is a terminal window on a computer, in which `hops install` is typed. The unit hops-install is made up too: what it
// does is work, which gets the unit's folder.
type window struct {
	*place
	screen   strings.Builder
	closed   bool     // the terminal is gone
	answers  []string // what is typed at each question; "^C" is Ctrl+C, and after the last one the input ends
	early    []string // what was typed before anything was asked
	asked    int
	signals  chan os.Signal
	noWindow bool // there is no terminal
	o        Options

	unit    UnderWay
	unitErr error
	begun   int
	work    func(folder, id string) error
	stopped int // how often the unit was told to stop
	onStop  func()
	hung    chan struct{} // never ends
	cant    error         // why nothing can be begun on this computer
}

func newWindow(t *testing.T, answers ...string) *window {
	t.Helper()
	inLondon(t)
	quick(t)
	was := wide
	t.Cleanup(func() { wide = was })
	w := &window{place: newPlace(t), answers: answers, signals: make(chan os.Signal, 4), hung: make(chan struct{})}
	w.search.UnitDirs = append([]string{w.path("/run/systemd/transient")}, w.search.UnitDirs...)
	t.Cleanup(func() { close(w.hung) })
	must(t, os.Chmod(w.layout.Root, 0o755)) // #nosec G302 -- as "/" has it, whatever this computer makes folders with
	wide = func(text string) int { return utf8.RuneCountInString(w.clean(text)) }
	w.work = func(folder, _ string) error {
		w.worker(folder).Run(context.Background())
		w.unit = UnderWay{}
		return nil
	}
	w.health = func(string, int) (Health, error) {
		if !w.service(ourService).Running {
			return Health{}, errors.New("nothing answers")
		}
		return Health{Status: "ok", Version: "3.2.0"}, nil
	}
	return w
}

var _ Computer = (*window)(nil)

func (w *window) Begin(folder, id string) error {
	w.begun++
	if err := w.call("Begin"); err != nil {
		return err
	}
	w.unit = UnderWay{On: true, PID: 4000, ID: id}
	w.unitThere(folder, id)
	return w.work(folder, id)
}

// unitThere is what systemd 255 keeps of the unit while it is there, word for word.
func (w *window) unitThere(folder, id string) {
	w.units[workUnit] = "# /run/systemd/transient/" + workUnit + "\n# This is a transient unit file, created programmatically via the systemd API. Do not edit.\n" +
		"[Unit]\nDescription=" + workTitle(id) + "\nCollectMode=inactive-or-failed\n\n[Service]\nKillMode=mixed\nType=exec\nExecStart=\n" +
		`ExecStart="` + folder + `/hops" "install-work" "` + folder + "\"\n"
	put(w.t, w.path("/run/systemd/transient"), workUnit, w.units[workUnit], 0o644, longAgo)
}

func (w *window) UnderWay() (UnderWay, error) {
	if w.unitErr == nil && !w.unit.On {
		delete(w.units, workUnit)
		must(w.t, os.RemoveAll(w.path("/run/systemd/transient")))
	}
	return w.unit, w.unitErr
}

func (w *window) CanBegin() error { return w.cant }

func (w *window) Interrupt() error {
	if !w.unit.On {
		return errEnded
	}
	w.stopped++
	if w.onStop != nil {
		w.onStop()
	}
	return w.call("Interrupt")
}

func (w *window) Write(b []byte) (int, error) {
	if w.closed {
		return 0, syscall.EIO
	}
	return w.screen.Write(b)
}

func (w *window) Forget() error {
	w.early = nil
	return w.call("Forget")
}

func (w *window) ReadLine() (string, error) {
	w.asked++
	if len(w.early) > 0 {
		w.answers, w.early = append(w.early, w.answers...), nil
	}
	if len(w.answers) == 0 || w.closed {
		return "", io.EOF
	}
	next := w.answers[0]
	w.answers = w.answers[1:]
	if next == "^C" {
		w.signals <- os.Interrupt
		<-w.hung
	}
	w.screen.WriteString(next + "\n") // as the terminal shows it
	return next, nil
}

func (w *window) front() *Front {
	f := &Front{Computer: w, Search: w.search, Layout: w.layout, Options: w.o, Version: "3.2.0", Line: "sudo /home/sam/hops install", Terminal: w, Out: &w.screen, Signals: w.signals}
	if w.noWindow {
		f.Terminal = nil
	}
	return f
}

// types runs the command, and gives its exit code and what the window shows.
func (w *window) types() (int, string) {
	w.t.Helper()
	w.screen.Reset()
	code := w.front().Run()
	return code, w.clean(w.screen.String())
}

func (w *window) clean(s string) string { return strings.ReplaceAll(s, w.layout.Root, "") }

func (w *window) worker(folder string) *Worker {
	return &Worker{Computer: w, Search: w.search, Layout: w.layout, Version: "3.2.0", Address: "192.0.2.4", Folder: folder, PID: 4000, Err: io.Discard}
}

// old puts a HOPS in the window's computer that has to be moved.
func (w *window) old() {
	w.hopsService("dashboards.service", "/home/sam/HOPS", "/home/sam/HOPS/data")
	w.database("/home/sam/HOPS/data", 8095, false)
}

// inPlace has this version working already.
func (w *window) inPlace() {
	w.hopsService(ourService, "/opt/hops", "/var/lib/hops")
	put(w.t, w.path("/opt/hops"), "hops", thisProgram, 0o700, longAgo)
	w.units[ourService] = "# " + w.layout.Unit() + "\n" + writtenByHOPS + "\n[Service]\nExecStart=" + w.layout.Program() + " --data " + w.layout.Data() + "\n"
	put(w.t, filepath.Dir(w.layout.Unit()), ourService, w.units[ourService], 0o600, longAgo)
	wants := filepath.Join(filepath.Dir(w.layout.Unit()), "multi-user.target.wants")
	must(w.t, os.MkdirAll(wants, 0o750))
	link(w.t, w.layout.Unit(), filepath.Join(wants, ourService))
	w.database("/var/lib/hops", 8080, true)
	w.runs(640, ourService, "/opt/hops", "/var/lib/hops", 8080)
	*w.service(ourService) = fakeService{Boot: true, Running: true}
}

// folders are what is left of the unit's folders.
func (w *window) folders() []string {
	var all []string
	for _, dir := range []string{"/opt", "/var/lib"} {
		some, err := filepath.Glob(filepath.Join(w.path(dir), ".hops-install-*"))
		must(w.t, err)
		all = append(all, some...)
	}
	return all
}

func (w *window) says(text string, wanted ...string) {
	w.t.Helper()
	for _, want := range wanted {
		if !strings.Contains(flat(text), want) {
			w.t.Errorf("%q isn't in:\n%s", want, text)
		}
	}
}

func (w *window) log() string {
	b, err := os.ReadFile(w.layout.LogFile())
	must(w.t, err)
	return w.clean(string(b))
}

// writes puts a log there, each line after a time.
func (w *window) writes(lines ...string) {
	must(w.t, os.MkdirAll(filepath.Dir(w.layout.LogFile()), 0o750))
	f, err := os.OpenFile(w.layout.LogFile(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	must(w.t, err)
	for _, l := range lines {
		_, err = f.WriteString("2026-12-27T13:05:00Z " + l + "\n")
		must(w.t, err)
	}
	must(w.t, f.Close())
}

const aRun = "0123456789abcdef"

// Only y and yes go ahead.
func TestInstall_Answers(t *testing.T) {
	for answer, yes := range map[string]bool{"y": true, "Y": true, "yes": true, " YES ": true, "n": false, "": false, "yep": false, "no": false, "ye s": false} {
		t.Run("answer "+answer, func(t *testing.T) {
			w := newWindow(t, answer)
			code, text := w.types()
			if w.asked != 1 || (w.begun == 1) != yes || (code == 0) != yes {
				t.Errorf("asked %d times, begun %d, exit code %d:\n%s", w.asked, w.begun, code, text)
			}
			if yes {
				w.says(text, "HOPS 3.2.0 is installed and running.", "Go ahead? [y/N] "+strings.TrimSpace(answer)+" ")
				return
			}
			w.says(text, "Nothing was changed.", "| sudo bash")
			if code != 1 || isThere(w.layout.Program()) || len(w.folders()) != 0 || isThere(w.layout.LogFile()) {
				t.Errorf("exit code %d, %q", code, w.folders())
			}
		})
	}
	t.Run("the input ends", func(t *testing.T) {
		w := newWindow(t)
		if code, text := w.types(); code != 1 || w.begun != 0 || !strings.Contains(text, "Nothing was changed.") {
			t.Errorf("exit code %d:\n%s", code, text)
		}
	})
}

// What was typed before a question was there is no answer to it.
func TestInstall_TypedTooEarly(t *testing.T) {
	w := newWindow(t, "n")
	w.early = []string{"y"}
	if code, text := w.types(); code != 1 || w.begun != 0 {
		t.Errorf("exit code %d, begun %d:\n%s", code, w.begun, text)
	}
	w = newWindow(t, "y")
	w.fail = func(call string) error {
		if call == "Forget" {
			return errors.New("no")
		}
		return nil
	}
	if code, text := w.types(); code != 1 || w.begun != 0 || !strings.Contains(text, "There was no answer.") {
		t.Errorf("exit code %d, begun %d:\n%s", code, w.begun, text)
	}
}

// A whole install, from the question to the end.
func TestInstall_Whole(t *testing.T) {
	w := newWindow(t, "y")
	var had fs.FileMode
	work := w.work
	w.work = func(folder, id string) error {
		info, err := os.Stat(folder)
		must(t, err)
		had = info.Mode().Perm()
		if !strings.HasPrefix(folder, w.path("/opt")+"/.hops-install-") || !strings.HasSuffix(folder, id) {
			t.Errorf("the folder is %s, the run %s", folder, id)
		}
		b, err := os.ReadFile(filepath.Join(folder, "hops"))
		must(t, err)
		if string(b) != thisProgram {
			t.Errorf("the program is %q", b)
		}
		return work(folder, id)
	}
	code, text := w.types()
	if code != 0 || had != 0o700 || len(w.folders()) != 0 {
		t.Errorf("exit code %d, folder %v, left %q", code, had, w.folders())
	}
	w.says(text, "No HOPS was found on this computer", "Starting HOPS 3.2.0.", "HOPS 3.2.0 is installed and running.", "http://192.0.2.4:8080")
	if b, err := os.ReadFile(w.layout.Program()); err != nil || string(b) != thisProgram {
		t.Errorf("%q, %v", b, err)
	}
	info, err := os.Stat(w.layout.LogFile())
	must(t, err)
	if info.Mode().Perm() != 0o600 || w.clean(w.layout.LogFile()) != "/var/log/hops-install.log" {
		t.Errorf("%s: %v", w.layout.LogFile(), info.Mode())
	}
	for line := range strings.Lines(w.log()) {
		stamp, _, _ := strings.Cut(line, " ")
		if at, err := time.Parse(time.RFC3339, stamp); err != nil || !strings.HasSuffix(stamp, "Z") || at.IsZero() {
			t.Errorf("no time in UTC before: %s", line)
		}
	}
	// What it said was shown, so the next run doesn't say it again.
	w.inPlace()
	code, text = w.types()
	if code != 0 || strings.Contains(text, "last run") || flat(text) != "HOPS 3.2.0 is already installed and running. Nothing to do." || w.begun != 1 {
		t.Errorf("exit code %d, begun %d:\n%s", code, w.begun, text)
	}
}

// The unit's own file is in one of the folders that the finder looks in, and its program is gone by the time it does.
func TestInstall_ItsOwnUnit(t *testing.T) {
	for name, c := range map[string]struct {
		make     func(w *window)
		noWindow bool
	}{
		"no HOPS":                     {func(*window) {}, false},
		"no HOPS, without a terminal": {func(*window) {}, true},
		"only data":                   {func(w *window) { w.database("/var/lib/hops", 8080, true) }, false},
		"another place":               {(*window).old, false},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWindow(t, "y")
			w.search.UnitDirs = nil
			for _, dir := range hopsfind.Default().UnitDirs { // the real ones
				w.search.UnitDirs = append(w.search.UnitDirs, w.path(dir))
			}
			if !slices.Contains(w.search.UnitDirs, w.path("/run/systemd/transient")) {
				t.Fatal("the finder doesn't look where systemd puts the unit")
			}
			w.noWindow = c.noWindow
			c.make(w)
			_, text := w.types()
			if w.begun != 1 || strings.Contains(flat(text), "Something on this computer changed") {
				t.Errorf("begun %d:\n%s", w.begun, text)
			}
		})
	}
}

func TestInstall_NoTerminal(t *testing.T) {
	t.Run("a new one goes ahead", func(t *testing.T) {
		w := newWindow(t)
		w.noWindow = true
		if code, text := w.types(); code != 0 || w.asked != 0 || !strings.Contains(text, "is installed and running") {
			t.Errorf("exit code %d:\n%s", code, text)
		}
	})
	t.Run("a move doesn't, without --yes", func(t *testing.T) {
		w := newWindow(t)
		w.old()
		w.noWindow = true
		if code, text := w.types(); code != 1 || w.begun != 0 || !strings.Contains(text, "there is nobody here to give it") {
			t.Errorf("exit code %d:\n%s", code, text)
		}
	})
}

// Where nothing can be done, it is said what to do instead.
func TestInstall_NotHere(t *testing.T) {
	w := newWindow(t, "y")
	w.notRoot = true
	code, text := w.types()
	if code != 1 || w.begun+w.asked != 0 {
		t.Errorf("exit code %d", code)
	}
	w.says(text, "Nothing was changed.", "sudo /home/sam/hops install")
	w.shownAs("session-not-root.txt", text)
	w.shownAs("session-no-systemd.txt", NoComputer(ErrNoSystemd, "/home/sam/hops"))
	w.shownAs("session-no-window.txt", NoTerminal(couldnt("open", "/dev/tty", fs.ErrPermission)))
	w.says(NoTerminal(couldnt("open", "/dev/tty", fs.ErrPermission)), "goes on")
	w.shownAs("session-another-system.txt", NoComputer(ErrNotCovered, `C:\hops.exe`))
	w.shownAs("session-no-systemctl.txt", NoComputer(&noToolError{"systemctl"}, "/home/sam/hops"))
}

func (w *window) shownAs(name, text string) {
	w.t.Helper()
	if text == "" || !strings.HasSuffix(text, "\n") {
		w.t.Errorf("%s doesn't end its last line: %q", name, text)
	}
	(&trial{computer: &computer{t: w.t}}).shownAs(name, text)
}

func TestInstall_CantLook(t *testing.T) {
	w := newWindow(t, "y")
	w.noShow = true
	code, text := w.types()
	if code != 1 || w.asked != 0 {
		t.Errorf("exit code %d", code)
	}
	w.shownAs("session-couldnt-find-out.txt", text)

	w = newWindow(t, "y")
	w.hopsService(ourService, "/opt/hops", "/var/lib/hops")
	w.database("/var/lib/hops", 8080, false)
	w.runs(640, ourService, "/opt/hops", "/var/lib/hops", 8080)
	w.health = func(string, int) (Health, error) { return Health{Status: "updating", Seconds: 90}, nil }
	if code, text = w.types(); code != 1 || w.asked != 0 {
		t.Errorf("exit code %d", code)
	}
	w.shownAs("session-updating.txt", text)
}

func TestInstall_Choose(t *testing.T) {
	two := func(answers ...string) *window {
		w := newWindow(t, answers...)
		w.old()
		w.hopsService("kids.service", "/srv/kids", "/srv/kids/data")
		w.database("/srv/kids/data", 8096, false)
		return w
	}
	w := two("5", "what", "2", "n")
	code, text := w.types()
	if code != 1 || w.asked != 4 || w.begun != 0 {
		t.Errorf("exit code %d, asked %d times", code, w.asked)
	}
	w.says(text, "There is no number 5 in the list.", "That isn't a number.", "Found HOPS in /srv/kids")
	for _, answer := range []string{"q", "Q", "", "^C"} {
		w = two(answer)
		if code, text = w.types(); code == 0 || w.asked != 1 || w.begun != 0 || !strings.Contains(text, "Nothing was changed.") {
			t.Errorf("%q: exit code %d, asked %d times:\n%s", answer, code, w.asked, text)
		}
	}
	w = two("1", "y")
	if code, _ = w.types(); w.begun != 1 {
		t.Errorf("exit code %d, begun %d", code, w.begun)
	}
}

// Another one is going on: that one is shown, and nothing is begun.
func TestInstall_AlreadyRunning(t *testing.T) {
	w := newWindow(t, "y")
	w.unit = UnderWay{On: true, PID: 4000, ID: aRun}
	w.writes("= run "+aRun, "~ systemctl said: something", "  Getting HOPS 3.2.0 ready.", "  Copying your data.")
	later := []string{"  Starting HOPS 3.2.0.", "| HOPS 3.2.0 is installed and running.", "= ended installed"}
	w.tick = func() {
		if len(later) > 0 {
			w.writes(later[0])
			later = later[1:]
		} else {
			w.unit = UnderWay{}
		}
	}
	code, text := w.types()
	if code != 0 || w.begun != 0 || w.asked != 0 {
		t.Errorf("exit code %d, begun %d, asked %d", code, w.begun, w.asked)
	}
	if strings.Contains(text, "something") || strings.Contains(text, aRun) {
		t.Errorf("what is only for the log is shown:\n%s", text)
	}
	w.shownAs("session-already-running.txt", text)

	// It began between looking and asking systemd.
	w = newWindow(t, "y")
	w.fail = func(call string) error {
		if call != "Begin" {
			return nil
		}
		w.unit = UnderWay{On: true, PID: 4000, ID: aRun}
		w.writes("= run "+aRun, "| HOPS 3.2.0 wasn't installed.", "= ended failed")
		w.tick = func() { w.unit = UnderWay{} }
		return errors.New("Unit hops-install.service was already loaded")
	}
	code, text = w.types()
	if code != 1 || len(w.folders()) != 0 {
		t.Errorf("exit code %d, left %q", code, w.folders())
	}
	w.says(text, "is already running", "HOPS 3.2.0 wasn't installed.")
	saysNot(t, errors.New(text), "couldn't be started")
}

// A question that another window is asked isn't asked here.
func TestInstall_AlreadyRunningAsks(t *testing.T) {
	w := newWindow(t, "y")
	w.unit = UnderWay{On: true, PID: 4000, ID: aRun}
	w.writes("= run "+aRun, "? An earlier question", "= asks", "= answered", "? HOPS 3.2.0 is in place, but it doesn't work.", "?", "? Go back? [y/N]", "= asks")
	ticks := 0
	w.tick = func() {
		switch ticks++; ticks {
		case 3:
			w.writes("= answered", "| Nothing was put back.", "= ended failed")
		case 4:
			w.unit = UnderWay{}
		}
	}
	code, text := w.types()
	if code != 1 || w.asked != 0 || strings.Contains(text, "An earlier") {
		t.Errorf("exit code %d, asked %d times:\n%s", code, w.asked, text)
	}
	w.shownAs("session-asked-elsewhere.txt", text)
}

// A run that ended while nobody looked is shown once, and then the command goes on as always.
func TestInstall_LastRun(t *testing.T) {
	ended := func(t *testing.T) *window {
		w := newWindow(t)
		w.inPlace()
		w.writes("= run "+aRun, "  Starting HOPS 3.2.0.", "| HOPS 3.2.0 is installed and running, with all your data.", "|", "| Open it.", "= ended installed")
		return w
	}
	w := ended(t)
	code, text := w.types()
	if code != 0 {
		t.Errorf("exit code %d", code)
	}
	w.shownAs("session-last-run.txt", text)
	if code, text = w.types(); code != 0 || strings.Contains(text, "last run") {
		t.Errorf("shown again, exit code %d:\n%s", code, text)
	}
	t.Run("not to a terminal", func(t *testing.T) {
		w := ended(t)
		w.noWindow = true
		for range 2 {
			if _, text := w.types(); !strings.Contains(text, "The last run of this command ended") {
				t.Errorf("it isn't said:\n%s", text)
			}
		}
		w.noWindow, w.closed = false, true
		w.types()
		w.closed = false
		if _, text := w.types(); !strings.Contains(text, "The last run of this command ended") {
			t.Errorf("it was noted as shown on a terminal that was gone:\n%s", text)
		}
	})
	t.Run("cut off", func(t *testing.T) {
		w := newWindow(t)
		w.writes("= run "+aRun, "  Starting HOPS 3.2.0.")
		must(t, os.MkdirAll(w.layout.ProgramDir(), 0o750))
		must(t, w.layout.WriteRecord(Record{Kind: string(FreshInstall), ToVersion: "3.2.0", Data: w.layout.Data(), Stage: StageAsked, Step: stepFolder, At: longAgo}))
		_, text := w.types()
		w.says(text, "was cut off before HOPS 3.2.0 was started.")
		saysNot(t, errors.New(text), "ended")
	})
	t.Run("can't be read", func(t *testing.T) {
		w := ended(t)
		must(t, os.Remove(w.layout.LogFile()))
		must(t, os.Mkdir(w.layout.LogFile(), 0o750))
		code, text := w.types()
		if code != 0 {
			t.Errorf("exit code %d", code)
		}
		w.shownAs("session-last-run-not-readable.txt", text)
	})
}

func TestInstall_CtrlC(t *testing.T) {
	t.Run("before the question", func(t *testing.T) {
		w := newWindow(t, "y")
		w.signals <- os.Interrupt
		if code, text := w.types(); code != 130 || w.begun != 0 || !strings.Contains(text, "Nothing was changed.") {
			t.Errorf("exit code %d, begun %d:\n%s", code, w.begun, text)
		}
	})
	t.Run("at the question", func(t *testing.T) {
		w := newWindow(t, "^C")
		if code, text := w.types(); code != 130 || w.begun != 0 || !strings.Contains(text, "Nothing was changed.") {
			t.Errorf("exit code %d, begun %d:\n%s", code, w.begun, text)
		}
	})
	t.Run("just after the answer", func(t *testing.T) {
		w := newWindow(t)
		w.signals <- os.Interrupt
		if how, exit := w.front().doPlan(Plan{Action: FreshInstall}); how != endFailed || exit != 130 || w.begun != 0 {
			t.Errorf("%s, exit code %d, begun %d", how, exit, w.begun)
		}
	})
	t.Run("just as the work ends well", func(t *testing.T) {
		w := newWindow(t, "y")
		w.work = func(_, id string) error {
			w.writes("= run "+id, "  Checking that it opens.")
			w.tick = func() {
				w.tick = nil
				w.signals <- os.Interrupt
				w.unit = UnderWay{}
				w.writes("| HOPS 3.2.0 is installed and running.", "= ended installed")
			}
			return nil
		}
		code, text := w.types()
		if code != 0 || strings.Contains(text, "putting everything back") {
			t.Errorf("exit code %d:\n%s", code, text)
		}
		w.shownAs("session-ctrl-c-at-the-end.txt", text[strings.Index(text, "Checking"):])
	})
	t.Run("while it works, twice", func(t *testing.T) {
		w := newWindow(t, "y")
		w.work = func(_, id string) error {
			w.writes("= run "+id, "  Copying your data.")
			return nil
		}
		ticks := 0
		w.tick = func() {
			switch ticks++; ticks {
			case 1, 2:
				w.signals <- os.Interrupt
			case 4:
				w.writes("  Putting everything back as it was.", "| Stopped, as you asked. HOPS 3.2.0 isn't installed.", "= ended failed")
			case 5:
				w.unit = UnderWay{}
			}
		}
		code, text := w.types()
		if code != 1 || w.stopped != 2 || strings.Count(strings.ToLower(text), "putting everything back") != 1 {
			t.Errorf("exit code %d, told to stop %d times, and only the work can say what is put back", code, w.stopped)
		}
		w.shownAs("session-ctrl-c.txt", text)
	})
	t.Run("the unit can't be told", func(t *testing.T) {
		w := newWindow(t, "y")
		w.work = func(_, id string) error { w.writes("= run "+id, "  Copying your data."); return nil }
		w.fail = func(call string) error {
			if call == "Interrupt" {
				return syscall.EPERM
			}
			return nil
		}
		ticks := 0
		w.tick = func() {
			switch ticks++; ticks {
			case 1:
				w.signals <- os.Interrupt
			case 2:
				w.writes("| HOPS 3.2.0 is installed and running.", "= ended installed")
				w.unit = UnderWay{}
			}
		}
		code, text := w.types()
		w.says(text, "couldn't be stopped", "sudo systemctl stop hops-install")
		if code != 0 {
			t.Errorf("exit code %d", code)
		}
	})
}

// The window is closed, or the connection lost: only this program ends.
func TestInstall_WindowGone(t *testing.T) {
	for _, gone := range []os.Signal{syscall.SIGHUP, syscall.SIGTERM} {
		w := newWindow(t, "y")
		w.work = func(_, id string) error { w.writes("= run "+id, "  Copying your data."); return nil }
		w.tick = func() { w.signals <- gone }
		if code, _ := w.types(); code != 1 || w.stopped != 0 || !w.unit.On {
			t.Errorf("%v: exit code %d, the work was told to stop %d times", gone, code, w.stopped)
		}
	}
	w := newWindow(t, "y")
	w.work = func(_, id string) error { w.writes("= run " + id); return nil }
	w.tick = func() { w.closed = true; w.writes("  Copying your data.") }
	if code, _ := w.types(); code != 1 || w.stopped != 0 || !w.unit.On {
		t.Errorf("exit code %d, the work was told to stop %d times", code, w.stopped)
	}
	// The terminal goes just as the end is shown.
	w = newWindow(t, "y")
	w.work = func(_, id string) error { w.writes("= run " + id); return nil }
	w.tick = func() {
		w.closed = true
		w.writes("| HOPS 3.2.0 is installed and running.", "= ended installed")
		w.unit = UnderWay{}
	}
	w.types()
	if strings.Contains(w.log(), "= shown") {
		t.Errorf("noted as shown:\n%s", w.log())
	}
}

// The unit is gone and didn't say how it went.
func TestInstall_Lost(t *testing.T) {
	for name, c := range map[string]struct {
		record bool
		log    []string
		says   string
		screen string
	}{
		"with a record":     {true, []string{"  Copying your data."}, "without saying how it went", "session-lost.txt"},
		"without a record":  {false, []string{"  Checking that it opens."}, "without saying how it went", "session-lost-no-record.txt"},
		"before it began":   {false, nil, "Nothing was changed.", "session-ended-before.txt"},
		"told to by others": {true, []string{"  Copying your data.", "  " + endedAtOnce}, "It wasn't finished.", "session-ended-at-once.txt"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWindow(t, "y")
			w.work = func(_, id string) error {
				if c.log != nil {
					w.writes(append([]string{"= run " + id}, c.log...)...)
				}
				if c.record {
					must(t, os.MkdirAll(w.layout.ProgramDir(), 0o750))
					must(t, w.layout.WriteRecord(Record{Kind: string(FreshInstall), ToVersion: "3.2.0", Data: w.layout.Data(), Stage: StageStopped, Step: stepCopy, At: longAgo}))
				}
				w.unit = UnderWay{}
				return nil
			}
			code, text := w.types()
			if code != 1 || len(w.folders()) != 0 {
				t.Errorf("exit code %d, left %q", code, w.folders())
			}
			w.says(text, c.says, "sudo journalctl -u hops-install -n 50")
			if strings.HasPrefix(c.says, "without") {
				w.says(text, "may have been stopped from outside", "/var/log")
			}
			if c.screen != "" {
				w.shownAs(c.screen, text)
			}
		})
	}
	// The last lines come at the very end, just before the unit is gone.
	w := newWindow(t, "y")
	w.work = func(_, id string) error {
		w.writes("= run " + id)
		w.tick = func() { w.unit = UnderWay{}; w.writes("| HOPS 3.2.0 is installed and running.", "= ended installed") }
		return nil
	}
	if code, text := w.types(); code != 0 || strings.Contains(text, "without saying") {
		t.Errorf("exit code %d:\n%s", code, text)
	}
}

// systemd doesn't answer, or the log can't be read any more: it is said, and waiting has an end.
func TestInstall_CantFollow(t *testing.T) {
	t.Run("the log", func(t *testing.T) {
		w := newWindow(t, "y")
		w.work = func(_, id string) error { return os.MkdirAll(w.layout.LogFile(), 0o750) }
		ticks := 0
		w.tick = func() {
			if ticks++; ticks == 100 {
				w.unit = UnderWay{}
			}
		}
		code, text := w.types()
		if code != 1 || strings.Count(text, "How far it is couldn't be read") != 1 {
			t.Errorf("exit code %d", code)
		}
		w.shownAs("session-log-not-readable.txt", text)
	})
	t.Run("systemd", func(t *testing.T) {
		w := newWindow(t, "y")
		w.work = func(_, id string) error {
			w.writes("= run "+id, "  Copying your data.")
			w.unitErr = errors.New("systemd took too long to answer")
			return nil
		}
		code, text := w.types()
		if code != 1 {
			t.Errorf("exit code %d", code)
		}
		w.shownAs("session-systemd-silent.txt", text)
	})
	t.Run("systemd, before it begins", func(t *testing.T) {
		w := newWindow(t, "y")
		w.unitErr = errors.New("systemd took too long to answer")
		if code, text := w.types(); code != 1 || w.begun != 0 || !strings.Contains(text, "Nothing was changed.") {
			t.Errorf("exit code %d:\n%s", code, text)
		}
	})
}

// What an earlier run left is out of the way: everything is looked at and asked again.
func TestInstall_Again(t *testing.T) {
	w := newWindow(t, "y", "n")
	w.work = func(_, id string) error {
		w.unit = UnderWay{}
		w.writes("= run "+id, "| Everything is as it was before the last run.", "= ended again")
		return nil
	}
	code, text := w.types()
	if code != 1 || w.begun != 1 || w.asked != 2 || strings.Count(text, "No HOPS was found") != 2 {
		t.Errorf("exit code %d, begun %d, asked %d:\n%s", code, w.begun, w.asked, text)
	}
	// Nothing that is picked up again and again goes round for ever.
	w = newWindow(t)
	must(t, os.MkdirAll(w.layout.ProgramDir(), 0o750))
	must(t, w.layout.WriteRecord(Record{Kind: string(FreshInstall), ToVersion: "3.2.0", Data: w.layout.Data(), Stage: StageStopped, Step: stepCopy, At: longAgo}))
	w.writes("= run "+aRun, "= shown")
	w.work = func(_, id string) error {
		w.unit = UnderWay{}
		must(t, os.Remove(w.layout.LogFile()))
		w.writes("= run "+id, "| Everything is as it was before the last run.", "= ended again")
		return nil
	}
	code, text = w.types()
	if code != 1 || w.begun != 3 {
		t.Errorf("exit code %d, begun %d", code, w.begun)
	}
	w.shownAs("session-again-and-again.txt", text)
}

// unfinished is a run that was cut off before it had changed anything.
func (w *window) unfinished() {
	must(w.t, os.MkdirAll(w.layout.ProgramDir(), 0o750))
	must(w.t, w.layout.WriteRecord(Record{Kind: string(FreshInstall), ToVersion: "3.2.0", Data: w.layout.Data(), Stage: StageAsked, Step: stepFolder, At: longAgo}))
}

// Ctrl+C while what an earlier run left is undone: that is finished, and nothing new is begun, not even with --yes.
func TestInstall_CtrlCWhilePickingUp(t *testing.T) {
	for name, told := range map[string]bool{"the work sees it": true, "the work had just ended": false} {
		t.Run(name, func(t *testing.T) {
			w := newWindow(t)
			w.o.Yes = true
			w.unfinished()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			was := do
			t.Cleanup(func() { do = was })
			w.onStop = func() {
				do.RemoveAll = func(p string) error { // the first thing that is undone
					if told {
						cancel()
					}
					return was.RemoveAll(p)
				}
			}
			w.work = func(folder, id string) error {
				ticks := 0
				w.tick = func() {
					switch ticks++; ticks {
					case 1:
						if w.begun == 1 {
							w.signals <- os.Interrupt
						}
					case 2:
						w.worker(folder).Run(ctx)
						w.unit = UnderWay{}
					}
				}
				return nil
			}
			code, text := w.types()
			if code != 1 || w.begun != 1 || isThere(w.layout.Program()) || isThere(w.layout.RecordFile()) {
				t.Errorf("exit code %d, begun %d, HOPS is there: %v", code, w.begun, isThere(w.layout.Program()))
			}
			w.says(text, "What the last run of this command did is undone.", "Stopped, as you asked", "| sudo bash -s -- --yes")
			if told {
				w.shownAs("session-ctrl-c-while-undoing.txt", text)
			}
		})
	}
}

// Once something was done, "Nothing was changed" isn't said any more.
func TestInstall_NothingMore(t *testing.T) {
	for answer, code := range map[string]int{"n": 1, "^C": 1} {
		w := newWindow(t, answer)
		w.unfinished()
		got, text := w.types()
		if got != code || w.begun != 1 || strings.Contains(flat(text), "Nothing was changed.") || !strings.Contains(flat(text), "Nothing more was changed.") {
			t.Errorf("%s: exit code %d, begun %d:\n%s", answer, got, w.begun, text)
		}
	}
}

// The admin's shell has a time zone of its own, which sudo passes on; the unit has none.
func TestInstall_AnotherTimeZone(t *testing.T) {
	w := newWindow(t, "n")
	w.unfinished()
	work := w.work
	w.work = func(folder, id string) error {
		was := hopstime.Current()
		defer hopstime.Restore(was)
		hopstime.ApplyWith("", "America/New_York", "the unit")
		return work(folder, id)
	}
	_, text := w.types()
	if w.begun != 1 || strings.Contains(flat(text), "Something on this computer changed") {
		t.Errorf("begun %d:\n%s", w.begun, text)
	}
}

// systemd-run took too long. Whether the work goes on is only known when systemd says it.
func TestInstall_SlowToBegin(t *testing.T) {
	slow := failed("start the work outside this window", &toolError{line: "systemd-run", said: "it took longer than 30 seconds", code: -1, cause: context.DeadlineExceeded})
	begin := func(w *window, then func(folder, id string)) {
		w.fail = func(call string) error {
			if call != "Begin" {
				return nil
			}
			w.fail = nil
			folder := w.folders()[0]
			then(folder, strings.TrimPrefix(filepath.Base(folder), workFolder))
			return slow
		}
	}
	t.Run("systemd says nothing", func(t *testing.T) {
		w := newWindow(t, "y")
		begin(w, func(string, string) { w.unitErr = errors.New("systemd took too long to answer") })
		code, text := w.types()
		if code != 1 || strings.Contains(flat(text), "Nothing was changed.") || len(w.folders()) != 1 {
			t.Errorf("exit code %d, the folder that the work may still need: %q", code, w.folders())
		}
		w.shownAs("session-slow-systemd.txt", text[strings.Index(text, "[y/N]"):])
	})
	t.Run("it goes on", func(t *testing.T) {
		w := newWindow(t, "y")
		begin(w, func(folder, id string) {
			w.unit, w.unitErr = UnderWay{On: true, PID: 4000, ID: id}, errors.New("systemd took too long to answer")
			w.tick = func() {
				w.tick, w.unitErr = nil, nil
				w.worker(folder).Run(context.Background())
				w.unit = UnderWay{}
			}
		})
		if code, text := w.types(); code != 0 || !strings.Contains(text, "HOPS 3.2.0 is installed and running.") {
			t.Errorf("exit code %d:\n%s", code, text)
		}
	})
	t.Run("it doesn't", func(t *testing.T) {
		w := newWindow(t, "y")
		begin(w, func(string, string) {})
		code, text := w.types()
		if code != 1 || len(w.folders()) != 0 {
			t.Errorf("exit code %d, left %q", code, w.folders())
		}
		w.says(text, "The work couldn't be started. Nothing was changed.", "longer than 30 seconds")
	})
	t.Run("and has a question", func(t *testing.T) {
		w := unsure(t, "n")
		ended := w.working(nil)
		begin(w, func(folder, id string) {
			w.unit = UnderWay{On: true, PID: 4000, ID: id}
			must(t, w.work(folder, id))
			for isThere(folder) { // until the work has opened all that it needs
				w.tick()
			}
		})
		_, text := w.types()
		<-ended
		if w.asked != 1 || strings.Contains(text, "in the window where it was started") {
			t.Errorf("asked %d times:\n%s", w.asked, text)
		}
	})
}

func TestInstall_CantBegin(t *testing.T) {
	begin := func(err error) func(w *window) {
		return func(w *window) {
			w.fail = func(call string) error {
				if call == "Begin" {
					return err
				}
				return nil
			}
		}
	}
	for name, c := range map[string]struct {
		make   func(w *window)
		screen string
		says   string
	}{
		"no systemd-run": {func(w *window) { w.cant = failed("start the work outside this window", &noToolError{"systemd-run"}) }, "session-not-started.txt", `no program "systemd-run"`},
		"systemd refuses": {begin(failed("start the work outside this window",
			&toolError{line: "systemd-run", said: "Failed to start transient service unit: Permission denied", code: 1, cause: errors.New("exit status 1")})), "", "Permission denied"},
		"no programs from that disk": {func(*window) { cantRun = func(string) (bool, error) { return true, nil } }, "session-noexec.txt", "noexec"},
		"a folder of somebody's": {func(w *window) {
			must(w.t, os.Chmod(w.path("/opt"), 0o777))
			must(w.t, os.Chmod(w.path("/var/lib"), 0o777))
		}, "session-no-folder.txt", "can be changed by other accounts"},
		"a full disk": {func(w *window) {
			do.Create = func(file string) (*os.File, error) {
				return nil, &fs.PathError{Op: "open", Path: file, Err: syscall.ENOSPC}
			}
		}, "", "the disk is full"},
		"the label": {func(w *window) {
			w.fail = func(call string) error {
				if strings.HasPrefix(call, "Label") {
					return errors.New("restorecon says no")
				}
				return nil
			}
		}, "", "estorecon says no"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWindow(t, "y")
			was := cantRun
			t.Cleanup(func() { cantRun = was })
			c.make(w)
			code, text := w.types()
			if code != 1 || len(w.folders()) != 0 || isThere(w.layout.Program()) {
				t.Errorf("exit code %d, left %q", code, w.folders())
			}
			w.says(text, "Nothing was changed.", c.says)
			if c.screen != "" {
				w.shownAs(c.screen, text)
				if w.asked != 0 {
					t.Error("a yes was asked for to something that can't be done")
				}
			}
		})
	}
}

// Root starts no program from a folder that somebody else can change.
func TestInstall_FolderOfItsOwn(t *testing.T) {
	where := ""
	see := func(w *window) {
		work := w.work
		w.work = func(folder, id string) error { where = w.clean(filepath.Dir(folder)); return work(folder, id) }
	}
	w := newWindow(t, "y")
	see(w)
	must(t, os.Chmod(w.path("/opt"), 0o775))
	if code, text := w.types(); code != 0 || where != "/var/lib" {
		t.Errorf("exit code %d, begun from %s:\n%s", code, where, text)
	}
	w = newWindow(t, "y")
	see(w)
	must(t, os.Chmod(w.layout.ProgramDir(), 0o777)) // a person's /opt/hops: it is made beside that
	if w.types(); where != "/opt" {
		t.Errorf("begun from %s", where)
	}
	// What a power cut left goes, and nothing else does.
	w = newWindow(t, "n")
	left := w.path("/opt/.hops-install-" + aRun)
	put(t, left, "hops", "half", 0o600, longAgo)
	put(t, left, "plan", "", 0o600, longAgo)
	kept := w.path("/var/lib/.hops-install-" + aRun)
	put(t, kept, "photos/of/sam", "", 0o600, longAgo)
	w.types()
	if isThere(left) || !isThere(filepath.Join(kept, "photos/of/sam")) {
		t.Errorf("left: %q", w.folders())
	}
	// Where others can put something else in its place meanwhile, nothing is removed.
	w = newWindow(t, "n")
	theirs := w.path("/opt/.hops-install-" + aRun)
	put(t, theirs, "hops", "half", 0o600, longAgo)
	must(t, os.Chmod(w.path("/opt"), 0o777)) // #nosec G302 -- in the test's own folder
	if w.types(); !isThere(filepath.Join(theirs, "hops")) {
		t.Error("removed from a folder that isn't root's alone")
	}
}

// The copy of the settings is made where the next run finds it, should this one be ended before it can remove it.
func TestInstall_CopyOfTheSettings(t *testing.T) {
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "not there"))
	w := newWindow(t, "n")
	w.old()
	left := w.path("/tmp/.hops-install-" + aRun)
	put(t, left, "hops-safe-mode-123/copy.db", "", 0o600, longAgo)
	put(t, left, "hops-safe-mode-123/copy.db-wal", "", 0o600, longAgo)
	_, text := w.types()
	if strings.Contains(text, "Couldn't find out which port") {
		t.Errorf("it is made somewhere else:\n%s", text)
	}
	if in, err := os.ReadDir(w.path("/tmp")); err != nil || len(in) != 0 {
		t.Errorf("left in /tmp: %v, %v", in, err)
	}
}

// ---- the program that the unit runs ----

// prepared answers y, and leaves the worker to the test.
func prepared(t *testing.T, change func(w *window)) (*window, *Worker, int, string) {
	t.Helper()
	w := newWindow(t, "y")
	if change != nil {
		change(w)
	}
	var k *Worker
	exit := -1
	w.work = func(folder, id string) error {
		k = w.worker(folder)
		exit = k.Run(context.Background())
		w.unit = UnderWay{}
		return nil
	}
	_, text := w.types()
	return w, k, exit, text
}

func TestWorker_ChangedSince(t *testing.T) {
	w := newWindow(t, "y")
	w.old()
	w.work = func(folder, id string) error {
		w.inPlace()
		w.worker(folder).Run(context.Background())
		w.unit = UnderWay{}
		return nil
	}
	code, text := w.types()
	if code != 1 || w.service("dashboards").Running || isThere(w.layout.RecordFile()) {
		t.Errorf("exit code %d", code)
	}
	at := strings.Index(text, "[y/N]")
	w.shownAs("session-changed-since.txt", text[at:])
}

func TestSamePlan(t *testing.T) {
	was := Decide(facts(sams()), Options{})
	for name, c := range map[string]struct {
		f    Facts
		same bool
	}{
		"nothing changed":        {facts(sams()), true},
		"its data grew":          {change(facts(sams()), func(f *Facts) { f.Sizes["/home/sam/HOPS/data"] = size(25) }), true},
		"it was started again":   {facts(with(sams(), func(in *hopsfind.Install) { in.PID = 4711 })), true},
		"another program":        {facts(with(sams(), func(in *hopsfind.Install) { in.Program = "/home/sam/hops" })), false},
		"another data folder":    {facts(with(sams(), func(in *hopsfind.Install) { in.DataDir = "/srv/data" })), false},
		"another service":        {facts(with(sams(), func(in *hopsfind.Install) { in.Service = "dash.service" })), false},
		"another host":           {facts(with(sams(), func(in *hopsfind.Install) { in.Host = "192.0.2.9" })), false},
		"no HOPS any more":       {facts(), false},
		"somewhere not looked":   {change(facts(sams()), blocked), false},
		"something else is lost": {change(facts(sams()), func(f *Facts) { f.Units["hops.service"] += "\n[Service]\nNice=5\n" }), false},
		"refused now":            {change(facts(sams()), func(f *Facts) { f.Free["/var/lib"] = 1 }), false},
	} {
		if got := agreed(Decide(c.f, Options{})) == agreed(was); got != c.same {
			t.Errorf("%s: the same is %v", name, got)
		}
	}
}

func TestWorker_Log(t *testing.T) {
	t.Run("the one before is kept", func(t *testing.T) {
		w, _, exit, _ := prepared(t, func(w *window) { w.writes("= run "+aRun, "  before", "= shown") })
		b, err := os.ReadFile(w.layout.LogFile() + ".1")
		if exit != 0 || err != nil || !bytes.Contains(b, []byte("before")) || strings.Contains(w.log(), "before\n") {
			t.Errorf("exit code %d, %q, %v", exit, b, err)
		}
		if !strings.Contains(w.log(), " ~ ") || !strings.Contains(w.log(), string(FreshInstall)) {
			t.Errorf("the plan isn't in it:\n%s", w.log())
		}
	})
	t.Run("never through a link", func(t *testing.T) {
		w, _, exit, _ := prepared(t, func(w *window) {
			put(t, w.path("/etc"), "passwd", "root", 0o644, longAgo)
			must(t, os.MkdirAll(filepath.Dir(w.layout.LogFile()), 0o750))
			must(t, os.Symlink(w.path("/etc/passwd"), w.layout.LogFile()))
		})
		if b, err := os.ReadFile(w.path("/etc/passwd")); err != nil || string(b) != "root" || exit != 0 {
			t.Errorf("exit code %d, %q, %v", exit, b, err)
		}
	})
	t.Run("can't be made", func(t *testing.T) {
		w, _, exit, text := prepared(t, func(w *window) {
			create := do.Create
			do.Create = func(file string) (*os.File, error) {
				if file == w.layout.LogFile() {
					return nil, &fs.PathError{Op: "open", Path: file, Err: syscall.EROFS}
				}
				return create(file)
			}
		})
		if exit == 0 || isThere(w.layout.Program()) || len(w.folders()) != 0 {
			t.Errorf("exit code %d, left %q", exit, w.folders())
		}
		w.shownAs("session-no-log.txt", text)
	})
	t.Run("gets full and has room again", func(t *testing.T) {
		w := newWindow(t)
		must(t, os.MkdirAll(filepath.Dir(w.layout.LogFile()), 0o750))
		l, err := startLog(w.layout, aRun, w.Now)
		must(t, err)
		real := l.write
		l.write = func(b []byte) (int, error) { n, _ := real(b[:3]); return n, syscall.ENOSPC }
		l.say("one")
		l.write = real
		l.say("two")
		if got := w.log(); strings.Count(got, "\n") != 3 || !strings.Contains(got, "Z   one\n") || !strings.Contains(got, "Z   two\n") {
			t.Errorf("%q", got)
		}
	})
}

// Typed by a person, it says what to type instead.
func TestWorker_NotStartedByInstall(t *testing.T) {
	w := newWindow(t)
	for name, c := range map[string]struct {
		folder string
		unit   UnderWay
	}{
		"no folder":       {"", UnderWay{}},
		"no unit":         {w.path("/opt/.hops-install-" + aRun), UnderWay{}},
		"another program": {w.path("/opt/.hops-install-" + aRun), UnderWay{On: true, PID: 4001, ID: aRun}},
		"another run":     {w.path("/opt/.hops-install-0000000000000000"), UnderWay{On: true, PID: 4000, ID: aRun}},
	} {
		w.unit = c.unit
		var out bytes.Buffer
		k := w.worker(c.folder)
		k.Err = &out
		if exit := k.Run(context.Background()); exit != 2 || isThere(w.layout.LogFile()) {
			t.Errorf("%s: exit code %d", name, exit)
		}
		w.shownAs("session-install-work.txt", out.String())
	}
}

// The work ends before it has done anything, and says why in the window.
func TestWorker_CantGoOn(t *testing.T) {
	for name, c := range map[string]struct {
		spoil func(w *window, folder string)
		why   string
	}{
		"systemd doesn't answer":   {func(w *window, _ string) { w.unitErr = errors.New("systemd took too long to answer") }, "ystemd took too long to answer"},
		"the plan can't be read":   {func(_ *window, folder string) { must(t, os.Truncate(filepath.Join(folder, "plan"), 3)) }, "/plan"},
		"the pipe can't be opened": {func(_ *window, folder string) { must(t, os.Remove(filepath.Join(folder, "answers"))) }, "/answers"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWindow(t, "y")
			var out bytes.Buffer
			w.work = func(folder, _ string) error {
				k := w.worker(folder)
				k.Err = &out
				c.spoil(w, folder)
				if exit := k.Run(context.Background()); exit != 1 {
					t.Errorf("exit code %d", exit)
				}
				w.unit, w.unitErr = UnderWay{}, nil
				return nil
			}
			code, text := w.types()
			if code != 1 || !strings.Contains(out.String(), c.why) || len(w.folders()) != 0 {
				t.Errorf("exit code %d, left %q, in the journal: %s", code, w.folders(), out.String())
			}
			w.says(text, c.why, "Nothing was changed.")
			saysNot(t, errors.New(flat(text)), "a log to write in", "what systemd kept")
			if c.why[0] == 'y' {
				w.shownAs("session-couldnt-go-on.txt", text[strings.Index(text, "[y/N]"):])
			}
		})
	}
}

// unsure is a run whose worker has to ask: another run had started the new HOPS, which doesn't answer now.
func unsure(t *testing.T, answers ...string) *window {
	t.Helper()
	w := newWindow(t, answers...)
	w.inPlace()
	w.health = func(string, int) (Health, error) { return Health{Status: "unsafe-to-start"}, nil }
	must(t, w.layout.WriteRecord(Record{Kind: string(Repair), FromVersion: "3.2.0", ToVersion: "3.2.0", Data: w.layout.Data(), Stage: StageStarted, Step: stepCheck,
		At: longAgo, Ports: []int{8080}, Old: hopsfind.Install{Kind: hopsfind.SystemService, Service: ourService, Program: w.layout.Program(), DataDir: w.layout.Data()}}))
	return w
}

// working runs the worker beside the window, each on a computer of its own that has the same disk. The window looks each time
// the log has grown, and when the worker has ended.
func (w *window) working(cancelled <-chan struct{}) (ended <-chan int) {
	grew, done := make(chan struct{}, 1000), make(chan int, 1)
	was := logGrew
	logGrew = func() { grew <- struct{}{} }
	w.t.Cleanup(func() { logGrew = was })
	w.work = func(folder, id string) error {
		its := &window{place: &place{fakeSys: newFakeSys(w.t), t: w.t}, unit: w.unit}
		its.layout, its.health, its.search = w.layout, w.health, w.search
		*its.service(ourService) = fakeService{Boot: true, Running: true}
		k := its.worker(folder)
		ctx, cancel := context.WithCancel(context.Background())
		go func() { <-cancelled; cancel() }()
		go func() { defer cancel(); done <- k.Run(ctx); grew <- struct{}{}; close(grew) }()
		return nil
	}
	w.tick = func() {
		if _, more := <-grew; !more {
			w.unit = UnderWay{}
		}
	}
	return done
}

// The worker's question is asked in the window, and only y or yes there is a yes.
func TestInstall_QuestionOfTheWorker(t *testing.T) {
	for answer, want := range map[string]string{"y": "as it was", "n": "Nothing was put back, as you answered.", "end": "nobody answered"} {
		t.Run(answer, func(t *testing.T) {
			w := unsure(t, answer)
			if answer == "end" {
				w.answers = nil
			}
			ended := w.working(nil)
			code, text := w.types()
			if exit := <-ended; w.asked != 1 || exit == 0 || code != 1 {
				t.Errorf("asked %d times, exit codes %d and %d", w.asked, exit, code)
			}
			w.says(text, "Put them back? [y/N]")
			at := strings.Index(text, "[y/N]")
			w.says(text[at:], want)
			if answer == "n" {
				w.shownAs("session-question.txt", text)
			}
		})
	}
	t.Run("Ctrl+C at it", func(t *testing.T) {
		w := unsure(t, "^C")
		cancelled := make(chan struct{})
		w.onStop = func() { close(cancelled) }
		ended := w.working(cancelled)
		code, text := w.types()
		if exit := <-ended; exit == 0 || code != 1 || w.stopped != 1 {
			t.Errorf("exit codes %d and %d, told to stop %d times", exit, code, w.stopped)
		}
		if strings.Contains(text, "putting everything back") {
			t.Error("nothing is put back then")
		}
		w.shownAs("session-ctrl-c-at-the-question.txt", text[strings.Index(text, "Put them back?"):])
	})
	t.Run("the window is gone", func(t *testing.T) {
		w := unsure(t)
		ended := w.working(nil)
		tick := w.tick
		w.tick = func() {
			tick()
			if strings.Contains(w.log(), "= asks") {
				w.signals <- syscall.SIGHUP
			}
		}
		w.types()
		if exit := <-ended; exit == 0 {
			t.Error("it is a success")
		}
		if got := w.log(); !strings.Contains(got, "nobody answered") || strings.Contains(got, "= shown") {
			t.Errorf("%s", got)
		}
	})
	t.Run("no terminal", func(t *testing.T) {
		w := unsure(t)
		w.noWindow = true
		<-w.workingAndTyped()
		if got := w.log(); !strings.Contains(got, "nobody answered") || strings.Contains(got, "= asks") {
			t.Errorf("%s", got)
		}
	})
}

func (w *window) workingAndTyped() <-chan int {
	ended := w.working(nil)
	w.types()
	return ended
}

// The computer shuts down, or somebody stops the unit.
func TestWorker_Terminated(t *testing.T) {
	w := newWindow(t, "y")
	w.work = func(folder, id string) error {
		k := w.worker(folder)
		w.fail = func(call string) error {
			if call == "Account" {
				k.Terminated()
				panic(cut{}) // the program ends there
			}
			return nil
		}
		defer func() { _ = recover(); w.unit, w.fail = UnderWay{}, nil }()
		k.Run(context.Background())
		return nil
	}
	code, text := w.types()
	if code != 1 || !isThere(w.layout.RecordFile()) {
		t.Errorf("exit code %d, and the record is there: %v", code, isThere(w.layout.RecordFile()))
	}
	w.says(text, endedAtOnce, "It wasn't finished.")
	saysNot(t, errors.New(text), "without saying")
}

// Every screen of a session is one that a test here makes.
func TestSession_Screens(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "screens", "session-*"))
	must(t, err)
	tests, err := os.ReadFile("session_test.go")
	must(t, err)
	if len(files) < 20 {
		t.Errorf("only %d screens", len(files))
	}
	for _, f := range files {
		if !strings.Contains(string(tests), `"`+filepath.Base(f)+`"`) {
			t.Errorf("%s is no session's screen", f)
		}
	}
}

// ---- systemd's part ----

func TestSession_Systemd(t *testing.T) {
	const ask = "/usr/bin/systemctl show --property=ActiveState --property=MainPID --property=Description -- hops-install.service"
	b := newBox(t)
	b.answers[ask] = said{"ActiveState=inactive\nMainPID=0\nDescription=hops-install.service\n", 0}
	folder := "/opt/.hops-install-" + aRun
	const version = "/usr/bin/systemd-run --version"
	begins := "/usr/bin/systemd-run --quiet --collect --no-ask-password --unit=hops-install.service --description=HOPS is being installed or upgraded (run " + aRun + ")"
	rest := " --property=KillMode=mixed -- " + folder + "/hops install-work " + folder
	for says, exec := range map[string]bool{"systemd 239 (239-82.el8)\n+PAM": false, "systemd 240\n": true, "what?": false} {
		b.answers[version], b.ran = said{says, 0}, nil
		must(t, b.CanBegin())
		must(t, b.Begin(folder, aRun))
		want := begins + rest
		if exec {
			want = begins + " --service-type=exec" + rest
		}
		if got := b.ran[len(b.ran)-1]; got != want {
			t.Errorf("with %q:\n%s, want\n%s", says, got, want)
		}
	}
	b.answers[version] = said{"systemd 232\n+PAM", 0}
	if err := b.CanBegin(); err == nil || !strings.Contains(err.Error(), "systemd 232") || !strings.Contains(err.Error(), "236") {
		t.Errorf("%v", err)
	}
	b.answers[version], b.ran = said{"systemd 255 (255.4-1ubuntu8)\n+PAM", 0}, nil
	must(t, b.Begin(folder, aRun))
	b.commands(t, version, "/usr/bin/systemd-run --quiet --collect --no-ask-password --unit=hops-install.service --description=HOPS is being installed or upgraded (run "+aRun+
		") --service-type=exec --property=KillMode=mixed -- "+folder+"/hops install-work "+folder)
	if u, err := b.UnderWay(); u.On || err != nil {
		t.Errorf("%+v, %v", u, err)
	}
	if err := b.Interrupt(); !errors.Is(err, errEnded) || len(b.signals) != 0 {
		t.Errorf("%v, %q", err, b.signals)
	}
	b.answers[ask] = said{"ActiveState=activating\nMainPID=0\nDescription=" + workTitle(aRun) + "\n", 0}
	if err := b.Interrupt(); err == nil || errors.Is(err, errEnded) { // it is there, and nobody could be told
		t.Errorf("%v", err)
	}
	b.answers[ask] = said{"ActiveState=active\nMainPID=4000\nDescription=HOPS is being installed or upgraded (run " + aRun + ")\n", 0}
	if u, err := b.UnderWay(); u != (UnderWay{true, 4000, aRun}) || err != nil {
		t.Errorf("%+v, %v", u, err)
	}
	b.running[4000] = hopsfind.Install{PID: 4000}
	if err := b.Interrupt(); err != nil || len(b.signals) != 1 || b.signals[0] != "4000 interrupt" {
		t.Errorf("%v, %q", err, b.signals)
	}
	for _, bad := range []said{{"Failed to connect to bus", 1}, {"", 0}, {"ActiveState=what\nMainPID=0\nDescription=\n", 0}, {"ActiveState=active\nMainPID=x\nDescription=\n", 0}} {
		b.answers[ask] = bad
		if u, err := b.UnderWay(); err == nil || u.On {
			t.Errorf("systemd says %+v: %+v, %v", bad, u, err)
		}
		if err := b.Interrupt(); err == nil {
			t.Errorf("systemd says %+v, and it was told to stop", bad)
		}
	}
	b.missing["systemd-run"] = true
	for _, err := range []error{b.Begin(folder, aRun), b.CanBegin()} {
		if err == nil || !strings.Contains(err.Error(), "systemd-run") {
			t.Errorf("%v", err)
		}
	}
}
