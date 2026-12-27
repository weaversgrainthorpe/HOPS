//go:build !windows

package hopsfind

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"time"
)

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
		s.UnitDirs = []string{"/etc/systemd/system", "/run/systemd/system", "/lib/systemd/system", "/usr/lib/systemd/system"}
		if path, err := exec.LookPath("systemctl"); err == nil {
			s.Systemctl = func(args ...string) ([]byte, error) {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				return exec.CommandContext(ctx, path, args...).Output() // #nosec G204 -- fixed arguments and unit names found on disk
			}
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
