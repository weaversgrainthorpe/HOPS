package selfinstall

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// Terminal is where the admin sits.
type Terminal interface {
	io.Writer
	// ReadLine is what is typed there, without the end of the line. io.EOF: nothing more will be.
	ReadLine() (string, error)
	// Forget drops what was typed there and not read yet: it can't be the answer to a question that is only shown now.
	Forget() error
}

// Front is `hops install` in the terminal: it looks, shows, asks, has the work done outside the terminal's session, and shows how
// far that is.
type Front struct {
	Computer Computer
	Search   hopsfind.Search // Exe is this program
	Layout   Layout
	Options  Options // From is a full path
	Version  string
	Line     string           // this command as it was typed, with sudo before it
	Terminal Terminal         // nil: there is none, and nobody to ask
	Out      io.Writer        // where everything goes when there is no terminal
	Signals  <-chan os.Signal // Ctrl+C, and that the window is closed

	did     bool           // work that was followed in this window has changed something
	reading chan typedLine // a line that is still waited for, after a signal say
	tail    string         // how what was printed ends
	gone    bool           // the terminal is
	looking sync.WaitGroup // for the tests: a look that wasn't waited for
}

// The exit codes of `hops install`.
const (
	exitOK      = 0   // HOPS runs as planned, or there was nothing to do
	exitNot     = 1   // it was refused, answered with no, or it failed
	exitUsage   = 2   // the command was mistyped
	exitStopped = 130 // Ctrl+C before any work was begun, as every shell has it
)

const (
	lookEvery = 250 * time.Millisecond // at the log
	askUnit   = 5 * time.Second        // whether the unit is still there
	silentFor = time.Minute            // before systemd is given up on, when the log says nothing either
	goneLimit = 10 * time.Second       // for the unit to be gone once it has said how it went
	mostTries = 3                      // at what earlier runs left
)

// Run does the whole command, and gives its exit code.
func (f *Front) Run() int {
	if !f.Computer.Root() {
		f.print(notRoot(f.Line))
		return exitNot
	}
	picked := 0
	for {
		now, err := f.Computer.UnderWay()
		if err != nil {
			f.screen(f.cantLook(err))
			return exitNot
		}
		how, exit := "", 0
		if now.On {
			f.screen(alreadyRunning())
			how = f.follow(now.ID, nil, nil)
		} else {
			f.tellLast()
			plan, exit, ready := f.settleOn()
			if !ready {
				return exit
			}
			if plan.Action == ContinueUnfinished {
				if picked++; picked > mostTries {
					f.screen(f.tooOften())
					return exitNot
				}
			}
			how, exit = f.doPlan(plan)
		}
		switch {
		case exit != 0:
			return exit
		case how == endInstalled:
			return exitOK
		case how != endAgain || f.gone:
			return exitNot
		}
		f.Options.Pick = 0 // the list may be another
	}
}

// print writes to the terminal. When that is gone, all that is left to do here is to end.
func (f *Front) print(text string) {
	to := f.Out
	if f.Terminal != nil {
		to = f.Terminal
	}
	if _, err := io.WriteString(to, text); err != nil {
		f.gone = true
	}
	f.tail += text
	f.tail = f.tail[max(0, len(f.tail)-2):]
}

var nothingWas = regexp.MustCompile(`Nothing(\s+)was(\s+)changed\.`)

// screen prints a text with an empty line before it, unless it is the first.
func (f *Front) screen(text string) {
	if f.did { // undoing what an earlier run left, say
		text = nothingWas.ReplaceAllString(text, "Nothing more${1}was${2}changed.")
	}
	switch {
	case f.tail == "" || f.tail == "\n\n":
	case strings.HasSuffix(f.tail, "\n"):
		f.print("\n")
	default:
		f.print("\n\n")
	}
	f.print(text)
}

// errLeft: the admin pressed Ctrl+C, or the window is gone.
var errLeft = errors.New("stopped")

// left is how the command ends on a signal while no work goes on.
func (f *Front) left(sig os.Signal) int {
	if sig != os.Interrupt {
		return exitNot
	}
	f.screen("Stopped. Nothing was changed.\n")
	if f.did {
		return exitNot
	}
	return exitStopped
}

// settleOn looks at this computer, shows what it will do, and asks. ready: that is to be done now.
func (f *Front) settleOn() (p Plan, exit int, ready bool) {
	facts, sig, err := f.look()
	switch {
	case sig != nil:
		return p, f.left(sig), false
	case err != nil:
		f.screen(f.cantLook(err))
		return p, exitNot, false
	}
	for {
		p = Decide(facts, f.Options)
		if p.Action != Refuse && p.Action != Nothing { // nobody is asked for a yes to what can't begin
			if err := f.canBegin(); err != nil {
				f.screen(f.notStarted(err))
				return p, exitNot, false
			}
		}
		if p.Question == "" {
			f.screen(planText(p))
			switch {
			case f.gone, p.Action == Refuse:
				return p, exitNot, false
			case p.Action == Nothing:
				return p, exitOK, false
			}
			return p, exitOK, true
		}
		if p.Action == Choose {
			if exit, chosen := f.choose(planText(p)); !chosen {
				return p, exit, false
			}
			continue
		}
		answer, sig, err := f.ask(planText(p))
		switch {
		case sig != nil:
			return p, f.left(sig), false
		case err != nil || !isYes(answer):
			f.screen(f.notChanged(err != nil))
			return p, exitNot, false
		}
		return p, exitOK, true
	}
}

func isYes(answer string) bool {
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes"
}

// choose has a number typed.
func (f *Front) choose(question string) (exit int, chosen bool) {
	for {
		answer, sig, err := f.ask(question)
		if sig != nil {
			return f.left(sig), false
		}
		answer = strings.ToLower(strings.TrimSpace(answer))
		if err != nil || answer == "" || answer == "q" {
			f.screen(f.notChanged(err != nil))
			return exitNot, false
		}
		if n, err := strconv.Atoi(answer); err == nil && n != 0 {
			f.Options.Pick = n
			return exitOK, true
		}
		question = "That isn't a number. Type a number from the list, or q to stop. "
	}
}

// typedLine is a line from the terminal.
type typedLine struct {
	text string
	err  error
}

// ask shows a question, and waits for a line from the terminal or for a signal.
func (f *Front) ask(question string) (string, os.Signal, error) {
	if err := f.Terminal.Forget(); err != nil {
		f.screen(question)
		return "", nil, err
	}
	f.screen(question)
	if f.reading == nil {
		read := make(chan typedLine, 1)
		f.reading = read
		go func() {
			text, err := f.Terminal.ReadLine()
			read <- typedLine{text, err}
		}()
	}
	select {
	case t := <-f.reading:
		f.reading = nil
		if t.err == nil {
			f.tail = "\n" // which the admin typed
		}
		return t.text, nil, t.err
	case sig := <-f.Signals:
		return "", sig, nil
	}
}

// look gathers the facts. It can take long, on a disk that doesn't answer say, so it isn't waited for after a signal; only a copy
// of somebody's settings is first removed.
func (f *Front) look() (Facts, os.Signal, error) {
	type found struct {
		facts Facts
		err   error
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan found, 1)
	f.looking.Go(func() {
		facts, err := gather(ctx, f.Computer, f.Search, f.Layout, f.Options, f.Version)
		done <- found{facts, err}
	})
	select {
	case all := <-done:
		all.facts.HasTerminal = f.Terminal != nil
		return all.facts, nil, all.err
	case sig := <-f.Signals:
		cancel()
		removed := make(chan struct{})
		go func() {
			privately.Lock()
			defer privately.Unlock()
			close(removed)
		}()
		select {
		case <-removed:
		case <-f.Signals: // once more: that disk doesn't answer
		}
		return Facts{}, sig, nil
	}
}

// ---- what an earlier run left ----

// tellLast shows how the last run ended, if nobody has seen that yet. One that was cut off has a record, which says it.
func (f *Front) tellLast() {
	if err := removeLeftovers(f.Layout); err != nil {
		f.screen(leftoverStays(err))
	}
	log := &logReader{file: f.Layout.LogFile()}
	defer log.close()
	last, err := log.lastRun()
	if err != nil {
		f.screen(lastNotReadable(err, f.Layout.LogFile()))
		return
	}
	if last == nil || last.result == "" || last.shown {
		return
	}
	f.screen(lastRunEnded(last.at) + "\n" + last.result)
	f.wasShown(log)
}

// wasShown notes that a result was shown, once it was written to a terminal.
func (f *Front) wasShown(log *logReader) {
	if f.Terminal == nil || f.gone {
		return
	}
	if err := log.shown(f.Computer.Now()); err != nil {
		f.screen(shownTwice(err))
	}
}

// ---- the work ----

// canBegin looks for what is known to be in the way of any work.
func (f *Front) canBegin() error {
	if err := f.Computer.CanBegin(); err != nil {
		return err
	}
	if err := runsPrograms(f.Layout.ProgramDir()); err != nil { // the new HOPS couldn't be started either
		return err
	}
	_, err := workPlace(f.Layout)
	return err
}

// doPlan has the work done, and follows it. how is how that ended, as the log has it; exit isn't 0 when the admin stopped it before
// it was begun.
func (f *Front) doPlan(p Plan) (how string, exit int) {
	select { // between the answer and now
	case sig := <-f.Signals:
		return endFailed, f.left(sig)
	default:
	}
	id := newID()
	folder, err := makeFolder(f.Computer, f.Layout, id, f.Search.Exe,
		handover{Options: f.Options, Terminal: f.Terminal != nil, Agreed: agreed(p)})
	if err != nil {
		f.screen(f.notStarted(err))
		return endFailed, 0
	}
	// The pipe has to stay open: when it closes, the worker knows that nobody will answer any more.
	pipe := filepath.Join(folder, workAnswers)
	answers, err := os.OpenFile(pipe, os.O_RDWR, 0) // #nosec G304 -- in the unit's own folder
	if err != nil {
		f.screen(f.notStarted(errors.Join(couldnt("open", pipe, err), removeFolder(folder))))
		return endFailed, 0
	}
	err = f.Computer.Begin(folder, id)
	if err != nil {
		now, askErr := f.Computer.UnderWay()
		switch {
		case askErr == nil && now.On && now.ID != id: // another window was quicker
			_ = answers.Close() // nothing was written to it
			if err := removeFolder(folder); err != nil {
				f.screen(leftoverStays(err))
			}
			f.screen(alreadyRunning())
			return f.follow(now.ID, nil, nil), 0
		case askErr == nil && now.On: // it was only slow
			err = nil
		case askErr != nil:
			f.screen(notKnownYet())
		}
	}
	if err == nil {
		f.screen(goesOn())
	}
	return f.follow(id, answers, &begun{folder, err}), 0
}

// begun is what this window began, and whether systemd said that it couldn't.
type begun struct {
	folder string // "" once it is removed
	err    error
}

// follower is one that follows the log.
type follower struct {
	*Front
	log     *logReader
	answers *os.File // nil: this window didn't start the work, or nobody will answer any more
	mine    *begun   // nil: another window began it

	logged   bool   // the log is there
	last     string // what was said last
	result   []string
	question []string // that waits for an answer
	asking   bool
	stopping bool
	how      string // how it ended; "" while it goes on

	unreadable error     // the log is
	trouble    *trouble  // why the worker couldn't begin
	heard      time.Time // when the log last grew, or systemd answered
}

// follow shows how far the run id is, until it has ended, and gives how: one of the 3 ends, or endFailed when it didn't say. mine is
// nil when another window began it.
func (f *Front) follow(id string, answers *os.File, mine *begun) string {
	w := &follower{Front: f, log: &logReader{file: f.Layout.LogFile(), id: id}, answers: answers, mine: mine, heard: f.Computer.Now()}
	defer w.log.close()
	defer w.closeAnswers()
	var asked time.Time // when systemd was
	off := false
	for {
		if !w.signalled() {
			return endFailed
		}
		grew := w.read()
		if grew {
			w.heard = f.Computer.Now()
		}
		switch {
		case w.how != "":
			return w.ended(id)
		case f.gone:
			return endFailed
		case w.asking && w.question != nil && !w.askHere():
			return endFailed
		case off && !grew: // all that it wrote was read, and there is no end in it
			if !w.logged && mine != nil && mine.err != nil && mine.folder != "" {
				// systemd may still get to it. Without its folder it can do nothing: then what it says is the last word.
				w.removeFolder()
				mine.folder, off, asked = "", false, time.Time{}
				continue
			}
			w.trouble = w.whatTrouble()
			w.removeFolder()
			f.screen(w.lost())
			return endFailed
		}
		if now := f.Computer.Now(); !off && !grew && now.Sub(asked) >= askUnit {
			asked = now
			switch unit, err := f.Computer.UnderWay(); {
			case err == nil:
				w.heard, off = now, !unit.On || unit.ID != id
			case now.Sub(w.heard) >= silentFor: // the folder stays: the work may still need it, and a later run removes it
				f.screen(f.cantFollow(err))
				return endFailed
			}
			if off {
				continue // what it wrote last may only be there now
			}
		}
		if !grew {
			f.Computer.Sleep(lookEvery)
		}
	}
}

// ended shows how the run ended, as it says itself.
func (w *follower) ended(id string) string {
	result := strings.Join(w.result, "\n") + "\n"
	w.screen(result)
	w.did = w.did || !nothingWas.MatchString(result)
	w.wasShown(w.log)
	w.untilGone(id)
	w.removeFolder()
	if w.how == endAgain && w.stopping { // it had ended before it could be told
		w.screen(stoppedAfter(w.again()))
		return endFailed
	}
	return w.how
}

// removeFolder removes the unit's folder, once the unit is gone. The worker has, unless it never got that far.
func (w *follower) removeFolder() {
	if w.mine == nil || w.mine.folder == "" {
		return
	}
	if err := removeFolder(w.mine.folder); err != nil {
		w.screen(leftoverStays(err))
	}
}

func (w *follower) whatTrouble() *trouble {
	if w.mine == nil || w.mine.folder == "" {
		return nil
	}
	return troubleIn(w.mine.folder)
}

// read takes in what the log has more now.
func (w *follower) read() (grew bool) {
	lines, err := w.log.next()
	if err != nil {
		if w.unreadable == nil {
			w.print(cantReadLog(err, w.Layout.LogFile()))
		}
		w.unreadable = err
		return false
	}
	for _, l := range lines {
		switch l.mark {
		case markSaid:
			w.print(l.text + "\n")
			w.last = l.text
		case markResult:
			w.result = append(w.result, l.text)
		case markAsk:
			w.question = append(w.question, l.text)
		case markOwn:
			switch how, ended := strings.CutPrefix(l.text, ownEnded); {
			case ended:
				w.how = how
			case l.text == ownAsks:
				w.asking = true
			case l.text == ownAnswered:
				w.asking, w.question = false, nil
			}
		}
	}
	w.logged = w.logged || len(lines) > 0
	return len(lines) > 0
}

func (w *follower) closeAnswers() {
	if w.answers != nil {
		_ = w.answers.Close() // to the worker, this says that nobody answers
		w.answers = nil
	}
}

// askHere has the worker's question answered in this window, when the work was started here. false: the window is gone.
func (w *follower) askHere() bool {
	question := strings.Join(w.question, "\n")
	w.question = nil // once
	if w.answers == nil {
		w.screen(askedElsewhere(question))
		return true
	}
	answer, sig, err := w.ask(question + " ")
	switch {
	case sig == os.Interrupt:
		w.print("\n") // the answer's line
		w.closeAnswers()
		w.stop()
		return true
	case sig != nil:
		return false
	case err != nil:
		w.print("\n")
		w.closeAnswers()
		return true
	}
	text := "no\n"
	if isYes(answer) {
		text = "yes\n"
	}
	if _, err := w.answers.WriteString(text); err != nil {
		w.print(answerLost(err))
		w.closeAnswers()
	}
	return true
}

// signalled looks whether there was a signal. false: the window is gone, so only this program ends.
func (w *follower) signalled() bool {
	select {
	case sig := <-w.Signals:
		if sig != os.Interrupt {
			return false
		}
		w.stop()
	default:
	}
	return true
}

// stop has the work stopped, and goes on following it: that is the only way to see how it ends. Only the work itself knows whether
// anything is put back, and says so. Whatever comes of it, this command begins nothing new after it.
func (w *follower) stop() {
	again := w.stopping
	w.stopping = true
	switch err := w.Computer.Interrupt(); {
	case errors.Is(err, errEnded):
		w.print("The work had just ended, so there was nothing left to stop.\n")
	case err != nil:
		w.print(cantStop(err))
	case again:
		w.print("It is still stopping. That can't be cut short.\n")
	default:
		w.print("Stopping. The last lines will say how HOPS is then.\n")
	}
}

// untilGone waits a little for the unit to be gone, so that the next one can begin.
func (w *follower) untilGone(id string) {
	for from := w.Computer.Now(); w.Computer.Now().Sub(from) < goneLimit; w.Computer.Sleep(lookEvery) {
		if unit, err := w.Computer.UnderWay(); err != nil || !unit.On || unit.ID != id {
			return
		}
	}
}

// Watched are the signals that Front.Signals has to get.
func Watched() []os.Signal { return []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP} }
