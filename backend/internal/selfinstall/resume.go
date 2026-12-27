package selfinstall

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/backupname"
	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// Resume picks up the install in r, which another run began and didn't end. One that hadn't started the new HOPS is
// undone; then the caller looks at the computer again (Outcome.Again). Once the new one was started, somebody may have
// changed things in it: when it works it is kept, and when it doesn't nothing is put back unless ask says yes. ask gets the
// question and is an error when there is nobody to ask, or the admin stopped it.
func Resume(ctx context.Context, sys Sys, l Layout, r Record, with With, ask func(string) (bool, error), say func(string)) Outcome {
	w := &work{sys: sys, l: l, r: r, with: with, say: say, resumed: true}
	newer, comparable := Newer(r.ToVersion, with.Version)
	switch {
	case !sys.Root() || with.Version == "" || !r.whole() || comparable && newer:
		return Outcome{Text: w.notBegun(&problem{"this command can't finish what HOPS " + named(r.ToVersion) + " began", fs.ErrInvalid})}
	case r.Undoing || !r.Stage.started():
		return w.undoFirst()
	case r.Stage == StageChecked:
		return w.tidyFirst(ctx)
	}

	if missing, err := w.dataMissing(); err != nil || missing {
		return Outcome{Text: w.dataGone(err)}
	}
	if err := w.about(stepCheck, StageStarted); err != nil {
		return Outcome{Text: w.leftAsItIs(err)}
	}
	bad := w.startAndCheck(ctx)
	if ctx.Err() != nil {
		return Outcome{Text: w.leftAsItIs(ctx.Err())}
	}
	if bad != nil && w.otherProgram() {
		w.tell(words("HOPS %s doesn't work: %s. So HOPS %s goes in its place.", r.ToVersion, prose(hopsfind.Shown(bad.Error())), with.Version))
		if bad = w.renew(ctx); ctx.Err() != nil {
			return Outcome{Text: w.leftAsItIs(ctx.Err())}
		}
	}
	if bad == nil {
		return w.finished(w.finish())
	}
	question, err := w.question(bad)
	if err != nil {
		return Outcome{Text: w.cantGoBack(bad, err)}
	}
	yes, err := ask(question)
	if err != nil {
		return Outcome{Text: w.notAnswered(bad)}
	}
	if !yes {
		return Outcome{Text: w.keptAnyway(bad)}
	}
	if w.kind() != Repair {
		w.r.Newer = SetAside(w.r.Data, stampOf(sys.Now()))
	}
	w.r.Undoing, w.r.Changed = true, true
	if err := many.WriteRecord(l, w.r); err != nil { // without it, another power cut would leave nobody knowing what was asked
		return Outcome{Text: w.leftAsItIs(err)}
	}
	w.r.Notes = nil
	u := w.undo()
	if !u.back() {
		return Outcome{Text: w.notUndone(bad, u)}
	}
	return Outcome{Text: w.wentBack(u)}
}

// undoFirst undoes what the last run did.
func (w *work) undoFirst() Outcome {
	chosen := w.r.Newer != "" // the admin had answered that the old one is to come back
	w.r.Notes = nil
	u := w.undo()
	switch {
	case !u.back():
		return Outcome{Text: w.notUndone(nil, u)}
	case chosen:
		return Outcome{Text: w.wentBack(u)}
	case u.byHand:
		// It isn't found while it isn't running, so looking again would see a computer without HOPS.
		return Outcome{Text: w.startYourself(u)}
	}
	return Outcome{Again: true, Text: w.undoneFirst(u)}
}

// tidyFirst finishes an install that worked.
func (w *work) tidyFirst(ctx context.Context) Outcome {
	bad := w.startAndCheck(ctx)
	if ctx.Err() != nil {
		return Outcome{Text: w.leftAsItIs(ctx.Err())}
	}
	out := w.tidy() // it worked then, so what is kept for going back is right, whatever is the matter now
	if bad != nil && !w.otherProgram() {
		return Outcome{Text: w.workedBefore(bad)}
	}
	return w.finished(out)
}

// finished: when this program is a newer one, the HOPS that works now is still to be upgraded.
func (w *work) finished(out Outcome) Outcome {
	out.Again = out.OK && w.otherProgram()
	return out
}

func (w *work) otherProgram() bool { return w.with.Version != w.r.ToVersion }

// dataMissing: the disk with the data may not be connected. A new HOPS would start on an empty folder then.
func (w *work) dataMissing() (bool, error) {
	file := filepath.Join(w.r.Data, database)
	if w.kind() == FreshInstall { // it makes its database itself
		file = w.r.Data
	}
	there, err := exists(file)
	return !there, err
}

func (w *work) startAndCheck(ctx context.Context) error {
	if err := w.newBootOn(ctx); err != nil {
		return err
	}
	if err := w.startNew(ctx); err != nil {
		return err
	}
	return w.checkNew(ctx)
}

// renew puts this program in place of the one that was started and doesn't work. The data stays.
func (w *work) renew(ctx context.Context) error {
	if err := w.bringProgram(); err != nil {
		return err
	}
	if err := w.makeUnit(); err != nil {
		return err
	}
	if err := w.stopNew(); err != nil {
		return err
	}
	if err := w.nameProgram(); err != nil {
		return err
	}
	if err := w.sys.WriteUnit(w.unit); err != nil {
		return err
	}
	w.r.ToVersion = w.with.Version
	if err := w.about(stepCheck, StageStarted); err != nil {
		return err
	}
	return w.startAndCheck(ctx)
}

// question asks whether what was there before is to come back. It needs the dates of both.
func (w *work) question(bad error) (string, error) {
	if w.kind() == Repair {
		return w.askRepair(bad), nil
	}
	now, err := Measure(w.r.Data)
	if err != nil {
		return "", err
	}
	if w.kind() == FreshInstall {
		return w.askRemove(bad, now.Newest), nil
	}
	from := w.copied()
	if w.kind() == Move {
		from = w.r.Old.DataDir
	}
	if there, err := exists(filepath.Join(from, database)); err != nil {
		return "", err
	} else if !there {
		return "", &problem{"your data as it was before isn't in " + named(from) + " any more", fs.ErrNotExist}
	}
	before, err := Measure(from)
	if err != nil {
		return "", err
	}
	return w.askBack(bad, from, before.Newest, now.Newest), nil
}

// safetyBackup is the backup that HOPS made of the data by itself before it changed it for the new version, since this
// install began; "" if there is none, or that can't be told.
func (w *work) safetyBackup() string {
	dir := filepath.Join(w.r.Data, "backups")
	in, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	name, at := "", time.Time{}
	for _, e := range in {
		n := strings.TrimSuffix(strings.TrimSuffix(e.Name(), ".gz"), backupname.Suffix)
		ours := strings.HasPrefix(n, backupname.Prefix) && strings.Contains(n, "_"+backupname.UpgradeReasonPrefix) && n != e.Name()
		info, err := e.Info()
		if !ours || err != nil || !info.Mode().IsRegular() || info.ModTime().Before(w.r.At.Truncate(time.Second)) || info.ModTime().Before(at) {
			continue
		}
		name, at = filepath.Join(dir, e.Name()), info.ModTime()
	}
	return name
}
