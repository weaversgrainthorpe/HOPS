package runner

// What the helper knows of a process, for the record of each run it keeps
// on macOS (see Ledger and Sweep). Elsewhere the service manager ends a
// helper's scripts with it, so nothing is recorded.

import (
	"syscall"
	"time"
)

// ProcTime is a process's start (or the computer's boot) time, exactly as
// the kernel gives it: seconds and microseconds.
type ProcTime struct {
	Sec  int64 `json:"sec"`
	Usec int64 `json:"usec"`
}

// Before reports whether t is earlier than u.
func (t ProcTime) Before(u ProcTime) bool {
	return t.Sec < u.Sec || t.Sec == u.Sec && t.Usec < u.Usec
}

// ProcInfo is one process: its id, process group, session, effective user
// and start time. Sid is -1 when the session can't be read (a script that
// has exited but isn't reaped yet still has its entry, but no session):
// such a process never matches a record.
type ProcInfo struct {
	Pid, Pgid, Sid int
	UID            uint32
	Start          ProcTime
}

// ProcTable is the system's process table, as far as the record and the
// sweep need it. A test uses a fake.
type ProcTable interface {
	// Proc looks pid up; ok is false when there is no such process.
	Proc(pid int) (p ProcInfo, ok bool, err error)
	// Group lists the processes in process group pgid (none: empty).
	Group(pgid int) ([]ProcInfo, error)
	// Session is the helper's own session id, which every script it
	// starts inherits.
	Session() (int, error)
	// Boot is when this computer started.
	Boot() (ProcTime, error)
	// Signal sends sig to the one process pid (never to a group).
	Signal(pid int, sig syscall.Signal) error
}

// sweepWait is how long a swept process gets after SIGTERM, and after
// SIGKILL, to be gone: as a stop.
var sweepWait = struct{ term, kill time.Duration }{killGrace, time.Second}
