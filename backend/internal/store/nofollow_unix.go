//go:build !windows

package store

import "syscall"

// noFollow: opening a new file never follows a link at its name.
const noFollow = syscall.O_NOFOLLOW
