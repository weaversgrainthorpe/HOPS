package selfinstall

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// windowsCalls is Windows itself. The other files that end in _windows.go have the rest of it. Each call does 1 thing and decides nothing:
// that is in win_sys.go, which is tested on every system.
type windowsCalls struct{}

var _ winCalls = windowsCalls{}

// OS is this computer, with everything in l's places. note gets what is only for the log.
func OS(l Layout, note func(string)) (Sys, error) {
	s := newWinSys(l, windowsCalls{}, note)
	s.takeOver()
	return s, nil
}

// Admin: this program has the rights of an administrator now, which an administrator only has when it was started as one.
func (windowsCalls) Admin() bool {
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return false
	}
	is, err := windows.Token(0).IsMember(admins)
	return err == nil && is
}

// IsAdministrator is Admin, for the rest of the hops program.
func IsAdministrator() bool { return windowsCalls{}.Admin() }

// Homes are those of the accounts that people sign in with: Windows's own have shorter numbers.
func (windowsCalls) Homes() ([]string, error) {
	const list = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\ProfileList`
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, list, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil, err
	}
	defer k.Close()
	numbers, err := k.ReadSubKeyNames(-1)
	if err != nil {
		return nil, err
	}
	var homes []string
	for _, number := range numbers {
		if !strings.HasPrefix(number, "S-1-5-21-") && !strings.HasPrefix(number, "S-1-12-1-") {
			continue
		}
		one, err := registry.OpenKey(registry.LOCAL_MACHINE, list+`\`+number, registry.QUERY_VALUE)
		if err != nil {
			return nil, err
		}
		home, _, err := one.GetStringValue("ProfileImagePath")
		_ = one.Close() // it was only read
		if errors.Is(err, registry.ErrNotExist) {
			continue
		}
		if err == nil {
			home, err = registry.ExpandString(home)
		}
		if err != nil {
			return nil, err
		}
		homes = append(homes, home)
	}
	return homes, nil
}

func (windowsCalls) Look() (hopsfind.Result, error) { return lookOnce(hopsfind.Default()) }

// Netsh goes by the exit code: what netsh says is in the language of Windows.
func (windowsCalls) Netsh(words ...string) error {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	const limit = 30 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(dir, "netsh.exe"), words...) // #nosec G204 -- Windows's own tool by its full path
	cmd.Dir = dir
	cmd.WaitDelay = time.Second
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP} // Ctrl+C is for this program, which says what it means
	err = cmd.Run()
	exit := (*exec.ExitError)(nil)
	switch {
	case ctx.Err() != nil:
		return errors.New("netsh, the tool for it, took too long")
	case errors.As(err, &exit):
		return fmt.Errorf("netsh, the tool for it, ended with the number %d", exit.ExitCode())
	case err != nil:
		return errors.New("netsh, the tool for it, couldn't be started: " + why(err))
	}
	return nil
}

// ---- running programs ----

func (windowsCalls) ProgramName(pid int) (string, error) {
	h, err := openProgram(pid, windows.PROCESS_QUERY_LIMITED_INFORMATION)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	path := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(path))
	if err := windows.QueryFullProcessImageName(h, 0, &path[0], &size); err != nil {
		return "", err
	}
	return filepath.Base(windows.UTF16ToString(path[:size])), nil
}

func openProgram(pid int, rights uint32) (windows.Handle, error) {
	h, err := windows.OpenProcess(rights, false, uint32(pid)) // #nosec G115 -- Windows's own number, from its list
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {      // that is its answer when no program has the number
		return 0, fs.ErrNotExist
	}
	return h, err
}

type heldProcess struct {
	windows.Handle
	pid int
}

func (windowsCalls) Hold(pid int) (heldProgram, error) {
	h, err := openProgram(pid, windows.SYNCHRONIZE)
	if err != nil {
		return nil, err
	}
	return heldProcess{h, pid}, nil
}

// End opens it once more for that: while the first is open, its number can't become another program's.
func (p heldProcess) End() error {
	h, err := openProgram(p.pid, windows.PROCESS_TERMINATE)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return windows.TerminateProcess(h, 1)
}

func (p heldProcess) Release() { _ = windows.CloseHandle(p.Handle) }

func (p heldProcess) Wait(limit time.Duration) (ended bool, err error) {
	came, err := windows.WaitForSingleObject(p.Handle, uint32(limit.Milliseconds())) // #nosec G115 -- a few minutes
	if err != nil {
		return false, err
	}
	return came == windows.WAIT_OBJECT_0, nil
}
