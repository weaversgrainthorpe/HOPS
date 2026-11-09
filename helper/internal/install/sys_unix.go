//go:build !windows

package install

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/autostart"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/settings"
)

type osSys struct{}

// OS is the real System.
func OS() System { return osSys{} }

func (osSys) Enable(exe string) error               { return autostart.Enable(exe) }
func (osSys) Disable() error                        { return autostart.Disable() }
func (osSys) Start(exe string) error                { return autostart.Start(exe) }
func (osSys) LogHint() string                       { return autostart.LogHint() }
func (osSys) Register(target, version string) error { return nil }
func (osSys) Unregister() error                     { return nil }
func (osSys) DefaultFolder() (string, error)        { return settings.DefaultFolder() }

// Signal sends SIGTERM (the helper quits cleanly) or, forced, SIGKILL. A
// process that has already gone is fine.
func (osSys) Signal(pid int, force bool) error {
	sig := syscall.SIGTERM
	if force {
		sig = syscall.SIGKILL
	}
	if err := syscall.Kill(pid, sig); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}

// RemoveTarget removes the installed copy; a running program can be
// removed on Unix, so it is never left for later.
func (osSys) RemoveTarget(target string, self bool, finalMsg string) (bool, error) {
	if err := os.Remove(target); err != nil {
		return false, err
	}
	removeTempCopies(filepath.Dir(target)) // a copy stopped mid-way
	return false, nil
}
