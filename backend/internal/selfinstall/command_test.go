//go:build linux

package selfinstall

import (
	"cmp"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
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
	for _, typed := range []string{"y", "0", "-1", "hops"} {
		w = newWindow(t, "move", typed, "q")
		w.samsOther()
		w.ends("typed "+typed, exitNot, false, typed+" Found 2 copies", "That isn't a number in the list. Type a number from 1 to 2, or q to stop. q Nothing was changed.")
	}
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
	// Whoever types the line that starts a HOPS that ran as root has to be root, which is so already where there is no sudo.
	for noSudo, says := range map[bool]string{false: "To start it, type sudo -i and press Enter, then type: cd /home/sam/hops && ", true: "To start it, type: cd /home/sam/hops && "} {
		w := newWindow(t, "by hand", "y")
		w.asRoot()
		w.bad["3.2.0"], w.noSudo = "dies", noSudo
		w.ends("as root", exitNot, true, says)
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

// The last thing that is waited for is the new HOPS's answer. Ctrl+C while that is on its way puts everything back too, as it says.
func TestCommand_StoppedAtTheLastAnswer(t *testing.T) {
	for _, last := range []string{"Health", "Listens"} {
		w := newWindow(t, "move", "y")
		started := false
		w.onHit = func(name string) {
			started = started || name == "Start"
			if started && name == last {
				w.onHit = nil
				w.signals <- os.Interrupt
				w.signals <- syscall.SIGHUP
			}
		}
		w.ends(last, exitNot, false, "Stopping. Everything is put back first", "Stopped, as you asked", "HOPS 3.1.0 is back as it was, with all your data, and it is running")
		if text := flat(w.screen.String()); strings.Contains(text, "installed and running") {
			t.Errorf("%s: it was stopped, and says that it worked:\n%s", last, text)
		}
	}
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

// retyped has the options of the last line on the screen that runs this command again, as a shell takes them.
func (w *window) retyped() {
	w.t.Helper()
	line := ""
	for one := range strings.Lines(w.screen.String()) {
		if strings.Contains(one, "curl -fsSL ") {
			line = one
		}
	}
	_, options, _ := strings.Cut(line, " | sudo bash")
	out, err := exec.Command("bash", "-c", `printf '%s\n' `+strings.TrimPrefix(options, " -s --")).Output() // #nosec G204 -- the line under test
	must(w.t, err)
	words := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	var o Options
	for i := 0; i < len(words); i++ {
		switch words[i] {
		case "":
		case "--yes":
			o.Yes = true
		case "--from":
			i++
			o.From = words[i]
		case "--host":
			i++
			o.Host = words[i]
		default:
			w.t.Fatalf("%q in the line %q", words[i], line)
		}
	}
	w.with.Options = o
}

// A HOPS that was started by hand is off after a run that failed or was stopped, and nothing on the computer points at it any more. The line to
// try again, typed as it is, finds the same HOPS all the same, and installs with its data.
func TestCommand_TriesAgain(t *testing.T) {
	stopped := func(w *window) {
		w.onHit = func(name string) {
			if name == "CopyTree" {
				w.onHit = nil
				w.signals <- os.Interrupt
				w.signals <- syscall.SIGHUP // has arrived when what the one before does is done
			}
		}
	}
	dies := func(w *window) { w.bad["3.2.0"] = "dies" }
	for _, c := range []struct {
		name, kind string
		do         func(w *window)
		data       string // of the old HOPS
		line       string // how it ends
	}{
		{"it failed", "by hand", dies, "/home/sam/hops/data", "| sudo bash -s -- --host 192.0.2.7 --from /home/sam/hops/data The line has --host 192.0.2.7 because your old HOPS is started with that."},
		{"it was stopped", "by hand", stopped, "/home/sam/hops/data", "| sudo bash -s -- --host 192.0.2.7 --from /home/sam/hops/data"},
		{"its data was in the standard place", "program elsewhere", dies, "/var/lib/hops", "| sudo bash -s -- --host 192.0.2.7 --from /var/lib/hops"},
		{"something started it again", "by hand", func(w *window) {
			w.onHit = func(name string) {
				if name == "WriteUnit" {
					w.onHit = nil
					in := *w.p.Old
					in.PID, in.StartedBy = 4242, "cron.service"
					w.begin("4242", in)
				}
			}
		}, "/home/sam/hops/data", "| sudo bash -s -- --host 192.0.2.7 --from /home/sam/hops/data The line has --host"},
		{"with --yes", "by hand", func(w *window) { dies(w); w.with.Options.Yes = true }, "/home/sam/hops/data", "--from /home/sam/hops/data --yes"},
		{"with another --host", "by hand", func(w *window) { dies(w); w.with.Options.Host = "192.0.2.8" }, "/home/sam/hops/data", "| sudo bash -s -- --host 192.0.2.8 --from /home/sam/hops/data"},
		{"on a Mac", "mac: by hand", dies, "/Users/sam/hops/data", "| sudo bash -s -- --from /Users/sam/hops/data"},
		{"on a Mac, stopped", "mac: by hand", stopped, "/Users/sam/hops/data", "| sudo bash -s -- --from /Users/sam/hops/data"},
		{"on a Mac, a folder to quote", "mac: fresh", func(w *window) {
			data := w.data("/Users/sam/sam's own/data", "3.1.0", samID)
			w.begin("903", hopsfind.Install{Program: w.program("/Users/sam/hops/hops", "3.1.0", samID), Args: []string{"--data", data}, Dir: w.path("/Users/sam/hops"), DataDir: data,
				PID: 903, Kind: hopsfind.ByHand, User: "sam"})
			dies(w)
		}, "/Users/sam/sam's own/data", `| sudo bash -s -- --from '/Users/sam/sam'\''s own/data'`},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWindow(t, c.kind, "y", "y")
			c.do(w)
			w.ends(c.name, exitNot, true, c.line)
			if c.name == "with another --host" && strings.Contains(flat(w.screen.String()), "The line has --host") {
				t.Errorf("why it has a --host that was typed:\n%s", w.screen.String())
			}
			w.bad["3.2.0"], w.onHit = "", nil
			delete(w.runs, "4242") // as the steps say
			for name := range w.runs {
				t.Fatalf("%s still runs", name)
			}
			w.retyped()
			found := "Found HOPS data in " + c.data + ", the folder given with --from"
			if c.data == "/var/lib/hops" {
				found = "Found your HOPS data in /var/lib/hops"
			}
			w.ends(c.name+", again", exitOK, true, found, "HOPS 3.2.0 is installed and running, with all your data.")
			if b := w.database(w.layout.Data()); !strings.HasSuffix(b, ":dashboards") {
				t.Errorf("the data isn't the old one's: %q", b)
			}
		})
	}
}

// The computer goes off in the middle, and the old HOPS was started by hand: nothing on the computer points at that one any more. The line for this,
// given as the work begins, leads to its data all the same, and never to a new HOPS without it.
func TestCommand_OffInTheMiddle(t *testing.T) {
	for _, c := range []struct{ kind, line, data, log string }{
		{"by hand", theLine + " -s -- --host 192.0.2.7 --from /home/sam/hops/data The line has --host 192.0.2.7 because your old HOPS is started with that. So the new one keeps answering only on that address.",
			"/home/sam/hops/data", "/var/log/hops-install.log"},
		{"mac: by hand", theLine + " -s -- --from /Users/sam/hops/data Getting", "/Users/sam/hops/data", "/Library/Logs/HOPS/install.log"},
	} {
		w := newWindow(t, c.kind, "y")
		w.ends(c.kind, exitOK, true, "press Ctrl+C. All that is shown here is also written in "+c.log+" If this computer goes off or restarts before the end, type this, as a HOPS that you start yourself "+
			"is only found while it runs: "+c.line)
		ends := map[string]int{}
		for at := 1; ; at += 5 {
			w := newWindow(t, c.kind, "y")
			w.at, w.how = at, "cut"
			w.run(false)
			if !w.isCut {
				break
			}
			w.at, w.how = 0, ""
			w.reboot()
			w.screen.WriteString((&Command{Layout: w.layout}).begins(w.p))
			w.retyped()
			before := w.state()
			w.screen.Reset()
			again := &Command{Sys: w.sys(), Search: w.search(w.with.Program), Layout: w.layout, Options: w.with.Options, Version: "3.2.0", Address: "192.0.2.10", Terminal: w, Out: &w.screen, Signals: w.signals}
			code := -1
			w.doing(false, func(context.Context) Outcome { code = again.Run(); return Outcome{} })
			if again.log != nil {
				must(t, again.log.Close())
			}
			w.fails(c.kind)
			text := flat(w.clean(w.screen.String()))
			switch {
			case code == exitOK && strings.HasSuffix(w.database(w.layout.Data()), ":dashboards"):
				ends["installed with its data"]++
			case code == exitNot && strings.Contains(text, "Another HOPS is in the way") && strings.Contains(text, "--from "+c.data) && difference(w.state(), before, true) == "":
				ends["says what to do first"]++
			default:
				t.Fatalf("%s, off at %d: exit code %d\n%s", c.kind, at, code, w.clean(w.screen.String()))
			}
		}
		t.Logf("%s: %v", c.kind, ends)
	}
	for kind, log := range map[string]string{"move": "/var/log/hops-install.log", "fresh": "/var/log/hops-install.log", "mac: job": "/Library/Logs/HOPS/install.log"} {
		newWindow(t, kind, "y").ends(kind+", as ever", exitOK, true, "press Ctrl+C. If this computer goes off or restarts before the end, type the same command again. All that is shown here is also written in "+log+" Getting")
	}
}

// Whoever went back to the old HOPS, as the guide says, and types the command again is asked which one to upgrade: the new one is still in its place, off,
// and the old one, which runs, has the port that both are set to. Each line that is given leads to its own HOPS.
func TestCommand_AfterGoingBack(t *testing.T) {
	for _, c := range []struct{ kind, old, new, off, data, newData string }{
		{"by hand", "HOPS 3.1.0 in /home/sam/hops", "HOPS 3.2.0 in /opt/hops", "It is the service hops, which isn't running", "/home/sam/hops/data", "/var/lib/hops"},
		{"another service hops", "HOPS 3.1.0 in /srv/hops", "HOPS 3.2.0 in /opt/hops", "It is the service hops, which isn't running", "/srv/hops/data", "/var/lib/hops"},
		{"mac: job", "HOPS 3.1.0 in /Users/sam/hops", "HOPS 3.2.0 in /Library/Application Support/HOPS", "It is the service lan.hops.server, which isn't running", "/Users/sam/hops/data",
			"'/Library/Application Support/HOPS/data'"},
	} {
		t.Run(c.kind, func(t *testing.T) {
			back := func() *window {
				w := newWindow(t, c.kind, "y")
				old := *w.p.Old
				w.ends("the upgrade", exitOK, true, "HOPS 3.2.0 is installed and running, with all your data.")
				w.goBack(old)
				return w
			}
			w := back()
			w.answers = []string{"q"}
			w.ends("which one", exitNot, false, "Found 2 copies of HOPS on this computer:", c.old, "Its data is in "+c.data, c.new+" "+c.off, "Which one do you want to upgrade?")
			if text := flat(w.screen.String()); strings.Contains(text, "nother program") {
				t.Errorf("the old HOPS is called another program:\n%s", text)
			}
			w.none = true
			w.ends("nobody to ask", exitNot, false, "Type the line of the one you want:", " --from "+c.data+" ", " --from "+c.newData+" ")
			w.none = false

			w.with.Options.From = w.path(c.data)
			w.ends("the old one", exitNot, false, "Another HOPS is in the way: "+c.new+". "+c.off, "sudo mv -i ", "To upgrade the one in ", "--from "+c.data)
			must(t, os.Rename(w.layout.Unit(), w.layout.Unit()+".old")) // as it says
			clear(w.ports)                                              // the program there is stopped by the command itself
			w.answers = []string{"y"}
			w.ends("the old one, again", exitOK, true, "Found "+c.old, "HOPS 3.2.0 is installed and running, with all your data.")

			w = back()
			w.with.Options.From = w.path(strings.Trim(c.newData, "'"))
			w.ends("the new one", exitNot, false, "Another HOPS is in the way: "+c.old, "The new HOPS needs port 8080, which that one uses. Nothing was changed.", "--from "+c.newData)
			if w.mac != nil { // as it says
				w.mac.types("sudo launchctl disable system/com.example.dash; sudo launchctl bootout system/com.example.dash")
			} else {
				clear(w.runs)
				clear(w.ports)
			}
			w.answers = []string{"y"}
			w.ends("the new one, again", exitOK, true, "Found "+c.new, "HOPS 3.2.0 works again, with all your data.")

			if w.mac != nil {
				return
			}
			w = back() // on Linux, the guide has the new service taken away too: then only the old HOPS is left to find
			must(t, os.Remove(w.layout.Unit()))
			clear(w.ports)
			w.answers = []string{"y"}
			w.ends("without the new service", exitOK, true, "Found "+c.old, "HOPS 3.2.0 is installed and running, with all your data.")
		})
	}
}

// goBack turns the new HOPS off and starts the old one, as the guide says.
func (w *window) goBack(old hopsfind.Install) {
	w.t.Helper()
	if w.mac != nil {
		w.mac.types("sudo launchctl disable system/lan.hops.server; sudo launchctl bootout system/lan.hops.server")
		w.mac.types("sudo launchctl enable system/com.example.dash; sudo launchctl bootstrap system /Library/LaunchDaemons/com.example.dash.plist")
	} else {
		delete(w.runs, ourService)
		w.service(ourService).Boot = false
		w.begin(cmp.Or(old.Service, "903"), old)
		w.ports[8080] = `"hops" (process ` + strconv.Itoa(old.PID) + ")"
	}
	if len(w.runs) != 1 {
		w.t.Fatalf("after going back, %d run", len(w.runs))
	}
}

// A HOPS that is found again by itself, a service or one that wasn't stopped, needs no more than the line that was typed.
func TestCommand_TriesAgainAsTyped(t *testing.T) {
	for _, c := range []struct {
		kind string
		do   func(w *window)
	}{
		{"move", func(w *window) { w.bad["3.2.0"] = "dies" }},
		{"mac: job", func(w *window) { w.bad["3.2.0"] = "dies" }},
		{"by hand", func(w *window) { // it fails before the old one is stopped
			w.onHit = func(name string) {
				if name == "Account" {
					w.onHit = nil
					w.signals <- os.Interrupt
					w.signals <- syscall.SIGHUP
				}
			}
		}},
	} {
		w := newWindow(t, c.kind, "y")
		c.do(w)
		w.ends(c.kind, exitNot, c.kind != "by hand", "To try again, type: curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash")
		if _, end, _ := strings.Cut(flat(w.screen.String()), "To try again, type: "); strings.Contains(end, "--from") {
			t.Errorf("%s: a --from in:\n%s", c.kind, end)
		}
	}
}
