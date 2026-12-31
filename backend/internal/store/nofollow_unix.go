//go:build !windows

package store

import "syscall"

// noFollow: opening a file never follows a link at its name. noWait: nor does it wait for somebody at the other end of a pipe.
const (
	noFollow = syscall.O_NOFOLLOW
	noWait   = syscall.O_NONBLOCK
)
