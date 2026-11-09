//go:build windows

package install

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/autostart"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/settings"
)

type osSys struct{}

// OS is the real System.
func OS() System { return osSys{} }

func (osSys) Enable(exe string) error        { return autostart.Enable(exe) }
func (osSys) Disable() error                 { return autostart.Disable() }
func (osSys) Start(exe string) error         { return autostart.Start(exe) }
func (osSys) LogHint() string                { return autostart.LogHint() }
func (osSys) DefaultFolder() (string, error) { return settings.DefaultFolder() }

// Register adds the per-user "Apps & features" entry.
func (osSys) Register(target, version string) error {
	var size int64
	if st, err := os.Stat(target); err == nil {
		size = st.Size()
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, uninstallKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	for _, v := range uninstallEntry(target, version, size) {
		if v.IsDWord {
			err = k.SetDWordValue(v.Name, v.DWord)
		} else {
			err = k.SetStringValue(v.Name, v.Str)
		}
		if err != nil {
			return fmt.Errorf("setting %s: %w", v.Name, err)
		}
	}
	return nil
}

// Unregister removes the "Apps & features" entry.
func (osSys) Unregister() error {
	err := registry.DeleteKey(registry.CURRENT_USER, uninstallKey)
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

// Signal ends process pid. Windows has no polite quit for a helper with no
// window, so both kinds terminate it (its scripts end with it). A process
// that has already gone is fine.
func (osSys) Signal(pid int, force bool) error {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, uint32(pid))
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return nil // no such process
	}
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	if err := windows.TerminateProcess(h, 1); err != nil && !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return err
	}
	windows.WaitForSingleObject(h, 5000)
	return nil
}

const createNoWindow = 0x08000000

// RemoveTarget removes the installed copy and its folder. A running program
// can't delete itself on Windows, so when it is this program a hidden
// Windows PowerShell (from System32, never from PATH) waits for it to exit,
// deletes it, and then shows finalMsg, or names what it couldn't remove.
func (osSys) RemoveTarget(target string, self bool, finalMsg string) (bool, error) {
	if !self {
		if err := os.Remove(target); err != nil {
			return false, err
		}
		dir := filepath.Dir(target)
		if left, err := os.ReadDir(dir); err == nil && len(left) == 0 {
			if err := os.Remove(dir); err != nil {
				return false, err
			}
		}
		return false, nil
	}
	sys, err := windows.KnownFolderPath(windows.FOLDERID_System, windows.KF_FLAG_DEFAULT)
	if err != nil {
		return false, fmt.Errorf("finding the Windows System folder: %w", err)
	}
	cmd := exec.Command(powershellPath(sys), removeLaterArgs(os.Getpid(), target, finalMsg)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	if err := cmd.Start(); err != nil {
		return false, fmt.Errorf("starting PowerShell to remove the helper after it quits: %w", err)
	}
	return true, cmd.Process.Release()
}
