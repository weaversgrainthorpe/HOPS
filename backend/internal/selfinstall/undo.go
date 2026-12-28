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
	folders error            // the empty program folder couldn't be removed

	starting bool // the old HOPS couldn't be stopped, as it was still starting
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

// putBack ends a run that failed, or was stopped, for the reason why.
func (w *work) putBack(why error) Outcome {
	still := (*StillRunning)(nil)
	if errors.As(why, &still) && still.Again {
		w.busy = still
	}
	w.said = nil // that is about what is being undone
	u := w.undo()
	u.starting = still != nil && still.Starting
	if !u.back() {
		return Outcome{Text: w.notUndone(why, u)}
	}
	return Outcome{Text: w.failed(why, u)}
}

// undo undoes the step that was being done and all before it. One that fails doesn't stop the others that are still safe. It
// can't be stopped halfway: nothing here looks at whether the admin wants to stop.
func (w *work) undo() *undone {
	u := &undone{failed: map[string]error{}}
	w.tell("Putting everything back as it was.")
	w.keep = nil
	// A disk may have got full, and what follows has to write a little: the new program is by far the largest that can go now.
	if err := do.RemoveAll(w.newProgram()); err != nil { // the first step is undone last, and does this once more
		w.tell(reason(couldnt("remove", w.newProgram(), err)))
	}
	all := jobs()
	at := func(name string) int { return slices.IndexFunc(all, func(s job) bool { return s.name == name }) }
	from := at(w.step)
	for _, s := range slices.Backward(all[:from+1]) {
		if s.undo == nil || s.when != nil && !s.when(w) {
			continue
		}
		if !u.back() && slices.Contains(harmless, s.name) || // the lines to put the rest back by hand need what is left over
			s.after != nil && slices.ContainsFunc(s.after(w), func(name string) bool { return u.failed[name] != nil }) {
			u.failed[s.name] = errWaits
			continue
		}
		if err := s.undo(w); err != nil {
			u.failed[s.name] = err
			w.tell(words("This couldn't be put back: %s", prose(hopsfind.Shown(err.Error()))))
		}
	}
	if u.back() {
		u.folders = w.removeFolders()
	}
	u.byHand = w.off
	if w.wasRunning && w.old.Kind == hopsfind.SystemService && from >= at(stepStop) && w.busy == nil && u.failed[stepStop] == nil {
		w.tell(words("Waiting until %s opens again.", w.oldName()))
		u.silent = waitFor(context.Background(), w.sys, w.l, w.old.Service, w.old.DataDir, w.old.Host, w.with.Ports, "", quietLimit, w.say)
	}
	return u
}
