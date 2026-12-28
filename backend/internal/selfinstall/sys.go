package selfinstall

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// The names the installed HOPS has on Linux. What isn't only about Linux asks the Layout.
const (
	ourService = "hops.service"
	ourAccount = "hops"
)

// Sys is all that the steps do to this computer besides copying files. OS is the real one; the tests have a fake.
//
// A service is given by its name, with or without ".service". Every error is in words for the admin, with the system's
// own reason in them, and one of the system's kind (fs.ErrPermission, *exec.ExitError) can be found in it.
type Sys interface {
	// Root: this program may change the whole computer.
	Root() bool
	// Sudo: this computer has the program sudo.
	Sudo() bool
	// Homes are the home folders of root and of the accounts that people sign in with.
	Homes() ([]string, error)

	// Account makes the account hops that HOPS runs as, with a group of its own, unless the account is there. made is what
	// this call made, after an error too. warning is for the admin: the account that was
	// there looks like a person's.
	Account() (made Made, warning string, err error)
	// RemoveAccount removes what an Account call of the same run made, and nothing else. What isn't there any more is no
	// error, and an account that looks like a person's is never removed.
	RemoveAccount(made Made) error
	// Own gives a data folder, and everything in it, to the account hops, closed to other accounts: a copy, never the
	// folder of a HOPS that is moved. After an error only root may be able to use the folder,
	// which the error then says, and the same call can be made again.
	Own(dir string) error
	// Private gives a kept folder, and everything in it, to root, and closes it to every other account.
	Private(dir string) error
	// Owners is who a folder and everything in it belong to, for GiveBack. alone: only the folder itself.
	Owners(dir string, alone bool) (Owners, error)
	// GiveBack gives a folder, and everything in it, back to those that Owners said, with the permissions that Own and
	// Private change. What wasn't there then goes to the folder's own owner. After an error only root may be able to use the
	// folder, and the same call can be made again.
	GiveBack(dir string, was Owners) error
	// Label gives a file or folder that was put in its place the SELinux label of that place, such as the program
	// /opt/hops/hops. On a computer that doesn't use SELinux there is nothing to do. The service file and what Own is given
	// have theirs already.
	Label(path string) error

	// Stop stops a HOPS and sees that none uses its data folder for the 10 seconds after. *StillRunning is one that
	// didn't stop, or that something started again; or another HOPS that uses the same data, and then nothing was stopped.
	// Nor was it when a timer, socket or path unit would start it again (*StartedAgainBy). One that was started by hand is
	// asked to end and has 60 seconds; it is never killed. Only a SystemService and a ByHand that no service started can be
	// stopped: any other is an error.
	Stop(old hopsfind.Install) error
	// StartOld starts a HOPS that Stop stopped. byHand: it was started by hand, so nothing was done, and only the admin
	// can start it.
	StartOld(old hopsfind.Install) (byHand bool, err error)

	// SetBoot turns a service's start with the computer on or off, and checks that it is so: a timer or a link that starts
	// it all the same is an error that names it.
	SetBoot(service string, on bool) error
	// MoveUnit moves a service file and its drop-ins (the folder of the same name with ".d"), together or not at all, and
	// has systemd read its files again. Either may be missing, not both (fs.ErrNotExist). Anything else at to is refused
	// (fs.ErrExist), but a move that a power cut stopped is finished by the same call, or undone by the opposite one.
	MoveUnit(from, to string) error
	// UnitHere is what the service file has to say differently on this computer. Account comes first.
	UnitHere() (UnitOptions, error)
	// WriteUnit writes the service file of the installed HOPS and has systemd read it. After an error it may be there. A
	// hops.service that HOPS didn't write is refused (fs.ErrExist): that one is moved first.
	WriteUnit(text string) error
	// Start starts a service, also one that failed too often to be started again. One that is running is left running. It
	// doesn't say that HOPS works: waitFor does.
	Start(service string) error
	// Running: systemd says the service is running now. One that isn't there isn't running.
	Running(service string) (bool, error)

	// PortHolder is the program that listens on a port, in words, or "" when it is free.
	PortHolder(port int) (string, error)
	// Holds: the running program with this number is one of those that listen on a port. When it can't be told whose the port
	// is, that is an error.
	Holds(pid, port int) (bool, error)
	// Listens: the program that listens on a port is one of the service's own. No when nothing on this computer listens
	// there. When it can't be told whose it is, that is an error.
	Listens(service string, port int) (bool, error)
	// Health asks the HOPS that was told to listen on host ("" is everywhere) how it is. An answer that isn't HOPS's has
	// no Status; no answer is an error.
	Health(host string, port int) (Health, error)
	// Log is what systemd says of a service now, and what it wrote in the computer's log since then, or a sentence that
	// says why there is nothing.
	Log(service string, since time.Time) string

	Now() time.Time
	Sleep(time.Duration)
}

var (
	// ErrNoSystemd: OS on a Linux computer without systemd.
	ErrNoSystemd = errors.New("this computer doesn't use systemd, which is what starts HOPS with the computer")
	// ErrNotCovered: OS on a system this isn't made for.
	ErrNotCovered = errors.New("HOPS can't install itself on this kind of computer")
)

// Made is what a run made of the account hops, for the undo.
type Made struct{ Account, Group bool }

// Owners is who a data folder belongs to, so that it can be given back after Own.
type Owners struct {
	UID, GID int
	Mode     fs.FileMode // of the folder itself: its permissions, and its set-uid, set-gid and sticky bits
	Alone    bool        // it is about the folder itself only
	Others   []Owned     // what is in it and isn't ordinary: another owner, or permissions that Own or a copy changes
	// Saved is Windows's only: the folder's own rights, as Windows writes them. The rest says nothing there. "" is a folder with
	// the rights that the one it is in gives it, as in C:\Program Files.
	Saved string
}

// Owned is one name in a folder.
type Owned struct {
	Name     []byte // from the folder; bytes, as a name on Linux needn't be text
	UID, GID int
	Mode     fs.FileMode // as in Owners; of a link it means nothing
	Link     bool
	Saved    string // Windows's only: its rights, as in Owners. The others say nothing there
}

// StillRunning is a HOPS that uses the data folder, or may: nothing can be copied from it.
type StillRunning struct {
	On     System
	HOPS   hopsfind.Install // as it was found running
	Other  bool             // it isn't the one that was to be stopped, and was running before that: nothing was stopped
	Again  bool             // it came after the old one had stopped: something started it
	Unsure bool             // its data folder couldn't be told, so it may be using another
	Ended  bool             // it came again, and has ended since
	// Starting: on Windows, HOPS's own service is still starting, which takes no stop. It was never stopped, and this command may not end it.
	Starting bool
}

// who is its process, when that has a number, and its program.
func (s *StillRunning) who() string {
	if s.HOPS.PID == 0 {
		return named(s.HOPS.Program)
	}
	return "process " + strconv.Itoa(s.HOPS.PID) + " (" + named(s.HOPS.Program) + ")"
}

func (s *StillRunning) Error() string {
	who := s.who()
	switch {
	case s.Other && s.Unsure:
		return "HOPS wasn't stopped, because another HOPS may be using the same data: " + who + ". Its data folder couldn't be told. " + howToStop(s.On, &s.HOPS)
	case s.Other:
		return "HOPS wasn't stopped, because another HOPS is using the same data: " + who + ". " + howToStop(s.On, &s.HOPS)
	case s.Starting:
		return s.starting() + ". To end it, and keep it from starting again, type " + string(winWords{}.endStarting(s.HOPS.PID)) + ". Then run this command again"
	case s.Again:
		return s.again() + ". Stop it, and turn off what starts it (" + s.On.words().starters() + "). Then run this command again"
	}
	if s.HOPS.StartedBy != "" {
		who += ", started by " + starter(s.HOPS.StartedBy)
	}
	return "HOPS was asked to stop, but it is still running: " + who +
		s.On.words().stillThere(&s.HOPS)
}

// starting is what happened, for a text that says how to put it right itself.
func (s *StillRunning) starting() string {
	return "HOPS is still starting, and Windows can't stop it before it has started: " + s.who()
}

// again is what happened, for a text that says how to put it right itself.
func (s *StillRunning) again() string {
	who := s.who()
	if s.HOPS.StartedBy != "" {
		who += ", started by " + starter(s.HOPS.StartedBy)
	}
	if s.Unsure {
		return "HOPS was stopped, but then a HOPS was started that may be using the same data: " + who + ". Its data folder couldn't be told"
	}
	return "HOPS was stopped, but something started it again: " + who
}

// howToStop is what the admin types to stop a HOPS that this command leaves alone.
func howToStop(on System, in *hopsfind.Install) string {
	const first = "Stop that one, then run this command again. To stop it, "
	w := on.words()
	service, own := serviceOf(*in)
	if isTask(service) {
		return first + taskOffWords + string(w.kill(in.PID))
	}
	if service == "" {
		return first + w.howToStop(in.PID)
	}
	off := string(w.service(bootOffNow, aService{name: service, own: own}))
	if own {
		account := "the account that it runs as"
		if in.User != "" {
			account = "the account " + named(in.User)
		}
		off = "sign in as " + account + " and type, without sudo: " + off
	} else {
		off = "type: " + off
	}
	return first + "if the service " + named(service) + " does nothing but start HOPS, " + off +
		". If that service does other things too, take HOPS out of what it starts, and then type: " + string(w.kill(in.PID))
}

// starter is what started a HOPS that isn't a service itself.
func starter(service string) string {
	if isTask(service) {
		return taskScheduler
	}
	return "the service " + named(service)
}

// serviceOf is the service a running HOPS is of, or was started by, "" if none. own: it is an account's own.
func serviceOf(in hopsfind.Install) (service string, own bool) {
	if in.Service != "" {
		return in.Service, in.Kind == hopsfind.UserService
	}
	return in.StartedBy, in.StartedByUserService
}

// StartedAgainBy is the units (hops.timer) that would start a service again after it was stopped. Nothing was stopped.
// Only Linux has such units.
type StartedAgainBy struct {
	Service string
	Units   []string
}

func (s *StartedAgainBy) Error() string {
	it := "that"
	if len(s.Units) > 1 {
		it = "them"
	}
	return "HOPS wasn't stopped, because " + allNamed(s.Units) + " would start the service " + named(s.Service) + " again. Turn " + it +
		" off, then run this command again. To turn " + it + " off, " + turnUnitsOff(s.Units)
}

func allNamed(all []string) string {
	quoted := make([]string, len(all))
	for i, one := range all {
		quoted[i] = named(one)
	}
	return strings.Join(quoted, " and ")
}

// stoppable refuses a HOPS that Stop and StartOld aren't for.
func stoppable(old hopsfind.Install) error {
	switch {
	case old.Kind == hopsfind.SystemService && old.Service != "":
		return nil
	case old.Kind == hopsfind.ByHand && old.StartedBy == "":
		return nil
	case old.StartedBy != "":
		return &problem{"this HOPS was started by " + starter(old.StartedBy) + ", which may start it again, so it can't be stopped from here", errors.ErrUnsupported}
	}
	return &problem{"this HOPS can't be stopped or started from here: the way it runs is " + named(string(old.Kind)), errors.ErrUnsupported}
}

// refuseStop is why old can't be stopped, going by it and by every HOPS that is running.
func refuseStop(on System, old hopsfind.Install, running []hopsfind.Install) error {
	if err := stoppable(old); err != nil {
		return err
	}
	if old.DataDir == "" {
		return &problem{"HOPS wasn't stopped: its data folder isn't known, so nobody could see whether it stays stopped", fs.ErrInvalid}
	}
	for _, in := range running {
		if service, own := serviceOf(in); in.PID == old.PID || old.Kind == hopsfind.SystemService && !own && service == old.Service {
			continue
		}
		if uses, unsure := usesData(in, old.DataDir); uses {
			return &StillRunning{On: on, HOPS: in, Other: true, Unsure: unsure}
		}
	}
	return nil
}

// usesData: a running HOPS uses a data folder, or may. One in a container has folders of its own.
func usesData(in hopsfind.Install, data string) (uses, unsure bool) {
	if in.Kind == hopsfind.InContainer {
		return false, false
	}
	unsure = in.DataDir == ""
	return unsure || sameData(in.DataDir, data), unsure
}

// sameData: 2 paths of one folder, by a link or because it is mounted in 2 places.
func sameData(a, b string) bool {
	x, errA := os.Stat(a)
	y, errB := os.Stat(b)
	if errA == nil && errB == nil {
		return os.SameFile(x, y)
	}
	real := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return filepath.Clean(p)
	}
	return real(a) == real(b)
}
