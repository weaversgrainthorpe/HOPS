package hopsfind

import (
	"errors"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// runningPrograms is every running program, for Search.Running. Windows doesn't tell the folder one was started in, and
// whose it is isn't asked.
func runningPrograms() ([]Proc, []string, error) {
	list, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, nil, err
	}
	defer windows.CloseHandle(list)
	var procs []Proc
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(list, &e); err == nil; err = windows.Process32Next(list, &e) {
		p := Proc{PID: int(e.ProcessID), Parent: int(e.ParentProcessID), Name: windows.UTF16ToString(e.ExeFile[:])}
		if p.look() {
			procs = append(procs, p)
		}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) { // the list stopped before its end
		return procs, nil, err
	}
	return procs, nil, nil
}

// look asks Windows for a running program's file and command line, or keeps why it won't tell. It needs only the least right
// there is to a program, and reads nothing of its memory. false: there is nothing to look at, as it has ended or is part of
// Windows itself.
func (p *Proc) look() bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(p.PID)) // #nosec G115 -- Windows's own number, from its list
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {                                           // there is no such process: it has ended, or it is "idle"
		return false
	}
	if err == nil {
		defer windows.CloseHandle(h)
		if p.Exe, err = programFile(h); err == nil {
			p.Args, err = argumentsOf(h)
		}
		if hasEnded(h) {
			return false
		}
	}
	p.Err = err
	return p.Exe != "" || !partOfWindows(p.Name)
}

// programFile is the full path of a running program's file.
func programFile(h windows.Handle) (string, error) {
	path := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(path))
	if err := windows.QueryFullProcessImageName(h, 0, &path[0], &size); err != nil {
		return "", err
	}
	return windows.UTF16ToString(path[:size]), nil
}

// argumentsOf is a running program's command line without the program.
func argumentsOf(h windows.Handle) ([]string, error) {
	var size uint32
	err := windows.NtQueryInformationProcess(h, windows.ProcessCommandLineInformation, nil, 0, &size) // only tells the size
	if size < uint32(unsafe.Sizeof(windows.NTUnicodeString{})) {
		return nil, commandLineError(err)
	}
	answer := make([]byte, size)
	if err = windows.NtQueryInformationProcess(h, windows.ProcessCommandLineInformation, unsafe.Pointer(&answer[0]), size, &size); err != nil {
		return nil, commandLineError(err)
	}
	words := commandWords((*windows.NTUnicodeString)(unsafe.Pointer(&answer[0])).String()) // its text is in answer too
	runtime.KeepAlive(answer)
	if len(words) == 0 {
		return nil, commandLineError(nil)
	}
	return words[1:], nil
}

// commandLineError is why a command line couldn't be read, in the words Windows has for people.
func commandLineError(err error) error {
	var status windows.NTStatus
	switch {
	case errors.As(err, &status):
		return status.Errno()
	case err != nil:
		return err
	}
	return errors.New("Windows gave no command line")
}

// hasEnded reports whether a program that was still in the list has ended.
func hasEnded(h windows.Handle) bool {
	var code uint32
	return windows.GetExitCodeProcess(h, &code) == nil && code != uint32(windows.STATUS_PENDING) // the code of one that runs
}
