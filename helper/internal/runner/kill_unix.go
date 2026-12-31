//go:build !windows

package runner

import (
	"errors"
	"fmt"
	"os/exec"
	"syscall"
	"time"
)

// consoleText: scripts print UTF-8 here.
var consoleText func(string) (string, error)

// procTree is a run's process group: the script and everything it starts,
// unless a child deliberately leaves the group (setsid).
type procTree struct {
	pgid int
	// kill is syscall.Kill; a test may swap it, before the stop starts, to
	// fake a process the helper may not signal.
	kill func(pid int, sig syscall.Signal) error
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
	return &procTree{pgid: cmd.Process.Pid, kill: syscall.Kill}, nil
}

// stop sends SIGTERM to the whole group, waits up to grace for the group to
// empty, then sends SIGKILL to whatever is left and waits a little more. It
// returns an error if the group still has processes after that (for example
// a setuid child the helper may not signal), so a stop is never claimed when
// it did not happen.
func (t *procTree) stop(grace time.Duration) error {
	var errs []error
	if err := t.kill(-t.pgid, syscall.SIGTERM); errors.Is(err, syscall.ESRCH) {
		return nil
	} else if err != nil {
		errs = append(errs, fmt.Errorf("SIGTERM: %w", err))
	}
	if t.waitGone(grace) {
		return nil
	}
	if err := t.kill(-t.pgid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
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
		if errors.Is(t.kill(-t.pgid, 0), syscall.ESRCH) {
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
// app on purpose), though what they print is no longer read; a stop or a
// timeout has already ended the whole group.
//
// If the helper itself quits or crashes mid-run, the script ends with it on
// Linux and Windows: as a systemd service (the only way it is installed on
// Linux) systemd stops everything in the service's control group, the
// script and its children included (seen on a Debian 13 test machine), and
// on Windows the job closes and ends the script. launchd (macOS) ends only
// the helper's own process group, so there the helper stops every running
// script itself as it quits (Runner.StopAll); a helper killed outright
// (SIGKILL, a crash) can't, and its scripts run on. Run by hand outside a
// service, a Unix script would keep running. The quit path logs which runs
// were still going.
func (t *procTree) close(endedByItself bool) error { return nil }
