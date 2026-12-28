package selfinstall

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// winCalls is what Windows itself is asked and told: each is 1 thing, and decides nothing. sys_windows.go has the real ones. An error is
// Windows's own; for what isn't there it is fs.ErrNotExist.
type winCalls interface {
	Admin() bool // this program was started as administrator
	Homes() ([]string, error)
	SeeAll() error                  // from here on this program can look inside every other one, as an administrator may
	Look() (hopsfind.Result, error) // every HOPS that is running

	AccountName(number string) (string, error)
	Service(name string) (windowsState, error)
	MakeService(u winUnit) error // it then starts when it is asked to
	ChangeService(u winUnit) error
	DeleteService(name string) error
	StartType(name string, to uint32) error
	StartAgain(name string, on bool) error // 5 seconds after it failed, or ended with a number that isn't 0
	StartService(name string) error        // neither this nor StopService waits
	StopService(name string) error

	// Rights is Windows's text about who may do what with a file or folder, or with a link itself.
	Rights(path string) (string, error)
	SetRights(path, text string) error
	// MakeFolder makes a folder with these rights from its first moment, "" for those that the folder it is in gives.
	MakeFolder(dir, text string) error

	Listeners() ([]listener, error)
	ProgramName(pid int) (string, error)
	Hold(pid int) (heldProgram, error)
	Netsh(words ...string) error
}

// heldProgram is a running program that is held on to, so that another one that gets its number isn't taken for it.
type heldProgram interface {
	Wait(limit time.Duration) (ended bool, err error)
	End() error // at once: it can't finish what it does
	Release()
}

// winSys is a Windows computer.
type winSys struct {
	layout   Layout
	win      winCalls
	note     func(string)
	health   func(host string, port int) (Health, error)
	now      func() time.Time
	sleep    func(time.Duration)
	unfiled  *winUnit // HOPS's service as it was, when there was no service.txt that says it
	logAt    int64    // how long HOPS's log was when it was started
	moved    bool     // MoveUnit has looked whether there is a service
	fileOnly bool     // service.txt was there without one
	placed   bool     // this run put the program in its place
	tell     func(prose)
}

func newWinSys(l Layout, win winCalls, note func(string)) *winSys {
	return &winSys{layout: l, win: win, note: note, health: askHealth, now: time.Now, sleep: time.Sleep, tell: func(prose) {}}
}

// sayOn is where the screen is told what a step waits for.
func (s *winSys) sayOn(tell func(prose)) { s.tell = tell }

// takeOver has every step make and rename files as Windows needs it. A folder is closed to ordinary accounts from its first moment: what is
// made in C:\ProgramData can otherwise be read by all of them, and this fills it with a copy of the data.
//
// It also has this program see every other one: that is off unless PowerShell started it. Without it, the screen names each one that couldn't be
// looked into.
func (s *winSys) takeOver() {
	if err := s.win.SeeAll(); err != nil {
		s.note(winFailed("switch on the right to look inside the other programs", err).Error())
	}
	do.Mkdir = func(dir string, _ fs.FileMode) error {
		text := ""
		if closedWhenMade(s.layout, dir) {
			text = adminRights().top
		}
		return s.win.MakeFolder(dir, text)
	}
	rename, remove := do.Rename, do.RemoveAll
	do.Rename = func(from, to string) error {
		return renamedProgram(to, heldAMoment(func() error { return rename(from, to) }, s.sleep))
	}
	do.RemoveAll = func(path string) error {
		return heldAMoment(func() error { return remove(path) }, s.sleep)
	}
}

func (s *winSys) Root() bool                                   { return s.win.Admin() }
func (s *winSys) Sudo() bool                                   { return true } // so that nothing is taken out of the lines to type, which have none
func (s *winSys) Now() time.Time                               { return s.now() }
func (s *winSys) Sleep(d time.Duration)                        { s.sleep(d) }
func (s *winSys) Health(host string, port int) (Health, error) { return s.health(host, port) }
func (s *winSys) UnitHere() (UnitOptions, error)               { return UnitOptions{}, nil }
func (s *winSys) Homes() ([]string, error) {
	homes, err := s.win.Homes()
	if err == nil && len(homes) == 0 {
		err = &inWords{"Windows named none", fs.ErrInvalid}
	}
	if err != nil {
		return nil, winFailed("look for the home folders of this computer's accounts", err)
	}
	return homes, nil
}

// winFailed is a failure in words, with what to do about those that a person can do something about.
func winFailed(what string, err error) error {
	reason := whyVirus(err)
	switch {
	case errors.Is(err, winGoesAway):
		reason = "Windows still has the old one in its list, until every window that shows it is closed. Close the Services window, Task Manager and Event Viewer"
	case errors.Is(err, winServiceDisabled):
		reason = "it is turned off in Windows's list of services"
	case errors.Is(err, winNoSignIn):
		reason = "Windows didn't let its account sign in as a service"
	case errors.Is(err, winVirus), errors.Is(err, winVirusGone):
		reason += ". " + securityMay
	}
	return &problem{"couldn't " + what + ": " + reason, err}
}

// ---- who may open what ----

func (s *winSys) forService() newRights { return sharedWith(serviceSID(s.layout.Service())) }

// give sets rights, and sees that Windows has them as they were meant: a folder left open looks just like a closed one.
func (s *winSys) give(path, text string) error {
	if err := s.win.SetRights(path, text); err != nil {
		return winFailed("set who may open "+named(path), err)
	}
	return s.has(path, text)
}

func (s *winSys) has(path, text string) error {
	got, err := s.win.Rights(path)
	if err != nil {
		return winFailed("see who may open "+named(path), err)
	}
	is, err := readRights(got)
	if err != nil {
		return err
	}
	meant, err := readRights(text)
	if err != nil {
		return err
	}
	known := []string{meant.owner}
	for _, l := range meant.lets {
		known = append(known, l.who)
	}
	others := accountsShown(is.letIn(^uint32(0), known...), s.win.AccountName)
	if len(others) > 0 || is.protected != meant.protected {
		return &problem{"couldn't close " + named(path) + " to other accounts: Windows did as it was asked, but says that these can still open it: " + cmpOr(others, "those of the folder that it is in"), fs.ErrPermission}
	}
	return nil
}

func cmpOr(all []string, none string) string {
	if len(all) == 0 {
		return none
	}
	return strings.Join(all, ", ")
}

// trusted refuses a folder that an ordinary account made: every account can make one in C:\ProgramData, and can let itself into it again whatever
// is set here. A link has to be the administrators' too.
func (s *winSys) trusted(name, real string) error {
	for _, path := range slices.Compact([]string{name, real}) {
		text, err := s.win.Rights(path)
		if err != nil {
			return winFailed("see whose "+named(path)+" is", err)
		}
		r, err := readRights(text)
		if err != nil {
			return err
		}
		if !slices.Contains([]string{theAdmins, theSystem, trustedInstaller}, r.owner) {
			return &notTrusted{path, accountShown(r.owner, s.win.AccountName)}
		}
	}
	return nil
}

// trustedData is the same of a data folder that will be used where it is. One that isn't there has been looked at already.
func (s *winSys) trustedData(folder string) error {
	real, err := realFolder(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.trusted(folder, real)
}

// each calls do for all that is in a folder, each folder before what is in it, and never for what a link leads to.
func eachIn(top string, do func(rel, path string, folder bool) error) error {
	var visit func(rel string) error
	visit = func(rel string) error {
		in, err := os.ReadDir(filepath.Join(top, rel))
		if err != nil {
			return couldnt("read the folder", filepath.Join(top, rel), err)
		}
		for _, e := range in {
			rel := filepath.Join(rel, e.Name())
			path := filepath.Join(top, rel)
			info, err := os.Lstat(path)
			if err != nil {
				return couldnt("look at", path, err)
			}
			folder := info.IsDir()
			if isJunction(info) || folder && info.Mode()&fs.ModeSymlink != 0 {
				return &problem{named(path) + " leads to a folder elsewhere, which this command mustn't change. Replace it by a folder with the same files in it", errors.ErrUnsupported}
			}
			if err := do(rel, path, folder); err != nil {
				return err
			}
			if folder {
				if err := visit(rel); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return visit(".")
}

// giveAll gives a folder and all in it these rights: the folder first, so that nobody else gets in meanwhile.
func (s *winSys) giveAll(dir string, r newRights) error {
	real, err := realFolder(dir)
	if err != nil {
		return err
	}
	if err := s.trusted(dir, real); err != nil {
		return err
	}
	if err := s.give(real, r.top); err != nil {
		return err
	}
	return eachIn(real, func(_, path string, folder bool) error { return s.give(path, pick(r, false, folder)) })
}

// pick is the text for one name.
func pick(r newRights, top, folder bool) string {
	switch {
	case top:
		return r.top
	case folder:
		return r.folder
	}
	return r.file
}

func (s *winSys) Own(dir string) error     { return s.giveAll(dir, s.forService()) }
func (s *winSys) Private(dir string) error { return s.giveAll(dir, adminRights()) }

func (s *winSys) Owners(dir string, alone bool) (Owners, error) {
	real, err := realFolder(dir)
	if err != nil {
		return Owners{}, err
	}
	was := Owners{Alone: alone}
	if was.Saved, err = s.win.Rights(real); err != nil {
		return Owners{}, winFailed("see who may open "+named(dir), err)
	}
	if alone {
		return was, nil
	}
	same := map[string]string{} // most names have the same text
	err = eachIn(real, func(rel, path string, _ bool) error {
		text, err := s.win.Rights(path)
		if err != nil {
			return winFailed("see who may open "+named(path), err)
		}
		if one, ok := same[text]; ok {
			text = one
		}
		same[text] = text
		was.Others = append(was.Others, Owned{Name: []byte(rel), Saved: text})
		return nil
	})
	return was, err
}

// GiveBack without rights to go by is for the program folder: that is left as C:\Program Files made it, unless others than the
// administrators can change it.
func (s *winSys) GiveBack(dir string, was Owners) error {
	real, err := realFolder(dir)
	if err != nil {
		return err
	}
	if was.Saved == "" {
		return s.ofPrograms(real, programRights().top)
	}
	if !was.Alone {
		if err := s.giveBackAll(real, was); err != nil {
			return &problem{err.Error() + ". Until this is put right, only administrators can use the folder " + named(dir), err}
		}
	}
	return s.putBack(real, was.Saved)
}

func (s *winSys) giveBackAll(real string, was Owners) error {
	if err := s.give(real, adminRights().top); err != nil {
		return err
	}
	known := make(map[string]string, len(was.Others))
	for _, o := range was.Others {
		known[string(o.Name)] = o.Saved
	}
	return eachIn(real, func(rel, path string, _ bool) error {
		if text, ok := known[rel]; ok {
			return s.putBack(path, text)
		}
		return nil // it came after that, from the HOPS that uses this folder, which has let itself in
	})
}

func (s *winSys) putBack(path, text string) error {
	if err := s.win.SetRights(path, asItIs(text)); err != nil {
		return winFailed("set who may open "+named(path), err)
	}
	return nil
}

// ofPrograms sees that only administrators can change a file or folder of the program's: Windows runs it as a service.
func (s *winSys) ofPrograms(path, text string) error {
	others, err := s.changedBy(path)
	if err != nil || len(others) == 0 {
		return err
	}
	if err := s.win.SetRights(path, text); err != nil {
		return winFailed("set who may change "+named(path), err)
	}
	if others, err = s.changedBy(path); err == nil && len(others) > 0 {
		err = &problem{"couldn't keep other accounts from changing " + named(path) + ": Windows did as it was asked, but says that these still can: " + strings.Join(accountsShown(others, s.win.AccountName), ", "), fs.ErrPermission}
	}
	return err
}

func (s *winSys) changedBy(path string) ([]string, error) {
	text, err := s.win.Rights(path)
	if err != nil {
		return nil, winFailed("see who may change "+named(path), err)
	}
	r, err := readRights(text)
	if err != nil {
		return nil, err
	}
	return r.letIn(changes, theAdmins, theSystem, trustedInstaller, theMaker), nil
}

// Label: a program that is put in place keeps the rights that it had where it was.
func (s *winSys) Label(path string) error {
	s.placed = s.placed || path == s.layout.Program()
	return s.ofPrograms(path, programRights().file)
}

// closeLogs makes the folder of the logs, or closes the one that is there: they can say what is on a dashboard. HOPS's service writes its log
// there.
func closeLogs(l Layout, win winCalls, dir string) error {
	s := newWinSys(l, win, nil)
	err := win.MakeFolder(dir, s.forService().top)
	if err == nil {
		return s.has(dir, s.forService().top)
	}
	if !errors.Is(err, fs.ErrExist) {
		return err
	}
	if info, err := os.Lstat(dir); err != nil {
		return err
	} else if !info.IsDir() || info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
		return &inWords{"there is something there that isn't a folder. Give it another name or delete it", fs.ErrExist}
	}
	if err := s.trusted(dir, dir); err != nil {
		return err
	}
	return s.give(dir, s.forService().top)
}

// ---- the firewall ----

// Account: HOPS's account is the service's own, which comes and goes with that. What has to be made for it to be reached is the firewall's
// rule. Without that HOPS works on this computer, so it is only a warning.
func (s *winSys) Account() (made Made, warning string, err error) {
	had := s.win.Netsh(isRuled(s.layout)...) == nil
	if had {
		if err := s.win.Netsh(unruled(s.layout)...); err != nil {
			s.note("the firewall's rule from before couldn't be taken away, so there may be 2 now: " + err.Error())
		}
	}
	if err := s.win.Netsh(letIntoFirewall(s.layout)...); err != nil {
		return Made{}, "Other computers may not be able to open HOPS: the firewall of Windows couldn't be told to let them in (" + err.Error() + "). On this computer HOPS works all the same. To let " +
			"the others in, once HOPS is installed, click Start, type Windows Security and press Enter, click Firewall & network protection, and then Allow an app through firewall. Click " +
			"Change settings, then Allow another app, then Browse, choose " + s.layout.Program() + " and click Add. Tick Private beside it, and click OK. If another security program has the " +
			"firewall, such as Bitdefender, allow that file there.", nil
	}
	return Made{Account: !had}, "", nil
}

func (s *winSys) RemoveAccount(made Made) error {
	if !made.Account {
		return nil
	}
	if err := s.win.Netsh(unruled(s.layout)...); err != nil {
		return &problem{"couldn't take away the rule " + named(s.layout.ServiceShown()) + " of the firewall of Windows, which lets other computers reach " + named(s.layout.Program()) + ": " + err.Error(), err}
	}
	return nil
}

// ---- services ----

func (s *winSys) own(service string) bool { return strings.EqualFold(service, s.layout.Service()) }

func (s *winSys) shown(service string) string {
	if s.own(service) {
		return named(s.layout.ServiceShown())
	}
	return named(service)
}

func (s *winSys) Running(service string) (bool, error) {
	is, err := s.win.Service(service)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, winFailed("find out whether the service "+s.shown(service)+" is running", err)
	}
	return is.State == svcRunning, nil
}

// starting is for one that isn't running: whether Windows says that it is on its way.
func (s *winSys) starting(service string) bool {
	is, err := s.win.Service(service)
	return err == nil && is.State == svcStarting
}

// SetBoot leaves a service alone that doesn't start with the computer already.
func (s *winSys) SetBoot(service string, on bool) error {
	what, to := "stop the service "+s.shown(service)+" from starting with the computer", uint32(neverStart)
	if on {
		what, to = "make the service "+s.shown(service)+" start with the computer", bootStart
	}
	is, err := s.win.Service(service)
	if err == nil && on && s.own(service) { // from here on the computer may start it
		err = s.win.StartAgain(service, true)
	}
	if err != nil {
		return winFailed(what, err)
	}
	if on == (is.Start == bootStart) {
		return nil
	}
	if err := s.win.StartType(service, to); err != nil {
		return winFailed(what, err)
	}
	if is, err = s.win.Service(service); err != nil {
		return winFailed(what, err)
	}
	if on != (is.Start == bootStart) {
		return &problem{"couldn't " + what + ": Windows did as it was asked, but still has it as it was", fs.ErrInvalid}
	}
	return nil
}

// Start: a service that is turned off can't be started at all, so it is turned on for that. HOPS's own is started again by Windows when it
// fails; Stop has turned that off.
func (s *winSys) Start(service string) error {
	what := "start the service " + s.shown(service)
	is, err := s.win.Service(service)
	if err != nil {
		return winFailed(what, err)
	}
	if s.own(service) {
		if err := s.win.StartAgain(service, true); err != nil {
			return winFailed(what, err)
		}
	}
	if is.State == svcRunning || is.State == svcStarting {
		return nil
	}
	if is.Start == neverStart {
		if err := s.win.StartType(service, askedStart); err != nil {
			return winFailed(what, err)
		}
	}
	if s.own(service) {
		if info, err := os.Stat(s.layout.ServiceLog()); err == nil {
			s.logAt = info.Size()
		}
	}
	const already = syscall.Errno(1056)
	if err := s.win.StartService(service); err != nil && !errors.Is(err, already) {
		text := winFailed(what, err).Error()
		if maybeSecurity(err) && !strings.Contains(text, securityMay) {
			text += ". " + securityMay
		}
		return &problem{text + ". " + viewer, err}
	}
	return nil
}

// makeService has Windows's list say what service.txt says.
func (s *winSys) makeService(text string) error {
	what := "make the service " + named(s.layout.ServiceShown())
	u, err := readWinUnit(text)
	if err != nil {
		return couldnt("read", s.layout.Unit(), &inWords{err.Error(), err})
	}
	is, err := s.win.Service(u.Name)
	switch {
	case errors.Is(err, fs.ErrNotExist), err == nil && is.Going:
		for until := s.now().Add(holdTries * holdWait); ; s.sleep(holdWait) { // one that was just deleted can take a moment to go
			if err = s.win.MakeService(u); !errors.Is(err, winGoesAway) || !s.now().Before(until) {
				break
			}
		}
	case err == nil:
		if err = s.ours(is); err != nil {
			return err
		}
		err = s.win.ChangeService(u)
	}
	if err == nil {
		err = s.win.StartAgain(u.Name, true)
	}
	if err == nil {
		is, err = s.win.Service(u.Name)
	}
	if err != nil {
		return winFailed(what, err)
	}
	if !strings.EqualFold(is.Account, u.Account) || is.Line != u.Line || is.Shown != u.Shown {
		return &problem{"couldn't " + what + ": Windows did as it was asked, but has it with the account " + named(is.Account) + " and the start line " + named(is.Line), fs.ErrInvalid}
	}
	return nil
}

// ours refuses to change a service of this name that starts another program.
func (s *winSys) ours(is windowsState) error {
	if startsProgram(is.Line, s.layout.Program()) {
		return nil
	}
	return &problem{"there is already a service called " + named(s.layout.Service()) + " on this computer that isn't HOPS's: it starts " + named(is.Line), fs.ErrExist}
}

// hasService: Windows has the service, and not only until no window shows it any more.
func (s *winSys) hasService(service string) (bool, error) {
	is, err := s.win.Service(service)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, winFailed("find out whether this computer has the service "+s.shown(service), err)
	}
	return !is.Going, nil
}

func (s *winSys) removeService() error {
	name := s.layout.Service()
	is, err := s.win.Service(name)
	if err == nil {
		if err = s.ours(is); err != nil {
			return err
		}
		err = s.win.DeleteService(name)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, winGoesAway) {
		return winFailed("remove the service "+named(s.layout.ServiceShown()), err)
	}
	return nil
}

// WriteUnit writes service.txt first: when it is cut off in between, the next run finds a file without a service, and never the other way round.
func (s *winSys) WriteUnit(text string) error {
	there, err := exists(s.layout.Unit())
	if err != nil {
		return err
	}
	if is, err := s.win.Service(s.layout.Service()); err == nil && !is.Going {
		if err := s.ours(is); err != nil {
			return err
		}
		if !there && s.unfiled == nil {
			s.unfiled = &winUnit{s.layout.Service(), is.Shown, is.Account, is.Line}
		}
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return winFailed("find out whether this computer has the service "+named(s.layout.ServiceShown()), err)
	}
	if err := writeUnitFile(s.layout.Unit(), text); err != nil {
		return err
	}
	return s.makeService(text)
}

// onlyItsFile reports whether the file that made way was without a service.
func (s *winSys) onlyItsFile() bool { return s.fileOnly }

// MoveUnit away from its place takes the service with it, and MoveUnit to its place makes it anew from the file.
func (s *winSys) MoveUnit(from, to string) error {
	if from != s.layout.Unit() {
		if to == s.layout.Unit() && s.fileOnly { // there was no service, so there is none again
			if err := s.removeService(); err != nil {
				return err
			}
			return moveUnitFiles(from, to)
		}
		if err := moveUnitFiles(from, to); err != nil || to != s.layout.Unit() {
			return err
		}
		text, _, err := readUnit(to)
		if err != nil {
			return err
		}
		return s.makeService(text)
	}
	if !s.moved {
		s.moved = true
		there, err := s.hasService(s.layout.Service())
		if err != nil {
			return err
		}
		s.fileOnly = !there
	}
	if s.unfiled != nil { // it was there without a file, so that is how it is again
		if err := s.makeService(s.unfiled.text()); err != nil {
			return err
		}
	} else if err := s.removeService(); err != nil {
		return err
	}
	return moveUnitFiles(from, to)
}

// ---- stopping and starting the old one ----

const (
	winWatch  = 10 * time.Second // that nothing starts it again
	winEnd    = time.Minute      // to end after its service said that it has stopped
	winAsk    = 2 * time.Minute  // for somebody to close HOPS's window
	winChange = 5 * time.Minute  // for a service to stop: HOPS may be finishing a backup
	winSay    = 5 * time.Second  // after which the screen says what is waited for
)

// lookOnce looks for every HOPS that runs. When Windows doesn't give its list of programs, there is no telling, and that isn't none. A
// service that is stopped is in Windows's list of services too, without a process.
func lookOnce(all hopsfind.Search) (hopsfind.Result, error) {
	running := all.Running
	var failed error
	all.Running = func() (list []hopsfind.Proc, unread []string, err error) {
		list, unread, failed = running()
		return list, unread, failed
	}
	res := all.Installs("")
	res.Installs = slices.DeleteFunc(res.Installs, func(in hopsfind.Install) bool { return in.PID == 0 })
	return res, failed
}

func (s *winSys) look() (hopsfind.Result, error) {
	res, err := s.win.Look()
	if err != nil {
		return res, winFailed("look at the running programs", err)
	}
	return res, nil
}

func (s *winSys) Stop(old hopsfind.Install) error {
	if err := refuseStop(Windows, old, nil); err != nil {
		return err
	}
	before, err := s.look()
	if err != nil {
		return err
	}
	if err := refuseStop(Windows, old, before.Installs); err != nil {
		return err
	}
	if old.Kind == hopsfind.SystemService {
		err = s.stopService(old)
	} else if old.PID != 0 {
		err = s.windowClosed(old)
	}
	if err != nil {
		return err
	}
	return s.staysStopped(old, before)
}

// stopService stops a service, and waits until it says that it has. Windows mustn't start HOPS's own again while the old one comes back.
func (s *winSys) stopService(old hopsfind.Install) error {
	what := "stop the service " + s.shown(old.Service)
	if s.own(old.Service) {
		if err := s.win.StartAgain(old.Service, false); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return winFailed(what, err)
		}
	}
	asked, ended := false, false
	began, said := s.now(), prose("")
	for until := began.Add(winChange); ; s.sleep(time.Second) {
		is, err := s.win.Service(old.Service)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return winFailed(what, err)
		}
		if is.State == svcStopped {
			return nil
		}
		if !asked && is.State != svcStarting && is.State != svcStopping { // one that is still starting takes no stop
			const notRunning = syscall.Errno(1062)
			if err := s.win.StopService(old.Service); err != nil && !errors.Is(err, notRunning) {
				return winFailed(what, err)
			}
			asked = true
			continue
		}
		if is.State == svcStarting && !ended && s.own(old.Service) && s.placed && is.PID != 0 && startsProgram(is.Line, s.layout.Program()) {
			if ended, err = s.endStarting(is.PID); err != nil {
				return err
			}
			continue
		}
		if !s.now().Before(until) {
			if old.PID == 0 {
				old.PID = is.PID
			}
			starting := is.State == svcStarting && s.own(old.Service)
			if starting {
				old.PID = is.PID
			}
			return &StillRunning{On: Windows, HOPS: old, Starting: starting}
		}
		waits := words("Waiting until HOPS has stopped: it may be finishing a backup. This can take up to %d minutes.", int(winChange.Minutes()))
		if is.State == svcStarting {
			waits = words("Waiting until HOPS has started: Windows can't stop it before that. This can take up to %d minutes.", int(winChange.Minutes()))
		}
		if s.now().Sub(began) >= winSay && said != waits {
			s.tell(waits)
			said = waits
		}
	}
}

// endStarting ends the program that this run put in place, when its service is still starting: Windows takes no stop from that, and nobody has
// used it yet. ended is false when it isn't starting any more.
func (s *winSys) endStarting(pid int) (ended bool, err error) {
	failed := func(err error) error {
		return &problem{winFailed(fmt.Sprintf("end the new HOPS, which is still starting (process %d)", pid), err).Error() + ". To end it, type " + string(winWords{}.kill(pid)), err}
	}
	p, err := s.win.Hold(pid)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil // it has ended already
	}
	if err != nil {
		return false, failed(err)
	}
	defer p.Release()
	if is, err := s.win.Service(s.layout.Service()); err != nil || is.State != svcStarting || is.PID != pid { // held, its number can't become another's
		return false, nil // the next look says how it is
	}
	if err := p.End(); err != nil {
		return false, failed(err)
	}
	s.note(fmt.Sprintf("the new HOPS was still starting, so its program was ended (process %d)", pid))
	return true, nil
}

// windowClosed waits until whoever sits here has closed the window of a HOPS that was started by hand. The screen has asked for that
// (winWords.stopping). HOPS is never ended from here: Windows could only cut it off.
func (s *winSys) windowClosed(old hopsfind.Install) error {
	what := "wait until HOPS (process " + strconv.Itoa(old.PID) + ") has stopped"
	p, err := s.win.Hold(old.PID)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // it has ended already
	}
	if err != nil {
		return winFailed(what, err)
	}
	defer p.Release()
	res, err := s.look()
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(res.Installs, func(in hopsfind.Install) bool { return in.PID == old.PID && sameData(in.DataDir, old.DataDir) }) {
		return nil // it has ended, and another program has its number
	}
	ended, err := p.Wait(winAsk)
	if err != nil {
		return winFailed(what, err)
	}
	if !ended {
		return &StillRunning{On: Windows, HOPS: old}
	}
	return nil
}

// staysStopped watches that no HOPS uses the old one's data folder. The one that was stopped may still take a moment to end.
func (s *winSys) staysStopped(old hopsfind.Install, before hopsfind.Result) error {
	gone, until := s.now().Add(winEnd), s.now().Add(winWatch)
	stoppedAgain := false
	for ; ; s.sleep(time.Second) {
		res, err := s.look()
		if err != nil {
			return err
		}
		ending := false
		for _, in := range res.Installs {
			uses, unsure := usesData(in, old.DataDir)
			if !uses {
				continue
			}
			was := slices.ContainsFunc(before.Installs, func(b hopsfind.Install) bool { return b.PID == in.PID })
			switch {
			case was && s.now().Before(gone):
				ending = true
				continue
			case !was && s.own(old.Service) && s.own(in.Service) && !stoppedAgain: // Windows had it planned already
				stoppedAgain, ending = true, true
				before.Installs = append(before.Installs, in)
				if err := s.stopService(old); err != nil {
					return err
				}
				continue
			}
			return &StillRunning{On: Windows, HOPS: in, Again: !was, Unsure: unsure}
		}
		for _, line := range res.Blocked { // the ones from before were said when HOPS was looked for
			if !slices.Contains(before.Blocked, line) {
				return &problem{"couldn't make sure that HOPS stays stopped: " + line, fs.ErrPermission}
			}
		}
		if ending {
			until = s.now().Add(winWatch)
		} else if !s.now().Before(until) {
			return nil
		}
	}
}

func (s *winSys) StartOld(old hopsfind.Install) (bool, error) {
	if err := stoppable(old); err != nil {
		return false, err
	}
	if old.Kind == hopsfind.ByHand {
		return true, nil
	}
	return false, s.Start(old.Service)
}

// ---- ports ----

func (s *winSys) onPort(port int) ([]int, error) {
	all, err := s.win.Listeners()
	if err != nil {
		return nil, winFailed("find out which program has port "+strconv.Itoa(port), err)
	}
	var pids []int
	for _, l := range all {
		if l.Port == port && !slices.Contains(pids, l.PID) {
			pids = append(pids, l.PID)
		}
	}
	return pids, nil
}

func (s *winSys) PortHolder(port int) (string, error) {
	pids, err := s.onPort(port)
	if err != nil || len(pids) == 0 {
		return "", err
	}
	pid := pids[0]
	number := "process " + strconv.Itoa(pid)
	const windowsItself = 4
	if pid == windowsItself {
		return "Windows itself (" + number + "), for a program that uses its web server, such as IIS", nil
	}
	name, err := s.win.ProgramName(pid)
	if err != nil {
		return number + ", whose name Windows doesn't tell", nil
	}
	return named(name) + " (" + number + ")", nil
}

func (s *winSys) Holds(pid, port int) (bool, error) {
	pids, err := s.onPort(port)
	return slices.Contains(pids, pid), err
}

func (s *winSys) Listens(service string, port int) (bool, error) {
	pids, err := s.onPort(port)
	if err != nil || len(pids) == 0 {
		return false, err
	}
	is, err := s.win.Service(service)
	if err != nil {
		return false, winFailed("find out whether port "+strconv.Itoa(port)+" is HOPS's", err)
	}
	if is.PID != 0 && slices.Contains(pids, is.PID) {
		return true, nil
	}
	res, err := s.look() // NSSM's service isn't HOPS itself, which it has started
	return slices.ContainsFunc(res.Installs, func(in hopsfind.Install) bool {
		return in.Kind == hopsfind.SystemService && strings.EqualFold(in.Service, service) && slices.Contains(pids, in.PID)
	}), err
}

// ---- what HOPS wrote ----

const winMostOfLog = 64 << 10

// Log is what HOPS wrote since it was started: it writes in a file of its own, which was there before.
func (s *winSys) Log(service string, _ time.Time) string {
	state := "Windows says that the service " + s.shown(service) + " is "
	if is, err := s.win.Service(service); err != nil {
		state = "(" + winFailed("find out how the service "+s.shown(service)+" is", err).Error() + ")"
	} else {
		state += is.String() + "."
	}
	return state + "\n\n" + s.logSince()
}

func (s *winSys) logSince() string {
	file := s.layout.ServiceLog()
	nothing := "(HOPS wrote nothing in " + named(file) + ".)"
	f, err := os.Open(file) // #nosec G304 -- HOPS's own log
	if errors.Is(err, fs.ErrNotExist) {
		return nothing
	}
	var b []byte
	if err == nil {
		defer func() { _ = f.Close() }() // it was only read
		var info fs.FileInfo
		if info, err = f.Stat(); err == nil {
			from := s.logAt
			if info.Size() < from { // it was full, and began anew
				from = 0
			}
			_, err = f.Seek(max(from, info.Size()-winMostOfLog), io.SeekStart)
		}
		if err == nil {
			b, err = io.ReadAll(io.LimitReader(f, winMostOfLog))
		}
	}
	text := strings.TrimSpace(strings.ToValidUTF8(string(b), ""))
	switch {
	case err != nil:
		return strings.TrimSpace(text + "\n(" + couldnt("read", file, err).Error() + ")")
	case text == "":
		return nothing
	}
	return text
}
