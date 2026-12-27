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

// dontFollow: opening a link is an error.
const dontFollow = syscall.O_NOFOLLOW

// makePipe makes a pipe with a name, which only its owner can use.
func makePipe(path string) error { return syscall.Mkfifo(path, 0o600) }

// isRoots reports whether something belongs to root, or to the account that this program runs as, which is root's too.
func isRoots(info fs.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && (st.Uid == 0 || int(st.Uid) == os.Geteuid())
}

// ownAs gives path the owner that like has.
func ownAs(path string, like fs.FileInfo) error {
	st, ok := like.Sys().(*syscall.Stat_t)
	if !ok {
		return errors.New("its owner isn't known")
	}
	return os.Lchown(path, int(st.Uid), int(st.Gid))
}
