package selfinstall

import (
	"errors"
	"strconv"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// The names the installed HOPS has on this computer.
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

	// Account makes the account hops that HOPS runs as, unless it is there. created is true also when it was made but an
	// error came after. warning is for the admin: the account that was there looks like a person's.
	Account() (created bool, warning string, err error)
	// RemoveAccount removes the account hops: only for the undo of a run that made it. One that isn't there is no error,
	// and one that looks like a person's is never removed.
	RemoveAccount() error
	// Own gives a data folder, and everything in it, to the account hops, closed to other accounts: a copy, never the
	// folder of a HOPS that is moved.
	Own(dir string) error
	// Private gives a kept folder, and everything in it, to root, and closes it to every other account.
	Private(dir string) error

	// Stop stops a HOPS and sees that none uses its data folder for the 10 seconds after. *StillRunning is one that
	// didn't stop, or that something started again. One that was started by hand is asked to end and has 60 seconds;
	// it is never killed. Only a SystemService and a ByHand that no service started can be stopped: any other is an error.
	Stop(old hopsfind.Install) error
	// StartOld starts a HOPS that Stop stopped. byHand: it was started by hand, so nothing was done, and only the admin
	// can start it.
	StartOld(old hopsfind.Install) (byHand bool, err error)

	// SetBoot turns a service's start with the computer on or off, and checks that it is so.
	SetBoot(service string, on bool) error
	// MoveUnit moves a service file and its drop-ins (the folder of the same name with ".d"), together or not at all, and
	// has systemd read its files again. Either may be missing, not both (fs.ErrNotExist). Anything else at to is refused
	// (fs.ErrExist), but a move that a power cut stopped is finished by the same call, or undone by the opposite one.
	MoveUnit(from, to string) error
	// UnitHere is what the service file has to say differently on this computer. Account comes first.
	UnitHere() (UnitOptions, error)
	// WriteUnit writes the service file of the installed HOPS and has systemd read it. After an error it may be there.
	WriteUnit(text string) error
	// Start starts a service, also one that failed too often to be started again. One that is running is left running. It
	// doesn't say that HOPS works: WaitNew does.
	Start(service string) error
	// Running: systemd says the service is running now. One that isn't there isn't running.
	Running(service string) (bool, error)

	// PortHolder is the program that listens on a port, in words, or "" when it is free.
	PortHolder(port int) (string, error)
	// Health asks the HOPS that was told to listen on host ("" is everywhere) how it is. An answer that isn't HOPS's has
	// no Status; no answer is an error.
	Health(host string, port int) (Health, error)
	// Log is what a service wrote in the computer's log since then, or a sentence that says why there is nothing.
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

// StillRunning is a HOPS that uses the data folder after it was stopped, or may: nothing can be copied from it.
type StillRunning struct {
	PID       int
	Program   string
	StartedBy string // the service it was started from, "" if none
	Again     bool   // it wasn't running before: something started it
	Unsure    bool   // its data folder couldn't be told, so it may be another one's
}

func (s *StillRunning) Error() string {
	who := "process " + strconv.Itoa(s.PID) + " (" + named(s.Program) + ")"
	if s.StartedBy != "" {
		who += ", started by the service " + named(s.StartedBy)
	}
	switch {
	case s.Unsure:
		return "a HOPS is running whose data folder couldn't be told, so it may be using the same data: " + who +
			". Stop it, then run this command again"
	case s.Again:
		return "HOPS was stopped, but something started it again: " + who +
			". Turn off what starts it (a cron job, a script or another service), then run this command again"
	}
	return "HOPS was asked to stop, but it is still running: " + who +
		". It may be finishing a backup. Wait a few minutes, then run this command again"
}
