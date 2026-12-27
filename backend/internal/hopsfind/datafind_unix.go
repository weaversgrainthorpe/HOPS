//go:build !windows

package hopsfind

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"time"
)

// dontWait opens a pipe without waiting for something to write to it.
const dontWait = syscall.O_NONBLOCK

// unitFolders are where systemd reads service files from, highest priority first ("systemd-analyze unit-paths"). /lib is
// a folder of its own on older systems.
var unitFolders = []string{
	"/etc/systemd/system.control", "/run/systemd/system.control", "/run/systemd/transient", "/run/systemd/generator.early",
	"/etc/systemd/system", "/etc/systemd/system.attached", "/run/systemd/system", "/run/systemd/system.attached", "/run/systemd/generator",
	"/usr/local/lib/systemd/system", "/lib/systemd/system", "/usr/lib/systemd/system", "/run/systemd/generator.late",
}

// systemctlLimit is how long systemctl gets to answer: to list every service it reads every service file, which takes a
// small computer long.
func systemctlLimit(asked string) time.Duration {
	if asked == listUnitFiles {
		return 30 * time.Second
	}
	return 5 * time.Second
}

// mostOfAnswer is the most that is read of a systemctl answer: "systemctl cat" shows a service's files whole.
const mostOfAnswer = 4 * mostOfUnitFile

// askSystemctl is systemctl's answer, or why there is none.
func askSystemctl(path string, limit time.Duration, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...) // #nosec G204 -- fixed arguments and unit names found on disk
	answer, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err == nil {
		var out []byte
		out, err = io.ReadAll(io.LimitReader(answer, mostOfAnswer+1))
		if len(out) > mostOfAnswer {
			cancel()
			_ = cmd.Wait() // it was stopped here
			return nil, errors.New("systemd's answer is too long")
		}
		if err = errors.Join(err, cmd.Wait()); err == nil {
			return out, nil
		}
	}
	if ctx.Err() != nil {
		return nil, errors.New("systemd took too long to answer")
	}
	return nil, err
}

// Default looks next to this program, at running HOPS programs
// (/proc on Linux, ps on macOS), at systemd services, then where the install
// script and the Docker image keep the data.
func Default() Search {
	s := Search{
		SelfPID:   os.Getpid(),
		WellKnown: []string{"/var/lib/hops", "/app/data"},
	}
	if exe, err := os.Executable(); err == nil {
		s.Exe = exe
	}
	switch runtime.GOOS {
	case "linux":
		s.ProcDir = "/proc"
		s.UnitDirs = unitFolders
		if path, err := exec.LookPath("systemctl"); err == nil {
			s.Systemctl = func(args ...string) ([]byte, error) { return askSystemctl(path, systemctlLimit(args[0]), args...) }
		}
	case "darwin":
		s.PS = func() ([]byte, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			return exec.CommandContext(ctx, "ps", "-axo", "pid=,command=").Output()
		}
		s.Process = askMacProcess
	}
	return s
}
