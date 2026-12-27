package selfinstall

import (
	"context"
	"errors"
	"slices"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// undone is what came of putting everything back.
type undone struct {
	failed  map[string]error // by step; errWaits for one that couldn't be done because of another
	byHand  bool             // the old HOPS was started by hand, so only the admin can start it
	silent  error            // the old HOPS was started, but doesn't answer
	cleared error            // the record couldn't be removed
}

// errWaits: a step isn't undone because one that has to go before it couldn't be.
var errWaits = errors.New("something else has to be put back first")

// harmless are the steps that leave the old HOPS as it was, even when undoing them fails: something is only left over.
var harmless = []string{stepFolder, stepAccount, stepCopy}

// back: the old HOPS is as it was, but for what is only left over.
func (u *undone) back() bool {
	for name := range u.failed {
		if !slices.Contains(harmless, name) {
			return false
		}
	}
	return true
}

// Unrestored is an Undo that couldn't put everything back. The record is still there, so running the command again goes on
// with it.
type Unrestored struct {
	Failed map[string]error // by step
	text   string
}

func (u *Unrestored) Error() string { return u.text }

// Undo puts back what the install in r has done so far. An *Unrestored has the words for the admin.
func Undo(sys Sys, l Layout, r Record, with With, say func(string)) error {
	w := &work{sys: sys, l: l, r: r, with: with, say: say}
	if u := w.undo(); !u.back() {
		return &Unrestored{u.failed, w.notUndone(nil, u)}
	}
	return nil
}

// putBack ends a run that failed, or was stopped, for the reason why.
func (w *work) putBack(why error) Outcome {
	if still := (*StillRunning)(nil); errors.As(why, &still) && still.Again {
		w.busy = &still.HOPS
	}
	w.r.Notes = nil // they are about what is being undone
	if u := w.undo(); !u.back() {
		return Outcome{Text: w.notUndone(why, u)}
	} else {
		return Outcome{Text: w.failed(why, u)}
	}
}

// undo undoes the step in the record and all before it. One that fails doesn't stop the others that are still safe. It can't
// be stopped halfway: nothing here looks at whether the admin wants to stop. A run after this one does only what isn't
// undone: the old HOPS may be running by then.
func (w *work) undo() *undone {
	u := &undone{failed: map[string]error{}}
	w.tell("Putting everything back as it was.")
	all := jobs()
	at := func(name string) int { return slices.IndexFunc(all, func(s job) bool { return s.name == name }) }
	from := at(w.r.Step)
	if from < 0 {
		from = len(all) - 1 // each undo goes by what is there
	}
	if w.resumed { // the computer may have been off since: then the old one is off too, wherever the last run was
		from = max(from, at(stepStop))
		w.r.Undone = slices.DeleteFunc(slices.Clone(w.r.Undone), func(name string) bool { return name == stepStop })
	}
	w.r.Changed = w.r.Changed || w.r.Stage.started()
	w.r.Undoing, w.r.Keep = true, nil
	if w.r.Stage.started() {
		w.r.Stage = StagePlaced // from now on, the new HOPS isn't what is wanted
	}
	// A disk may have got full, and what follows has to write a little: the new program is by far the largest that can go now.
	if err := do.RemoveAll(w.newProgram()); err != nil { // the first step is undone last, and does this once more
		w.tell(reason(couldnt("remove", w.newProgram(), err)))
	}
	for _, s := range slices.Backward(all[:from+1]) {
		if s.undo == nil || s.when != nil && !s.when(w) || slices.Contains(w.r.Undone, s.name) {
			continue
		}
		if !u.back() && slices.Contains(harmless, s.name) {
			u.failed[s.name] = errWaits // what is left over is for the run that puts the rest back
			continue
		}
		if s.after != nil && slices.ContainsFunc(s.after(w), func(name string) bool { return u.failed[name] != nil }) {
			u.failed[s.name] = errWaits
			continue
		}
		w.recordUndo() // which are undone by now, too
		if err := s.undo(w); err != nil {
			u.failed[s.name] = err
			w.tell(words("This couldn't be put back: %s", prose(hopsfind.Shown(err.Error()))))
			continue
		}
		w.r.Undone = append(w.r.Undone, s.name)
	}
	if u.back() {
		if u.cleared = w.l.ClearRecord(); u.cleared == nil {
			u.cleared = w.removeFolders()
		}
	} else {
		w.recordUndo()
	}
	u.byHand = w.off
	if w.r.WasRunning && w.r.Old.Kind == hopsfind.SystemService && from >= at(stepStop) && w.busy == nil && u.failed[stepStop] == nil {
		u.silent = w.answers()
	}
	return u
}

// recordUndo writes down how far the undoing is. Without that, every undo still goes by what is there; so when it can't be
// written, having the old HOPS back goes first.
func (w *work) recordUndo() {
	if err := many.WriteRecord(w.l, w.r); err != nil {
		w.tell(words("Couldn't write down how far this is, and went on: %s", prose(hopsfind.Shown(err.Error()))))
	}
}

// answers waits until the old HOPS is ready.
func (w *work) answers() error {
	w.tell(words("Waiting until %s opens again.", w.oldName()))
	return waitFor(context.Background(), w.sys, w.r.Old.Service, w.r.Old.DataDir, w.r.Old.Host, w.r.Ports, "", w.say)
}
