//go:build linux

package selfinstall

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"unicode/utf8"
)

// window is a terminal on a computer of a test, in which `hops install` is typed.
type window struct {
	*trial
	screen  strings.Builder
	answers []string // what is typed at each question; "^C" is Ctrl+C, and after the last one the input ends
	early   []string // what was typed before anything was asked
	closed  bool
	signals chan os.Signal // it isn't buffered: what is sent has arrived
	none    bool           // there is no terminal
	command *Command
}

func newWindow(t *testing.T, kind string, answers ...string) *window {
	t.Helper()
	inLondon(t)
	quick(t)
	w := &window{trial: newTrial(t, kindOf(t, kind)), answers: answers, signals: make(chan os.Signal)}
	must(t, os.MkdirAll(filepath.Dir(w.layout.LogFile()), 0o755))
	was := wide
	t.Cleanup(func() { wide = was })
	wide = func(text string) int { return utf8.RuneCountInString(w.clean(text)) }
	return w
}

func (w *window) clean(s string) string { return strings.ReplaceAll(s, w.layout.Root, "") }

func (w *window) Write(b []byte) (int, error) {
	if w.closed {
		return 0, syscall.EIO
	}
	return w.screen.Write(b)
}

func (w *window) Forget() error { w.early = nil; return nil }

func (w *window) ReadLine() (string, error) {
	w.answers, w.early = append(w.early, w.answers...), nil
	if len(w.answers) == 0 {
		return "", io.EOF
	}
	next := w.answers[0]
	w.answers = w.answers[1:]
	if next == "^C" {
		w.signals <- os.Interrupt
		select {} // nothing is typed any more
	}
	w.screen.WriteString(next + "\n") // as the terminal shows it
	return next, nil
}

// ends types the command, and checks its exit code, whether anything was changed, and what the window shows: all of it, when that
// is in testdata/screens under this name, or only some of it.
func (w *window) ends(name string, want int, changed bool, says ...string) {
	w.t.Helper()
	before := w.state()
	w.screen.Reset()
	c := &Command{Sys: w.sys(), Search: w.search(w.with.Program), Layout: w.layout, Options: w.with.Options, Version: "3.2.0", Address: "192.0.2.10",
		Line: "sudo /home/sam/hops install", Terminal: w, Out: &w.screen, Signals: w.signals}
	if w.mac != nil {
		c.Line = "sudo /Users/sam/Downloads/hops install"
	}
	if w.none {
		c.Terminal = nil
	}
	code := -1
	w.doing(false, func(context.Context) Outcome { code = c.Run(); return Outcome{} })
	if c.log != nil {
		must(w.t, c.log.Close()) // which the end of the program does
	}
	w.breaches = slices.DeleteFunc(w.breaches, func(b string) bool { return strings.Contains(b, "but: the data has") }) // see TestCommand_FinishesCopyFirst
	w.fails(name)
	if code != want {
		w.t.Errorf("%s: exit code %d, want %d", name, code, want)
	}
	if d := difference(w.state(), before, true); (d != "") != changed {
		w.t.Errorf("%s: changed: %q", name, d)
	}
	text := w.clean(w.screen.String())
	if len(says) == 0 {
		w.shownAs("command-"+name+".txt", text)
	}
	for _, s := range says {
		if !strings.Contains(flat(text), s) {
			w.t.Errorf("%s: %q isn't in:\n%s", name, s, text)
		}
	}
}

func (w *window) log(name string) string {
	b, err := os.ReadFile(name)
	must(w.t, err)
	return w.clean(string(b))
}

func TestCommand_Moves(t *testing.T) {
	w := newWindow(t, "move", "y")
	file := w.layout.LogFile()
	put(t, filepath.Dir(file), filepath.Base(file), "the run before", 0o600, longAgo)
	w.ends("move", exitOK, true, "Go ahead? [y/N] y The work begins.", "HOPS 3.2.0 is installed and running, with all your data.")
	_, begun, _ := strings.Cut(w.clean(w.screen.String()), "[y/N] y\n")
	log := w.log(file)
	if !strings.HasSuffix(log, strings.TrimLeft(begun, "\n")) || !strings.HasPrefix(log, "27 December 2026 at 14:05: HOPS 3.2.0, move\n") || w.log(file+".1") != "the run before" {
		t.Errorf("the log is:\n%s", log)
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v, %v", info.Mode(), err)
	}
	w.ends("nothing to do", exitOK, false, "so nothing was changed.") // the same line again
	if w.log(file) != log {
		t.Error("the log of a run that did nothing took the place of the one before")
	}
}

func TestCommand_Answers(t *testing.T) {
	newWindow(t, "move", "n").ends("no", exitNot, false, "[y/N] n Nothing was changed. To run this command again, type: "+theLine)
	w := newWindow(t, "move", "")
	w.early = []string{"y"} // which was no answer to this
	w.ends("enter", exitNot, false, "[y/N] Nothing was changed.")
	newWindow(t, "move").ends("no answer", exitNot, false, "There was no answer. Nothing was changed.")
	newWindow(t, "move", "^C").ends("Ctrl+C before", exitStopped, false, "Stopped. Nothing was changed.")

	w = newWindow(t, "move")
	w.onHit = func(string) { w.onHit = nil; w.signals <- os.Interrupt } // while it still looks
	w.ends("Ctrl+C at once", exitStopped, false, "Stopped. Nothing was changed.")

	w = newWindow(t, "move", "9", "2", "yes")
	w.samsOther()
	w.ends("number", exitOK, true, "There is no number 9 in the list.", "Found HOPS 3.1.0 in /home/sam/HOPS It runs", "Go ahead? [y/N] yes The work begins.")
	w = newWindow(t, "move", "q")
	w.samsOther()
	w.ends("no number", exitNot, false, "or q to stop. q Nothing was changed.")
}

// A HOPS that a window closed in the middle left off stays off when the answer is no: that is said, with the line that starts it again.
func TestCommand_AnswersWithHOPSOff(t *testing.T) {
	off := func(kind string) *window {
		w := newWindow(t, kind, "n")
		if delete(w.runs, w.layout.Service()); w.mac != nil {
			delete(w.mac.loaded, oursJob)
			w.mac.off[oursJob] = true
			return w
		}
		w.service(ourService).Boot = false
		return w
	}
	const says = "Nothing was changed. Your HOPS was off already, and it won't start with this computer either. To start it, now and whenever this computer starts, type: "
	off("upgrade").ends("off", exitNot, false, says+"sudo systemctl enable --now hops To run this command again, type: "+theLine)
	off("mac: upgrade").ends("off on a Mac", exitNot, false, says+"sudo launchctl enable system/lan.hops.server && { sudo launchctl print system/lan.hops.server >/dev/null 2>&1 || sudo launchctl bootstrap system /Library/LaunchDaemons/lan.hops.server.plist; } && sudo launchctl kickstart system/lan.hops.server To run this command again, type: ")

	const asEver = "[y/N] n Nothing was changed. To run this command again, type: "
	newWindow(t, "upgrade", "n").ends("it runs", exitNot, false, asEver+theLine)
	newWindow(t, "mac: upgrade", "n").ends("it runs on a Mac", exitNot, false, asEver)
	w := off("upgrade")
	w.service(ourService).Boot = true
	w.ends("off until the computer starts", exitNot, false, asEver+theLine)
}

// samsOther is one more HOPS, that runs and isn't in the way of the first.
func (w *window) samsOther() {
	data := w.data("/srv/hops/data", "3.1.0", samID)
	w.unit("dashboards.service", w.program("/srv/hops/hops", "3.1.0", samID), data, "sam")
	w.service("dashboards.service").Boot = false
	w.runs["dashboards.service"].PID = 903
}

func TestCommand_NoTerminal(t *testing.T) {
	w := newWindow(t, "fresh")
	w.none = true
	w.ends("no terminal, new", exitOK, true, "HOPS 3.2.0 is installed and running.")
	w = newWindow(t, "move")
	w.none = true
	w.ends("no terminal, move", exitNot, false, "there is nobody here to give it")
}

// A computer without sudo is a container where the admin is root: every line to type is without it.
func TestCommand_NoSudo(t *testing.T) {
	for _, sudo := range []bool{true, false} {
		with := func(line string) string {
			if sudo {
				return line
			}
			return strings.ReplaceAll(line, "sudo ", "")
		}
		start := func(kind string, answers ...string) *window {
			w := newWindow(t, kind, answers...)
			w.noSudo = !sudo
			return w
		}
		start("move", "n").ends("no", exitNot, false, "To run this command again, type: "+with(theLine))

		w := start("upgrade")
		w.samsByHand() // a 2nd HOPS, whose way the 1st is in
		w.with.Options.From = w.path("/home/sam/hops/data")
		w.ends("steps", exitNot, false, "keep it from starting again: "+with("sudo systemctl disable --now hops.service"), with("| sudo bash -s -- "), with("sudo mv -i /etc/"))

		w = start("upgrade", "y")
		w.bad["3.2.0"], w.bad["3.1.0"] = "dies", "silent"
		w.ends("a run that failed", exitNot, true, with("sudo journalctl -u hops -n 50"), with("sudo cat /opt/hops/failed-start.log"))
		if text := w.log(w.layout.LogFile()); strings.Contains(text, "sudo ") != sudo {
			t.Errorf("sudo %v, and the log is:\n%s", sudo, text)
		}
	}
	// Whoever isn't root is told what gives them the rights, also when it can't be seen here.
	w := newWindow(t, "move")
	w.notRoot, w.noSudo = true, true
	w.ends("not root", exitNot, false, "sudo /home/sam/hops install")
}

// No screen keeps a sudo on a computer without it, and nothing else of them changes.
func TestWithoutSudo_Screens(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "screens", "*.txt"))
	must(t, err)
	changed := 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		must(t, err)
		text := withoutSudo(string(b))
		if strings.Contains(strings.ReplaceAll(flat(text), "without sudo", ""), "sudo") {
			t.Errorf("%s still has sudo in it:\n%s", f, text)
		}
		if flat(text) != strings.ReplaceAll(flat(string(b)), "sudo ", "") {
			t.Errorf("%s has changed in another way:\n%s", f, text)
		}
		if text != string(b) {
			changed++
		}
	}
	if changed < 60 {
		t.Errorf("only %d screens have it", changed)
	}
}

// Once the new HOPS works, Ctrl+C is told so: nothing is put back any more.
func TestCommand_StoppedAtTheEnd(t *testing.T) {
	w := newWindow(t, "other data in place", "y")
	w.onHit = func(name string) {
		if name == "Private" { // the tidying up, for this kind
			w.signals <- os.Interrupt
			w.signals <- os.Interrupt
			w.signals <- syscall.SIGHUP
		}
	}
	w.ends("ctrl-c-at-the-end", exitOK, true)
}

// Ctrl+C while the work goes on puts everything back, and pressing it again doesn't cut that short.
func TestCommand_StoppedMeanwhile(t *testing.T) {
	w := newWindow(t, "move", "y")
	w.onHit = func(name string) {
		if name == "CopyTree" || name == "RemoveAccount" {
			w.signals <- os.Interrupt
			w.signals <- syscall.SIGHUP // has arrived when what the one before does is done
		}
	}
	w.ends("ctrl-c-during", exitNot, false)
}

// The window is closed, or the connection lost: the work goes on to its end, and the log says how it ended.
func TestCommand_WindowGone(t *testing.T) {
	w := newWindow(t, "upgrade", "y")
	w.onHit = func(name string) {
		if name == "Stop" {
			w.closed = true
			w.signals <- syscall.SIGHUP
			w.signals <- syscall.SIGPIPE
		}
	}
	w.ends("window gone", exitOK, true, "Stopping your HOPS 3.1.0.")
	if log := w.log(w.layout.LogFile()); !strings.Contains(log, "HOPS 3.2.0 is installed and running") || w.finished() != "" {
		t.Errorf("%s; the log is:\n%s", w.finished(), log)
	}
}

func TestCommand_StillRunning(t *testing.T) {
	w := newWindow(t, "move", "y")
	file := w.layout.LogFile()
	put(t, filepath.Dir(file), filepath.Base(file), "the other run", 0o600, longAgo)
	other, err := os.Open(file)
	must(t, err)
	must(t, lockFile(other))
	w.ends("still-running", exitNot, false)
	if w.log(file) != "the other run" {
		t.Error("the log of the other run was taken")
	}
	must(t, other.Close())
	w.ends("ended", exitOK, true, "HOPS 3.2.0 is installed and running")
}

func TestCommand_NoLog(t *testing.T) {
	w := newWindow(t, "move", "y")
	create := do.Create
	do.Create = func(file string) (*os.File, error) {
		if file == w.layout.LogFile() {
			return nil, &os.PathError{Op: "open", Path: file, Err: syscall.EROFS}
		}
		return create(file)
	}
	w.ends("no-log", exitNot, false)
}

func TestCommand_StepFails(t *testing.T) {
	w := newWindow(t, "upgrade", "y")
	w.bad["3.2.0"] = "dies"
	w.ends("step fails", exitNot, true, "it didn't work, so it was taken out again", "back as it was, with all your data, and it is running")
	if wrong := w.asBefore(); wrong != "" { // but for the log of the HOPS that didn't work
		t.Errorf("not as before: %s", wrong)
	}
}

// A data folder is made complete first; then the command looks again, and asks. Until then, the service that is there does start
// with the computer.
func TestCommand_FinishesCopyFirst(t *testing.T) {
	half := func(answer string) *window {
		w := newWindow(t, "upgrade", answer)
		put(t, filepath.Join(w.layout.Data(), workCopying), "new/hops.db", "half", 0o600, longAgo)
		return w
	}
	half("y").ends("copy finished", exitOK, true, "is complete again", "HOPS 3.2.0 is installed and running")
	half("^C").ends("copy-finished-and-stopped", exitNot, true)
}
