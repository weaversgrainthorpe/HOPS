package selfinstall

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// Worker is the program that the unit hops-install runs.
type Worker struct {
	Computer Computer
	Search   hopsfind.Search // Exe is this program, also when its file is gone
	Layout   Layout
	Version  string
	Address  string    // this computer's address on its network, "" if it isn't known
	Folder   string    // the unit's folder
	PID      int       // this program's number
	Err      io.Writer // for what the log can't say; systemd keeps it

	log   atomic.Pointer[runLog]
	notes []string // from before there was a log
}

// Note is for what the system's tools said, for the log.
func (w *Worker) Note(text string) {
	log := w.log.Load()
	if log == nil {
		w.notes = append(w.notes, text)
		return
	}
	log.line(markNote, text)
}

// endedAtOnce is the last line of a run that was told to end.
const endedAtOnce = "Ended at once: this computer is shutting down, or somebody stopped the work."

// Terminated is for the signal that ends every service, when the computer shuts down say. Nothing can be started any more then, so
// nothing is undone: the record is there for the next run. The program has to end right after it.
func (w *Worker) Terminated() {
	if log := w.log.Load(); log != nil {
		log.say(endedAtOnce)
	}
}

// Run does the work, and gives the unit's exit code. ctx ends when the admin wants to stop; it has to be kept from ending this
// program until Run is done.
func (w *Worker) Run(ctx context.Context) int {
	id := folderID.FindStringSubmatch(filepath.Base(w.Folder))
	unit, err := w.Computer.UnderWay()
	if id != nil && err != nil { // whether this is the unit isn't known, so nothing is done
		return w.cantBegin(trouble{Why: err.Error()})
	}
	if id == nil || unit.PID != w.PID || unit.ID != id[1] {
		w.complain(notByHand())
		return exitUsage
	}
	h, answers, err := w.takeOver()
	if err != nil {
		return w.cantBegin(trouble{Why: err.Error()})
	}
	defer func() { _ = answers.Close() }() // it was only read
	log, err := startLog(w.Layout, id[1], w.Computer.Now)
	if err != nil {
		return w.cantBegin(trouble{Log: true, Why: err.Error()})
	}
	w.log.Store(log)
	for _, n := range w.notes {
		log.line(markNote, n)
	}
	if err := removeFolder(w.Folder); err != nil { // this program goes on without it
		w.Note(err.Error())
	}

	out := w.work(ctx, h, answers)
	if out.Again && ctx.Err() != nil { // what was begun before is finished, and nothing new is begun
		out.OK, out.Again, out.Text = false, false, out.Text+"\n"+stoppedAfter((&decider{o: h.Options}).again())
	}
	how := endFailed
	switch {
	case out.Again:
		how = endAgain
	case out.OK:
		how = endInstalled
	}
	if err := log.end(out.Text, how); err != nil {
		w.complain("Couldn't write the log: " + why(err) + "\n" + out.Text)
	}
	if how == endInstalled {
		return exitOK
	}
	return exitNot
}

// cantBegin says why nothing is begun, to the window and for systemd to keep.
func (w *Worker) cantBegin(t trouble) int {
	w.complain("The work wasn't begun. " + t.Why + "\n")
	if err := t.leave(w.Folder); err != nil { // the window then only sees that it has ended
		w.complain(err.Error() + "\n")
	}
	return exitNot
}

func (w *Worker) complain(text string) {
	_, _ = io.WriteString(w.Err, text) // there is nowhere else to say it
}

// takeOver opens what the window left for this program.
func (w *Worker) takeOver() (h handover, answers *os.File, err error) {
	if h, err = readHandover(w.Folder); err != nil {
		return h, nil, err
	}
	pipe := filepath.Join(w.Folder, workAnswers)
	if answers, err = os.OpenFile(pipe, os.O_RDONLY|dontWait, 0); err != nil { // #nosec G304 -- in the unit's own folder
		return h, nil, couldnt("open", pipe, err)
	}
	return h, answers, nil
}

func (w *Worker) work(ctx context.Context, h handover, answers *os.File) Outcome {
	again := (&decider{o: h.Options}).again()
	facts, err := gather(ctx, w.Computer, w.Search, w.Layout, h.Options, w.Version)
	if ctx.Err() != nil {
		return Outcome{Text: stoppedBefore(again)}
	}
	if err != nil {
		return Outcome{Text: cantLook(err, again)}
	}
	facts.HasTerminal = h.Terminal
	p := Decide(facts, h.Options)
	now := agreed(p)
	w.Note("HOPS " + w.Version + ", " + string(p.Action) + ": " + now)
	for _, unknown := range facts.Unknown {
		w.Note(unknown)
	}
	if now != h.Agreed || p.Action == Refuse || p.Action == Choose || p.Action == Nothing {
		return Outcome{Text: changedSince(again)}
	}
	with := With{Program: w.Search.Exe, Version: w.Version, Address: w.Address, Options: h.Options}
	if facts.Record != nil {
		ask := func(question string) (bool, error) { return w.ask(ctx, h.Terminal, answers, question) }
		return Resume(ctx, w.Computer, w.Layout, *facts.Record, with, ask, w.log.Load().say)
	}
	data := w.Layout.Data()
	if p.Old != nil {
		data = p.Old.DataDir
	}
	with.FromVersion, with.Ports = facts.Versions[data], facts.portsOf(data)
	return Run(ctx, w.Computer, w.Layout, p, with, w.log.Load().say)
}

// ask has a question answered in the window that started this. Only a yes that was typed there after it was shown is one.
func (w *Worker) ask(ctx context.Context, terminal bool, answers *os.File, question string) (bool, error) {
	if !terminal {
		return false, errors.New("there is no terminal")
	}
	log := w.log.Load()
	log.line(markAsk, question)
	log.line(markOwn, ownAsks)
	defer log.line(markOwn, ownAnswered)
	stopped := context.AfterFunc(ctx, func() { _ = answers.Close() }) // which ends the reading
	defer stopped()
	b := make([]byte, 16)
	n, err := answers.Read(b)
	if err != nil {
		return false, errors.Join(ctx.Err(), err)
	}
	return strings.TrimSpace(string(b[:n])) == "yes", ctx.Err()
}

// ZoneOfThisComputer has every time on the screens in this computer's own time zone, as no HOPS is there yet to say another.
func ZoneOfThisComputer() { hopstime.Apply("") }
