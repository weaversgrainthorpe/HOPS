//go:build windows

package autostart

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Enable makes exe start at login: a value in the current user's Run key.
func Enable(exe string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("opening HKCU\\%s: %w", runKey, err)
	}
	defer k.Close()
	if err := k.SetStringValue(runValue, runCommand(exe)); err != nil {
		return fmt.Errorf("setting the start-at-login entry: %w", err)
	}
	return nil
}

// Disable removes the start-at-login entry. It doesn't stop a running
// helper.
func Disable() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("opening HKCU\\%s: %w", runKey, err)
	}
	defer k.Close()
	if err := k.DeleteValue(runValue); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return fmt.Errorf("removing the start-at-login entry: %w", err)
	}
	return nil
}

func logPath() (string, error) {
	cfg, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("finding your settings folder: %w", err)
	}
	return filepath.Join(cfg, "hops-helper", "helper.log"), nil
}

// createBreakawayFromJob lets the helper outlive the installer when the
// installer was started inside a job that ends its children with it (some
// browsers' "open" and some launchers do that).
const createBreakawayFromJob = 0x01000000

// Start runs exe now, as a process of its own. The helper writes its own
// log, helper.log.
func Start(exe string) error {
	start := func(flags uint32) error {
		cmd := exec.Command(exe)
		cmd.Dir = filepath.Dir(exe)
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags}
		if err := cmd.Start(); err != nil {
			return err
		}
		return cmd.Process.Release()
	}
	err := start(createBreakawayFromJob)
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		// A job that doesn't allow breaking away: start it inside.
		err = start(0)
	}
	if err != nil {
		return fmt.Errorf("starting %s: %w", exe, err)
	}
	return nil
}

// LogHint says where to look when the helper didn't start.
func LogHint() string {
	if lp, err := logPath(); err == nil {
		return lp
	}
	return "the helper's log"
}
