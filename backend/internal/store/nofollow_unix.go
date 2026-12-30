//go:build !windows

package store

import (
	"io/fs"
	"syscall"
)

// noFollow: opening a file never follows a link at its name. noWait: nor does it wait for somebody at the other end of a pipe.
const (
	noFollow = syscall.O_NOFOLLOW
	noWait   = syscall.O_NONBLOCK
)

// hasOtherNames is whether the file is on its disk under another name too (a hard link).
func hasOtherNames(fi fs.FileInfo) bool {
	sys, ok := fi.Sys().(*syscall.Stat_t)
	return ok && sys.Nlink > 1
}
