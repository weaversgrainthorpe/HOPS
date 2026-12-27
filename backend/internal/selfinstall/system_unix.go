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

// ownAs gives path the owner that like has.
func ownAs(path string, like fs.FileInfo) error {
	st, ok := like.Sys().(*syscall.Stat_t)
	if !ok {
		return errors.New("its owner isn't known")
	}
	return os.Lchown(path, int(st.Uid), int(st.Gid))
}
