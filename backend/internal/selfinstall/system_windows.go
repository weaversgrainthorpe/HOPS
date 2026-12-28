package selfinstall

import (
	"errors"
	"io/fs"
	"os"

	"golang.org/x/sys/windows"
)

// dontWait: a Windows folder can't hold a pipe.
const dontWait = 0

// lockFile keeps an open file for this program until that is closed. errLocked: another program has it. Windows lets nobody else read what is
// locked, so that is 1 byte far behind the end: the log can be watched meanwhile.
func lockFile(f *os.File) error {
	conn, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var did error
	err = conn.Control(func(h uintptr) {
		far := &windows.Overlapped{OffsetHigh: 1 << 30}
		did = windows.LockFileEx(windows.Handle(h), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, far)
	})
	if err != nil {
		return err
	}
	if errors.Is(did, windows.ERROR_LOCK_VIOLATION) || errors.Is(did, windows.ERROR_IO_PENDING) {
		return errLocked
	}
	return did
}

// openLog opens the log of an earlier run so that it can get another name while it is open, which Windows otherwise refuses.
func openLog(file string) (*os.File, error) {
	p, err := windows.UTF16PtrFromString(file)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: file, Err: err}
	}
	return os.NewFile(uintptr(h), file), nil
}

// makeLogFolder makes the folder of the logs, or closes the one that is there: only administrators and HOPS's service can open it.
func makeLogFolder(dir string) error { return closeLogs(Layout{On: Windows}, windowsCalls{}, dir) }

// ownAs is only for a container's image, which Windows doesn't have here: a folder is always renamed whole.
func ownAs(string, fs.FileInfo) error { return nil }
