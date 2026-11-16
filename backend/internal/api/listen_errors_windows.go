//go:build windows

package api

import (
	"errors"

	"golang.org/x/sys/windows"
)

// Windows reports bind failures as Winsock errors, which don't match the
// syscall.E* constants ListenProblem checks first.
func platformListenErrors(err error) (inUse, denied, noAddr bool) {
	return errors.Is(err, windows.WSAEADDRINUSE), errors.Is(err, windows.WSAEACCES), errors.Is(err, windows.WSAEADDRNOTAVAIL)
}
