package selfinstall

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// Doing an install. What it promises: the old HOPS and its data aren't changed until the new one has been checked, and a
// failure at any moment ends with the old one back.
//
// There is 1 list of steps (jobs, below) for every action. Before each one the record is written, with that step's name:
// so what a power cut leaves is "this step may have been done, or partly, or not at all, and all before it were". Every
// undo goes by what is there, so it can be done for a step that never began, and done again after it was cut off. Undoing
// goes from the step in the record back to the first. The record then says Undoing, and which steps are undone: another run
// leaves those alone, as the old HOPS may be running on them by then. Only "stop" is always undone again, as the computer
// may have been off since.
//
//	F = FreshInstall, D = UseDataInPlace, U = UpgradeInPlace, M = Move, R = Repair. DATA is Record.Data (/var/lib/hops, or
//	for U and R where the HOPS in place has it), PREV is /opt/hops/previous. "Old" is the HOPS that is upgraded.
//
//	step      for     what it does                          the record's stage   how it is undone                      a power cut in the middle leaves
//	--------  ------  ------------------------------------  -------------------  ------------------------------------  --------------------------------------
//	(begin)   all     looks at what is there; makes         none                 the folder goes, if it is empty       an empty /opt/hops
//	                  /opt/hops; writes the record
//	folder    all     /opt/hops becomes root's alone;       asked                what was made goes; the folder's      the old HOPS running, as it was
//	                  what a lost record left makes way                          owner and permissions come back
//	                  under a new name; PREV.incoming is
//	                  made; the new program is written
//	                  beside its place (hops.new)
//	account   all     the account hops; works out the new   asked                the account goes, if this run         the same; perhaps an account hops that
//	                  service file                                               made it                               isn't used, which the next run uses
//	boot off  U M R   the old one's service no longer       asked                on again, if it was                   the old one doesn't start by itself
//	                  starts with the computer
//	stop      U M R   stops the old one, and sees that it   asked                started again, if it was running      the same
//	                  stays stopped
//	port      all     sees that no other program has the    stopped              -                                     the same
//	                  port
//	copy      F M     DATA.incoming: a copy of the old      stopped              removed                               the same, and part of a copy that is
//	                  data, or an empty folder; to hops                                                                never taken for a whole one
//	          U D     DATA.previous.incoming: a copy of     stopped              removed
//	                  DATA, for root alone
//	          all     whose DATA is, is noted
//	data      F M     DATA.incoming takes DATA's place;     copied               they change places again, and what    no DATA, or one that isn't whole
//	                  what was there goes to                                     was there gets its owners back        (Settle), or either of the 2; nothing
//	                  DATA.set-aside-<time>; to hops                                                                   starts
//	          U D R   DATA is given to hops                 copied               U D, if the new HOPS was started:     DATA, which only root can use
//	                                                                             the copy takes DATA's place.
//	                                                                             All: it gets its owners back
//	unit      all     hops.service. HOPS's own: a copy to   copied               the copy is written back; or the      no service file, or the new one, which
//	                  PREV.incoming, then written over.                          new file goes and the old one         doesn't start with the computer
//	                  Another: moved there with its                              comes back with its changes
//	                  changes, then the new one written
//	program   all     what is at /opt/hops/hops goes to     copied               the same 2 renames back               no program, or the new one
//	                  PREV.incoming; hops.new gets its
//	                  name
//	look      U D M R sees once more that no HOPS uses      placed               -                                     the same
//	                  the old data
//	boot on   all     the new service starts with the       STARTED              off                                   all in place; the new HOPS may start
//	                  computer                                                                                         with the computer
//	start     all     starts it                             started              off, then stopped                     the same, and running until then
//	check     all     waits until it says it is ok, and     started              - (what it wrote is kept)             the same
//	                  is this version
//	tidy      all     the .incoming copies get their kept   checked              never: from here on, a failure is     the new HOPS in use; the next run
//	                  names, in the place of those of the                        only said                             finishes the tidying
//	                  upgrade before; what isn't needed
//	                  goes; the record goes last
//
// From "boot on" the record says that the new HOPS was started, as a computer that starts again then starts it by itself. After
// a power cut from there on, nothing is undone without asking (Resume): somebody may have changed things in it. In the same
// run, it is: the copy is minutes old. A Repair has no copy, and undoing it leaves the data as it is: it is the same version.
//
// "unit" comes before "program", so that undoing gets rid of the new program first: that makes the room on a full disk that
// writing the old service file back takes.
//
// Start at boot is off from "boot off" to "boot on", and in the undo until everything is back. So a power cut can leave no
// HOPS that starts with the computer, but never 2, and never one whose program or data isn't whole.

// Outcome is how a run ended.
type Outcome struct {
	OK bool // HOPS runs as it was planned
	// Again: what an earlier run left is out of the way, so look at this computer again and Decide.
	Again bool
	Text  string // the last lines the admin reads
}

// With is what Run and Resume have to know besides the plan and the record.
type With struct {
	Program     string // the file of the program to install: this one's own
	Version     string // its version
	FromVersion string // the version of the HOPS that is there, "" if it couldn't be read
	// Ports is where HOPS may answer: the port saved in its settings first, if that is known, then the one it last had.
	Ports   []int
	Address string // this computer's address on its network, for the last lines; "" if it isn't known
	Options Options
}

// The steps, by their names in the record.
const (
	stepFolder  = "folder"
	stepAccount = "account"
	stepBootOff = "boot off"
	stepStop    = "stop"
	stepPort    = "port"
	stepCopy    = "copy"
	stepData    = "data"
	stepUnit    = "unit"
	stepProgram = "program"
	stepLook    = "look"
	stepBootOn  = "boot on"
	stepStart   = "start"
	stepCheck   = "check"
	stepTidy    = "tidy"
)

// job is one thing that Run does, and how that is undone. Both can be done again.
type job struct {
	name  string
	stage Stage            // how far the install is when this step is about to begin
	when  func(*work) bool // nil: always
	do    func(*work, context.Context) error
	undo  func(*work) error    // nil: there is nothing to undo
	after func(*work) []string // the steps whose undoing has to have worked before this one can be undone
}

func jobs() []job {
	hasOld := func(w *work) bool { return w.r.Old.DataDir != "" }
	return []job{
		{stepFolder, StageAsked, nil, (*work).makeFolder, (*work).unmakeFolder, needs(stepUnit, stepProgram)},
		{stepAccount, StageAsked, nil, (*work).makeAccount, (*work).unmakeAccount, needs(stepStart, stepUnit, stepData)},
		{stepBootOff, StageAsked, func(w *work) bool { return w.r.Old.Kind == hopsfind.SystemService }, (*work).oldBootOff, (*work).oldBootOn, (*work).oldNeeds},
		{stepStop, StageAsked, hasOld, (*work).stopOld, (*work).startOld, (*work).oldNeeds},
		{stepPort, StageStopped, nil, (*work).portFree, nil, nil},
		{stepCopy, StageStopped, nil, (*work).copyData, (*work).uncopyData, needs(stepData)},
		{stepData, StageCopied, nil, (*work).placeData, (*work).unplaceData, needs(stepStart)},
		{stepUnit, StageCopied, nil, (*work).placeUnit, (*work).unplaceUnit, needs(stepStart)},
		{stepProgram, StageCopied, nil, (*work).placeProgram, (*work).unplaceProgram, needs(stepStart)},
		{stepLook, StagePlaced, func(w *work) bool { return w.kind() != FreshInstall }, (*work).lookAgain, nil, nil},
		{stepBootOn, StageStarted, nil, (*work).newBootOn, (*work).newBootOff, needs(stepStart)},
		{stepStart, StageStarted, nil, (*work).startNew, (*work).stopNewForGood, nil},
		{stepCheck, StageStarted, nil, (*work).checkNew, nil, nil},
	}
}

func needs(names ...string) func(*work) []string { return func(*work) []string { return names } }

// oldNeeds is what has to be back before the old HOPS may start: what it uses itself, and never beside the new one.
func (w *work) oldNeeds() []string {
	all := []string{stepStart}
	if w.kind() != Move {
		all = append(all, stepData)
	}
	if w.r.Old.Program == w.l.Program() {
		all = append(all, stepProgram)
	}
	if w.r.Old.Service == ourService {
		return append(all, stepUnit)
	}
	return append(all, stepBootOn)
}

// unitWas is what becomes of the service hops that was there.
type unitWas string

const (
	unitWasNone     unitWas = ""         // there was none
	unitWasReplaced unitWas = "replaced" // HOPS's own: its file is written anew, and the changes made to it stay
	unitWasMoved    unitWas = "moved"    // another one: its file and its changes make way
)

// many are the steps that are made of many others, so that a test can also make each of them fail as a whole.
var many = struct {
	CopyTree    func(ctx context.Context, src, dst string) (Tree, error)
	Swap        func(newDir, dst, aside string) error
	Settle      func(dst string) error
	WriteRecord func(l Layout, r Record) error
}{CopyTree, Swap, Settle, Layout.WriteRecord}

// work is an install under way. All that undoing it needs is in r, so that another run can do it.
type work struct {
	sys  Sys
	l    Layout
	r    Record
	with With
	say  func(string)
	unit string // the text of the new service file

	resumed bool // this is another run than the one that began
	// busy is a HOPS that something started on the old data meanwhile. The old one isn't started beside it.
	busy *hopsfind.Install
	off  bool // the old one was started by hand and has ended, so only the admin can start it
}

func (w *work) kind() Action     { return Action(w.r.Kind) }
func (w *work) incoming() string { return Incoming(w.r.Data) }           // the new data on its way
func (w *work) copied() string   { return Incoming(Previous(w.r.Data)) } // the copy of the data that is upgraded in place
func (w *work) keeping() string  { return Incoming(w.l.Kept()) }         // what is kept for going back, on its way
func (w *work) stamp() string    { return stampOf(w.r.At) }
func (w *work) tell(p prose)     { w.say(plainText(p)) } // a line for the log, which the terminal shows
func (w *work) keptUnit() string { return filepath.Join(w.keeping(), ourService) }
func (w *work) keptProgram() string {
	return filepath.Join(w.keeping(), filepath.Base(w.l.Program()))
}
func (w *work) newProgram() string { return w.l.Program() + ".new" }

// takesPlace: the new HOPS gets data that is made or copied, rather than what is in its folder now.
func (w *work) takesPlace() bool { return w.kind() == Move || w.kind() == FreshInstall }

// keepsCopy: the data is upgraded where it is, with a copy beside it.
func (w *work) keepsCopy() bool { return w.kind() == UpgradeInPlace || w.kind() == UseDataInPlace }

// Run does a plan that installs something, or only makes a data folder whole (Plan.Settle). On any failure, and when ctx
// is cancelled, everything is put back as it was. say gets a line for each thing that is done.
func Run(ctx context.Context, sys Sys, l Layout, p Plan, with With, say func(string)) Outcome {
	w := &work{sys: sys, l: l, with: with, say: say}
	if p.Action == ContinueUnfinished && p.Settle != "" {
		return w.settleFirst(p)
	}
	if err := w.begin(p); err != nil {
		if left := w.removeFolders(); left != nil {
			err = also(err, left)
		}
		return Outcome{Text: w.notBegun(err)}
	}
	for _, s := range jobs() {
		if s.when != nil && !s.when(w) {
			continue
		}
		if err := w.about(s.name, s.stage); err != nil {
			return w.putBack(err)
		}
		if err := ctx.Err(); err != nil {
			return w.putBack(err)
		}
		if err := s.do(w, ctx); err != nil {
			return w.putBack(err)
		}
	}
	return w.finish()
}

// about writes in the record which step is about to be done.
func (w *work) about(name string, stage Stage) error {
	w.r.Step, w.r.Stage = name, stage
	return many.WriteRecord(w.l, w.r)
}

// begin finds out all that undoing needs, and refuses what couldn't work. It changes nothing but the program folder, which
// the record goes in.
func (w *work) begin(p Plan) error {
	if !slices.Contains(installs, p.Action) || !w.sys.Root() || w.with.Version == "" {
		return &problem{"there is nothing here that can be installed, or this isn't run as root", fs.ErrInvalid}
	}
	w.r = Record{Kind: string(p.Action), FromVersion: w.with.FromVersion, ToVersion: w.with.Version, URL: w.with.Options.URL, Data: w.l.Data(), At: w.sys.Now().UTC(),
		Host: p.Host, Ports: w.with.Ports}
	if p.Old != nil && p.Action != FreshInstall && p.Action != UseDataInPlace { // of those, all that is known is a folder
		w.r.Old = *p.Old
		w.r.WasRunning, w.r.WasEnabled = p.Old.PID != 0, p.Old.Kind == hopsfind.SystemService && p.Old.Enabled
		if err := stoppable(*p.Old); err != nil {
			return err
		}
		if p.Old.Service != "" {
			w.r.OldUnitFile = filepath.Join(filepath.Dir(w.l.Unit()), p.Old.Service)
		}
		if p.Action != Move && !sameData(p.Old.DataDir, w.l.Data()) {
			w.r.Data = p.Old.DataDir
		}
	}
	var err error
	if w.r.Unit, err = w.whatOfUnit(p); err != nil {
		return err
	}
	if w.r.ProgramWas, err = exists(w.l.Program()); err != nil {
		return err
	}
	if w.r.DataWas, err = exists(w.r.Data); err != nil {
		return err
	}
	if w.r.DataWas && w.takesPlace() {
		w.r.Aside = SetAside(w.r.Data, w.stamp())
	}
	return w.makeFolders()
}

// whatOfUnit is what has to become of the service hops that is there now.
func (w *work) whatOfUnit(p Plan) (unitWas, error) {
	text, there, err := readUnit(w.l.Unit())
	if err != nil {
		return unitWasNone, err
	}
	changes, err := exists(w.l.UnitDropIns())
	if err != nil {
		return unitWasNone, err
	}
	w.r.UnitFile = there
	regular := true // a link is somebody's own, and stays one
	if there {
		info, err := os.Lstat(w.l.Unit())
		if err != nil {
			return unitWasNone, couldnt("look at", w.l.Unit(), err)
		}
		regular = info.Mode().IsRegular()
	}
	its := p.Old != nil && p.Old.Service == ourService
	switch {
	case !there && !changes:
		return unitWasNone, nil
	case p.KeepUnit, its && p.Action == Move, !there, its && !(regular && isInstallers(text)):
		return unitWasMoved, nil
	case !regular || !isInstallers(text):
		return unitWasNone, &problem{"there is already a service called " + named(serviceName) + " on this computer that isn't HOPS's: " + named(w.l.Unit()), fs.ErrExist}
	}
	if given := w.with.Options.Host; given != "" && (p.Old == nil || withoutBrackets(given) != withoutBrackets(p.Old.Host)) {
		file, err := startsItsOwnWay(w.l.UnitDropIns())
		if err != nil {
			return unitWasNone, err
		}
		if file != "" {
			return unitWasNone, &hostHasNoEffect{given, file}
		}
	}
	return unitWasReplaced, nil
}

// hostHasNoEffect refuses a --host that a change made with "systemctl edit" would win over.
type hostHasNoEffect struct{ host, file string }

func (h *hostHasNoEffect) Error() string {
	return "the service hops has a change of its own that says how HOPS is started, in " + named(h.file) + ", so --host " + hopsfind.ShellQuote(h.host) + " would have no effect"
}

// readUnit is the text of a service file; a link is followed, as systemd does.
func readUnit(file string) (text string, there bool, err error) {
	if there, err = exists(file); err != nil || !there {
		return "", false, err
	}
	b, err := os.ReadFile(file) // #nosec G304 -- a service file, only read
	if err != nil {
		return "", true, couldnt("read", file, err)
	}
	return string(b), true, nil
}

// startsItsOwnWay is the first file in a folder of changes to a service that says what is started, "" if none does.
func startsItsOwnWay(dir string) (string, error) {
	files, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", couldnt("read the folder", dir, err)
	}
	for _, f := range files {
		file := filepath.Join(dir, f.Name())
		if !strings.HasSuffix(file, ".conf") {
			continue
		}
		text, _, err := readUnit(file)
		if err != nil {
			return "", err
		}
		for _, l := range readUnitLines(text) {
			if l.key == "ExecStart" {
				return file, nil
			}
		}
	}
	return "", nil
}

// makeFolders makes the program folder, and what it is in, if it isn't there.
func (w *work) makeFolders() error {
	var missing []string
	for dir := w.l.ProgramDir(); ; dir = filepath.Dir(dir) {
		there, err := exists(dir)
		if err != nil {
			return err
		}
		if there || dir == filepath.Dir(dir) {
			break
		}
		missing = append(missing, dir)
	}
	if len(missing) == 0 {
		was, err := w.sys.Owners(w.l.ProgramDir(), true)
		if err != nil {
			return err
		}
		w.r.FolderWas = &was
	}
	for _, dir := range slices.Backward(missing) {
		if err := mkdir(dir); err != nil {
			return err
		}
		w.r.Folders = append(w.r.Folders, dir)
		if err := chmod(dir, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// removeFolders removes the folders that this run made to get to the program folder. One that has something in it stays:
// the log of this run, say.
func (w *work) removeFolders() error {
	for _, dir := range slices.Backward(w.r.Folders) {
		in, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return couldnt("read the folder", dir, err)
		}
		if len(in) > 0 {
			return nil
		}
		if err := do.Remove(dir); err != nil {
			return couldnt("remove the empty folder", dir, err)
		}
	}
	return nil
}

// ---- the steps ----

// makeFolder makes the program folder root's alone, since root runs what is in it, and puts the new program in it, beside
// its place: what can fail for want of room fails while the old HOPS still runs.
func (w *work) makeFolder(context.Context) error {
	w.tell(words("Getting HOPS %s ready.", w.r.ToVersion))
	if err := w.sys.GiveBack(w.l.ProgramDir(), Owners{Mode: 0o755, Alone: true}); err != nil {
		return err
	}
	// Without its record, an earlier run that was cut off can have left the only copy of something under these names.
	for _, dir := range []string{w.keeping(), w.incoming(), w.copied()} {
		there, err := exists(dir)
		if err != nil {
			return err
		}
		if !there {
			continue
		}
		to := SetAside(dir, w.stamp())
		if err := rename(dir, to); err != nil {
			return err
		}
		w.note(words("%s was left by an earlier run of this command that was cut off. It is now called %s. Once HOPS opens with everything in it, you can delete that.", dir, to))
	}
	if err := mkdir(w.keeping()); err != nil {
		return err
	}
	return w.bringProgram()
}

// bringProgram writes the new program beside its place.
func (w *work) bringProgram() error {
	to := w.newProgram()
	if err := do.RemoveAll(to); err != nil {
		return couldnt("remove the unfinished file", to, err)
	}
	from, err := os.Open(w.with.Program)
	if err != nil {
		return couldnt("read", w.with.Program, err)
	}
	defer func() { _ = from.Close() }() // it was only read
	if err := writeNewFile(to, from); err != nil {
		return err
	}
	return chmod(to, 0o755)
}

func (w *work) unmakeFolder() error {
	for _, p := range []string{w.newProgram(), w.keeping()} {
		if err := do.RemoveAll(p); err != nil {
			return couldnt("remove", p, err)
		}
	}
	for _, dir := range []string{w.keeping(), w.incoming(), w.copied()} { // what makeFolder gave a new name
		aside := SetAside(dir, w.stamp())
		if there, err := exists(aside); err != nil {
			return err
		} else if !there {
			continue
		}
		if taken, err := exists(dir); err != nil {
			return err
		} else if taken {
			w.note(words("%s was left by an earlier run of this command that was cut off. Once HOPS opens with everything in it, you can delete that.", aside))
			continue
		}
		if err := rename(aside, dir); err != nil {
			return err
		}
	}
	if w.r.FolderWas != nil {
		return w.sys.GiveBack(w.l.ProgramDir(), *w.r.FolderWas)
	}
	return nil
}

func (w *work) makeAccount(context.Context) error {
	made, warning, err := w.sys.Account()
	if w.r.Made = made; made != (Made{}) {
		if recorded := many.WriteRecord(w.l, w.r); recorded != nil && err == nil {
			err = recorded
		}
	}
	if err != nil {
		return err
	}
	if warning != "" {
		w.note(words("%s", prose(hopsfind.Shown(warning))))
		w.tell(words("%s", prose(hopsfind.Shown(warning))))
	}
	return w.makeUnit()
}

// makeUnit works out the new service file.
func (w *work) makeUnit() error {
	here, err := w.sys.UnitHere()
	if err != nil {
		return err
	}
	here.Data, here.Host = w.r.Data, w.r.Host
	if w.unit, err = UnitText(here); err != nil {
		return err
	}
	if here.Container != "" {
		w.tell(words("This computer is a container (%s), so the service leaves out the protections that a container refuses. HOPS works the same without them.", here.Container))
	}
	return nil
}

func (w *work) unmakeAccount() error {
	if w.r.Made == (Made{}) {
		return nil
	}
	return w.sys.RemoveAccount(w.r.Made)
}

func (w *work) oldBootOff(context.Context) error { return w.sys.SetBoot(w.r.Old.Service, false) }

func (w *work) oldBootOn() error {
	if !w.r.WasEnabled {
		return nil
	}
	return w.sys.SetBoot(w.r.Old.Service, true)
}

func (w *work) stopOld(context.Context) error {
	if w.r.WasRunning {
		w.tell(words("Stopping %s.", w.oldName()))
	}
	return w.sys.Stop(w.r.Old)
}

// startOld starts the old HOPS, unless something else has: only 1 may use its data. One that was started by hand can only be
// started by the admin; then only whether it runs is found out.
func (w *work) startOld() error {
	byHand := w.r.Old.Kind == hopsfind.ByHand
	if !w.r.WasRunning || w.busy != nil {
		return nil
	}
	if w.resumed || byHand {
		if !byHand {
			if running, err := w.sys.Running(w.r.Old.Service); err != nil || running {
				return err
			}
		}
		err := w.lookAgain(context.Background())
		if still := (*StillRunning)(nil); errors.As(err, &still) {
			w.busy = &still.HOPS
			return nil
		} else if err != nil && !byHand {
			return err
		}
	}
	var err error
	w.off, err = w.sys.StartOld(w.r.Old)
	return err
}

// portFree stops when another program has the port that the new HOPS will listen on.
func (w *work) portFree(context.Context) error {
	port, err := w.port()
	if err != nil {
		return err
	}
	holder, err := w.sys.PortHolder(port)
	if err != nil {
		return err
	}
	if holder != "" {
		return &portTaken{port, holder}
	}
	return nil
}

// port is the one HOPS is set to, as far as that is known.
func (w *work) port() (int, error) {
	if len(w.r.Ports) > 0 && w.r.Ports[0] > 0 {
		return w.r.Ports[0], nil
	}
	return lastPort(cmp.Or(w.r.Old.DataDir, w.r.Data))
}

type portTaken struct {
	port   int
	holder string
}

func (p *portTaken) Error() string {
	return string(words("another program is using port %d, which HOPS needs: %s", p.port, prose(p.holder)))
}

func (w *work) copyData(ctx context.Context) error {
	if w.r.DataWas {
		was, err := w.sys.Owners(w.r.Data, false)
		if err != nil {
			return err
		}
		w.r.Owners = &was
	}
	switch {
	case w.kind() == FreshInstall:
		if err := mkdir(w.incoming()); err != nil {
			return err
		}
		return w.sys.Own(w.incoming())
	case w.kind() == Move:
		if err := w.copyTree(ctx, w.r.Old.DataDir, w.incoming()); err != nil {
			return err
		}
		return w.sys.Own(w.incoming())
	case w.keepsCopy():
		if err := w.copyTree(ctx, w.r.Data, w.copied()); err != nil {
			return err
		}
		return w.sys.Private(w.copied())
	}
	return nil
}

func (w *work) copyTree(ctx context.Context, from, to string) error {
	w.tell("Copying your data.")
	tree, err := many.CopyTree(ctx, from, to)
	if err := w.unlessLeft(err); err != nil {
		return err
	}
	w.tell("Your data is copied, and the copy is the same as the original.")
	for _, left := range tree.LeftOut {
		w.tell(words("%s wasn't copied: that folder is the disk's own, not HOPS's.", left))
	}
	if tree.Relinked > 0 {
		w.tell(relinked(tree.Relinked))
	}
	return nil
}

// unlessLeft takes a *Leftover for what it is: the work is done, and the last lines say what is still there.
func (w *work) unlessLeft(err error) error {
	left := (*Leftover)(nil)
	if !errors.As(err, &left) {
		return err
	}
	folders := make([]prose, len(left.Folders))
	for i, f := range left.Folders {
		folders[i] = words("%s", f)
	}
	if left.Unconfirmed {
		w.r.Keep = append(w.r.Keep, left.Folders...)
		w.note(words("The disk didn't confirm that it has kept your data, so the copies used on the way are still in %s. Restart this computer and see that HOPS opens "+
			"with everything in it. After that you can delete them.", list(folders)))
	} else {
		w.note(words("A copy of your data that is no longer needed couldn't be removed: %s. You can delete it.", list(folders)))
	}
	return nil
}

// note is something for the last lines. It is in the record, so that a later run still says it.
func (w *work) note(p prose) {
	if !slices.Contains(w.r.Notes, string(p)) {
		w.r.Notes = append(w.r.Notes, string(p))
	}
}

// uncopyData removes the copies: undoing the step after it has put them there, or never took them.
func (w *work) uncopyData() error {
	for _, dir := range []string{w.incoming(), w.copied()} {
		if slices.Contains(w.r.Keep, dir) {
			continue
		}
		if err := do.RemoveAll(dir + ".new"); err != nil { // of a CopyTree that was cut off
			return couldnt("remove the unfinished copy in", dir+".new", err)
		}
		if there, err := exists(dir); err != nil {
			return err
		} else if !there {
			continue
		}
		if still, err := discard(dir); err != nil {
			return couldnt("remove the copy in", still, err)
		}
	}
	return clearUnneeded(w.r.Data)
}

func (w *work) placeData(context.Context) error {
	if w.takesPlace() {
		if err := w.swap(w.incoming(), w.r.Data, cmp.Or(w.r.Aside, SetAside(w.r.Data, w.stamp()))); err != nil {
			return err
		}
	}
	return w.sys.Own(w.r.Data)
}

func (w *work) unplaceData() error {
	if err := many.Settle(w.r.Data); err != nil {
		return err
	}
	if w.r.Aside != "" { // of a copy to there that was cut off
		if err := do.RemoveAll(w.r.Aside + ".new"); err != nil {
			return couldnt("remove the unfinished copy in", w.r.Aside+".new", err)
		}
	}
	if err := w.oldDataBack(); err != nil {
		return err
	}
	if err := w.closeNewer(); err != nil {
		return err
	}
	if w.r.Owners == nil {
		return nil
	}
	return w.sys.GiveBack(w.r.Data, *w.r.Owners)
}

// oldDataBack puts the data that was there back in its place, when it made way or the new HOPS may have changed it.
func (w *work) oldDataBack() error {
	from := w.r.Aside
	switch {
	case w.r.DataBack || w.kind() == Repair || w.keepsCopy() && !w.r.Changed:
		return nil
	case w.keepsCopy():
		from = w.copied()
	}
	newer := cmp.Or(w.r.Newer, w.incoming())
	waiting, err := exists(newer)
	if err != nil {
		return err
	}
	if from == "" { // there was none
		if there, err := exists(w.r.Data); err != nil {
			return err
		} else if there && !waiting { // both: it never took its place, so what is there now is no work of this run
			if err := rename(w.r.Data, newer); err != nil {
				return err
			}
			if err := syncDir(filepath.Dir(w.r.Data)); err != nil {
				return err
			}
		}
		w.r.DataBack = true
		return nil
	}
	if there, err := exists(from); err != nil {
		return err
	} else if !there && !waiting {
		return &problem{"the data as it was before isn't in " + named(from) + " any more", fs.ErrNotExist}
	}
	if err := w.swap(from, w.r.Data, newer); err != nil {
		return err
	}
	w.r.DataBack = true
	return nil
}

// closeNewer closes the newer data that is kept to all but root: it has the password in it, though not in words.
func (w *work) closeNewer() error {
	if w.r.Newer == "" {
		return nil
	}
	if there, err := exists(w.r.Newer); err != nil || !there {
		return err
	}
	return w.sys.Private(w.r.Newer)
}

// swap is Swap that can be done again after a power cut cut it off, and is then finished. It is done when from is gone.
func (w *work) swap(from, dst, aside string) error {
	if err := many.Settle(dst); err != nil {
		return err
	}
	var there [3]bool
	for i, p := range []string{from, dst, aside} {
		var err error
		if there[i], err = exists(p); err != nil {
			return err
		}
	}
	switch waits, placed, madeWay := there[0], there[1], there[2]; {
	case !waits:
		return nil
	case !madeWay:
	case !placed: // cut off between the 2 renames
		if err := rename(from, dst); err != nil {
			return err
		}
		return syncDir(filepath.Dir(dst))
	default:
		// dst can't be renamed, so the folders were copied, and Settle has made dst the one or the other. from goes last, and
		// what dst first held is whole in aside as soon as that is there.
		same, err := sameContent(from, dst)
		if err != nil {
			return err
		}
		unneeded := aside
		if same {
			unneeded = from
		}
		if still, err := discard(unneeded); err != nil {
			return couldnt("remove the copy that is no longer needed in", still, err)
		}
		if same {
			return nil
		}
	}
	return w.unlessLeft(many.Swap(from, dst, aside))
}

// sameContent: 2 data folders have the same names in them, with the same content and permissions.
func sameContent(a, b string) (bool, error) {
	ctx := context.Background()
	one, err := openFolder(a)
	if err != nil {
		return false, err
	}
	defer one.close()
	all, err := one.scan(ctx, false)
	if err != nil {
		return false, err
	}
	for i := range all.entries {
		if e := &all.entries[i]; e.info.Mode().IsRegular() {
			if e.sum, err = one.read(ctx, *e, func([]byte) error { return nil }); err != nil {
				return false, err
			}
		}
	}
	other, err := openFolder(b)
	if err != nil {
		return false, err
	}
	defer other.close()
	differs, err := other.differs(ctx, all, false)
	return differs == "", err
}

func (w *work) placeProgram(context.Context) error {
	w.tell(words("Putting HOPS %s in place.", w.r.ToVersion))
	if w.r.ProgramWas {
		if err := rename(w.l.Program(), w.keptProgram()); err != nil {
			return err
		}
	}
	return w.nameProgram()
}

// nameProgram gives the new program, which is beside its place, its name.
func (w *work) nameProgram() error {
	if err := rename(w.newProgram(), w.l.Program()); err != nil {
		return err
	}
	if err := syncDir(w.l.ProgramDir()); err != nil {
		return err
	}
	return w.sys.Label(w.l.Program())
}

func (w *work) unplaceProgram() error {
	kept, err := exists(w.keptProgram())
	if err != nil {
		return err
	}
	switch {
	case kept:
		err = rename(w.keptProgram(), w.l.Program())
	case !w.r.ProgramWas:
		if err = do.RemoveAll(w.l.Program()); err != nil {
			err = couldnt("remove", w.l.Program(), err)
		}
	}
	if err != nil {
		return err
	}
	return syncDir(w.l.ProgramDir())
}

func (w *work) placeUnit(context.Context) error {
	switch w.r.Unit {
	case unitWasReplaced:
		text, there, err := readUnit(w.l.Unit())
		if err != nil {
			return err
		}
		if there {
			if err := writeUnitFile(w.keptUnit(), text); err != nil {
				return err
			}
		}
	case unitWasMoved:
		if err := w.sys.MoveUnit(w.l.Unit(), w.keptUnit()); err != nil {
			return err
		}
	}
	return w.sys.WriteUnit(w.unit)
}

func (w *work) unplaceUnit() error {
	if w.r.Unit != unitWasMoved { // of a step that was cut off; for that one, MoveUnit does this
		for _, half := range []string{unitCopying, unitMoved} {
			if err := do.RemoveAll(w.l.Unit() + half); err != nil {
				return couldnt("remove the unfinished file", w.l.Unit()+half, err)
			}
		}
	}
	kept, err := exists(w.keptUnit())
	if err != nil {
		return err
	}
	switch w.r.Unit {
	case unitWasNone:
		return w.takeNewUnitAway(false)
	case unitWasReplaced:
		if !kept {
			return nil // it never made way
		}
		text, _, err := readUnit(w.keptUnit())
		if err != nil {
			return err
		}
		return w.sys.WriteUnit(text)
	}
	// MoveUnit has both parts whole at the one place before it takes the first, the file, from the other.
	still := w.r.UnitFile && !kept
	if !w.r.UnitFile {
		changes, err := exists(w.keptUnit() + ".d")
		if err != nil {
			return err
		}
		still = !changes
	}
	if still {
		return nil // it never made way, or is back already
	}
	if err := w.takeNewUnitAway(kept); err != nil {
		return err
	}
	return w.sys.MoveUnit(w.keptUnit(), w.l.Unit())
}

// takeNewUnitAway takes the new service file out of systemd's sight, unless what is there is the old one, on its way out or
// back. Moving it is how systemd is told.
func (w *work) takeNewUnitAway(kept bool) error {
	there, err := exists(w.l.Unit())
	if err != nil {
		return err
	}
	if !there {
		return nil
	}
	if kept {
		if same, err := sameAsIs(w.keptUnit(), w.l.Unit()); err != nil || same {
			return err
		}
	}
	away := filepath.Join(w.keeping(), "unneeded.service")
	return w.sys.MoveUnit(w.l.Unit(), away)
}

// lookAgain sees that no HOPS has come to use the old data since it was stopped: one that cron starts, say.
func (w *work) lookAgain(context.Context) error {
	old := w.r.Old
	old.PID = 0 // it has ended, and another program may have its number now
	if old.DataDir == "" {
		old = hopsfind.Install{Kind: hopsfind.ByHand, DataDir: w.r.Data}
	}
	err := w.sys.Stop(old)
	if still := (*StillRunning)(nil); errors.As(err, &still) {
		return &StillRunning{HOPS: still.HOPS, Again: true, Unsure: still.Unsure}
	}
	return err
}

func (w *work) newBootOn(context.Context) error { return w.sys.SetBoot(ourService, true) }
func (w *work) newBootOff() error {
	if there, err := exists(w.l.Unit()); err != nil || !there {
		return err
	}
	return w.sys.SetBoot(ourService, false)
}

func (w *work) startNew(context.Context) error {
	w.tell(words("Starting HOPS %s.", w.r.ToVersion))
	return w.sys.Start(ourService)
}

// stopNewForGood also keeps it from starting with the computer, and does that first: after a power cut in between, it would
// run again, and the next run would go on from the step after this one.
func (w *work) stopNewForGood() error {
	if err := w.newBootOff(); err != nil {
		return err
	}
	w.r.Undone = append(w.r.Undone, stepBootOn)
	return w.stopNew()
}

func (w *work) stopNew() error {
	return w.sys.Stop(hopsfind.Install{Program: w.l.Program(), DataDir: w.r.Data, Service: ourService, Kind: hopsfind.SystemService})
}

// checkNew waits until HOPS is ready. If it doesn't get so, what it wrote is kept: undoing takes the service away.
func (w *work) checkNew(ctx context.Context) error {
	w.tell("Checking that it opens.")
	since := w.sys.Now()
	err := WaitNew(ctx, w.sys, w.r.Data, w.r.Host, w.r.Ports, w.r.ToVersion, w.say)
	if err != nil && ctx.Err() == nil {
		w.keepLog(w.sys.Log(ourService, since))
	}
	return err
}

// keepLog writes the log of a HOPS that didn't work in the program folder.
func (w *work) keepLog(log string) {
	file := w.l.FailedLog()
	err := do.RemoveAll(file)
	if err == nil {
		err = writeNewFile(file, strings.NewReader(log+"\n"))
	}
	if err != nil {
		w.tell(words("What HOPS wrote while it started couldn't be kept in %s: %s", file, prose(hopsfind.Shown(err.Error()))))
	}
}

// ---- when it works ----

// finish is the end of an install that works.
func (w *work) finish() Outcome {
	made := w.r.Made
	if earlier, err := w.l.ReadKeptRecord(); err != nil {
		w.tell(words("What was written about the HOPS of the upgrade before this one can't be read (%s). It isn't needed any more.", prose(hopsfind.Shown(err.Error()))))
	} else if earlier != nil { // uninstall goes by the newest record only
		w.r.Made.Account = w.r.Made.Account || earlier.Made.Account
		w.r.Made.Group = w.r.Made.Group || earlier.Made.Group
	}
	if err := w.about(stepTidy, StageChecked); err != nil {
		if w.resumed { // it may have been used since, so nothing is put back
			return Outcome{OK: true, Text: w.worked(err)}
		}
		w.r.Made = made
		return w.putBack(err)
	}
	return w.tidy()
}

// tidy gives what is kept its final names, in the place of what the upgrade before kept, and removes what isn't needed. HOPS
// works, so nothing here is undone: what fails is said, and the next run of the command does it.
func (w *work) tidy() Outcome {
	var failed error
	for _, one := range []func() error{w.keepData, w.closeAside, w.keepProgram} {
		if failed = one(); failed != nil {
			break // the kept program and data go together
		}
	}
	unit := w.l.Unit()
	// The first 3 are install.sh's of before.
	for _, p := range []string{w.l.Program() + ".prev", w.l.Program() + ".failed", unit + ".prev", w.newProgram(), w.l.FailedLog()} {
		if err := do.RemoveAll(p); err != nil {
			w.note(words("%s is no longer needed, but couldn't be removed. You can delete it.", p))
		}
	}
	if failed == nil {
		failed = w.l.ClearRecord()
	}
	return Outcome{OK: true, Text: w.worked(failed)}
}

// keepData gives the copy of the data its final name.
func (w *work) keepData() error {
	if !w.keepsCopy() {
		return nil
	}
	return w.replace(w.copied(), Previous(w.r.Data), "")
}

// replace gives a folder that is on its way its final name. What has that name goes to aside, or is removed when that is "".
// It is done when from is gone.
func (w *work) replace(from, to, aside string) error {
	if err := clearUnneeded(to); err != nil { // of a run that was cut off here
		return err
	}
	if there, err := exists(from); err != nil || !there {
		return err
	}
	was, err := exists(to)
	if err != nil {
		return err
	}
	switch {
	case was && aside != "":
		if err := rename(to, aside); err != nil {
			return err
		}
	case was:
		still, err := discard(to)
		if err != nil && still == to {
			return couldnt("remove", to, err)
		}
		if err != nil {
			w.note(words("%s is no longer needed, but couldn't be removed. You can delete it.", still))
		}
	}
	if err := rename(from, to); err != nil {
		return err
	}
	return syncDir(filepath.Dir(to))
}

// closeAside closes the other data that made way to all but root. A folder that had nothing in it goes.
func (w *work) closeAside() error {
	if w.r.Aside == "" {
		return nil
	}
	there, err := exists(w.r.Aside)
	if err != nil || !there {
		return err
	}
	in, err := os.ReadDir(w.r.Aside)
	if err != nil {
		return couldnt("read the folder", w.r.Aside, err)
	}
	if len(in) > 0 {
		return w.sys.Private(w.r.Aside)
	}
	if err := do.Remove(w.r.Aside); err != nil {
		return couldnt("remove the empty folder", w.r.Aside, err)
	}
	return nil
}

// keepProgram gives the folder for going back its final name, with this run's record in it.
func (w *work) keepProgram() error {
	if there, err := exists(w.keeping()); err != nil || !there {
		return err
	}
	if w.kind() == Repair {
		return w.keepAfterRepair()
	}
	b, err := os.ReadFile(w.l.RecordFile())
	if err != nil {
		return couldnt("read", w.l.RecordFile(), err)
	}
	record := filepath.Join(w.keeping(), filepath.Base(w.l.KeptRecordFile()))
	if err := do.RemoveAll(record); err != nil {
		return couldnt("remove", record, err)
	}
	if err := writeNew(record, b); err != nil {
		return err
	}
	if err := syncDir(w.keeping()); err != nil {
		return err
	}
	aside := ""
	if !w.keepsCopy() { // the screen didn't say that it goes
		aside = w.l.KeptSetAside(w.stamp())
	}
	return w.replace(w.keeping(), w.l.Kept(), aside)
}

// keepAfterRepair: what a repair replaced was this same version, so it goes, and the HOPS kept for going back stays. Only
// a program or a service that wasn't the repaired one's is kept.
func (w *work) keepAfterRepair() error {
	unneeded := []string{w.newProgram()}
	if w.r.Old.Program == w.l.Program() {
		unneeded = append(unneeded, w.keptProgram())
	}
	if w.r.Unit == unitWasReplaced {
		unneeded = append(unneeded, w.keptUnit())
	}
	for _, p := range unneeded {
		if err := do.RemoveAll(p); err != nil {
			return couldnt("remove", p, err)
		}
	}
	in, err := os.ReadDir(w.keeping())
	if err != nil {
		return couldnt("read the folder", w.keeping(), err)
	}
	if len(in) == 0 {
		if err := do.Remove(w.keeping()); err != nil {
			return couldnt("remove the empty folder", w.keeping(), err)
		}
		return nil
	}
	to := w.l.Kept()
	if there, err := exists(to); err != nil {
		return err
	} else if there {
		to = filepath.Join(to, "set-aside-"+w.stamp())
	}
	return w.replace(w.keeping(), to, "")
}

// ---- a data folder that was never finished, and no record of it ----

// settleFirst makes a data folder whole that a copy was never finished in. The HOPS that uses it is off meanwhile.
func (w *work) settleFirst(p Plan) Outcome {
	old := p.Old
	if old != nil {
		if err := stoppable(*old); err != nil {
			return Outcome{Text: w.notSettled(p, err, false)}
		}
		if old.Kind == hopsfind.SystemService {
			if err := w.sys.SetBoot(old.Service, false); err != nil {
				return Outcome{Text: w.notSettled(p, errors.Join(err, w.backOn(old)), false)}
			}
		}
		if err := w.sys.Stop(*old); err != nil {
			return Outcome{Text: w.notSettled(p, errors.Join(err, w.backOn(old)), false)}
		}
	}
	w.tell(words("Making %s whole.", p.Settle))
	if err := many.Settle(p.Settle); err != nil {
		return Outcome{Text: w.notSettled(p, err, old != nil)}
	}
	if old != nil {
		if err := w.backOn(old); err != nil {
			w.tell(words("HOPS couldn't be started again: %s", prose(hopsfind.Shown(err.Error()))))
		}
	}
	return Outcome{Again: true, Text: w.settled(p.Settle)}
}

// backOn starts a HOPS again as it was.
func (w *work) backOn(old *hopsfind.Install) error {
	var err error
	if old.PID != 0 {
		_, err = w.sys.StartOld(*old)
	}
	if old.Enabled && old.Kind == hopsfind.SystemService {
		err = errors.Join(err, w.sys.SetBoot(old.Service, true))
	}
	return err
}

// stampOf is a moment in the name of a folder.
func stampOf(t time.Time) string { return hopstime.FileStamp(t) }
