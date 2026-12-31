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
// failure at any moment, or Ctrl+C, ends with the old one back.
//
// There is 1 list of steps (jobs, below) for every action. A step that fails is undone with all those before it, the last one
// first; every undo goes by what is there, as the step may have been done partly, or not at all.
//
// Nothing is written down for a power cut: the next run looks at the computer and decides, as on any other. So the last column
// matters: whatever a cut leaves, that run finds all the data, and never 2 HOPSes, or one that starts on data that isn't complete.
//
//	F = FreshInstall, D = UseDataInPlace, U = UpgradeInPlace, M = Move, R = Repair. DATA is work.data (/var/lib/hops, or
//	for U and R where the HOPS in place has it), PREV is /opt/hops/previous. "Old" is the HOPS that is upgraded.
//
//	step      for     what it does                          how it is undone                      a power cut in the middle leaves
//	--------  ------  ------------------------------------  ------------------------------------  --------------------------------------
//	(begin)   all     looks at what is there; makes         the folder goes, if it is empty       an empty /opt/hops
//	                  /opt/hops
//	folder    all     /opt/hops becomes root's alone;       what was made goes; the folder's      the old HOPS running, as it was
//	                  what a run that was cut off left      owner and permissions come back
//	                  makes way under a new name;
//	                  PREV.incoming is made; the new
//	                  program is written beside its place
//	                  (hops.new)
//	account   all     the account hops; works out the new   the account goes, if this run         the same; perhaps an account hops,
//	                  service file                          made it                               which the next run uses
//	boot off  U M R   the old one's service no longer       on again, if it was                   the old one doesn't start by itself
//	                  starts with the computer
//	stop      U M R   stops the old one, and sees that it   started again, if it was running      the same
//	                  stays stopped
//	port      all     sees that no other program has the    -                                     the same
//	                  port
//	copy      F M     DATA.incoming: a copy of the old      removed                               the same, and part of a copy
//	                  data, or an empty folder; to hops                                           (DATA.incoming.new)
//	          U D     DATA.previous.incoming: a copy of     removed
//	                  DATA, for root alone
//	          all     whose DATA is, is noted
//	data      F M     DATA.incoming takes DATA's place;     they change places again, and what    no DATA, or one that isn't complete
//	                  what was there goes to                was there gets its owners back        (Settle), or either of the 2; nothing
//	                  DATA.set-aside-<time>; to hops                                              starts
//	          U D R   DATA is given to hops                 U D, if the new HOPS was started:     DATA, which only root can use
//	                                                        the copy takes DATA's place.
//	                                                        All: it gets its owners back
//	unit      all     hops.service. HOPS's own: a copy to   the copy is written back; or the      no service file, or the new one, which
//	                  PREV.incoming, then written over.     new file goes and the old one         doesn't start with the computer
//	                  Another: moved there with its         comes back with its changes
//	                  changes, then the new one written
//	program   all     what is at /opt/hops/hops is copied   the copy gets its name back           the old program, or the new one
//	                  to PREV.incoming; hops.new gets its
//	                  name
//	look      U D M R sees once more that no HOPS uses      -                                     the same
//	                  the old data
//	boot on   all     the new service starts with the       off                                   all in place; the new HOPS may start
//	                  computer                                                                    with the computer
//	start     all     starts it                             stopped                               the same, and running until then
//	check     all     waits until it says it is ok, and     - (what it wrote is kept)             the same
//	                  is this version
//	tidy      all     the .incoming copies get their kept   never: from here on, a failure is     the new HOPS in use; the next upgrade
//	                  names, in the place of those of the   only said                             sets aside what still has its name of
//	                  upgrade before; what isn't needed                                           on the way
//	                  goes
//
// "unit" comes before "program", so that undoing gets rid of the new program first: that makes the room on a full disk that
// writing the old service file back takes.
//
// Start at boot is off from "boot off" to "boot on", and in the undo until everything is back. So a power cut can leave no
// HOPS that starts with the computer, but never 2, and never one whose program or data isn't complete.

// Outcome is how a run ended.
type Outcome struct {
	OK bool // HOPS runs as it was planned
	// Again: a data folder is complete again (Plan.Settle), so look at this computer again and Decide.
	Again bool
	Text  string // the last lines the admin reads
}

// With is what Run has to know besides the plan.
type With struct {
	Program     string // the file of the program to install: this one's own
	Version     string // its version
	FromVersion string // the version of the HOPS that is there, "" if it couldn't be read
	// Ports is where HOPS may answer: the port saved in its settings first, if that is known, then the one it last had.
	Ports   []int
	Address string // this computer's address on its network, for the last lines; "" if it isn't known
	Options Options
	// Works is called once the new HOPS has passed its check: from then on nothing is undone. It may be nil.
	Works func()
}

// The steps, by their names in the table.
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
)

// job is one thing that Run does, and how that is undone.
type job struct {
	name  string
	when  func(*work) bool // nil: always
	do    func(*work, context.Context) error
	undo  func(*work) error    // nil: there is nothing to undo
	after func(*work) []string // the steps whose undoing has to have worked before this one can be undone
}

func jobs() []job {
	return []job{
		{stepFolder, nil, (*work).makeFolder, (*work).unmakeFolder, needs(stepUnit, stepProgram)},
		{stepAccount, nil, (*work).makeAccount, (*work).unmakeAccount, needs(stepStart, stepUnit, stepData)},
		{stepBootOff, func(w *work) bool { return w.old.Kind == hopsfind.SystemService }, (*work).oldBootOff, (*work).oldBootOn, (*work).oldNeeds},
		{stepStop, (*work).hadOld, (*work).stopOld, (*work).startOld, (*work).oldNeeds},
		{stepPort, nil, (*work).portFree, nil, nil},
		{stepCopy, nil, (*work).copyData, (*work).uncopyData, needs(stepData)},
		{stepData, nil, (*work).placeData, (*work).unplaceData, needs(stepStart, stepBootOn)},
		{stepUnit, nil, (*work).placeUnit, (*work).unplaceUnit, needs(stepStart, stepBootOn)},
		{stepProgram, nil, (*work).placeProgram, (*work).unplaceProgram, needs(stepStart, stepBootOn)},
		{stepLook, func(w *work) bool { return w.p.Action != FreshInstall }, (*work).lookAgain, nil, nil},
		{stepBootOn, nil, (*work).newBootOn, (*work).newBootOff, needs(stepStart)},
		{stepStart, nil, (*work).startNew, (*work).stopNew, nil},
		{stepCheck, nil, (*work).checkNew, nil, nil},
	}
}

func needs(names ...string) func(*work) []string { return func(*work) []string { return names } }

// oldNeeds is what has to be back before the old HOPS may start: what it uses itself, and never beside the new one.
func (w *work) oldNeeds() []string {
	all := []string{stepStart, stepBootOn}
	if w.p.Action != Move {
		all = append(all, stepData)
	}
	if w.old.Program == w.l.Program() {
		all = append(all, stepProgram)
	}
	if w.old.Service == w.l.Service() {
		all = append(all, stepUnit)
	}
	return all
}

// unitWas is what becomes of the service hops that was there.
type unitWas int

const (
	unitWasNone     unitWas = iota // there was none
	unitWasReplaced                // HOPS's own: its file is written anew, and the changes made to it stay
	unitWasMoved                   // another one: its file and its changes make way
)

// many are the steps that are made of many others, so that a test can also make each of them fail as a whole.
var many = struct {
	CopyTree func(ctx context.Context, src, dst string, comparing func()) (Tree, error)
	Swap     func(newDir, dst, aside string) error
	Settle   func(dst string) error
}{CopyTree, Swap, Settle}

// work is an install under way, with all that undoing it needs.
type work struct {
	sys  Sys
	l    Layout
	p    Plan
	with With
	say  func(string)
	step string // that is being done

	// What begin finds.
	at         time.Time        // when this began
	old        hopsfind.Install // the HOPS that was here; empty if there was none
	wasRunning bool
	wasEnabled bool
	data       string  // the data folder of the new HOPS
	dataWas    bool    // it was there
	aside      string  // where that goes when other data takes its place, "" if it stays
	unitWas    unitWas // what becomes of the service hops that was there
	unitFile   bool    // its file was there, and not only changes made to it
	programWas bool    // there was something called hops in the program folder
	folderWas  *Owners // whose the program folder was; nil if this run made it

	// What the steps do.
	folders  []string // the folders that this run made to get to the program folder
	madeWay  []string // what an earlier run left, under these names, and this one set aside
	keeps    bool     // the folder for what is kept is made
	unit     string   // the text of the new service file
	made     Made     // of the account hops
	owners   *Owners  // whose data was, and what is in it; nil before that was looked at
	keep     []string // copies that stay until the computer was restarted: the disk didn't confirm the change they were for
	changed  bool     // the new HOPS was started, so its data may not be what it was
	dataBack bool     // undoing: what was in data before is there again
	said     []string // what the last lines have to say besides

	// busy is a HOPS that something started on the old data meanwhile. The old one isn't started beside it.
	busy *StillRunning
	off  bool // the old one was started by hand and has ended, so only the admin can start it

	asked bool // the old one, which ran, was told to stop
}

func (w *work) incoming() string { return Incoming(w.data) }           // the new data on its way
func (w *work) copied() string   { return Incoming(Previous(w.data)) } // the copy of the data that is upgraded in place
func (w *work) keeping() string  { return Incoming(w.l.Kept()) }       // what is kept for going back, on its way
func (w *work) stamp() string    { return hopstime.FileStamp(w.at) }   // this run, in the name of a folder
func (w *work) tell(p prose) { // for the terminal and the log
	var on page
	on.put("", p)
	w.say(strings.TrimSuffix(on.done(), "\n"))
}
func (w *work) hadOld() bool     { return w.old.DataDir != "" }
func (w *work) keptUnit() string { return filepath.Join(w.keeping(), w.l.unitName()) }
func (w *work) keptProgram() string {
	return filepath.Join(w.keeping(), filepath.Base(w.l.Program()))
}
func (w *work) newProgram() string { return w.l.Program() + ".new" }

// takesPlace: the new HOPS gets data that is made or copied, rather than what is in its folder now.
func (w *work) takesPlace() bool { return w.p.Action == Move || w.p.Action == FreshInstall }

// keepsCopy: the data is upgraded where it is, with a copy beside it.
func (w *work) keepsCopy() bool { return w.p.Action == UpgradeInPlace || w.p.Action == UseDataInPlace }

// Run does a plan that installs something, or only makes a data folder complete (Plan.Settle). On any failure, and when ctx
// is cancelled, everything is put back as it was. say gets a line for each thing that is done.
func Run(ctx context.Context, sys Sys, l Layout, p Plan, with With, say func(string)) Outcome {
	w := &work{sys: sys, l: l, p: p, with: with, say: say, at: sys.Now(), data: l.Data()}
	if waits, ok := sys.(interface{ sayOn(tell func(prose)) }); ok { // Windows's, whose services can take minutes to stop
		waits.sayOn(w.tell)
	}
	if p.Action == FinishCopy {
		return w.finishCopy()
	}
	if err := w.begin(); err != nil {
		if left := w.removeFolders(); left != nil {
			err = also(err, left)
		}
		return Outcome{Text: w.notBegun(err)}
	}
	for _, s := range jobs() {
		if s.when != nil && !s.when(w) {
			continue
		}
		w.step = s.name
		if err := ctx.Err(); err != nil {
			return w.putBack(err)
		}
		if err := s.do(w, ctx); err != nil {
			return w.putBack(err)
		}
	}
	if err := ctx.Err(); err != nil { // while the last answer was on its way
		return w.putBack(err)
	}
	if with.Works != nil {
		with.Works()
	}
	return w.tidy()
}

// begin finds out all that undoing needs, and refuses what couldn't work. It changes nothing but the program folder.
func (w *work) begin() error {
	if !slices.Contains(installs, w.p.Action) || !w.sys.Root() || w.with.Version == "" {
		return &problem{"there is nothing here that can be installed, or this isn't run as root", fs.ErrInvalid}
	}
	if p := w.p; p.Old != nil && p.Action != FreshInstall && p.Action != UseDataInPlace { // of those, all that is known is a folder
		w.old = *p.Old
		w.wasRunning, w.wasEnabled = p.Old.PID != 0, p.Old.Kind == hopsfind.SystemService && p.Old.Enabled
		if err := stoppable(*p.Old); err != nil {
			return err
		}
		if p.Action != Move && !sameData(p.Old.DataDir, w.data) {
			w.data = p.Old.DataDir
		}
	}
	err := w.whatOfUnit()
	if err != nil {
		return err
	}
	if w.programWas, err = exists(w.l.Program()); err != nil {
		return err
	}
	if w.dataWas, err = exists(w.data); err != nil {
		return err
	}
	if w.dataWas && w.takesPlace() {
		w.aside = SetAside(w.data, w.stamp())
	}
	return w.makeFolders()
}

// whatOfUnit finds out what has to become of the service hops that is there now.
func (w *work) whatOfUnit() error {
	text, there, err := readUnit(w.l.Unit())
	if err != nil {
		return err
	}
	changes, dropIns := false, w.l.UnitDropIns()
	if dropIns != "" {
		if changes, err = exists(dropIns); err != nil {
			return err
		}
	}
	w.unitFile = there
	regular := true // a link is somebody's own, and stays one
	if there {
		info, err := os.Lstat(w.l.Unit())
		if err != nil {
			return couldnt("look at", w.l.Unit(), err)
		}
		regular = info.Mode().IsRegular()
	}
	old := w.p.Old
	its := old != nil && old.Service == w.l.Service()
	switch {
	case !there && !changes:
		return nil
	case w.p.KeepUnit, its && w.p.Action == Move, !there, its && !(regular && isInstallers(text)):
		w.unitWas = unitWasMoved
		return nil
	case !regular || !isInstallers(text):
		return &problem{"there is already a service called " + named(w.l.ServiceShown()) + " on this computer that isn't HOPS's: " + named(w.l.Unit()), fs.ErrExist}
	}
	w.unitWas = unitWasReplaced
	if given := w.with.Options.Host; given != "" && dropIns != "" && (old == nil || withoutBrackets(given) != withoutBrackets(old.Host)) {
		file, err := startsItsOwnWay(dropIns)
		if err != nil {
			return err
		}
		if file != "" {
			return &hostHasNoEffect{given, file}
		}
	}
	return nil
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
		w.folderWas = &was
	}
	for _, dir := range slices.Backward(missing) {
		if err := mkdir(dir); err != nil {
			return err
		}
		w.folders = append(w.folders, dir)
		if err := chmod(dir, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// removeFolders removes the folders that this run made to get to the program folder. One that has something in it stays:
// the log of this run, say.
func (w *work) removeFolders() error {
	for _, dir := range slices.Backward(w.folders) {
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
	w.tell(words("Getting HOPS %s ready.", w.with.Version))
	if err := w.sys.GiveBack(w.l.ProgramDir(), Owners{Mode: 0o755, Alone: true}); err != nil {
		return err
	}
	// A run that was cut off can have left the only copy of something under these names.
	for _, dir := range []string{w.keeping(), w.incoming(), w.copied()} {
		if err := do.RemoveAll(dir + ".new"); err != nil { // never a complete one
			return couldnt("remove the unfinished copy in", dir+".new", err)
		}
		there, err := exists(dir)
		if err != nil {
			return err
		}
		if !there || do.Remove(dir) == nil { // it was empty
			continue
		}
		to := SetAside(dir, w.stamp())
		if err := rename(dir, to); err != nil {
			return err
		}
		w.madeWay = append(w.madeWay, dir)
		w.note(words("%s was left by an earlier run of this command that was cut off. It is now called %s. Once HOPS opens with everything in it, you can delete that.", dir, to))
	}
	if err := mkdir(w.keeping()); err != nil {
		return err
	}
	w.keeps = true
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
	unneeded := []string{w.newProgram()}
	if w.keeps {
		unneeded = append(unneeded, w.keeping())
	}
	for _, p := range unneeded {
		if err := do.RemoveAll(p); err != nil {
			return couldnt("remove", p, err)
		}
	}
	for _, dir := range w.madeWay {
		if err := rename(SetAside(dir, w.stamp()), dir); err != nil {
			return err
		}
	}
	if w.folderWas != nil {
		return w.sys.GiveBack(w.l.ProgramDir(), *w.folderWas)
	}
	return nil
}

func (w *work) makeAccount(context.Context) error {
	made, warning, err := w.sys.Account()
	if w.made = made; err != nil {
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
	here.Data, here.Host = w.data, w.p.Host
	if w.unit, err = unitTextFor(w.l, here); err != nil {
		return err
	}
	if here.Container != "" {
		w.tell(words("This computer is a container (%s), so the service leaves out the protections that a container refuses. HOPS works the same without them.", here.Container))
	}
	return nil
}

func (w *work) unmakeAccount() error {
	if w.made == (Made{}) {
		return nil
	}
	return w.sys.RemoveAccount(w.made)
}

func (w *work) oldBootOff(context.Context) error { return w.sys.SetBoot(w.old.Service, false) }

func (w *work) oldBootOn() error {
	if !w.wasEnabled {
		return nil
	}
	return w.sys.SetBoot(w.old.Service, true)
}

func (w *work) stopOld(context.Context) error {
	if w.wasRunning {
		w.tell(w.system().stopping(w.oldName(), &w.old))
		w.asked = true
	}
	return w.sys.Stop(w.old)
}

// startOld starts the old HOPS, unless something else has: only 1 may use its data. One that was started by hand can only be
// started by the admin; then only whether it runs is found out.
func (w *work) startOld() error {
	if w.busy != nil {
		if err := w.stillBusy(); err != nil || w.busy != nil {
			return err
		}
	}
	if !w.wasRunning {
		return nil
	}
	if w.old.Kind == hopsfind.ByHand && errors.As(w.lookAgain(context.Background()), &w.busy) {
		return nil
	}
	var err error
	w.off, err = w.sys.StartOld(w.old)
	return err
}

// stillBusy looks once more whether what something started still runs: that was seen before everything else was put back, which can
// take minutes. busy is nil when nothing uses the old data any more, or when that couldn't be seen.
func (w *work) stillBusy() error {
	was := w.busy
	w.busy = nil
	err := w.sys.Stop(hopsfind.Install{Kind: hopsfind.ByHand, DataDir: cmp.Or(w.old.DataDir, w.data)}) // it has no number, so this only looks
	if still := (*StillRunning)(nil); errors.As(err, &still) {
		w.busy = was
		return nil
	}
	was.Ended = err == nil
	return err
}

// portFree stops when another program has the port that the new HOPS will listen on. When that isn't known, it isn't checked: the
// usual one may well be another program's.
func (w *work) portFree(context.Context) error {
	port := 0
	if len(w.with.Ports) > 0 {
		port = w.with.Ports[0]
	} else if last, err := lastPort(cmp.Or(w.old.DataDir, w.data)); err != nil {
		w.tell(words("Couldn't find out which port HOPS is set to, so this looks for it on port %d, the usual one.", last))
		return nil
	} else {
		port = last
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

type portTaken struct {
	port   int
	holder string
}

func (p *portTaken) Error() string {
	return string(words("another program is using port %d, which HOPS needs: %s", p.port, prose(p.holder)))
}

func (w *work) copyData(ctx context.Context) error {
	if w.dataWas {
		was, err := w.sys.Owners(w.data, false)
		if err != nil {
			return err
		}
		w.owners = &was
	}
	switch {
	case w.p.Action == FreshInstall:
		if err := mkdir(w.incoming()); err != nil {
			return err
		}
		return w.sys.Own(w.incoming())
	case w.p.Action == Move:
		if err := w.copyTree(ctx, w.old.DataDir, w.incoming()); err != nil {
			return err
		}
		return w.sys.Own(w.incoming())
	case w.keepsCopy():
		if err := w.copyTree(ctx, w.data, w.copied()); err != nil {
			return err
		}
		return w.sys.Private(w.copied())
	}
	return nil
}

func (w *work) copyTree(ctx context.Context, from, to string) error {
	w.tell(copying(w.p.DataSize))
	var comparing func()
	if takesMinutes(w.p.DataSize) { // comparing takes about as long as copying, and nothing else shows that it goes on
		comparing = func() { w.tell("All of it is copied. Now checking the copy against the original.") }
	}
	tree, err := many.CopyTree(ctx, from, to, comparing)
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
		w.keep = append(w.keep, left.Folders...)
		w.note(words("The disk didn't confirm that it has kept your data, so the copies used on the way are still in %s. Restart this computer and see that HOPS opens "+
			"with everything in it. After that you can delete them.", list(folders)))
	} else {
		w.note(words("A copy of your data that is no longer needed couldn't be removed: %s. You can delete it.", list(folders)))
	}
	return nil
}

// note is something for the last lines.
func (w *work) note(p prose) {
	if !slices.Contains(w.said, string(p)) {
		w.said = append(w.said, string(p))
	}
}

// uncopyData removes the copies: undoing the step after it has put them there, or never took them.
func (w *work) uncopyData() error {
	for _, dir := range []string{w.incoming(), w.copied()} {
		if slices.Contains(w.keep, dir) {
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
	return clearUnneeded(w.data)
}

func (w *work) placeData(context.Context) error {
	if w.takesPlace() {
		if err := w.swap(w.incoming(), w.data, SetAside(w.data, w.stamp())); err != nil {
			return err
		}
	}
	return w.sys.Own(w.data)
}

func (w *work) unplaceData() error {
	if err := w.oldDataBack(); err != nil {
		return err
	}
	if w.owners == nil {
		return nil
	}
	return w.sys.GiveBack(w.data, *w.owners)
}

// oldDataBack puts the data that was there back in its place, when it made way or the new HOPS may have changed it.
func (w *work) oldDataBack() error {
	if err := many.Settle(w.data); err != nil {
		return err
	}
	from := w.aside
	switch {
	case w.p.Action == Repair || w.keepsCopy() && !w.changed:
		return nil
	case w.keepsCopy():
		from = w.copied()
	default:
		if waiting, err := exists(w.incoming()); err != nil {
			return err
		} else if waiting { // it never took its place
			return nil
		}
	}
	if from != "" {
		if err := w.swap(from, w.data, w.incoming()); err != nil {
			// What Swap says is whole is what the new HOPS has used. Where the data is as it was before is for the screen to say: see beforeIn.
			if used := (*whole)(nil); errors.As(err, &used) {
				return used.failure
			}
			return err
		}
	} else if there, err := exists(w.data); err != nil { // there was none
		return err
	} else if there {
		if err := rename(w.data, w.incoming()); err != nil {
			return err
		}
		if err := syncDir(filepath.Dir(w.data)); err != nil {
			return err
		}
	}
	w.dataBack = true
	return nil
}

func (w *work) swap(from, dst, aside string) error { return w.unlessLeft(many.Swap(from, dst, aside)) }

func (w *work) placeProgram(context.Context) error {
	w.tell(words("Putting HOPS %s in place.", w.with.Version))
	if w.programWas {
		half := w.keptProgram() + ".new" // undoing puts keptProgram back, so that is only ever a complete one
		if err := copyAsIs(w.l.Program(), half); err != nil {
			return err
		}
		if err := rename(half, w.keptProgram()); err != nil {
			return err
		}
	}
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
	case !w.programWas:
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
	switch w.unitWas {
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
	if w.unitWas != unitWasMoved { // of a step that was cut off; for that one, MoveUnit does this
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
	switch w.unitWas {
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
	still := w.unitFile && !kept
	if !w.unitFile {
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
	old := w.old
	old.PID = 0 // it has ended, and another program may have its number now
	if old.DataDir == "" {
		old = hopsfind.Install{Kind: hopsfind.ByHand, DataDir: w.data}
	}
	err := w.sys.Stop(old)
	if still := (*StillRunning)(nil); errors.As(err, &still) {
		return &StillRunning{On: w.l.On, HOPS: still.HOPS, Again: true, Unsure: still.Unsure}
	}
	return err
}

func (w *work) newBootOn(context.Context) error { return w.sys.SetBoot(w.l.Service(), true) }
func (w *work) newBootOff() error {
	if there, err := exists(w.l.Unit()); err != nil || !there {
		return err
	}
	return w.sys.SetBoot(w.l.Service(), false)
}

func (w *work) startNew(context.Context) error {
	w.tell(words("Starting HOPS %s.", w.with.Version))
	w.changed = true
	return w.sys.Start(w.l.Service())
}

func (w *work) stopNew() error {
	return w.sys.Stop(hopsfind.Install{Program: w.l.Program(), DataDir: w.data, Service: w.l.Service(), Kind: hopsfind.SystemService})
}

// mayTake is how long the new HOPS may go without a good answer. macOS keeps a port from another account while connections of the
// program that had it are still being closed; launchd starts the new HOPS again until it gets through. That program is the old HOPS, or another
// one that the admin has just stopped, as the screen of what is in the way says.
func (w *work) mayTake() time.Duration {
	if w.l.On == Mac && (w.p.Another || w.hadOld() && w.old.User != w.l.Account()) {
		return portLimit
	}
	return quietLimit
}

// checkNew waits until HOPS is ready. If it doesn't get so, what it wrote is kept: undoing takes the service away.
func (w *work) checkNew(ctx context.Context) error {
	w.tell("Checking that it opens.")
	quiet := w.mayTake()
	if quiet > quietLimit {
		w.tell(words("macOS can keep the port of your old HOPS from the new one for a while, so this can take up to %s, and there is nothing you have to do.",
			hopstime.DurationWords(quiet)))
	}
	since := w.sys.Now()
	err := waitFor(ctx, w.sys, w.l, w.l.Service(), w.data, w.p.Host, w.with.Ports, w.with.Version, quiet, w.say)
	if err != nil && ctx.Err() == nil {
		w.keepLog(w.sys.Log(w.l.Service(), since))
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

// tidy gives what is kept its final names, in the place of what the upgrade before kept, and removes what isn't needed. HOPS
// works, so nothing here is undone: what fails is said.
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
	return Outcome{OK: true, Text: w.worked(failed)}
}

// keepData gives the copy of the data its final name.
func (w *work) keepData() error {
	if !w.keepsCopy() {
		return nil
	}
	return w.replace(w.copied(), Previous(w.data))
}

// replace gives a folder that is on its way its final name, and removes what has that name.
func (w *work) replace(from, to string) error {
	if err := clearUnneeded(to); err != nil {
		return err
	}
	if there, err := exists(to); err != nil {
		return err
	} else if there {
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
	if w.aside == "" {
		return nil
	}
	there, err := exists(w.aside)
	if err != nil || !there {
		return err
	}
	in, err := os.ReadDir(w.aside)
	if err != nil {
		return couldnt("read the folder", w.aside, err)
	}
	if len(in) > 0 {
		return w.sys.Private(w.aside)
	}
	if err := do.Remove(w.aside); err != nil {
		return couldnt("remove the empty folder", w.aside, err)
	}
	return nil
}

// keepProgram gives the folder with the old program and service its final name. Only an upgrade's screen said that what was
// kept there before is deleted. What a repair replaced was this same version, so that goes.
func (w *work) keepProgram() error {
	kept := w.l.Kept()
	there, err := exists(kept)
	if err != nil {
		return err
	}
	switch {
	case w.p.Action == Repair:
		var unneeded []string
		if w.old.Program == w.l.Program() {
			unneeded = append(unneeded, w.keptProgram())
		}
		if w.unitWas == unitWasReplaced {
			unneeded = append(unneeded, w.keptUnit())
		}
		for _, p := range unneeded {
			if err := do.RemoveAll(p); err != nil {
				return couldnt("remove", p, err)
			}
		}
		if there {
			kept = filepath.Join(kept, "set-aside-"+w.stamp())
		}
	case there && w.p.Action != UpgradeInPlace:
		if err := rename(kept, w.l.KeptSetAside(w.stamp())); err != nil {
			return err
		}
	}
	in, err := os.ReadDir(w.keeping())
	if err != nil {
		return couldnt("read the folder", w.keeping(), err)
	}
	if len(in) > 0 {
		return w.replace(w.keeping(), kept)
	}
	if err := do.Remove(w.keeping()); err != nil {
		return couldnt("remove the empty folder", w.keeping(), err)
	}
	return nil
}

// ---- a data folder that a copy was never finished in ----

// finishCopy makes that folder complete, and gives all of it to the account that the folder belongs to. The HOPS that uses it is off
// meanwhile, and stays off when it can't be done: it mustn't start on such data.
func (w *work) finishCopy() Outcome {
	folder := w.p.Settle
	if w.p.Old != nil {
		w.old = *w.p.Old
		if err := w.sys.Stop(w.old); err != nil {
			return Outcome{Text: w.notSettled(err)}
		}
	}
	w.tell(words("Making the data in %s complete.", folder))
	err := many.Settle(folder)
	if err == nil {
		var its Owners
		if its, err = w.sys.Owners(folder, true); err == nil {
			its.Alone = false
			err = w.sys.GiveBack(folder, its)
		}
	}
	if err != nil {
		var on error
		if w.old.Kind == hopsfind.SystemService && w.old.Enabled {
			on = w.sys.SetBoot(w.old.Service, false)
		}
		return Outcome{Text: w.stillIncomplete(err, on)}
	}
	if w.old.PID != 0 {
		if w.off, err = w.sys.StartOld(w.old); w.off || err != nil {
			return Outcome{Text: w.settledButOff(err)}
		}
	}
	return Outcome{Again: true, Text: w.settled()}
}
