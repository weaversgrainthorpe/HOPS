package selfinstall

import (
	"errors"
	"io/fs"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// withService opens a service with only the rights that are needed, and gives it to do.
func withService(name string, rights uint32, do func(*mgr.Service) error) error {
	h, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return err
	}
	defer windows.CloseServiceHandle(h)
	key, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	one, err := windows.OpenService(h, key, rights)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return fs.ErrNotExist
	}
	if err != nil {
		return err
	}
	defer windows.CloseServiceHandle(one)
	return do(&mgr.Service{Name: name, Handle: one})
}

func (windowsCalls) Service(name string) (is windowsState, err error) {
	err = withService(name, windows.SERVICE_QUERY_CONFIG|windows.SERVICE_QUERY_STATUS, func(s *mgr.Service) error {
		set, err := hopsfind.SettingsOfService(s.Handle)
		if err != nil {
			return err
		}
		now, err := s.Query()
		if err != nil {
			return err
		}
		is = windowsState{Going: hopsfind.GoingAway(name), State: uint32(now.State), PID: int(now.ProcessId), Start: set.Start, Line: set.Line, Account: set.Account, Shown: set.Shown,
			Exit: now.Win32ExitCode, Own: now.ServiceSpecificExitCode}
		return nil
	})
	return is, err
}

// texts are a service's settings as Windows takes them.
func (u winUnit) texts() (name, shown, account, line *uint16, err error) {
	for _, one := range []struct {
		to   **uint16
		text string
	}{{&name, u.Name}, {&shown, u.Shown}, {&account, u.Account}, {&line, u.Line}} {
		if *one.to, err = windows.UTF16PtrFromString(one.text); err != nil {
			return nil, nil, nil, nil, err
		}
	}
	return name, shown, account, line, nil
}

func (windowsCalls) MakeService(u winUnit) error {
	name, shown, account, line, err := u.texts()
	if err != nil {
		return err
	}
	h, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT|windows.SC_MANAGER_CREATE_SERVICE)
	if err != nil {
		return err
	}
	defer windows.CloseServiceHandle(h)
	s, err := windows.CreateService(h, name, shown, windows.SERVICE_ALL_ACCESS, windows.SERVICE_WIN32_OWN_PROCESS, windows.SERVICE_DEMAND_START,
		windows.SERVICE_ERROR_NORMAL, line, nil, nil, nil, account, nil)
	if err != nil {
		return err
	}
	defer windows.CloseServiceHandle(s)
	return describe(s)
}

// describe says in the Services window what this service is.
func describe(s windows.Handle) error {
	text, err := windows.UTF16PtrFromString(aboutService)
	if err != nil {
		return err
	}
	return windows.ChangeServiceConfig2(s, windows.SERVICE_CONFIG_DESCRIPTION, (*byte)(unsafe.Pointer(&windows.SERVICE_DESCRIPTION{Description: text})))
}

func (windowsCalls) ChangeService(u winUnit) error {
	_, shown, account, line, err := u.texts()
	if err != nil {
		return err
	}
	return withService(u.Name, windows.SERVICE_CHANGE_CONFIG, func(s *mgr.Service) error {
		if err := windows.ChangeServiceConfig(s.Handle, windows.SERVICE_NO_CHANGE, windows.SERVICE_NO_CHANGE, windows.SERVICE_NO_CHANGE, line, nil, nil, nil, account, nil, shown); err != nil {
			return err
		}
		return describe(s.Handle)
	})
}

func (windowsCalls) DeleteService(name string) error {
	return withService(name, windows.DELETE, (*mgr.Service).Delete)
}

func (windowsCalls) StartType(name string, to uint32) error {
	return withService(name, windows.SERVICE_CHANGE_CONFIG, func(s *mgr.Service) error {
		return windows.ChangeServiceConfig(s.Handle, windows.SERVICE_NO_CHANGE, to, windows.SERVICE_NO_CHANGE, nil, nil, nil, nil, nil, nil, nil)
	})
}

// StartAgain: HOPS ends itself with the number 75 to be started again, after a restore say, which is only a failure to Windows with the
// second setting.
func (windowsCalls) StartAgain(name string, on bool) error {
	return withService(name, windows.SERVICE_CHANGE_CONFIG|windows.SERVICE_START, func(s *mgr.Service) error {
		err := s.ResetRecoveryActions()
		if on {
			err = s.SetRecoveryActions([]mgr.RecoveryAction{{Type: mgr.ServiceRestart, Delay: againAfter}}, uint32(forgetFailures.Seconds()))
		}
		if err != nil {
			return err
		}
		return s.SetRecoveryActionsOnNonCrashFailures(on)
	})
}

func (windowsCalls) StartService(name string) error {
	return withService(name, windows.SERVICE_START, func(s *mgr.Service) error { return s.Start() })
}

func (windowsCalls) StopService(name string) error {
	return withService(name, windows.SERVICE_STOP, func(s *mgr.Service) error {
		_, err := s.Control(svc.Stop)
		return err
	})
}
