//go:build !windows

package runner

import (
	"errors"
	"fmt"
	"os/exec"
	"sync/atomic"
	"syscall"
	"time"
)

// killHook replaces syscall.Kill in tests, to fake a process the helper
// may not signal.
var killHook atomic.Pointer[func(pid int, sig syscall.Signal) error]

func sysKill(pid int, sig syscall.Signal) error {
	if f := killHook.Load(); f != nil {
		return (*f)(pid, sig)
	}
	return syscall.Kill(pid, sig)
}

// procTree is a run's process group: the script and everything it starts,
// unless a child deliberately leaves the group (setsid).
type procTree struct {
	pgid int
}

// prepare puts the script in a new process group of its own.
func prepare(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

func startTree(cmd *exec.Cmd) (*procTree, error) {
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	// With Setpgid and Pgid 0, the group ID is the script's PID.
	return &procTree{pgid: cmd.Process.Pid}, nil
}

// stop sends SIGTERM to the whole group, waits up to grace for the group to
// empty, then sends SIGKILL to whatever is left and waits a little more. It
// returns an error if the group still has processes after that (for example
// a setuid child the helper may not signal), so a stop is never claimed when
// it did not happen.
func (t *procTree) stop(grace time.Duration) error {
	var errs []error
	if err := sysKill(-t.pgid, syscall.SIGTERM); errors.Is(err, syscall.ESRCH) {
		return nil
	} else if err != nil {
		errs = append(errs, fmt.Errorf("SIGTERM: %w", err))
	}
	if t.waitGone(grace) {
		return nil
	}
	if err := sysKill(-t.pgid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		errs = append(errs, fmt.Errorf("SIGKILL: %w", err))
	}
	if t.waitGone(afterKill) {
		return nil
	}
	errs = append(errs, fmt.Errorf("process group %d is still running", t.pgid))
	return errors.Join(errs...)
}

// afterKill is how long to wait for SIGKILLed processes to be reaped.
const afterKill = time.Second

// waitGone polls until the group is empty or d passes.
func (t *procTree) waitGone(d time.Duration) bool {
	deadline := time.Now().Add(d)
	for {
		if errors.Is(sysKill(-t.pgid, 0), syscall.ESRCH) {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// close is called when the run has ended. On Unix a script's background
// children that outlive a normal end are left alone (a script may start an
// app on purpose); a stop or a timeout has already ended the whole group.
//
// If the helper itself quits or crashes mid-run, a Unix script keeps running
// (it is not the helper's child group any more), whereas on Windows the job
// closes and ends the script. Task 2's quit path warns when a run is active.
func (t *procTree) close(endedByItself bool) error { return nil }
