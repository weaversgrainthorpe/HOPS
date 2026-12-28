package hopsfind

import (
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc/mgr"
)

// startedByWindows is every Windows service, for Search.Jobs. It asks for no more than the right to look: some of Windows'
// own services give an administrator no other.
func startedByWindows() ([]Job, []string, error) {
	h, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT|windows.SC_MANAGER_ENUMERATE_SERVICE)
	if err != nil {
		return nil, nil, err
	}
	m := &mgr.Mgr{Handle: h}
	defer m.Disconnect()
	names, err := m.ListServices()
	if err != nil {
		return nil, nil, err
	}
	if len(names) == 0 {
		return nil, nil, errors.New("Windows gave an empty list, which can't be right")
	}
	systemDir, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, nil, err
	}
	jobs, unread := jobsOf(names, systemDir, isProgramFile, func(name string) (winService, error) { return serviceOf(m, name) }, nssmSettingsOf)
	return jobs, unread, nil
}

// serviceOf is what the service manager says of a service.
func serviceOf(m *mgr.Mgr, name string) (winService, error) {
	key, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return winService{}, err
	}
	h, err := windows.OpenService(m.Handle, key, windows.SERVICE_QUERY_CONFIG|windows.SERVICE_QUERY_STATUS)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return winService{}, errServiceGone
	}
	if err != nil {
		return winService{}, err
	}
	s := &mgr.Service{Name: name, Handle: h}
	defer s.Close()
	set, err := SettingsOfService(h)
	if err != nil {
		return winService{}, err
	}
	now, err := s.Query()
	if err != nil {
		return winService{}, err
	}
	line, err := registry.ExpandString(set.Line)
	if err != nil {
		return winService{}, err
	}
	return winService{name: name, line: line, account: set.Account, start: set.Start, pid: int(now.ProcessId), going: GoingAway(name)}, nil
}

// GoingAway reports whether a service was deleted and is only still in Windows's list because some window shows it. Windows notes that beside
// the service's settings, and has no other way to ask. When it can't be read, the service is taken for one that stays.
func GoingAway(service string) bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+service, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	flag, _, err := k.GetIntegerValue("DeleteFlag")
	return err == nil && flag != 0
}

// ServiceSettings is what HOPS needs of what Windows has of a service.
type ServiceSettings struct {
	Line, Account, Shown string
	Start                uint32
}

// SettingsOfService asks Windows for no more than that: a service's description can be one that can't be read, as when the program it comes
// from is gone.
func SettingsOfService(h windows.Handle) (ServiceSettings, error) {
	for size := uint32(1024); ; {
		b := make([]byte, size)
		set := (*windows.QUERY_SERVICE_CONFIG)(unsafe.Pointer(&b[0]))
		err := windows.QueryServiceConfig(h, set, size, &size)
		if errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) && int(size) > len(b) {
			continue // size is now what it needs
		}
		if err != nil {
			return ServiceSettings{}, err
		}
		return ServiceSettings{Line: windows.UTF16PtrToString(set.BinaryPathName), Account: windows.UTF16PtrToString(set.ServiceStartName),
			Shown: windows.UTF16PtrToString(set.DisplayName), Start: set.StartType}, nil
	}
}

// nssmSettingsOf is what NSSM starts for a service, nil when the service isn't NSSM's.
func nssmSettingsOf(name string) (*nssmSettings, error) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+name+`\Parameters`, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer k.Close()
	var set nssmSettings
	set.application, err = regString(k, "Application")
	if errors.Is(err, registry.ErrNotExist) || errors.Is(err, registry.ErrUnexpectedType) || err == nil && set.application == "" {
		return nil, nil // settings of its own, which are something else
	}
	if err != nil {
		return nil, err
	}
	for value, into := range map[string]*string{"AppParameters": &set.parameters, "AppDirectory": &set.directory} {
		if *into, err = regString(k, value); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return nil, err
		}
	}
	return &set, nil
}

// isProgramFile reports whether a full path is a file.
func isProgramFile(path string) bool {
	st, err := os.Stat(path)
	return filepath.IsAbs(path) && err == nil && st.Mode().IsRegular()
}
