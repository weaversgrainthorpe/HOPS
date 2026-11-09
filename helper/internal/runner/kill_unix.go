//go:build !windows

package runner

import (
	"errors"
	"os/exec"
	"syscall"
	"time"
)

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
// empty, then sends SIGKILL to whatever is left.
func (t *procTree) stop(grace time.Duration) {
	if err := syscall.Kill(-t.pgid, syscall.SIGTERM); errors.Is(err, syscall.ESRCH) {
		return
	}
	deadline := time.Now().Add(grace)
	for time.Now().Before(deadline) {
		if errors.Is(syscall.Kill(-t.pgid, 0), syscall.ESRCH) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = syscall.Kill(-t.pgid, syscall.SIGKILL) // ESRCH: already gone
}

// close is called when the run has ended. On Unix a script's background
// children that outlive a normal end are left alone (a script may start an
// app on purpose); a stop or a timeout has already ended the whole group.
func (t *procTree) close(endedByItself bool) {}
