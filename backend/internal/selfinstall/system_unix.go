//go:build !windows

package selfinstall

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// dontWait: opening a pipe doesn't wait for something at its other end.
const dontWait = syscall.O_NONBLOCK

// lockFile keeps an open file for this program until that is closed. errLocked: another program has it.
func lockFile(f *os.File) error {
	conn, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var did error
	if err := conn.Control(func(fd uintptr) { did = syscall.Flock(int(fd), syscall.LOCK_EX|syscall.LOCK_NB) }); err != nil { // #nosec G115 -- an open file's number
		return err
	}
	if errors.Is(did, syscall.EWOULDBLOCK) {
		return errLocked
	}
	return did
}

// openLog opens the log of an earlier run, which then gets another name.
func openLog(file string) (*os.File, error) { return os.Open(file) } // #nosec G304 -- this command's own log

// makeLogFolder makes the folder of the logs on a Mac, unless it is there. Only the administrator can open it.
func makeLogFolder(dir string) error { return os.MkdirAll(dir, 0o700) }

// ownAs gives path the owner that like has.
func ownAs(path string, like fs.FileInfo) error {
	st, ok := like.Sys().(*syscall.Stat_t)
	if !ok {
		return errors.New("its owner isn't known")
	}
	return os.Lchown(path, int(st.Uid), int(st.Gid))
}
